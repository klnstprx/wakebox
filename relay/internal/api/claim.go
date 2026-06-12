package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"

	"github.com/rs/zerolog"
)

// maxRequestBody caps the bytes the unauthenticated endpoints will read. The
// per-IP bucket limits request *count*; this limits the size of each one so a
// single allowed request can't stream an arbitrarily large body at us. 4 KiB
// comfortably fits the small JSON/form payloads these handlers expect.
const maxRequestBody = 4 << 10

// decodeBodyTooLarge writes a 413 and returns true when err is the
// MaxBytesReader cap tripping. Callers fall through to their normal 400 path
// when it returns false. Shared by the JSON handlers (claim, pair) that wrap
// r.Body in http.MaxBytesReader before decoding.
func decodeBodyTooLarge(w http.ResponseWriter, err error) bool {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return true
	}
	return false
}

type claimRequest struct {
	DeviceID  string `json:"device_id"`
	PairToken string `json:"pair_token"`
}

type claimResponse struct {
	BookmarkURL string `json:"bookmark_url"`
}

// claimHandler implements POST /v1/devices/claim. Unauthenticated; subject to
// the per-IP unauth bucket (same Slice 2.5 Phase C scope as /d/<unknown>).
// "Unknown device" and "wrong pair_token" both return 404 (anti-enumeration
// per locked decision §Anti-enumeration); "already claimed" returns 410 so
// the PWA can distinguish "you need to reset" from "your QR is bogus".
func claimHandler(s *store.Store, limiter *ratelimit.Limiter, logger zerolog.Logger, baseURL string) http.HandlerFunc {
	base := strings.TrimRight(baseURL, "/")
	return func(w http.ResponseWriter, r *http.Request) {
		// Every unauth request consumes a token. Brute-forcing pair_tokens
		// against a known device_id has to fit inside the bucket too.
		if ok, retry := limiter.AllowUnauthIP(limiter.ClientIP(r)); !ok {
			write429(w, retry)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)

		var req claimRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			if decodeBodyTooLarge(w, err) {
				return
			}
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if req.DeviceID == "" || req.PairToken == "" {
			http.Error(w, "device_id and pair_token required", http.StatusBadRequest)
			return
		}

		bookmarkSecret, err := auth.NewToken()
		if err != nil {
			logger.Error().Err(err).Msg("claim: mint bookmark secret")
			http.Error(w, "internal", http.StatusInternalServerError)
			return
		}

		err = s.ClaimDevice(
			req.DeviceID,
			auth.HashToken(req.PairToken),
			auth.HashToken(bookmarkSecret),
			"",
			time.Now().UTC(),
		)
		switch {
		case err == nil:
			// fall through to success response
		case errors.Is(err, store.ErrNotFound):
			http.NotFound(w, r)
			return
		case errors.Is(err, store.ErrAlreadyClaimed):
			http.Error(w, "device already claimed", http.StatusGone)
			return
		default:
			logger.Error().Err(err).Str("device_id", req.DeviceID).Msg("claim: store")
			http.Error(w, "internal", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(claimResponse{
			BookmarkURL: base + "/d/" + bookmarkSecret,
		}); err != nil {
			logger.Warn().Err(err).Msg("claim: encode response")
		}
	}
}
