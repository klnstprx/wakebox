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
	"sync"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/contact"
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

func NewRouter(q *queue.Queue, s *store.Store, pollTimeout time.Duration, logger zerolog.Logger, limiter *ratelimit.Limiter, baseURL string, wakeDeliveryWait time.Duration, enrollmentConfigs ...EnrollmentConfig) http.Handler {
	// A device is "online" if its last_seen is fresher than this window. A
	// device parked in a long-poll stamps last_seen at the start of each poll,
	// so the window must exceed one full poll cycle (else a healthy device
	// flickers offline between polls). pollTimeout + 15s clears a 25s cycle with
	// margin while keeping offline detection reasonably snappy (~40s).
	onlineWindow := pollTimeout + 15*time.Second

	enrollmentCfg := enrollmentConfigFromEnv()
	if len(enrollmentConfigs) > 0 {
		enrollmentCfg = enrollmentConfigs[0]
	}
	enrollmentCfg = normalizeEnrollmentConfig(enrollmentCfg)
	r := chi.NewRouter()
	r.Use(redactingLogger(logger))
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)
	r.Use(requestGuard(limiter))
	r.Use(http.NewCrossOriginProtection().Handler)
	mailSender, mailErr := contact.FromEnv()
	var sender contact.Sender
	if mailErr == nil && mailSender != nil {
		sender = mailSender
	}
	if mailErr != nil {
		logger.Warn().Msg("contact email configuration is invalid")
	}
	r.Get("/", landingHandler(logger, sender != nil))
	r.Get("/docs", docsPageHandler(logger))
	r.Get("/security", securityPageHandler(logger))
	r.Get("/privacy", privacyPageHandler(logger))
	r.Post("/contact", contactHandler(s, limiter, sender))
	r.Get("/healthz", healthzHandler(s))
	r.Get("/.well-known/security.txt", securityTxtHandler())
	r.Post("/v1/devices/claim", legacyReenrollmentHandler())
	r.Post("/v1/devices/pair", legacyReenrollmentHandler())
	r.Post("/v1/enrollments", createEnrollmentHandler(s, limiter, logger, enrollmentCfg))
	r.Get("/v1/enrollments/{id}", getEnrollmentHandler(s, enrollmentCfg))
	r.Post("/v1/enrollments/{id}/redeem", redeemEnrollmentHandler(s, logger, enrollmentCfg))
	r.Group(func(r chi.Router) {
		r.Use(pwaHeaders)
		r.Get("/setup", setupHandler(logger))
	})
	polls := newActivePolls()
	r.Group(func(r chi.Router) {
		r.Use(auth.WithBearer(s))
		r.Get("/v1/poll", pollHandler(q, s, pollTimeout, logger, polls))
	})
	r.Group(func(r chi.Router) {
		r.Use(auth.WithBookmark(s, logger, onUnknownBookmark(limiter)))
		r.Use(pwaHeaders)
		r.Get("/d/{secret}", dashboardHandler(s, logger, onlineWindow))
		r.Get("/d/{secret}/status", deviceStatusHandler(s, logger, onlineWindow))
		r.Get("/d/{secret}/app.webmanifest", bookmarkManifestHandler(logger))
		r.Post("/d/{secret}/wake/{id}", pwaWakeHandler(q, s, limiter, wakeDeliveryWait, onlineWindow))
		r.Post("/d/{secret}/targets", addTargetHandler(s, logger))
		r.Delete("/d/{secret}/targets/{id}", deleteTargetHandler(s))
	})
	r.Mount("/static/", ui.StaticHandler())
	return r
}

// devicePresence classifies a device's last_seen against the online window into
// the UI's three-state Presence model. A zero last_seen means the device has
// never polled (never-seen / first-run), distinct from seen-but-stale (offline).
func devicePresence(lastSeen time.Time, everSeen bool, now time.Time, onlineWindow time.Duration) ui.Presence {
	if !everSeen || lastSeen.IsZero() {
		return ui.PresenceNeverSeen
	}
	if now.Sub(lastSeen) < onlineWindow {
		return ui.PresenceOnline
	}
	return ui.PresenceOffline
}

// humanizeSince renders d as a coarse, user-facing "ago" magnitude (no JS clock
// needed). Sub-minute durations round up to "less than a minute".
func humanizeSince(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		n := int(d / time.Minute)
		return plural(n, "minute")
	case d < 24*time.Hour:
		n := int(d / time.Hour)
		return plural(n, "hour")
	default:
		n := int(d / (24 * time.Hour))
		return plural(n, "day")
	}
}

func plural(n int, unit string) string {
	s := strconv.Itoa(n) + " " + unit
	if n != 1 {
		s += "s"
	}
	return s
}

// deviceStatusView builds the dashboard presence pill view-model for a device.
func deviceStatusView(secret string, p lastSeenResult, onlineWindow time.Duration, now time.Time) ui.DeviceStatus {
	v := ui.DeviceStatus{
		Secret:   secret,
		Presence: devicePresence(p.lastSeen, p.everSeen, now, onlineWindow),
	}
	if v.Presence == ui.PresenceOffline {
		v.LastSeenAgo = humanizeSince(now.Sub(p.lastSeen))
	}
	return v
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
func landingHandler(logger zerolog.Logger, contactReady bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := ui.RenderLanding(&buf, ui.Landing{ContactReady: contactReady, RequestSent: r.URL.Query().Get("request") == "sent"}); err != nil {
			logger.Warn().Err(err).Msg("render landing")
			http.Error(w, "render landing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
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

func dashboardHandler(s *store.Store, logger zerolog.Logger, onlineWindow time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID := auth.DeviceID(r.Context())
		targets, err := s.ListTargetsByDevice(deviceID)
		if err != nil {
			http.Error(w, "list targets", http.StatusInternalServerError)
			return
		}
		secret := chi.URLParam(r, "secret")
		rows := make([]ui.Row, len(targets))
		for i, t := range targets {
			rows[i] = ui.RowFromTarget(t, secret)
		}

		status := deviceStatusView(secret, lookupLastSeen(s, deviceID, logger), onlineWindow, time.Now())

		var buf bytes.Buffer
		if err := ui.RenderDashboard(&buf, ui.Dashboard{Secret: secret, DeviceID: deviceID, Rows: rows, Status: status}); err != nil {
			logger.Warn().Err(err).Msg("render dashboard")
			http.Error(w, "render dashboard", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

// lastSeenResult bundles a device's presence inputs so the helper signature
// stays small. everSeen is false when the device has never polled.
type lastSeenResult struct {
	lastSeen time.Time
	everSeen bool
}

// lookupLastSeen reads the bookmark-authed device's last_seen. A lookup miss is
// treated as "never seen" rather than a hard error: the device id came from a
// validated bookmark, so a miss is a transient DB hiccup we'd rather render as
// the (safe) waiting state than a 500 over the whole dashboard.
func lookupLastSeen(s *store.Store, deviceID string, logger zerolog.Logger) lastSeenResult {
	dev, err := s.GetDeviceByID(deviceID)
	if err != nil {
		logger.Warn().Err(err).Msg("dashboard: lookup device presence")
		return lastSeenResult{}
	}
	return lastSeenResult{lastSeen: dev.LastSeen, everSeen: !dev.LastSeen.IsZero()}
}

// deviceStatusHandler serves the dashboard presence pill on its own, for the
// HTMX every-5s refresh. Bookmark-authed (device id from context), pwaHeaders
// applied by the group — the bookmark secret never appears in the body, only
// the same /d/{secret}/status poll URL the pill already self-refreshes.
func deviceStatusHandler(s *store.Store, logger zerolog.Logger, onlineWindow time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := chi.URLParam(r, "secret")
		deviceID := auth.DeviceID(r.Context())
		status := deviceStatusView(secret, lookupLastSeen(s, deviceID, logger), onlineWindow, time.Now())

		var buf bytes.Buffer
		if err := ui.RenderDeviceStatus(&buf, status); err != nil {
			logger.Warn().Err(err).Msg("render device status")
			http.Error(w, "render device status", http.StatusInternalServerError)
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
			if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		label := strings.TrimSpace(r.FormValue("label"))
		rawMAC := strings.TrimSpace(r.FormValue("mac"))
		if label == "" || rawMAC == "" {
			http.Error(w, "label and mac are required", http.StatusBadRequest)
			return
		}
		if len(label) > 128 {
			http.Error(w, "label must be at most 128 bytes", http.StatusBadRequest)
			return
		}
		hw, err := net.ParseMAC(rawMAC)
		if err != nil || len(hw) != 6 || hw[0]&1 != 0 {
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
			if errors.Is(err, store.ErrCapacity) {
				http.Error(w, "target limit reached", http.StatusConflict)
				return
			}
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

func pwaWakeHandler(q *queue.Queue, s *store.Store, limiter *ratelimit.Limiter, wakeDeliveryWait, onlineWindow time.Duration) http.HandlerFunc {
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

		// Honest offline feedback: if the box hasn't checked in within the online
		// window, don't queue a wake that would only fire (stale) on its next
		// reconnect — answer 202 immediately so the user learns it didn't go
		// through, without the full wakeDeliveryWait dead-air. A DB hiccup
		// (err != nil) is not grounds to block a wake, so we only short-circuit on
		// a confident "offline" reading.
		if dev, derr := s.GetDeviceByID(deviceID); derr == nil &&
			devicePresence(dev.LastSeen, !dev.LastSeen.IsZero(), time.Now(), onlineWindow) != ui.PresenceOnline {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		ack, queued := q.PushWithAck(t.DeviceID, queue.Command{Target: t.MAC})
		if !queued {
			http.Error(w, "queue full", http.StatusServiceUnavailable)
			return
		}

		// Honest feedback: wait briefly for a connected device to dequeue the
		// command. Delivered → 200; nobody picked it up in time → 202 (queued,
		// box probably offline). The buffered queue holds the command either
		// way, so a 202 still wakes the PC once the device reconnects.
		timer := time.NewTimer(wakeDeliveryWait)
		defer timer.Stop()
		select {
		case <-ack:
			w.WriteHeader(http.StatusOK)
		case <-timer.C:
			w.WriteHeader(http.StatusAccepted)
		case <-r.Context().Done():
			return
		}
	}
}

type activePolls struct {
	mu      sync.Mutex
	devices map[string]bool
}

func newActivePolls() *activePolls { return &activePolls{devices: make(map[string]bool)} }

func (p *activePolls) acquire(deviceID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.devices[deviceID] {
		return false
	}
	p.devices[deviceID] = true
	return true
}

func (p *activePolls) release(deviceID string) {
	p.mu.Lock()
	delete(p.devices, deviceID)
	p.mu.Unlock()
}

func pollHandler(q *queue.Queue, s *store.Store, pollTimeout time.Duration, logger zerolog.Logger, polls *activePolls) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID := auth.DeviceID(r.Context())
		if !polls.acquire(deviceID) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "poll already active", http.StatusConflict)
			return
		}
		defer polls.release(deviceID)

		// Stamp presence at the start of the poll, before blocking in q.Wait, so
		// a device parked in a long-poll still reads as recently-seen. Best
		// effort: a stamp hiccup must not fail an otherwise-working poll.
		if err := s.TouchLastSeen(deviceID, time.Now().UTC()); err != nil {
			logger.Warn().Err(err).Msg("poll: touch last_seen")
		}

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
