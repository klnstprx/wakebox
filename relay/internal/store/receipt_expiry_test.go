package store_test

import (
	"errors"
	"testing"
	"time"
	"wakebox/relay/internal/store"
)

func TestReceiptExpiryEnforcedWithoutCleanup(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	_, err = createInvited(t, s, store.CreateEnrollmentParams{ID: "enr-expiry", Purpose: "register", OwnerSecretHash: "owner", SetupSecretHash: "setup", ClientIP: "one", Now: now, ExpiresAt: now.Add(time.Minute), RegistrationEnabled: true, Limits: limits})
	if err != nil {
		t.Fatal(err)
	}
	p := store.RedeemEnrollmentParams{ID: "enr-expiry", Purpose: "register", SetupSecretHash: "setup", DeviceID: "WB-0123456789abcdef", PollingTokenHash: "poll", RecoverySecretHash: "recovery", Now: now, ReceiptExpiresAt: now.Add(24 * time.Hour), Limits: limits}
	if _, err = s.RedeemEnrollment(p); err != nil {
		t.Fatal(err)
	}
	p.Now = p.ReceiptExpiresAt
	if _, err = s.RedeemEnrollment(p); !errors.Is(err, store.ErrEnrollmentExpired) {
		t.Fatalf("expired retry: %v", err)
	}
	if _, err = s.GetDeviceByTokenHash("poll"); err != nil {
		t.Fatalf("expiry changed device: %v", err)
	}
}

func TestPendingEnrollmentsReserveReceiptCapacity(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	limits.CompletionReceipts = 1
	p := store.CreateEnrollmentParams{ID: "first", Purpose: "recover", OwnerSecretHash: "owner1", SetupSecretHash: "setup1", ClientIP: "one", Now: now, ExpiresAt: now.Add(time.Minute), Limits: limits}
	if _, err := createInvited(t, s, p); err != nil {
		t.Fatal(err)
	}
	p.ID, p.OwnerSecretHash, p.SetupSecretHash = "second", "owner2", "setup2"
	if _, err := createInvited(t, s, p); !errors.Is(err, store.ErrCapacity) {
		t.Fatalf("receipt reservation: %v", err)
	}
}
