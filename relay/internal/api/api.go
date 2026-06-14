package api

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"
	"wakebox/relay/internal/ui"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rs/zerolog"
)

type pollResponse struct {
	Target string `json:"target"`
}

//go:embed security.txt
var securityTxt []byte

func NewRouter(q *queue.Queue, s *store.Store, pollTimeout time.Duration, logger zerolog.Logger, limiter *ratelimit.Limiter, baseURL string) http.Handler {
	r := chi.NewRouter()
	r.Use(redactingLogger(logger))
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)
	r.Get("/", landingHandler(logger))
	r.Get("/healthz", healthzHandler(s))
	r.Get("/.well-known/security.txt", securityTxtHandler())
	r.Post("/v1/devices/claim", claimHandler(s, limiter, logger, baseURL))
	r.Post("/v1/devices/pair", pairHandler(s, limiter, logger))
	r.Group(func(r chi.Router) {
		r.Use(pwaHeaders)
		r.Get("/setup", setupHandler(logger))
		r.Post("/setup/claim", setupClaimHandler(s, limiter, logger, baseURL))
	})
	r.Group(func(r chi.Router) {
		r.Use(auth.WithBearer(s))
		r.Get("/v1/poll", pollHandler(q, pollTimeout, logger))
	})
	r.Group(func(r chi.Router) {
		r.Use(auth.WithBookmark(s, logger, onUnknownBookmark(limiter)))
		r.Use(pwaHeaders)
		r.Get("/d/{secret}", dashboardHandler(s, logger))
		r.Get("/d/{secret}/app.webmanifest", bookmarkManifestHandler(logger))
		r.Post("/d/{secret}/wake/{id}", pwaWakeHandler(q, s, limiter))
		r.Post("/d/{secret}/targets", addTargetHandler(s, logger))
		r.Delete("/d/{secret}/targets/{id}", deleteTargetHandler(s))
	})
	r.Mount("/static/", ui.StaticHandler())
	return r
}

// onUnknownBookmark is the notFound callback passed to auth.WithBookmark. It
// consumes the per-IP unauthenticated bucket: while there's budget, return a
// plain 404 (the same response the user would see for a real typo); once the
// bucket is drained, return 429 to a scanner trying to brute-force secrets.
// Valid bookmarks never reach this path so legitimate users are never
// throttled by it.
func onUnknownBookmark(limiter *ratelimit.Limiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := limiter.ClientIP(r)
		if ok, retry := limiter.AllowUnauthIP(ip); !ok {
			write429(w, retry)
			return
		}
		http.NotFound(w, r)
	}
}

func write429(w http.ResponseWriter, retry time.Duration) {
	secs := max(int((retry+time.Second-1)/time.Second), 1)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	w.WriteHeader(http.StatusTooManyRequests)
}

// redactingLogger replaces chi's default Logger. The default writes the full
// request URL — including /d/<bookmark-secret>/... — which would hand a
// working credential to anyone with log access.
func redactingLogger(logger zerolog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()
			defer func() {
				logger.Info().
					Str("method", r.Method).
					Str("path", redactPath(r.URL.Path)).
					Int("status", ww.Status()).
					Dur("duration", time.Since(start)).
					Send()
			}()
			next.ServeHTTP(ww, r)
		})
	}
}

func redactPath(p string) string {
	const prefix = "/d/"
	rest, ok := strings.CutPrefix(p, prefix)
	if !ok {
		return p
	}
	if slash := strings.Index(rest, "/"); slash >= 0 {
		return prefix + "<redacted>" + rest[slash:]
	}
	return prefix + "<redacted>"
}

// parseTargetID extracts the {id} URL param as int64. On parse failure it
// writes a 400 and returns ok=false; the caller just returns.
func parseTargetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func writeHTML(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(body)
}

// securityTxtHandler serves the RFC 9116 well-known file. Unauthenticated,
// stable URL — same tier as /healthz and /static/. Refresh the file's Expires
// field annually.
func securityTxtHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(securityTxt)
	}
}

// healthzHandler exposes a load-balancer / uptime-check endpoint. 200 when
// the DB is reachable, 503 when it isn't. No auth — the endpoint reveals
// only liveness, not configuration.
func healthzHandler(s *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := s.Ping(); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{"status": "down"})
			return
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// contentSecurityPolicy is intentionally strict: the whole UI is server-
// rendered with external CSS/JS only (no inline <script>/<style>, no eval),
// so 'self' covers scripts, styles, images, XHR (htmx), and the manifest.
// base-uri/object-src/frame-ancestors 'none' close off injection and
// clickjacking vectors. If a future template needs an inline asset, hash it or
// move it to a file rather than relaxing this.
const contentSecurityPolicy = "default-src 'self'; " +
	"base-uri 'none'; " +
	"object-src 'none'; " +
	"frame-ancestors 'none'; " +
	"form-action 'self'; " +
	"img-src 'self' data:; " +
	"style-src 'self'; " +
	"script-src 'self'; " +
	"connect-src 'self'; " +
	"manifest-src 'self'"

// securityHeaders applies origin-wide hardening to every response. Per-route
// concerns (no-store, no-referrer on authenticated pages) stay in pwaHeaders.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// landingHandler serves the public bare-domain signpost. No auth, no secret —
// it's safe to cache briefly at the edge.
func landingHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := ui.RenderLanding(&buf, ui.Landing{}); err != nil {
			logger.Warn().Err(err).Msg("render landing")
			http.Error(w, "render landing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

// pwaHeaders sets response headers required for every PWA endpoint regardless
// of body. Referrer-Policy stops the bookmark secret leaking out via Referer;
// Cache-Control stops intermediaries caching authenticated HTML.
func pwaHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func dashboardHandler(s *store.Store, logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		targets, err := s.ListTargetsByDevice(auth.DeviceID(r.Context()))
		if err != nil {
			http.Error(w, "list targets", http.StatusInternalServerError)
			return
		}
		secret := chi.URLParam(r, "secret")
		rows := make([]ui.Row, len(targets))
		for i, t := range targets {
			rows[i] = ui.RowFromTarget(t, secret)
		}

		var buf bytes.Buffer
		if err := ui.RenderDashboard(&buf, ui.Dashboard{Secret: secret, Rows: rows}); err != nil {
			logger.Warn().Err(err).Msg("render dashboard")
			http.Error(w, "render dashboard", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

// bookmarkManifestHandler serves a per-bookmark PWA manifest whose start_url is
// the user's own /d/<secret> dashboard, so "Add to Home Screen" saves an icon
// that launches their wake page rather than the bare domain. It lives inside
// the bookmark group, so auth.WithBookmark has already rejected unknown secrets
// (404/429) and pwaHeaders has set Cache-Control: no-store before we run.
func bookmarkManifestHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := chi.URLParam(r, "secret")
		var buf bytes.Buffer
		if err := ui.RenderBookmarkManifest(&buf, secret); err != nil {
			logger.Warn().Err(err).Msg("render bookmark manifest")
			http.Error(w, "render manifest", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/manifest+json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
	}
}

func addTargetHandler(s *store.Store, logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		label := strings.TrimSpace(r.FormValue("label"))
		rawMAC := strings.TrimSpace(r.FormValue("mac"))
		if label == "" || rawMAC == "" {
			http.Error(w, "label and mac are required", http.StatusBadRequest)
			return
		}
		hw, err := net.ParseMAC(rawMAC)
		if err != nil {
			http.Error(w, "invalid mac", http.StatusBadRequest)
			return
		}
		mac := strings.ToUpper(hw.String())

		t := store.Target{
			DeviceID:  auth.DeviceID(r.Context()),
			Label:     label,
			MAC:       mac,
			CreatedAt: time.Now().UTC(),
		}
		id, err := s.InsertTarget(t)
		if err != nil {
			http.Error(w, "insert target", http.StatusInternalServerError)
			return
		}
		t.ID = id

		var buf bytes.Buffer
		if err := ui.RenderTargetRow(&buf, ui.RowFromTarget(t, chi.URLParam(r, "secret"))); err != nil {
			logger.Warn().Err(err).Msg("render target row")
			http.Error(w, "render target row", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusCreated, buf.Bytes())
	}
}

func deleteTargetHandler(s *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := parseTargetID(w, r)
		if !ok {
			return
		}

		deleted, err := s.DeleteTargetForDevice(id, auth.DeviceID(r.Context()))
		if err != nil {
			http.Error(w, "delete target", http.StatusInternalServerError)
			return
		}
		if !deleted {
			http.NotFound(w, r)
			return
		}
		// Empty 200 (not 204): HTMX's outerHTML swap drops the row on success;
		// 204 is documented to suppress swaps.
		w.WriteHeader(http.StatusOK)
	}
}

func pwaWakeHandler(q *queue.Queue, s *store.Store, limiter *ratelimit.Limiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Bookmark debounce first (shorter window catches double-taps
		// before they consume the per-device budget).
		if ok, retry := limiter.AllowBookmarkWake(auth.BookmarkHash(r.Context())); !ok {
			write429(w, retry)
			return
		}
		deviceID := auth.DeviceID(r.Context())
		if ok, retry := limiter.AllowDeviceWake(deviceID); !ok {
			write429(w, retry)
			return
		}

		targetID, ok := parseTargetID(w, r)
		if !ok {
			return
		}

		t, err := s.GetTargetByIDForDevice(targetID, deviceID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "lookup target", http.StatusInternalServerError)
			return
		}

		if !q.Push(t.DeviceID, queue.Command{Target: t.MAC}) {
			http.Error(w, "queue full", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}

func pollHandler(q *queue.Queue, pollTimeout time.Duration, logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID := auth.DeviceID(r.Context())

		ctx, cancel := context.WithTimeout(r.Context(), pollTimeout)
		defer cancel()

		cmd, err := q.Wait(ctx, deviceID)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			http.Error(w, "poll", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(pollResponse{Target: cmd.Target}); err != nil {
			logger.Warn().Err(err).Msg("encode poll response")
		}
	}
}
