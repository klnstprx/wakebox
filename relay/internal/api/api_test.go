package api_test

import (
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
	"wakebox/relay/internal/store"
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
}

func newFixture(t *testing.T) *fixture {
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

	q := queue.New()
	return &fixture{
		router: api.NewRouter(q, s, 50*time.Millisecond),
		queue:  q,
		store:  s,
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
