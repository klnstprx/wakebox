package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOnlyOneActivePollPerDevice(t *testing.T) {
	f := newFixture(t)
	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
		req.Header.Set("Authorization", "Bearer "+deviceToken)
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		firstDone <- rec
	}()
	time.Sleep(10 * time.Millisecond)
	req := httptest.NewRequest(http.MethodGet, "/v1/poll", nil)
	req.Header.Set("Authorization", "Bearer "+deviceToken)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("second poll status=%d retry-after=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	select {
	case first := <-firstDone:
		if first.Code != http.StatusNoContent {
			t.Fatalf("first poll status=%d", first.Code)
		}
	case <-time.After(time.Second):
		t.Fatal("first poll did not finish")
	}
}
