package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"

	"wakebox/relay/internal/store"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
)

type ctxKey int

const (
	deviceIDKey ctxKey = iota
	bookmarkHashKey
)

const (
	HeaderAuthorization = "Authorization"
	BearerPrefix        = "Bearer "
)

func DeviceID(ctx context.Context) string {
	v, _ := ctx.Value(deviceIDKey).(string)
	return v
}

// BookmarkHash returns the HashToken of the bookmark secret authenticated by
// WithBookmark, or "" if the request didn't pass through that middleware.
// Lets downstream handlers key per-bookmark state without re-hashing.
func BookmarkHash(ctx context.Context) string {
	v, _ := ctx.Value(bookmarkHashKey).(string)
	return v
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// NewToken returns 32 bytes of crypto/rand base64url-encoded (43 chars). Used
// for device_tokens, bookmark secrets, factory_secrets, and pair_tokens — all
// share the same opaque-random shape, and minting them through one helper
// keeps the entropy/encoding decision in one place.
func NewToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func WithBearer(s *store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearerToken(r.Header.Get(HeaderAuthorization))
			if !ok {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			dev, err := s.GetDeviceByTokenHash(HashToken(raw))
			if err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), deviceIDKey, dev.ID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// WithBookmark authenticates `/d/{secret}/...` routes. On lookup failure
// (unknown secret) it calls notFound instead of writing 404 inline, so
// callers can layer additional concerns (e.g. an unauth-IP rate limit that
// returns 429 once the bucket is drained).
func WithBookmark(s *store.Store, logger zerolog.Logger, notFound http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			secret := chi.URLParam(r, "secret")
			if secret == "" {
				notFound(w, r)
				return
			}
			hash := HashToken(secret)
			bm, err := s.GetBookmarkBySecretHash(hash)
			if err != nil {
				notFound(w, r)
				return
			}
			// Best-effort: failing to refresh last_used_at must not block the
			// request, so log and continue.
			if err := s.TouchBookmark(hash); err != nil {
				logger.Warn().Err(err).Msg("touch bookmark")
			}
			ctx := context.WithValue(r.Context(), deviceIDKey, bm.DeviceID)
			ctx = context.WithValue(ctx, bookmarkHashKey, hash)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func bearerToken(header string) (string, bool) {
	tok, ok := strings.CutPrefix(header, BearerPrefix)
	if !ok || tok == "" {
		return "", false
	}
	return tok, true
}
