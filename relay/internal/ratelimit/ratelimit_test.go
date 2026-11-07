package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wakebox/relay/internal/ratelimit"
)

// testConfig builds a Limiter Config with the given per-bucket window and
// burst. GC is disabled so no goroutine leaks across tests.
func testConfig(every time.Duration, burst int) ratelimit.Config {
	return ratelimit.Config{
		BookmarkWakeEvery: every,
		BookmarkWakeBurst: burst,
		UnauthIPEvery:     every,
		UnauthIPBurst:     burst,
		DeviceWakeEvery:   every,
		DeviceWakeBurst:   burst,
	}
}

func TestAllowBookmarkWake_DeniesSecondWithinWindow(t *testing.T) {
	l := ratelimit.New(testConfig(50*time.Millisecond, 1))
	t.Cleanup(l.Close)

	ok, retry := l.AllowBookmarkWake("hash-A")
	if !ok {
		t.Fatalf("first call: want ok, got denied (retry=%v)", retry)
	}

	ok, retry = l.AllowBookmarkWake("hash-A")
	if ok {
		t.Fatalf("second call within window: want denied, got ok")
	}
	if retry <= 0 {
		t.Errorf("denied retry-after = %v, want > 0", retry)
	}
}

func TestAllowBookmarkWake_AllowsAfterWindow(t *testing.T) {
	l := ratelimit.New(testConfig(50*time.Millisecond, 1))
	t.Cleanup(l.Close)

	if ok, _ := l.AllowBookmarkWake("hash-B"); !ok {
		t.Fatalf("first call: want ok, got denied")
	}
	time.Sleep(200 * time.Millisecond)
	if ok, retry := l.AllowBookmarkWake("hash-B"); !ok {
		t.Errorf("after window: want ok, got denied (retry=%v)", retry)
	}
}

func TestAllowBookmarkWake_DifferentKeysIndependent(t *testing.T) {
	l := ratelimit.New(testConfig(50*time.Millisecond, 1))
	t.Cleanup(l.Close)

	if ok, _ := l.AllowBookmarkWake("hash-X"); !ok {
		t.Fatalf("hash-X first: want ok")
	}
	if ok, _ := l.AllowBookmarkWake("hash-Y"); !ok {
		t.Errorf("hash-Y first: want ok (different key, separate bucket)")
	}
}

func TestAllowUnauthIP_BurstThenDeny(t *testing.T) {
	const burst = 10
	l := ratelimit.New(testConfig(time.Second, burst))
	t.Cleanup(l.Close)

	for i := range burst {
		if ok, _ := l.AllowUnauthIP("1.2.3.4"); !ok {
			t.Fatalf("call %d/%d: want ok", i+1, burst)
		}
	}
	if ok, retry := l.AllowUnauthIP("1.2.3.4"); ok {
		t.Errorf("call %d (over burst): want denied, got ok", burst+1)
	} else if retry <= 0 {
		t.Errorf("denied retry-after = %v, want > 0", retry)
	}
}

func TestAllowDeviceWake_BurstThenDeny(t *testing.T) {
	const burst = 60
	// Use a long window so token refills don't sneak in between the 60
	// allows and the 61st check.
	l := ratelimit.New(testConfig(time.Hour, burst))
	t.Cleanup(l.Close)

	for i := range burst {
		if ok, _ := l.AllowDeviceWake("WB-DEAD01"); !ok {
			t.Fatalf("call %d/%d: want ok", i+1, burst)
		}
	}
	if ok, _ := l.AllowDeviceWake("WB-DEAD01"); ok {
		t.Errorf("call %d (over burst): want denied", burst+1)
	}
}

func TestAllow_DisabledWhenEveryZero(t *testing.T) {
	cfg := testConfig(time.Second, 1)
	cfg.BookmarkWakeEvery = 0
	l := ratelimit.New(cfg)
	t.Cleanup(l.Close)

	// 50 calls in a tight loop: with the bucket disabled, all should pass.
	for i := range 50 {
		if ok, _ := l.AllowBookmarkWake("disabled"); !ok {
			t.Fatalf("call %d with Every=0: want ok, got denied", i+1)
		}
	}
}

func TestClientIP(t *testing.T) {
	mkReq := func(remoteAddr, cfHeader string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remoteAddr
		if cfHeader != "" {
			r.Header.Set("CF-Connecting-IP", cfHeader)
		}
		return r
	}

	tests := []struct {
		name     string
		trustCF  bool
		remote   string
		cfHeader string
		want     string
	}{
		{"no header, host:port", false, "10.0.0.1:55555", "", "10.0.0.1"},
		{"header set but trust off", false, "10.0.0.1:55555", "9.9.9.9", "10.0.0.1"},
		{"header set and trusted", true, "10.0.0.1:55555", "9.9.9.9", "9.9.9.9"},
		{"trusted but header empty: fall back", true, "10.0.0.1:55555", "", "10.0.0.1"},
		{"malformed remoteAddr returned verbatim", false, "not-a-host-port", "", "not-a-host-port"},
		{"ipv6 host:port keyed by /64", false, "[2001:db8::1]:55555", "", "2001:db8::/64"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(time.Second, 1)
			cfg.TrustCFConnectingIP = tc.trustCF
			l := ratelimit.New(cfg)
			t.Cleanup(l.Close)

			got := l.ClientIP(mkReq(tc.remote, tc.cfHeader))
			if got != tc.want {
				t.Errorf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClose_Idempotent(t *testing.T) {
	l := ratelimit.New(ratelimit.ProductionConfig())
	l.Close()
	l.Close() // must not panic
}

func TestProductionConfig_MatchesSecurityDoc(t *testing.T) {
	cfg := ratelimit.ProductionConfig()

	// These ceilings are documented in SECURITY.md §Mitigations per surface.
	// Asserting them here means a future tuning has to come paired with a
	// doc update.
	if cfg.BookmarkWakeEvery != 5*time.Second || cfg.BookmarkWakeBurst != 1 {
		t.Errorf("bookmark-wake = (every=%v, burst=%d), want (5s, 1)",
			cfg.BookmarkWakeEvery, cfg.BookmarkWakeBurst)
	}
	if cfg.UnauthIPEvery != 6*time.Second || cfg.UnauthIPBurst != 10 {
		t.Errorf("unauth-ip = (every=%v, burst=%d), want (6s, 10)",
			cfg.UnauthIPEvery, cfg.UnauthIPBurst)
	}
	if cfg.DeviceWakeEvery != time.Minute || cfg.DeviceWakeBurst != 60 {
		t.Errorf("device-wake = (every=%v, burst=%d), want (1m, 60)",
			cfg.DeviceWakeEvery, cfg.DeviceWakeBurst)
	}
}
