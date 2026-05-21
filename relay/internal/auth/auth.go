package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"strings"

	"wakebox/relay/internal/store"

	"github.com/go-chi/chi/v5"
)

type ctxKey int

const deviceIDKey ctxKey = 0

const (
	HeaderAuthorization = "Authorization"
	BearerPrefix        = "Bearer "
)

func DeviceID(ctx context.Context) string {
	v, _ := ctx.Value(deviceIDKey).(string)
	return v
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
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

func WithBookmark(s *store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			secret := chi.URLParam(r, "secret")
			if secret == "" {
				http.NotFound(w, r)
				return
			}
			hash := HashToken(secret)
			bm, err := s.GetBookmarkBySecretHash(hash)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			// Best-effort: failing to refresh last_used_at must not block the
			// request, so log and continue.
			if err := s.TouchBookmark(hash); err != nil {
				log.Printf("touch bookmark: %v", err)
			}
			ctx := context.WithValue(r.Context(), deviceIDKey, bm.DeviceID)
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
