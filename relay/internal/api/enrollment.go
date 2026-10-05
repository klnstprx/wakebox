package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
)

const (
	enrollmentLifetime = 30 * time.Minute
	receiptLifetime    = 24 * time.Hour
	maxRequestBody     = 4 << 10
)

type EnrollmentConfig struct {
	RegistrationEnabled bool
	Limits              store.EnrollmentLimits
	Now                 func() time.Time
}

func enrollmentConfigFromEnv() EnrollmentConfig {
	limits := store.DefaultEnrollmentLimits()
	limits.ActiveDevices = envPositiveInt("WAKEBOX_MAX_DIY_DEVICES", limits.ActiveDevices)
	limits.PendingEnrollments = envPositiveInt("WAKEBOX_MAX_PENDING_ENROLLMENTS", limits.PendingEnrollments)
	limits.CompletionReceipts = envPositiveInt("WAKEBOX_MAX_ENROLLMENT_RECEIPTS", limits.CompletionReceipts)
	limits.CreationsPerIPHour = envPositiveInt("WAKEBOX_ENROLLMENTS_PER_IP_HOUR", limits.CreationsPerIPHour)
	return EnrollmentConfig{RegistrationEnabled: os.Getenv("WAKEBOX_ENROLLMENT_ENABLED") == "1", Limits: limits, Now: time.Now}
}

func envPositiveInt(name string, fallback int) int {
	n, err := strconv.Atoi(os.Getenv(name))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func normalizeEnrollmentConfig(c EnrollmentConfig) EnrollmentConfig {
	d := store.DefaultEnrollmentLimits()
	if c.Limits.ActiveDevices <= 0 {
		c.Limits.ActiveDevices = d.ActiveDevices
	}
	if c.Limits.PendingEnrollments <= 0 {
		c.Limits.PendingEnrollments = d.PendingEnrollments
	}
	if c.Limits.CompletionReceipts <= 0 {
		c.Limits.CompletionReceipts = d.CompletionReceipts
	}
	if c.Limits.CreationsPerIPHour <= 0 {
		c.Limits.CreationsPerIPHour = d.CreationsPerIPHour
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

type createEnrollmentRequest struct {
	InviteCode  string `json:"invite_code"`
	Purpose     string `json:"purpose"`
	OwnerSecret string `json:"owner_secret"`
	SetupSecret string `json:"setup_secret"`
}

type enrollmentResponse struct {
	ID        string    `json:"id"`
	Purpose   string    `json:"purpose"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expires_at"`
	DeviceID  string    `json:"device_id,omitempty"`
}

func createEnrollmentHandler(s *store.Store, limiter *ratelimit.Limiter, logger zerolog.Logger, cfg EnrollmentConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		var req createEnrollmentRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
				writeEnrollmentAPIError(w, http.StatusRequestEntityTooLarge, "request_body_too_large")
			} else {
				writeEnrollmentAPIError(w, http.StatusBadRequest, "invalid_json")
			}
			return
		}
		if (req.Purpose != "register" && req.Purpose != "recover") || !validSecret(req.OwnerSecret) || !validSecret(req.SetupSecret) || req.OwnerSecret == req.SetupSecret {
			writeEnrollmentAPIError(w, http.StatusBadRequest, "invalid_enrollment_credentials")
			return
		}
		id, err := randomID("enr-", 16)
		if err != nil {
			writeEnrollmentAPIError(w, http.StatusInternalServerError, "internal")
			return
		}
		now := cfg.Now().UTC()
		e, err := s.CreateEnrollment(store.CreateEnrollmentParams{
			InviteHash: auth.HashToken(strings.TrimSpace(req.InviteCode)),
			ID:         id, Purpose: req.Purpose, OwnerSecretHash: auth.HashToken(req.OwnerSecret), SetupSecretHash: auth.HashToken(req.SetupSecret),
			ClientIP: limiter.ClientIP(r), Now: now, ExpiresAt: now.Add(enrollmentLifetime), RegistrationEnabled: cfg.RegistrationEnabled, Limits: cfg.Limits,
		})
		if err != nil {
			writeEnrollmentError(w, err)
			return
		}
		writeEnrollmentJSON(w, http.StatusCreated, e)
	}
}

func getEnrollmentHandler(s *store.Store, cfg EnrollmentConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := enrollmentBearer(r.Header.Get(auth.HeaderAuthorization))
		if !ok || !validSecret(raw) {
			writeEnrollmentAPIError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		e, err := s.GetEnrollmentForOwner(chi.URLParam(r, "id"), auth.HashToken(raw), cfg.Now().UTC())
		if err != nil {
			if errors.Is(err, store.ErrEnrollmentExpired) {
				writeEnrollmentError(w, err)
			} else if errors.Is(err, store.ErrNotFound) {
				writeEnrollmentAPIError(w, http.StatusUnauthorized, "unauthorized")
			} else {
				writeEnrollmentAPIError(w, http.StatusInternalServerError, "internal")
			}
			return
		}
		writeEnrollmentJSON(w, http.StatusOK, e)
	}
}

type redeemEnrollmentRequest struct {
	Purpose        string `json:"purpose"`
	DeviceID       string `json:"device_id,omitempty"`
	PollingToken   string `json:"polling_token"`
	RecoverySecret string `json:"recovery_secret"`
}

func redeemEnrollmentHandler(s *store.Store, logger zerolog.Logger, cfg EnrollmentConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setupSecret, ok := enrollmentBearer(r.Header.Get(auth.HeaderAuthorization))
		if !ok || !validSecret(setupSecret) {
			writeEnrollmentAPIError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		var req redeemEnrollmentRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
				writeEnrollmentAPIError(w, http.StatusRequestEntityTooLarge, "request_body_too_large")
			} else {
				writeEnrollmentAPIError(w, http.StatusBadRequest, "invalid_json")
			}
			return
		}
		if (req.Purpose != "register" && req.Purpose != "recover") || !validSecret(req.PollingToken) || !validSecret(req.RecoverySecret) {
			writeEnrollmentAPIError(w, http.StatusBadRequest, "invalid_device_credentials")
			return
		}
		if !validDeviceID(req.DeviceID) {
			writeEnrollmentAPIError(w, http.StatusBadRequest, "invalid_device_id")
			return
		}
		deviceID := req.DeviceID
		now := cfg.Now().UTC()
		e, err := s.RedeemEnrollment(store.RedeemEnrollmentParams{
			ID: chi.URLParam(r, "id"), Purpose: req.Purpose, SetupSecretHash: auth.HashToken(setupSecret), DeviceID: deviceID,
			PollingTokenHash: auth.HashToken(req.PollingToken), RecoverySecretHash: auth.HashToken(req.RecoverySecret), Now: now, ReceiptExpiresAt: now.Add(receiptLifetime), Limits: cfg.Limits,
		})
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrEnrollmentConflict) && !errors.Is(err, store.ErrEnrollmentExpired) && !errors.Is(err, store.ErrCapacity) {
				logger.Error().Err(err).Msg("redeem enrollment")
			}
			writeEnrollmentError(w, err)
			return
		}
		writeEnrollmentJSON(w, http.StatusOK, e)
	}
}

func writeEnrollmentJSON(w http.ResponseWriter, status int, e store.Enrollment) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(enrollmentResponse{ID: e.ID, Purpose: e.Purpose, Status: e.State, ExpiresAt: e.ExpiresAt, DeviceID: e.DeviceID})
}

func writeEnrollmentError(w http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "internal"
	switch {
	case errors.Is(err, store.ErrInviteInvalid):
		status, code = http.StatusForbidden, "invite_invalid_or_unavailable"
	case errors.Is(err, store.ErrEnrollmentDisabled):
		w.Header().Set("Retry-After", "3600")
		status, code = http.StatusServiceUnavailable, "registration_disabled"
	case errors.Is(err, store.ErrRateLimited):
		w.Header().Set("Retry-After", "3600")
		status, code = http.StatusTooManyRequests, "rate_limited"
	case errors.Is(err, store.ErrCapacity):
		w.Header().Set("Retry-After", "300")
		status, code = http.StatusServiceUnavailable, "capacity_reached"
	case errors.Is(err, store.ErrEnrollmentExpired):
		status, code = http.StatusGone, "enrollment_expired"
	case errors.Is(err, store.ErrEnrollmentConflict):
		status, code = http.StatusConflict, "conflicting_redemption"
	case errors.Is(err, store.ErrNotFound):
		status, code = http.StatusUnauthorized, "unauthorized"
	}
	writeEnrollmentAPIError(w, status, code)
}

func writeEnrollmentAPIError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func enrollmentBearer(header string) (string, bool) {
	raw, ok := strings.CutPrefix(header, auth.BearerPrefix)
	return raw, ok && raw != ""
}

func validSecret(raw string) bool {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	return err == nil && len(b) == 32
}

func validDeviceID(id string) bool {
	if !strings.HasPrefix(id, "WB-") || len(id) != 19 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(id, "WB-"))
	return err == nil
}

func randomID(prefix string, byteCount int) (string, error) {
	b := make([]byte, byteCount)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

func legacyReenrollmentHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGone)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "re_enrollment_required", "setup_url": "/setup"})
	}
}
