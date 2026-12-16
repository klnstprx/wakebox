package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	ErrEnrollmentDisabled = errors.New("enrollment disabled")
	ErrEnrollmentExpired  = errors.New("enrollment expired")
	ErrEnrollmentConflict = errors.New("enrollment redemption conflicts with completed operation")
	ErrCapacity           = errors.New("capacity reached")
	ErrRateLimited        = errors.New("enrollment creation rate limited")
)

const CredentialVersionSelfService = 2

type EnrollmentLimits struct {
	ActiveDevices      int
	PendingEnrollments int
	CompletionReceipts int
	CreationsPerIPHour int
}

func DefaultEnrollmentLimits() EnrollmentLimits {
	return EnrollmentLimits{
		ActiveDevices: 100, PendingEnrollments: 100,
		CompletionReceipts: 1000, CreationsPerIPHour: 5,
	}
}

type Enrollment struct {
	ID               string
	Purpose          string
	OwnerSecretHash  string
	SetupSecretHash  string
	CreatedIP        string
	CreatedAt        time.Time
	ExpiresAt        time.Time
	State            string
	DeviceID         string
	PollingTokenHash string
	RecoveryHash     string
	CompletedAt      time.Time
	ReceiptExpiresAt time.Time
}

type CreateEnrollmentParams struct {
	InviteHash                                              string
	ID, Purpose, OwnerSecretHash, SetupSecretHash, ClientIP string
	Now, ExpiresAt                                          time.Time
	RegistrationEnabled                                     bool
	Limits                                                  EnrollmentLimits
}

func (s *Store) CreateEnrollment(p CreateEnrollmentParams) (Enrollment, error) {
	if p.Purpose != "register" && p.Purpose != "recover" {
		return Enrollment{}, ErrEnrollmentConflict
	}

	tx, err := s.db.Begin()
	if err != nil {
		return Enrollment{}, err
	}
	defer tx.Rollback()

	if e, err := getEnrollmentBySecretsTx(tx, p.OwnerSecretHash, p.SetupSecretHash, p.Purpose); err == nil {
		active := (e.State == "pending" && p.Now.Before(e.ExpiresAt)) || (e.State == "completed" && p.Now.Before(e.ReceiptExpiresAt))
		if active {
			if p.Purpose == "register" {
				var matches int
				if err := tx.QueryRow(`SELECT COUNT(*) FROM invites WHERE secret_hash=? AND reserved_enrollment_id=?`, p.InviteHash, e.ID).Scan(&matches); err != nil {
					return Enrollment{}, err
				}
				if matches != 1 {
					return Enrollment{}, ErrInviteInvalid
				}
			}
			return e, nil
		}
	} else if !errors.Is(err, ErrNotFound) {
		return Enrollment{}, err
	}

	if p.Purpose == "register" {
		if !p.RegistrationEnabled {
			return Enrollment{}, ErrEnrollmentDisabled
		}
		// Check invite validity before any writes so invalid-invite floods never
		// acquire a SQLite write lock. Leave reserved_enrollment_id unchecked
		// here so cleanupEnrollmentsTx below can still release an expired hold.
		var eligible int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM invites WHERE secret_hash=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at>?`, p.InviteHash, p.Now).Scan(&eligible); err != nil {
			return Enrollment{}, err
		}
		if eligible != 1 {
			return Enrollment{}, ErrInviteInvalid
		}
	}

	var recent int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM enrollment_creation_events WHERE client_ip = ? AND created_at > ?`, p.ClientIP, p.Now.Add(-time.Hour)).Scan(&recent); err != nil {
		return Enrollment{}, err
	}
	if recent >= p.Limits.CreationsPerIPHour {
		return Enrollment{}, ErrRateLimited
	}

	if err := cleanupEnrollmentsTx(tx, p.Now); err != nil {
		return Enrollment{}, err
	}
	if p.Purpose == "register" {
		if err := checkInviteTx(tx, p.InviteHash, p.Now); err != nil {
			return Enrollment{}, err
		}
	}

	var pending, receipts int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM enrollments WHERE state = 'pending'`).Scan(&pending); err != nil {
		return Enrollment{}, err
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM enrollments WHERE state = 'completed'`).Scan(&receipts); err != nil {
		return Enrollment{}, err
	}
	// Reserve a receipt for every accepted operation, including recovery.
	if pending >= p.Limits.PendingEnrollments || receipts+pending >= p.Limits.CompletionReceipts {
		return Enrollment{}, ErrCapacity
	}
	// Recovery creation cannot prove physical ownership yet. Keep anonymous
	// recovery attempts from occupying the whole invitation registration pool.
	if p.Purpose == "recover" {
		var recoveryPending int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM enrollments WHERE state='pending' AND purpose='recover'`).Scan(&recoveryPending); err != nil {
			return Enrollment{}, err
		}
		if recoveryPending >= max(1, p.Limits.PendingEnrollments/10) {
			return Enrollment{}, ErrCapacity
		}
	}
	if p.Purpose == "register" {
		var active int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM devices WHERE credential_version = ?`, CredentialVersionSelfService).Scan(&active); err != nil {
			return Enrollment{}, err
		}
		var reserved int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM enrollments WHERE state = 'pending' AND purpose = 'register'`).Scan(&reserved); err != nil {
			return Enrollment{}, err
		}
		if active+reserved >= p.Limits.ActiveDevices {
			return Enrollment{}, ErrCapacity
		}
	}

	if _, err := tx.Exec(`INSERT INTO enrollment_creation_events(client_ip, created_at) VALUES (?, ?)`, p.ClientIP, p.Now); err != nil {
		return Enrollment{}, err
	}
	if _, err := tx.Exec(`INSERT INTO enrollments(id, purpose, owner_secret_hash, setup_secret_hash, created_ip, created_at, expires_at, state) VALUES (?, ?, ?, ?, ?, ?, ?, 'pending')`, p.ID, p.Purpose, p.OwnerSecretHash, p.SetupSecretHash, p.ClientIP, p.Now, p.ExpiresAt); err != nil {
		return Enrollment{}, err
	}
	if p.Purpose == "register" {
		if _, err := tx.Exec(`UPDATE invites SET reserved_enrollment_id=? WHERE secret_hash=?`, p.ID, p.InviteHash); err != nil {
			return Enrollment{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Enrollment{}, err
	}
	return Enrollment{ID: p.ID, Purpose: p.Purpose, OwnerSecretHash: p.OwnerSecretHash, SetupSecretHash: p.SetupSecretHash, CreatedIP: p.ClientIP, CreatedAt: p.Now, ExpiresAt: p.ExpiresAt, State: "pending"}, nil
}

func (s *Store) GetEnrollmentForOwner(id, ownerHash string, now time.Time) (Enrollment, error) {
	e, err := scanEnrollment(s.db.QueryRow(enrollmentSelect+` WHERE id = ? AND owner_secret_hash = ?`, id, ownerHash))
	if err != nil {
		return Enrollment{}, err
	}
	if e.State == "pending" && !now.Before(e.ExpiresAt) {
		return Enrollment{}, ErrEnrollmentExpired
	}
	if e.State == "completed" && !now.Before(e.ReceiptExpiresAt) {
		return Enrollment{}, ErrNotFound
	}
	return e, nil
}

type RedeemEnrollmentParams struct {
	ID, Purpose, SetupSecretHash, DeviceID string
	PollingTokenHash, RecoverySecretHash   string
	Now, ReceiptExpiresAt                  time.Time
	Limits                                 EnrollmentLimits
}

func (s *Store) RedeemEnrollment(p RedeemEnrollmentParams) (Enrollment, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Enrollment{}, err
	}
	defer tx.Rollback()

	e, err := scanEnrollment(tx.QueryRow(enrollmentSelect+` WHERE id = ? AND setup_secret_hash = ?`, p.ID, p.SetupSecretHash))
	if err != nil {
		return Enrollment{}, err
	}
	if e.Purpose != p.Purpose {
		return Enrollment{}, ErrEnrollmentConflict
	}
	if e.State == "completed" {
		if !p.Now.Before(e.ReceiptExpiresAt) {
			return Enrollment{}, ErrEnrollmentExpired
		}
		if e.PollingTokenHash == p.PollingTokenHash && e.RecoveryHash == p.RecoverySecretHash && e.DeviceID == p.DeviceID {
			return e, tx.Commit()
		}
		return Enrollment{}, ErrEnrollmentConflict
	}
	if !p.Now.Before(e.ExpiresAt) {
		return Enrollment{}, ErrEnrollmentExpired
	}

	deviceID := p.DeviceID
	if p.Purpose == "register" {
		// Invite expiry stops new reservations; accepted setup keeps its full window.
		res, err := tx.Exec(`UPDATE invites SET used_at=? WHERE reserved_enrollment_id=? AND used_at IS NULL AND revoked_at IS NULL`, p.Now, p.ID)
		if err != nil {
			return Enrollment{}, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return Enrollment{}, ErrInviteInvalid
		}
		var active int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM devices WHERE credential_version = ?`, CredentialVersionSelfService).Scan(&active); err != nil {
			return Enrollment{}, err
		}
		if active >= p.Limits.ActiveDevices {
			return Enrollment{}, ErrCapacity
		}
		deviceID = p.DeviceID
		if _, err := tx.Exec(`INSERT INTO devices(id, device_token_hash, recovery_secret_hash, credential_version, created_at, last_seen) VALUES (?, ?, ?, ?, ?, ?)`, deviceID, p.PollingTokenHash, p.RecoverySecretHash, CredentialVersionSelfService, p.Now, p.Now); err != nil {
			return Enrollment{}, fmt.Errorf("insert device: %w", err)
		}
	} else {
		var storedRecovery sql.NullString
		var version int
		if err := tx.QueryRow(`SELECT recovery_secret_hash, credential_version FROM devices WHERE id = ?`, deviceID).Scan(&storedRecovery, &version); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Enrollment{}, ErrNotFound
			}
			return Enrollment{}, err
		}
		if version != CredentialVersionSelfService || !storedRecovery.Valid || storedRecovery.String != p.RecoverySecretHash {
			return Enrollment{}, ErrNotFound
		}
		if _, err := tx.Exec(`DELETE FROM bookmarks WHERE device_id = ?`, deviceID); err != nil {
			return Enrollment{}, err
		}
		if _, err := tx.Exec(`UPDATE devices SET device_token_hash = ?, last_seen = ? WHERE id = ?`, p.PollingTokenHash, p.Now, deviceID); err != nil {
			return Enrollment{}, err
		}
	}

	if _, err := tx.Exec(`INSERT INTO bookmarks(secret_hash, device_id, label, created_at) VALUES (?, ?, 'owner', ?)`, e.OwnerSecretHash, deviceID, p.Now); err != nil {
		return Enrollment{}, fmt.Errorf("insert owner bookmark: %w", err)
	}
	if _, err := tx.Exec(`UPDATE enrollments SET state='completed', device_id=?, polling_token_hash=?, recovery_secret_hash=?, completed_at=?, receipt_expires_at=? WHERE id=?`, deviceID, p.PollingTokenHash, p.RecoverySecretHash, p.Now, p.ReceiptExpiresAt, p.ID); err != nil {
		return Enrollment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Enrollment{}, err
	}
	e.State, e.DeviceID, e.PollingTokenHash, e.RecoveryHash = "completed", deviceID, p.PollingTokenHash, p.RecoverySecretHash
	e.CompletedAt, e.ReceiptExpiresAt = p.Now, p.ReceiptExpiresAt
	return e, nil
}

func cleanupEnrollmentsTx(tx *sql.Tx, now time.Time) error {
	if _, err := tx.Exec(`DELETE FROM contact_attempts WHERE created_at <= ?`, now.Add(-time.Hour)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM enrollments WHERE (state='pending' AND expires_at <= ?) OR (state='completed' AND receipt_expires_at <= ?)`, now, now); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM enrollment_creation_events WHERE created_at <= ?`, now.Add(-time.Hour))
	return err
}

func (s *Store) CleanupEnrollments(now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := cleanupEnrollmentsTx(tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

const enrollmentSelect = `SELECT id, purpose, owner_secret_hash, setup_secret_hash, created_ip, created_at, expires_at, state, device_id, polling_token_hash, recovery_secret_hash, completed_at, receipt_expires_at FROM enrollments`

type rowScanner interface{ Scan(...any) error }

func scanEnrollment(row rowScanner) (Enrollment, error) {
	var e Enrollment
	var deviceID, pollHash, recoveryHash sql.NullString
	var completed, receipt sql.NullTime
	err := row.Scan(&e.ID, &e.Purpose, &e.OwnerSecretHash, &e.SetupSecretHash, &e.CreatedIP, &e.CreatedAt, &e.ExpiresAt, &e.State, &deviceID, &pollHash, &recoveryHash, &completed, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return Enrollment{}, ErrNotFound
	}
	if err != nil {
		return Enrollment{}, err
	}
	e.DeviceID, e.PollingTokenHash, e.RecoveryHash = deviceID.String, pollHash.String, recoveryHash.String
	if completed.Valid {
		e.CompletedAt = completed.Time
	}
	if receipt.Valid {
		e.ReceiptExpiresAt = receipt.Time
	}
	return e, nil
}

func getEnrollmentBySecretsTx(tx *sql.Tx, owner, setup, purpose string) (Enrollment, error) {
	return scanEnrollment(tx.QueryRow(enrollmentSelect+` WHERE owner_secret_hash=? AND setup_secret_hash=? AND purpose=?`, owner, setup, purpose))
}
