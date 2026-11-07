package ui

import (
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
)

// Site holds per-operator settings shown on the public pages. The relay binary
// is shared by the hosted service and self-hosters, so anything that depends on
// who runs a relay (who is responsible for the data, which providers process
// it, how long server logs are kept, where contributions go) comes from here
// rather than from the templates.
type Site struct {
	// ContributeURL is an optional https link for voluntary contributions.
	ContributeURL string
	// ContributeHost is ContributeURL's host, shown as the provider name.
	ContributeHost string
	// OperatorNotice is the operator's section of the privacy notice. It is
	// read from a file the operator controls and rendered as trusted HTML.
	OperatorNotice template.HTML
}

const maxOperatorNoticeBytes = 64 << 10

var site atomic.Pointer[Site]

// SetSite installs the operator settings. Call once at startup.
func SetSite(s Site) { site.Store(&s) }

// CurrentSite returns the installed settings, or the zero Site.
func CurrentSite() Site {
	if s := site.Load(); s != nil {
		return *s
	}
	return Site{}
}

// LoadSite validates operator settings, typically WAKEBOX_CONTRIBUTE_URL and
// the file named by WAKEBOX_OPERATOR_NOTICE. Both are optional; an invalid
// value is an error so a misconfigured relay fails at startup, not silently.
func LoadSite(contributeURL, operatorNoticePath string) (Site, error) {
	var s Site
	if contributeURL = strings.TrimSpace(contributeURL); contributeURL != "" {
		u, err := url.Parse(contributeURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return Site{}, errors.New("contribution URL must be an absolute https URL")
		}
		s.ContributeURL = u.String()
		s.ContributeHost = strings.TrimPrefix(u.Hostname(), "www.")
	}
	if operatorNoticePath != "" {
		b, err := os.ReadFile(operatorNoticePath)
		if err != nil {
			return Site{}, fmt.Errorf("read operator notice: %w", err)
		}
		if len(b) > maxOperatorNoticeBytes {
			return Site{}, fmt.Errorf("operator notice is larger than %d bytes", maxOperatorNoticeBytes)
		}
		s.OperatorNotice = template.HTML(b) //nolint:gosec // operator-controlled file, documented as trusted HTML
	}
	return s, nil
}
