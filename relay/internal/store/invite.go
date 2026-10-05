package store

import (
	"database/sql"
	"errors"
	"time"
)

var ErrInviteInvalid = errors.New("invite invalid or unavailable")

func (s *Store) InsertInvite(hash string, now, expires time.Time) error {
	if hash == "" || !expires.After(now) {
		return ErrInviteInvalid
	}
	_, err := s.db.Exec(`INSERT INTO invites(secret_hash, created_at, expires_at) VALUES (?, ?, ?)`, hash, now, expires)
	return err
}

func (s *Store) InviteExists(hash string) (bool, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM invites WHERE secret_hash=?`, hash).Scan(&count)
	return count != 0, err
}

func (s *Store) RevokeInvite(hash string, now time.Time) error {
	res, err := s.db.Exec(`UPDATE invites SET revoked_at=? WHERE secret_hash=? AND used_at IS NULL`, now, hash)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func checkInviteTx(tx *sql.Tx, hash string, now time.Time) error {
	var available int
	err := tx.QueryRow(`SELECT COUNT(*) FROM invites WHERE secret_hash=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at>? AND reserved_enrollment_id IS NULL`, hash, now).Scan(&available)
	if err != nil {
		return err
	}
	if available != 1 {
		return ErrInviteInvalid
	}
	return nil
}

// Only submission timestamps and IPs are stored, never email or message text.
func (s *Store) AllowContact(ip string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DELETE FROM contact_attempts WHERE created_at<=?`, now.Add(-time.Hour)); err != nil {
		return err
	}
	var total, local int
	if err = tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN client_ip=? THEN 1 ELSE 0 END),0) FROM contact_attempts`, ip).Scan(&total, &local); err != nil {
		return err
	}
	if total >= 30 || local >= 3 {
		return ErrRateLimited
	}
	if _, err = tx.Exec(`INSERT INTO contact_attempts(client_ip,created_at) VALUES (?,?)`, ip, now); err != nil {
		return err
	}
	return tx.Commit()
}
