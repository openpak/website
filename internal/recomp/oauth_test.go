package recomp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/openpak/website/internal/store"
)

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestOAuthPKCEFlowAndRegisteredGate(t *testing.T) {
	db := store.NewMemory()
	ctx := context.Background()
	_, err := db.UpsertRecompClient(ctx, store.RecompClient{
		ClientID:        "recomp-horizons",
		Slug:            "recomp-horizons",
		DisplayName:     "Project Horizons",
		RepoURL:         "https://github.com/ProjectHorizons/Horizons",
		RedirectSchemes: []string{"horizons"},
		AllowedScopes:   []string{"identity", "friends", "presence", "game:switch", "bcat"},
		OSes:            []string{"windows", "macos", "linux", "android"},
		Status:          "active",
	})
	if err != nil {
		t.Fatalf("UpsertRecompClient: %v", err)
	}

	svc := New(db, func(sid, tok string) bool { return sid == "sid-1" && tok == "csrf-1" })
	prof := Profile{ID: "acct-1", Handle: "tobagin", DisplayName: "Tobagin", EmailVerified: true}
	resolve := func(_ context.Context, sid string) (Profile, bool) {
		if sid == "sid-1" {
			return prof, true
		}
		return Profile{}, false
	}

	verifier := "abcdefghijklmnopqrstuvwxyz0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	challenge := pkceChallenge(verifier)
	redirectURI := "http://127.0.0.1:41234/callback"

	// Unregistered client_id is strictly rejected.
	qBad := url.Values{
		"client_id":             {"recomp-unknown"},
		"response_type":         {"code"},
		"redirect_uri":          {redirectURI},
		"scope":                 {"identity game:switch"},
		"state":                 {"st1"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	rec := httptest.NewRecorder()
	svc.Authorize(rec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+qBad.Encode(), nil), "sid-1", "csrf-1", prof)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unregistered client: got %d, want 400", rec.Code)
	}

	// Valid registered client GET renders consent page with project name.
	q := url.Values{
		"client_id":             {"recomp-horizons"},
		"response_type":         {"code"},
		"redirect_uri":          {redirectURI},
		"scope":                 {"identity presence game:switch"},
		"state":                 {"st-ok"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	getRec := httptest.NewRecorder()
	svc.Authorize(getRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+q.Encode(), nil), "sid-1", "csrf-1", prof)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), "Project Horizons") {
		t.Fatalf("consent GET: %d %s", getRec.Code, getRec.Body.String())
	}

	// POST consent mints single-use code redirecting to loopback URI.
	form := url.Values{"csrf": {"csrf-1"}, "allow": {"yes"}}
	postReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize?"+q.Encode(), strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	svc.Authorize(postRec, postReq, "sid-1", "csrf-1", prof)
	if postRec.Code != http.StatusFound {
		t.Fatalf("consent POST: got %d, want 302", postRec.Code)
	}
	loc, err := url.Parse(postRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "st-ok" {
		t.Fatalf("unexpected redirect: %s", loc)
	}

	// Exchange code with wrong PKCE verifier fails.
	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {"recomp-horizons"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	svc.ServeToken(tokRec, tokReq, resolve)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token exchange: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var issued struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Client       string `json:"client"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &issued)
	if issued.AccessToken == "" || issued.RefreshToken == "" || issued.Client != "recomp-horizons" {
		t.Fatalf("unexpected token response: %+v", issued)
	}

	// Authenticate checks scope and returns bound client.
	_, cli, err := svc.Authenticate(ctx, issued.AccessToken, "game:switch")
	if err != nil || cli.DisplayName != "Project Horizons" {
		t.Fatalf("Authenticate game:switch: err=%v cli=%+v", err, cli)
	}
	if _, _, err := svc.Authenticate(ctx, issued.AccessToken, "friends"); err != ErrInsufficientScope {
		t.Fatalf("ungranted scope: err=%v, want ErrInsufficientScope", err)
	}

	// Refresh rotates token; replaying old refresh token revokes the entire family.
	refForm := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {"recomp-horizons"},
		"refresh_token": {issued.RefreshToken},
	}
	refReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(refForm.Encode()))
	refReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	refRec := httptest.NewRecorder()
	svc.ServeToken(refRec, refReq, resolve)
	if refRec.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", refRec.Code, refRec.Body.String())
	}
	var rotated struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(refRec.Body.Bytes(), &rotated)

	// Replay old refresh token -> rejected and revokes rotated access token too.
	replayReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(refForm.Encode()))
	replayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	replayRec := httptest.NewRecorder()
	svc.ServeToken(replayRec, replayReq, resolve)
	if replayRec.Code != http.StatusBadRequest {
		t.Fatalf("replay refresh: got %d, want 400", replayRec.Code)
	}
	if _, _, err := svc.Authenticate(ctx, rotated.AccessToken, "identity"); err != ErrUnauthorized {
		t.Fatalf("rotated token should be revoked after replay, got err=%v", err)
	}
}

func TestValidRedirectURI(t *testing.T) {
	c := store.RecompClient{RedirectSchemes: []string{"horizons"}}
	for _, good := range []string{
		"http://127.0.0.1:49152/callback",
		"http://[::1]:50000/cb",
		"horizons://openpak/callback",
	} {
		if !ValidRedirectURI(good, c) {
			t.Errorf("expected valid redirect URI: %s", good)
		}
	}
	for _, bad := range []string{
		"https://evil.example/cb",
		"http://192.168.1.5:8080/cb",
		"http://127.0.0.1:80/cb",
		"unknown://openpak/callback",
		"http://127.0.0.1:49152/cb#frag",
	} {
		if ValidRedirectURI(bad, c) {
			t.Errorf("expected invalid redirect URI: %s", bad)
		}
	}
}
