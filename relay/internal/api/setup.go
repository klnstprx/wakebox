package api

import (
	"bytes"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/ratelimit"
	"wakebox/relay/internal/store"
	"wakebox/relay/internal/ui"

	"github.com/rs/zerolog"
)

// deviceAPSSID derives the open SSID the device broadcasts in setup mode from
// its device_id. The setup page (relay-side) uses it today; the firmware will
// derive the same SSID at NVS boot (Slice 3, see SLICE3_PLAN §F.2). Algorithm:
// "WakeBox-" + everything after the "WB-" prefix.
func deviceAPSSID(deviceID string) string {
	return "WakeBox-" + strings.TrimPrefix(deviceID, "WB-")
}

// setupHandler renders the QR landing page. Empty query params still produce
// a valid page — a typed URL gets the "scan the QR" fallback rather than a
// confusing form with no values.
func setupHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view := ui.Setup{
			DeviceID:  r.URL.Query().Get("id"),
			PairToken: r.URL.Query().Get("pair"),
		}
		var buf bytes.Buffer
		if err := ui.RenderSetup(&buf, view); err != nil {
			logger.Warn().Err(err).Msg("render setup")
			http.Error(w, "render setup", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

// setupClaimHandler is the HTMX target for the "Claim this device" button.
// Returns an HTML partial that HTMX swaps into #setup-result. Per locked
// design, we DO NOT return JSON here — the page user wouldn't see it.
// Both success and error paths return 200 with HTML so HTMX swaps cleanly.
func setupClaimHandler(s *store.Store, limiter *ratelimit.Limiter, logger zerolog.Logger, baseURL string) http.HandlerFunc {
	base := strings.TrimRight(baseURL, "/")
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, retry := limiter.AllowUnauthIP(limiter.ClientIP(r)); !ok {
			write429(w, retry)
			return
		}
		// Cap the body before ParseForm reads it. When the cap trips, ParseForm
		// errors and falls into the existing "couldn't read the form" partial —
		// the HTMX contract (always 200 + HTML) is preserved.
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		if err := r.ParseForm(); err != nil {
			renderSetupError(w, logger, "Couldn't read the form. Reload the page and try again.")
			return
		}
		deviceID := strings.TrimSpace(r.PostFormValue("device_id"))
		pairToken := strings.TrimSpace(r.PostFormValue("pair_token"))
		if deviceID == "" || pairToken == "" {
			renderSetupError(w, logger, "Missing device_id or pair_token. Re-scan the QR code from the device's label.")
			return
		}

		bookmarkSecret, err := auth.NewToken()
		if err != nil {
			logger.Error().Err(err).Msg("setup claim: mint bookmark secret")
			renderSetupError(w, logger, "Something went wrong on our side. Please try again in a moment.")
			return
		}
		err = s.ClaimDevice(
			deviceID,
			auth.HashToken(pairToken),
			auth.HashToken(bookmarkSecret),
			"",
			time.Now().UTC(),
		)
		switch {
		case err == nil:
			// fall through to success
		case errors.Is(err, store.ErrNotFound):
			renderSetupError(w, logger, "We couldn't match a device to that QR code. Check the device ID and pair token on the sticker, then re-scan.")
			return
		case errors.Is(err, store.ErrAlreadyClaimed):
			renderSetupError(w, logger, "This device has already been claimed. To re-claim, hold the reset button on the device for 10 seconds and wait for it to return to setup mode, then re-scan the same QR.")
			return
		default:
			logger.Error().Err(err).Str("device_id", deviceID).Msg("setup claim: store")
			renderSetupError(w, logger, "Something went wrong on our side. Please try again in a moment.")
			return
		}

		bookmarkURL := base + "/d/" + bookmarkSecret
		// mailto bodies are RFC 6068, not form-encoded: spaces must be %20, not +.
		mailtoEsc := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
		body := "Open this link to wake your PC:\n\n" + bookmarkURL + "\n\nKeep it private — anyone with this link can wake your devices."
		mailto := "mailto:?subject=" + mailtoEsc("My WakeBox wake link") + "&body=" + mailtoEsc(body)

		var buf bytes.Buffer
		if err := ui.RenderSetupSuccess(&buf, ui.SetupSuccess{
			BookmarkURL: bookmarkURL,
			APSSID:      deviceAPSSID(deviceID),
			MailtoHref:  template.URL(mailto),
			DeviceID:    deviceID,
			PairToken:   pairToken,
		}); err != nil {
			logger.Warn().Err(err).Msg("render setup success")
			renderSetupError(w, logger, "Claim succeeded but we couldn't render the result. Reload this page.")
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

// setupStatusHandler is the HTMX-refresh target for the step-3 connection-check
// widget. Unauthenticated (only id+pair are known at setup time), so it's
// rate-limited via the per-IP unauth bucket exactly like setupClaimHandler.
//
// Anti-enumeration: a bad pair token or unknown device id (both ErrNotFound)
// renders the same "waiting to connect" partial a valid-but-not-yet-online
// device would — the response never reveals whether the device exists. The
// bookmark secret is deliberately absent here; the connected partial just tells
// the user to open the wake link they already saved.
func setupStatusHandler(s *store.Store, limiter *ratelimit.Limiter, logger zerolog.Logger, onlineWindow time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, retry := limiter.AllowUnauthIP(limiter.ClientIP(r)); !ok {
			write429(w, retry)
			return
		}
		deviceID := strings.TrimSpace(r.URL.Query().Get("id"))
		pairToken := strings.TrimSpace(r.URL.Query().Get("pair"))

		connected := false
		if deviceID != "" && pairToken != "" {
			lastSeen, everSeen, err := s.PresenceByPairToken(deviceID, auth.HashToken(pairToken))
			switch {
			case err == nil:
				connected = devicePresence(lastSeen, everSeen, time.Now(), onlineWindow) == ui.PresenceOnline
			case errors.Is(err, store.ErrNotFound):
				// Unknown device or wrong pair token: render waiting, don't leak.
			default:
				logger.Warn().Err(err).Msg("setup status: presence lookup")
			}
		}

		var buf bytes.Buffer
		if err := ui.RenderSetupStatus(&buf, ui.SetupStatus{
			DeviceID:  deviceID,
			PairToken: pairToken,
			Connected: connected,
		}); err != nil {
			logger.Warn().Err(err).Msg("render setup status")
			http.Error(w, "render setup status", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

func renderSetupError(w http.ResponseWriter, logger zerolog.Logger, msg string) {
	// The claim form now lives outside the swap target, so on an HTMX error we
	// retarget into the small #setup-error slot rather than replacing the whole
	// flow. Non-HTMX clients ignore these headers — harmless.
	w.Header().Set("HX-Retarget", "#setup-error")
	w.Header().Set("HX-Reswap", "innerHTML")
	var buf bytes.Buffer
	if err := ui.RenderSetupError(&buf, ui.SetupError{Message: msg}); err != nil {
		logger.Warn().Err(err).Msg("render setup error")
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	writeHTML(w, http.StatusOK, buf.Bytes())
}
