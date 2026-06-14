package cli_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/cli"
	"wakebox/relay/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateBookmark_PersistsAndReturnsSecret(t *testing.T) {
	s := newStore(t)

	dev, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}

	bm, err := cli.CreateBookmark(s, dev.DeviceID, "phone")
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if bm.Secret == "" {
		t.Fatal("returned Secret is empty")
	}

	// The returned raw secret must hash to a stored bookmark row pointing at the device.
	got, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret))
	if err != nil {
		t.Fatalf("GetBookmarkBySecretHash: %v", err)
	}
	if got.DeviceID != dev.DeviceID {
		t.Errorf("bookmark device-id = %q, want %q", got.DeviceID, dev.DeviceID)
	}
	if got.Label != "phone" {
		t.Errorf("bookmark label = %q, want %q", got.Label, "phone")
	}
}

func TestCreateBookmark_RejectsUnknownDevice(t *testing.T) {
	s := newStore(t)

	_, err := cli.CreateBookmark(s, "WB-NOTREAL", "phone")
	if err == nil {
		t.Error("CreateBookmark for unknown device returned no error")
	}
}

func TestDeleteBookmark_InvalidatesURL(t *testing.T) {
	s := newStore(t)

	dev, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	bm, err := cli.CreateBookmark(s, dev.DeviceID, "phone")
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}

	if err := cli.DeleteBookmark(s, bm.Secret); err != nil {
		t.Fatalf("DeleteBookmark: %v", err)
	}

	// Lookup by the original hash must now miss — proving the bookmark URL
	// is dead (api.WithBookmark resolves via this same lookup).
	if _, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bookmark still resolvable: err=%v", err)
	}

	// Parent device must remain — bookmark-delete must not cascade upward.
	if _, err := s.GetDeviceByID(dev.DeviceID); err != nil {
		t.Errorf("device wrongly removed by bookmark delete: %v", err)
	}

	// Re-delete must surface ErrNotFound, not silently succeed.
	if err := cli.DeleteBookmark(s, bm.Secret); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("re-delete err = %v, want wraps ErrNotFound", err)
	}
}

func TestDeleteDevice_CascadesToBookmarksAndTargets(t *testing.T) {
	s := newStore(t)

	dev, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	bm, err := cli.CreateBookmark(s, dev.DeviceID, "phone")
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if _, err := s.InsertTarget(store.Target{
		DeviceID:  dev.DeviceID,
		Label:     "Desktop",
		MAC:       "AA:BB:CC:DD:EE:FF",
		CreatedAt: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertTarget: %v", err)
	}

	if err := cli.DeleteDevice(s, dev.DeviceID); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}

	if _, err := s.GetDeviceByID(dev.DeviceID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("device still present: err=%v", err)
	}
	if _, err := s.GetBookmarkBySecretHash(auth.HashToken(bm.Secret)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bookmark not cascaded: err=%v", err)
	}
	if got, _ := s.ListTargetsByDevice(dev.DeviceID); len(got) != 0 {
		t.Errorf("targets not cascaded: %+v", got)
	}

	if err := cli.DeleteDevice(s, dev.DeviceID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("re-delete err = %v, want wraps ErrNotFound", err)
	}
}

func TestProvisionDevice_PersistsFactoryStateAndReturnsRawSecrets(t *testing.T) {
	s := newStore(t)

	p, err := cli.ProvisionDevice(s, "Customer #42")
	if err != nil {
		t.Fatalf("ProvisionDevice: %v", err)
	}
	if !strings.HasPrefix(p.DeviceID, "WB-") {
		t.Errorf("DeviceID = %q, want WB- prefix", p.DeviceID)
	}
	if p.FactorySecret == "" || p.PairToken == "" {
		t.Fatal("ProvisionDevice returned empty FactorySecret or PairToken")
	}
	if p.FactorySecret == p.PairToken {
		// Both are 32-byte random; collision probability is ~2^-256.
		// If they match, the RNG is broken or both came from the same source.
		t.Error("FactorySecret and PairToken are equal — RNG bug?")
	}

	// factory_secret is stored plaintext; GetFactorySecret returns the same string.
	gotSecret, err := s.GetFactorySecret(p.DeviceID)
	if err != nil {
		t.Fatalf("GetFactorySecret: %v", err)
	}
	if gotSecret != p.FactorySecret {
		t.Errorf("stored factory_secret = %q, want %q", gotSecret, p.FactorySecret)
	}

	// pair_token is stored as a hash; the raw value must validate via ClaimDevice.
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	if err := s.ClaimDevice(p.DeviceID, auth.HashToken(p.PairToken), "bm-test", "", now); err != nil {
		t.Errorf("raw pair_token did not validate via ClaimDevice: %v", err)
	}
}

func TestFormatProvisioned_QRURLIsParseableAndCarriesParams(t *testing.T) {
	p := cli.ProvisionedDevice{
		DeviceID:      "WB-abc12345",
		FactorySecret: "FACTORYSECRETVALUE",
		PairToken:     "PAIRTOKENVALUE",
	}
	out := cli.FormatProvisioned(p, "https://wakebox.tech")

	// Extract the URL line (the one that starts with "  https://").
	var rawURL string
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "https://") {
			rawURL = line
			break
		}
	}
	if rawURL == "" {
		t.Fatalf("no URL line found in output:\n%s", out)
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", rawURL, err)
	}
	if u.Host != "wakebox.tech" || u.Path != "/setup" {
		t.Errorf("URL host/path = %q %q, want wakebox.tech /setup", u.Host, u.Path)
	}
	if got := u.Query().Get("id"); got != p.DeviceID {
		t.Errorf("query id = %q, want %q", got, p.DeviceID)
	}
	if got := u.Query().Get("pair"); got != p.PairToken {
		t.Errorf("query pair = %q, want %q", got, p.PairToken)
	}
}

func TestFormatProvisioned_PIOCommandCarriesSecrets(t *testing.T) {
	p := cli.ProvisionedDevice{
		DeviceID:      "WB-deadbeef",
		FactorySecret: "TOPSECRETBYTES",
		PairToken:     "qrpubvalue",
	}
	out := cli.FormatProvisioned(p, "https://wakebox.tech")

	wantSnippets := []string{
		"pio run -e factory -t upload",
		`env WAKEBOX_DEVICE_ID='WB-deadbeef'`,
		`WAKEBOX_FACTORY_SECRET='TOPSECRETBYTES'`,
	}
	for _, w := range wantSnippets {
		if !strings.Contains(out, w) {
			t.Errorf("output missing %q\nfull output:\n%s", w, out)
		}
	}
	// pair_token must NOT appear in the flash command — it's the QR side, not the
	// firmware side, and leaking it into the build would weaken the trust model.
	flashBlock := out[strings.Index(out, "env WAKEBOX_DEVICE_ID"):]
	if strings.Contains(flashBlock, p.PairToken) {
		t.Errorf("pair_token leaked into flash command block:\n%s", flashBlock)
	}
}

func TestSetupURL(t *testing.T) {
	p := cli.ProvisionedDevice{
		DeviceID:      "WB-abc12345",
		FactorySecret: "FACTORYSECRETVALUE",
		PairToken:     "PAIRTOKENVALUE",
	}
	want := "https://wakebox.tech/setup?id=" + p.DeviceID + "&pair=" + p.PairToken

	tests := []struct {
		name    string
		baseURL string
		want    string
	}{
		{"trailing slash trimmed", "https://wakebox.tech/", want},
		{"no trailing slash", "https://wakebox.tech", want},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cli.SetupURL(p, tt.baseURL); got != tt.want {
				t.Errorf("SetupURL(%q) = %q, want %q", tt.baseURL, got, tt.want)
			}
		})
	}
}

// TestFormatProvisioned_EmbedsSetupURL is the drift guard: the URL line printed
// in the provisioning block and the QR target must both come from SetupURL, so
// the rendered block must contain SetupURL's output verbatim.
func TestFormatProvisioned_EmbedsSetupURL(t *testing.T) {
	p := cli.ProvisionedDevice{
		DeviceID:      "WB-abc12345",
		FactorySecret: "FACTORYSECRETVALUE",
		PairToken:     "PAIRTOKENVALUE",
	}
	base := "https://wakebox.tech"
	if out := cli.FormatProvisioned(p, base); !strings.Contains(out, cli.SetupURL(p, base)) {
		t.Errorf("FormatProvisioned output does not contain SetupURL(%q):\n%s", base, out)
	}
}

func TestCreateDevice_PersistsAndReturnsToken(t *testing.T) {
	s := newStore(t)

	res, err := cli.CreateDevice(s, "Living Room")
	if err != nil {
		t.Fatalf("CreateDevice: %v", err)
	}
	if !strings.HasPrefix(res.DeviceID, "WB-") {
		t.Errorf("DeviceID = %q, want WB- prefix", res.DeviceID)
	}
	if res.Token == "" {
		t.Fatal("returned Token is empty")
	}

	// The returned raw token must hash to a stored device row.
	got, err := s.GetDeviceByTokenHash(auth.HashToken(res.Token))
	if err != nil {
		t.Fatalf("GetDeviceByTokenHash: %v", err)
	}
	if got.ID != res.DeviceID {
		t.Errorf("stored device ID = %q, want %q", got.ID, res.DeviceID)
	}
	if got.Label != "Living Room" {
		t.Errorf("stored label = %q, want %q", got.Label, "Living Room")
	}
}
