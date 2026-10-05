package store

import (
	"database/sql"
	"errors"
	"time"
)

type Target struct {
	ID        int64
	DeviceID  string
	Label     string
	MAC       string
	CreatedAt time.Time
}

// GetTargetByIDForDevice returns the target only if it belongs to deviceID.
// A foreign or missing target both surface as ErrNotFound, so handlers can't
// distinguish "doesn't exist" from "not yours" — neither must leak.
func (s *Store) GetTargetByIDForDevice(id int64, deviceID string) (Target, error) {
	var t Target
	err := s.db.QueryRow(
		`SELECT id, device_id, label, mac, created_at FROM targets WHERE id = ? AND device_id = ?`,
		id, deviceID,
	).Scan(&t.ID, &t.DeviceID, &t.Label, &t.MAC, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Target{}, ErrNotFound
	}
	return t, err
}

func (s *Store) InsertTarget(t Target) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM targets WHERE device_id = ?`, t.DeviceID).Scan(&count); err != nil {
		return 0, err
	}
	if count >= s.targetLimit {
		return 0, ErrCapacity
	}
	res, err := tx.Exec(
		`INSERT INTO targets (device_id, label, mac, created_at) VALUES (?, ?, ?, ?)`,
		t.DeviceID, t.Label, t.MAC, t.CreatedAt,
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) ListTargetsByDevice(deviceID string) ([]Target, error) {
	rows, err := s.db.Query(
		`SELECT id, device_id, label, mac, created_at FROM targets WHERE device_id = ? ORDER BY id`,
		deviceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Target
	for rows.Next() {
		var t Target
		if err := rows.Scan(&t.ID, &t.DeviceID, &t.Label, &t.MAC, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteTargetForDevice deletes the target atomically only if it belongs to
// deviceID. Returns (true, nil) on success, (false, nil) if no row matched
// (missing or foreign). One query — no SELECT-then-DELETE race window.
func (s *Store) DeleteTargetForDevice(id int64, deviceID string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM targets WHERE id = ? AND device_id = ?`, id, deviceID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
