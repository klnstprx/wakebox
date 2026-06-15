package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/cli"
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
	srv := httptest.NewServer(api.NewRouter(q, s, 5*time.Second, zerolog.Nop(), limiter, "http://localhost", 2*time.Second))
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
	// Ack-on-delivery (Slice 4): with a poller blocked in q.Wait the wake is
	// delivered and answers 200; if the buffer caught it first it answers 202.
	// Either proves the handoff — assert the union, not a single code.
	if wakeResp.StatusCode != http.StatusOK && wakeResp.StatusCode != http.StatusAccepted {
		t.Fatalf("wake status = %d, want 200 or 202", wakeResp.StatusCode)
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

// wakeTargetIDRe pulls the target id out of the HTML row the add-target
// endpoint returns. The row carries it twice (id="target-N" and the wake
// hx-post path); we anchor on the wake path because that's the value the
// acceptance test then POSTs to.
var wakeTargetIDRe = regexp.MustCompile(`/wake/(\d+)`)

// TestAcceptance_Slice3_ProvisionToWake exercises the entire Slice 3
// server-side flow against a real HTTP server, per SLICE3_PLAN.md's definition
// of done: provision → claim → pair → poll → wake. Each leg hits the public
// HTTP surface (no reaching behind the handler into the store), so the test
// proves the wire contracts line up end-to-end:
//
//   - provision mints the factory_secret + pair_token the rest of the flow needs;
//   - claim turns the QR's pair_token into a working bookmark URL;
//   - pair turns the firmware's HMAC into a device_token that authenticates /v1/poll;
//   - the bookmark and the device_token resolve to the *same* device — a wake
//     queued via the PWA bookmark is the wake the ESP's poll receives.
func TestAcceptance_Slice3_ProvisionToWake(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping acceptance test in -short mode")
	}

	const targetMAC = "AA:BB:CC:DD:EE:FF"

	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	q := queue.New()
	limiter := ratelimit.New(ratelimit.ProductionConfig())
	t.Cleanup(limiter.Close)
	srv := httptest.NewServer(api.NewRouter(q, s, 5*time.Second, zerolog.Nop(), limiter, "http://localhost", 2*time.Second))
	t.Cleanup(srv.Close)

	// 1. Factory: provision a fresh unit. This is the only step that touches
	// the store directly — it stands in for the `relay provision-device` CLI
	// the operator runs once per physical device.
	prov, err := cli.ProvisionDevice(s, "Slice 3 acceptance")
	if err != nil {
		t.Fatalf("ProvisionDevice: %v", err)
	}

	// 2. User scans the QR: POST /v1/devices/claim with the raw pair_token.
	claimBody, _ := json.Marshal(map[string]string{
		"device_id":  prov.DeviceID,
		"pair_token": prov.PairToken,
	})
	claimResp, err := http.Post(srv.URL+"/v1/devices/claim", "application/json", bytes.NewReader(claimBody))
	if err != nil {
		t.Fatalf("POST claim: %v", err)
	}
	defer claimResp.Body.Close()
	if claimResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(claimResp.Body)
		t.Fatalf("claim status = %d, want 200; body=%q", claimResp.StatusCode, body)
	}
	var claim struct {
		BookmarkURL string `json:"bookmark_url"`
	}
	if err := json.NewDecoder(claimResp.Body).Decode(&claim); err != nil {
		t.Fatalf("decode claim body: %v", err)
	}
	const bookmarkPrefix = "http://localhost/d/"
	if !strings.HasPrefix(claim.BookmarkURL, bookmarkPrefix) {
		t.Fatalf("bookmark_url = %q, want prefix %q", claim.BookmarkURL, bookmarkPrefix)
	}
	bookmarkSecret := strings.TrimPrefix(claim.BookmarkURL, bookmarkPrefix)
	if bookmarkSecret == "" {
		t.Fatal("claim returned an empty bookmark secret")
	}

	// Bonus: re-claiming the same device returns 410 — the QR is one-shot until
	// a reset clears claimed_at.
	reclaimResp, err := http.Post(srv.URL+"/v1/devices/claim", "application/json", bytes.NewReader(claimBody))
	if err != nil {
		t.Fatalf("POST re-claim: %v", err)
	}
	reclaimResp.Body.Close()
	if reclaimResp.StatusCode != http.StatusGone {
		t.Fatalf("re-claim status = %d, want 410", reclaimResp.StatusCode)
	}

	// 3. Firmware first boot: pair with a fresh HMAC over the canonical message.
	// testPairHMAC (from pair_test.go, same package) mirrors the firmware's wire
	// format; the canonical-message constructor in pair.go is unexported and so
	// unreachable from this external test package.
	ts := time.Now().Unix()
	pairMAC := testPairHMAC(t, prov.FactorySecret, prov.DeviceID, ts)
	pairBody, _ := json.Marshal(map[string]any{
		"device_id": prov.DeviceID,
		"ts":        ts,
		"hmac":      pairMAC,
	})
	pairResp, err := http.Post(srv.URL+"/v1/devices/pair", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatalf("POST pair: %v", err)
	}
	defer pairResp.Body.Close()
	if pairResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(pairResp.Body)
		t.Fatalf("pair status = %d, want 200; body=%q", pairResp.StatusCode, body)
	}
	var pair struct {
		DeviceToken string `json:"device_token"`
	}
	if err := json.NewDecoder(pairResp.Body).Decode(&pair); err != nil {
		t.Fatalf("decode pair body: %v", err)
	}
	if pair.DeviceToken == "" {
		t.Fatal("pair returned an empty device_token")
	}

	// 4. PWA: open the dashboard via the claimed bookmark, then add a target.
	dashResp, err := http.Get(srv.URL + "/d/" + bookmarkSecret)
	if err != nil {
		t.Fatalf("GET dashboard: %v", err)
	}
	dashResp.Body.Close()
	if dashResp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status = %d, want 200", dashResp.StatusCode)
	}

	form := url.Values{"label": {"Desktop"}, "mac": {targetMAC}}
	addResp, err := http.Post(
		srv.URL+"/d/"+bookmarkSecret+"/targets",
		"application/x-www-form-urlencoded",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		t.Fatalf("POST target: %v", err)
	}
	defer addResp.Body.Close()
	if addResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(addResp.Body)
		t.Fatalf("add target status = %d, want 201; body=%q", addResp.StatusCode, body)
	}
	rowHTML, err := io.ReadAll(addResp.Body)
	if err != nil {
		t.Fatalf("read target row: %v", err)
	}
	m := wakeTargetIDRe.FindSubmatch(rowHTML)
	if m == nil {
		t.Fatalf("could not find target id in row HTML: %q", rowHTML)
	}
	targetID, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		t.Fatalf("parse target id %q: %v", m[1], err)
	}

	// 5. ESP-side: long-poll in a goroutine. As in the Slice 2 acceptance test,
	// the queue's per-device buffer makes wake-before-poll vs wake-after-poll
	// ordering irrelevant — either path proves the handoff.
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
		req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+pair.DeviceToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			pollCh <- pollResult{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		pollCh <- pollResult{status: resp.StatusCode, body: body, err: err}
	}()

	// 6. PWA: post the wake. 100ms gives the poll goroutine time to reach
	// q.Wait in the steady case; the queue buffer catches it otherwise.
	time.Sleep(100 * time.Millisecond)
	wakeURL := srv.URL + "/d/" + bookmarkSecret + "/wake/" + strconv.FormatInt(targetID, 10)
	wakeReq, _ := http.NewRequest(http.MethodPost, wakeURL, nil)
	wakeResp, err := http.DefaultClient.Do(wakeReq)
	if err != nil {
		t.Fatalf("POST wake: %v", err)
	}
	wakeResp.Body.Close()
	// Ack-on-delivery (Slice 4): a poller is already long-polling, so the wake
	// is delivered (200); a buffer catch is the 202 fallback. Accept the union.
	if wakeResp.StatusCode != http.StatusOK && wakeResp.StatusCode != http.StatusAccepted {
		t.Fatalf("wake status = %d, want 200 or 202", wakeResp.StatusCode)
	}

	// 7. The poll the paired device_token authenticated must surface the wake
	// queued via the claimed bookmark — proving both credentials bind to the
	// one provisioned device.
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

	// 8. Presence (Slice 4): the poll above stamped last_seen, so the dashboard
	// status surface must now report the WakeBox as online.
	statusResp, err := http.Get(srv.URL + "/d/" + bookmarkSecret + "/status")
	if err != nil {
		t.Fatalf("GET status: %v", err)
	}
	defer statusResp.Body.Close()
	if statusResp.StatusCode != http.StatusOK {
		t.Fatalf("status surface = %d, want 200", statusResp.StatusCode)
	}
	statusBody, _ := io.ReadAll(statusResp.Body)
	if !strings.Contains(string(statusBody), "Online") {
		t.Errorf("status surface should report Online after a poll; body=%q", statusBody)
	}
}
