package api

import (
	"bytes"
	"net/http"

	"wakebox/relay/internal/ui"

	"github.com/rs/zerolog"
)

const installerContentSecurityPolicy = "default-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; manifest-src 'self'"

func securityPageHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := ui.RenderSecurity(&buf); err != nil {
			logger.Warn().Err(err).Msg("render security")
			http.Error(w, "render security", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

func docsPageHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := ui.RenderDocs(&buf); err != nil {
			logger.Warn().Err(err).Msg("render docs")
			http.Error(w, "render docs", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

func privacyPageHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := ui.RenderPrivacy(&buf); err != nil {
			logger.Warn().Err(err).Msg("render privacy")
			http.Error(w, "render privacy", http.StatusInternalServerError)
			return
		}
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}

func setupHandler(logger zerolog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := ui.RenderSetup(&buf, ui.Setup{}); err != nil {
			logger.Warn().Err(err).Msg("render setup")
			http.Error(w, "render setup", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Security-Policy", installerContentSecurityPolicy)
		writeHTML(w, http.StatusOK, buf.Bytes())
	}
}
