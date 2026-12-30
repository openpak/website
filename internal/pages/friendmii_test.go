package pages

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/store"
)

func newTestFriendMii(t *testing.T) *friendmiilink.Service {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := friendmiilink.New(friendmiilink.Config{
		Issuer:        "https://openpak.org",
		ClientID:      "friendmii",
		ClientSecret:  strings.Repeat("c", 32),
		CallbackURL:   "https://friendmii.cc/auth/openpak/callback",
		StartURL:      "https://friendmii.cc/auth/openpak/start",
		SubjectKey:    strings.Repeat("k", 32),
		S2SKeyID:      "k1",
		S2SSecret:     strings.Repeat("s", 32),
		WebhookURL:    "https://friendmii.cc/api/openpak/webhook",
		WebhookKeyID:  "wk1",
		WebhookSecret: strings.Repeat("w", 32),
		SigningKey:    key,
		AllowHTTP:     true,
	})
	if err != nil {
		t.Fatalf("friendmiilink.New: %v", err)
	}
	return svc
}

func TestFriendMiiWebFlowAndOAuth(t *testing.T) {
	s, fc, db := newTestServer(t)
	fc.accounts["a@x.test"] = "password-A-1"
	fc.verified["a@x.test"] = true
	fc.birthdays = map[string]string{"acct-a@x.test": "1990-01-01"}
	s.Core = handleCore{fc}
	a := login(t, s, "a@x.test", "password-A-1")

	// Unconfigured: button hidden, start returns 503, JWKS returns 404.
	if rec := authedRequest(s, a, http.MethodGet, "/account", nil); strings.Contains(rec.Body.String(), "/account/link/friendmii") {
		t.Fatal("FriendMii button shown when unconfigured")
	}
	if rec := authedRequest(s, a, http.MethodPost, "/account/link/friendmii", &url.Values{}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured start: %d", rec.Code)
	}
	if rec := getPath(s, "/oauth/jwks"); rec.Code != http.StatusNotFound {
		t.Fatalf("unconfigured jwks: %d", rec.Code)
	}

	s.FriendMii = newTestFriendMii(t)

	// JWKS serves RS256 public key.
	jwksRec := getPath(s, "/oauth/jwks")
	if jwksRec.Code != http.StatusOK || !strings.Contains(jwksRec.Body.String(), `"alg":"RS256"`) {
		t.Fatalf("unexpected jwks: %d %s", jwksRec.Code, jwksRec.Body.String())
	}

	// Account page shows Connect FriendMii button; POST redirects to FriendMii start handoff.
	acctRec := authedRequest(s, a, http.MethodGet, "/account", nil)
	if !strings.Contains(acctRec.Body.String(), `action="/account/link/friendmii"`) {
		t.Fatal("missing Connect FriendMii form")
	}
	startRec := authedRequest(s, a, http.MethodPost, "/account/link/friendmii", &url.Values{})
	if startRec.Code != http.StatusSeeOther || startRec.Header().Get("Location") != "https://friendmii.cc/auth/openpak/start?from=openpak" {
		t.Fatalf("unexpected start redirect: %d %q", startRec.Code, startRec.Header().Get("Location"))
	}

	// OAuth authorize: signed-out user redirects to /login?next=/oauth/authorize?... and linkNext accepts it.
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {"friendmii"},
		"response_type":         {"code"},
		"redirect_uri":          {"https://friendmii.cc/auth/openpak/callback"},
		"scope":                 {"openid profile friend_codes"},
		"state":                 {"state-value-12345678"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"nonce":                 {"n-123"},
	}
	authURL := "/oauth/authorize?" + q.Encode()
	signedOut := getPath(s, authURL)
	if signedOut.Code != http.StatusSeeOther || !strings.HasPrefix(signedOut.Header().Get("Location"), "/login?next=") {
		t.Fatalf("signed-out authorize: %d %q", signedOut.Code, signedOut.Header().Get("Location"))
	}
	if linkNext(authURL) != authURL {
		t.Fatalf("linkNext dropped /oauth/authorize: %q", linkNext(authURL))
	}

	// Signed-in GET renders consent page; POST approves and mints code; /oauth/token exchanges it.
	consentRec := authedRequest(s, a, http.MethodGet, authURL, nil)
	if consentRec.Code != http.StatusOK || !strings.Contains(consentRec.Body.String(), "@PlayerOne") {
		t.Fatalf("consent GET failed: %d %s", consentRec.Code, consentRec.Body.String())
	}
	body := consentRec.Body.String()
	marker := `name="csrf" value="`
	idx := strings.Index(body, marker)
	csrfVal := body[idx+len(marker):]
	csrfVal = csrfVal[:strings.IndexByte(csrfVal, '"')]

	approveReq := httptest.NewRequest(http.MethodPost, authURL, strings.NewReader(url.Values{"csrf": {csrfVal}, "allow": {"yes"}}.Encode()))
	approveReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range a.Result().Cookies() {
		approveReq.AddCookie(c)
	}
	approveRec := httptest.NewRecorder()
	s.Handler().ServeHTTP(approveRec, approveReq)
	if approveRec.Code != http.StatusSeeOther {
		t.Fatalf("consent POST failed: %d %s", approveRec.Code, approveRec.Body.String())
	}
	loc, _ := url.Parse(approveRec.Header().Get("Location"))
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("missing code in redirect: %s", loc)
	}

	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"https://friendmii.cc/auth/openpak/callback"},
		"code_verifier": {verifier},
	}.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq.SetBasicAuth("friendmii", strings.Repeat("c", 32))
	tokRec := httptest.NewRecorder()
	s.Handler().ServeHTTP(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token exchange failed: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp map[string]any
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokResp)
	if tokResp["access_token"] == "" || tokResp["id_token"] == "" {
		t.Fatalf("unexpected token response: %+v", tokResp)
	}

	// Linked account displays username and Disconnect button; POST revoke removes link & enqueues webhook.
	_ = db.LinkFriendMii(context.Background(), store.FriendMiiLink{
		AccountID:   "acct-a@x.test",
		PairwiseSub: s.FriendMii.PairwiseSub("acct-a@x.test"),
		PartnerSub:  "fm_op_1234567890123456",
		Username:    "tobagin_fm",
	})
	linkedRec := authedRequest(s, a, http.MethodGet, "/account?linked=friendmii", nil)
	if !strings.Contains(linkedRec.Body.String(), "tobagin_fm") || !strings.Contains(linkedRec.Body.String(), "FriendMii connected.") {
		t.Fatalf("expected linked FriendMii UI, got missing markers")
	}

	revRec := authedRequest(s, a, http.MethodPost, "/account/link/friendmii/revoke", &url.Values{})
	if revRec.Code != http.StatusSeeOther || !strings.Contains(revRec.Header().Get("Location"), "fm=unlinked") {
		t.Fatalf("revoke failed: %d %q", revRec.Code, revRec.Header().Get("Location"))
	}
	if _, err := db.FriendMiiLinkByAccount(context.Background(), "acct-a@x.test"); err != store.ErrNotFound {
		t.Fatalf("expected link removed after revoke")
	}
	due, _ := db.DuePartnerWebhooks(context.Background(), friendmiilink.PartnerName, time.Now().Add(time.Minute), 10)
	if len(due) != 1 || !strings.Contains(string(due[0].Payload), `"event":"link.revoked"`) {
		t.Fatalf("expected link.revoked webhook in outbox, got %+v", due)
	}

	// /account/friends?add=tobagin redirects to /account?add=tobagin#add-friend and prefills the input.
	addRec := authedRequest(s, a, http.MethodGet, "/account/friends?add=tobagin", nil)
	if addRec.Code != http.StatusSeeOther || addRec.Header().Get("Location") != "/account?add=tobagin#add-friend" {
		t.Fatalf("unexpected friends add redirect: %d %q", addRec.Code, addRec.Header().Get("Location"))
	}
	prefillRec := authedRequest(s, a, http.MethodGet, "/account?add=tobagin", nil)
	if !strings.Contains(prefillRec.Body.String(), `value="tobagin"`) {
		t.Fatalf("expected prefilled add-friend handle in account page")
	}
	if linkNext("/account/friends?add=tobagin") != "/account/friends?add=tobagin" {
		t.Fatalf("linkNext dropped /account/friends?add=tobagin")
	}
}
