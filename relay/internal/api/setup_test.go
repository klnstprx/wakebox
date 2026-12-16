package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetupRendersSelfServiceInstaller(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/setup", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	for _, want := range []string{"New board", "Update firmware", "Recover / Wi-Fi", "Connect and install", "Pair this board", "Show board Wi-Fi details", "Recover access", "/static/firmware/manifest.json", "/static/setup.js"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("setup page missing %q", want)
		}
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control=%q", got)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "style-src 'self' 'unsafe-inline'") || !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("installer CSP=%q", csp)
	}
}

func TestLegacyPairAndClaimRequireReenrollment(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/v1/devices/claim", "/v1/devices/pair"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusGone {
			t.Errorf("%s status=%d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "re_enrollment_required") {
			t.Errorf("%s body=%q", path, rec.Body.String())
		}
	}
}

func TestSetupScriptHasReloadAndUSBFailureRecovery(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/static/setup.js", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	for _, want := range []string{"sessionStorage", "NotFoundError", "InvalidStateError", "timed out", "board disconnected", "retry", "WB_SETUP_CODE", "ewt-install-dialog"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("setup script missing %q", want)
		}
	}
}

func TestDocsPageAndLandingLinks(t *testing.T) {
	f := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/docs", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /docs status=%d body=%q", rec.Code, rec.Body.String())
	}
	for _, want := range []string{"WakeBox Documentation", "Wake-on-LAN", "LED", "esptool.py", "https://github.com/klnstprx/wakebox"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("/docs missing %q", want)
		}
	}

	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	f.router.ServeHTTP(recHome, reqHome)
	if recHome.Code != http.StatusOK {
		t.Fatalf("GET / status=%d", recHome.Code)
	}
	for _, want := range []string{`href="/docs"`, `href="https://github.com/klnstprx/wakebox"`} {
		if !strings.Contains(recHome.Body.String(), want) {
			t.Errorf("/ missing %q", want)
		}
	}
}
