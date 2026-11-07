package ratelimit_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
	"wakebox/relay/internal/ratelimit"
)

func TestFullBucketTableDoesNotLockOutNewClients(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{RequestEvery: time.Hour, RequestBurst: 1, MaxBuckets: 100})
	defer l.Close()
	// An attacker fills the table with distinct keys...
	for i := range 1000 {
		l.AllowRequestIP(fmt.Sprintf("attacker-%d", i))
	}
	// ...but a client the relay has never seen is still served.
	if ok, _ := l.AllowRequestIP("new-visitor"); !ok {
		t.Fatal("a full bucket table locked out a new client")
	}
	// And a busy client keeps its exhausted budget: the evicted entries are
	// the idle ones, not the one just used.
	if ok, _ := l.AllowRequestIP("new-visitor"); ok {
		t.Fatal("the just-used bucket was evicted, resetting its budget")
	}
}

func TestClientIPCanonicalizesIPv6(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{TrustCFConnectingIP: true})
	defer l.Close()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("CF-Connecting-IP", "2001:0db8:0:0:0:0:0:1")
	if got := l.ClientIP(r); got != "2001:db8::/64" {
		t.Fatal(got)
	}
}

func TestClientIPGroupsIPv6By64(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{TrustCFConnectingIP: true})
	defer l.Close()
	key := func(ip string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("CF-Connecting-IP", ip)
		return l.ClientIP(r)
	}
	if key("2001:db8:1:2::1") != key("2001:db8:1:2:ffff::9") {
		t.Error("addresses in the same /64 must share a key")
	}
	if key("2001:db8:1:2::1") == key("2001:db8:1:3::1") {
		t.Error("different /64 networks must not share a key")
	}
	if got := key("::ffff:192.0.2.7"); got != "192.0.2.7" {
		t.Errorf("IPv4-mapped address must be keyed as IPv4, got %q", got)
	}
}
