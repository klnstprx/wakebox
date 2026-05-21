package cli_test

import (
	"strings"
	"testing"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/cli"
	"wakebox/relay/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateBookmark_PersistsAndReturnsSecret(t *testing.T) {
	s := newStore(t)

	dev, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}

	bm, err := cli.CreateBookmark(s, dev.DeviceID, "phone")
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if bm.Secret == "" {
		t.Fatal("returned Secret is empty")
	}

	// The returned raw secret must hash to a stored bookmark row pointing at the device.
	got, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret))
	if err != nil {
		t.Fatalf("GetBookmarkBySecretHash: %v", err)
	}
	if got.DeviceID != dev.DeviceID {
		t.Errorf("bookmark device-id = %q, want %q", got.DeviceID, dev.DeviceID)
	}
	if got.Label != "phone" {
		t.Errorf("bookmark label = %q, want %q", got.Label, "phone")
	}
}

func TestCreateBookmark_RejectsUnknownDevice(t *testing.T) {
	s := newStore(t)

	_, err := cli.CreateBookmark(s, "WB-NOTREAL", "phone")
	if err == nil {
		t.Error("CreateBookmark for unknown device returned no error")
	}
}

func TestCreateDevice_PersistsAndReturnsToken(t *testing.T) {
	s := newStore(t)

	res, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	if !strings.HasPrefix(res.DeviceID, "WB-") {
		t.Errorf("DeviceID = %q, want WB- prefix", res.DeviceID)
	}
	if res.Token == "" {
		t.Fatal("returned Token is empty")
	}

	// The returned raw token must hash to a stored device row.
	got, err := s.GetDeviceByTokenHash(auth.HashToken(res.Token))
	if err != nil {
		t.Fatalf("GetDeviceByTokenHash: %v", err)
	}
	if got.ID != res.DeviceID {
		t.Errorf("stored device ID = %q, want %q", got.ID, res.DeviceID)
	}
	if got.Label != "Living Room" {
		t.Errorf("stored label = %q, want %q", got.Label, "Living Room")
	}
}
