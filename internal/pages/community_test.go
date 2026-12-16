package pages

import (
	"context"
	"fmt"
	"github.com/openpak/website/internal/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
)

func TestCommunitySession(t *testing.T) {
	s, fc, _ := newTestServer(t)
	email, _ := seedTwoAccounts(fc)
	a := login(t, s, email, "password-A-1")
	const path = "/account/community"
	rec := authedRequest(s, a, http.MethodGet, path, nil)
	if rec.Code != 403 {
		t.Fatal("unconfigured Community accessible", rec.Code)
	}
	s.Chat = chat.New("http://unused", "secret")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	rec = authedRequest(s, a, http.MethodGet, path, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `id="attachment"`) || strings.Contains(rec.Body.String(), "Pakka · Official") || strings.Contains(rec.Body.String(), `id="ask"`) {
		t.Fatalf("community page status %d: %s", rec.Code, rec.Body.String())
	}
	var principal string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/accounts/"+principal+"/community" {
			t.Errorf("principal mismatch")
		}
		w.Write([]byte(`{"channel":"updates"}`))
	}))
	defer backend.Close()
	s.Chat = chat.New(backend.URL, "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { principal = id; return true }
	rec = authedRequest(s, a, http.MethodPost, path, &url.Values{"command": {`{"action":"list"}`}})
	if rec.Code != 200 || principal == "" || !strings.Contains(rec.Body.String(), "updates") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

func TestCommunityRequiresCompletedChallenge(t *testing.T) {
	s, fc, _ := newTestServer(t)
	email, _ := seedTwoAccounts(fc)
	fc.twoFactor[email] = true
	const next = "/account/community?verse=123"
	rec := loginNext(s, email, "password-A-1", next)
	if len(rec.Result().Cookies()) != 0 || !strings.Contains(rec.Body.String(), `name="next" value="/account/community?verse=123"`) {
		t.Fatal("missing challenge")
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", next, nil))
	if rec.Code != 303 || rec.Header().Get("Location") != "/login?next=%2Faccount%2Fcommunity%3Fverse%3D123" {
		t.Fatal("unauthenticated community", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, post("/login/2fa", url.Values{"challenge": {"ch-" + email}, "code": {fakeTOTP}, "next": {next}}))
	if rec.Code != 303 || rec.Header().Get("Location") != next {
		t.Fatal("lost destination")
	}
	if linkNext("//other.example/account/community") != "" {
		t.Fatal("external return accepted")
	}
}

func TestCommunityVotes(t *testing.T) {
	s, fc, _ := newTestServer(t)
	email, other := seedTwoAccounts(fc)
	a := login(t, s, email, "password-A-1")
	game, e := s.DB.CreateRequest(t.Context(), store.Request{Kind: "title", Console: "Switch", Status: "live", Name: "Race"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	s.Chat = chat.New("http://unused", "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	vote := func(raw string, code int) {
		t.Helper()
		rec := authedRequest(s, a, "POST", "/account/community/results", &url.Values{"result": {raw}})
		if rec.Code != code {
			t.Fatalf("%d: %s", rec.Code, rec.Body.String())
		}
	}
	raw := fmt.Sprintf(`{"game":%d,"client":"Switch","os":"hardware","works":true}`, game.ID)
	vote(raw, 200)
	if text, ok := s.FluxerGameReport(t.Context(), "acct-"+email, fmt.Sprintf("!result %d switch failed", game.ID)); !ok || !strings.Contains(text, "👍 0  ·  👎 1") {
		t.Fatal(text)
	}
	vote(raw, 200)
	if text, ok := s.FluxerGameReport(t.Context(), "acct-"+email, fmt.Sprintf("!game %d", game.ID)); !ok || !strings.Contains(text, "👍 1  ·  👎 0") {
		t.Fatal(text)
	}
	vote(strings.Replace(raw, "true", "false", 1), 200)
	vote(strings.Replace(raw, "Switch", "PS3", 1), 400)
	vote(`{"account":"someone-else"}`, 400)
	counts, e := s.DB.ListCompat(t.Context())
	if e != nil || len(counts) != 1 || counts[0].Works != 0 || counts[0].Broken != 1 {
		t.Fatal(counts, e)
	}
	a = login(t, s, other, "password-B-1")
	vote(raw, 200)
	counts, e = s.DB.ListCompat(t.Context())
	if e != nil || len(counts) != 1 || counts[0].Works != 1 || counts[0].Broken != 1 {
		t.Fatal(counts, e)
	}
	vote(fmt.Sprintf(`{"game":%d,"client":"Harbor","os":"Linux","works":true}`, game.ID), 200)
	counts, e = s.DB.ListCompat(t.Context())
	if e != nil || len(counts) != 2 {
		t.Fatal(counts, e)
	}
	s.Chat.CommunityEligible = func(context.Context, string) bool { return false }
	vote(raw, 403)
	if linkNext("/account/community?verse=123&other=abc") != "/account/community?verse=123" {
		t.Fatal("lost game")
	}
}

func TestCommunityBrowser(t *testing.T) {
	if os.Getenv("COMMUNITY_BROWSER_TEST") != "1" {
		t.Skip("requires Playwright and Chromium")
	}
	dir := t.TempDir()
	t.Setenv("COMMUNITY_NEWS_DIR", dir)
	if err := os.WriteFile(dir+"/news.json", []byte(`{"rules":{"title":"Community rules","body":"Respect other players."}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, fc, _ := newTestServer(t)
	email, _ := seedTwoAccounts(fc)
	a := login(t, s, email, "password-A-1")
	if _, err := s.DB.CreateRequest(t.Context(), store.Request{Kind: "title", Console: "Switch", Status: "live", Name: "Mario Kart 8 Deluxe"}, "admin"); err != nil {
		t.Fatal(err)
	}
	s.Chat = chat.New("http://unused", "secret")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	rec := authedRequest(s, a, "GET", "/account/community", nil)
	cmd := exec.CommandContext(t.Context(), "node", "scripts/community-test.cjs")
	cmd.Dir = "../.."
	cmd.Stdin = rec.Body
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestCommunityApprovalAfterTwoFactor(t *testing.T) {
	s, fc, _ := newTestServer(t)
	email, _ := seedTwoAccounts(fc)
	fc.twoFactor[email] = true
	const next = "/account/community/connect"
	challenge := loginNext(s, email, "password-A-1", next)
	if len(challenge.Result().Cookies()) != 0 || !strings.Contains(challenge.Body.String(), `name="next" value="/account/community/connect"`) {
		t.Fatal("missing challenge")
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, post("/login/2fa", url.Values{"challenge": {"ch-" + email}, "code": {fakeTOTP}, "next": {next}}))
	if rec.Code != 303 || rec.Header().Get("Location") != next {
		t.Fatal("lost approval destination")
	}
	if linkNext(next+"?code=not-accepted") != next {
		t.Fatal("code prefill accepted")
	}
}
