package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSite_Empty(t *testing.T) {
	s, err := LoadSite("", "")
	if err != nil || s != (Site{}) {
		t.Fatalf("no settings must give the zero Site, got %+v, %v", s, err)
	}
}

func TestLoadSite_ContributionURL(t *testing.T) {
	s, err := LoadSite(" https://www.ko-fi.com/example ", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.ContributeURL != "https://www.ko-fi.com/example" || s.ContributeHost != "ko-fi.com" {
		t.Fatalf("got %+v", s)
	}
	for _, bad := range []string{"http://ko-fi.com/x", "javascript:alert(1)", "ko-fi.com/x", "https://user:pw@ko-fi.com/x", "https:///x"} {
		if _, err := LoadSite(bad, ""); err == nil {
			t.Errorf("LoadSite(%q) must be rejected", bad)
		}
	}
}

func TestLoadSite_OperatorNotice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "operator.html")
	if err := os.WriteFile(path, []byte("<p>Run by Example</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSite("", path)
	if err != nil || string(s.OperatorNotice) != "<p>Run by Example</p>" {
		t.Fatalf("got %+v, %v", s, err)
	}
	if _, err := LoadSite("", filepath.Join(dir, "missing.html")); err == nil {
		t.Error("a configured but missing notice must fail startup")
	}
	big := filepath.Join(dir, "big.html")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", maxOperatorNoticeBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSite("", big); err == nil {
		t.Error("an oversized notice must be rejected")
	}
}
