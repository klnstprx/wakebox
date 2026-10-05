package api

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"wakebox/relay/internal/contact"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"
)

func contactHandler(s *store.Store, limiter *ratelimit.Limiter, sender contact.Sender) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Request is too large or invalid.", 400)
			return
		}
		if r.PostForm.Get("company") != "" {
			contactSuccess(w, r)
			return
		}
		email := strings.TrimSpace(r.PostForm.Get("email"))
		message := strings.TrimSpace(r.PostForm.Get("message"))
		if !contact.ValidAddress(email) || len(message) == 0 || len(message) > 2000 {
			http.Error(w, "Enter a valid email and a message of at most 2000 bytes.", 400)
			return
		}
		if sender == nil {
			http.Error(w, "Access requests are temporarily unavailable. Please try again later.", 503)
			return
		}
		if err := s.AllowContact(limiter.ClientIP(r), time.Now().UTC()); err != nil {
			if errors.Is(err, store.ErrRateLimited) {
				w.Header().Set("Retry-After", "3600")
				http.Error(w, "Too many access requests. Please try again in an hour.", http.StatusTooManyRequests)
			} else {
				http.Error(w, "Unable to send request. Please try later.", 503)
			}
			return
		}
		if err := sender.Send(r.Context(), email, message); err != nil {
			http.Error(w, "Unable to send request. Please try again later.", 502)
			return
		}
		contactSuccess(w, r)
	}
}

func contactSuccess(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/?request=sent#request-access", http.StatusSeeOther)
}
