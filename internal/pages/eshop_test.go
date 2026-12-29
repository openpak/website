package pages

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSwitchCatalog(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/internal/store/titles" || r.Header.Get("X-Internal-Key") != "test-key" {
			t.Error("wrong store request")
		}
		if calls.Add(1) > 1 {
			http.Redirect(w, r, "/private", 302)
			return
		}
		fmt.Fprint(w, `{"titles":[{"title_id":"01FE123456789000","published":true,"version_label":"1.0.0.4","localized":{"en-US":{"name":"Audio & Music","description":"hidden description"}},"distribution":{"source":"hidden source"},"changelog":"# Changes\n@everyone\nhttps://private.invalid\nAdded new instruments.","revised_at":900},{"title_id":"hidden","published":false,"localized":{"en-US":{"name":"Unlisted app"}}}`)
		for i := range 26 {
			fmt.Fprintf(w, `,{"title_id":"item%d","published":true,"default_lang":"fr","localized":{"fr":{"name":"Livre %d"}},"changelog":"<script>unsafe()</script>","revised_at":%d}`, i, i, i)
		}
		fmt.Fprint(w, `]}`)
	}))
	defer upstream.Close()
	s, _, _ := newTestServer(t)
	get := func(path string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body := w.Body.String()
		if w.Code != status {
			t.Fatalf("%s status %d", path, w.Code)
		}
		for _, private := range []string{"01FE123456789000", "hidden description", "hidden source", "private.invalid", "test-key", "Unlisted app", "unsafe()", "@everyone"} {
			if strings.Contains(body, private) {
				t.Errorf("exposed %s", private)
			}
		}
		return body
	}
	get("/eshop", 404)
	s.SwitchCatalog = NewSwitchCatalog(upstream.URL, "test-key")
	const link = "/eshop?app=878cf648c550bad0e672a4f5"
	body := get("/eshop", 200)
	for _, want := range []string{link, "Audio &amp; Music", "1.0.0.4", "27 apps", "Added new instruments.", "Next →"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(get(link, 200), "Get this app") {
		t.Error("no details")
	}
	get("/eshop?app=missing", 404)
	if !strings.Contains(get("/eshop?q=LiVrE&page=2", 200), "Livre 0") {
		t.Error("missing page 2")
	}
	if !strings.Contains(get("/eshop?q=missing", 200), "No apps match") {
		t.Error("missing empty state")
	}
	if calls.Load() != 1 {
		t.Error("missing cache")
	}
	s.SwitchCatalog.until = time.Time{}
	get("/eshop", 503)
	if calls.Load() != 2 {
		t.Error("followed redirect")
	}
}

func TestShopChanges(t *testing.T) {
	excerpt := shopChanges
	const preamble = "# Changelog\nAll notable changes to this project will be documented in this file.\n## v2.1.0\nAdded:\nbrowse = true\n; sample = false\n// example\n```ini\nignore this example\n```\n"
	if excerpt(preamble+"- **Improved** startup.") != "Improved startup." ||
		excerpt(preamble+"v1.0.0\nOld change.") != "" {
		t.Error("expected only the current release note")
	}
}
