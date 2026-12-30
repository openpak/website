package api

import (
	"bytes"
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

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/store"
)

type friendMiiIdentity struct {
	*fakeCore
	handles map[string]string
	names   map[string]string
}

func (f friendMiiIdentity) GetAccount(ctx context.Context, id string) (core.Account, error) {
	a, err := f.fakeCore.GetAccount(ctx, id)
	if err != nil {
		return a, err
	}
	a.Handle = f.handles[id]
	if n := f.names[id]; n != "" {
		a.DisplayName = n
	}
	return a, nil
}

func newTestFriendMiiService(t *testing.T, now time.Time) (*friendmiilink.Service, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s2sSecret := strings.Repeat("s", 32)
	svc, err := friendmiilink.New(friendmiilink.Config{
		Issuer:        "https://openpak.org",
		ClientID:      "friendmii",
		ClientSecret:  strings.Repeat("c", 32),
		CallbackURL:   "https://friendmii.cc/auth/openpak/callback",
		StartURL:      "https://friendmii.cc/auth/openpak/start",
		SubjectKey:    strings.Repeat("k", 32),
		S2SKeyID:      "k1",
		S2SSecret:     s2sSecret,
		WebhookURL:    "https://friendmii.cc/api/openpak/webhook",
		WebhookKeyID:  "wk1",
		WebhookSecret: strings.Repeat("w", 32),
		SigningKey:    key,
		AllowHTTP:     true,
		Now:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("friendmiilink.New: %v", err)
	}
	return svc, s2sSecret
}

func mintPartnerAccessToken(t *testing.T, svc *friendmiilink.Service, acctID, handle string, shareAvatar bool) string {
	t.Helper()
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	q := url.Values{
		"client_id":             {"friendmii"},
		"response_type":         {"code"},
		"redirect_uri":          {"https://friendmii.cc/auth/openpak/callback"},
		"scope":                 {"openid profile friend_codes"},
		"state":                 {"state-value-12345678"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	getRec := httptest.NewRecorder()
	svc.Authorize(getRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+q.Encode(), nil), "sid-1", "csrf-1", friendmiilink.Profile{ID: acctID, Handle: handle})
	body := getRec.Body.String()
	marker := `name="csrf" value="`
	idx := strings.Index(body, marker)
	csrfVal := body[idx+len(marker):]
	csrfVal = csrfVal[:strings.IndexByte(csrfVal, '"')]

	form := url.Values{"csrf": {csrfVal}, "allow": {"yes"}}
	if shareAvatar {
		form.Set("avatar", "yes")
	}
	postReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize?"+q.Encode(), strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	svc.Authorize(postRec, postReq, "sid-1", "csrf-1", friendmiilink.Profile{ID: acctID, Handle: handle})
	loc, _ := url.Parse(postRec.Header().Get("Location"))
	code := loc.Query().Get("code")

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"https://friendmii.cc/auth/openpak/callback"},
		"code_verifier": {verifier},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq.SetBasicAuth("friendmii", strings.Repeat("c", 32))
	tokRec := httptest.NewRecorder()
	svc.ServeToken(tokRec, tokReq, func(context.Context, string) (friendmiilink.Profile, bool) {
		return friendmiilink.Profile{ID: acctID, Handle: handle}, true
	})
	var resp struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &resp)
	if resp.AccessToken == "" {
		t.Fatalf("failed to mint token: %d %s", tokRec.Code, tokRec.Body.String())
	}
	return resp.AccessToken
}

func doPartnerReq(t *testing.T, s *Server, now time.Time, secret, method, path, bearer, ifNoneMatch string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if payload != nil {
		raw, _ = json.Marshal(payload)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	ts, sig := friendmiilink.Sign(secret, now, method, req.URL.Path, raw)
	req.Header.Set(friendmiilink.HeaderKeyID, "k1")
	req.Header.Set(friendmiilink.HeaderTimestamp, ts)
	req.Header.Set(friendmiilink.HeaderSignature, sig)
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

type friendMiiLinks struct {
	*fakeCore
	byNS map[string]map[string]core.Link
}

func (l friendMiiLinks) ActiveLinkByAccount(ctx context.Context, ns, accountID string) (core.Link, error) {
	if m, ok := l.byNS[ns]; ok {
		if link, ok := m[accountID]; ok {
			return link, nil
		}
	}
	return l.fakeCore.ActiveLinkByAccount(ctx, ns, accountID)
}

func TestFriendMiiPartnerLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	s, fc, db := newTestAPI(t)
	fc.profile[1] = "1990-01-01"
	fc.verified["a@x.test"] = true
	fc.verified["b@x.test"] = true
	s.Links = friendMiiLinks{
		fakeCore: fc,
		byNS: map[string]map[string]core.Link{
			"switch": {"acct-a@x.test": {Namespace: "switch", SubjectID: "0000000000000001", PublicCode: "SW-1234-5678-9012"}},
			"3ds":    {"acct-a@x.test": {Namespace: "3ds", SubjectID: "1800000123", PublicCode: "1111-2222-3333"}},
			"wiiu":   {"acct-a@x.test": {Namespace: "wiiu", SubjectID: "1800000123", PublicCode: "tobagin"}},
		},
	}
	s.Identity = friendMiiIdentity{
		fakeCore: fc,
		handles:  map[string]string{"acct-a@x.test": "tobagin", "acct-b@x.test": "second"},
		names:    map[string]string{"acct-a@x.test": "Tobagin", "acct-b@x.test": "Second"},
	}
	svc, secret := newTestFriendMiiService(t, now)
	s.FriendMii = svc

	// Bad HMAC rejected with 401.
	badRec := doPartnerReq(t, s, now, strings.Repeat("z", 32), http.MethodPut, "/api/partner/v1/link", "tok", "", map[string]string{
		"partner_sub": "fm_op_aaaaaaaaaaaaaaaa",
		"username":    "tobagin_fm",
	})
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad HMAC, got %d", badRec.Code)
	}

	// Commit link with avatar opt-in.
	tokA := mintPartnerAccessToken(t, svc, "acct-a@x.test", "tobagin", true)
	rec := doPartnerReq(t, s, now, secret, http.MethodPut, "/api/partner/v1/link", tokA, "", map[string]string{
		"partner_sub": "fm_op_aaaaaaaaaaaaaaaa",
		"username":    "tobagin_fm",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /link failed: %d %s", rec.Code, rec.Body.String())
	}
	var prof partnerProfileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &prof); err != nil {
		t.Fatal(err)
	}
	wantSub := svc.PairwiseSub("acct-a@x.test")
	if prof.Sub != wantSub || prof.Handle != "tobagin" || prof.DisplayName != "Tobagin" {
		t.Fatalf("unexpected profile: %+v", prof)
	}
	if prof.Codes["switch"] != "SW-1234-5678-9012" || prof.Codes["3ds"] != "1111-2222-3333" || prof.Codes["wiiu"] != "tobagin" {
		t.Fatalf("unexpected codes: %+v", prof.Codes)
	}
	if !strings.Contains(prof.AvatarURL, "/media/avatars/acct-a@x.test/512") {
		t.Fatalf("expected avatar_url when opted in, got %q", prof.AvatarURL)
	}
	if prof.AddFriendURL != "https://openpak.org/account/friends?add=tobagin" {
		t.Fatalf("unexpected add_friend_url: %q", prof.AddFriendURL)
	}

	// GET profile returns ETag and 304 on If-None-Match.
	getRec := doPartnerReq(t, s, now, secret, http.MethodGet, "/api/partner/v1/links/"+wantSub+"/profile", "", "", nil)
	if getRec.Code != http.StatusOK || getRec.Header().Get("ETag") == "" {
		t.Fatalf("GET profile failed: %d etag=%q", getRec.Code, getRec.Header().Get("ETag"))
	}
	etag := getRec.Header().Get("ETag")
	notModRec := doPartnerReq(t, s, now, secret, http.MethodGet, "/api/partner/v1/links/"+wantSub+"/profile", "", etag, nil)
	if notModRec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", notModRec.Code)
	}

	// 409 Conflict (owner: partner) when account B tries to claim account A's partner_sub.
	tokB := mintPartnerAccessToken(t, svc, "acct-b@x.test", "second", false)
	confPartner := doPartnerReq(t, s, now, secret, http.MethodPut, "/api/partner/v1/link", tokB, "", map[string]string{
		"partner_sub": "fm_op_aaaaaaaaaaaaaaaa",
		"username":    "stolen",
	})
	if confPartner.Code != http.StatusConflict || !strings.Contains(confPartner.Body.String(), `"owner":"partner"`) {
		t.Fatalf("expected 409 partner conflict, got %d %s", confPartner.Code, confPartner.Body.String())
	}

	// 409 Conflict (owner: openpak) when account A tries to claim a second partner_sub.
	tokA2 := mintPartnerAccessToken(t, svc, "acct-a@x.test", "tobagin", false)
	confOpenPak := doPartnerReq(t, s, now, secret, http.MethodPut, "/api/partner/v1/link", tokA2, "", map[string]string{
		"partner_sub": "fm_op_bbbbbbbbbbbbbbbb",
		"username":    "other_fm",
	})
	if confOpenPak.Code != http.StatusConflict || !strings.Contains(confOpenPak.Body.String(), `"owner":"openpak"`) {
		t.Fatalf("expected 409 openpak conflict, got %d %s", confOpenPak.Code, confOpenPak.Body.String())
	}

	// PATCH updates FriendMii username; mismatch returns 409.
	patchBad := doPartnerReq(t, s, now, secret, http.MethodPatch, "/api/partner/v1/links/"+wantSub, "", "", map[string]string{
		"partner_sub": "fm_op_wrongwrongwrong1",
		"username":    "renamed",
	})
	if patchBad.Code != http.StatusConflict {
		t.Fatalf("expected 409 on patch mismatch, got %d", patchBad.Code)
	}
	patchOK := doPartnerReq(t, s, now, secret, http.MethodPatch, "/api/partner/v1/links/"+wantSub, "", "", map[string]string{
		"partner_sub": "fm_op_aaaaaaaaaaaaaaaa",
		"username":    "tobagin_renamed",
	})
	if patchOK.Code != http.StatusNoContent {
		t.Fatalf("PATCH failed: %d %s", patchOK.Code, patchOK.Body.String())
	}
	stored, _ := db.FriendMiiLinkByAccount(context.Background(), "acct-a@x.test")
	if stored.Username != "tobagin_renamed" {
		t.Fatalf("expected renamed username, got %q", stored.Username)
	}

	// Ban event revokes link and enqueues webhook; GET profile returns 410 Gone.
	fc.status = map[string]string{"acct-a@x.test": "banned"}
	s.revokeFriendMiiOnEvents(context.Background(), []core.Event{{Type: "account_banned", AccountID: "acct-a@x.test"}})
	if _, err := db.FriendMiiLinkByAccount(context.Background(), "acct-a@x.test"); err != store.ErrNotFound {
		t.Fatalf("expected link removed after ban event, got err=%v", err)
	}
	due, _ := db.DuePartnerWebhooks(context.Background(), friendmiilink.PartnerName, now.Add(time.Minute), 10)
	if len(due) != 1 || !strings.Contains(string(due[0].Payload), `"reason":"account_banned"`) {
		t.Fatalf("expected account_banned webhook in outbox, got %+v", due)
	}
	goneRec := doPartnerReq(t, s, now, secret, http.MethodGet, "/api/partner/v1/links/"+wantSub+"/profile", "", "", nil)
	if goneRec.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone after revoke, got %d", goneRec.Code)
	}

	// Re-link account B (without avatar) then DELETE from FriendMii side with reason account_banned.
	tokB2 := mintPartnerAccessToken(t, svc, "acct-b@x.test", "second", false)
	recB := doPartnerReq(t, s, now, secret, http.MethodPut, "/api/partner/v1/link", tokB2, "", map[string]string{
		"partner_sub": "fm_op_bbbbbbbbbbbbbbbb",
		"username":    "second_fm",
	})
	if recB.Code != http.StatusOK || strings.Contains(recB.Body.String(), `"avatar_url"`) {
		t.Fatalf("expected 200 without avatar_url, got %d %s", recB.Code, recB.Body.String())
	}
	subB := svc.PairwiseSub("acct-b@x.test")
	delRec := doPartnerReq(t, s, now, secret, http.MethodDelete, "/api/partner/v1/links/"+subB, "", "", map[string]string{
		"partner_sub": "fm_op_bbbbbbbbbbbbbbbb",
		"reason":      "account_banned",
	})
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE failed: %d %s", delRec.Code, delRec.Body.String())
	}
	if _, err := db.FriendMiiLinkByAccount(context.Background(), "acct-b@x.test"); err != store.ErrNotFound {
		t.Fatalf("expected account B unlinked, got err=%v", err)
	}
}

func TestMobileFriendMiiRoutes(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	s, fc, db := newTestAPI(t)
	fc.accounts["a@x.test"] = "password-A-1"
	tokRec := do(t, s, http.MethodPost, "/api/v1/token", "", map[string]string{"email": "a@x.test", "password": "password-A-1"})
	var tokResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokResp)
	tok := tokResp.Token
	if tok == "" {
		t.Fatalf("mint token failed: %d %s", tokRec.Code, tokRec.Body.String())
	}

	// Unconfigured returns configured:false.
	rec := do(t, s, http.MethodGet, "/api/v1/me/friendmii", tok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("unconfigured GET /me/friendmii: %d %s", rec.Code, rec.Body.String())
	}

	svc, _ := newTestFriendMiiService(t, now)
	s.FriendMii = svc
	_ = db.LinkFriendMii(context.Background(), store.FriendMiiLink{
		AccountID:   "acct-a@x.test",
		PairwiseSub: svc.PairwiseSub("acct-a@x.test"),
		PartnerSub:  "fm_op_cccccccccccccccc",
		Username:    "tobagin_fm",
	})
	rec = do(t, s, http.MethodGet, "/api/v1/me/friendmii", tok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"linked":true`) || !strings.Contains(rec.Body.String(), `"username":"tobagin_fm"`) {
		t.Fatalf("linked GET /me/friendmii: %d %s", rec.Code, rec.Body.String())
	}

	del := do(t, s, http.MethodDelete, "/api/v1/me/friendmii", tok, nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("DELETE /me/friendmii: %d", del.Code)
	}
	if _, err := db.FriendMiiLinkByAccount(context.Background(), "acct-a@x.test"); err != store.ErrNotFound {
		t.Fatalf("expected unlinked after DELETE /me/friendmii")
	}
	due, _ := db.DuePartnerWebhooks(context.Background(), friendmiilink.PartnerName, now.Add(time.Minute), 10)
	if len(due) != 1 || !strings.Contains(string(due[0].Payload), `"reason":"user_unlinked"`) {
		t.Fatalf("expected user_unlinked webhook, got %+v", due)
	}
}
