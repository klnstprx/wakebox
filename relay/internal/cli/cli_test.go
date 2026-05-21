package cli_test

import (
	"errors"
	"strings"
	"testing"
	"time"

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

func TestDeleteBookmark_InvalidatesURL(t *testing.T) {
	s := newStore(t)

	dev, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	bm, err := cli.CreateBookmark(s, dev.DeviceID, "phone")
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}

	if err := cli.DeleteBookmark(s, bm.Secret); err != nil {
		t.Fatalf("DeleteBookmark: %v", err)
	}

	// Lookup by the original hash must now miss — proving the bookmark URL
	// is dead (api.WithBookmark resolves via this same lookup).
	if _, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bookmark still resolvable: err=%v", err)
	}

	// Parent device must remain — bookmark-delete must not cascade upward.
	if _, err := s.GetDeviceByID(dev.DeviceID); err != nil {
		t.Errorf("device wrongly removed by bookmark delete: %v", err)
	}

	// Re-delete must surface ErrNotFound, not silently succeed.
	if err := cli.DeleteBookmark(s, bm.Secret); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("re-delete err = %v, want wraps ErrNotFound", err)
	}
}

func TestDeleteDevice_CascadesToBookmarksAndTargets(t *testing.T) {
	s := newStore(t)

	dev, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	bm, err := cli.CreateBookmark(s, dev.DeviceID, "phone")
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if _, err := s.InsertTarget(store.Target{
		DeviceID:  dev.DeviceID,
		Label:     "Desktop",
		MAC:       "AA:BB:CC:DD:EE:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	if err := cli.DeleteDevice(s, dev.DeviceID); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}

	if _, err := s.GetDeviceByID(dev.DeviceID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("device still present: err=%v", err)
	}
	if _, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bookmark not cascaded: err=%v", err)
	}
	if got, _ := s.ListTargetsByDevice(dev.DeviceID); len(got) != 0 {
		t.Errorf("targets not cascaded: %+v", got)
	}

	if err := cli.DeleteDevice(s, dev.DeviceID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("re-delete err = %v, want wraps ErrNotFound", err)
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
