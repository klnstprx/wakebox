package api

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"wakebox/relay/internal/ratelimit"
)

// fill parks n requests to path in h and returns a function that releases them.
func fill(t *testing.T, h http.Handler, path string, n int, entered chan struct{}) func() {
	t.Helper()
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		}()
	}
	for range n {
		<-entered
	}
	return wg.Wait
}

func parkingHandler(entered chan struct{}, release chan struct{}) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(204)
	})
}

func TestRequestConcurrencyBound(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{})
	defer l.Close()
	entered := make(chan struct{}, maxActiveRequests)
	release := make(chan struct{})
	h := requestGuard(l)(parkingHandler(entered, release))
	wait := fill(t, h, "/d/secret", maxActiveRequests, entered)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/d/secret", nil))
	close(release)
	wait()
	if w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("overflow: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/d/secret", nil))
	if w.Code != 204 {
		t.Fatalf("capacity not released: %d", w.Code)
	}
}

func TestParkedPollsDoNotStarveOtherRequests(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{})
	defer l.Close()
	entered := make(chan struct{}, maxActiveRequests+1)
	release := make(chan struct{})
	h := requestGuard(l)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/poll" {
			entered <- struct{}{}
			<-release
		}
		w.WriteHeader(204)
	}))
	// More online boards than the shared budget, each holding a long-poll.
	wait := fill(t, h, "/v1/poll", maxActiveRequests+1, entered)
	defer func() { close(release); wait() }()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/d/secret", nil))
	if w.Code != 204 {
		t.Fatalf("dashboard request while polls are parked: %d, want 204", w.Code)
	}
}

func TestPollConcurrencyBound(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{})
	defer l.Close()
	entered := make(chan struct{}, maxActivePolls)
	release := make(chan struct{})
	h := requestGuard(l)(parkingHandler(entered, release))
	wait := fill(t, h, "/v1/poll", maxActivePolls, entered)
	defer func() { close(release); wait() }()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/poll", nil))
	if w.Code != 503 {
		t.Fatalf("poll beyond the poll budget: %d, want 503", w.Code)
	}
}
