package server_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wakebox/relay/internal/server"
)

// TestListenTLS_HandshakesWithCert verifies the helper opens a TCP listener
// wrapped for TLS using the on-disk cert pair, and that an HTTPS client which
// trusts the cert can reach a handler served via server.Run.
func TestListenTLS_HandshakesWithCert(t *testing.T) {
	certPath, keyPath := writeSelfSignedCert(t)

	ln, err := server.ListenTLS("127.0.0.1:0", certPath, keyPath)
	if err != nil {
		t.Fatalf("ListenTLS: %v", err)
	}
	defer ln.Close()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("hello tls"))
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() {
		runErr <- server.Run(ctx, ln, handler, 2*time.Second)
	}()

	pool := x509.NewCertPool()
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatalf("read cert: %v", err)
	}
	if !pool.AppendCertsFromPEM(certPEM) {
		t.Fatalf("AppendCertsFromPEM rejected the test cert")
	}
	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		Timeout:   2 * time.Second,
	}

	resp, err := client.Get("https://" + ln.Addr().String() + "/")
	if err != nil {
		t.Fatalf("HTTPS GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello tls" {
		t.Errorf("body = %q, want %q", string(body), "hello tls")
	}

	cancel()
	select {
	case err := <-runErr:
		if err != nil {
			t.Errorf("server.Run returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server.Run did not return after ctx cancel")
	}
}

func TestListenTLS_RejectsMismatchedCertAndKey(t *testing.T) {
	certA, _ := writeSelfSignedCert(t)
	_, keyB := writeSelfSignedCert(t)

	if _, err := server.ListenTLS("127.0.0.1:0", certA, keyB); err == nil {
		t.Fatal("ListenTLS accepted mismatched cert+key; want error")
	}
}

func TestListenTLS_RejectsMissingFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := server.ListenTLS("127.0.0.1:0",
		filepath.Join(dir, "nope.crt"),
		filepath.Join(dir, "nope.key"),
	); err == nil {
		t.Fatal("ListenTLS accepted nonexistent files; want error")
	}
}

// writeSelfSignedCert generates an ECDSA P-256 self-signed cert valid for
// 127.0.0.1/::1/localhost, writes the cert + key PEM pair into t.TempDir(),
// and returns the two paths.
func writeSelfSignedCert(t *testing.T) (certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "wakebox-test"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}

	dir := t.TempDir()
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")

	if err := writePEMBlock(certPath, "CERTIFICATE", der); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	if err := writePEMBlock(keyPath, "EC PRIVATE KEY", keyDER); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certPath, keyPath
}

func writePEMBlock(path, typ string, der []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return pem.Encode(f, &pem.Block{Type: typ, Bytes: der})
}
