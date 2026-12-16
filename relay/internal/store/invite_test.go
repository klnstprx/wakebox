package store_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
	"wakebox/relay/internal/store"
)

func createInvited(t *testing.T, s *store.Store, p store.CreateEnrollmentParams) (store.Enrollment, error) {
	t.Helper()
	if p.Purpose == "register" {
		p.InviteHash = "invite-" + p.OwnerSecretHash
		exists, err := s.InviteExists(p.InviteHash)
		if err != nil {
			t.Fatal(err)
		}
		if !exists {
			if err := s.InsertInvite(p.InviteHash, p.Now, p.Now.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return s.CreateEnrollment(p)
}

func TestInviteReservationConsumptionAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invites.db")
	s, err := store.New(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	if err = s.InsertInvite("invite", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	p := store.CreateEnrollmentParams{ID: "first", Purpose: "register", InviteHash: "invite", OwnerSecretHash: "owner", SetupSecretHash: "setup", ClientIP: "one", Now: now, ExpiresAt: now.Add(time.Minute), RegistrationEnabled: true, Limits: limits}
	first, err := s.CreateEnrollment(p)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.CreateEnrollment(p); err != nil || first.ID != again.ID {
		t.Fatalf("retry: %v %v", again, err)
	}
	other := p
	other.ID = "second"
	other.OwnerSecretHash = "owner2"
	other.SetupSecretHash = "setup2"
	if _, err = s.CreateEnrollment(other); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("competing reservation: %v", err)
	}
	s.Close()
	s, err = store.New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := store.RedeemEnrollmentParams{ID: p.ID, Purpose: "register", SetupSecretHash: p.SetupSecretHash, DeviceID: "WB-0000000000000001", PollingTokenHash: "poll", RecoverySecretHash: "recovery", Now: now, ReceiptExpiresAt: now.Add(24 * time.Hour), Limits: limits}
	if _, err = s.RedeemEnrollment(r); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RedeemEnrollment(r); err != nil {
		t.Fatalf("retry redemption: %v", err)
	}
	other.Now = now.Add(25 * time.Hour)
	other.ExpiresAt = other.Now.Add(time.Minute)
	if _, err = s.CreateEnrollment(other); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("consumed invite reused: %v", err)
	}
}

func TestInviteExpiryReleaseAndRevocation(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	if err = s.InsertInvite("invite", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	p := store.CreateEnrollmentParams{ID: "first", Purpose: "register", InviteHash: "invite", OwnerSecretHash: "owner", SetupSecretHash: "setup", ClientIP: "one", Now: now, ExpiresAt: now.Add(time.Minute), RegistrationEnabled: true, Limits: limits}
	if _, err = s.CreateEnrollment(p); err != nil {
		t.Fatal(err)
	}
	p.ID = "next"
	p.OwnerSecretHash = "next-owner"
	p.SetupSecretHash = "next-setup"
	p.Now = now.Add(2 * time.Minute)
	p.ExpiresAt = p.Now.Add(time.Minute)
	if _, err = s.CreateEnrollment(p); err != nil {
		t.Fatalf("expired reservation not released: %v", err)
	}
	if err = s.RevokeInvite("invite", p.Now); err != nil {
		t.Fatal(err)
	}
	_, err = s.RedeemEnrollment(store.RedeemEnrollmentParams{ID: p.ID, Purpose: "register", SetupSecretHash: p.SetupSecretHash, DeviceID: "WB-0000000000000001", PollingTokenHash: "poll", RecoverySecretHash: "recovery", Now: p.Now, ReceiptExpiresAt: p.Now.Add(time.Hour), Limits: limits})
	if !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("revoked reservation redeemed: %v", err)
	}
	if err = s.InsertInvite("expired", now, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	p.InviteHash = "expired"
	p.ID = "expired-request"
	if _, err = s.CreateEnrollment(p); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("expired invite: %v", err)
	}
}

func TestConcurrentInviteReservationHasOneWinner(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	if err = s.InsertInvite("invite", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, id := range []string{"one", "two"} {
		go func(id string) {
			_, err := s.CreateEnrollment(store.CreateEnrollmentParams{ID: id, Purpose: "register", InviteHash: "invite", OwnerSecretHash: id, SetupSecretHash: id, ClientIP: id, Now: now, ExpiresAt: now.Add(time.Minute), RegistrationEnabled: true, Limits: store.DefaultEnrollmentLimits()})
			results <- err
		}(id)
	}
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, store.ErrInviteInvalid)) || (b == nil && errors.Is(a, store.ErrInviteInvalid))) {
		t.Fatalf("reservation results: %v %v", a, b)
	}
}

func TestAnonymousRecoveryCannotFillRegistrationPool(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	limits.PendingEnrollments = 10
	p := store.CreateEnrollmentParams{ID: "recover1", Purpose: "recover", OwnerSecretHash: "owner1", SetupSecretHash: "setup1", ClientIP: "one", Now: now, ExpiresAt: now.Add(time.Minute), Limits: limits}
	if _, err = s.CreateEnrollment(p); err != nil {
		t.Fatal(err)
	}
	p.ID, p.OwnerSecretHash, p.SetupSecretHash = "recover2", "owner2", "setup2"
	if _, err = s.CreateEnrollment(p); !errors.Is(err, store.ErrCapacity) {
		t.Fatalf("unbounded recovery: %v", err)
	}
	p.ID, p.Purpose, p.RegistrationEnabled = "register", "register", true
	if _, err = createInvited(t, s, p); err != nil {
		t.Fatalf("recovery blocked invited registration: %v", err)
	}
}

func TestInvalidInviteDoesNotWriteOrCleanup(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	limits := store.DefaultEnrollmentLimits()
	if err = s.InsertInvite("valid-invite", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	first := store.CreateEnrollmentParams{
		ID:                  "expired-pending",
		Purpose:             "register",
		InviteHash:          "valid-invite",
		OwnerSecretHash:     "owner1",
		SetupSecretHash:     "setup1",
		ClientIP:            "one",
		Now:                 now,
		ExpiresAt:           now.Add(time.Minute),
		RegistrationEnabled: true,
		Limits:              limits,
	}
	if _, err = s.CreateEnrollment(first); err != nil {
		t.Fatal(err)
	}

	later := now.Add(2 * time.Minute)
	bogus := store.CreateEnrollmentParams{
		ID:                  "bogus",
		Purpose:             "register",
		InviteHash:          "no-such-invite",
		OwnerSecretHash:     "owner-bogus",
		SetupSecretHash:     "setup-bogus",
		ClientIP:            "attacker",
		Now:                 later,
		ExpiresAt:           later.Add(time.Minute),
		RegistrationEnabled: true,
		Limits:              limits,
	}
	if _, err = s.CreateEnrollment(bogus); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("expected ErrInviteInvalid, got %v", err)
	}

	// An invalid invite must not trigger cleanupEnrollmentsTx, so the expired
	// pending enrollment row still exists (ErrEnrollmentExpired, not ErrNotFound).
	if _, err = s.GetEnrollmentForOwner(first.ID, first.OwnerSecretHash, later); !errors.Is(err, store.ErrEnrollmentExpired) {
		t.Fatalf("expired enrollment cleaned up by invalid invite: %v", err)
	}

	// A valid invite later releases the expired reservation via cleanup and succeeds.
	reused := first
	reused.ID = "reused"
	reused.OwnerSecretHash = "owner2"
	reused.SetupSecretHash = "setup2"
	reused.Now = later
	reused.ExpiresAt = later.Add(time.Minute)
	if _, err = s.CreateEnrollment(reused); err != nil {
		t.Fatalf("valid invite failed after invalid invite attempt: %v", err)
	}
}
