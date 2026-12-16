package main

import (
	"net/http/httptest"
	"testing"
)

func TestRetiredCommunity(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/?private=example", 302}, {"HEAD", "/", 302}, {"POST", "/", 410}, {"GET", "/api/v9/gateway", 410}, {"GET", "/healthz", 410}, {"GET", "//example.org", 410},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		retiredCommunity(w, r)
		loc := w.Header().Get("Location")
		if w.Code != tc.code || (tc.code == 410 && loc != "") || (tc.code == 302 && loc != "https://docs.openpak.org/players/account/#sign-in-to-openpak-community") {
			t.Fatalf("%v: %d %q", tc, w.Code, loc)
		}
	}
}
