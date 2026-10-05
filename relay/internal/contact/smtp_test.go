package contact

import "testing"

func TestRejectsHeaderInjectionAndPlaintextSMTP(t *testing.T) {
	for _, s := range []SMTP{
		{Addr: "mail.example:25", From: "from@example.com", To: "owner@example.com"},
		{Addr: "mail.example:587", From: "from@example.com\r\nBcc: other@example.com", To: "owner@example.com"},
		{Addr: "mail.example:465", From: "from@example.com", To: "owner@example.com\n"},
	} {
		if s.Validate() == nil {
			t.Fatalf("unsafe config accepted: %+v", s)
		}
	}
	for _, email := range []string{"User <user@example.com>", "user@example.com\r\nBcc:x@example.com", ""} {
		if ValidAddress(email) {
			t.Fatalf("invalid address accepted: %q", email)
		}
	}
}
