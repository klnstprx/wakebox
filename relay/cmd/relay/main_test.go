package main

import (
	"slices"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in   []string
		sub  string
		rest []string
	}{
		{nil, "serve", nil},
		{[]string{"-addr", ":9090"}, "serve", []string{"-addr", ":9090"}},
		{[]string{"-h"}, "help", []string{}},
		{[]string{"--help"}, "help", []string{}},
		{[]string{"create-invite", "-ttl", "24h"}, "create-invite", []string{"-ttl", "24h"}},
	}
	for _, c := range cases {
		sub, rest := splitArgs(c.in)
		if sub != c.sub || !slices.Equal(rest, c.rest) {
			t.Errorf("splitArgs(%q) = %q %q, want %q %q", c.in, sub, rest, c.sub, c.rest)
		}
	}
}
