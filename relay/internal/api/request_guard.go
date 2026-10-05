package api

import (
	"net/http"
	"strings"

	"wakebox/relay/internal/ratelimit"
)

// Bound dynamic requests before authentication, JSON parsing or SQLite work.
// Static files bypass this budget so firmware installation remains usable.
func requestGuard(limiter *ratelimit.Limiter) func(http.Handler) http.Handler {
	active := make(chan struct{}, 256)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/contact" && !strings.HasPrefix(r.URL.Path, "/v1/") && !strings.HasPrefix(r.URL.Path, "/d/") {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			if ok, retry := limiter.AllowRequestIP(limiter.ClientIP(r)); !ok {
				write429(w, retry)
				return
			}
			if r.ContentLength > maxRequestBody {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
			select {
			case active <- struct{}{}:
				defer func() { <-active }()
			default:
				w.Header().Set("Retry-After", "5")
				http.Error(w, "server busy", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
