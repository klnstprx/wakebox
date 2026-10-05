package ratelimit_test

import (
	"net/http/httptest"
	"testing"
	"time"
	"wakebox/relay/internal/ratelimit"
)

func TestBucketCapacityRejectsNewKeysButKeepsExistingBudget(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{RequestEvery: time.Hour, RequestBurst: 2, MaxBuckets: 1})
	defer l.Close()
	if ok, _ := l.AllowRequestIP("one"); !ok {
		t.Fatal("first rejected")
	}
	if ok, retry := l.AllowRequestIP("two"); ok || retry <= 0 {
		t.Fatal("new key bypassed cap")
	}
	if ok, _ := l.AllowRequestIP("one"); !ok {
		t.Fatal("existing budget lost")
	}
}

func TestClientIPCanonicalizesIPv6(t *testing.T) {
	l := ratelimit.New(ratelimit.Config{TrustCFConnectingIP: true})
	defer l.Close()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("CF-Connecting-IP", "2001:0db8:0:0:0:0:0:1")
	if got := l.ClientIP(r); got != "2001:db8::1" {
		t.Fatal(got)
	}
}
