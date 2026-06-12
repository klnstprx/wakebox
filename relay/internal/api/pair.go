package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"

	"github.com/rs/zerolog"
)

// pairTsPastWindow caps how far behind server time the device may claim. ESP32
// NTP sync occasionally lags by tens of seconds; 5 min absorbs that without
// opening a meaningful replay window (the monotonic last_pair_ts column closes
// in-window replays anyway).
//
// pairTsFutureWindow is asymmetric and tight — devices shouldn't be running
// ahead of NTP. 30s tolerates a moderate clock skew during the first pair
// before NTP has fully settled.
const (
	pairTsPastWindow   = 300 * time.Second
	pairTsFutureWindow = 30 * time.Second
)

// pairHMACVersion prefixes the HMAC input. If the wire format ever changes
// (e.g. add a device_token nonce), bumping this tag makes the new HMACs
// reject against pre-rotation server state and vice versa.
const pairHMACVersion = "v1"

type pairRequest struct {
	DeviceID string `json:"device_id"`
	TS       int64  `json:"ts"`
	HMAC     string `json:"hmac"`
}

type pairResponse struct {
	DeviceToken string `json:"device_token"`
}

// pairHandler implements POST /v1/devices/pair. Unauthenticated; subject to
// the per-IP unauth bucket. Anti-enumeration: unknown device, wrong HMAC, and
// stale ts all return 401 — no signal lets a scanner distinguish them.
// Replay-within-window (ts <= last_pair_ts) returns 409 since it implies the
// caller is a relay-aware attacker, not random scanner noise.
func pairHandler(s *store.Store, limiter *ratelimit.Limiter, logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, retry := limiter.AllowUnauthIP(limiter.ClientIP(r)); !ok {
			write429(w, retry)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)

		var req pairRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			if decodeBodyTooLarge(w, err) {
				return
			}
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if req.DeviceID == "" || req.HMAC == "" || req.TS == 0 {
			http.Error(w, "device_id, ts, hmac required", http.StatusBadRequest)
			return
		}

		now := time.Now().UTC()
		if !inPairTsWindow(req.TS, now) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		factorySecret, err := s.GetFactorySecret(req.DeviceID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				logger.Error().Err(err).Str("device_id", req.DeviceID).Msg("pair: lookup factory_secret")
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !verifyPairHMAC(factorySecret, req.DeviceID, req.TS, req.HMAC) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		newToken, err := auth.NewToken()
		if err != nil {
			logger.Error().Err(err).Msg("pair: mint device_token")
			http.Error(w, "internal", http.StatusInternalServerError)
			return
		}

		err = s.Pair(req.DeviceID, auth.HashToken(newToken), req.TS, now)
		switch {
		case err == nil:
			// fall through to success
		case errors.Is(err, store.ErrStaleTs):
			http.Error(w, "replay", http.StatusConflict)
			return
		case errors.Is(err, store.ErrNotFound):
			// Race window between GetFactorySecret and Pair (device deleted
			// mid-handshake). Collapse to 401, same as other not-found paths.
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		default:
			logger.Error().Err(err).Str("device_id", req.DeviceID).Msg("pair: store")
			http.Error(w, "internal", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(pairResponse{DeviceToken: newToken}); err != nil {
			logger.Warn().Err(err).Msg("pair: encode response")
		}
	}
}

// inPairTsWindow returns true if ts is within [now-past, now+future] inclusive.
// Asymmetric on purpose; see the const block above.
func inPairTsWindow(ts int64, now time.Time) bool {
	nowS := now.Unix()
	return ts >= nowS-int64(pairTsPastWindow.Seconds()) && ts <= nowS+int64(pairTsFutureWindow.Seconds())
}

// verifyPairHMAC recomputes the expected HMAC and constant-time-compares
// against the supplied one. Returns false on decode error or mismatch.
func verifyPairHMAC(factorySecret, deviceID string, ts int64, suppliedB64 string) bool {
	supplied, err := base64.RawURLEncoding.DecodeString(suppliedB64)
	if err != nil {
		return false
	}
	expected := computePairHMAC(factorySecret, deviceID, ts)
	return hmac.Equal(expected, supplied)
}

// computePairHMAC builds the canonical message and signs it. Exported via the
// test helper file (see pair_test.go) so the device-side wire format can be
// asserted from outside the package without rebuilding the algorithm.
func computePairHMAC(factorySecret, deviceID string, ts int64) []byte {
	mac := hmac.New(sha256.New, []byte(factorySecret))
	mac.Write([]byte(pairHMACVersion))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(deviceID))
	mac.Write([]byte{'\n'})
	mac.Write([]byte(strconv.FormatInt(ts, 10)))
	return mac.Sum(nil)
}
