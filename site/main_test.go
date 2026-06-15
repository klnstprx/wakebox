package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"wakebox/site/internal/store"
)

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{"plain", "user@example.com", "user@example.com", true},
		{"trims and lowercases", "  User@Example.COM ", "user@example.com", true},
		{"missing at", "nope", "", false},
		{"empty", "", "", false},
		{"spaces inside", "a b@example.com", "", false},
		{"trailing comma list", "a@example.com,b@example.com", "", false},
		{"display name rejected", "Bob <bob@example.com>", "", false},
		{"too long", strings.Repeat("a", 250) + "@example.com", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := normalizeEmail(tc.in)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("normalizeEmail(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func newTestServer(t *testing.T) *server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return newServer(config{repoURL: "https://example.com", domain: "wakebox.tech", price: "€29"}, st, zerolog.Nop())
}

func postWaitlist(t *testing.T, s *server, form url.Values, json bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/waitlist", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if json {
		req.Header.Set("Accept", "application/json")
	}
	rr := httptest.NewRecorder()
	s.handleWaitlist(rr, req)
	return rr
}

func TestWaitlist(t *testing.T) {
	s := newTestServer(t)

	// fresh signup → 200 + ok JSON, and it lands in the store
	rr := postWaitlist(t, s, url.Values{"email": {"a@example.com"}}, true)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ok":true`) {
		t.Fatalf("fresh signup: code=%d body=%s", rr.Code, rr.Body.String())
	}
	if n, _ := s.store.Count(t.Context()); n != 1 {
		t.Fatalf("count after signup = %d, want 1", n)
	}

	// duplicate → still ok (idempotent, no oracle), no second row
	rr = postWaitlist(t, s, url.Values{"email": {"A@Example.com"}}, true)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ok":true`) {
		t.Fatalf("dup signup: code=%d body=%s", rr.Code, rr.Body.String())
	}
	if n, _ := s.store.Count(t.Context()); n != 1 {
		t.Fatalf("count after dup = %d, want 1 (normalized to same address)", n)
	}

	// bad email → 400 + ok:false
	rr = postWaitlist(t, s, url.Values{"email": {"nope"}}, true)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"ok":false`) {
		t.Fatalf("bad email: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// honeypot filled → looks successful but is NOT stored
	rr = postWaitlist(t, s, url.Values{"email": {"bot@example.com"}, "company": {"Acme"}}, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("honeypot: code=%d", rr.Code)
	}
	if n, _ := s.store.Count(t.Context()); n != 1 {
		t.Fatalf("count after honeypot = %d, want 1 (bot not stored)", n)
	}
}

func TestWaitlistNoJSRedirects(t *testing.T) {
	s := newTestServer(t)
	rr := postWaitlist(t, s, url.Values{"email": {"plain@example.com"}}, false)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("no-JS post: code=%d, want 303", rr.Code)
	}
	if loc := rr.Header().Get("Location"); !strings.Contains(loc, "subscribed=1") {
		t.Fatalf("no-JS redirect location = %q, want a subscribed=1 flag", loc)
	}
}

func TestRateLimiter(t *testing.T) {
	l := newLimiter(2, time.Hour)
	if !l.allow("1.2.3.4") {
		t.Fatal("first attempt should pass")
	}
	if !l.allow("1.2.3.4") {
		t.Fatal("second attempt should pass")
	}
	if l.allow("1.2.3.4") {
		t.Fatal("third attempt should be blocked")
	}
	if !l.allow("5.6.7.8") {
		t.Fatal("a different IP should have its own budget")
	}
}
