package server

import (
	"crypto/tls"
	"fmt"
	"net"
)

// ListenTLS opens a TCP listener on addr and wraps it for TLS using the PEM
// cert/key files. The returned listener is ready to be passed to Run.
//
// MinVersion is pinned to TLS 1.2 per docs/SECURITY.md §Transport. Cipher
// suite selection is left to the Go stdlib default — re-listing them here
// would just go stale faster than the stdlib does.
func ListenTLS(addr, certFile, keyFile string) (net.Listener, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load tls keypair: %w", err)
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", addr, err)
	}
	return tls.NewListener(ln, cfg), nil
}
