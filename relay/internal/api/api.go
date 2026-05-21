package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/store"
	"wakebox/relay/internal/ui"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type pollResponse struct {
	Target string `json:"target"`
}

func NewRouter(q *queue.Queue, s *store.Store, pollTimeout time.Duration) http.Handler {
	r := chi.NewRouter()
	r.Use(redactingLogger)
	r.Use(middleware.Recoverer)
	r.Get("/healthz", healthzHandler(s))
	r.Group(func(r chi.Router) {
		r.Use(auth.WithBearer(s))
		r.Get("/v1/poll", pollHandler(q, pollTimeout))
	})
	r.Group(func(r chi.Router) {
		r.Use(auth.WithBookmark(s))
		r.Use(pwaHeaders)
		r.Get("/d/{secret}", dashboardHandler(s))
		r.Post("/d/{secret}/wake/{id}", pwaWakeHandler(q, s))
		r.Post("/d/{secret}/targets", addTargetHandler(s))
		r.Delete("/d/{secret}/targets/{id}", deleteTargetHandler(s))
	})
	r.Mount("/static/", ui.StaticHandler())
	return r
}

// redactingLogger replaces chi's default Logger. The default writes the full
// request URL — including /d/<bookmark-secret>/... — to stdout, which would
// hand a working credential to anyone with log access.
func redactingLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		defer func() {
			log.Printf("%s %s %d %s", r.Method, redactPath(r.URL.Path), ww.Status(), time.Since(start))
		}()
		next.ServeHTTP(ww, r)
	})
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

func dashboardHandler(s *store.Store) http.HandlerFunc {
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
			log.Printf("render dashboard: %v", err)
			http.Error(w, "render dashboard", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

func addTargetHandler(s *store.Store) http.HandlerFunc {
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
			log.Printf("render target row: %v", err)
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

func pwaWakeHandler(q *queue.Queue, s *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		targetID, ok := parseTargetID(w, r)
		if !ok {
			return
		}

		t, err := s.GetTargetByIDForDevice(targetID, auth.DeviceID(r.Context()))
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

func pollHandler(q *queue.Queue, pollTimeout time.Duration) http.HandlerFunc {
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
			log.Printf("encode poll response: %v", err)
		}
	}
}
