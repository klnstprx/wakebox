package store

import (
	"database/sql"
	"errors"
	"time"
)

type Bookmark struct {
	SecretHash string
	DeviceID   string
	Label      string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

func (s *Store) InsertBookmark(b Bookmark) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM bookmarks WHERE device_id = ?`, b.DeviceID).Scan(&count); err != nil {
		return err
	}
	if count >= s.bookmarkLimit {
		return ErrCapacity
	}
	if _, err = tx.Exec(
		`INSERT INTO bookmarks (secret_hash, device_id, label, created_at) VALUES (?, ?, ?, ?)`,
		b.SecretHash, b.DeviceID, b.Label, b.CreatedAt,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteBookmark removes a bookmark by its secret hash. Returns (true, nil)
// on success, (false, nil) if no row matched.
func (s *Store) DeleteBookmark(secretHash string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM bookmarks WHERE secret_hash = ?`, secretHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) TouchBookmark(secretHash string) error {
	_, err := s.db.Exec(
		`UPDATE bookmarks SET last_used_at = ? WHERE secret_hash = ?`,
		time.Now().UTC(), secretHash,
	)
	return err
}

func (s *Store) GetBookmarkBySecretHash(secretHash string) (Bookmark, error) {
	var (
		b          Bookmark
		label      sql.NullString
		lastUsedAt sql.NullTime
	)
	err := s.db.QueryRow(
		`SELECT secret_hash, device_id, label, created_at, last_used_at FROM bookmarks WHERE secret_hash = ?`,
		secretHash,
	).Scan(&b.SecretHash, &b.DeviceID, &label, &b.CreatedAt, &lastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Bookmark{}, ErrNotFound
	}
	if err != nil {
		return Bookmark{}, err
	}
	b.Label = label.String
	if lastUsedAt.Valid {
		b.LastUsedAt = lastUsedAt.Time
	}
	return b, nil
}
