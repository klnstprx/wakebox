package api_test

import (
	"net/http"
	"testing"
	"time"
	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

func TestAPIRequiresInviteAndRecoveryDoesNot(t *testing.T) {
	now := time.Now().UTC()
	s, srv := newEnrollmentServer(t, &now, store.DefaultEnrollmentLimits())
	body := map[string]string{"purpose": "register", "owner_secret": token(t), "setup_secret": token(t)}
	for _, code := range []string{"", token(t)} {
		body["invite_code"] = code
		r, _ := postJSON(t, srv.URL+"/v1/enrollments", "", body)
		if r.StatusCode != 403 {
			t.Fatalf("uninvited: %d", r.StatusCode)
		}
	}
	invite := token(t)
	if err := s.InsertInvite(auth.HashToken(invite), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	body["invite_code"] = invite
	if r, _ := postJSON(t, srv.URL+"/v1/enrollments", "", body); r.StatusCode != http.StatusCreated {
		t.Fatalf("invited: %d", r.StatusCode)
	}
	body["owner_secret"], body["setup_secret"] = token(t), token(t)
	if r, _ := postJSON(t, srv.URL+"/v1/enrollments", "", body); r.StatusCode != 403 {
		t.Fatalf("invite stolen while reserved: %d", r.StatusCode)
	}
	body["purpose"] = "recover"
	delete(body, "invite_code")
	if r, _ := postJSON(t, srv.URL+"/v1/enrollments", "", body); r.StatusCode != http.StatusCreated {
		t.Fatalf("recovery blocked: %d", r.StatusCode)
	}
}
