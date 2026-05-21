package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"

	"github.com/rs/zerolog"
)

// TestAcceptance_Slice2_PwaWakesViaBookmark exercises the full Slice 2 path
// against a real HTTP server: a goroutine acting as the ESP long-polls
// /v1/poll with a Bearer token while another goroutine acting as the PWA
// posts a wake against /d/<secret>/wake/<id>. The poll must return early
// with the target's MAC.
func TestAcceptance_Slice2_PwaWakesViaBookmark(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping acceptance test in -short mode")
	}

	const (
		rawToken  = "acceptance-device-token"
		rawSecret = "acceptance-bookmark-secret"
		deviceID  = "WB-ACCEPT"
		targetMAC = "AA:BB:CC:DD:EE:FF"
	)

	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	created := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	if err := s.InsertDevice(store.Device{
		ID:              deviceID,
		DeviceTokenHash: auth.HashToken(rawToken),
		CreatedAt:       created,
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}
	if err := s.InsertBookmark(store.Bookmark{
		SecretHash: auth.HashToken(rawSecret),
		DeviceID:   deviceID,
		CreatedAt:  created,
	}); err != nil {
		t.Fatalf("InsertBookmark: %v", err)
	}
	targetID, err := s.InsertTarget(store.Target{
		DeviceID:  deviceID,
		Label:     "Desktop",
		MAC:       targetMAC,
		CreatedAt: created,
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	q := queue.New()
	limiter := ratelimit.New(ratelimit.ProductionConfig())
	t.Cleanup(limiter.Close)
	srv := httptest.NewServer(api.NewRouter(q, s, 5*time.Second, zerolog.Nop(), limiter))
	t.Cleanup(srv.Close)

	// ESP-side: long-poll in a goroutine. The queue's per-device buffer makes
	// the wake-before-poll vs wake-after-poll ordering irrelevant; either path
	// proves the end-to-end handoff works.
	type pollResult struct {
		status int
		body   []byte
		err    error
	}
	pollCh := make(chan pollResult, 1)
	pollCtx, cancelPoll := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelPoll()
	go func() {
		req, _ := http.NewRequestWithContext(pollCtx, http.MethodGet, srv.URL+"/v1/poll", nil)
		req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+rawToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			pollCh <- pollResult{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		pollCh <- pollResult{status: resp.StatusCode, body: body, err: err}
	}()

	// PWA-side: post a wake. 100ms is enough for the poll goroutine to reach
	// q.Wait in the steady case; if it doesn't, the queue buffer catches it.
	time.Sleep(100 * time.Millisecond)
	wakeURL := srv.URL + "/d/" + rawSecret + "/wake/" + strconv.FormatInt(targetID, 10)
	wakeReq, _ := http.NewRequest(http.MethodPost, wakeURL, nil)
	wakeResp, err := http.DefaultClient.Do(wakeReq)
	if err != nil {
		t.Fatalf("POST wake: %v", err)
	}
	wakeResp.Body.Close()
	if wakeResp.StatusCode != http.StatusAccepted {
		t.Fatalf("wake status = %d, want 202", wakeResp.StatusCode)
	}

	select {
	case r := <-pollCh:
		if r.err != nil {
			t.Fatalf("poll: %v", r.err)
		}
		if r.status != http.StatusOK {
			t.Fatalf("poll status = %d, want 200; body=%q", r.status, r.body)
		}
		var decoded struct {
			Target string `json:"target"`
		}
		if err := json.Unmarshal(r.body, &decoded); err != nil {
			t.Fatalf("decode poll body: %v; body=%q", err, r.body)
		}
		if decoded.Target != targetMAC {
			t.Errorf("poll target = %q, want %q", decoded.Target, targetMAC)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("poll never returned")
	}
}
