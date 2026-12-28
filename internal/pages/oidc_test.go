package pages

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/sso"
)

type handleCore struct{ *fakeCore }

func (h handleCore) Whoami(ctx context.Context, sid string) (core.Account, error) {
	a, err := h.fakeCore.Whoami(ctx, sid)
	a.Handle = "PlayerOne"
	return a, err
}

func TestOIDCSessionAndEligibility(t *testing.T) {
	t.Run("password", func(t *testing.T) { checkOIDCSession(t, false) })
	t.Run("recovery", func(t *testing.T) { checkOIDCSession(t, true) })
}

func checkOIDCSession(t *testing.T, withRecovery bool) {
	s, fc, _ := newTestServer(t)
	if got := getPath(s, "/.well-known/openid-configuration"); got.Code == 200 {
		t.Fatal("provider enabled by default")
	}
	email, _ := seedTwoAccounts(fc)
	s.Core = handleCore{fc}
	id := "acct-" + email
	fc.birthdays = make(map[string]string)
	fc.birthdays[id] = "1994-01-01"
	enabled := true
	s.CommunityMember = func(account string) bool { return enabled && account == id }
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "provider.pem")
	if err = os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	const cb = "https://chat.example.org/auth/sso/callback"
	secret := strings.Repeat("a", 43)
	s.OIDC, err = sso.NewProvider("https://openpak.org", cb, secret, strings.Repeat("b", 43), path)
	if err != nil {
		t.Fatal(err)
	}
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {"fluxer"}, "state": {"bound-state"}, "response_type": {"code"}, "scope": {"openid profile"}, "nonce": {"unique-nonce"}, "redirect_uri": {cb}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	target := "/account/oidc/authorize?" + q.Encode()
	if got := getPath(s, target); got.Code != 303 || got.Header().Get("Location") != "/login?next="+url.QueryEscape(target) {
		t.Fatalf("login redirect %d", got.Code)
	}
	var rec *httptest.ResponseRecorder
	if withRecovery {
		fc.twoFactor[email] = true
		rec = restartCommunityLogin(t, s, email, target)
	} else {
		rec = login(t, s, email, "password-A-1")
	}
	getConsent := func() *httptest.ResponseRecorder { return authedRequest(s, rec, "GET", target, nil) }
	enabled = false
	if got := getConsent(); got.Code != 403 {
		t.Fatalf("not enrolled: %d", got.Code)
	}
	enabled = true
	fc.birthdays[id] = ""
	if got := getConsent(); got.Code != 403 {
		t.Fatalf("unknown age: %d", got.Code)
	}
	fc.birthdays[id] = "1994-01-01"
	approve := func() string {
		got := getConsent()
		proof := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(got.Body.String())
		if got.Code != 200 || len(proof) != 2 || !strings.Contains(got.Body.String(), "@PlayerOne") {
			t.Fatalf("consent page status %d", got.Code)
		}
		req := post(target, url.Values{"csrf": {proof[1]}, "allow": {"yes"}})
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		u, _ := url.Parse(w.Header().Get("Location"))
		if w.Code != 303 || u == nil || u.Query().Get("code") == "" {
			t.Fatalf("approval status %d", w.Code)
		}
		return u.Query().Get("code")
	}
	exchangeCode := func(code string, want int) {
		req := post("/oidc/token", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {cb}})
		req.SetBasicAuth("fluxer", secret)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("token status %d, want %d", w.Code, want)
		}
	}
	exchangeCode(approve(), http.StatusOK)
	code := approve()
	enabled = false
	exchangeCode(code, http.StatusBadRequest)
	enabled = true
	code = approve()
	clear(fc.sessions)
	exchangeCode(code, http.StatusBadRequest)
}

func restartCommunityLogin(t *testing.T, s *Server, email, target string) *httptest.ResponseRecorder {
	// A stale challenge must not grant access. Restart through the actual
	// link and retain the original authorization parameters through recovery.
	t.Helper()
	start := loginNext(s, email, "password-A-1", target)
	if start.Code != 200 || len(start.Result().Cookies()) != 0 {
		t.Fatal("password alone must not establish a session")
	}
	complete := func(challenge string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, post("/login/2fa", url.Values{"challenge": {challenge}, "code": {fakeRecovery}, "next": {target}}))
		return rec
	}
	stale := complete("expired")
	if stale.Code != 401 || len(stale.Result().Cookies()) != 0 || getPath(s, target).Code != 303 {
		t.Fatal("stale challenge must leave consent protected")
	}
	restart := regexp.MustCompile(`href="(/login[^"]*)">Start again</a>`)
	for _, step := range []*httptest.ResponseRecorder{start, stale} {
		link := restart.FindStringSubmatch(step.Body.String())
		if len(link) != 2 {
			t.Fatal("missing restart link")
		}
		u, err := url.Parse(html.UnescapeString(link[1]))
		if err != nil || u.Path != "/login" || len(u.Query()) != 1 || u.Query().Get("next") != target {
			t.Fatal("restart lost authorization parameters or included challenge data")
		}
		form := getPath(s, u.RequestURI())
		if form.Code != 200 || !strings.Contains(html.UnescapeString(form.Body.String()), `name="next" value="`+target+`"`) {
			t.Fatal("restart lost the Community destination")
		}
	}
	fresh := loginNext(s, email, "password-A-1", target)
	proof := regexp.MustCompile(`name="challenge" value="([^"]+)"`).FindStringSubmatch(fresh.Body.String())
	if len(proof) != 2 {
		t.Fatal("missing new challenge")
	}
	rec := complete(proof[1])
	if rec.Code != 303 || rec.Header().Get("Location") != target {
		t.Fatal("recovery lost consent destination")
	}
	return rec
}
