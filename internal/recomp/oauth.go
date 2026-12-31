// Package recomp implements OpenPak's OAuth 2.0 + PKCE authorization flow for
// registered static recompilation / native-port clients (PRD prds/recomp-integration-prd.md).
//
// Only client_ids registered as "active" in store.RecompStore are accepted.
// Public desktop/mobile native clients use PKCE (S256) with RFC 8252 loopback
// redirect URIs (http://127.0.0.1:<port>/... or http://[::1]:<port>/...) or a
// custom URI scheme explicitly registered on the client record.
package recomp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/store"
)

const (
	AccessTokenTTL  = time.Hour
	RefreshTokenTTL = 30 * 24 * time.Hour
	AuthCodeTTL     = 5 * time.Minute
)

// Profile is the verified OpenPak identity needed for OAuth consent and token issuance.
type Profile struct {
	ID            string
	Handle        string
	DisplayName   string
	EmailVerified bool
}

// ResolveSession re-checks the OpenPak web session and confirms the account is
// active, verified, and has a handle.
type ResolveSession func(ctx context.Context, coreSessionID string) (Profile, bool)

type authCode struct {
	ClientID      string
	AccountID     string
	CoreSessionID string
	RedirectURI   string
	Challenge     string
	Scopes        []string
	ExpiresAt     time.Time
}

// Service manages OAuth 2.0 PKCE grants and bearer validation for registered recomp clients.
type Service struct {
	DB       store.RecompStore
	CheckCSRF func(coreSessionID, token string) bool
	Now      func() time.Time

	mu    sync.Mutex
	codes map[string]authCode
}

func New(db store.RecompStore, checkCSRF func(string, string) bool) *Service {
	return &Service{
		DB:        db,
		CheckCSRF: checkCSRF,
		Now:       time.Now,
		codes:     map[string]authCode{},
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// ParseOS normalizes a bare OS token ("windows", "macos", "linux", "android", "ios").
func ParseOS(v string) string {
	switch o := strings.ToLower(strings.TrimSpace(v)); o {
	case "windows", "macos", "linux", "android", "ios":
		return o
	default:
		return ""
	}
}

// ParseClientHeaderOS extracts "(<os>)" from an X-OpenPak-Client header value.
func ParseClientHeaderOS(v string) string {
	_, rest, ok := strings.Cut(v, "(")
	if !ok {
		return ""
	}
	osStr, _, ok := strings.Cut(rest, ")")
	if !ok {
		return ""
	}
	return ParseOS(osStr)
}

func hashSecret(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randToken(prefix string, n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

func writeOAuthJSON(w http.ResponseWriter, status int, data map[string]any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeOAuthErr(w http.ResponseWriter, status int, code, desc string) {
	writeOAuthJSON(w, status, map[string]any{"error": code, "error_description": desc})
}

// ValidRedirectURI checks RFC 8252 loopback URIs (127.0.0.1 / [::1] with an explicit port)
// or custom schemes explicitly listed on the registered RecompClient.
func ValidRedirectURI(raw string, client store.RecompClient) bool {
	if raw == "" || len(raw) > 512 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "http" {
		host, portStr, err := net.SplitHostPort(u.Host)
		if err != nil {
			return false
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1024 || port > 65535 {
			return false
		}
		ip := net.ParseIP(host)
		return ip != nil && ip.IsLoopback()
	}
	return scheme != "" && scheme != "https" && slices.Contains(client.RedirectSchemes, scheme)
}

func parseRequestedScopes(raw string, allowed []string) ([]string, bool) {
	parts := strings.Fields(raw)
	if len(parts) == 0 {
		return nil, false
	}
	var out []string
	for _, p := range parts {
		p = strings.ToLower(p)
		if !slices.Contains(allowed, p) {
			return nil, false
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, true
}

func validPKCEChallenge(ch string) bool {
	if len(ch) < 43 || len(ch) > 128 {
		return false
	}
	for _, c := range ch {
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func verifyPKCE(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

type scopeView struct {
	Name  string
	Label string
}

var scopeLabels = map[string]string{
	"identity":    "Read your OpenPak handle, display name, and linked Switch identity",
	"friends":     "View your friend list and send or answer friend requests",
	"presence":    "Show your friends when you are online and playing this game",
	"game:switch": "Sign in to OpenPak's Nintendo Switch online game servers",
	"bcat":        "Download public in-game event data",
}

var consentTmpl = template.Must(template.New("recomp_consent").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>OpenPak · Sign in to {{.DisplayName}}</title>
<link rel="stylesheet" href="/static/site.css">
<main class="mx-auto w-full max-w-sm mt-6">
 <p class="text-sm text-muted">Native Port · Recomp</p>
 <h1>Sign in to {{.DisplayName}}?</h1>
 <p class="mt-4">Signing in as <strong>@{{.Handle}}</strong>.{{if .RepoURL}} Source: <a href="{{.RepoURL}}" target="_blank" rel="noopener noreferrer">{{.RepoURL}}</a>.{{end}}</p>
 <p class="mt-4">This native port is requesting permission to:</p>
 <ul class="mt-2">
  {{range .Scopes}}<li>{{.Label}}</li>{{end}}
 </ul>
 <p class="mt-4 text-sm text-muted">Your OpenPak password and email address are never shared with {{.DisplayName}}. You can revoke access at any time by signing out.</p>
 <form method="post" class="form-stack mt-6">
  <input type="hidden" name="csrf" value="{{.CSRF}}">
  <button class="btn primary" name="allow" value="yes">Allow</button>
  <button class="btn" name="allow" value="no">Cancel</button>
 </form>
</main></html>`))

func redirectWithError(w http.ResponseWriter, r *http.Request, redirectURI, state, code, desc string) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, desc, http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("error", code)
	if desc != "" {
		q.Set("error_description", desc)
	}
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// Authorize handles GET and POST /oauth/authorize for registered recomp clients.
func (s *Service) Authorize(w http.ResponseWriter, r *http.Request, sid, csrf string, prof Profile) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'")

	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 1024 {
		http.Error(w, "Invalid authorization request", http.StatusBadRequest)
		return
	}
	clientID := strings.ToLower(strings.TrimSpace(q.Get("client_id")))
	if clientID == "" || s.DB == nil {
		http.Error(w, "Unknown or unregistered client_id", http.StatusBadRequest)
		return
	}
	client, err := s.DB.GetRecompClient(r.Context(), clientID)
	if err != nil || client.Status != "active" {
		http.Error(w, "Unregistered or suspended client_id", http.StatusBadRequest)
		return
	}
	redirectURI := q.Get("redirect_uri")
	if !ValidRedirectURI(redirectURI, client) {
		http.Error(w, "Invalid redirect_uri (must be loopback or a registered app scheme)", http.StatusBadRequest)
		return
	}
	state := q.Get("state")
	if q.Get("response_type") != "code" {
		redirectWithError(w, r, redirectURI, state, "unsupported_response_type", "response_type must be code")
		return
	}
	if q.Get("code_challenge_method") != "S256" || !validPKCEChallenge(q.Get("code_challenge")) {
		redirectWithError(w, r, redirectURI, state, "invalid_request", "PKCE S256 code_challenge required")
		return
	}
	scopes, ok := parseRequestedScopes(q.Get("scope"), client.AllowedScopes)
	if !ok {
		redirectWithError(w, r, redirectURI, state, "invalid_scope", "requested scope is not permitted for this client")
		return
	}

	// Not signed in to OpenPak website yet: bounce through /login?next=...
	if sid == "" {
		next := "/oauth/authorize?" + r.URL.RawQuery
		http.Redirect(w, r, "/login?next="+url.QueryEscape(next), http.StatusSeeOther)
		return
	}
	if prof.ID == "" || !prof.EmailVerified || prof.Handle == "" {
		http.Error(w, "Online play requires an active OpenPak account with a verified email address and handle.", http.StatusForbidden)
		return
	}

	if r.Method == http.MethodGet {
		views := make([]scopeView, 0, len(scopes))
		for _, sc := range scopes {
			lbl := scopeLabels[sc]
			if lbl == "" {
				lbl = sc
			}
			views = append(views, scopeView{Name: sc, Label: lbl})
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = consentTmpl.Execute(w, map[string]any{
			"DisplayName": client.DisplayName,
			"RepoURL":     client.RepoURL,
			"Handle":      prof.Handle,
			"Scopes":      views,
			"CSRF":        csrf,
		})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	if s.CheckCSRF != nil && !s.CheckCSRF(sid, r.PostFormValue("csrf")) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	if r.PostFormValue("allow") != "yes" {
		redirectWithError(w, r, redirectURI, state, "access_denied", "user cancelled sign-in")
		return
	}

	code := randToken("oprc_", 32)
	s.mu.Lock()
	now := s.now()
	for k, v := range s.codes {
		if now.After(v.ExpiresAt) {
			delete(s.codes, k)
		}
	}
	s.codes[code] = authCode{
		ClientID:      client.ClientID,
		AccountID:     prof.ID,
		CoreSessionID: sid,
		RedirectURI:   redirectURI,
		Challenge:     q.Get("code_challenge"),
		Scopes:        scopes,
		ExpiresAt:     now.Add(AuthCodeTTL),
	}
	s.mu.Unlock()

	u, _ := url.Parse(redirectURI)
	rq := u.Query()
	rq.Set("code", code)
	if state != "" {
		rq.Set("state", state)
	}
	u.RawQuery = rq.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// ServeToken handles POST /oauth/token for authorization_code (PKCE S256) and refresh_token grants.
func (s *Service) ServeToken(w http.ResponseWriter, r *http.Request, resolve ResolveSession) {
	if r.Method != http.MethodPost {
		writeOAuthErr(w, http.StatusMethodNotAllowed, "invalid_request", "POST required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}
	clientID := strings.ToLower(strings.TrimSpace(r.PostFormValue("client_id")))
	if clientID == "" || s.DB == nil {
		writeOAuthErr(w, http.StatusBadRequest, "unauthorized_client", "registered client_id required")
		return
	}
	client, err := s.DB.GetRecompClient(r.Context(), clientID)
	if err != nil || client.Status != "active" {
		writeOAuthErr(w, http.StatusBadRequest, "unauthorized_client", "unregistered or suspended client_id")
		return
	}

	switch r.PostFormValue("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r, client, resolve)
	case "refresh_token":
		s.refreshToken(w, r, client, resolve)
	default:
		writeOAuthErr(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
	}
}

func (s *Service) exchangeCode(w http.ResponseWriter, r *http.Request, client store.RecompClient, resolve ResolveSession) {
	codeStr := strings.TrimSpace(r.PostFormValue("code"))
	verifier := strings.TrimSpace(r.PostFormValue("code_verifier"))
	redirectURI := strings.TrimSpace(r.PostFormValue("redirect_uri"))
	if codeStr == "" || verifier == "" || redirectURI == "" {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_request", "code, code_verifier, and redirect_uri are required")
		return
	}
	s.mu.Lock()
	grant, ok := s.codes[codeStr]
	if ok {
		delete(s.codes, codeStr) // strictly single-use
	}
	s.mu.Unlock()
	now := s.now()
	if !ok || now.After(grant.ExpiresAt) || grant.ClientID != client.ClientID || grant.RedirectURI != redirectURI {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid or expired")
		return
	}
	if !verifyPKCE(verifier, grant.Challenge) {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}
	if resolve != nil {
		prof, ok := resolve(r.Context(), grant.CoreSessionID)
		if !ok || prof.ID != grant.AccountID || !prof.EmailVerified {
			writeOAuthErr(w, http.StatusForbidden, "access_denied", "account is no longer eligible")
			return
		}
	}

	accessRaw := randToken("opra_", 32)
	refreshRaw := randToken("oprr_", 32)
	tok := store.RecompOAuthToken{
		ID:               randToken("rtk_", 16),
		Family:           randToken("rfm_", 16),
		ClientID:         client.ClientID,
		AccountID:        grant.AccountID,
		CoreSessionID:    grant.CoreSessionID,
		Scopes:           grant.Scopes,
		AccessHash:       hashSecret(accessRaw),
		RefreshHash:      hashSecret(refreshRaw),
		AccessExpiresAt:  now.Add(AccessTokenTTL),
		RefreshExpiresAt: now.Add(RefreshTokenTTL),
	}
	if err := s.DB.CreateRecompOAuthToken(r.Context(), tok); err != nil {
		writeOAuthErr(w, http.StatusInternalServerError, "server_error", "could not issue token")
		return
	}
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"access_token":  accessRaw,
		"refresh_token": refreshRaw,
		"token_type":    "Bearer",
		"expires_in":    int(AccessTokenTTL.Seconds()),
		"scope":         strings.Join(grant.Scopes, " "),
		"client":        client.Slug,
	})
}

func (s *Service) refreshToken(w http.ResponseWriter, r *http.Request, client store.RecompClient, resolve ResolveSession) {
	raw := strings.TrimSpace(r.PostFormValue("refresh_token"))
	if raw == "" {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_request", "refresh_token required")
		return
	}
	prev, err := s.DB.GetRecompOAuthTokenByRefreshHash(r.Context(), hashSecret(raw))
	if err != nil {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_grant", "unknown refresh token")
		return
	}
	now := s.now()
	if prev.ClientID != client.ClientID || prev.RevokedAt != nil || now.After(prev.RefreshExpiresAt) {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_grant", "refresh token is expired or revoked")
		return
	}
	if resolve != nil {
		prof, ok := resolve(r.Context(), prev.CoreSessionID)
		if !ok || prof.ID != prev.AccountID || !prof.EmailVerified {
			_ = s.DB.RevokeRecompOAuthTokenFamily(r.Context(), prev.Family)
			writeOAuthErr(w, http.StatusBadRequest, "invalid_grant", "session is no longer active")
			return
		}
	}
	accessRaw := randToken("opra_", 32)
	refreshRaw := randToken("oprr_", 32)
	next := store.RecompOAuthToken{
		ID:               randToken("rtk_", 16),
		Family:           prev.Family,
		ClientID:         client.ClientID,
		AccountID:        prev.AccountID,
		CoreSessionID:    prev.CoreSessionID,
		Scopes:           prev.Scopes,
		AccessHash:       hashSecret(accessRaw),
		RefreshHash:      hashSecret(refreshRaw),
		AccessExpiresAt:  now.Add(AccessTokenTTL),
		RefreshExpiresAt: now.Add(RefreshTokenTTL),
	}
	reused, err := s.DB.RotateRecompOAuthToken(r.Context(), prev.ID, next)
	if err != nil {
		writeOAuthErr(w, http.StatusInternalServerError, "server_error", "could not rotate token")
		return
	}
	if reused {
		writeOAuthErr(w, http.StatusBadRequest, "invalid_grant", "refresh token reuse detected; sign in again")
		return
	}
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"access_token":  accessRaw,
		"refresh_token": refreshRaw,
		"token_type":    "Bearer",
		"expires_in":    int(AccessTokenTTL.Seconds()),
		"scope":         strings.Join(prev.Scopes, " "),
		"client":        client.Slug,
	})
}

// ServeRevoke handles POST /oauth/revoke (RFC 7009) for either an access or refresh token.
func (s *Service) ServeRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOAuthErr(w, http.StatusMethodNotAllowed, "invalid_request", "POST required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	_ = r.ParseForm()
	raw := strings.TrimSpace(r.PostFormValue("token"))
	if raw != "" && s.DB != nil {
		h := hashSecret(raw)
		if t, err := s.DB.GetRecompOAuthTokenByAccessHash(r.Context(), h); err == nil {
			_ = s.DB.RevokeRecompOAuthTokenFamily(r.Context(), t.Family)
		} else if t, err := s.DB.GetRecompOAuthTokenByRefreshHash(r.Context(), h); err == nil {
			_ = s.DB.RevokeRecompOAuthTokenFamily(r.Context(), t.Family)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

var (
	ErrUnauthorized      = errors.New("unauthorized")
	ErrInsufficientScope = errors.New("insufficient_scope")
	ErrClientSuspended   = errors.New("client_suspended")
)

// Authenticate validates a Bearer access token, confirms the client is still
// active, and verifies requiredScope (when non-empty).
func (s *Service) Authenticate(ctx context.Context, rawBearer, requiredScope string) (store.RecompOAuthToken, store.RecompClient, error) {
	if s == nil || s.DB == nil || rawBearer == "" {
		return store.RecompOAuthToken{}, store.RecompClient{}, ErrUnauthorized
	}
	tok, err := s.DB.GetRecompOAuthTokenByAccessHash(ctx, hashSecret(rawBearer))
	if err != nil {
		return store.RecompOAuthToken{}, store.RecompClient{}, ErrUnauthorized
	}
	now := s.now()
	if tok.RevokedAt != nil || tok.RotatedAt != nil || now.After(tok.AccessExpiresAt) {
		return store.RecompOAuthToken{}, store.RecompClient{}, ErrUnauthorized
	}
	client, err := s.DB.GetRecompClient(ctx, tok.ClientID)
	if err != nil || client.Status != "active" {
		return store.RecompOAuthToken{}, store.RecompClient{}, ErrClientSuspended
	}
	if requiredScope != "" && !slices.Contains(tok.Scopes, requiredScope) {
		return store.RecompOAuthToken{}, store.RecompClient{}, ErrInsufficientScope
	}
	_ = s.DB.TouchRecompOAuthToken(ctx, tok.ID)
	return tok, client, nil
}
