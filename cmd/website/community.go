package main

import "net/http"

// Retired Community clients can send credentials and private paths. Keep
// this listener separate from the website mux and never replay a request.
func retiredCommunity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	if r.URL.Path != "/" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.Error(w, "This Community endpoint has retired.", http.StatusGone)
		return
	}
	w.Header().Set("Location", "https://docs.openpak.org/players/account/#sign-in-to-openpak-community")
	w.WriteHeader(http.StatusFound)
}
