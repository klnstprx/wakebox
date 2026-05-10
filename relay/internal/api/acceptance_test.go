package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/queue"
)

func TestAcceptance_WakeDeliveredViaPoll(t *testing.T) {
	if testing.Short() {
		t.Skip("acceptance test")
	}

	q := queue.New()
	server := httptest.NewServer(api.NewRouter(q, 5*time.Second))
	defer server.Close()

	var (
		wg         sync.WaitGroup
		pollStatus int
		pollBody   []byte
	)

	// Start the long-poll first so it's actually waiting when the wake arrives.
	wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/poll", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("poll: %v", err)
			return
		}
		defer resp.Body.Close()
		pollStatus = resp.StatusCode
		pollBody, _ = io.ReadAll(resp.Body)
	})

	// Give the poll a moment to enter Wait. This is a known race-tolerant pattern;
	// even if the wake races ahead, the buffered queue holds the command for the
	// poll to pick up.
	time.Sleep(100 * time.Millisecond)

	resp, err := http.Post(server.URL+"/v1/wake", "application/json",
		bytes.NewBufferString(`{"target":"AA:BB:CC:DD:EE:FF"}`))
	if err != nil {
		t.Fatalf("post wake: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("wake status = %d, want %d", resp.StatusCode, http.StatusAccepted)
	}

	wg.Wait()

	if pollStatus != http.StatusOK {
		t.Errorf("poll status = %d, want %d", pollStatus, http.StatusOK)
	}
	var got struct {
		Target string `json:"target"`
	}
	if err := json.Unmarshal(pollBody, &got); err != nil {
		t.Fatalf("unmarshal poll body %q: %v", pollBody, err)
	}
	if got.Target != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("target = %q, want AA:BB:CC:DD:EE:FF", got.Target)
	}
}
