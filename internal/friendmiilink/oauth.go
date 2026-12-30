package friendmiilink

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Profile is the minimal verified OpenPak identity needed for OAuth consent and token issuance.
type Profile struct {
	ID     string
	Handle string
}

// Resolve re-checks the OpenPak web session and current eligibility (active, verified, handle, age/supervision).
type Resolve func(ctx context.Context, sessionID string) (Profile, bool)

type authCodeGrant struct {
	AccountID   string
	SessionID   string
	RedirectURI string
	Challenge   string
	Nonce       string
	ShareAvatar bool
	Expires     time.Time
}

// AccessGrant is the single-use 60s grant redeemed by PUT /api/partner/v1/link.
type AccessGrant struct {
	AccountID   string
	PairwiseSub string
	ShareAvatar bool
	Expires     time.Time
}

type jsonFields map[string]any

func writeJSON(w http.ResponseWriter, status int, data jsonFields) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

var consentPage = template.Must(template.New("friendmii_consent").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>OpenPak · Connect FriendMii</title>
<link rel="stylesheet" href="/static/site.css">
<main class="mx-auto w-full max-w-sm mt-6">
 <p class="text-sm text-muted">FriendMii</p>
 <h1>Connect FriendMii to OpenPak?</h1>
 <p class="mt-6">Share your OpenPak handle <strong>@{{.Handle}}</strong>, display name, a unique FriendMii identifier, and your linked OpenPak console codes with <strong>{{.Host}}</strong>.</p>
 <p class="mt-4">Your OpenPak handle and linked console codes will appear publicly on your FriendMii profile. Your email, password, internal account ID, and friend list stay with OpenPak.</p>
 <p class="mt-4">Continue only if you started linking on this device.</p>
 <form method="post" class="form-stack mt-6">
  <input type="hidden" name="csrf" value="{{.CSRF}}">
  <label><input type="checkbox" name="avatar" value="yes"> Share my OpenPak avatar URL with FriendMii (optional).</label>
  <button class="btn primary" name="allow" value="yes">Continue to FriendMii</button>
  <a href="/account">Cancel</a>
 </form>
</main></html>`))

// ServeJWKS serves GET /oauth/jwks with OpenPak's RS256 public key for verifying partner ID tokens.
func (s *Service) ServeJWKS(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, jsonFields{
		"keys": []jsonFields{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": s.kid,
			"n":   b64(s.key.N.Bytes()),
			"e":   b64(big.NewInt(int64(s.key.E)).Bytes()),
		}},
	})
}

func validScope(raw string) bool {
	parts := strings.Fields(raw)
	if len(parts) != 3 {
		return false
	}
	slices.Sort(parts)
	return parts[0] == "friend_codes" && parts[1] == "openid" && parts[2] == "profile"
}

// Authorize handles GET and POST /oauth/authorize for FriendMii.
func (s *Service) Authorize(w http.ResponseWriter, r *http.Request, sid, csrf string, profile Profile) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'")

	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 1024 {
		http.Error(w, "Invalid OpenPak authorization request", http.StatusBadRequest)
		return
	}
	for k, values := range q {
		if len(values) != 1 {
			http.Error(w, "Duplicate parameter", http.StatusBadRequest)
			return
		}
		switch k {
		case "client_id", "response_type", "redirect_uri", "scope", "state", "code_challenge", "code_challenge_method", "nonce":
		default:
			http.Error(w, "Unexpected parameter", http.StatusBadRequest)
			return
		}
	}
	ch := q.Get("code_challenge")
	decodedChallenge, chErr := base64.RawURLEncoding.Strict().DecodeString(ch)
	nonce := q.Get("nonce")
	if q.Get("client_id") != s.clientID ||
		q.Get("response_type") != "code" ||
		q.Get("redirect_uri") != s.callbackURL ||
		!validScope(q.Get("scope")) ||
		!stateRe.MatchString(q.Get("state")) ||
		q.Get("code_challenge_method") != "S256" ||
		len(ch) != 43 || chErr != nil || len(decodedChallenge) != 32 ||
		(nonce != "" && !nonceRe.MatchString(nonce)) {
		http.Error(w, "Invalid OpenPak authorization request", http.StatusBadRequest)
		return
	}
	if sid == "" {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	if profile.ID == "" || profile.Handle == "" || csrf == "" {
		http.Error(w, "An eligible OpenPak account with a handle is required.", http.StatusForbidden)
		return
	}

	mac := hmac.New(sha256.New, []byte(csrf))
	mac.Write([]byte("friendmii-consent\x00" + r.URL.RawQuery))
	proof := b64(mac.Sum(nil))

	if r.Method == http.MethodGet {
		u, _ := url.Parse(s.callbackURL)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = consentPage.Execute(w, jsonFields{
			"Handle": profile.Handle,
			"Host":   u.Host,
			"CSRF":   proof,
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if r.ParseForm() != nil || !hmac.Equal([]byte(r.PostForm.Get("csrf")), []byte(proof)) || r.PostForm.Get("allow") != "yes" {
		http.Error(w, "Invalid approval", http.StatusForbidden)
		return
	}
	code := s.issueCode(authCodeGrant{
		AccountID:   profile.ID,
		SessionID:   sid,
		RedirectURI: s.callbackURL,
		Challenge:   ch,
		Nonce:       nonce,
		ShareAvatar: r.PostForm.Get("avatar") == "yes",
	})
	back := s.callbackURL + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// ServeToken handles POST /oauth/token.
func (s *Service) ServeToken(w http.ResponseWriter, r *http.Request, resolve Resolve) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || r.URL.RawQuery != "" {
		writeJSON(w, http.StatusBadRequest, jsonFields{"error": "invalid_request"})
		return
	}
	f := r.PostForm
	for _, values := range f {
		if len(values) != 1 {
			writeJSON(w, http.StatusBadRequest, jsonFields{"error": "invalid_request"})
			return
		}
	}
	clientID, secret, basic := r.BasicAuth()
	if basic {
		clientID, _ = url.QueryUnescape(clientID)
		secret, _ = url.QueryUnescape(secret)
	} else if r.Header.Get("Authorization") == "" {
		clientID, secret = f.Get("client_id"), f.Get("client_secret")
	}
	if clientID != s.clientID ||
		subtle.ConstantTimeCompare([]byte(secret), []byte(s.clientSecret)) != 1 ||
		(basic && (f.Has("client_secret") || (f.Has("client_id") && f.Get("client_id") != clientID))) {
		w.Header().Set("WWW-Authenticate", "Basic")
		writeJSON(w, http.StatusUnauthorized, jsonFields{"error": "invalid_client"})
		return
	}
	if f.Get("grant_type") != "authorization_code" {
		writeJSON(w, http.StatusBadRequest, jsonFields{"error": "unsupported_grant_type"})
		return
	}
	verifier := f.Get("code_verifier")
	g, ok := s.redeemCode(f.Get("code"), f.Get("redirect_uri"), verifier)
	if !ok {
		writeJSON(w, http.StatusBadRequest, jsonFields{"error": "invalid_grant"})
		return
	}
	profile, valid := resolve(r.Context(), g.SessionID)
	if !valid || profile.ID != g.AccountID || profile.Handle == "" {
		writeJSON(w, http.StatusBadRequest, jsonFields{"error": "invalid_grant"})
		return
	}

	now := s.now().UTC()
	sub := s.PairwiseSub(profile.ID)
	claims := jsonFields{
		"iss":                s.issuer,
		"sub":                sub,
		"aud":                s.clientID,
		"iat":                now.Unix(),
		"exp":                now.Add(IDTokenTTL).Unix(),
		"preferred_username": profile.Handle,
	}
	if g.Nonce != "" {
		claims["nonce"] = g.Nonce
	}
	header, _ := json.Marshal(jsonFields{"alg": "RS256", "typ": "JWT", "kid": s.kid})
	body, _ := json.Marshal(claims)
	unsigned := b64(header) + "." + b64(body)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, jsonFields{"error": "server_error"})
		return
	}
	accessToken := s.issueAccessToken(AccessGrant{
		AccountID:   profile.ID,
		PairwiseSub: sub,
		ShareAvatar: g.ShareAvatar,
	})
	writeJSON(w, http.StatusOK, jsonFields{
		"token_type":   "Bearer",
		"access_token": accessToken,
		"expires_in":   int(AccessTokenTTL.Seconds()),
		"scope":        Scope,
		"id_token":     unsigned + "." + b64(sig),
	})
}

// RedeemAccessToken consumes a single-use 60s access token minted by /oauth/token.
func (s *Service) RedeemAccessToken(token string) (AccessGrant, bool) {
	if token == "" {
		return AccessGrant{}, false
	}
	s.mu.Lock()
	g, found := s.tokens[token]
	delete(s.tokens, token)
	now := s.now()
	s.mu.Unlock()
	if !found || now.After(g.Expires) {
		return AccessGrant{}, false
	}
	return g, true
}

func (s *Service) issueCode(g authCodeGrant) string {
	code := randomToken()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, existing := range s.codes {
		if now.After(existing.Expires) {
			delete(s.codes, k)
		}
	}
	g.Expires = now.Add(CodeTTL)
	s.codes[code] = g
	return code
}

func (s *Service) redeemCode(code, redirectURI, verifier string) (authCodeGrant, bool) {
	if code == "" {
		return authCodeGrant{}, false
	}
	s.mu.Lock()
	g, found := s.codes[code]
	delete(s.codes, code)
	now := s.now()
	s.mu.Unlock()
	if !found || now.After(g.Expires) {
		return authCodeGrant{}, false
	}
	if subtle.ConstantTimeCompare([]byte(g.RedirectURI), []byte(redirectURI)) != 1 {
		return authCodeGrant{}, false
	}
	if !pkceVerifierRe.MatchString(verifier) {
		return authCodeGrant{}, false
	}
	sum := sha256.Sum256([]byte(verifier))
	if subtle.ConstantTimeCompare([]byte(g.Challenge), []byte(b64(sum[:]))) != 1 {
		return authCodeGrant{}, false
	}
	return g, true
}

func (s *Service) issueAccessToken(g AccessGrant) string {
	tok := randomToken()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, existing := range s.tokens {
		if now.After(existing.Expires) {
			delete(s.tokens, k)
		}
	}
	g.Expires = now.Add(AccessTokenTTL)
	s.tokens[tok] = g
	return tok
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b64(b)
}
