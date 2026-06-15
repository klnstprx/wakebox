package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/cli"
	"wakebox/relay/internal/qr"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/server"
	"wakebox/relay/internal/store"

	"github.com/mattn/go-isatty"
	"github.com/rs/zerolog"
)

func main() {
	sub, args := splitArgs(os.Args[1:])
	switch sub {
	case "serve":
		runServe(args)
	case "create-device":
		runCreateDevice(args)
	case "create-bookmark":
		runCreateBookmark(args)
	case "provision-device":
		runProvisionDevice(args)
	case "delete-device":
		runDeleteDevice(args)
	case "delete-bookmark":
		runDeleteBookmark(args)
	case "help", "-h", "--help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", sub)
		usage(os.Stderr)
		os.Exit(2)
	}
}

// splitArgs returns (subcommand, remaining args). Defaults to "serve" when the
// first arg is missing or looks like a flag (e.g. `relay -addr=:9090`).
func splitArgs(args []string) (string, []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "serve", args
	}
	return args[0], args[1:]
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: relay [subcommand] [flags]")
	fmt.Fprintln(w, "subcommands:")
	fmt.Fprintln(w, "  serve              run the relay (HTTP, or HTTPS when -tls-cert/-tls-key are set)")
	fmt.Fprintln(w, "  provision-device   issue per-unit factory secrets + QR URL for a new WakeBox (Slice 3+)")
	fmt.Fprintln(w, "  create-device      issue a device with a raw device_token (testing / dev only)")
	fmt.Fprintln(w, "  create-bookmark    issue a bookmark URL for an existing device (testing / dev only)")
	fmt.Fprintln(w, "  delete-device      revoke a device (cascades to its bookmarks + targets)")
	fmt.Fprintln(w, "  delete-bookmark    revoke a single bookmark URL")
	fmt.Fprintln(w, "env:")
	fmt.Fprintln(w, "  WAKEBOX_DB             SQLite path (default 'wakebox.db')")
	fmt.Fprintln(w, "  WAKEBOX_BASE_URL       base URL for bookmark links (default 'http://localhost:8080')")
	fmt.Fprintln(w, "  WAKEBOX_TRUST_CF_IP=1  trust CF-Connecting-IP for client IP (set only when behind Cloudflare)")
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	tlsCert := fs.String("tls-cert", "", "PEM cert file (set together with -tls-key to serve HTTPS)")
	tlsKey := fs.String("tls-key", "", "PEM private key file")
	fs.Parse(args)

	logger := newServerLogger()

	useTLS := *tlsCert != ""
	if useTLS != (*tlsKey != "") {
		logger.Fatal().Msg("-tls-cert and -tls-key must be set together")
	}

	// SIGINT / SIGTERM cancel ctx, which triggers graceful shutdown.
	// stop() restores default signal handling so a second Ctrl-C aborts
	// hard in case Shutdown itself hangs.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	s := openStore()
	defer s.Close()

	var (
		ln  net.Listener
		err error
	)
	if useTLS {
		ln, err = server.ListenTLS(*addr, *tlsCert, *tlsKey)
	} else {
		ln, err = net.Listen("tcp", *addr)
	}
	if err != nil {
		logger.Fatal().Err(err).Str("addr", *addr).Msg("listen")
	}
	defer ln.Close()

	q := queue.New()
	rlCfg := ratelimit.ProductionConfig()
	if os.Getenv("WAKEBOX_TRUST_CF_IP") == "1" {
		rlCfg.TrustCFConnectingIP = true
	}
	limiter := ratelimit.New(rlCfg)
	defer limiter.Close()
	baseURL := cmp.Or(os.Getenv("WAKEBOX_BASE_URL"), "http://localhost:8080")
	handler := api.NewRouter(q, s, 25*time.Second, logger, limiter, baseURL, 2*time.Second)
	logger.Info().
		Stringer("addr", ln.Addr()).
		Bool("tls", useTLS).
		Msg("relay listening")
	if err := server.Run(ctx, ln, handler, 10*time.Second); err != nil {
		logger.Fatal().Err(err).Msg("server")
	}
	logger.Info().Msg("relay stopped cleanly")
}

// newServerLogger builds the process-wide logger for server mode. ConsoleWriter
// for an attached terminal (developer running ./relay serve), JSON otherwise
// (systemd → journald, log shipper, anything that parses).
func newServerLogger() zerolog.Logger {
	var w io.Writer = os.Stderr
	if isatty.IsTerminal(os.Stderr.Fd()) {
		w = zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339}
	}
	return zerolog.New(w).With().Timestamp().Logger()
}

func runCreateDevice(args []string) {
	fs := flag.NewFlagSet("create-device", flag.ExitOnError)
	label := fs.String("label", "", "device label, e.g. 'Living Room'")
	fs.Parse(args)

	s := openStore()
	defer s.Close()

	dev, err := cli.CreateDevice(s, *label)
	if err != nil {
		log.Fatalf("create-device: %v", err)
	}
	fmt.Printf("device_id: %s\n", dev.DeviceID)
	fmt.Printf("token:     %s\n", dev.Token)
	fmt.Fprintln(os.Stderr, "(record the token now — it is not stored in plaintext and cannot be recovered)")
}

func runProvisionDevice(args []string) {
	fs := flag.NewFlagSet("provision-device", flag.ExitOnError)
	label := fs.String("label", "", "device label, e.g. 'Customer #42'")
	baseURL := fs.String("base-url", cmp.Or(os.Getenv("WAKEBOX_BASE_URL"), "http://localhost:8080"), "URL prefix for the QR target (joined with /setup?id=...&pair=...)")
	qrPath := fs.String("qr", "", "also write a printable QR label (SVG) for the setup URL to this path")
	fs.Parse(args)

	s := openStore()
	defer s.Close()

	p, err := cli.ProvisionDevice(s, *label)
	if err != nil {
		log.Fatalf("provision-device: %v", err)
	}
	fmt.Print(cli.FormatProvisioned(p, *baseURL))
	fmt.Fprintln(os.Stderr, "(record the pair_token now — only its hash survives in the DB; factory_secret stays readable in the DB but only via direct SQL)")

	// QR of the setup URL: a terminal preview for instant verification in the
	// provisioning session, plus an optional SVG for the printed sticker. The
	// code carries only the setup URL (device_id + pair_token) — never the
	// factory_secret.
	code, err := qr.Encode(cli.SetupURL(p, *baseURL))
	if err != nil {
		log.Fatalf("provision-device: render QR: %v", err)
	}
	if isatty.IsTerminal(os.Stderr.Fd()) {
		fmt.Fprintf(os.Stderr, "\nScan to verify (same URL as above):\n%s\n", qr.Terminal(code, true))
	}
	if *qrPath != "" {
		if err := os.WriteFile(*qrPath, qr.SVG(code), 0o644); err != nil {
			log.Fatalf("provision-device: write QR label %q: %v", *qrPath, err)
		}
		fmt.Fprintf(os.Stderr, "wrote QR label → %s\n", *qrPath)
	} else {
		fmt.Fprintln(os.Stderr, "(pass --qr <file.svg> to also write a printable label for the sticker)")
	}
}

func runCreateBookmark(args []string) {
	fs := flag.NewFlagSet("create-bookmark", flag.ExitOnError)
	deviceID := fs.String("device-id", "", "device ID, e.g. 'WB-7f3a92xx'")
	label := fs.String("label", "", "bookmark label, e.g. 'phone'")
	baseURL := fs.String("base-url", cmp.Or(os.Getenv("WAKEBOX_BASE_URL"), "http://localhost:8080"), "URL prefix for the printed bookmark")
	fs.Parse(args)
	if *deviceID == "" {
		log.Fatal("--device-id is required")
	}

	s := openStore()
	defer s.Close()

	bm, err := cli.CreateBookmark(s, *deviceID, *label)
	if err != nil {
		log.Fatalf("create-bookmark: %v", err)
	}
	fmt.Printf("%s/d/%s\n", strings.TrimRight(*baseURL, "/"), bm.Secret)
}

func runDeleteDevice(args []string) {
	fs := flag.NewFlagSet("delete-device", flag.ExitOnError)
	deviceID := fs.String("id", "", "device ID, e.g. 'WB-7f3a92xx'")
	fs.Parse(args)
	if *deviceID == "" {
		log.Fatal("--id is required")
	}

	s := openStore()
	defer s.Close()

	if err := cli.DeleteDevice(s, *deviceID); err != nil {
		log.Fatalf("delete-device: %v", err)
	}
	fmt.Printf("deleted device %s (bookmarks + targets cascaded)\n", *deviceID)
}

func runDeleteBookmark(args []string) {
	fs := flag.NewFlagSet("delete-bookmark", flag.ExitOnError)
	secret := fs.String("secret", "", "raw bookmark secret, or '-' to read it from stdin (keeps it out of shell history)")
	fs.Parse(args)
	if *secret == "" {
		log.Fatal("--secret is required (use '-' to read from stdin)")
	}

	raw := *secret
	if raw == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			log.Fatalf("read secret from stdin: %v", err)
		}
		raw = strings.TrimSpace(string(b))
		if raw == "" {
			log.Fatal("empty secret on stdin")
		}
	}

	s := openStore()
	defer s.Close()

	if err := cli.DeleteBookmark(s, raw); err != nil {
		log.Fatalf("delete-bookmark: %v", err)
	}
	fmt.Println("deleted bookmark")
}

func openStore() *store.Store {
	path := cmp.Or(os.Getenv("WAKEBOX_DB"), "wakebox.db")
	s, err := store.New(path)
	if err != nil {
		log.Fatalf("open store %q: %v", path, err)
	}
	return s
}
