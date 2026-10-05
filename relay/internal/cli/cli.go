package cli

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

type CreatedDevice struct{ DeviceID, Token string }
type CreatedBookmark struct{ Secret string }

func CreateInvite(s *store.Store, lifetime time.Duration) (string, error) {
	if lifetime <= 0 || lifetime > 90*24*time.Hour {
		return "", fmt.Errorf("invite lifetime must be positive and at most 90 days")
	}
	code, err := auth.NewToken()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	if err := s.InsertInvite(auth.HashToken(code), now, now.Add(lifetime)); err != nil {
		return "", err
	}
	return code, nil
}

func CreateDevice(s *store.Store, label string) (CreatedDevice, error) {
	deviceID, err := newDeviceID()
	if err != nil {
		return CreatedDevice{}, fmt.Errorf("generate device id: %w", err)
	}
	token, err := auth.NewToken()
	if err != nil {
		return CreatedDevice{}, fmt.Errorf("generate token: %w", err)
	}
	if err := s.InsertDevice(store.Device{ID: deviceID, DeviceTokenHash: auth.HashToken(token), Label: label, CreatedAt: time.Now().UTC()}); err != nil {
		return CreatedDevice{}, fmt.Errorf("insert device: %w", err)
	}
	return CreatedDevice{DeviceID: deviceID, Token: token}, nil
}

func CreateBookmark(s *store.Store, deviceID, label string) (CreatedBookmark, error) {
	if _, err := s.GetDeviceByID(deviceID); err != nil {
		return CreatedBookmark{}, fmt.Errorf("device %q: %w", deviceID, err)
	}
	secret, err := auth.NewToken()
	if err != nil {
		return CreatedBookmark{}, fmt.Errorf("generate secret: %w", err)
	}
	if err := s.InsertBookmark(store.Bookmark{SecretHash: auth.HashToken(secret), DeviceID: deviceID, Label: label, CreatedAt: time.Now().UTC()}); err != nil {
		return CreatedBookmark{}, fmt.Errorf("insert bookmark: %w", err)
	}
	return CreatedBookmark{Secret: secret}, nil
}

func DeleteDevice(s *store.Store, deviceID string) error {
	deleted, err := s.DeleteDevice(deviceID)
	if err != nil {
		return fmt.Errorf("delete device: %w", err)
	}
	if !deleted {
		return fmt.Errorf("device %q: %w", deviceID, store.ErrNotFound)
	}
	return nil
}

func DeleteBookmark(s *store.Store, rawSecret string) error {
	deleted, err := s.DeleteBookmark(auth.HashToken(rawSecret))
	if err != nil {
		return fmt.Errorf("delete bookmark: %w", err)
	}
	if !deleted {
		return fmt.Errorf("bookmark: %w", store.ErrNotFound)
	}
	return nil
}

func newDeviceID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "WB-" + hex.EncodeToString(b[:]), nil
}
