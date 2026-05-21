package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/cli"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/store"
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

func usage(w *os.File) {
	fmt.Fprintln(w, "usage: relay [subcommand] [flags]")
	fmt.Fprintln(w, "subcommands:")
	fmt.Fprintln(w, "  serve              run the HTTP relay (default)")
	fmt.Fprintln(w, "  create-device      provision a new device, print its token")
	fmt.Fprintln(w, "  create-bookmark    issue a bookmark URL for an existing device")
	fmt.Fprintln(w, "env:")
	fmt.Fprintln(w, "  WAKEBOX_DB         SQLite path (default 'wakebox.db')")
	fmt.Fprintln(w, "  WAKEBOX_BASE_URL   base URL for bookmark links (default 'http://localhost:8080')")
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	fs.Parse(args)

	s := openStore()
	defer s.Close()

	q := queue.New()
	handler := api.NewRouter(q, s, 25*time.Second)
	log.Printf("relay listening on %s", *addr)
	if err := http.ListenAndServe(*addr, handler); err != nil {
		log.Fatalf("server error: %v", err)
	}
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

func runCreateBookmark(args []string) {
	fs := flag.NewFlagSet("create-bookmark", flag.ExitOnError)
	deviceID := fs.String("device-id", "", "device ID, e.g. 'WB-7f3a92xx'")
	label := fs.String("label", "", "bookmark label, e.g. 'phone'")
	baseURL := fs.String("base-url", envOr("WAKEBOX_BASE_URL", "http://localhost:8080"), "URL prefix for the printed bookmark")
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

func openStore() *store.Store {
	path := envOr("WAKEBOX_DB", "wakebox.db")
	s, err := store.New(path)
	if err != nil {
		log.Fatalf("open store %q: %v", path, err)
	}
	return s
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
