package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db            *sql.DB
	targetLimit   int
	bookmarkLimit int
}

func New(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", withPragmas(dsn))
	if err != nil {
		return nil, err
	}
	// SQLite serializes writes regardless of pool size; capping at one connection
	// avoids SQLITE_BUSY pile-ups on writes and keeps ":memory:" semantics
	// consistent (those DBs are connection-private).
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, targetLimit: 32, bookmarkLimit: 8}, nil
}

func (s *Store) SetResourceLimits(targets, bookmarks int) {
	if targets > 0 {
		s.targetLimit = targets
	}
	if bookmarks > 0 {
		s.bookmarkLimit = bookmarks
	}
}

func withPragmas(dsn string) string {
	pragmas := []string{
		"_pragma=foreign_keys(1)",
		"_pragma=busy_timeout(5000)",
	}
	// WAL needs a real file; skip for in-memory tests.
	if !strings.Contains(dsn, ":memory:") {
		pragmas = append(pragmas, "_pragma=journal_mode(wal)", "_pragma=synchronous(normal)")
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + strings.Join(pragmas, "&")
}

func (s *Store) Ping() error  { return s.db.Ping() }
func (s *Store) Close() error { return s.db.Close() }

type Device struct {
	ID                 string
	DeviceTokenHash    string
	CredentialVersion  int
	RecoverySecretHash string
	Label              string
	CreatedAt          time.Time
	LastSeen           time.Time
}

func (s *Store) InsertDevice(d Device) error {
	if d.CredentialVersion == 0 {
		d.CredentialVersion = CredentialVersionSelfService
	}
	_, err := s.db.Exec(
		`INSERT INTO devices (id, device_token_hash, credential_version, recovery_secret_hash, label, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.DeviceTokenHash, d.CredentialVersion, nullableString(d.RecoverySecretHash), d.Label, d.CreatedAt,
	)
	return err
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) GetDeviceByID(id string) (Device, error) {
	return s.getDevice(`SELECT id, device_token_hash, credential_version, recovery_secret_hash, label, created_at, last_seen FROM devices WHERE id = ?`, id)
}

func (s *Store) GetDeviceByTokenHash(tokenHash string) (Device, error) {
	return s.getDevice(`SELECT id, device_token_hash, credential_version, recovery_secret_hash, label, created_at, last_seen FROM devices WHERE device_token_hash = ? AND credential_version = ?`, tokenHash, CredentialVersionSelfService)
}

// TouchLastSeen stamps devices.last_seen for deviceID. Callers use it on every
// poll to drive the dashboard's online/offline presence indicator. A no-op for
// an unknown id (zero rows affected) — the caller is the bearer-authed poll
// handler, so the device always exists; we don't surface "not found" here.
func (s *Store) TouchLastSeen(deviceID string, now time.Time) error {
	_, err := s.db.Exec(`UPDATE devices SET last_seen = ? WHERE id = ?`, now, deviceID)
	return err
}

// DeleteDevice removes a device by id, clearing any completed enrollment
// receipts referencing it first so deletion works within the 24-hour receipt
// window. Bookmarks and targets owned by the device are wiped by ON DELETE
// CASCADE. Returns (true, nil) on success, (false, nil) if no row matched.
func (s *Store) DeleteDevice(id string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM enrollments WHERE device_id = ?`, id); err != nil {
		return false, err
	}
	res, err := tx.Exec(`DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) getDevice(query string, args ...any) (Device, error) {
	var (
		d        Device
		label    sql.NullString
		lastSeen sql.NullTime
	)
	var recovery sql.NullString
	err := s.db.QueryRow(query, args...).Scan(&d.ID, &d.DeviceTokenHash, &d.CredentialVersion, &recovery, &label, &d.CreatedAt, &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, err
	}
	d.Label = label.String
	d.RecoverySecretHash = recovery.String
	if lastSeen.Valid {
		d.LastSeen = lastSeen.Time
	}
	return d, nil
}
