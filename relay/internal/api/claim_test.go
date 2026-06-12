package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

const (
	provisionedID = "WB-PROV001"
	pairTokenRaw  = "fake-pair-token-raw"
	factorySecret = "fake-factory-secret"
)

// provisionFixture wraps newFixture with a provisioned (but not yet claimed)
// Slice 3 device. Tests can immediately POST /v1/devices/claim against it.
func provisionFixture(t *testing.T, opts ...fixtureOpt) *fixture {
	t.Helper()
	f := newFixture(t, opts...)
	if err := f.store.InsertProvisionedDevice(store.ProvisionedDevice{
		ID:            provisionedID,
		FactorySecret: factorySecret,
		PairTokenHash: auth.HashToken(pairTokenRaw),
		CreatedAt:     time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertProvisionedDevice: %v", err)
	}
	return f
}

func claimRequest(t *testing.T, f *fixture, deviceID, pairToken string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"device_id":  deviceID,
		"pair_token": pairToken,
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/devices/claim", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func TestClaim_HappyPath(t *testing.T) {
	f := provisionFixture(t)
	rec := claimRequest(t, f, provisionedID, pairTokenRaw)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	var resp struct {
		BookmarkURL string `json:"bookmark_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v; body=%q", err, rec.Body.String())
	}
	const wantPrefix = "http://localhost:8080/d/"
	if !strings.HasPrefix(resp.BookmarkURL, wantPrefix) {
		t.Fatalf("BookmarkURL = %q, want prefix %q", resp.BookmarkURL, wantPrefix)
	}
	secret := strings.TrimPrefix(resp.BookmarkURL, wantPrefix)
	if secret == "" {
		t.Fatal("bookmark URL has empty secret")
	}

	// The returned URL must resolve back to the provisioned device when used
	// against the dashboard route — that's the end-user wake path.
	req := httptest.NewRequest(http.MethodGet, "/d/"+secret, nil)
	rec2 := httptest.NewRecorder()
	f.router.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Errorf("dashboard with returned bookmark URL: status = %d, want 200; body=%q",
			rec2.Code, rec2.Body.String())
	}
}

func TestClaim_UnknownDevice(t *testing.T) {
	f := provisionFixture(t)
	rec := claimRequest(t, f, "WB-NOPE0000", pairTokenRaw)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestClaim_WrongPairToken(t *testing.T) {
	f := provisionFixture(t)
	rec := claimRequest(t, f, provisionedID, "wrong-token")
	// Anti-enumeration: same 404 as unknown device, not 401 — the response
	// must give a scanner no signal about whether the device_id was real.
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (collapsed with unknown-device)", rec.Code)
	}
}

func TestClaim_AlreadyClaimed(t *testing.T) {
	f := provisionFixture(t)

	if rec := claimRequest(t, f, provisionedID, pairTokenRaw); rec.Code != http.StatusOK {
		t.Fatalf("first claim: status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	rec := claimRequest(t, f, provisionedID, pairTokenRaw)
	if rec.Code != http.StatusGone {
		t.Errorf("second claim: status = %d, want 410", rec.Code)
	}
}

func TestClaim_MalformedJSON(t *testing.T) {
	f := provisionFixture(t)

	req := httptest.NewRequest(http.MethodPost, "/v1/devices/claim", strings.NewReader("{not json"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestClaim_OversizedBody(t *testing.T) {
	f := provisionFixture(t)

	// A syntactically-valid-looking JSON body larger than the 4 KiB cap. The
	// MaxBytesReader trips mid-decode, so this must 413 — not 400 — even though
	// the bytes never finished decoding into a claimRequest.
	big := `{"device_id":"WB-PROV001","pair_token":"` + strings.Repeat("A", 8<<10) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/devices/claim", strings.NewReader(big))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413; body=%q", rec.Code, rec.Body.String())
	}
}

func TestClaim_EmptyFields(t *testing.T) {
	f := provisionFixture(t)

	rec := claimRequest(t, f, "", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (empty fields rejected before store lookup)", rec.Code)
	}
}

func TestClaim_RateLimited(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.UnauthIPEvery = time.Second
	cfg.UnauthIPBurst = 3
	f := provisionFixture(t, withRateLimit(cfg))

	// Burn through the bucket with wrong-token claims — they're still
	// 404s individually, but each consumes a token from the unauth-IP bucket.
	for i := range cfg.UnauthIPBurst {
		rec := claimRequest(t, f, provisionedID, "wrong-token")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("attempt %d/%d: status = %d, want 404", i+1, cfg.UnauthIPBurst, rec.Code)
		}
	}
	// One more must trip the bucket.
	rec := claimRequest(t, f, provisionedID, "wrong-token")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt %d (over burst): status = %d, want 429", cfg.UnauthIPBurst+1, rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header missing on 429")
	}
}

func TestClaim_PairTokenNotLogged(t *testing.T) {
	f := provisionFixture(t)
	const unique = "TOKEN-uniq-string-12345"

	rec := claimRequest(t, f, provisionedID, unique)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("claim with bogus token: status = %d, want 404", rec.Code)
	}
	if bytes.Contains(f.logBuf.Bytes(), []byte(unique)) {
		t.Errorf("pair_token leaked into log output:\n%s", f.logBuf.Bytes())
	}
}
