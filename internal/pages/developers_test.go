package pages

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/openpak/website/internal/sso"
)

func TestDeveloperAccess(t *testing.T) {
	s, fc, db := newTestServer(t)
	a, b := seedTwoAccounts(fc)
	s.AdminAccountIDs = []string{"acct-" + a}
	s.SSO = sso.New([]sso.Client{{ID: "developers", Origins: []string{devOrigin}}})
	admin := login(t, s, a, "password-A-1")
	member := login(t, s, b, "password-B-1")
	portal := s.DeveloperWorkspace()
	visit := func(path string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", devOrigin+path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		portal.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s status %d, want %d", r.URL.Path, rec.Code, want)
		}
		return rec
	}
	for _, p := range []string{"/openpak.postman_collection.json", "/openapi.yaml", "/sites.yaml", "/registry.yaml", "/scalar.js", "/init.js"} {
		visit(p, nil, 401)
	}
	begin := visit("/", nil, 303)
	auth, _ := url.Parse(begin.Header().Get("Location"))
	proof := begin.Result().Cookies()[0]
	back := authedRequest(s, member, "GET", auth.RequestURI(), nil)
	cb, _ := url.Parse(back.Header().Get("Location"))
	if cb.Host != "developer.openpak.org" {
		t.Fatal("missing callback")
	}
	visit(cb.RequestURI()+"x", nil, 400)
	res := visit(cb.RequestURI(), proof, 303)
	visit(cb.RequestURI(), proof, 403)
	var session *http.Cookie
	for _, c := range res.Result().Cookies() {
		if c.Name == devCookie && c.HttpOnly && c.Secure {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no session")
	}
	visit("/", session, 403)
	form := url.Values{"id": {"acct-" + b}, "action": {"grant"}}
	change := func(who *httptest.ResponseRecorder, want int) {
		rec := authedRequest(s, who, "POST", "/account/developers", &form)
		if rec.Code != want {
			t.Fatalf("access change %d, want %d", rec.Code, want)
		}
	}
	change(member, 403)
	change(admin, 303)
	visit("/", session, 200)
	visit("/openpak.postman_collection.json", session, 200)
	if !strings.Contains(visit("/openapi.yaml", session, 200).Body.String(), "/companion/titles") {
		t.Fatal("missing contract")
	}
	form.Set("action", "revoke")
	change(admin, 303)
	visit("/openapi.yaml", session, 403)
	form.Set("action", "grant")
	change(admin, 303)
	if err := db.DeleteWebSessionsForAccount(t.Context(), "acct-"+b); err != nil {
		t.Fatal(err)
	}
	visit("/openapi.yaml", session, 401)
}

type devTransport func(*http.Request) (*http.Response, error)

func (f devTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDeveloperRequests(t *testing.T) {
	mux := http.NewServeMux()
	count := 0
	var seen []string
	registerDeveloperRequests(mux, devTransport(func(r *http.Request) (*http.Response, error) {
		count++
		seen = append(seen, r.URL.String())
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Internal-Key") != "" {
			t.Fatal("unexpected secret header forwarded")
		}
		if r.URL.Host == "openpak.org" && (r.URL.String() != "https://openpak.org/api/v1/companion/titles?x=1" || r.Header.Get("Idempotency-Key") != "example" || r.Header.Get("Authorization") != "Bearer test") {
			t.Fatal("unexpected forwarded request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{"Set-Cookie": {"unexpected=true"}, "Content-Type": {"application/json"}}}, nil
	}))
	for _, tc := range []struct {
		p, origin string
		want      int
	}{
		{"openpak.org/api/v1/companion/titles?x=1", devOrigin, 200},
		{"splat.openpak.org/api/s2/schedules", devOrigin, 200},
		{"splat.openpak.org/api/s3/schedule", devOrigin, 200},
		{"verse.openpak.org/api/v1/communities", devOrigin, 200},
		{"verse.openpak.org/api/v1/feed", devOrigin, 404},
		{"crossing.openpak.org/api/v1/items", devOrigin, 200},
		{"openpak.org/api/v1/companion/titles?x=1", "https://example.com", 403},
		{"openpak.org/api/v1/internal/crash-reports", devOrigin, 404},
		{"example.org/api/v1/me", devOrigin, 404},
		{"openpak.org/api/v1/companion/titles/%2e%2e", devOrigin, 400},
	} {
		r := httptest.NewRequest("GET", "/request/"+tc.p, nil)
		r.Header.Set("X-OpenPak-Client", "workspace")
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", "Bearer test")
		r.Header.Set("Cookie", "secret=1")
		r.Header.Set("X-Internal-Key", "private")
		r.Header.Set("Idempotency-Key", "example")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if rec.Code != tc.want || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s got %d want %d", tc.p, rec.Code, tc.want)
		}
	}
	if count != 5 {
		t.Fatalf("got %d forwarded requests (%v), want 5", count, seen)
	}
}
