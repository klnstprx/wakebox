package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	ErrAlreadyClaimed = errors.New("device already claimed")
	ErrStaleTs        = errors.New("ts not greater than last_pair_ts")
)

// ProvisionedDevice is the factory-time state of a WakeBox: identity + secrets
// the device needs to bootstrap itself once it has user-supplied Wi-Fi. The
// claim/pair handshake fills in the runtime state (claimed_at, paired_at,
// device_token_hash) post-shipment.
type ProvisionedDevice struct {
	ID            string
	FactorySecret string // raw, base64url — verified plaintext (see SECURITY.md)
	PairTokenHash string
	Label         string
	CreatedAt     time.Time
}

// unpairedTokenHash is a per-device sentinel stored in devices.device_token_hash
// for provisioned-but-not-yet-paired rows. The column is NOT NULL UNIQUE
// (Slice 1 schema, see migrations/001_init.sql) and SQLite's ALTER TABLE
// can't drop NOT NULL without a full table rebuild. Sentinels are unique
// per device, never match a real sha256-hex hash (which is 64 hex chars
// and contains no ':'), and are overwritten by Pair on first success.
func unpairedTokenHash(deviceID string) string {
	return "unpaired:" + deviceID
}

// InsertProvisionedDevice writes a factory-time device row. device_token_hash
// gets a sentinel value until Pair overwrites it; claimed_at, paired_at, and
// last_pair_ts stay NULL until the user goes through the claim/pair flow.
func (s *Store) InsertProvisionedDevice(d ProvisionedDevice) error {
	_, err := s.db.Exec(
		`INSERT INTO devices (id, factory_secret, pair_token_hash, device_token_hash, label, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.FactorySecret, d.PairTokenHash, unpairedTokenHash(d.ID), d.Label, d.CreatedAt,
	)
	return err
}

// ClaimDevice verifies the pair_token, sets claimed_at, and inserts the
// bookmark row — all atomically. The caller is responsible for hashing the
// raw pair_token and the raw bookmark secret before calling (store package
// stays crypto-agnostic to avoid an import cycle with internal/auth).
//
// Returns ErrNotFound for both "unknown device" and "wrong pair_token" — the
// handler collapses them to a single 404 to defeat enumeration. Returns
// ErrAlreadyClaimed if claimed_at is already set.
func (s *Store) ClaimDevice(deviceID, pairTokenHash, bookmarkSecretHash, bookmarkLabel string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var (
		storedPairTokenHash sql.NullString
		claimedAt           sql.NullTime
	)
	err = tx.QueryRow(
		`SELECT pair_token_hash, claimed_at FROM devices WHERE id = ?`,
		deviceID,
	).Scan(&storedPairTokenHash, &claimedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup device: %w", err)
	}
	if !storedPairTokenHash.Valid || storedPairTokenHash.String != pairTokenHash {
		return ErrNotFound
	}
	if claimedAt.Valid {
		return ErrAlreadyClaimed
	}

	if _, err := tx.Exec(`UPDATE devices SET claimed_at = ? WHERE id = ?`, now, deviceID); err != nil {
		return fmt.Errorf("update claimed_at: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO bookmarks (secret_hash, device_id, label, created_at) VALUES (?, ?, ?, ?)`,
		bookmarkSecretHash, deviceID, bookmarkLabel, now,
	); err != nil {
		return fmt.Errorf("insert bookmark: %w", err)
	}
	return tx.Commit()
}

// GetFactorySecret returns the device's plaintext factory_secret for HMAC
// verification by /v1/devices/pair. Returns ErrNotFound if no device matches
// or the device wasn't Slice 3-provisioned (e.g., Slice 2 hand-flashed unit).
func (s *Store) GetFactorySecret(deviceID string) (string, error) {
	var secret sql.NullString
	err := s.db.QueryRow(`SELECT factory_secret FROM devices WHERE id = ?`, deviceID).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !secret.Valid {
		return "", ErrNotFound
	}
	return secret.String, nil
}

// PresenceByPairToken returns a device's last_seen presence, gated on the
// caller proving knowledge of the device's pair_token. lastSeen is the zero
// value (and everSeen false) for a device that has never polled.
//
// Returns ErrNotFound when the device is unknown OR the pair-token hash doesn't
// match — both collapse to one error so the unauthenticated /setup/status
// endpoint can't be used to enumerate which device IDs exist (mirrors
// ClaimDevice's anti-enumeration posture). The caller hashes the raw pair_token
// with auth.HashToken before calling (store stays crypto-agnostic).
func (s *Store) PresenceByPairToken(deviceID, pairTokenHash string) (lastSeen time.Time, everSeen bool, err error) {
	var (
		storedPairTokenHash sql.NullString
		lastSeenCol         sql.NullTime
	)
	row := s.db.QueryRow(
		`SELECT pair_token_hash, last_seen FROM devices WHERE id = ?`,
		deviceID,
	)
	if err := row.Scan(&storedPairTokenHash, &lastSeenCol); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, false, ErrNotFound
		}
		return time.Time{}, false, err
	}
	if !storedPairTokenHash.Valid || storedPairTokenHash.String != pairTokenHash {
		return time.Time{}, false, ErrNotFound
	}
	if lastSeenCol.Valid {
		return lastSeenCol.Time, true, nil
	}
	return time.Time{}, false, nil
}

// Pair commits a successful pair handshake. First-time pair: sets paired_at,
// last_pair_ts, and the real device_token_hash (overwriting the sentinel).
// Re-pair (paired_at already set): same updates plus claimed_at is cleared
// and existing bookmarks for the device are cascade-deleted — implements
// the device-driven reset path locked in by SLICE3_PLAN.md §Reset claim
// semantics, so the same QR sticker can re-claim afterwards.
//
// Returns ErrNotFound if the device doesn't exist or isn't provisioned.
// Returns ErrStaleTs if ts <= last_pair_ts (closes the in-window replay gap).
func (s *Store) Pair(deviceID, newTokenHash string, ts int64, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var (
		pairTokenHash sql.NullString
		pairedAt      sql.NullTime
		lastPairTs    sql.NullInt64
	)
	err = tx.QueryRow(
		`SELECT pair_token_hash, paired_at, last_pair_ts FROM devices WHERE id = ?`,
		deviceID,
	).Scan(&pairTokenHash, &pairedAt, &lastPairTs)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup device: %w", err)
	}
	if !pairTokenHash.Valid {
		// Device exists but wasn't Slice 3-provisioned (no factory_secret to
		// HMAC against either). Caller should never reach this branch — it
		// means the API layer skipped the GetFactorySecret check.
		return ErrNotFound
	}
	if lastPairTs.Valid && ts <= lastPairTs.Int64 {
		return ErrStaleTs
	}

	// last_seen is stamped in the same UPDATE as the pair commit so a freshly
	// paired device reads "online" the instant it pairs — before its first poll
	// has a chance to stamp it (the dashboard may load in that gap).
	if pairedAt.Valid {
		// Re-pair: implicit reset.
		if _, err := tx.Exec(`DELETE FROM bookmarks WHERE device_id = ?`, deviceID); err != nil {
			return fmt.Errorf("delete bookmarks: %w", err)
		}
		if _, err := tx.Exec(
			`UPDATE devices SET device_token_hash = ?, paired_at = ?, last_pair_ts = ?, last_seen = ?, claimed_at = NULL WHERE id = ?`,
			newTokenHash, now, ts, now, deviceID,
		); err != nil {
			return fmt.Errorf("update devices (re-pair): %w", err)
		}
	} else {
		// First pair.
		if _, err := tx.Exec(
			`UPDATE devices SET device_token_hash = ?, paired_at = ?, last_pair_ts = ?, last_seen = ? WHERE id = ?`,
			newTokenHash, now, ts, now, deviceID,
		); err != nil {
			return fmt.Errorf("update devices (first pair): %w", err)
		}
	}
	return tx.Commit()
}
