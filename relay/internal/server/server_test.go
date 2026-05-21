package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"wakebox/relay/internal/server"
)

// TestRun_DrainsShortRequests covers handlers that don't observe ctx and
// finish on their own within the shutdown grace window. Shutdown must wait
// for them rather than ripping the connection.
func TestRun_DrainsShortRequests(t *testing.T) {
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Deliberately ignores r.Context() — models a short handler that
		// just needs to finish whatever it's doing.
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("done"))
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() {
		runErr <- server.Run(ctx, ln, slow, 3*time.Second)
	}()

	type result struct {
		status int
		body   string
		err    error
	}
	reqResult := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			reqResult <- result{err: err}
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		reqResult <- result{status: resp.StatusCode, body: string(body)}
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case r := <-reqResult:
		if r.err != nil {
			t.Fatalf("in-flight request failed: %v", r.err)
		}
		if r.status != http.StatusOK {
			t.Errorf("in-flight status = %d, want 200 (Shutdown must drain, not abort)", r.status)
		}
		if r.body != "done" {
			t.Errorf("in-flight body = %q, want %q", r.body, "done")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight request never returned")
	}

	select {
	case err := <-runErr:
		if err != nil {
			t.Errorf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run never returned after shutdown")
	}
}

// TestRun_CancelsLongRequestsViaBaseContext covers the production case
// that matters: a long-polling handler observes r.Context().Done() and
// returns a "no data" response promptly when shutdown begins. Without
// BaseContext cancellation, pollHandler's q.Wait would hold the server
// up for its full pollTimeout on every restart.
func TestRun_CancelsLongRequestsViaBaseContext(t *testing.T) {
	longPoll := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			w.WriteHeader(http.StatusNoContent)
		case <-time.After(30 * time.Second):
			w.WriteHeader(http.StatusInternalServerError)
		}
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	runStart := time.Now()
	go func() {
		runErr <- server.Run(ctx, ln, longPoll, 5*time.Second)
	}()

	reqStatus := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			reqStatus <- -1
			return
		}
		defer resp.Body.Close()
		reqStatus <- resp.StatusCode
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case status := <-reqStatus:
		if status != http.StatusNoContent {
			t.Errorf("status = %d, want 204 (handler should observe ctx cancel)", status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long-poll never returned — BaseContext cancel did not reach handler")
	}

	select {
	case err := <-runErr:
		if err != nil {
			t.Errorf("Run returned error: %v", err)
		}
		if elapsed := time.Since(runStart); elapsed > 3*time.Second {
			t.Errorf("Run took %v to return; shutdown should be fast when handler observes cancel", elapsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run never returned after shutdown")
	}
}

func TestRun_ReturnsOnListenerClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	runErr := make(chan error, 1)
	go func() {
		runErr <- server.Run(t.Context(), ln, http.NotFoundHandler(), 5*time.Second)
	}()

	// Close the listener out from under Serve. Run must observe the Serve
	// error and return promptly — not deadlock on ctx.Done that will never come.
	ln.Close()

	select {
	case err := <-runErr:
		if err == nil {
			t.Error("Run returned nil; want non-nil listener error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after listener was closed")
	}
}
