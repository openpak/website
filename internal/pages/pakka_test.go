package pages

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/pakkachat"
)

func TestAdultBirthday(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]bool{
		"2008-11-01": true, "2008-11-02": false, "1990-01-01": true, "2020-01-01": false,
		"": false, "garbage": false, "01/02/1990": false, "2030-01-01": false,
	} {
		if got := AdultBirthday(in, now); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

func TestPakkaBrowserChatRemoved(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	fc.birthdays = map[string]string{"acct-a@x.test": "1990-04-02"}
	adult := login(t, s, "a@x.test", "password-A-1")
	for _, path := range []string{"/account", "/help"} {
		w := authedRequest(s, adult, "GET", path, nil)
		if w.Code != 200 || strings.Contains(strings.ToLower(w.Body.String()), "pakka") {
			t.Errorf("%s returned %d or still offers chat", path, w.Code)
		}
	}
	for _, path := range []string{"/account/pakka", "/account/pakka/api/state", "/account/pakka/api/conversations"} {
		if w := authedRequest(s, adult, "GET", path, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
	if w := authedRequest(s, adult, "POST", "/account/pakka/api/conversations", nil); w.Code != http.StatusNotFound {
		t.Errorf("create conversation returned %d", w.Code)
	}
}

func TestPakkaToolsAreScopedByGrant(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	fc.birthdays = map[string]string{"acct-a@x.test": "1990-04-02", "acct-b@x.test": time.Now().AddDate(-12, 0, 0).Format("2006-01-02")}
	b := pakkachat.New("https://example.invalid", "svc-key", s.PakkaTools())
	call := func(key, grant, name string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/internal/pakka/tool/"+name, nil)
		req.SetPathValue("name", name)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		req.Header.Set("X-Pakka-Grant", grant)
		w := httptest.NewRecorder()
		b.ToolHandler(w, req)
		return w
	}
	ga := b.MintGrant(pakkachat.Principal{AccountID: "acct-a@x.test"})
	gb := b.MintGrant(pakkachat.Principal{AccountID: "acct-b@x.test"})
	if w := call("", ga, "friends"); w.Code != 401 {
		t.Errorf("no key: %d", w.Code)
	}
	if w := call("wrong", ga, "friends"); w.Code != 401 {
		t.Errorf("wrong key: %d", w.Code)
	}
	if w := call("svc-key", "pg_unknown", "friends"); w.Code != 401 {
		t.Errorf("unknown grant: %d", w.Code)
	}
	w := call("svc-key", ga, "consoles")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Switch") {
		t.Errorf("a consoles: %d %s", w.Code, w.Body.String())
	}
	// B's grant never yields A's console, and B is a child so every account read is refused.
	if w := call("svc-key", gb, "consoles"); w.Code != 403 {
		t.Errorf("child consoles: %d %s", w.Code, w.Body.String())
	}
	if w := call("svc-key", gb, "eligibility"); !strings.Contains(w.Body.String(), `"eligible":false`) {
		t.Errorf("child eligibility: %s", w.Body.String())
	}
	if w := call("svc-key", ga, "eligibility"); !strings.Contains(w.Body.String(), `"eligible":true`) {
		t.Errorf("adult eligibility: %s", w.Body.String())
	}
	if w := call("svc-key", ga, "password"); w.Code != 404 {
		t.Errorf("unknown tool: %d", w.Code)
	}
}

func TestPakkaPrivacySectionInEveryLanguage(t *testing.T) {
	s, _, _ := newTestServer(t)
	for _, lang := range i18n.Supported() {
		req := httptest.NewRequest("GET", "/privacy", nil)
		req.AddCookie(&http.Cookie{Name: i18n.CookieName, Value: lang})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		b := w.Body.String()
		if w.Code != 200 || !strings.Contains(b, `id="pakka"`) || !strings.Contains(b, "policies.google.com/terms") || !strings.Contains(b, "policies.google.com/privacy") || strings.Contains(strings.ToLower(b), "antigravity") || strings.Contains(b, "(agy)") || strings.Contains(b, "pakka.priv") || strings.Contains(b, "openpak.org and in the OpenPak app") {
			t.Errorf("%s privacy: %d", lang, w.Code)
		}
	}
}
