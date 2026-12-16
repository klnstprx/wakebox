package store_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

func TestPendingCapacityIsTransactionalUnderConcurrency(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	limits.PendingEnrollments = 1
	results := make(chan error, 2)
	for _, id := range []string{"enr-one", "enr-two"} {
		go func(id string) {
			_, err := createInvited(t, s, store.CreateEnrollmentParams{ID: id, Purpose: "register", OwnerSecretHash: "owner-" + id, SetupSecretHash: "setup-" + id, ClientIP: id, Now: now, ExpiresAt: now.Add(time.Minute), RegistrationEnabled: true, Limits: limits})
			results <- err
		}(id)
	}
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, store.ErrCapacity)) || (b == nil && errors.Is(a, store.ErrCapacity))) {
		t.Fatalf("results=(%v,%v)", a, b)
	}
}

func TestPendingRegistrationReservesDeviceCapacity(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	limits.ActiveDevices = 1
	base := store.CreateEnrollmentParams{Purpose: "register", ClientIP: "one", Now: now, ExpiresAt: now.Add(time.Minute), RegistrationEnabled: true, Limits: limits}
	base.ID, base.OwnerSecretHash, base.SetupSecretHash = "enr-one", "owner-one", "setup-one"
	if _, err := createInvited(t, s, base); err != nil {
		t.Fatal(err)
	}
	base.ID, base.OwnerSecretHash, base.SetupSecretHash, base.ClientIP = "enr-two", "owner-two", "setup-two", "two"
	if _, err := createInvited(t, s, base); !errors.Is(err, store.ErrCapacity) {
		t.Fatalf("second reservation=%v", err)
	}
}

func TestEnrollmentReceiptSurvivesProcessRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wakebox.db")
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	owner, setup, polling, recovery := "owner", "setup", "polling", "recovery"
	create := func(s *store.Store) {
		_, err := createInvited(t, s, store.CreateEnrollmentParams{ID: "enr-restart", Purpose: "register", OwnerSecretHash: auth.HashToken(owner), SetupSecretHash: auth.HashToken(setup), ClientIP: "127.0.0.1", Now: now, ExpiresAt: now.Add(30 * time.Minute), RegistrationEnabled: true, Limits: store.DefaultEnrollmentLimits()})
		if err != nil {
			t.Fatal(err)
		}
	}
	redeem := func(s *store.Store) store.Enrollment {
		e, err := s.RedeemEnrollment(store.RedeemEnrollmentParams{ID: "enr-restart", Purpose: "register", SetupSecretHash: auth.HashToken(setup), DeviceID: "WB-0123456789abcdef", PollingTokenHash: auth.HashToken(polling), RecoverySecretHash: auth.HashToken(recovery), Now: now, ReceiptExpiresAt: now.Add(24 * time.Hour), Limits: store.DefaultEnrollmentLimits()})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	s, err := store.New(path)
	if err != nil {
		t.Fatal(err)
	}
	create(s)
	first := redeem(s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = store.New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	second := redeem(s)
	if first.DeviceID != second.DeviceID || second.State != "completed" {
		t.Fatalf("receipt after restart=%+v", second)
	}
}

func TestLegacyDeviceRecordRemainsButCannotAuthenticate(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	legacy := store.Device{ID: "WB-LEGACY00000000", DeviceTokenHash: auth.HashToken("legacy"), CredentialVersion: 1, CreatedAt: time.Now()}
	if err := s.InsertDevice(legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDeviceByID(legacy.ID); err != nil {
		t.Fatalf("legacy row removed: %v", err)
	}
	if _, err := s.GetDeviceByTokenHash(legacy.DeviceTokenHash); err != store.ErrNotFound {
		t.Fatalf("legacy authenticated: %v", err)
	}
}

func TestDeleteDevice_WithCompletedEnrollmentReceipt(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	if _, err := createInvited(t, s, store.CreateEnrollmentParams{
		ID:                  "enr-delete",
		Purpose:             "register",
		OwnerSecretHash:     auth.HashToken("owner"),
		SetupSecretHash:     auth.HashToken("setup"),
		ClientIP:            "127.0.0.1",
		Now:                 now,
		ExpiresAt:           now.Add(30 * time.Minute),
		RegistrationEnabled: true,
		Limits:              store.DefaultEnrollmentLimits(),
	}); err != nil {
		t.Fatal(err)
	}
	const devID = "WB-delete00000001"
	if _, err := s.RedeemEnrollment(store.RedeemEnrollmentParams{
		ID:                 "enr-delete",
		Purpose:            "register",
		SetupSecretHash:    auth.HashToken("setup"),
		DeviceID:           devID,
		PollingTokenHash:   auth.HashToken("poll"),
		RecoverySecretHash: auth.HashToken("rec"),
		Now:                now,
		ReceiptExpiresAt:   now.Add(24 * time.Hour),
		Limits:             store.DefaultEnrollmentLimits(),
	}); err != nil {
		t.Fatal(err)
	}
	deleted, err := s.DeleteDevice(devID)
	if err != nil || !deleted {
		t.Fatalf("DeleteDevice = (%v, %v), want (true, nil)", deleted, err)
	}
	if _, err := s.GetDeviceByID(devID); err != store.ErrNotFound {
		t.Fatalf("device still exists after delete: %v", err)
	}
}
