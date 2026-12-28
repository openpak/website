package main

import "net/http"

// Community reads the same public feeds as the catalogue. Never enable
// credentialed CORS or pass through an arbitrary origin.
func communityFeedHeaders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" {
		return
	}
	switch r.URL.Path {
	case "/api/v1/titles", "/api/v1/status", "/static/announce/community/calendar.json":
	default:
		return
	}
	w.Header().Add("Vary", "Origin")
	switch origin := r.Header.Get("Origin"); origin {
	case "https://community.openpak.org", "fluxer-app://app":
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
}
