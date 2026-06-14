package ui_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wakebox/relay/internal/ui"
)

func TestRenderBookmarkManifest_PointsStartURLAtBookmark(t *testing.T) {
	const secret = "raw-bookmark-secret"
	var buf bytes.Buffer
	if err := ui.RenderBookmarkManifest(&buf, secret); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	want := "/d/" + secret
	if m["start_url"] != want {
		t.Errorf("start_url = %v, want %q", m["start_url"], want)
	}
	if m["scope"] != want {
		t.Errorf("scope = %v, want %q", m["scope"], want)
	}
	// Inherited fields prove we reuse the canonical static manifest rather than
	// a hand-rolled copy that could drift out of sync.
	if m["name"] != "WakeBox" {
		t.Errorf("name = %v, want WakeBox (inherited from static manifest)", m["name"])
	}
	if _, ok := m["icons"]; !ok {
		t.Error("manifest missing inherited icons")
	}
}

// The dashboard must override the manifest <link> so the home-screen icon
// launches the user's own secret URL; falling back to the static "/" manifest
// is the exact iOS bug this fixes.
func TestRenderDashboard_LinksPerBookmarkManifest(t *testing.T) {
	const secret = "abc123"
	var buf bytes.Buffer
	if err := ui.RenderDashboard(&buf, ui.Dashboard{Secret: secret}); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if !strings.Contains(html, `href="/d/`+secret+`/app.webmanifest"`) {
		t.Errorf("dashboard should link the per-bookmark manifest; body=%q", html)
	}
	if strings.Contains(html, "/static/manifest.webmanifest") {
		t.Error("dashboard must not fall back to the static manifest")
	}
}

func TestRenderLanding_LinksStaticManifest(t *testing.T) {
	var buf bytes.Buffer
	if err := ui.RenderLanding(&buf, ui.Landing{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "/static/manifest.webmanifest") {
		t.Error("landing should keep the static manifest (start_url \"/\" is correct there)")
	}
}

func TestStaticHandler_ServesEmbeddedFile(t *testing.T) {
	h := ui.StaticHandler()
	req := httptest.NewRequest(http.MethodGet, "/static/style.css", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() == 0 {
		t.Error("body is empty; expected the embedded style.css content")
	}
}

func TestStaticHandler_404sDirectoryListing(t *testing.T) {
	// http.FileServer serves an HTML index for directory paths by default.
	// We don't want anonymous internet visitors enumerating /static/*; CSS
	// and JS filenames already appear in the rendered HTML so this is only
	// stylistic, but it stops drive-by scanner noise like "/static/.env".
	h := ui.StaticHandler()
	for _, path := range []string{"/static/", "/static/subdir/"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s: status = %d, want 404 (directory listing must be disabled)",
					path, rec.Code)
			}
		})
	}
}

func TestStaticHandler_404OnMissingFile(t *testing.T) {
	h := ui.StaticHandler()
	req := httptest.NewRequest(http.MethodGet, "/static/nope.css", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}
