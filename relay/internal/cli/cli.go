package cli

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

type CreatedDevice struct {
	DeviceID string
	Token    string // raw — show to user once, never stored plaintext
}

type CreatedBookmark struct {
	Secret string // raw — embed in URL
}

func CreateDevice(s *store.Store, label string) (CreatedDevice, error) {
	deviceID, err := newDeviceID()
	if err != nil {
		return CreatedDevice{}, fmt.Errorf("generate device id: %w", err)
	}
	token, err := newRandomToken()
	if err != nil {
		return CreatedDevice{}, fmt.Errorf("generate token: %w", err)
	}

	if err := s.InsertDevice(store.Device{
		ID:              deviceID,
		DeviceTokenHash: auth.HashToken(token),
		Label:           label,
		CreatedAt:       time.Now().UTC(),
	}); err != nil {
		return CreatedDevice{}, fmt.Errorf("insert device: %w", err)
	}
	return CreatedDevice{DeviceID: deviceID, Token: token}, nil
}

func CreateBookmark(s *store.Store, deviceID, label string) (CreatedBookmark, error) {
	if _, err := s.GetDeviceByID(deviceID); err != nil {
		return CreatedBookmark{}, fmt.Errorf("device %q: %w", deviceID, err)
	}
	secret, err := newRandomToken()
	if err != nil {
		return CreatedBookmark{}, fmt.Errorf("generate secret: %w", err)
	}
	if err := s.InsertBookmark(store.Bookmark{
		SecretHash: auth.HashToken(secret),
		DeviceID:   deviceID,
		Label:      label,
		CreatedAt:  time.Now().UTC(),
	}); err != nil {
		return CreatedBookmark{}, fmt.Errorf("insert bookmark: %w", err)
	}
	return CreatedBookmark{Secret: secret}, nil
}

func newDeviceID() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "WB-" + hex.EncodeToString(b[:]), nil
}

func newRandomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
