package ui_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"wakebox/relay/internal/ui"
)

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
