package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/ratelimit"
)

func TestDynamicRequestsThrottledBeforeAuthentication(t *testing.T) {
	f := newFixture(t, withRateLimit(ratelimit.Config{RequestEvery: time.Hour, RequestBurst: 1}))
	for i, path := range []string{"/v1/poll", "/v1/enrollments/missing", "/d/missing"} {
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if i == 0 && w.Code != http.StatusUnauthorized {
			t.Fatalf("first request: %d", w.Code)
		}
		if i > 0 && (w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "") {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("setup unavailable: %d", w.Code)
	}
}

func TestTargetInputBoundedAndCrossSiteWritesRejected(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		name, label, mac, site string
		chunked                bool
		want                   int
	}{
		{"long label", strings.Repeat("a", 129), "02:00:00:00:00:01", "", false, 400},
		{"large body", strings.Repeat("a", 5000), "02:00:00:00:00:01", "", false, 413},
		{"chunked body", strings.Repeat("a", 5000), "02:00:00:00:00:01", "", true, 413},
		{"broadcast", "target", "ff:ff:ff:ff:ff:ff", "", false, 400},
		{"eui64", "target", "02:00:00:00:00:00:00:01", "", false, 400},
		{"cross site", "target", "02:00:00:00:00:01", "cross-site", false, 403},
		{"same origin", "target", "02:00:00:00:00:01", "same-origin", false, 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := url.Values{"label": {tc.label}, "mac": {tc.mac}}.Encode()
			r := httptest.NewRequest(http.MethodPost, "/d/"+bookmarkSecret+"/targets", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tc.site != "" {
				r.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if tc.chunked {
				r.ContentLength = -1
			}
			w := httptest.NewRecorder()
			f.router.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
		})
	}
	rows, err := f.store.ListTargetsByDevice(deviceID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("unexpected persisted targets: %v, %v", rows, err)
	}
}
