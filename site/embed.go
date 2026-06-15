package main

import "embed"

// The page and its assets ship inside the binary — one file to deploy, nothing
// to misplace on the VPS. fonts/ holds self-hosted woff2 (no Google Fonts), so
// the strict font-src 'self' CSP holds and the page makes zero third-party
// requests.

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/site.css static/site.js static/icons/* static/fonts/*
var staticFS embed.FS
