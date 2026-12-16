package sso

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Provider is a confidential, single-client authorization-code provider.
// Its codes and profile tokens never enter the legacy subsite code store.
type Provider struct {
	avatarConsents            sync.Map // pending consent for pre-enrolled Sharkord members
	AvatarPNG                 func(context.Context, string) ([]byte, error)
	issuer, callback, kid     string
	client                    Client
	subjectKey                []byte
	key                       *rsa.PrivateKey
	codes, profiles, pictures *Service
}

// Profile contains only the stable account ID and public handle.
type Profile struct{ ID, Handle string }

// Resolve must reject expired sessions and users who have lost access.
type Resolve func(context.Context, string) (Profile, bool)

func ProviderFromEnv() (*Provider, error) {
	callback := os.Getenv("FLUXER_OIDC_CALLBACK")
	if callback == "" {
		return nil, nil
	}
	return NewProvider("https://openpak.org", callback, os.Getenv("FLUXER_OIDC_SECRET"), os.Getenv("FLUXER_OIDC_SUBJECT_KEY"), os.Getenv("FLUXER_OIDC_KEY_FILE"))
}

func NewProvider(issuer, callback, secret, subjectKey, file string) (*Provider, error) {
	return newProvider("fluxer", issuer, callback, secret, subjectKey, file)
}

// Sharkord has its own issuer, pairwise subjects, client secret and code stores.
func SharkordFromEnv() (*Provider, error) {
	secret := os.Getenv("SHARKORD_OIDC_SECRET")
	if secret == "" {
		return nil, nil
	}
	return newProvider("sharkord", "https://openpak.org/sharkord", "https://community.openpak.org/oidc/callback", secret, os.Getenv("SHARKORD_OIDC_SUBJECT_KEY"), os.Getenv("SHARKORD_OIDC_KEY_FILE"))
}

func newProvider(id, issuer, callback, secret, subjectKey, file string) (*Provider, error) {
	suffix := "/auth/sso/callback"
	if id == "sharkord" {
		suffix = "/oidc/callback"
	}
	u, err := url.Parse(callback)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || callback != "https://"+u.Host+suffix || len(secret) < 32 || len(subjectKey) < 32 || secret == subjectKey {
		return nil, errors.New("invalid Community OIDC callback or secrets")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("missing OIDC signing key")
	}
	priv, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := priv.(*rsa.PrivateKey)
	if err != nil || !ok || key.N.BitLen() < 2048 || key.Validate() != nil {
		return nil, errors.New("OIDC needs a PKCS8 RSA key of at least 2048 bits")
	}
	digest := sha256.Sum256(x509.MarshalPKCS1PublicKey(&key.PublicKey))
	return &Provider{issuer: issuer, callback: callback, kid: b64(digest[:]), client: Client{ID: id, Secret: secret}, subjectKey: []byte(subjectKey), key: key, codes: New(nil), profiles: New(nil)}, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

type fields map[string]any

func respond(w http.ResponseWriter, status int, data fields) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// Register installs only the opt-in provider routes.
func (p *Provider) Register(mux *http.ServeMux, authorize http.HandlerFunc, resolve Resolve) {
	if p == nil {
		return
	}
	prefix := ""
	if p.client.ID == "sharkord" {
		prefix = "/sharkord"
		pictures := New(nil)
		mux.HandleFunc("GET "+prefix+"/oidc/avatar/{ticket}", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			g, ok := pictures.Redeem(p.client.ID, r.PathValue("ticket"), "", "")
			if !ok || p.AvatarPNG == nil {
				http.NotFound(w, r)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			a, ok := resolve(ctx, g.SessionID)
			if !ok || a.ID != g.AccountID {
				http.NotFound(w, r)
				return
			}
			data, err := p.AvatarPNG(ctx, a.ID)
			if err != nil || len(data) > 300*1024 || http.DetectContentType(data) != "image/png" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(data)
		})
		p.pictures = pictures
	}
	mux.HandleFunc("GET "+prefix+"/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, 200, fields{
			"issuer":                                p.issuer,
			"authorization_endpoint":                p.issuer + "/account/oidc/authorize",
			"token_endpoint":                        p.issuer + "/oidc/token",
			"jwks_uri":                              p.issuer + "/oidc/jwks",
			"userinfo_endpoint":                     p.issuer + "/oidc/userinfo",
			"response_types_supported":              []string{"code"},
			"grant_types_supported":                 []string{"authorization_code"},
			"subject_types_supported":               []string{"pairwise"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
			"code_challenge_methods_supported":      []string{"S256"},
			"scopes_supported":                      []string{"openid", "profile"},
			"claims_supported":                      []string{"iss", "sub", "aud", "iat", "exp", "nonce", "preferred_username"},
		})
	})
	mux.HandleFunc("GET "+prefix+"/oidc/jwks", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, 200, fields{"keys": []fields{{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": p.kid, "n": b64(p.key.N.Bytes()), "e": b64(big.NewInt(int64(p.key.E)).Bytes())}}})
	})
	mux.HandleFunc("GET "+prefix+"/account/oidc/authorize", authorize)
	mux.HandleFunc("POST "+prefix+"/account/oidc/authorize", authorize)
	mux.HandleFunc("POST "+prefix+"/oidc/token", func(w http.ResponseWriter, r *http.Request) { p.token(w, r, resolve) })
	mux.HandleFunc("GET "+prefix+"/oidc/userinfo", func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		g, valid := p.profiles.Redeem(p.client.ID, token, "", "")
		if ok && valid {
			if a, ok := resolve(r.Context(), g.SessionID); ok && a.ID == g.AccountID && a.Handle != "" {
				info := p.claims(a)
				if p.client.ID == "sharkord" && os.Getenv("SHARKORD_DIRECTORY_KEY") != "" {
					if g.ShareAvatar {
						p.avatarConsents.Store(info["sub"], pendingAvatar{g, time.Now().Add(10 * time.Minute)})
					} else {
						p.avatarConsents.Delete(info["sub"])
					}
				}
				if g.ShareAvatar && p.AvatarPNG != nil && p.pictures != nil {
					// Sharkord imports HTTP picture claims only on initial signup.
					ticket := p.pictures.issue(Grant{Client: p.client.ID, AccountID: a.ID, SessionID: g.SessionID})
					info["picture"] = p.issuer + "/oidc/avatar/" + ticket
				} else if g.ShareAvatar && p.AvatarPNG != nil {
					ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
					data, err := p.AvatarPNG(ctx, a.ID)
					cancel()
					// Fluxer caps the complete UserInfo JSON at 512 KiB.
					if err == nil && len(data) > 0 && len(data) <= 300*1024 && http.DetectContentType(data) == "image/png" {
						info["openpak_avatar_png"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
					}
				}
				respond(w, 200, info)
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		respond(w, 401, fields{"error": "invalid_token"})
	})
}

var pkceVerifier = regexp.MustCompile("^[a-zA-Z0-9._~-]{43,128}$")

// Only link to an immutable local archive selected by the operator.
// Keep the source link independent of the optional avatar permission.
var archiveName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,110}\.tar\.gz$`)

var approvalPage = template.Must(template.New("consent").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>OpenPak · Sign in to {{.Service}}</title>
<link rel="stylesheet" href="/static/site.css">
<main class="mx-auto w-full max-w-sm mt-6">
 <p class="text-sm text-muted">OpenPak Community</p>
 <h1>Sign in to {{.Service}}?</h1>
 <p class="mt-6">Share your OpenPak handle <strong>@{{.Handle}}</strong> and a unique account identifier with <strong>{{.Host}}</strong>.</p>
 <p class="mt-6">Your email and password stay with OpenPak. Continue only if you started sign-in on this device.</p>
 {{if .Pages}}<p class="mt-6">Signing in also connects the OpenPak pages in Sharkord. These can show your calendar, game rooms and friend handles. You can join groups and post to OpenVerse. Sign out of Sharkord to end access on this device.</p>{{end}}
 <form method="post" class="form-stack mt-6">
  <input type="hidden" name="csrf" value="{{.CSRF}}">
  {{if .Avatar}}<label><input type="checkbox" name="avatar" value="yes" checked> {{if eq .Service "Sharkord"}}Copy my OpenPak avatar when my Sharkord profile is created.{{else}}Use my OpenPak avatar if my Fluxer profile has no picture.{{end}}</label>{{end}}
  <button class="btn primary" name="allow" value="yes">Continue to {{.Service}}</button>
  <a href="/account">Cancel</a>
  {{if .Source}}<a href="/static/{{.Source}}">Download Fluxer server source (AGPL)</a>{{else if and .Avatar (eq .Service "Fluxer")}}<a href="https://docs.openpak.org/players/account/#sign-in-to-fluxer">Fluxer server source and setup (AGPL)</a>{{end}}
 </form>
</main></html>`))

func (p *Provider) Authorize(w http.ResponseWriter, r *http.Request, sid, csrf string, a Profile) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	q, err := url.ParseQuery(r.URL.RawQuery)
	service, scope := "Fluxer", "openid profile"
	if p.client.ID == "sharkord" {
		// The stock client requests email. Grant only openid and profile.
		service, scope = "Sharkord", "openid profile email"
	}
	ch := q.Get("code_challenge")
	decoded, e := base64.RawURLEncoding.Strict().DecodeString(ch)
	if err != nil || len(r.URL.RawQuery) > 1024 || len(q) != 8 ||
		q.Get("client_id") != p.client.ID || q.Get("response_type") != "code" ||
		q.Get("scope") != scope || q.Get("redirect_uri") != p.callback ||
		q.Get("code_challenge_method") != "S256" || len(ch) != 43 || e != nil ||
		len(decoded) != 32 || q.Get("state") == "" || q.Get("nonce") == "" {
		http.Error(w, "Invalid OpenPak sign-in request", 400)
		return
	}
	for _, values := range q {
		if len(values) != 1 {
			http.Error(w, "Duplicate parameter", 400)
			return
		}
	}
	if sid == "" {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), 303)
		return
	}
	if a.ID == "" || a.Handle == "" || csrf == "" {
		http.Error(w, "An eligible OpenPak account with a handle is required.", 403)
		return
	}
	mac := hmac.New(sha256.New, []byte(csrf))
	mac.Write([]byte(r.URL.RawQuery))
	if p.AvatarPNG != nil {
		mac.Write([]byte("\x00avatar-v1"))
	}
	proof := b64(mac.Sum(nil))
	if r.Method == "GET" {
		u, _ := url.Parse(p.callback)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		source := os.Getenv("FLUXER_SOURCE_ARCHIVE")
		if p.client.ID != "fluxer" || !archiveName.MatchString(source) {
			source = ""
		}
		_ = approvalPage.Execute(w, fields{"Pages": p.client.ID == "sharkord" && os.Getenv("SHARKORD_AUTO_CONNECT") == "1", "Service": service, "Source": source, "Handle": a.Handle, "Host": u.Host, "CSRF": proof, "Avatar": p.AvatarPNG != nil})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if r.ParseForm() != nil || !hmac.Equal([]byte(r.PostForm.Get("csrf")), []byte(proof)) || r.PostForm.Get("allow") != "yes" {
		http.Error(w, "Invalid approval", 403)
		return
	}
	code := p.codes.issue(Grant{ShareAvatar: p.AvatarPNG != nil && r.PostForm.Get("avatar") == "yes", Client: p.client.ID, AccountID: a.ID, SessionID: sid, RedirectURI: p.callback, Challenge: ch, Nonce: q.Get("nonce")})
	http.Redirect(w, r, p.callback+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), 303)
}

func (p *Provider) claims(a Profile) fields {
	mac := hmac.New(sha256.New, p.subjectKey)
	mac.Write([]byte(p.client.ID + "\x00" + a.ID))
	return fields{"sub": b64(mac.Sum(nil)), "preferred_username": a.Handle}
}
func (p *Provider) token(w http.ResponseWriter, r *http.Request, resolve Resolve) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || r.URL.RawQuery != "" {
		respond(w, 400, fields{"error": "invalid_request"})
		return
	}
	f := r.PostForm
	for _, values := range f {
		if len(values) != 1 {
			respond(w, 400, fields{"error": "invalid_request"})
			return
		}
	}
	client, secret, basic := r.BasicAuth()
	if basic {
		client, _ = url.QueryUnescape(client)
		secret, _ = url.QueryUnescape(secret)
	} else if r.Header.Get("Authorization") == "" {
		client, secret = f.Get("client_id"), f.Get("client_secret")
	}
	if client != p.client.ID || !p.client.SecretOK(secret) || (basic && (f.Has("client_secret") || f.Has("client_id") && f.Get("client_id") != client)) {
		w.Header().Set("WWW-Authenticate", "Basic")
		respond(w, 401, fields{"error": "invalid_client"})
		return
	}
	if f.Get("grant_type") != "authorization_code" {
		respond(w, 400, fields{"error": "unsupported_grant_type"})
		return
	}
	verifier := f.Get("code_verifier")
	g, ok := p.codes.Redeem(client, f.Get("code"), f.Get("redirect_uri"), verifier)
	if !ok || !pkceVerifier.MatchString(verifier) {
		respond(w, 400, fields{"error": "invalid_grant"})
		return
	}
	a, valid := resolve(r.Context(), g.SessionID)
	if !valid || a.ID != g.AccountID || a.Handle == "" {
		respond(w, 400, fields{"error": "invalid_grant"})
		return
	}
	now := time.Now()
	claims := p.claims(a)
	claims["iss"], claims["aud"], claims["nonce"], claims["iat"], claims["exp"] = p.issuer, client, g.Nonce, now.Unix(), now.Add(2*time.Minute).Unix()
	header, _ := json.Marshal(fields{"alg": "RS256", "typ": "JWT", "kid": p.kid})
	body, _ := json.Marshal(claims)
	unsigned := b64(header) + "." + b64(body)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, digest[:])
	if err != nil {
		respond(w, 500, fields{"error": "server_error"})
		return
	}
	token := p.profiles.issue(Grant{ShareAvatar: g.ShareAvatar, Client: client, AccountID: a.ID, SessionID: g.SessionID})
	respond(w, 200, fields{"token_type": "Bearer", "access_token": token, "expires_in": 60, "scope": "openid profile", "id_token": unsigned + "." + b64(sig)})
}
