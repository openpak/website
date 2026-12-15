package pages

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLoginIdentifierForm(t *testing.T) {
	s, _, _ := newTestServer(t)
	body := get(t, s, "/login").Body.String()
	for _, want := range []string{
		"Email address or OpenPak handle",
		`name="email" type="text"`,
		`autocomplete="username"`,
		`autocomplete="current-password"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sign-in form missing %q", want)
		}
	}
}

// The website forwards identifiers to the account service, which resolves
// handles. Exercise both legacy email and handle inputs with the same form.
func TestLoginIdentifierOIDCReturn(t *testing.T) {
	const next = "/account/oidc/authorize?response_type=code&client_id=fluxer&scope=openid+profile&state=state-1&nonce=nonce-1" +
		"&redirect_uri=https%3A%2F%2Fchat.example.org%2Fauth%2Fsso%2Fcallback" +
		"&code_challenge_method=S256&code_challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	hidden := `name="next" value="` + next + `"`
	for _, tc := range []struct {
		identifier string
		twoFactor  bool
	}{{"player@example.org", false}, {"PlayerOne", false}, {"@PlayerOne", true}} {
		t.Run(tc.identifier, func(t *testing.T) {
			s, fc, _ := newTestServer(t)
			id := strings.ToLower(tc.identifier)
			fc.accounts[id] = "password-A-1"
			fc.verified[id] = true
			fc.twoFactor[id] = tc.twoFactor
			form := get(t, s, "/login?next="+url.QueryEscape(next))
			if !strings.Contains(html.UnescapeString(form.Body.String()), hidden) {
				t.Fatal("login form lost authorization parameters")
			}
			rec := loginNext(s, tc.identifier, "password-A-1", next)
			if tc.twoFactor {
				for _, code := range []string{"000000", fakeTOTP} {
					if len(rec.Result().Cookies()) != 0 || !strings.Contains(html.UnescapeString(rec.Body.String()), hidden) || !strings.Contains(rec.Body.String(), `name="challenge" value="ch-`+id+`"`) {
						t.Fatal("2FA challenge lost authorization parameters or issued a session early")
					}
					rec = httptest.NewRecorder()
					s.Handler().ServeHTTP(rec, post("/login/2fa", url.Values{"challenge": {"ch-" + id}, "code": {code}, "next": {next}}))
					if code != fakeTOTP && rec.Code != http.StatusUnauthorized {
						t.Fatalf("incorrect code returned %d", rec.Code)
					}
				}
			}
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != next {
				t.Fatalf("authorization return = %d %q", rec.Code, rec.Header().Get("Location"))
			}
		})
	}
}
