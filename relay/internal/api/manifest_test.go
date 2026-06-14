package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBookmarkManifest_ServesPerBookmarkStartURL(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/d/"+bookmarkSecret+"/app.webmanifest", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("Content-Type = %q, want application/manifest+json", ct)
	}
	// The bookmark group sets Cache-Control: no-store; the manifest embeds the
	// secret in start_url, so it must not be cached.
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}

	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("response is not valid manifest JSON: %v", err)
	}
	want := "/d/" + bookmarkSecret
	if m["start_url"] != want {
		t.Errorf("start_url = %v, want %q", m["start_url"], want)
	}
	if m["scope"] != want {
		t.Errorf("scope = %v, want %q", m["scope"], want)
	}
}

// An unknown secret must 404 — the manifest route is inside the bookmark group,
// so auth.WithBookmark rejects it before the handler runs (no manifest, no
// confirmation that the secret format is otherwise valid).
func TestBookmarkManifest_UnknownSecretIs404(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/d/does-not-exist-secret/app.webmanifest", nil)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}
