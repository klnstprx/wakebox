package api_test

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wakebox/relay/internal/ui"
)

func get(t *testing.T, f *fixture, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

// withSite installs operator settings for one test and restores the default.
func withSite(t *testing.T, s ui.Site) {
	t.Helper()
	ui.SetSite(s)
	t.Cleanup(func() { ui.SetSite(ui.Site{}) })
}

func TestPrivacyPage_WithoutOperatorNoticeSaysOperatorHasNotPublishedDetails(t *testing.T) {
	f := newFixture(t)
	code, body := get(t, f, "/privacy")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if !strings.Contains(body, "hasn't published their details") {
		t.Errorf("a relay without an operator notice must say so; body:\n%s", body)
	}
	if strings.Contains(body, "Contributions") {
		t.Errorf("contribution section must not appear when no URL is configured")
	}
}

func TestPrivacyPage_ShowsOperatorNoticeAndContributionProvider(t *testing.T) {
	withSite(t, ui.Site{
		ContributeURL:  "https://ko-fi.com/example",
		ContributeHost: "ko-fi.com",
		OperatorNotice: template.HTML(`<p id="op">Run by Example Operator</p>`),
	})
	f := newFixture(t)
	_, body := get(t, f, "/privacy")
	if !strings.Contains(body, `<p id="op">Run by Example Operator</p>`) {
		t.Errorf("operator notice missing or escaped; body:\n%s", body)
	}
	if strings.Contains(body, "hasn't published their details") {
		t.Errorf("fallback text shown although a notice is configured")
	}
	if !strings.Contains(body, `href="https://ko-fi.com/example"`) || !strings.Contains(body, ">ko-fi.com<") {
		t.Errorf("contribution provider link missing; body:\n%s", body)
	}
}

func TestPublicPages_LinkContributionOnlyWhenConfigured(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/", "/security", "/privacy"} {
		if _, body := get(t, f, path); strings.Contains(body, "Support hosting") {
			t.Errorf("%s: contribution link shown without configuration", path)
		}
	}
	withSite(t, ui.Site{ContributeURL: "https://github.com/sponsors/example", ContributeHost: "github.com"})
	for _, path := range []string{"/", "/security", "/privacy"} {
		_, body := get(t, f, path)
		if !strings.Contains(body, `href="https://github.com/sponsors/example"`) {
			t.Errorf("%s: configured contribution link missing", path)
		}
		if !strings.Contains(body, `href="/privacy"`) {
			t.Errorf("%s: footer must link the privacy notice", path)
		}
	}
}

func TestDashboard_ShowsBoardIDForDeletionRequests(t *testing.T) {
	f := newFixture(t)
	code, body := get(t, f, "/d/"+bookmarkSecret)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if !strings.Contains(body, deviceID) {
		t.Errorf("dashboard must show the board ID the privacy notice tells owners to quote")
	}
}
