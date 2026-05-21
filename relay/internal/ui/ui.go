package ui

import (
	"embed"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"wakebox/relay/internal/store"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

var tpl = template.Must(template.ParseFS(templatesFS, "templates/*.html"))

// staticSub is resolved at init time so a malformed embed surfaces at binary
// startup rather than on the first /static/ request.
var staticSub = func() fs.FS {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	return sub
}()

type Row struct {
	ID     int64
	Label  string
	MAC    string
	Secret string
}

// RowFromTarget projects a store.Target onto the view-model Row, attaching the
// bookmark secret needed for HTMX URLs in the rendered row.
func RowFromTarget(t store.Target, secret string) Row {
	return Row{ID: t.ID, Label: t.Label, MAC: t.MAC, Secret: secret}
}

type Dashboard struct {
	Secret string
	Rows   []Row
}

func RenderDashboard(w io.Writer, d Dashboard) error {
	return tpl.ExecuteTemplate(w, "base", d)
}

func RenderTargetRow(w io.Writer, r Row) error {
	return tpl.ExecuteTemplate(w, "target_row", r)
}

// StaticHandler serves files under /static/ from the embedded FS.
//
// Directory paths (anything ending with "/") return 404 instead of the HTML
// index http.FileServer would otherwise generate. The CSS/JS filenames are
// already visible in the rendered dashboard HTML so this isn't a real
// information-disclosure fix — it just stops scanner-style enumeration via
// "GET /static/" returning a directory listing.
func StaticHandler() http.Handler {
	files := http.StripPrefix("/static/", http.FileServer(http.FS(staticSub)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}
