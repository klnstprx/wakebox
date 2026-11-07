// Package ratelimit implements the three in-memory token buckets called for
// by SECURITY.md §Mitigations per surface: per-bookmark wake debounce,
// per-IP unauthenticated ceiling, and per-device wake ceiling.
//
// Each bucket is a golang.org/x/time/rate.Limiter keyed in a shared map.
// State lives in process memory only — a relay restart resets every bucket,
// which is acceptable for v1 (single VPS, ≤1k devices, restart-on-deploy is
// rare). Cloudflare WAF at the edge (Slice 2.5 Phase E) provides defense in
// depth at the network layer.
package ratelimit

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	scopeBookmarkWake = "bw:"
	scopeUnauthIP     = "uip:"
	scopeDeviceWake   = "dw:"

	cfConnectingIPHeader = "CF-Connecting-IP"
)

// Config sizes each bucket. A zero Every or zero Burst disables the
// corresponding bucket (Allow always returns true). Production callers use
// ProductionConfig; tests pass tighter windows so they don't sleep for
// minutes.
type Config struct {
	RequestEvery time.Duration
	RequestBurst int
	// MaxBuckets bounds memory even when clients rotate source addresses.
	MaxBuckets        int
	BookmarkWakeEvery time.Duration
	BookmarkWakeBurst int
	UnauthIPEvery     time.Duration
	UnauthIPBurst     int
	DeviceWakeEvery   time.Duration
	DeviceWakeBurst   int

	// TrustCFConnectingIP controls whether ClientIP honors the
	// CF-Connecting-IP header. Defaults to false so a misconfigured deploy
	// without Cloudflare in front can't be tricked into bucketing by a
	// spoofable header.
	TrustCFConnectingIP bool

	// GCEvery is the period of the background goroutine that prunes idle
	// bucket entries. 0 disables it (useful for short-lived tests).
	GCEvery time.Duration
	// GCMaxIdle is the inactivity threshold above which a bucket is dropped.
	GCMaxIdle time.Duration
}

// ProductionConfig returns the ceilings documented in SECURITY.md
// §Mitigations per surface.
func ProductionConfig() Config {
	return Config{
		RequestEvery:      100 * time.Millisecond,
		RequestBurst:      120,
		MaxBuckets:        10000,
		BookmarkWakeEvery: 5 * time.Second,
		BookmarkWakeBurst: 1,
		UnauthIPEvery:     6 * time.Second, // 10 req / min
		UnauthIPBurst:     10,
		DeviceWakeEvery:   time.Minute, // 60 req / hour
		DeviceWakeBurst:   60,
		GCEvery:           10 * time.Minute,
		GCMaxIdle:         2 * time.Hour,
	}
}

type entry struct {
	lim      *rate.Limiter
	lastUsed time.Time
}

type Limiter struct {
	cfg       Config
	mu        sync.Mutex
	buckets   map[string]*entry
	stopCh    chan struct{}
	closeOnce sync.Once
}

// New constructs a Limiter. If cfg.GCEvery > 0 it spawns a background
// goroutine that periodically prunes idle entries; Close stops it.
func New(cfg Config) *Limiter {
	l := &Limiter{
		cfg:     cfg,
		buckets: make(map[string]*entry),
		stopCh:  make(chan struct{}),
	}
	if cfg.GCEvery > 0 {
		go l.gcLoop()
	}
	return l
}

// Close stops the GC goroutine. Safe to call multiple times and from
// concurrent goroutines.
func (l *Limiter) Close() {
	l.closeOnce.Do(func() { close(l.stopCh) })
}

func (l *Limiter) gcLoop() {
	t := time.NewTicker(l.cfg.GCEvery)
	defer t.Stop()
	for {
		select {
		case now := <-t.C:
			l.gc(now)
		case <-l.stopCh:
			return
		}
	}
}

func (l *Limiter) gc(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, e := range l.buckets {
		if now.Sub(e.lastUsed) > l.cfg.GCMaxIdle {
			delete(l.buckets, k)
		}
	}
}

// AllowBookmarkWake debounces wake commands for a single bookmark URL.
// secretHash is HashToken(secret) — the key never includes the raw secret.
func (l *Limiter) AllowBookmarkWake(secretHash string) (bool, time.Duration) {
	return l.allow(scopeBookmarkWake+secretHash, l.cfg.BookmarkWakeEvery, l.cfg.BookmarkWakeBurst)
}

// AllowUnauthIP caps requests from a single source IP that fail
// authentication — the brute-force / scanning defense.
func (l *Limiter) AllowUnauthIP(ip string) (bool, time.Duration) {
	return l.allow(scopeUnauthIP+ip, l.cfg.UnauthIPEvery, l.cfg.UnauthIPBurst)
}

// AllowRequestIP runs before authentication and database access.
func (l *Limiter) AllowRequestIP(ip string) (bool, time.Duration) {
	return l.allow("request:"+ip, l.cfg.RequestEvery, l.cfg.RequestBurst)
}

// AllowDeviceWake caps total wake commands per device, bounding the damage
// from a single leaked bookmark URL.
func (l *Limiter) AllowDeviceWake(deviceID string) (bool, time.Duration) {
	return l.allow(scopeDeviceWake+deviceID, l.cfg.DeviceWakeEvery, l.cfg.DeviceWakeBurst)
}

// evictSample bounds the work done per eviction. Go map iteration starts at a
// random position, so the first evictSample entries are a random sample and
// the idlest of them approximates least-recently-used.
const evictSample = 32

func (l *Limiter) evictIdlestLocked() {
	var victim string
	var oldest time.Time
	n := 0
	for k, e := range l.buckets {
		if n == 0 || e.lastUsed.Before(oldest) {
			victim, oldest = k, e.lastUsed
		}
		if n++; n == evictSample {
			break
		}
	}
	delete(l.buckets, victim)
}

func (l *Limiter) allow(key string, every time.Duration, burst int) (bool, time.Duration) {
	if every <= 0 || burst <= 0 {
		return true, 0
	}
	now := time.Now()

	l.mu.Lock()
	e, ok := l.buckets[key]
	if !ok {
		if l.cfg.MaxBuckets > 0 && len(l.buckets) >= l.cfg.MaxBuckets {
			// Evict instead of refusing: refusing let anyone who cycled
			// through MaxBuckets addresses lock every new visitor out until
			// GC (hours). Evicting at worst hands a rotating attacker a fresh
			// budget, which the global concurrency guard still bounds.
			l.evictIdlestLocked()
		}
		e = &entry{lim: rate.NewLimiter(rate.Every(every), burst)}
		l.buckets[key] = e
	}
	e.lastUsed = now
	lim := e.lim
	l.mu.Unlock()

	res := lim.ReserveN(now, 1)
	if !res.OK() {
		return false, 0
	}
	if delay := res.DelayFrom(now); delay > 0 {
		// Return the token: we're rejecting, not consuming.
		res.CancelAt(now)
		return false, delay
	}
	return true, 0
}

// ClientIP returns the source IP for rate-limiting purposes. When
// TrustCFConnectingIP is true and CF-Connecting-IP carries a parseable IP,
// it's used (Cloudflare sets it to the real client IP). Else the host
// portion of RemoteAddr is used. The IP-parse guard means an attacker who
// reaches the origin directly can't synthesize unbounded bucket keys by
// sending garbage in the header.
//
// IPv6 clients are keyed by their /64 network: one household or host usually
// owns a whole /64, so per-address keys would let a single client rotate
// through unlimited buckets.
func (l *Limiter) ClientIP(r *http.Request) string {
	if l.cfg.TrustCFConnectingIP {
		if v := r.Header.Get(cfConnectingIPHeader); v != "" {
			if addr, err := netip.ParseAddr(v); err == nil {
				return clientKey(addr)
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return clientKey(addr)
	}
	return host
}

func clientKey(addr netip.Addr) string {
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}
