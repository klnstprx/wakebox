package api

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"wakebox/relay/internal/ratelimit"
)

func TestRequestConcurrencyBound(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{})
	defer l.Close()
	entered := make(chan struct{}, 256)
	release := make(chan struct{})
	h := requestGuard(l)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(204)
	}))
	var wg sync.WaitGroup
	for i := 0; i < 256; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/poll", nil))
		}()
	}
	for i := 0; i < 256; i++ {
		<-entered
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/poll", nil))
	close(release)
	wg.Wait()
	if w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("overflow: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/poll", nil))
	if w.Code != 204 {
		t.Fatalf("capacity not released: %d", w.Code)
	}
}
