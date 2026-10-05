package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/queue"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"

	"github.com/rs/zerolog"
)

func newEnrollmentServer(t *testing.T, now *time.Time, limits store.EnrollmentLimits) (*store.Store, *httptest.Server) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	limiter := ratelimit.New(ratelimit.ProductionConfig())
	cfg := api.EnrollmentConfig{RegistrationEnabled: true, Limits: limits, Now: func() time.Time { return *now }}
	srv := httptest.NewServer(api.NewRouter(queue.New(), s, time.Second, zerolog.Nop(), limiter, "https://relay.example", time.Millisecond, cfg))
	t.Cleanup(func() { srv.Close(); limiter.Close(); s.Close() })
	return s, srv
}

func token(t *testing.T) string {
	t.Helper()
	v, err := auth.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func postJSON(t *testing.T, url, bearer string, body any) (*http.Response, []byte) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, b
}

func createEnrollment(t *testing.T, s *store.Store, base, purpose, owner, setup string) string {
	t.Helper()
	if purpose == "register" {
		exists, err := s.InviteExists(auth.HashToken(owner))
		if err != nil {
			t.Fatal(err)
		}
		if !exists {
			if err := s.InsertInvite(auth.HashToken(owner), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
		}
	}
	resp, b := postJSON(t, base+"/v1/enrollments", "", map[string]string{"purpose": purpose, "owner_secret": owner, "setup_secret": setup, "invite_code": owner})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", resp.StatusCode, b)
	}
	var v struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func redeem(t *testing.T, base, id, setup string, body map[string]string) (*http.Response, []byte) {
	t.Helper()
	return postJSON(t, base+"/v1/enrollments/"+id+"/redeem", setup, body)
}

func TestEnrollmentRegisterIsIsolatedAndIdempotent(t *testing.T) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	s, srv := newEnrollmentServer(t, &now, store.DefaultEnrollmentLimits())
	type board struct{ owner, setup, poll, recovery, enrollment, device string }
	boards := make([]board, 2)
	for i := range boards {
		b := &boards[i]
		b.owner, b.setup, b.poll, b.recovery = token(t), token(t), token(t), token(t)
		b.device = "WB-000000000000000" + string(rune('1'+i))
		b.enrollment = createEnrollment(t, s, srv.URL, "register", b.owner, b.setup)
		if duplicate := createEnrollment(t, s, srv.URL, "register", b.owner, b.setup); duplicate != b.enrollment {
			t.Fatalf("duplicate creation id=%q want %q", duplicate, b.enrollment)
		}
		resp, raw := redeem(t, srv.URL, b.enrollment, b.setup, map[string]string{"purpose": "register", "device_id": b.device, "polling_token": b.poll, "recovery_secret": b.recovery})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("redeem status=%d body=%s", resp.StatusCode, raw)
		}
		var result struct {
			DeviceID string `json:"device_id"`
		}
		_ = json.Unmarshal(raw, &result)
		b.device = result.DeviceID
		if b.device == "" {
			t.Fatal("empty device id")
		}
		resp2, raw2 := redeem(t, srv.URL, b.enrollment, b.setup, map[string]string{"purpose": "register", "device_id": b.device, "polling_token": b.poll, "recovery_secret": b.recovery})
		if resp2.StatusCode != http.StatusOK || !bytes.Contains(raw2, []byte(b.device)) {
			t.Fatalf("retry status=%d body=%s", resp2.StatusCode, raw2)
		}
	}
	if boards[0].device == boards[1].device {
		t.Fatal("boards share device id")
	}
	for _, b := range boards {
		resp, err := http.Get(srv.URL + "/d/" + b.owner)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("dashboard status=%d", resp.StatusCode)
		}
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/poll", nil)
		req.Header.Set("Authorization", "Bearer "+b.poll)
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("poll status=%d", resp.StatusCode)
		}
	}
}

func TestEnrollmentCompetingRedemptionsOnlyOneWins(t *testing.T) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	s, srv := newEnrollmentServer(t, &now, store.DefaultEnrollmentLimits())
	owner, setup := token(t), token(t)
	id := createEnrollment(t, s, srv.URL, "register", owner, setup)
	bodies := []map[string]string{
		{"purpose": "register", "device_id": "WB-0000000000000001", "polling_token": token(t), "recovery_secret": token(t)},
		{"purpose": "register", "device_id": "WB-0000000000000002", "polling_token": token(t), "recovery_secret": token(t)},
	}
	statuses := make(chan int, 2)
	for _, body := range bodies {
		go func(body map[string]string) {
			resp, _ := postJSON(t, srv.URL+"/v1/enrollments/"+id+"/redeem", setup, body)
			statuses <- resp.StatusCode
		}(body)
	}
	a, b := <-statuses, <-statuses
	if !((a == http.StatusOK && b == http.StatusConflict) || (b == http.StatusOK && a == http.StatusConflict)) {
		t.Fatalf("competing statuses=(%d,%d)", a, b)
	}
}

func TestEnrollmentToWakeAcceptance(t *testing.T) {
	now := time.Now().UTC()
	s, srv := newEnrollmentServer(t, &now, store.DefaultEnrollmentLimits())
	owner, setup, polling, recovery := token(t), token(t), token(t), token(t)
	id := createEnrollment(t, s, srv.URL, "register", owner, setup)
	deviceID := "WB-fedcba9876543210"
	resp, raw := redeem(t, srv.URL, id, setup, map[string]string{"purpose": "register", "device_id": deviceID, "polling_token": polling, "recovery_secret": recovery})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("redeem=%d body=%s", resp.StatusCode, raw)
	}
	targetID, err := s.InsertTarget(store.Target{DeviceID: deviceID, Label: "PC", MAC: "AA:BB:CC:DD:EE:FF", CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}

	type pollResult struct {
		status int
		body   []byte
		err    error
	}
	pollDone := make(chan pollResult, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/poll", nil)
		req.Header.Set("Authorization", "Bearer "+polling)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			pollDone <- pollResult{err: err}
			return
		}
		body, err := io.ReadAll(r.Body)
		r.Body.Close()
		pollDone <- pollResult{status: r.StatusCode, body: body, err: err}
	}()
	time.Sleep(20 * time.Millisecond)
	wake, err := http.Post(srv.URL+"/d/"+owner+"/wake/"+strconv.FormatInt(targetID, 10), "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	wake.Body.Close()
	if wake.StatusCode != http.StatusOK && wake.StatusCode != http.StatusAccepted {
		t.Fatalf("wake=%d", wake.StatusCode)
	}
	select {
	case got := <-pollDone:
		if got.err != nil || got.status != http.StatusOK || !bytes.Contains(got.body, []byte("AA:BB:CC:DD:EE:FF")) {
			t.Fatalf("poll=%+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("poll did not receive wake")
	}
}

func TestEnrollmentRecoveryPreservesTargetsAndRevokesCredentials(t *testing.T) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	s, srv := newEnrollmentServer(t, &now, store.DefaultEnrollmentLimits())
	owner, setup, poll, recovery := token(t), token(t), token(t), token(t)
	id := createEnrollment(t, s, srv.URL, "register", owner, setup)
	_, raw := redeem(t, srv.URL, id, setup, map[string]string{"purpose": "register", "device_id": "WB-0123456789abcdef", "polling_token": poll, "recovery_secret": recovery})
	var registered struct {
		DeviceID string `json:"device_id"`
	}
	_ = json.Unmarshal(raw, &registered)
	if _, err := s.InsertTarget(store.Target{DeviceID: registered.DeviceID, Label: "PC", MAC: "AA:BB:CC:DD:EE:FF", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertBookmark(store.Bookmark{SecretHash: auth.HashToken(token(t)), DeviceID: registered.DeviceID, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	newOwner, newSetup, newPoll := token(t), token(t), token(t)
	recoveryID := createEnrollment(t, s, srv.URL, "recover", newOwner, newSetup)
	wrong, _ := redeem(t, srv.URL, recoveryID, newSetup, map[string]string{"purpose": "recover", "device_id": registered.DeviceID, "polling_token": newPoll, "recovery_secret": token(t)})
	if wrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong recovery secret status=%d", wrong.StatusCode)
	}
	resp, body := redeem(t, srv.URL, recoveryID, newSetup, map[string]string{"purpose": "recover", "device_id": registered.DeviceID, "polling_token": newPoll, "recovery_secret": recovery})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("recover status=%d body=%s", resp.StatusCode, body)
	}
	if targets, err := s.ListTargetsByDevice(registered.DeviceID); err != nil || len(targets) != 1 {
		t.Fatalf("targets=%v err=%v", targets, err)
	}
	for _, credential := range []struct{ path, secret string }{{"/d/", owner}, {"/v1/poll", poll}} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+credential.path+credential.secret, nil)
		if credential.path == "/v1/poll" {
			req.URL.Path = "/v1/poll"
			req.Header.Set("Authorization", "Bearer "+credential.secret)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound && r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("old credential status=%d", r.StatusCode)
		}
	}
	if r, err := http.Get(srv.URL + "/d/" + newOwner); err != nil {
		t.Fatal(err)
	} else {
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("new owner status=%d", r.StatusCode)
		}
	}

	conflict, _ := redeem(t, srv.URL, recoveryID, newSetup, map[string]string{"purpose": "recover", "device_id": registered.DeviceID, "polling_token": token(t), "recovery_secret": recovery})
	if conflict.StatusCode != http.StatusConflict {
		t.Fatalf("conflict status=%d", conflict.StatusCode)
	}
}

func TestEnrollmentRejectsWrongSecretsPurposeAndExpiration(t *testing.T) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	s, srv := newEnrollmentServer(t, &now, store.DefaultEnrollmentLimits())
	owner, setup := token(t), token(t)
	id := createEnrollment(t, s, srv.URL, "register", owner, setup)
	body := map[string]string{"purpose": "register", "device_id": "WB-0123456789abcdef", "polling_token": token(t), "recovery_secret": token(t)}
	if r, _ := redeem(t, srv.URL, id, token(t), body); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong setup=%d", r.StatusCode)
	}
	body["purpose"] = "recover"
	body["device_id"] = "WB-0123456789abcdef"
	if r, _ := redeem(t, srv.URL, id, setup, body); r.StatusCode != http.StatusConflict {
		t.Fatalf("wrong purpose=%d", r.StatusCode)
	}
	now = now.Add(31 * time.Minute)
	body["purpose"] = "register"
	if r, _ := redeem(t, srv.URL, id, setup, body); r.StatusCode != http.StatusGone {
		t.Fatalf("expired=%d", r.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/enrollments/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+token(t))
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong owner=%d", r.StatusCode)
	}
}

func TestEnrollmentLimitsAndDisabledRegistration(t *testing.T) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	limits := store.DefaultEnrollmentLimits()
	limits.PendingEnrollments = 1
	limits.CreationsPerIPHour = 2
	s, srv := newEnrollmentServer(t, &now, limits)
	createEnrollment(t, s, srv.URL, "register", token(t), token(t))
	extraInvite := token(t)
	if err := s.InsertInvite(auth.HashToken(extraInvite), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r, _ := postJSON(t, srv.URL+"/v1/enrollments", "", map[string]string{"purpose": "register", "owner_secret": token(t), "setup_secret": token(t), "invite_code": extraInvite})
	if r.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("capacity=%d", r.StatusCode)
	}
	now = now.Add(31 * time.Minute)
	createEnrollment(t, s, srv.URL, "register", token(t), token(t))
}

func TestEnrollmentRegistrationDisabledButRecoveryCreationAllowed(t *testing.T) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	limiter := ratelimit.New(ratelimit.ProductionConfig())
	cfg := api.EnrollmentConfig{RegistrationEnabled: false, Limits: store.DefaultEnrollmentLimits(), Now: func() time.Time { return now }}
	srv := httptest.NewServer(api.NewRouter(queue.New(), s, time.Second, zerolog.Nop(), limiter, "https://relay.example", time.Millisecond, cfg))
	t.Cleanup(func() { srv.Close(); limiter.Close(); s.Close() })
	for _, tc := range []struct {
		purpose string
		want    int
	}{{"register", http.StatusServiceUnavailable}, {"recover", http.StatusCreated}} {
		resp, _ := postJSON(t, srv.URL+"/v1/enrollments", "", map[string]string{"purpose": tc.purpose, "owner_secret": token(t), "setup_secret": token(t)})
		if resp.StatusCode != tc.want {
			t.Errorf("%s status=%d want=%d", tc.purpose, resp.StatusCode, tc.want)
		}
	}
}
