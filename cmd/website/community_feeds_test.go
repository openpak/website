package main

import (
	"net/http/httptest"
	"testing"
)

func TestCommunityFeedHeaders(t *testing.T) {
	const web = "https://community.openpak.org"
	for _, tc := range []struct{ method, path, origin, want string }{
		{"GET", "/api/v1/titles", web, web},
		{"GET", "/api/v1/status", "fluxer-app://app", "fluxer-app://app"},
		{"GET", "/static/announce/community/calendar.json", web, web},
		{"GET", "/api/v1/status", web + ".example", ""},
		{"GET", "/api/v1/status?x=1", web, ""},
		{"POST", "/api/v1/titles", web, ""},
		{"GET", "/api/v1/me/community", web, ""},
		{"GET", "/api/v1/titles", "null", ""},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Origin", tc.origin)
		communityFeedHeaders(w, r)
		if w.Header().Get("Access-Control-Allow-Origin") != tc.want || w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("%+v: %v", tc, w.Header())
		}
	}
}
