package ui

import (
	"embed"
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net/http"
	"strings"

	"wakebox/relay/internal/store"
)

// .webmanifest isn't in Go's built-in MIME table; register it so the static
// handler serves the PWA manifest with the type browsers expect.
func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

// Templates are parsed into separate sets because base.html's "content" block
// is overridden differently by each page. A single ParseFS would last-write-wins
// the "content" define and silently break whichever page was parsed first.
var (
	dashboardTpl = template.Must(template.ParseFS(templatesFS, "templates/base.html", "templates/dashboard.html", "templates/target_row.html"))
	setupTpl     = template.Must(template.ParseFS(templatesFS, "templates/base.html", "templates/setup.html"))
	landingTpl   = template.Must(template.ParseFS(templatesFS, "templates/base.html", "templates/landing.html"))
)

// staticSub is resolved at init time so a malformed embed surfaces at binary
// startup rather than on the first /static/ request.
var staticSub = func() fs.FS {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	return sub
}()

// baseManifest is the canonical static PWA manifest, decoded once at startup.
// The per-bookmark manifest reuses every field (name, icons, theme) and
// overrides only start_url/scope, so the two can never drift apart.
var baseManifest = func() map[string]any {
	b, err := staticFS.ReadFile("static/manifest.webmanifest")
	if err != nil {
		panic(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		panic("decode static manifest: " + err.Error())
	}
	return m
}()

// RenderBookmarkManifest writes a PWA manifest whose start_url and scope point
// at this bookmark's dashboard (/d/<secret>). "Add to Home Screen" on iOS and
// Android launches the manifest's start_url, so without a per-bookmark value
// every saved icon would open the bare domain instead of the user's own secret
// URL. All other fields are inherited from the canonical static manifest.
func RenderBookmarkManifest(w io.Writer, secret string) error {
	m := make(map[string]any, len(baseManifest))
	maps.Copy(m, baseManifest)
	path := "/d/" + secret
	m["start_url"] = path
	m["scope"] = path
	return json.NewEncoder(w).Encode(m)
}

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
	return dashboardTpl.ExecuteTemplate(w, "base", d)
}

func RenderTargetRow(w io.Writer, r Row) error {
	return dashboardTpl.ExecuteTemplate(w, "target_row", r)
}

// Setup is the view-model for the /setup page. Both fields come from the QR
// query params; either both are populated (post-scan flow) or both empty
// (typed-URL fallback that just shows scan instructions).
type Setup struct {
	DeviceID  string
	PairToken string
}

// SetupSuccess is the HTMX swap target for a successful /setup/claim. APSSID
// is the open AP name the device broadcasts ("WakeBox-XXXXXXXX"), so the user
// can read it from the page without flipping the device over. MailtoHref is a
// pre-built "mailto:" link (no JS) that lets the user email the wake URL to
// themselves as a backup.
type SetupSuccess struct {
	BookmarkURL string
	APSSID      string
	MailtoHref  template.URL
}

// Landing is the view-model for the public "/" page. It carries no per-user
// state — it's a static signpost shown on the bare domain.
type Landing struct{}

// RenderLanding writes the bare-domain signpost page.
func RenderLanding(w io.Writer, l Landing) error {
	return landingTpl.ExecuteTemplate(w, "base", l)
}

// SetupError swaps in when /setup/claim fails. Message is a single
// user-facing sentence; "Couldn't claim that device" wraps it as the header.
type SetupError struct {
	Message string
}

func RenderSetup(w io.Writer, s Setup) error {
	return setupTpl.ExecuteTemplate(w, "base", s)
}

func RenderSetupSuccess(w io.Writer, s SetupSuccess) error {
	return setupTpl.ExecuteTemplate(w, "setup_result_success", s)
}

func RenderSetupError(w io.Writer, e SetupError) error {
	return setupTpl.ExecuteTemplate(w, "setup_result_error", e)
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
