package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSetup_RendersFormWithDeviceID(t *testing.T) {
	f := provisionFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/setup?id="+provisionedID+"&pair="+pairTokenRaw, nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, provisionedID) {
		t.Errorf("setup page missing device_id %q", provisionedID)
	}
	// pair_token must be present in the form's hidden input (HTMX needs it
	// for the subsequent POST), but it should be inside a value="..." attr.
	if !strings.Contains(body, `value="`+pairTokenRaw+`"`) {
		t.Errorf("setup page missing pair_token hidden input")
	}
	// The claim button must point at /setup/claim, not the JSON endpoint.
	if !strings.Contains(body, `hx-post="/setup/claim"`) {
		t.Errorf("setup form missing hx-post to /setup/claim")
	}
}

func TestSetup_ClaimHappyPath(t *testing.T) {
	f := provisionFixture(t)

	form := url.Values{
		"device_id":  {provisionedID},
		"pair_token": {pairTokenRaw},
	}
	req := httptest.NewRequest(http.MethodPost, "/setup/claim", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "http://localhost:8080/d/") {
		t.Errorf("success partial missing bookmark URL; body=%q", body)
	}
	// AP SSID must appear so the user knows which Wi-Fi network to join.
	// deviceAPSSID strips the WB- prefix, so for WB-PROV001 the SSID is WakeBox-PROV001.
	if !strings.Contains(body, "WakeBox-PROV001") {
		t.Errorf("success partial missing AP SSID; body=%q", body)
	}
}

func TestSetup_ClaimAlreadyClaimed_RendersError(t *testing.T) {
	f := provisionFixture(t)
	form := url.Values{
		"device_id":  {provisionedID},
		"pair_token": {pairTokenRaw},
	}
	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/setup/claim", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		return rec
	}
	if rec := post(); rec.Code != http.StatusOK {
		t.Fatalf("first claim: status = %d", rec.Code)
	}
	rec := post()
	// Per design, error partial returns 200 with HTML so HTMX swaps it.
	// Only the body distinguishes the failure path.
	if rec.Code != http.StatusOK {
		t.Fatalf("second claim: status = %d, want 200 (error partial); body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if rec.Header().Get("HX-Retarget") != "#setup-error" {
		t.Errorf("error path should retarget the swap to #setup-error; got HX-Retarget=%q", rec.Header().Get("HX-Retarget"))
	}
	if !strings.Contains(body, "reset button") {
		t.Errorf("error message should mention the reset button so user knows the recovery path; body=%q", body)
	}
}

func TestSetup_ClaimWrongPairToken_RendersError(t *testing.T) {
	f := provisionFixture(t)
	form := url.Values{
		"device_id":  {provisionedID},
		"pair_token": {"wrong-token"},
	}
	req := httptest.NewRequest(http.MethodPost, "/setup/claim", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (error partial)", rec.Code)
	}
	body := rec.Body.String()
	if rec.Header().Get("HX-Retarget") != "#setup-error" {
		t.Errorf("error path should retarget the swap to #setup-error; got HX-Retarget=%q", rec.Header().Get("HX-Retarget"))
	}
	if !strings.Contains(body, "QR code") {
		t.Errorf("wrong pair token should render the 'couldn't match … QR code' message; body=%q", body)
	}
}

func TestSetup_ClaimOversizedBody_RendersError(t *testing.T) {
	f := provisionFixture(t)

	// Form body over the 4 KiB cap. ParseForm fails once MaxBytesReader trips,
	// which lands in the "couldn't read the form" partial. Per the HTMX
	// contract this is still 200 + HTML so the swap stays clean.
	form := url.Values{
		"device_id":  {provisionedID},
		"pair_token": {strings.Repeat("A", 8<<10)},
	}
	req := httptest.NewRequest(http.MethodPost, "/setup/claim", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (error partial preserves HTMX contract); body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if rec.Header().Get("HX-Retarget") != "#setup-error" {
		t.Errorf("error path should retarget the swap to #setup-error; got HX-Retarget=%q", rec.Header().Get("HX-Retarget"))
	}
	// The apostrophe is HTML-escaped in the rendered partial, so match an
	// unambiguous unescaped fragment of the "couldn't read the form" message.
	if !strings.Contains(body, "read the form") {
		t.Errorf("oversized form should hit the read-the-form error path; body=%q", body)
	}
}

func TestSetup_NoQueryParams_RendersInstructions(t *testing.T) {
	f := provisionFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/setup", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	// Defensible fallback: no form, just scan-the-QR guidance.
	if strings.Contains(body, `hx-post="/setup/claim"`) {
		t.Errorf("fallback page should not render the claim form: body=%q", body)
	}
	if !strings.Contains(body, "Scan the QR") {
		t.Errorf("fallback should tell the user to scan the QR; body=%q", body)
	}
}

func TestSetup_PWAHardeningHeaders(t *testing.T) {
	f := provisionFixture(t)

	for _, path := range []string{"/setup", "/setup?id=" + provisionedID + "&pair=" + pairTokenRaw} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)

		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy = %q, want %q", path, got, "no-referrer")
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want %q", path, got, "no-store")
		}
	}
}
