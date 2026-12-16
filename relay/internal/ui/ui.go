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
	dashboardTpl = template.Must(template.ParseFS(templatesFS, "templates/base.html", "templates/dashboard.html", "templates/target_row.html", "templates/device_status.html"))
	setupTpl     = parsePublic("setup.html")
	landingTpl   = parsePublic("landing.html")
	docsTpl      = parsePublic("docs.html")
	securityTpl  = parsePublic("security.html")
	privacyTpl   = parsePublic("privacy.html")
)

// parsePublic pairs a page with the shared public layout. Public pages can
// read operator settings through the "site" template function.
func parsePublic(page string) *template.Template {
	return template.Must(template.New("").Funcs(template.FuncMap{"site": CurrentSite}).
		ParseFS(templatesFS, "templates/public_base.html", "templates/"+page))
}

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
	// DeviceID is not a credential; the owner quotes it when asking the
	// operator to delete the board's record (see /privacy).
	DeviceID string
	Rows     []Row
	Status   DeviceStatus
}

// Presence is the three-way device-liveness state shown on the dashboard pill
// and the setup connection-check widget. The two surfaces compute it the same
// way (last_seen freshness against a window); only the chrome differs.
type Presence int

const (
	// PresenceNeverSeen: the device has never polled (last_seen is the zero
	// value). Distinct from offline — it's the first-run "waiting to connect"
	// state, which shows a spinner and troubleshooting help.
	PresenceNeverSeen Presence = iota
	// PresenceOnline: last_seen is within the freshness window.
	PresenceOnline
	// PresenceOffline: seen before, but last_seen is now stale.
	PresenceOffline
)

// DeviceStatus is the view-model for the dashboard presence pill and the
// /d/{secret}/status HTMX-refresh partial. Secret is the bookmark secret (used
// to build the poll URL); LastSeenAgo is a pre-formatted human duration shown
// only in the offline state.
type DeviceStatus struct {
	Secret      string
	Presence    Presence
	LastSeenAgo string
}

func (s DeviceStatus) Online() bool    { return s.Presence == PresenceOnline }
func (s DeviceStatus) Offline() bool   { return s.Presence == PresenceOffline }
func (s DeviceStatus) NeverSeen() bool { return s.Presence == PresenceNeverSeen }

func RenderDashboard(w io.Writer, d Dashboard) error {
	return dashboardTpl.ExecuteTemplate(w, "base", d)
}

// RenderDeviceStatus writes just the presence-pill partial — the dashboard's
// initial render embeds it, and /d/{secret}/status returns it on its own for
// the HTMX every-5s refresh.
func RenderDeviceStatus(w io.Writer, s DeviceStatus) error {
	return dashboardTpl.ExecuteTemplate(w, "device_status", s)
}

func RenderTargetRow(w io.Writer, r Row) error {
	return dashboardTpl.ExecuteTemplate(w, "target_row", r)
}

// Setup is the view-model for the browser installer.
type Setup struct{}

// Landing is the view-model for the public "/" page. It carries no per-user
// state — it's a static signpost shown on the bare domain.
type Landing struct{ ContactReady, RequestSent bool }

// RenderLanding writes the bare-domain signpost page.
func RenderLanding(w io.Writer, l Landing) error {
	return landingTpl.ExecuteTemplate(w, "public", l)
}

func RenderSetup(w io.Writer, s Setup) error {
	return setupTpl.ExecuteTemplate(w, "public", s)
}

func RenderSecurity(w io.Writer) error {
	return securityTpl.ExecuteTemplate(w, "public", nil)
}

func RenderDocs(w io.Writer) error {
	return docsTpl.ExecuteTemplate(w, "public", nil)
}

// RenderPrivacy writes the privacy notice: what the relay software stores,
// followed by the operator's own section (see LoadSite).
func RenderPrivacy(w io.Writer) error {
	return privacyTpl.ExecuteTemplate(w, "public", nil)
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
