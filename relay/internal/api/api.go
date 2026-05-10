package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
	"wakebox/relay/internal/queue"

	"github.com/go-chi/chi/v5"
)

// hardcodedDeviceID — Slice 1 only. Will move to URL path or auth in Slice 2.
const hardcodedDeviceID = "device-1"

type wakeRequest struct {
	Target string `json:"target"` // MAC of the target device to wake
}

type pollResponse struct {
	Target string `json:"target"` // MAC of the target device to wake
}

func NewRouter(q *queue.Queue, pollTimeout time.Duration) http.Handler {
	r := chi.NewRouter()
	r.Post("/v1/wake", wakeHandler(q))
	r.Get("/v1/poll", pollHandler(q, pollTimeout))
	return r
}

func wakeHandler(q *queue.Queue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req wakeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		q.Push(hardcodedDeviceID, queue.Command{Target: req.Target})
		w.WriteHeader(http.StatusAccepted)
	}
}

func pollHandler(q *queue.Queue, pollTimeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), pollTimeout)
		defer cancel()

		cmd, err := q.Wait(ctx, hardcodedDeviceID)
		if err != nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(pollResponse{Target: cmd.Target})
	}
}
