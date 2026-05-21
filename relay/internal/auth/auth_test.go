package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
)

const (
	testToken  = "raw-token-abc123"
	testSecret = "raw-bookmark-secret-xyz"
)

func newStoreWithDevice(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	if err := s.InsertDevice(store.Device{
		ID:              "WB-DEAD01",
		DeviceTokenHash: auth.HashToken(testToken),
		CreatedAt:       time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertDevice: %v", err)
	}
	if err := s.InsertBookmark(store.Bookmark{
		SecretHash: auth.HashToken(testSecret),
		DeviceID:   "WB-DEAD01",
		Label:      "phone",
		CreatedAt:  time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertBookmark: %v", err)
	}
	return s
}

func bookmarkRouter(s *store.Store, inner http.Handler) http.Handler {
	r := chi.NewRouter()
	r.With(auth.WithBookmark(s, zerolog.Nop(), http.NotFound)).Get("/d/{secret}", inner.ServeHTTP)
	return r
}

func TestBookmarkAuth_AcceptsValidSecret(t *testing.T) {
	s := newStoreWithDevice(t)

	var gotDeviceID string
	router := bookmarkRouter(s, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDeviceID = auth.DeviceID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/d/"+testSecret, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if gotDeviceID != "WB-DEAD01" {
		t.Errorf("ctx device-id = %q, want WB-DEAD01", gotDeviceID)
	}
}

func TestBookmarkAuth_UpdatesLastUsed(t *testing.T) {
	s := newStoreWithDevice(t)

	before, err := s.GetBookmarkBySecretHash(auth.HashToken(testSecret))
	if err != nil {
		t.Fatalf("GetBookmarkBySecretHash: %v", err)
	}
	if !before.LastUsedAt.IsZero() {
		t.Fatalf("precondition: LastUsedAt should be zero, got %v", before.LastUsedAt)
	}

	router := bookmarkRouter(s, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/d/"+testSecret, nil)
	router.ServeHTTP(httptest.NewRecorder(), req)

	after, err := s.GetBookmarkBySecretHash(auth.HashToken(testSecret))
	if err != nil {
		t.Fatalf("GetBookmarkBySecretHash: %v", err)
	}
	if after.LastUsedAt.IsZero() {
		t.Errorf("LastUsedAt was not updated after successful auth")
	}
}

func TestBookmarkAuth_RejectsUnknownSecret(t *testing.T) {
	s := newStoreWithDevice(t)

	called := false
	router := bookmarkRouter(s, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/d/not-a-real-secret", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (don't leak existence)", rec.Code)
	}
	if called {
		t.Errorf("inner handler should not have been called")
	}
}

func TestBearerAuth_Rejects(t *testing.T) {
	s := newStoreWithDevice(t)

	cases := []struct {
		name   string
		header string
	}{
		{"missing", ""},
		{"wrong scheme", "Basic " + testToken},
		{"empty token", auth.BearerPrefix},
		{"unknown token", auth.BearerPrefix + "this-token-is-not-in-the-db"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			handler := auth.WithBearer(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				req.Header.Set(auth.HeaderAuthorization, tc.header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", rec.Code)
			}
			if called {
				t.Errorf("inner handler should not have been called")
			}
		})
	}
}

func TestBearerAuth_AcceptsValidToken(t *testing.T) {
	s := newStoreWithDevice(t)

	var gotDeviceID string
	handler := auth.WithBearer(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDeviceID = auth.DeviceID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/anything", nil)
	req.Header.Set(auth.HeaderAuthorization, auth.BearerPrefix+testToken)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if gotDeviceID != "WB-DEAD01" {
		t.Errorf("ctx device-id = %q, want WB-DEAD01", gotDeviceID)
	}
}
