// Command site is the WakeBox marketing landing page: a small, standalone Go
// HTTP server, intentionally separate from the relay binary. It serves one
// page plus a waitlist endpoint and is meant to sit behind a reverse proxy /
// Cloudflare that terminates TLS and owns the apex hostname (see README.md for
// the wakebox.tech path-routing story, since the relay owns /d/, /setup, /v1).
//
// No analytics, no third-party calls, no external fonts — the page practices
// the privacy it preaches. CSP is strict (everything is 'self'); the templates
// carry zero inline scripts or styles so that header is honest.
package main

import (
	"context"
	"errors"
	"flag"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"wakebox/site/internal/store"
)

// Build-time/runtime config. Everything externally visible (the repo we point
// "Star on GitHub" at, the support address, the price) lives here so launch-day
// edits don't require hunting through templates.
type config struct {
	addr         string
	dbPath       string
	repoURL      string
	domain       string
	supportEmail string
	price        string
	tlsCert      string
	tlsKey       string
	trustCFIP    bool
}

func loadConfig() config {
	c := config{
		addr:         envOr("WAKEBOX_SITE_ADDR", ":8080"),
		dbPath:       envOr("WAKEBOX_SITE_DB", "waitlist.db"),
		repoURL:      envOr("WAKEBOX_REPO_URL", "https://github.com/wakebox/wakebox"),
		domain:       envOr("WAKEBOX_DOMAIN", "wakebox.tech"),
		supportEmail: envOr("WAKEBOX_SUPPORT_EMAIL", "help@wakebox.tech"),
		price:        envOr("WAKEBOX_PRICE", "€29"),
		tlsCert:      os.Getenv("WAKEBOX_SITE_TLS_CERT"),
		tlsKey:       os.Getenv("WAKEBOX_SITE_TLS_KEY"),
		trustCFIP:    os.Getenv("WAKEBOX_TRUST_CF_IP") == "1",
	}
	flag.StringVar(&c.addr, "addr", c.addr, "listen address")
	flag.StringVar(&c.dbPath, "db", c.dbPath, "waitlist sqlite path")
	flag.StringVar(&c.tlsCert, "tls-cert", c.tlsCert, "TLS cert (optional; omit when behind a TLS-terminating proxy)")
	flag.StringVar(&c.tlsKey, "tls-key", c.tlsKey, "TLS key (optional)")
	flag.Parse()
	return c
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	logger := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339}).
		With().Timestamp().Logger()

	cfg := loadConfig()

	st, err := store.Open(cfg.dbPath)
	if err != nil {
		logger.Fatal().Err(err).Str("db", cfg.dbPath).Msg("open waitlist store")
	}
	defer st.Close()

	srv := newServer(cfg, st, logger)

	httpServer := &http.Server{
		Addr:              cfg.addr,
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Graceful shutdown on SIGINT/SIGTERM (systemd sends SIGTERM on stop).
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	logger.Info().Str("addr", cfg.addr).Bool("tls", cfg.tlsCert != "").Msg("wakebox site listening")
	if cfg.tlsCert != "" && cfg.tlsKey != "" {
		err = httpServer.ListenAndServeTLS(cfg.tlsCert, cfg.tlsKey)
	} else {
		err = httpServer.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal().Err(err).Msg("server stopped")
	}
	logger.Info().Msg("shutdown complete")
}

// ---- server ----

type server struct {
	cfg     config
	store   *store.Store
	logger  zerolog.Logger
	tpl     *template.Template
	static  http.Handler
	limiter *limiter
}

func newServer(cfg config, st *store.Store, logger zerolog.Logger) *server {
	tpl := template.Must(template.ParseFS(templatesFS, "templates/index.html"))

	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		logger.Fatal().Err(err).Msg("sub static fs")
	}

	return &server{
		cfg:     cfg,
		store:   st,
		logger:  logger,
		tpl:     tpl,
		static:  http.StripPrefix("/_assets/", staticAssets(staticSub)),
		limiter: newLimiter(5, time.Minute), // 5 waitlist attempts / IP / minute
	}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex) // {$} so we don't catch every path
	mux.HandleFunc("POST /waitlist", s.handleWaitlist)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	// Assets live under /_assets/ (not /static/) so this site and the relay —
	// which also serves /static/ — can share the apex domain behind a proxy
	// without their static paths colliding. See README.md "Deployment".
	mux.Handle("GET /_assets/", s.static)
	return securityHeaders(mux)
}

// pageData is the template payload. Submitted/SignupError drive the no-JS
// fallback states after a /waitlist POST redirects back here.
type pageData struct {
	RepoURL      string
	Domain       string
	SupportEmail string
	Price        string
	Year         int
	Submitted    bool
	SignupError  string
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data := pageData{
		RepoURL:      s.cfg.repoURL,
		Domain:       s.cfg.domain,
		SupportEmail: s.cfg.supportEmail,
		Price:        s.cfg.price,
		Year:         time.Now().Year(),
		Submitted:    r.URL.Query().Get("subscribed") == "1",
	}
	switch r.URL.Query().Get("err") {
	case "email":
		data.SignupError = "That email doesn't look right — mind checking it?"
	case "rate":
		data.SignupError = "Too many tries — give it a minute and retry."
	case "server":
		data.SignupError = "Something broke on our end. Try again shortly."
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, "index.html", data); err != nil {
		s.logger.Error().Err(err).Msg("render index")
		http.Error(w, "render error", http.StatusInternalServerError)
	}
}

func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.Count(r.Context()); err != nil {
		http.Error(w, "db error", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte("ok"))
}

// handleWaitlist accepts the signup form. It progressively enhances: a JS fetch
// (Accept: application/json) gets a small JSON verdict and stays on the page; a
// plain form POST gets a 303 redirect back to the anchor with a query flag so
// the GET render can show the banner. Either way the response never reveals
// whether the address was already on the list.
func (s *server) handleWaitlist(w http.ResponseWriter, r *http.Request) {
	json := wantsJSON(r)

	if !s.limiter.allow(clientIP(r, s.cfg.trustCFIP)) {
		s.respond(w, r, json, http.StatusTooManyRequests, "rate",
			"Too many tries — give it a minute and retry.")
		return
	}

	if err := r.ParseForm(); err != nil {
		s.respond(w, r, json, http.StatusBadRequest, "email", "Couldn't read the form.")
		return
	}
	// Honeypot: a hidden field real humans never fill. Bots that autofill
	// everything trip it; we 200-OK them into the void without storing anything.
	if strings.TrimSpace(r.PostForm.Get("company")) != "" {
		s.respond(w, r, json, http.StatusOK, "", "You're on the list. We'll email you once, when it launches.")
		return
	}

	email, ok := normalizeEmail(r.PostForm.Get("email"))
	if !ok {
		s.respond(w, r, json, http.StatusBadRequest, "email",
			"That email doesn't look right — mind checking it?")
		return
	}

	source := r.PostForm.Get("source")
	if source == "" {
		source = "landing"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	switch err := s.store.Add(ctx, email, source); {
	case err == nil:
		s.logger.Info().Str("source", source).Msg("waitlist signup")
	case errors.Is(err, store.ErrAlreadyOn):
		// Idempotent: same success message, no oracle.
	default:
		s.logger.Error().Err(err).Msg("waitlist add")
		s.respond(w, r, json, http.StatusInternalServerError, "server",
			"Something broke on our end. Try again shortly.")
		return
	}

	s.respond(w, r, json, http.StatusOK, "", "You're on the list. We'll email you once, when it launches.")
}

// respond writes either JSON (for fetch) or a 303 redirect (for plain forms).
// errCode is "" on success.
func (s *server) respond(w http.ResponseWriter, r *http.Request, json bool, status int, errCode, msg string) {
	if json {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		ok := errCode == ""
		// Hand-rolled to avoid pulling in encoding/json for two fields; msg is
		// developer-authored constant text, so escaping is a non-issue here.
		_, _ = w.Write([]byte(`{"ok":` + boolStr(ok) + `,"message":` + quote(msg) + `}`))
		return
	}
	target := "/#waitlist"
	if errCode != "" {
		target = "/?err=" + errCode + "#waitlist"
	} else {
		target = "/?subscribed=1#waitlist"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// ---- helpers ----

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json") ||
		r.Header.Get("X-Requested-With") == "fetch"
}

// normalizeEmail trims, lowercases, and validates. Returns the cleaned address
// and whether it's usable. Keeps it conservative — one address, sane length.
func normalizeEmail(raw string) (string, bool) {
	e := strings.ToLower(strings.TrimSpace(raw))
	if len(e) < 3 || len(e) > 254 || strings.ContainsAny(e, " \t\r\n,") {
		return "", false
	}
	addr, err := mail.ParseAddress(e)
	if err != nil || addr.Address != e {
		return "", false
	}
	return e, true
}

// clientIP prefers Cloudflare's connecting-IP header when we're configured to
// trust it (we sit behind CF in prod); otherwise the socket peer.
func clientIP(r *http.Request, trustCF bool) string {
	if trustCF {
		if v := r.Header.Get("CF-Connecting-IP"); v != "" && net.ParseIP(v) != nil {
			return v
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// quote wraps a developer-authored string in JSON quotes, escaping the handful
// of characters our constant messages might contain.
func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

// ---- middleware ----

// securityHeaders applies a strict, self-only policy. The page loads no
// third-party anything, so the CSP can be tight without breaking a single
// feature — and the no-inline rule is what keeps it true.
func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self'; " +
		"img-src 'self' data:; " +
		"font-src 'self'; " +
		"form-action 'self'; " +
		"base-uri 'none'; " +
		"frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// staticAssets serves the embedded files with a sensible cache lifetime. Fonts
// and the stylesheet are content-stable for a landing page; a day of caching is
// fine and a launch redeploy just changes the binary.
func staticAssets(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		fileServer.ServeHTTP(w, r)
	})
}

// ---- tiny in-process rate limiter ----

// limiter is a fixed-window per-key counter. Cloudflare absorbs the real abuse
// in prod; this is just a polite backstop so a loose script can't fill the
// table. Intentionally tiny — no deps, bounded memory via lazy window reset.
type limiter struct {
	mu     sync.Mutex
	hits   map[string]*window
	limit  int
	window time.Duration
}

type window struct {
	count int
	reset time.Time
}

func newLimiter(limit int, w time.Duration) *limiter {
	return &limiter{hits: make(map[string]*window), limit: limit, window: w}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	w, ok := l.hits[key]
	if !ok || now.After(w.reset) {
		// New or expired window. Opportunistically prune to bound the map.
		if len(l.hits) > 10000 {
			for k, v := range l.hits {
				if now.After(v.reset) {
					delete(l.hits, k)
				}
			}
		}
		l.hits[key] = &window{count: 1, reset: now.Add(l.window)}
		return true
	}
	if w.count >= l.limit {
		return false
	}
	w.count++
	return true
}
