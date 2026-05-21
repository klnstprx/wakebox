package api

import "testing"

func TestRedactPath(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"/v1/poll", "/v1/poll"},
		{"/static/style.css", "/static/style.css"},
		{"/", "/"},
		{"", ""},
		{"/d/raw-bookmark-secret-xyz", "/d/<redacted>"},
		{"/d/raw-bookmark-secret-xyz/wake/42", "/d/<redacted>/wake/42"},
		{"/d/raw-bookmark-secret-xyz/targets", "/d/<redacted>/targets"},
		{"/d/raw-bookmark-secret-xyz/targets/7", "/d/<redacted>/targets/7"},
		{"/d/", "/d/<redacted>"},
	}
	for _, tc := range cases {
		if got := redactPath(tc.in); got != tc.want {
			t.Errorf("redactPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
