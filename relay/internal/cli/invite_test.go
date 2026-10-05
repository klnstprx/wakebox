package cli_test

import (
	"testing"
	"time"
	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/cli"
	"wakebox/relay/internal/store"
)

func TestCreateInviteStoresHashAndChecksLifetime(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	code, err := cli.CreateInvite(s, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 43 {
		t.Fatalf("unexpected token length: %d", len(code))
	}
	if exists, err := s.InviteExists(auth.HashToken(code)); err != nil || !exists {
		t.Fatalf("hash missing: %v", err)
	}
	if exists, err := s.InviteExists(code); err != nil || exists {
		t.Fatalf("raw code stored: %v", err)
	}
	if _, err := cli.CreateInvite(s, 0); err == nil {
		t.Fatal("zero lifetime accepted")
	}
}
