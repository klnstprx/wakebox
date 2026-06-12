package api_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
)

// testPairHMAC computes the same HMAC the firmware will produce. Kept in the
// test file (not imported from api) to document the wire format and to catch
// any inadvertent change to the canonical message construction.
func testPairHMAC(t *testing.T, factorySecret, deviceID string, ts int64) string {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(factorySecret))
	mac.Write([]byte("v1\n" + deviceID + "\n" + strconv.FormatInt(ts, 10)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func pairRequest(t *testing.T, f *fixture, deviceID string, ts int64, mac string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"device_id": deviceID,
		"ts":        ts,
		"hmac":      mac,
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/devices/pair", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func TestPair_HappyPath(t *testing.T) {
	f := provisionFixture(t)
	ts := time.Now().Unix()
	mac := testPairHMAC(t, factorySecret, provisionedID, ts)

	rec := pairRequest(t, f, provisionedID, ts, mac)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	var resp struct {
		DeviceToken string `json:"device_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v; body=%q", err, rec.Body.String())
	}
	if resp.DeviceToken == "" {
		t.Fatal("device_token empty in response")
	}

	// The returned device_token must authenticate /v1/poll. That's the only
	// thing it's ever used for, and not testing it here would let a bug
	// (e.g., we returned the hash instead of the raw token) sneak past.
	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+resp.DeviceToken)
	rec2 := httptest.NewRecorder()
	f.router.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusNoContent {
		t.Errorf("/v1/poll with new device_token: status = %d, want 204; body=%q",
			rec2.Code, rec2.Body.String())
	}
}

func TestPair_StaleTimestamp(t *testing.T) {
	f := provisionFixture(t)
	// 10 min back; window is 5 min.
	ts := time.Now().Add(-10 * time.Minute).Unix()
	mac := testPairHMAC(t, factorySecret, provisionedID, ts)

	rec := pairRequest(t, f, provisionedID, ts, mac)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (stale ts collapsed with other 401s)", rec.Code)
	}
}

func TestPair_FutureTimestamp(t *testing.T) {
	f := provisionFixture(t)
	// 60s ahead; future window is 30s.
	ts := time.Now().Add(60 * time.Second).Unix()
	mac := testPairHMAC(t, factorySecret, provisionedID, ts)

	rec := pairRequest(t, f, provisionedID, ts, mac)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (ts ahead of asymmetric +30s window)", rec.Code)
	}
}

func TestPair_WrongHMAC(t *testing.T) {
	f := provisionFixture(t)
	ts := time.Now().Unix()
	// HMAC computed with a different secret.
	mac := testPairHMAC(t, "DIFFERENT-SECRET", provisionedID, ts)

	rec := pairRequest(t, f, provisionedID, ts, mac)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (wrong HMAC collapsed with unknown-device)", rec.Code)
	}
}

func TestPair_UnknownDevice(t *testing.T) {
	f := provisionFixture(t)
	ts := time.Now().Unix()
	mac := testPairHMAC(t, factorySecret, "WB-NOPE0000", ts)

	rec := pairRequest(t, f, "WB-NOPE0000", ts, mac)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestPair_RePairAfterReset_RevokesOldTokenAndBookmarks(t *testing.T) {
	f := provisionFixture(t)

	// Provisioned → claim → bookmark exists. Track its secret so we can
	// verify it 404s after re-pair.
	rec := claimRequest(t, f, provisionedID, pairTokenRaw)
	if rec.Code != http.StatusOK {
		t.Fatalf("claim: status = %d, want 200", rec.Code)
	}
	var claimResp struct {
		BookmarkURL string `json:"bookmark_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &claimResp); err != nil {
		t.Fatalf("unmarshal claim: %v", err)
	}
	const wantPrefix = "http://localhost:8080/d/"
	oldSecret := claimResp.BookmarkURL[len(wantPrefix):]

	// First pair.
	ts1 := time.Now().Unix()
	mac1 := testPairHMAC(t, factorySecret, provisionedID, ts1)
	rec1 := pairRequest(t, f, provisionedID, ts1, mac1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first pair: status = %d, want 200; body=%q", rec1.Code, rec1.Body.String())
	}
	var firstResp struct {
		DeviceToken string `json:"device_token"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &firstResp); err != nil {
		t.Fatalf("unmarshal first pair: %v", err)
	}

	// User resets device. Device boots fresh, builds new HMAC with newer ts.
	ts2 := ts1 + 1
	mac2 := testPairHMAC(t, factorySecret, provisionedID, ts2)
	rec2 := pairRequest(t, f, provisionedID, ts2, mac2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("re-pair: status = %d, want 200; body=%q", rec2.Code, rec2.Body.String())
	}
	var secondResp struct {
		DeviceToken string `json:"device_token"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &secondResp); err != nil {
		t.Fatalf("unmarshal re-pair: %v", err)
	}

	// Old device_token must no longer authenticate /v1/poll.
	pollReq := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	pollReq.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+firstResp.DeviceToken)
	pollRec := httptest.NewRecorder()
	f.router.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusUnauthorized {
		t.Errorf("old device_token still authenticates: status = %d, want 401", pollRec.Code)
	}

	// Old bookmark must 404.
	bmReq := httptest.NewRequest(http.MethodGet, "/d/"+oldSecret, nil)
	bmRec := httptest.NewRecorder()
	f.router.ServeHTTP(bmRec, bmReq)
	if bmRec.Code != http.StatusNotFound {
		t.Errorf("old bookmark survived re-pair: status = %d, want 404", bmRec.Code)
	}

	// claimed_at must have been cleared: the same QR re-claims successfully.
	rec3 := claimRequest(t, f, provisionedID, pairTokenRaw)
	if rec3.Code != http.StatusOK {
		t.Errorf("re-claim after re-pair: status = %d, want 200; body=%q",
			rec3.Code, rec3.Body.String())
	}
}

func TestPair_RejectsReplayWithinWindow(t *testing.T) {
	f := provisionFixture(t)
	ts := time.Now().Unix()
	mac := testPairHMAC(t, factorySecret, provisionedID, ts)

	if rec := pairRequest(t, f, provisionedID, ts, mac); rec.Code != http.StatusOK {
		t.Fatalf("first pair: status = %d, want 200", rec.Code)
	}
	rec := pairRequest(t, f, provisionedID, ts, mac)
	if rec.Code != http.StatusConflict {
		t.Errorf("replay: status = %d, want 409", rec.Code)
	}
}

func TestPair_OversizedBody(t *testing.T) {
	f := provisionFixture(t)

	// Body over the 4 KiB cap. MaxBytesReader trips before the decode can
	// finish, so we expect 413 rather than the usual 400 invalid-json path.
	big := `{"device_id":"WB-PROV001","ts":1,"hmac":"` + strings.Repeat("A", 8<<10) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/devices/pair", strings.NewReader(big))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413; body=%q", rec.Code, rec.Body.String())
	}
}

func TestPair_RateLimited(t *testing.T) {
	cfg := permissiveRateLimit()
	cfg.UnauthIPEvery = time.Second
	cfg.UnauthIPBurst = 3
	f := provisionFixture(t, withRateLimit(cfg))

	// Burn through the bucket with wrong-HMAC pair attempts.
	ts := time.Now().Unix()
	wrongMAC := testPairHMAC(t, "WRONG-SECRET", provisionedID, ts)
	for i := range cfg.UnauthIPBurst {
		rec := pairRequest(t, f, provisionedID, ts, wrongMAC)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d/%d: status = %d, want 401", i+1, cfg.UnauthIPBurst, rec.Code)
		}
	}
	rec := pairRequest(t, f, provisionedID, ts, wrongMAC)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt %d (over burst): status = %d, want 429", cfg.UnauthIPBurst+1, rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header missing on 429")
	}
}

func TestPair_HMACNotLogged(t *testing.T) {
	f := provisionFixture(t)
	ts := time.Now().Unix()
	const uniqueMAC = "uniq-hmac-marker-xyz"

	rec := pairRequest(t, f, provisionedID, ts, uniqueMAC)
	if rec.Code != http.StatusUnauthorized {
		// uniqueMAC isn't a valid base64url HMAC so decoding fails in
		// verifyPairHMAC → 401. The point of this test is the redaction
		// check below, but we still expect 401.
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if bytes.Contains(f.logBuf.Bytes(), []byte(uniqueMAC)) {
		t.Errorf("hmac field leaked into log output:\n%s", f.logBuf.Bytes())
	}
}
