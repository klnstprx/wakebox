// Package server runs an http.Server with graceful shutdown on context
// cancel. It is HTTP-lifecycle only — no knowledge of the relay's store,
// queue, or auth — so it can be tested in isolation and reused for any
// future listener (e.g. a separate TLS pairing endpoint in Slice 3).
package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// Run serves h on ln until either ctx is canceled or ln/Serve fails.
//
// Every request gets an r.Context() derived from a server-wide base
// context, which is canceled at the start of shutdown. Long-polling
// handlers that select on r.Context().Done() therefore return promptly
// (writing whatever "no data" status they prefer) rather than holding
// shutdown open for their full poll timeout. Short handlers that don't
// observe ctx are simply drained by srv.Shutdown up to shutdownTimeout.
//
// Run does NOT close ln; the caller opens it (so it can log the assigned
// addr) and is responsible for closing it.
func Run(ctx context.Context, ln net.Listener, h http.Handler, shutdownTimeout time.Duration) error {
	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()

	srv := &http.Server{
		Handler:     h,
		BaseContext: func(net.Listener) context.Context { return baseCtx },
		// ReadHeaderTimeout caps how long a slow-loris client can dribble
		// request headers before we give up; IdleTimeout reaps idle
		// keep-alive connections. ReadTimeout limits slow request bodies;
		// WriteTimeout exceeds the production 25-second long-poll window.
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		IdleTimeout:       120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	// Cancel in-flight request contexts first, then drain.
	cancelBase()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
