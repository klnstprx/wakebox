package store

import (
	"errors"
	"testing"
	"time"
)

// TestStore_PairingMigrationApplied verifies the 002_pairing.sql columns are
// usable AND that the Slice 2 hand-flashed device path (InsertDevice with a
// real device_token_hash, no factory_secret) still authenticates after the
// migration runs.
func TestStore_PairingMigrationApplied(t *testing.T) {
	s := newTestStore(t)

	// Slice 3 column write+read.
	pd := ProvisionedDevice{
		ID:            "WB-PAIR01",
		FactorySecret: "fs-raw-1",
		PairTokenHash: "pth-1",
		Label:         "Customer #1",
		CreatedAt:     time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC),
	}
	if err := s.InsertProvisionedDevice(pd); err != nil {
		t.Fatalf("InsertProvisionedDevice: %v", err)
	}

	// Slice 2 path continues to work for the existing author-flashed unit.
	s2 := Device{
		ID:              "WB-SLICE2",
		DeviceTokenHash: "real-hash-slice2",
		CreatedAt:       time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC),
	}
	if err := s.InsertDevice(s2); err != nil {
		t.Fatalf("InsertDevice (Slice 2 path): %v", err)
	}
	got, err := s.GetDeviceByTokenHash("real-hash-slice2")
	if err != nil {
		t.Fatalf("GetDeviceByTokenHash (Slice 2 path): %v", err)
	}
	if got.ID != s2.ID {
		t.Errorf("got.ID = %q, want %q", got.ID, s2.ID)
	}
}

func TestPairing_InsertProvisionedDevice(t *testing.T) {
	s := newTestStore(t)
	pd := ProvisionedDevice{
		ID:            "WB-PAIR02",
		FactorySecret: "fs-raw",
		PairTokenHash: "pth-2",
		Label:         "Smoke",
		CreatedAt:     time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC),
	}
	if err := s.InsertProvisionedDevice(pd); err != nil {
		t.Fatalf("InsertProvisionedDevice: %v", err)
	}

	// factory_secret round-trips.
	gotSecret, err := s.GetFactorySecret(pd.ID)
	if err != nil {
		t.Fatalf("GetFactorySecret: %v", err)
	}
	if gotSecret != pd.FactorySecret {
		t.Errorf("factory_secret = %q, want %q", gotSecret, pd.FactorySecret)
	}

	// device_token_hash sentinel must not authenticate any bearer token. The
	// sentinel contains a colon; HashToken outputs are 64 hex chars and never
	// match this shape, so a real device polling never collides.
	dev, err := s.GetDeviceByTokenHash(unpairedTokenHash(pd.ID))
	if err != nil {
		t.Fatalf("GetDeviceByTokenHash(sentinel): %v", err)
	}
	if dev.ID != pd.ID {
		t.Errorf("sentinel lookup landed on wrong device: %q", dev.ID)
	}
}

func TestPairing_ClaimAtomic_Success(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-CLAIM1", "fs-1", "pth-claim1")

	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	if err := s.ClaimDevice("WB-CLAIM1", "pth-claim1", "bm-hash-1", "phone", now); err != nil {
		t.Fatalf("ClaimDevice: %v", err)
	}

	// claimed_at is now set; bookmark exists; both must be visible.
	bm, err := s.GetBookmarkBySecretHash("bm-hash-1")
	if err != nil {
		t.Fatalf("GetBookmarkBySecretHash: %v", err)
	}
	if bm.DeviceID != "WB-CLAIM1" {
		t.Errorf("bookmark.DeviceID = %q, want WB-CLAIM1", bm.DeviceID)
	}
}

func TestPairing_ClaimAtomic_WrongToken(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-CLAIM2", "fs-2", "pth-claim2")

	err := s.ClaimDevice("WB-CLAIM2", "pth-WRONG", "bm-hash-wrong", "", time.Now())
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound (collapsed with unknown-device)", err)
	}

	// claimed_at must still be NULL (failed claim must not partially commit).
	// Re-attempt with correct token must succeed.
	if err := s.ClaimDevice("WB-CLAIM2", "pth-claim2", "bm-hash-correct", "", time.Now()); err != nil {
		t.Errorf("ClaimDevice (after failed attempt): %v", err)
	}
}

func TestPairing_ClaimAtomic_UnknownDevice(t *testing.T) {
	s := newTestStore(t)
	err := s.ClaimDevice("WB-NOPE", "any-hash", "any-bm", "", time.Now())
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestPairing_ClaimAtomic_AlreadyClaimed(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-CLAIM3", "fs-3", "pth-claim3")

	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	if err := s.ClaimDevice("WB-CLAIM3", "pth-claim3", "bm-hash-3a", "", now); err != nil {
		t.Fatalf("ClaimDevice (first): %v", err)
	}
	err := s.ClaimDevice("WB-CLAIM3", "pth-claim3", "bm-hash-3b", "", now.Add(time.Second))
	if !errors.Is(err, ErrAlreadyClaimed) {
		t.Errorf("second claim err = %v, want ErrAlreadyClaimed", err)
	}

	// Second bookmark must not have been inserted.
	if _, err := s.GetBookmarkBySecretHash("bm-hash-3b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second bookmark wrongly inserted: err=%v", err)
	}
}

func TestPairing_Pair_FirstTimeReplacesSentinel(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-PAIR03", "fs-3", "pth-3")

	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	if err := s.Pair("WB-PAIR03", "real-token-hash", 1779393100, now); err != nil {
		t.Fatalf("Pair: %v", err)
	}

	// Sentinel is gone; real hash authenticates.
	if _, err := s.GetDeviceByTokenHash(unpairedTokenHash("WB-PAIR03")); !errors.Is(err, ErrNotFound) {
		t.Errorf("sentinel still authenticates: err=%v", err)
	}
	if _, err := s.GetDeviceByTokenHash("real-token-hash"); err != nil {
		t.Errorf("real token doesn't authenticate: %v", err)
	}
}

func TestPairing_Pair_RejectsStaleTs(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-PAIR04", "fs-4", "pth-4")

	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	if err := s.Pair("WB-PAIR04", "tok-a", 1000, now); err != nil {
		t.Fatalf("Pair (initial): %v", err)
	}

	// Equal ts must be rejected (strictly monotonic, not just non-decreasing).
	if err := s.Pair("WB-PAIR04", "tok-b", 1000, now); !errors.Is(err, ErrStaleTs) {
		t.Errorf("Pair (ts == last): err=%v, want ErrStaleTs", err)
	}
	// Older ts must be rejected.
	if err := s.Pair("WB-PAIR04", "tok-c", 999, now); !errors.Is(err, ErrStaleTs) {
		t.Errorf("Pair (ts < last): err=%v, want ErrStaleTs", err)
	}

	// The original token must still authenticate (failed re-pair must not partially commit).
	got, err := s.GetDeviceByTokenHash("tok-a")
	if err != nil || got.ID != "WB-PAIR04" {
		t.Errorf("original token gone after rejected re-pair: dev=%+v err=%v", got, err)
	}
}

func TestPairing_Pair_RePairRevokesOldTokenAndBookmarks(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-PAIR05", "fs-5", "pth-5")

	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	// Provision → claim → first pair.
	if err := s.ClaimDevice("WB-PAIR05", "pth-5", "bm-old", "phone", now); err != nil {
		t.Fatalf("ClaimDevice: %v", err)
	}
	if err := s.Pair("WB-PAIR05", "tok-first", 1000, now); err != nil {
		t.Fatalf("Pair (first): %v", err)
	}

	// User holds reset → device boots fresh → re-pairs with newer ts.
	if err := s.Pair("WB-PAIR05", "tok-second", 2000, now.Add(time.Hour)); err != nil {
		t.Fatalf("Pair (re-pair): %v", err)
	}

	// Old token must no longer authenticate.
	if _, err := s.GetDeviceByTokenHash("tok-first"); !errors.Is(err, ErrNotFound) {
		t.Errorf("old token still authenticates: err=%v", err)
	}
	if _, err := s.GetDeviceByTokenHash("tok-second"); err != nil {
		t.Errorf("new token doesn't authenticate: %v", err)
	}
	// Old bookmark must be cascade-deleted.
	if _, err := s.GetBookmarkBySecretHash("bm-old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("old bookmark survived re-pair: err=%v", err)
	}
	// Factory data must survive (so the same QR can re-claim).
	gotSecret, err := s.GetFactorySecret("WB-PAIR05")
	if err != nil || gotSecret != "fs-5" {
		t.Errorf("factory_secret after re-pair: got=%q err=%v, want fs-5", gotSecret, err)
	}
	// claimed_at must have been cleared so the same QR can re-claim afterwards.
	if err := s.ClaimDevice("WB-PAIR05", "pth-5", "bm-new", "", now.Add(2*time.Hour)); err != nil {
		t.Errorf("re-claim after re-pair: %v, want nil (claimed_at should have been cleared)", err)
	}
}

func TestPairing_Pair_UnknownDevice(t *testing.T) {
	s := newTestStore(t)
	err := s.Pair("WB-NOPE", "tok", 1000, time.Now())
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestPairing_Pair_Slice2DeviceRejected(t *testing.T) {
	// A device inserted via the Slice 2 path (InsertDevice, no factory_secret)
	// must not be pair-able via Slice 3 — pair_token_hash is NULL.
	s := newTestStore(t)
	if err := s.InsertDevice(Device{
		ID:              "WB-SLICE2X",
		DeviceTokenHash: "tok-slice2",
		CreatedAt:       time.Now(),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}
	if err := s.Pair("WB-SLICE2X", "any", 1000, time.Now()); !errors.Is(err, ErrNotFound) {
		t.Errorf("Pair against Slice 2 device: err=%v, want ErrNotFound", err)
	}
}

func TestPairing_Pair_StampsLastSeen(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-PAIRSEEN", "fs-seen", "pth-seen")

	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	if err := s.Pair("WB-PAIRSEEN", "tok-seen", 1000, now); err != nil {
		t.Fatalf("Pair: %v", err)
	}

	// A freshly paired device must read "seen" the instant it pairs, so the
	// dashboard reads online before the device's first poll lands.
	got, err := s.GetDeviceByID("WB-PAIRSEEN")
	if err != nil {
		t.Fatalf("GetDeviceByID: %v", err)
	}
	if !got.LastSeen.Equal(now) {
		t.Errorf("LastSeen after first Pair = %v, want %v", got.LastSeen, now)
	}

	// Re-pair must also re-stamp last_seen with the re-pair instant.
	later := now.Add(time.Hour)
	if err := s.Pair("WB-PAIRSEEN", "tok-seen-2", 2000, later); err != nil {
		t.Fatalf("Pair (re-pair): %v", err)
	}
	got, err = s.GetDeviceByID("WB-PAIRSEEN")
	if err != nil {
		t.Fatalf("GetDeviceByID after re-pair: %v", err)
	}
	if !got.LastSeen.Equal(later) {
		t.Errorf("LastSeen after re-pair = %v, want %v", got.LastSeen, later)
	}
}

func TestPairing_PresenceByPairToken(t *testing.T) {
	s := newTestStore(t)
	mustProvision(t, s, "WB-PRES01", "fs-p1", "pth-pres1")

	// Never seen: a valid pair token resolves, but everSeen is false.
	lastSeen, everSeen, err := s.PresenceByPairToken("WB-PRES01", "pth-pres1")
	if err != nil {
		t.Fatalf("PresenceByPairToken (never seen): %v", err)
	}
	if everSeen {
		t.Errorf("everSeen = true, want false before any poll")
	}
	if !lastSeen.IsZero() {
		t.Errorf("lastSeen = %v, want zero before any poll", lastSeen)
	}

	// After a touch: everSeen true, timestamp round-trips.
	seen := time.Date(2026, 6, 1, 9, 30, 0, 0, time.UTC)
	if err := s.TouchLastSeen("WB-PRES01", seen); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	lastSeen, everSeen, err = s.PresenceByPairToken("WB-PRES01", "pth-pres1")
	if err != nil {
		t.Fatalf("PresenceByPairToken (after touch): %v", err)
	}
	if !everSeen {
		t.Errorf("everSeen = false, want true after TouchLastSeen")
	}
	if !lastSeen.Equal(seen) {
		t.Errorf("lastSeen = %v, want %v", lastSeen, seen)
	}

	// Wrong pair token: ErrNotFound (collapsed with unknown-device).
	if _, _, err := s.PresenceByPairToken("WB-PRES01", "pth-WRONG"); !errors.Is(err, ErrNotFound) {
		t.Errorf("PresenceByPairToken (wrong token) err = %v, want ErrNotFound", err)
	}

	// Unknown device: also ErrNotFound, same shape (anti-enumeration).
	if _, _, err := s.PresenceByPairToken("WB-NOPE", "anything"); !errors.Is(err, ErrNotFound) {
		t.Errorf("PresenceByPairToken (unknown device) err = %v, want ErrNotFound", err)
	}
}

func mustProvision(t *testing.T, s *Store, id, factorySecret, pairTokenHash string) {
	t.Helper()
	if err := s.InsertProvisionedDevice(ProvisionedDevice{
		ID:            id,
		FactorySecret: factorySecret,
		PairTokenHash: pairTokenHash,
		CreatedAt:     time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("seed provisioned device %s: %v", id, err)
	}
}
