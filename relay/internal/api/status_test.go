package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/queue"
)

// --- Item 1: poll stamps last_seen; dashboard pill reflects presence ---

func TestPollHandler_StampsLastSeen(t *testing.T) {
	f := newFixture(t)

	// Before any poll, the seeded device has never been seen.
	dev, err := f.store.GetDeviceByID(deviceID)
	if err != nil {
		t.Fatalf("GetDeviceByID: %v", err)
	}
	if !dev.LastSeen.IsZero() {
		t.Fatalf("LastSeen before poll = %v, want zero", dev.LastSeen)
	}

	// A poll with no queued command times out at 204 — but must still have
	// stamped last_seen at the start (before blocking in q.Wait).
	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+deviceToken)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("poll status = %d, want 204", rec.Code)
	}

	dev, err = f.store.GetDeviceByID(deviceID)
	if err != nil {
		t.Fatalf("GetDeviceByID after poll: %v", err)
	}
	if dev.LastSeen.IsZero() {
		t.Errorf("LastSeen not stamped by poll")
	}
	if time.Since(dev.LastSeen) > time.Minute {
		t.Errorf("LastSeen = %v, want ~now", dev.LastSeen)
	}
}

func TestDashboard_ShowsWaitingThenOnline(t *testing.T) {
	f := newFixture(t)

	// First load: never seen → waiting spinner + troubleshooting.
	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "Waiting for your WakeBox") {
		t.Errorf("first dashboard load should show the waiting state; body=%s", body)
	}

	// Stamp last_seen as if the device just polled, then reload: online pill.
	if err := f.store.TouchLastSeen(deviceID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret, nil)
	rec = httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if body := rec.Body.String(); !strings.Contains(body, ">Online<") {
		t.Errorf("dashboard after touch should show Online; body=%s", body)
	}
}

// --- Item 3: /d/{secret}/status partial + auth ---

func TestDeviceStatus_RequiresValidBookmark(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.UnauthIPEvery = time.Second
	cfg.UnauthIPBurst = 5
	f := newFixture(t, withRateLimit(cfg))

	req := httptest.NewRequest(http.MethodGet, "/d/does-not-exist/status", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status for unknown bookmark = %d, want 404", rec.Code)
	}
}

func TestDeviceStatus_PartialReflectsPresence(t *testing.T) {
	f := newFixture(t)

	// Never seen.
	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret+"/status", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "Waiting for your WakeBox") {
		t.Errorf("never-seen status partial should show waiting; body=%s", body)
	}
	// The refresh URL must be present so HTMX keeps polling.
	if !strings.Contains(rec.Body.String(), `hx-get="/d/`+bookmarkSecret+`/status"`) {
		t.Errorf("status partial missing its self-refresh hx-get")
	}

	// Online.
	if err := f.store.TouchLastSeen(deviceID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret+"/status", nil)
	rec = httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if body := rec.Body.String(); !strings.Contains(body, ">Online<") {
		t.Errorf("status partial after touch should show Online; body=%s", body)
	}
}

func TestDeviceStatus_OfflineAfterStaleLastSeen(t *testing.T) {
	f := newFixture(t)

	// last_seen well past the online window (window = 2*50ms+10s ≈ 10.1s).
	if err := f.store.TouchLastSeen(deviceID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret+"/status", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, "Offline") {
		t.Errorf("stale last_seen should render Offline; body=%s", body)
	}
	if !strings.Contains(body, "ago") {
		t.Errorf("offline pill should include a relative last-seen time; body=%s", body)
	}
}

// --- Item 3: /setup/status (unauthenticated, id+pair) ---

func TestSetupStatus_WaitingThenConnected(t *testing.T) {
	f := provisionFixture(t)

	// Valid id+pair, device has never polled → waiting partial (still polling).
	req := httptest.NewRequest(http.MethodGet, "/setup/status?id="+provisionedID+"&pair="+pairTokenRaw, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "spinner") || strings.Contains(body, "connected and ready") {
		t.Errorf("pre-poll setup status should be the waiting partial; body=%s", body)
	}
	if !strings.Contains(body, `hx-trigger="load, every 3s"`) {
		t.Errorf("waiting partial must keep polling; body=%s", body)
	}

	// After the device polls (TouchLastSeen) → connected partial, no polling.
	if err := f.store.TouchLastSeen(provisionedID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/setup/status?id="+provisionedID+"&pair="+pairTokenRaw, nil)
	rec = httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	body = rec.Body.String()
	if !strings.Contains(body, "connected and ready") {
		t.Errorf("post-poll setup status should be the connected partial; body=%s", body)
	}
	if strings.Contains(body, "hx-trigger") {
		t.Errorf("connected partial must stop polling; body=%s", body)
	}
	// Anti-leak: never embed a bookmark secret in the setup status surface.
	if strings.Contains(body, "/d/") {
		t.Errorf("setup status leaked a bookmark URL; body=%s", body)
	}
}

func TestSetupStatus_BadPairTokenDoesNotLeak(t *testing.T) {
	f := provisionFixture(t)

	// Even with the device online, a wrong pair token must render the generic
	// waiting partial — never reveal that the device exists / is connected.
	if err := f.store.TouchLastSeen(provisionedID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/setup/status?id="+provisionedID+"&pair=WRONG-TOKEN", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (must not 404-leak existence)", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "connected and ready") {
		t.Errorf("wrong pair token must not reveal the device is online; body=%s", body)
	}
	if !strings.Contains(body, "spinner") {
		t.Errorf("wrong pair token should fall back to the waiting partial; body=%s", body)
	}
}

func TestSetupStatus_RateLimited(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.UnauthIPEvery = time.Second
	cfg.UnauthIPBurst = 3
	f := provisionFixture(t, withRateLimit(cfg))

	url := "/setup/status?id=" + provisionedID + "&pair=" + pairTokenRaw
	for i := range cfg.UnauthIPBurst {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("attempt %d/%d: status = %d, want 200", i+1, cfg.UnauthIPBurst, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("over burst: status = %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got == "" {
		t.Errorf("Retry-After header missing on 429")
	}
}

// --- Item 2: honest wake feedback (ack-on-delivery) ---

func TestPwaWake_DeliveredReturns200(t *testing.T) {
	// A poller already blocked in q.Wait dequeues the wake → handler answers 200.
	f := newFixture(t, withWakeDeliveryWait(2*time.Second))
	targetID := insertWakeTarget(t, f)

	// Block a goroutine in q.Wait so the wake is delivered the instant it's
	// pushed; it closes the ack and the handler returns 200.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = f.queue.Wait(ctx, deviceID)
	}()
	// Give the goroutine a moment to reach q.Wait.
	time.Sleep(20 * time.Millisecond)

	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, targetID), nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("wake (poller connected) status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
}

func TestPwaWake_NoPollerReturns202(t *testing.T) {
	// Device is online (recently polled) but no poller is currently blocked in
	// q.Wait, and the delivery wait is tiny: the wake is queued but not picked up
	// in time → 202 quickly, with the command left buffered for the next poll
	// (within the TTL window).
	f := newFixture(t, withWakeDeliveryWait(20*time.Millisecond))
	targetID := insertWakeTarget(t, f)

	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, targetID), nil)
	rec := httptest.NewRecorder()
	start := time.Now()
	f.router.ServeHTTP(rec, req)
	elapsed := time.Since(start)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("wake (no poller) status = %d, want 202; body=%q", rec.Code, rec.Body.String())
	}
	if elapsed > time.Second {
		t.Errorf("wake took %v, want quick 202 (< 1s)", elapsed)
	}

	// The command must still be sitting in the buffer for the device to pick up
	// once it reconnects.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd, err := f.queue.Wait(ctx, deviceID)
	if err != nil {
		t.Fatalf("queued command not buffered after 202: %v", err)
	}
	if cmd.Target != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("buffered target = %q, want AA:BB:CC:DD:EE:FF", cmd.Target)
	}
}

func TestPwaWake_OfflineShortCircuits202(t *testing.T) {
	// A device that hasn't checked in (no last_seen) is offline: the wake must
	// return 202 immediately WITHOUT enqueuing — no stale command left to fire on
	// the next reconnect — and without burning the delivery wait.
	f := newFixture(t, withWakeDeliveryWait(2*time.Second))
	targetID := insertWakeTarget(t, f)
	// Override insertWakeTarget's fresh stamp with a stale one: device is offline.
	if err := f.store.TouchLastSeen(deviceID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, targetID), nil)
	rec := httptest.NewRecorder()
	start := time.Now()
	f.router.ServeHTTP(rec, req)
	elapsed := time.Since(start)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("wake (offline) status = %d, want 202; body=%q", rec.Code, rec.Body.String())
	}
	if elapsed > time.Second {
		t.Errorf("offline wake took %v, want immediate 202 (no delivery wait)", elapsed)
	}

	// Nothing must have been queued — the offline box won't fire a stale wake later.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := f.queue.Wait(ctx, deviceID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("offline wake left a command queued (err=%v), want nothing buffered", err)
	}
}

func TestPwaWake_QueueFullReturns503(t *testing.T) {
	f := newFixture(t, withWakeDeliveryWait(20*time.Millisecond))
	targetID := insertWakeTarget(t, f)

	// Saturate the per-device buffer directly so the handler's PushWithAck
	// reports !queued and answers 503 (preserving the existing behavior).
	for range 64 {
		if !f.queue.Push(deviceID, queue.Command{Target: "AA:BB:CC:DD:EE:FF"}) {
			break
		}
	}

	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, targetID), nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("wake with full buffer status = %d, want 503", rec.Code)
	}
}
