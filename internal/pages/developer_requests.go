package pages

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/openpak/website/openapi"
	"gopkg.in/yaml.v3"
)

// Only documented client operations may be tried. Never accept a destination
// URL or forward browser cookies, proxy headers or an upstream redirect.
func registerDeveloperRequests(mux *http.ServeMux, transport http.RoundTripper) {
	var doc struct{ Paths map[string]map[string]any }
	if err := yaml.Unmarshal(openapi.V1, &doc); err != nil {
		panic(err)
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	register := func(method, host, pattern string) {
		prefix := "/request/" + host
		mux.HandleFunc(method+" "+prefix+pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method || r.Header.Get("X-OpenPak-Client") != "workspace" || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != devOrigin {
				http.Error(w, "Use the workspace client", 403)
				return
			}
			p := strings.TrimPrefix(r.URL.Path, prefix)
			if path.Clean(p) != p || strings.ContainsAny(p, "%\\") || strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") {
				http.Error(w, "Invalid path", 400)
				return
			}
			target := url.URL{Scheme: "https", Host: host, Path: p, RawQuery: r.URL.RawQuery}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20<<20))
			if err != nil {
				http.Error(w, "Use a native client for large requests", 413)
				return
			}
			req, err := http.NewRequestWithContext(r.Context(), method, target.String(), bytes.NewReader(body))
			if err != nil {
				http.Error(w, "Invalid request", 400)
				return
			}
			for _, k := range []string{"Authorization", "Accept", "Content-Type", "If-None-Match", "Idempotency-Key", "Accept-Language", "X-OpenVerse-Post"} {
				if v := r.Header.Get(k); v != "" {
					req.Header.Set(k, v)
				}
			}
			resp, err := client.Do(req)
			if err != nil {
				http.Error(w, "API unavailable", 502)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != 304 {
				http.Error(w, "Use the original URL in a native client for redirects", 409)
				return
			}
			const limit = 20 << 20
			data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
			if err != nil || len(data) > limit {
				http.Error(w, "Use a native client for this response", 502)
				return
			}
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
			w.Header().Set("Content-Type", "application/octet-stream")
			for _, kind := range []string{"application/json", "text/plain"} {
				if strings.Split(resp.Header.Get("Content-Type"), ";")[0] == kind {
					w.Header().Set("Content-Type", kind)
				}
			}
			for _, k := range []string{"ETag", "Retry-After"} {
				if value := resp.Header.Get(k); value != "" {
					w.Header().Set(k, value)
				}
			}
			w.WriteHeader(resp.StatusCode)
			w.Write(data)
		})
	}
	for p, ops := range doc.Paths {
		if strings.HasPrefix(p, "/internal/") || strings.HasPrefix(p, "/admin/") || strings.HasPrefix(p, "/federation/") || strings.HasPrefix(p, "/staff/") || strings.HasPrefix(p, "/me/community/staff/") || p == "/me/live" || p == "/me/voice/ws" {
			continue
		}
		for _, method := range []string{"GET", "POST", "PUT", "DELETE", "PATCH"} {
			if _, ok := ops[strings.ToLower(method)]; ok {
				register(method, "openpak.org", "/api/v1"+p)
			}
		}
	}
	for _, p := range []string{
		"/api/stages", "/api/matches", "/api/splatfest",
		"/api/s2/schedules", "/api/s2/league", "/api/s2/xpower", "/api/s2/splatfest", "/api/s2/shop",
		"/api/s3/schedule", "/api/s3/fests", "/api/s3/leaderboards", "/api/s3/shop",
	} {
		register("GET", "splat.openpak.org", p)
	}
	for _, p := range []string{
		"/api/v1/communities", "/api/v1/communities/{id}", "/api/v1/communities/{id}/posts",
		"/api/v1/posts/{id}", "/api/v1/posts/{id}/replies",
		"/api/v1/users/{id}", "/api/v1/users/{id}/posts",
		"/posts/{id}/oembed.json",
	} {
		register("GET", "verse.openpak.org", p)
	}
	for _, p := range []string{"/api/v1/items", "/api/v1/items/{code}", "/api/v1/items/{code}/image", "/api/v1/counts"} {
		register("GET", "crossing.openpak.org", p)
	}
	register("GET", "status.openpak.org", "/api/status")
	for _, p := range []string{"/themes/{id}", "/status/live.json", "/status/map.json", "/ca.pem", "/api/emulator/v1/bcat/titles", "/api/emulator/v1/bcat/titles/{title}"} {
		register("GET", "openpak.org", p)
	}
}
