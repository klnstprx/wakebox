package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wakebox/relay/internal/queue"
)

func TestWakeHandler_QueuesCommand(t *testing.T) {
	q := queue.New()
	router := NewRouter(q, time.Second)

	body := `{"target":"AA:BB:CC:DD:EE:FF"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/wake", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd, err := q.Wait(ctx, hardcodedDeviceID)
	if err != nil {
		t.Fatalf("queue.Wait: %v", err)
	}
	if cmd.Target != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("queued target = %q, want AA:BB:CC:DD:EE:FF", cmd.Target)
	}
}

func TestPollHandler_ReturnsCommand(t *testing.T) {
	q := queue.New()
	router := NewRouter(q, time.Second)

	cmd := queue.Command{Target: "AA:BB:CC:DD:EE:FF"}
	q.Push(hardcodedDeviceID, cmd)

	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Target string `json:"target"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	if resp.Target != cmd.Target {
		t.Errorf("response target = %q, want %q", resp.Target, cmd.Target)
	}
}
