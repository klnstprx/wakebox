package api

import (
	"net/http"
	"strings"

	"wakebox/relay/internal/ratelimit"
)

// Concurrency budgets. Device long-polls park for up to 25 s each, so they
// get their own pool: sharing one budget let a few hundred online boards fill
// it and turn every dashboard, wake and enrollment into a 503. Authenticated
// polls are further bounded by one per device and the device cap.
const (
	maxActiveRequests = 256
	maxActivePolls    = 2048
)

// Bound dynamic requests before authentication, JSON parsing or SQLite work.
// Static files bypass this budget so firmware installation remains usable.
func requestGuard(limiter *ratelimit.Limiter) func(http.Handler) http.Handler {
	active := make(chan struct{}, maxActiveRequests)
	polls := make(chan struct{}, maxActivePolls)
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
			pool := active
			if r.URL.Path == "/v1/poll" {
				pool = polls
			}
			select {
			case pool <- struct{}{}:
				defer func() { <-pool }()
			default:
				w.Header().Set("Retry-After", "5")
				http.Error(w, "server busy", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
