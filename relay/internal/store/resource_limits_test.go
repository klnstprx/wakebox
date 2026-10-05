package store_test

import (
	"errors"
	"testing"
	"time"

	"wakebox/relay/internal/store"
)

func TestTargetAndBookmarkLimitsReleaseAfterDeletion(t *testing.T) {
	s := newStoreForLimits(t)
	s.SetResourceLimits(1, 1)
	now := time.Now().UTC()
	if err := s.InsertDevice(store.Device{ID: "WB-0123456789abcdef", DeviceTokenHash: "token", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	targetID, err := s.InsertTarget(store.Target{DeviceID: "WB-0123456789abcdef", Label: "one", MAC: "AA", CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertTarget(store.Target{DeviceID: "WB-0123456789abcdef", Label: "two", MAC: "BB", CreatedAt: now}); !errors.Is(err, store.ErrCapacity) {
		t.Fatalf("target limit=%v", err)
	}
	if ok, err := s.DeleteTargetForDevice(targetID, "WB-0123456789abcdef"); err != nil || !ok {
		t.Fatalf("delete target ok=%v err=%v", ok, err)
	}
	if _, err := s.InsertTarget(store.Target{DeviceID: "WB-0123456789abcdef", Label: "two", MAC: "BB", CreatedAt: now}); err != nil {
		t.Fatalf("target after delete=%v", err)
	}

	if err := s.InsertBookmark(store.Bookmark{SecretHash: "one", DeviceID: "WB-0123456789abcdef", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertBookmark(store.Bookmark{SecretHash: "two", DeviceID: "WB-0123456789abcdef", CreatedAt: now}); !errors.Is(err, store.ErrCapacity) {
		t.Fatalf("bookmark limit=%v", err)
	}
	if ok, err := s.DeleteBookmark("one"); err != nil || !ok {
		t.Fatalf("delete bookmark ok=%v err=%v", ok, err)
	}
	if err := s.InsertBookmark(store.Bookmark{SecretHash: "two", DeviceID: "WB-0123456789abcdef", CreatedAt: now}); err != nil {
		t.Fatalf("bookmark after delete=%v", err)
	}
}

func newStoreForLimits(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
