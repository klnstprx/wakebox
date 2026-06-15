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

func TestRenderDeviceStatus_States(t *testing.T) {
	const secret = "sekret"
	tests := []struct {
		name        string
		status      ui.DeviceStatus
		wantContain []string
		wantAbsent  []string
	}{
		{
			name:   "online",
			status: ui.DeviceStatus{Secret: secret, Presence: ui.PresenceOnline},
			wantContain: []string{
				"status-pill--online", "Online",
				`hx-get="/d/` + secret + `/status"`, `hx-trigger="every 5s"`,
			},
			wantAbsent: []string{"spinner", "Not connecting?"},
		},
		{
			name:        "offline seen",
			status:      ui.DeviceStatus{Secret: secret, Presence: ui.PresenceOffline, LastSeenAgo: "5 minutes"},
			wantContain: []string{"status-pill--offline", "Offline", "5 minutes ago"},
			wantAbsent:  []string{"spinner"},
		},
		{
			name:        "never seen",
			status:      ui.DeviceStatus{Secret: secret, Presence: ui.PresenceNeverSeen},
			wantContain: []string{"spinner", "Waiting for your WakeBox", "Not connecting?", "2.4"},
			wantAbsent:  []string{"status-pill--online"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := ui.RenderDeviceStatus(&buf, tc.status); err != nil {
				t.Fatalf("RenderDeviceStatus: %v", err)
			}
			body := buf.String()
			for _, want := range tc.wantContain {
				if !strings.Contains(body, want) {
					t.Errorf("body missing %q\nbody=%s", want, body)
				}
			}
			for _, absent := range tc.wantAbsent {
				if strings.Contains(body, absent) {
					t.Errorf("body unexpectedly contains %q\nbody=%s", absent, body)
				}
			}
		})
	}
}

func TestRenderSetupStatus_States(t *testing.T) {
	const (
		devID = "WB-ABC123"
		pair  = "pair-tok-xyz"
	)

	t.Run("waiting polls", func(t *testing.T) {
		var buf bytes.Buffer
		if err := ui.RenderSetupStatus(&buf, ui.SetupStatus{DeviceID: devID, PairToken: pair, Connected: false}); err != nil {
			t.Fatalf("RenderSetupStatus: %v", err)
		}
		body := buf.String()
		for _, want := range []string{
			"spinner", "Not connecting?",
			"/setup/status?id=" + devID,
			"pair=" + pair,
			`hx-trigger="load, every 3s"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("waiting partial missing %q\nbody=%s", want, body)
			}
		}
		// Anti-leak: no bookmark secret path anywhere in the widget.
		if strings.Contains(body, "/d/") {
			t.Errorf("setup status must not embed a bookmark URL; body=%s", body)
		}
	})

	t.Run("connected stops polling", func(t *testing.T) {
		var buf bytes.Buffer
		if err := ui.RenderSetupStatus(&buf, ui.SetupStatus{DeviceID: devID, PairToken: pair, Connected: true}); err != nil {
			t.Fatalf("RenderSetupStatus: %v", err)
		}
		body := buf.String()
		if !strings.Contains(body, "connected and ready") {
			t.Errorf("connected partial missing the ready message; body=%s", body)
		}
		// The connected partial must NOT re-poll, or it would never stop.
		if strings.Contains(body, "hx-trigger") || strings.Contains(body, "hx-get") {
			t.Errorf("connected partial must omit the polling trigger; body=%s", body)
		}
		// Still no bookmark secret leaked.
		if strings.Contains(body, "/d/") {
			t.Errorf("connected partial must not embed a bookmark URL; body=%s", body)
		}
	})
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
