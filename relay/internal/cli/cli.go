package cli

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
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

// ProvisionedDevice is the printable result of `relay provision-device`. The
// fields are shown to the operator once: FactorySecret is stored plaintext
// server-side (the pair endpoint needs the raw secret to verify HMACs), while
// PairToken is stored only as a hash. Operator transcribes both onto the
// device label (PairToken → QR) and into the firmware build (FactorySecret →
// WAKEBOX_FACTORY_SECRET env var consumed by the factory pio build).
type ProvisionedDevice struct {
	DeviceID      string
	FactorySecret string // raw, base64url — flashed into ESP32 NVS at factory time
	PairToken     string // raw, base64url — encoded in the QR sticker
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

// DeleteDevice removes a device and cascades to its bookmarks and targets.
// Returns an error wrapping store.ErrNotFound if no device matched.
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

// DeleteBookmark removes a single bookmark by its raw URL secret (not the hash).
// Returns an error wrapping store.ErrNotFound if no bookmark matched.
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

// ProvisionDevice generates the per-unit factory secrets and inserts the
// factory-time device row. The returned struct contains the raw values the
// operator must record (factory_secret for flashing, pair_token for the QR
// sticker). In the DB, factory_secret is stored plaintext (the pair endpoint
// needs the raw secret to verify HMACs); pair_token survives only as a hash.
func ProvisionDevice(s *store.Store, label string) (ProvisionedDevice, error) {
	deviceID, err := newDeviceID()
	if err != nil {
		return ProvisionedDevice{}, fmt.Errorf("generate device id: %w", err)
	}
	factorySecret, err := auth.NewToken()
	if err != nil {
		return ProvisionedDevice{}, fmt.Errorf("generate factory secret: %w", err)
	}
	pairToken, err := auth.NewToken()
	if err != nil {
		return ProvisionedDevice{}, fmt.Errorf("generate pair token: %w", err)
	}

	if err := s.InsertProvisionedDevice(store.ProvisionedDevice{
		ID:            deviceID,
		FactorySecret: factorySecret,
		PairTokenHash: auth.HashToken(pairToken),
		Label:         label,
		CreatedAt:     time.Now().UTC(),
	}); err != nil {
		return ProvisionedDevice{}, fmt.Errorf("insert provisioned device: %w", err)
	}
	return ProvisionedDevice{
		DeviceID:      deviceID,
		FactorySecret: factorySecret,
		PairToken:     pairToken,
	}, nil
}

// SetupURL is the URL encoded in the device's QR sticker and printed in the
// provisioning block: it carries the device_id and the one-time pair_token so
// scanning it opens the claim flow. Both the printed text and the QR derive
// from this one function, so they can never drift apart. It carries no secret
// beyond the pair_token (never the factory_secret).
func SetupURL(p ProvisionedDevice, baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/setup?id=" + p.DeviceID + "&pair=" + p.PairToken
}

// FormatProvisioned returns the operator-facing block printed after a
// successful provision. baseURL becomes the QR target (e.g. https://wakebox.tech).
// The flash command passes device_id and factory_secret via environment
// variables; platformio.ini's ${sysenv.*} interpolation turns them into the
// C-string macros the firmware seeds NVS from. The single quotes are
// belt-and-braces — the values are base64url and already shell-safe.
func FormatProvisioned(p ProvisionedDevice, baseURL string) string {
	return fmt.Sprintf(
		"device_id:       %s\n"+
			"factory_secret:  %s  (keep secret; flashed into the device only)\n"+
			"pair_token:      %s  (encoded in the QR sticker)\n"+
			"\n"+
			"QR URL (encode as a QR code on the device label):\n"+
			"  %s\n"+
			"\n"+
			"To flash this unit (run from the firmware/ directory):\n"+
			"  env WAKEBOX_DEVICE_ID='%s' WAKEBOX_FACTORY_SECRET='%s' pio run -e factory -t upload\n",
		p.DeviceID, p.FactorySecret, p.PairToken,
		SetupURL(p, baseURL),
		p.DeviceID, p.FactorySecret,
	)
}

func CreateBookmark(s *store.Store, deviceID, label string) (CreatedBookmark, error) {
	if _, err := s.GetDeviceByID(deviceID); err != nil {
		return CreatedBookmark{}, fmt.Errorf("device %q: %w", deviceID, err)
	}
	secret, err := auth.NewToken()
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
