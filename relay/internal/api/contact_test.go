package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"
)

type recordedMail struct {
	count          int
	email, message string
	fail           bool
}

func (m *recordedMail) Send(_ context.Context, email, message string) error {
	m.count++
	m.email = email
	m.message = message
	if m.fail {
		return errors.New("secret provider diagnostic")
	}
	return nil
}

func TestContactSendsOncePerSubmissionAndLimitsSpam(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l := ratelimit.New(ratelimit.Config{})
	defer l.Close()
	m := &recordedMail{}
	h := http.NewCrossOriginProtection().Handler(contactHandler(s, l, m))
	submit := func(email, message, company, site string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/contact", strings.NewReader(url.Values{"email": {email}, "message": {message}, "company": {company}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := submit("user@example.com", "hello", "", "cross-site"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := submit("user@example.com\r\nBcc: stranger@example.com", "hello", "", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w := submit("user@example.com", "hello", "bot", ""); w.Code != 303 {
		t.Fatal(w.Code)
	}
	if m.count != 0 {
		t.Fatal("invalid submission sent email")
	}
	for i := 0; i < 3; i++ {
		if w := submit("user@example.com", "My ESP32 wakes my NAS", "", ""); w.Code != 303 {
			t.Fatal(w.Code)
		}
	}
	if m.count != 3 || m.email != "user@example.com" || m.message != "My ESP32 wakes my NAS" {
		t.Fatalf("mail=%+v", m)
	}
	if w := submit("user@example.com", "hello", "", ""); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal(w.Code)
	}
	if m.count != 3 {
		t.Fatal("rate-limited request sent email")
	}
}

func TestContactFailureIsNotReportedAsSent(t *testing.T) {
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l := ratelimit.New(ratelimit.Config{})
	defer l.Close()
	for _, available := range []bool{false, true} {
		var h http.Handler = contactHandler(s, l, nil)
		want := 503
		if available {
			h = contactHandler(s, l, &recordedMail{fail: true})
			want = 502
		}
		r := httptest.NewRequest("POST", "/contact", strings.NewReader("email=user%40example.com&message=hello"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Location") != "" || strings.Contains(w.Body.String(), "secret provider") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}
