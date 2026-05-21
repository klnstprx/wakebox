package ui

import (
	"embed"
	"html/template"
	"io"
	"io/fs"
	"net/http"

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
func StaticHandler() http.Handler {
	return http.StripPrefix("/static/", http.FileServer(http.FS(staticSub)))
}
