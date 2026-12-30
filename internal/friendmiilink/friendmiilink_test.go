package friendmiilink

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/store"
)

func testService(t *testing.T, webhookURL string, nowFn func() time.Time) (*Service, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(Config{
		Issuer:        "https://openpak.org",
		ClientID:      "friendmii",
		ClientSecret:  strings.Repeat("c", 32),
		CallbackURL:   "https://friendmii.cc/auth/openpak/callback",
		StartURL:      "https://friendmii.cc/auth/openpak/start",
		SubjectKey:    strings.Repeat("s", 32),
		S2SKeyID:      "k2",
		S2SSecret:     strings.Repeat("a", 32),
		S2SPrevKeyID:  "k1",
		S2SPrevSecret: strings.Repeat("b", 32),
		WebhookURL:    webhookURL,
		WebhookKeyID:  "wk1",
		WebhookSecret: strings.Repeat("w", 32),
		SigningKey:    key,
		AllowHTTP:     true,
		Now:           nowFn,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc, key
}

func TestPairwiseSubDeterministicAndValidated(t *testing.T) {
	svc, _ := testService(t, "", nil)
	sub1 := svc.PairwiseSub("acct-123")
	sub2 := svc.PairwiseSub("acct-123")
	subOther := svc.PairwiseSub("acct-456")
	if sub1 == "" || sub1 != sub2 || sub1 == subOther {
		t.Fatalf("unexpected pairwise subs: %q %q %q", sub1, sub2, subOther)
	}
	if !ValidPartnerSub("fm_op_9f8e7d6c5b4a3210") {
		t.Fatal("expected valid partner_sub")
	}
	if ValidPartnerSub("short") || ValidPartnerSub("bad space 1234567890") {
		t.Fatal("expected invalid partner_sub to fail")
	}
	if u, ok := SanitizeUsername("  tobagin  "); !ok || u != "tobagin" {
		t.Fatalf("unexpected sanitize result: %q %v", u, ok)
	}
	if _, ok := SanitizeUsername("bad\nname"); ok {
		t.Fatal("expected control char username to fail")
	}
}

func TestHMACSignVerifyRotationAndReplay(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	svc, _ := testService(t, "", func() time.Time { return now })
	body := []byte(`{"partner_sub":"fm_op_1234567890123456","username":"tobagin"}`)

	req := httptest.NewRequest(http.MethodPut, "https://openpak.org/api/partner/v1/link?ignored=1", strings.NewReader(string(body)))
	ts, sig := Sign(strings.Repeat("a", 32), now, http.MethodPut, "/api/partner/v1/link", body)
	req.Header.Set(HeaderKeyID, "k2")
	req.Header.Set(HeaderTimestamp, ts)
	req.Header.Set(HeaderSignature, sig)
	if err := svc.VerifyS2S(req, body); err != nil {
		t.Fatalf("VerifyS2S current key failed: %v", err)
	}

	// Previous key rotation works.
	tsPrev, sigPrev := Sign(strings.Repeat("b", 32), now, http.MethodPut, "/api/partner/v1/link", body)
	req.Header.Set(HeaderKeyID, "k1")
	req.Header.Set(HeaderTimestamp, tsPrev)
	req.Header.Set(HeaderSignature, sigPrev)
	if err := svc.VerifyS2S(req, body); err != nil {
		t.Fatalf("VerifyS2S previous key failed: %v", err)
	}

	// Tampered body fails.
	if err := svc.VerifyS2S(req, []byte(`{"tampered":true}`)); err != ErrInvalidSignature {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}

	// Stale timestamp (>300s) fails.
	tsOld, sigOld := Sign(strings.Repeat("a", 32), now.Add(-301*time.Second), http.MethodPut, "/api/partner/v1/link", body)
	req.Header.Set(HeaderKeyID, "k2")
	req.Header.Set(HeaderTimestamp, tsOld)
	req.Header.Set(HeaderSignature, sigOld)
	if err := svc.VerifyS2S(req, body); err != ErrStaleTimestamp {
		t.Fatalf("expected ErrStaleTimestamp, got %v", err)
	}
}

func TestOAuthPKCEFlowAndRS256IDToken(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	svc, key := testService(t, "", func() time.Time { return now })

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
		"nonce":                 {"nonce-999"},
	}

	// GET consent page renders form with CSRF token.
	getReq := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+q.Encode(), nil)
	getRec := httptest.NewRecorder()
	svc.Authorize(getRec, getReq, "sess-1", "csrf-secret", Profile{ID: "acct-1", Handle: "tobagin"})
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), "@tobagin") {
		t.Fatalf("unexpected GET consent response: %d %s", getRec.Code, getRec.Body.String())
	}
	// Extract hidden CSRF value.
	body := getRec.Body.String()
	marker := `name="csrf" value="`
	idx := strings.Index(body, marker)
	if idx < 0 {
		t.Fatal("missing csrf hidden input")
	}
	rest := body[idx+len(marker):]
	csrfVal := rest[:strings.IndexByte(rest, '"')]

	// POST consent with avatar checked returns 303 with code & state.
	form := url.Values{"csrf": {csrfVal}, "allow": {"yes"}, "avatar": {"yes"}}
	postReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize?"+q.Encode(), strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	svc.Authorize(postRec, postReq, "sess-1", "csrf-secret", Profile{ID: "acct-1", Handle: "tobagin"})
	if postRec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d: %s", postRec.Code, postRec.Body.String())
	}
	loc, err := url.Parse(postRec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "state-value-12345678" {
		t.Fatalf("unexpected redirect location: %s", loc)
	}

	// Exchange code at /oauth/token.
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
	resolve := func(_ context.Context, sid string) (Profile, bool) {
		if sid == "sess-1" {
			return Profile{ID: "acct-1", Handle: "tobagin"}, true
		}
		return Profile{}, false
	}
	svc.ServeToken(tokRec, tokReq, resolve)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token exchange failed: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		ExpiresIn   int    `json:"expires_in"`
		Scope       string `json:"scope"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokResp); err != nil {
		t.Fatal(err)
	}
	if tokResp.AccessToken == "" || tokResp.ExpiresIn != 60 || tokResp.Scope != Scope {
		t.Fatalf("unexpected token response: %+v", tokResp)
	}

	// Verify RS256 ID token signature and claims.
	parts := strings.Split(tokResp.IDToken, ".")
	if len(parts) != 3 {
		t.Fatalf("bad jwt format")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		t.Fatalf("id_token signature failed: %v", err)
	}
	payloadBytes, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(payloadBytes, &claims)
	if claims["sub"] != svc.PairwiseSub("acct-1") || claims["preferred_username"] != "tobagin" || claims["nonce"] != "nonce-999" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Single-use access token works once, then burns.
	grant, ok := svc.RedeemAccessToken(tokResp.AccessToken)
	if !ok || grant.AccountID != "acct-1" || !grant.ShareAvatar {
		t.Fatalf("expected valid grant with ShareAvatar=true, got %+v %v", grant, ok)
	}
	if _, ok := svc.RedeemAccessToken(tokResp.AccessToken); ok {
		t.Fatal("expected second RedeemAccessToken to fail")
	}

	// Code reuse fails.
	tokReq2 := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq2.SetBasicAuth("friendmii", strings.Repeat("c", 32))
	tokRec2 := httptest.NewRecorder()
	svc.ServeToken(tokRec2, tokReq2, resolve)
	if tokRec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on code replay, got %d", tokRec2.Code)
	}
}

func TestWebhookOutboxDeliverAndRetry(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var receivedBody []byte
	var receivedHeaders http.Header
	failFirst := true

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if failFirst {
			failFirst = false
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		receivedBody = b
		receivedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	svc, _ := testService(t, ts.URL+"/api/openpak/webhook", func() time.Time { return now })
	db := store.NewMemory()
	ctx := context.Background()

	if err := db.LinkFriendMii(ctx, store.FriendMiiLink{
		AccountID:   "acct-1",
		PairwiseSub: svc.PairwiseSub("acct-1"),
		PartnerSub:  "fm_op_1234567890123456",
		Username:    "tobagin",
	}); err != nil {
		t.Fatal(err)
	}

	_, removed, err := svc.RevokeAccount(ctx, db, "acct-1", ReasonAccountBanned)
	if err != nil || !removed {
		t.Fatalf("RevokeAccount: removed=%v err=%v", removed, err)
	}

	// First delivery gets 502 -> stays in outbox with backoff.
	svc.DeliverPending(ctx, db, nil)
	dueNow, _ := db.DuePartnerWebhooks(ctx, PartnerName, now, 10)
	if len(dueNow) != 0 {
		t.Fatalf("expected webhook to be backed off, got %d due", len(dueNow))
	}

	// Advance clock 31s -> second delivery succeeds and verifies HMAC signature.
	now = now.Add(31 * time.Second)
	svc.DeliverPending(ctx, db, nil)
	if len(receivedBody) == 0 {
		t.Fatal("expected webhook to be delivered on retry")
	}
	verifyReq := httptest.NewRequest(http.MethodPost, ts.URL+"/api/openpak/webhook", nil)
	verifyReq.Header = receivedHeaders
	if err := VerifyRequest(map[string]string{"wk1": strings.Repeat("w", 32)}, now, verifyReq, receivedBody); err != nil {
		t.Fatalf("webhook signature invalid: %v", err)
	}
	var payload map[string]string
	_ = json.Unmarshal(receivedBody, &payload)
	if payload["event"] != EventLinkRevoked || payload["reason"] != ReasonAccountBanned || payload["partner_sub"] != "fm_op_1234567890123456" {
		t.Fatalf("unexpected webhook payload: %+v", payload)
	}
	if receivedHeaders.Get(HeaderEventID) != payload["event_id"] {
		t.Fatalf("X-Event-Id mismatch: %q vs %q", receivedHeaders.Get(HeaderEventID), payload["event_id"])
	}

	// Outbox is now empty.
	remaining, _ := db.DuePartnerWebhooks(ctx, PartnerName, now.Add(24*time.Hour), 10)
	if len(remaining) != 0 {
		t.Fatalf("expected empty outbox after delivery, got %d", len(remaining))
	}
}
