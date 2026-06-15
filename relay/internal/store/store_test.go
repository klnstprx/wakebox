package store

import (
	"errors"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(":memory:")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStore_OpensInMemory(t *testing.T) {
	s := newTestStore(t)
	if err := s.Ping(); err != nil {
		t.Errorf("Ping: %v", err)
	}
}

func TestDevices_GetByTokenHash(t *testing.T) {
	s := newTestStore(t)

	want := Device{
		ID:              "WB-AAAAAA",
		DeviceTokenHash: "token-hash-xyz",
		Label:           "NAS",
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}
	if err := s.InsertDevice(want); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}

	got, err := s.GetDeviceByTokenHash("token-hash-xyz")
	if err != nil {
		t.Fatalf("GetDeviceByTokenHash: %v", err)
	}
	if got.ID != want.ID {
		t.Errorf("got.ID = %q, want %q", got.ID, want.ID)
	}
}

func TestDevices_GetByTokenHash_NotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetDeviceByTokenHash("nonexistent")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestBookmarks_InsertAndGetBySecretHash(t *testing.T) {
	s := newTestStore(t)
	mustInsertDevice(t, s, "WB-DEAD01")

	want := Bookmark{
		SecretHash: "bookmark-hash-1",
		DeviceID:   "WB-DEAD01",
		Label:      "phone",
		CreatedAt:  time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}
	if err := s.InsertBookmark(want); err != nil {
		t.Fatalf("InsertBookmark: %v", err)
	}

	got, err := s.GetBookmarkBySecretHash("bookmark-hash-1")
	if err != nil {
		t.Fatalf("GetBookmarkBySecretHash: %v", err)
	}
	if got.SecretHash != want.SecretHash || got.DeviceID != want.DeviceID || got.Label != want.Label {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestTargets_ListByDevice(t *testing.T) {
	s := newTestStore(t)
	mustInsertDevice(t, s, "WB-DEAD02")
	mustInsertDevice(t, s, "WB-OTHER1")

	created := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	if _, err := s.InsertTarget(Target{DeviceID: "WB-DEAD02", Label: "Desktop", MAC: "AA:AA:AA:AA:AA:AA", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}
	if _, err := s.InsertTarget(Target{DeviceID: "WB-DEAD02", Label: "NAS", MAC: "BB:BB:BB:BB:BB:BB", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}
	// Foreign device's target must not leak.
	if _, err := s.InsertTarget(Target{DeviceID: "WB-OTHER1", Label: "Other", MAC: "CC:CC:CC:CC:CC:CC", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	got, err := s.ListTargetsByDevice("WB-DEAD02")
	if err != nil {
		t.Fatalf("ListTargetsByDevice: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if got[0].Label != "Desktop" || got[1].Label != "NAS" {
		t.Errorf("order wrong: got %q, %q; want Desktop, NAS", got[0].Label, got[1].Label)
	}
}

func TestTargets_GetByIDForDevice(t *testing.T) {
	s := newTestStore(t)
	mustInsertDevice(t, s, "WB-OWNER1")
	mustInsertDevice(t, s, "WB-OTHER1")

	created := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	ownID, err := s.InsertTarget(Target{DeviceID: "WB-OWNER1", Label: "Mine", MAC: "AA:AA:AA:AA:AA:AA", CreatedAt: created})
	if err != nil {
		t.Fatalf("InsertTarget(own): %v", err)
	}
	otherID, err := s.InsertTarget(Target{DeviceID: "WB-OTHER1", Label: "Theirs", MAC: "BB:BB:BB:BB:BB:BB", CreatedAt: created})
	if err != nil {
		t.Fatalf("InsertTarget(other): %v", err)
	}

	// Own target — found.
	if _, err := s.GetTargetByIDForDevice(ownID, "WB-OWNER1"); err != nil {
		t.Errorf("own target lookup err=%v, want nil", err)
	}

	// Foreign target — must be ErrNotFound, not a different error class.
	// Both "doesn't exist" and "not yours" collapse to the same response so the
	// handler can't accidentally leak existence.
	if _, err := s.GetTargetByIDForDevice(otherID, "WB-OWNER1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign target lookup err=%v, want ErrNotFound", err)
	}

	// Truly missing — also ErrNotFound.
	if _, err := s.GetTargetByIDForDevice(999999, "WB-OWNER1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing target lookup err=%v, want ErrNotFound", err)
	}
}

func TestTargets_DeleteForDevice(t *testing.T) {
	s := newTestStore(t)
	mustInsertDevice(t, s, "WB-DEAD03")
	mustInsertDevice(t, s, "WB-OTHER")

	id, err := s.InsertTarget(Target{
		DeviceID:  "WB-DEAD03",
		Label:     "Desktop",
		MAC:       "AA:AA:AA:AA:AA:AA",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	// Foreign device must not be able to delete: returns (false, nil), row stays.
	if deleted, err := s.DeleteTargetForDevice(id, "WB-OTHER"); err != nil || deleted {
		t.Fatalf("foreign delete: got (%v, %v), want (false, nil)", deleted, err)
	}
	if got, _ := s.ListTargetsByDevice("WB-DEAD03"); len(got) != 1 {
		t.Fatalf("target removed by foreign delete: %+v", got)
	}

	// Owner delete: returns (true, nil), row gone.
	if deleted, err := s.DeleteTargetForDevice(id, "WB-DEAD03"); err != nil || !deleted {
		t.Fatalf("owner delete: got (%v, %v), want (true, nil)", deleted, err)
	}
	if got, _ := s.ListTargetsByDevice("WB-DEAD03"); len(got) != 0 {
		t.Errorf("target remained after owner delete: %+v", got)
	}

	// Re-delete of a now-missing id: returns (false, nil), no error.
	if deleted, err := s.DeleteTargetForDevice(id, "WB-DEAD03"); err != nil || deleted {
		t.Errorf("re-delete: got (%v, %v), want (false, nil)", deleted, err)
	}
}

func TestDevices_TouchLastSeen_RoundTrips(t *testing.T) {
	s := newTestStore(t)

	if err := s.InsertDevice(Device{
		ID:              "WB-SEEN01",
		DeviceTokenHash: "tok-seen",
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}

	// A freshly inserted device has never been seen: last_seen is the zero value.
	got, err := s.GetDeviceByID("WB-SEEN01")
	if err != nil {
		t.Fatalf("GetDeviceByID: %v", err)
	}
	if !got.LastSeen.IsZero() {
		t.Errorf("LastSeen before TouchLastSeen = %v, want zero", got.LastSeen)
	}

	seen := time.Date(2026, 6, 1, 9, 30, 0, 0, time.UTC)
	if err := s.TouchLastSeen("WB-SEEN01", seen); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}

	got, err = s.GetDeviceByID("WB-SEEN01")
	if err != nil {
		t.Fatalf("GetDeviceByID after touch: %v", err)
	}
	if !got.LastSeen.Equal(seen) {
		t.Errorf("LastSeen = %v, want %v", got.LastSeen, seen)
	}
}

func mustInsertDevice(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := s.InsertDevice(Device{
		ID:              id,
		DeviceTokenHash: "tok-" + id,
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("seed device %s: %v", id, err)
	}
}

func TestDevices_Delete_CascadesToBookmarksAndTargets(t *testing.T) {
	s := newTestStore(t)
	mustInsertDevice(t, s, "WB-CASC01")
	mustInsertDevice(t, s, "WB-KEEP01")

	created := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	if err := s.InsertBookmark(Bookmark{SecretHash: "bm-casc", DeviceID: "WB-CASC01", CreatedAt: created}); err != nil {
		t.Fatalf("InsertBookmark: %v", err)
	}
	if _, err := s.InsertTarget(Target{DeviceID: "WB-CASC01", Label: "Desktop", MAC: "AA:AA:AA:AA:AA:AA", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}
	// A second device's bookmark + target must survive the cascade.
	if err := s.InsertBookmark(Bookmark{SecretHash: "bm-keep", DeviceID: "WB-KEEP01", CreatedAt: created}); err != nil {
		t.Fatalf("InsertBookmark (keep): %v", err)
	}
	if _, err := s.InsertTarget(Target{DeviceID: "WB-KEEP01", Label: "NAS", MAC: "BB:BB:BB:BB:BB:BB", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget (keep): %v", err)
	}

	deleted, err := s.DeleteDevice("WB-CASC01")
	if err != nil || !deleted {
		t.Fatalf("DeleteDevice: got (%v, %v), want (true, nil)", deleted, err)
	}

	if _, err := s.GetDeviceByID("WB-CASC01"); !errors.Is(err, ErrNotFound) {
		t.Errorf("device still present: err=%v", err)
	}
	if _, err := s.GetBookmarkBySecretHash("bm-casc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("cascaded bookmark still present: err=%v", err)
	}
	if got, _ := s.ListTargetsByDevice("WB-CASC01"); len(got) != 0 {
		t.Errorf("cascaded targets still present: %+v", got)
	}

	if _, err := s.GetBookmarkBySecretHash("bm-keep"); err != nil {
		t.Errorf("other device's bookmark was wrongly removed: %v", err)
	}
	if got, _ := s.ListTargetsByDevice("WB-KEEP01"); len(got) != 1 {
		t.Errorf("other device's targets were wrongly removed: %+v", got)
	}
}

func TestDevices_Delete_NotFound(t *testing.T) {
	s := newTestStore(t)
	if deleted, err := s.DeleteDevice("WB-MISSING"); err != nil || deleted {
		t.Errorf("DeleteDevice on missing id: got (%v, %v), want (false, nil)", deleted, err)
	}
}

func TestBookmarks_Delete(t *testing.T) {
	s := newTestStore(t)
	mustInsertDevice(t, s, "WB-BMDEL")
	created := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	if err := s.InsertBookmark(Bookmark{SecretHash: "bm-del", DeviceID: "WB-BMDEL", CreatedAt: created}); err != nil {
		t.Fatalf("InsertBookmark: %v", err)
	}

	deleted, err := s.DeleteBookmark("bm-del")
	if err != nil || !deleted {
		t.Fatalf("DeleteBookmark: got (%v, %v), want (true, nil)", deleted, err)
	}
	if _, err := s.GetBookmarkBySecretHash("bm-del"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bookmark still present: err=%v", err)
	}
	// Device must remain.
	if _, err := s.GetDeviceByID("WB-BMDEL"); err != nil {
		t.Errorf("device was wrongly removed: %v", err)
	}

	// Re-delete returns (false, nil).
	if deleted, err := s.DeleteBookmark("bm-del"); err != nil || deleted {
		t.Errorf("re-delete: got (%v, %v), want (false, nil)", deleted, err)
	}
}

func TestBookmarks_Delete_NotFound(t *testing.T) {
	s := newTestStore(t)
	if deleted, err := s.DeleteBookmark("nonexistent"); err != nil || deleted {
		t.Errorf("DeleteBookmark on missing hash: got (%v, %v), want (false, nil)", deleted, err)
	}
}

func TestDevices_InsertAndGetByID(t *testing.T) {
	s := newTestStore(t)

	want := Device{
		ID:              "WB-7f3a92c1",
		DeviceTokenHash: "hash-abc",
		Label:           "Living Room",
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}
	if err := s.InsertDevice(want); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}

	got, err := s.GetDeviceByID("WB-7f3a92c1")
	if err != nil {
		t.Fatalf("GetDeviceByID: %v", err)
	}
	if got.ID != want.ID || got.DeviceTokenHash != want.DeviceTokenHash || got.Label != want.Label {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
}
