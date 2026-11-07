// Command loadtest drives an ISOLATED local relay with many simulated
// long-polling devices. It is a capacity-planning tool, not part of the
// shipped relay.
//
//	loadtest seed -db /tmp/x.db -n 1000 -out devices.json
//	WAKEBOX_DB=/tmp/x.db WAKEBOX_TRUST_CF_IP=1 relay serve -addr 127.0.0.1:18080 &
//	loadtest poll -base http://127.0.0.1:18080 -devices devices.json -n 500 -duration 90s
//
// seed writes devices, one target and one bookmark per device straight into
// SQLite through the store package (the same path the CLI and tests use), so
// device creation does not consume enrollment capacity or invites.
//
// poll mimics firmware/src/main.cpp pollRelay(): a fresh connection per poll,
// immediate re-poll after 204/200, a 1 s back-off on any other status, plus a
// -gap delay to model the ESP32's TLS reconnect (~4 s on the real device).
// Each simulated device sends its own CF-Connecting-IP so the relay's per-IP
// buckets behave as they do behind Cloudflare (run the relay with
// WAKEBOX_TRUST_CF_IP=1). While polling, a prober wakes random devices
// through their bookmark and checks that the command reaches the poller.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

type device struct {
	ID       string `json:"device_id"`
	Token    string `json:"token"`
	Bookmark string `json:"bookmark"`
	TargetID int64  `json:"target_id"`
	MAC      string `json:"mac"`
}

func secret(kind string, i int) string {
	sum := sha256.Sum256([]byte("wakebox-loadtest/" + kind + "/" + strconv.Itoa(i)))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: loadtest seed|poll [flags]")
	}
	switch os.Args[1] {
	case "seed":
		seed(os.Args[2:])
	case "poll":
		poll(os.Args[2:])
	default:
		log.Fatalf("unknown subcommand %q", os.Args[1])
	}
}

func seed(args []string) {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	dbPath := fs.String("db", "", "SQLite path (relay must not be using a different file)")
	n := fs.Int("n", 100, "devices to create")
	out := fs.String("out", "devices.json", "credential file for poll")
	fs.Parse(args)
	s, err := store.New(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	devs := make([]device, *n)
	for i := range devs {
		d := device{
			ID:       fmt.Sprintf("WB-%016x", 0x10ad000000000000+i),
			Token:    secret("poll", i),
			Bookmark: secret("bookmark", i),
			MAC:      fmt.Sprintf("02:00:%02X:%02X:%02X:%02X", byte(i>>24), byte(i>>16), byte(i>>8), byte(i)),
		}
		if err := s.InsertDevice(store.Device{ID: d.ID, DeviceTokenHash: auth.HashToken(d.Token), RecoverySecretHash: auth.HashToken(secret("recovery", i)), Label: "load", CreatedAt: now}); err != nil {
			log.Fatalf("device %d: %v", i, err)
		}
		if d.TargetID, err = s.InsertTarget(store.Target{DeviceID: d.ID, Label: "PC", MAC: d.MAC, CreatedAt: now}); err != nil {
			log.Fatalf("target %d: %v", i, err)
		}
		if err := s.InsertBookmark(store.Bookmark{SecretHash: auth.HashToken(d.Bookmark), DeviceID: d.ID, Label: "load", CreatedAt: now}); err != nil {
			log.Fatalf("bookmark %d: %v", i, err)
		}
		devs[i] = d
	}
	b, _ := json.Marshal(devs)
	if err := os.WriteFile(*out, b, 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("seeded %d devices into %s\n", *n, *dbPath)
}

type stats struct {
	mu        sync.Mutex
	status    map[int]int
	errors    int
	inFlight  atomic.Int64
	fastLat   []time.Duration // non-204 poll responses (should be immediate)
	wakeLat   []time.Duration
	wakeCodes map[int]int
	delivered atomic.Int64
	probeLat  []time.Duration
}

func (s *stats) add(code int, d time.Duration) {
	s.mu.Lock()
	s.status[code]++
	if code != http.StatusNoContent && code != http.StatusOK {
		s.fastLat = append(s.fastLat, d)
	}
	s.mu.Unlock()
}

func pct(v []time.Duration, p float64) time.Duration {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[min(len(v)-1, int(float64(len(v))*p))]
}

func poll(args []string) {
	fs := flag.NewFlagSet("poll", flag.ExitOnError)
	base := fs.String("base", "http://127.0.0.1:18080", "relay base URL (loopback only)")
	devFile := fs.String("devices", "devices.json", "file written by seed")
	n := fs.Int("n", 100, "simulated devices")
	gap := fs.Duration("gap", 4*time.Second, "delay between polls (ESP32 reconnect cost)")
	dur := fs.Duration("duration", 90*time.Second, "test length")
	ramp := fs.Duration("ramp", 10*time.Second, "spread device start over this window")
	wakeEvery := fs.Duration("wake-every", 2*time.Second, "probe wake interval (0 disables)")
	fs.Parse(args)

	raw, err := os.ReadFile(*devFile)
	if err != nil {
		log.Fatal(err)
	}
	var devs []device
	if err := json.Unmarshal(raw, &devs); err != nil {
		log.Fatal(err)
	}
	if *n > len(devs) {
		log.Fatalf("only %d devices seeded", len(devs))
	}
	devs = devs[:*n]

	ctx, cancel := context.WithTimeout(context.Background(), *dur)
	defer cancel()
	st := &stats{status: map[int]int{}, wakeCodes: map[int]int{}}
	got := make([]chan string, len(devs))
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, MaxConnsPerHost: 0}, Timeout: 30 * time.Second}

	var wg sync.WaitGroup
	for i, d := range devs {
		got[i] = make(chan string, 4)
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-time.After(time.Duration(rand.Int64N(int64(*ramp) + 1))):
			case <-ctx.Done():
				return
			}
			ip := fmt.Sprintf("10.%d.%d.%d", byte(i>>16), byte(i>>8), byte(i))
			for ctx.Err() == nil {
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, *base+"/v1/poll", nil)
				req.Header.Set("Authorization", "Bearer "+d.Token)
				req.Header.Set("CF-Connecting-IP", ip)
				start := time.Now()
				st.inFlight.Add(1)
				resp, err := client.Do(req)
				st.inFlight.Add(-1)
				if err != nil {
					if ctx.Err() == nil {
						st.mu.Lock()
						st.errors++
						st.mu.Unlock()
						sleep(ctx, time.Second)
					}
					continue
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				st.add(resp.StatusCode, time.Since(start))
				switch resp.StatusCode {
				case http.StatusOK:
					var v struct{ Target string }
					_ = json.Unmarshal(body, &v)
					select {
					case got[i] <- v.Target:
					default:
					}
					sleep(ctx, *gap)
				case http.StatusNoContent:
					sleep(ctx, *gap)
				default:
					sleep(ctx, time.Second) // firmware back-off, ignores Retry-After
				}
			}
		}()
	}

	if *wakeEvery > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTicker(*wakeEvery)
			defer t.Stop()
			k := 0
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
				k++
				hs := time.Now()
				if r, err := client.Get(*base + "/healthz"); err == nil {
					r.Body.Close()
					st.mu.Lock()
					st.probeLat = append(st.probeLat, time.Since(hs))
					st.mu.Unlock()
				}
				i := rand.IntN(len(devs))
				d := devs[i]
				req, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/d/%s/wake/%d", *base, d.Bookmark, d.TargetID), nil)
				req.Header.Set("CF-Connecting-IP", fmt.Sprintf("192.0.2.%d", k%250+1))
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				start := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					continue
				}
				resp.Body.Close()
				lat := time.Since(start)
				st.mu.Lock()
				st.wakeCodes[resp.StatusCode]++
				st.wakeLat = append(st.wakeLat, lat)
				st.mu.Unlock()
				if resp.StatusCode == http.StatusOK {
					go func() {
						select {
						case mac := <-got[i]:
							if mac == d.MAC {
								st.delivered.Add(1)
							}
						case <-time.After(5 * time.Second):
						}
					}()
				}
			}
		}()
	}

	report := time.NewTicker(15 * time.Second)
	defer report.Stop()
	startAll := time.Now()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for {
		select {
		case <-report.C:
			st.mu.Lock()
			fmt.Printf("t=%3.0fs inflight=%d status=%v errors=%d\n", time.Since(startAll).Seconds(), st.inFlight.Load(), st.status, st.errors)
			st.mu.Unlock()
		case <-done:
			st.mu.Lock()
			fmt.Printf("FINAL n=%d status=%v errors=%d fast(non-200/204) p50=%v p99=%v\n", *n, st.status, st.errors, pct(st.fastLat, .5), pct(st.fastLat, .99))
			fmt.Printf("FINAL wakes=%v wake p50=%v p99=%v max=%v delivered_to_poller=%d\n", st.wakeCodes, pct(st.wakeLat, .5), pct(st.wakeLat, .99), pct(st.wakeLat, 1), st.delivered.Load())
			fmt.Printf("FINAL healthz n=%d p50=%v p99=%v\n", len(st.probeLat), pct(st.probeLat, .5), pct(st.probeLat, .99))
			st.mu.Unlock()
			return
		}
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
