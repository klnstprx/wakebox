package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"

	"github.com/rs/zerolog"
)

func wakeURL(secret string, id int64) string {
	return "/d/" + secret + "/wake/" + strconv.FormatInt(id, 10)
}

const (
	deviceID       = "WB-DEAD01"
	deviceToken    = "raw-device-token"
	bookmarkSecret = "raw-bookmark-secret"
)

type fixture struct {
	router http.Handler
	queue  *queue.Queue
	store  *store.Store
	logBuf *bytes.Buffer
}

// fixtureOpt customises a fixture before its router is built. The default
// limiter is wide enough not to throttle anything; rate-limit tests use
// withRateLimit to swap in tighter windows.
type fixtureOpt func(*fixtureConfig)

type fixtureConfig struct {
	rlCfg            ratelimit.Config
	wakeDeliveryWait time.Duration
}

func withRateLimit(cfg ratelimit.Config) fixtureOpt {
	return func(fc *fixtureConfig) { fc.rlCfg = cfg }
}

func withWakeDeliveryWait(d time.Duration) fixtureOpt {
	return func(fc *fixtureConfig) { fc.wakeDeliveryWait = d }
}

// permissiveRateLimit is the default for tests that don't care about
// throttling: every Allow* always returns ok because the per-bucket "every"
// fields are zero (the limiter short-circuits in that case).
func permissiveRateLimit() ratelimit.Config { return ratelimit.Config{} }

func newFixture(t *testing.T, opts ...fixtureOpt) *fixture {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	if err := s.InsertDevice(store.Device{
		ID:              deviceID,
		DeviceTokenHash: auth.HashToken(deviceToken),
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}
	if err := s.InsertBookmark(store.Bookmark{
		SecretHash: auth.HashToken(bookmarkSecret),
		DeviceID:   deviceID,
		CreatedAt:  time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertBookmark: %v", err)
	}

	fc := &fixtureConfig{rlCfg: permissiveRateLimit(), wakeDeliveryWait: 30 * time.Millisecond}
	for _, opt := range opts {
		opt(fc)
	}
	limiter := ratelimit.New(fc.rlCfg)
	t.Cleanup(limiter.Close)

	logBuf := &bytes.Buffer{}
	logger := zerolog.New(zerolog.SyncWriter(logBuf))
	q := queue.New()
	return &fixture{
		router: api.NewRouter(q, s, 50*time.Millisecond, logger, limiter, "http://localhost:8080", fc.wakeDeliveryWait),
		queue:  q,
		store:  s,
		logBuf: logBuf,
	}
}

func TestPwaWakeHandler_QueuesForBookmarkDevice(t *testing.T) {
	f := newFixture(t)

	targetID, err := f.store.InsertTarget(store.Target{
		DeviceID:  deviceID,
		Label:     "Desktop",
		MAC:       "AA:BB:CC:DD:EE:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}
	// Online so the wake queues rather than offline-short-circuiting.
	if err := f.store.TouchLastSeen(deviceID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, targetID), nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body=%q", rec.Code, rec.Body.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd, err := f.queue.Wait(ctx, deviceID)
	if err != nil {
		t.Fatalf("queue.Wait: %v", err)
	}
	if cmd.Target != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("queued target = %q, want AA:BB:CC:DD:EE:FF", cmd.Target)
	}
}

func TestPwaTargetsList_RendersFromStore(t *testing.T) {
	f := newFixture(t)

	created := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	if _, err := f.store.InsertTarget(store.Target{DeviceID: deviceID, Label: "Desktop", MAC: "AA:AA:AA:AA:AA:AA", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}
	if _, err := f.store.InsertTarget(store.Target{DeviceID: deviceID, Label: "NAS", MAC: "BB:BB:BB:BB:BB:BB", CreatedAt: created}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"Desktop", "NAS"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q\nbody=%s", want, body)
		}
	}
}

func TestPwaTargetsDelete(t *testing.T) {
	f := newFixture(t)

	id, err := f.store.InsertTarget(store.Target{
		DeviceID:  deviceID,
		Label:     "Desktop",
		MAC:       "AA:BB:CC:DD:EE:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	path := "/d/" + bookmarkSecret + "/targets/" + strconv.FormatInt(id, 10)
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	// Must be exactly 200 with an empty body: HTMX's outerHTML swap drops the
	// row using the response body — 204 suppresses the swap, any non-empty
	// body replaces the row with the body content.
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body must be empty for HTMX outerHTML swap, got %q", rec.Body.String())
	}

	got, err := f.store.ListTargetsByDevice(deviceID)
	if err != nil {
		t.Fatalf("ListTargetsByDevice: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("target still present after delete: %+v", got)
	}
}

func TestPwaTargetsDelete_RefusesForeignTarget(t *testing.T) {
	f := newFixture(t)

	if err := f.store.InsertDevice(store.Device{
		ID:              "WB-OTHER",
		DeviceTokenHash: auth.HashToken("foreign"),
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}
	foreignID, err := f.store.InsertTarget(store.Target{
		DeviceID:  "WB-OTHER",
		Label:     "Not Yours",
		MAC:       "FF:FF:FF:FF:FF:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	path := "/d/" + bookmarkSecret + "/targets/" + strconv.FormatInt(foreignID, 10)
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (foreign target must not be deletable)", rec.Code)
	}
	// Foreign target must still exist — verify via the owner's listing.
	others, err := f.store.ListTargetsByDevice("WB-OTHER")
	if err != nil {
		t.Fatalf("ListTargetsByDevice: %v", err)
	}
	found := false
	for _, t := range others {
		if t.ID == foreignID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("foreign target was deleted (id=%d)", foreignID)
	}
}

func TestPwaTargetsAdd(t *testing.T) {
	f := newFixture(t)

	form := url.Values{
		"label": {"Workstation"},
		"mac":   {"AA:BB:CC:DD:EE:FF"},
	}
	req := httptest.NewRequest(http.MethodPost, "/d/"+bookmarkSecret+"/targets", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%q", rec.Code, rec.Body.String())
	}

	got, err := f.store.ListTargetsByDevice(deviceID)
	if err != nil {
		t.Fatalf("ListTargetsByDevice: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	if got[0].Label != "Workstation" || got[0].MAC != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("inserted target = %+v, want label=Workstation mac=AA:BB:...", got[0])
	}
}

func TestAddTarget_RejectsInvalidMAC(t *testing.T) {
	f := newFixture(t)

	form := url.Values{
		"label": {"Workstation"},
		"mac":   {"not-a-mac"},
	}
	req := httptest.NewRequest(http.MethodPost, "/d/"+bookmarkSecret+"/targets", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}

	got, err := f.store.ListTargetsByDevice(deviceID)
	if err != nil {
		t.Fatalf("ListTargetsByDevice: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("invalid MAC was stored anyway: %+v", got)
	}
}

func TestAddTarget_NormalizesMAC(t *testing.T) {
	f := newFixture(t)

	// Dashed lowercase input — must canonicalize to colon-uppercase before storage.
	form := url.Values{
		"label": {"Workstation"},
		"mac":   {"aa-bb-cc-dd-ee-ff"},
	}
	req := httptest.NewRequest(http.MethodPost, "/d/"+bookmarkSecret+"/targets", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%q", rec.Code, rec.Body.String())
	}

	got, err := f.store.ListTargetsByDevice(deviceID)
	if err != nil {
		t.Fatalf("ListTargetsByDevice: %v", err)
	}
	if len(got) != 1 || got[0].MAC != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("stored MAC = %+v, want canonical AA:BB:CC:DD:EE:FF", got)
	}
}

func TestPwaWakeHandler_RefusesForeignTarget(t *testing.T) {
	f := newFixture(t)

	// A target that belongs to a *different* device than the bookmark resolves to.
	if err := f.store.InsertDevice(store.Device{
		ID:              "WB-OTHER",
		DeviceTokenHash: auth.HashToken("foreign"),
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}
	foreignTargetID, err := f.store.InsertTarget(store.Target{
		DeviceID:  "WB-OTHER",
		Label:     "Not Yours",
		MAC:       "FF:FF:FF:FF:FF:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, foreignTargetID), nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (foreign target should not be wakeable)", rec.Code)
	}
}

func TestPollHandler_RequiresBearer(t *testing.T) {
	f := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestPollHandler_BindsToDevice(t *testing.T) {
	f := newFixture(t)

	// Add a second device with its own token.
	const otherID, otherToken = "WB-OTHER", "other-raw-token"
	if err := f.store.InsertDevice(store.Device{
		ID:              otherID,
		DeviceTokenHash: auth.HashToken(otherToken),
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}

	// Push a command for the *first* device only.
	f.queue.Push(deviceID, queue.Command{Target: "AA:BB:CC:DD:EE:FF"})

	// Poll as the *second* device — it must not see device-1's command.
	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+otherToken)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204 (other device should see nothing)", rec.Code)
	}
}

func TestPollHandler_ReturnsCommand(t *testing.T) {
	f := newFixture(t)

	cmd := queue.Command{Target: "AA:BB:CC:DD:EE:FF"}
	f.queue.Push(deviceID, cmd)

	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+deviceToken)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var resp struct {
		Target string `json:"target"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	if resp.Target != cmd.Target {
		t.Errorf("response target = %q, want %q", resp.Target, cmd.Target)
	}
}

func TestHealthz_OK(t *testing.T) {
	f := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	var resp struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal body: %v; body=%q", err, rec.Body.String())
	}
	if resp.Status != "ok" {
		t.Errorf("status field = %q, want %q", resp.Status, "ok")
	}
}

func TestHealthz_DBDown(t *testing.T) {
	f := newFixture(t)

	if err := f.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%q", rec.Code, rec.Body.String())
	}
	var resp struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal body: %v; body=%q", err, rec.Body.String())
	}
	if resp.Status != "down" {
		t.Errorf("status field = %q, want %q", resp.Status, "down")
	}
}

func TestRequestLogger_RedactsBookmarkSecret(t *testing.T) {
	f := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	out := f.logBuf.Bytes()
	if bytes.Contains(out, []byte(bookmarkSecret)) {
		t.Errorf("log output leaked bookmark secret %q\noutput=%s", bookmarkSecret, out)
	}
	if !bytes.Contains(out, []byte("<redacted>")) {
		t.Errorf("log output missing redaction marker; got %s", out)
	}
}

func TestRequestLogger_RecordsRequestFields(t *testing.T) {
	f := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	var entry map[string]any
	for line := range bytes.SplitSeq(bytes.TrimSpace(f.logBuf.Bytes()), []byte("\n")) {
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("log line not JSON: %v\nline=%s", err, line)
		}
		if _, ok := m["method"]; ok {
			entry = m
			break
		}
	}
	if entry == nil {
		t.Fatalf("no log line with method field found\noutput=%s", f.logBuf.Bytes())
	}

	if got, _ := entry["method"].(string); got != http.MethodGet {
		t.Errorf("method = %q, want GET", got)
	}
	if got, _ := entry["path"].(string); !strings.Contains(got, "<redacted>") {
		t.Errorf("path = %q, want it to contain <redacted>", got)
	}
	if _, ok := entry["status"].(float64); !ok {
		t.Errorf("status field missing or not numeric: %v", entry["status"])
	}
	if _, ok := entry["duration"].(float64); !ok {
		t.Errorf("duration field missing or not numeric: %v", entry["duration"])
	}
}

// insertWakeTarget seeds a target for the fixture's bookmark device and
// returns its ID. Shared by the rate-limit tests below.
func insertWakeTarget(t *testing.T, f *fixture) int64 {
	t.Helper()
	id, err := f.store.InsertTarget(store.Target{
		DeviceID:  deviceID,
		Label:     "Desktop",
		MAC:       "AA:BB:CC:DD:EE:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}
	// Mark the device online so the wake isn't offline-short-circuited. Tests
	// that want the offline path override this with a stale TouchLastSeen.
	if err := f.store.TouchLastSeen(deviceID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchLastSeen: %v", err)
	}
	return id
}

func wakeRequest(t *testing.T, f *fixture, targetID int64) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, wakeURL(bookmarkSecret, targetID), nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	// Drain any queued command so the next wake sees an empty queue and
	// doesn't fill it (the fixture queue has finite capacity per device).
	if rec.Code == http.StatusAccepted {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		_, _ = f.queue.Wait(ctx, deviceID)
		cancel()
	}
	return rec
}

func TestRateLimit_BookmarkWakeDebounce(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.BookmarkWakeEvery = 50 * time.Millisecond
	cfg.BookmarkWakeBurst = 1
	f := newFixture(t, withRateLimit(cfg))
	targetID := insertWakeTarget(t, f)

	if rec := wakeRequest(t, f, targetID); rec.Code != http.StatusAccepted {
		t.Fatalf("first wake: status = %d, want 202; body=%q", rec.Code, rec.Body.String())
	}
	rec := wakeRequest(t, f, targetID)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second wake within window: status = %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got == "" {
		t.Errorf("Retry-After header missing on 429")
	}
}

func TestRateLimit_BookmarkWakeDebounce_AfterWindow(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.BookmarkWakeEvery = 50 * time.Millisecond
	cfg.BookmarkWakeBurst = 1
	f := newFixture(t, withRateLimit(cfg))
	targetID := insertWakeTarget(t, f)

	if rec := wakeRequest(t, f, targetID); rec.Code != http.StatusAccepted {
		t.Fatalf("first wake: status = %d, want 202", rec.Code)
	}
	time.Sleep(200 * time.Millisecond)
	if rec := wakeRequest(t, f, targetID); rec.Code != http.StatusAccepted {
		t.Fatalf("wake after window: status = %d, want 202; Retry-After=%q",
			rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestRateLimit_UnauthIP_BookmarkRoute(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.UnauthIPEvery = time.Second
	cfg.UnauthIPBurst = 10
	f := newFixture(t, withRateLimit(cfg))

	const bogus = "does-not-exist-secret-xyz"
	// Burst many: first 10 → 404, 11th → 429.
	for i := range cfg.UnauthIPBurst {
		req := httptest.NewRequest(http.MethodGet, "/d/"+bogus, nil)
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("attempt %d/%d: status = %d, want 404",
				i+1, cfg.UnauthIPBurst, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/d/"+bogus, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt %d (over burst): status = %d, want 429",
			cfg.UnauthIPBurst+1, rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got == "" {
		t.Errorf("Retry-After header missing on 429")
	}

	// A valid bookmark on the same IP must still go through — the unauth
	// bucket is only consumed when bookmark lookup fails.
	req = httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret, nil)
	rec = httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("valid bookmark from same IP: status = %d, want 200 (bucket must not throttle authed users)",
			rec.Code)
	}
}

func TestSecurityTxt_ServedAtWellKnown(t *testing.T) {
	f := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/.well-known/security.txt", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want %q", got, "text/plain; charset=utf-8")
	}

	body := rec.Body.String()
	if !strings.Contains(body, "Contact: https://wakebox.tech/security") {
		t.Errorf("body missing Contact line; got:\n%s", body)
	}

	// RFC 9116 §2.5.5: Expires is required and must be a parseable RFC 3339
	// timestamp. Find the line and parse it.
	var expiresLine string
	for line := range strings.SplitSeq(body, "\n") {
		if rest, ok := strings.CutPrefix(line, "Expires:"); ok {
			expiresLine = strings.TrimSpace(rest)
			break
		}
	}
	if expiresLine == "" {
		t.Fatalf("body missing required Expires field; got:\n%s", body)
	}
	expires, err := time.Parse(time.RFC3339, expiresLine)
	if err != nil {
		t.Fatalf("Expires = %q is not RFC 3339: %v", expiresLine, err)
	}
	if expires.Before(time.Now()) {
		t.Errorf("Expires = %s is in the past — refresh the security.txt file", expires)
	}
}

func TestRateLimit_PerDeviceWake(t *testing.T) {
	// Verifies the handler wires deviceID into AllowDeviceWake — the
	// production-sized 60-burst case is covered in ratelimit_test.go where
	// it doesn't pay router+sqlite+queue cost per iteration. BookmarkWake
	// stays at Every=0 so the debounce doesn't deny the second wake first.
	cfg := permissiveRateLimit()
	cfg.DeviceWakeEvery = time.Hour
	cfg.DeviceWakeBurst = 2
	f := newFixture(t, withRateLimit(cfg))
	targetID := insertWakeTarget(t, f)

	for i := range cfg.DeviceWakeBurst {
		if rec := wakeRequest(t, f, targetID); rec.Code != http.StatusAccepted {
			t.Fatalf("wake %d/%d: status = %d, want 202; body=%q",
				i+1, cfg.DeviceWakeBurst, rec.Code, rec.Body.String())
		}
	}
	rec := wakeRequest(t, f, targetID)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("wake %d (over device burst): status = %d, want 429",
			cfg.DeviceWakeBurst+1, rec.Code)
	}
}
