package cli_test

import (
	"errors"
	"testing"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/cli"
	"wakebox/relay/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateAndDeleteAdministrativeCredentials(t *testing.T) {
	s := newStore(t)
	dev, err := cli.CreateDevice(s, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(dev.DeviceID) != 19 || dev.Token == "" {
		t.Fatalf("device=%+v", dev)
	}
	if _, err := s.GetDeviceByTokenHash(auth.HashToken(dev.Token)); err != nil {
		t.Fatal(err)
	}
	bm, err := cli.CreateBookmark(s, dev.DeviceID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.DeleteBookmark(s, bm.Secret); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bookmark lookup=%v", err)
	}
	if err := cli.DeleteDevice(s, dev.DeviceID); err != nil {
		t.Fatal(err)
	}
}

func TestAdministrativeCommandsRejectUnknownRecords(t *testing.T) {
	s := newStore(t)
	if _, err := cli.CreateBookmark(s, "WB-0000000000000000", "missing"); err == nil {
		t.Fatal("bookmark created")
	}
	if err := cli.DeleteDevice(s, "WB-0000000000000000"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete=%v", err)
	}
}
