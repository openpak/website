package pages

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/sso"
)

const devOrigin = "https://developer.openpak.org"
const devCookie = "__Host-openpak-dev"
const proofCookie = "__Host-openpak-proof"

var accessPage = template.Must(template.New("access").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>OpenPak · API access</title>
<style>body{max-width:48rem;margin:10vh auto;padding:1rem;font:1rem/1.6 system-ui;color:#192637}button,input{font:inherit;padding:.45rem;border:1px solid #abbccc;border-radius:.4rem}button{background:#15375e;color:white;cursor:pointer}form{margin:1rem 0}code{overflow-wrap:anywhere}</style>
<a href="/account">OpenPak account</a><h1>Developer access</h1>
<p>Your account ID is <code>{{.ID}}</code></p>
{{if .Allowed}}<a href="https://developer.openpak.org/">Open API workspace</a>{{else}}Ask an administrator to grant access using your account ID.{{end}}
{{if .Admin}}<h2>Manage access</h2><p>Grants access to the API reference and request client only. Website administrators already have access.</p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><label>Account ID <input name="id" required size="38"></label> <button name="action" value="grant">Grant access</button></form>
{{range .IDs}}<form method="post"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.}}"><code>{{.}}</code> <button name="action" value="revoke">Revoke</button></form>{{else}}No individual grants.{{end}}{{end}}</html>`))

func (s *Server) developerAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
	if _, enabled := s.SSO.Client("developers"); !enabled {
		http.NotFound(w, r)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		v, ok := s.postGuard(w, r)
		if !ok {
			return
		}
		if !slices.Contains(s.AdminAccountIDs, v.AccountID) {
			http.Error(w, "Administrator required", 403)
			return
		}
		id, action := strings.TrimSpace(r.PostFormValue("id")), r.PostFormValue("action")
		if id == "" || len(id) > 128 || (action != "grant" && action != "revoke") {
			http.Error(w, "Invalid request", 400)
			return
		}
		if action == "grant" {
			a, err := s.Identity.GetAccount(r.Context(), id)
			if err != nil || a.ID != id || a.Status != "active" {
				http.Error(w, "Active account not found", 400)
				return
			}
		}
		if err := s.DB.SetDeveloper(r.Context(), id, action == "grant"); err != nil {
			http.Error(w, "Access change failed", 500)
			return
		}
		if err := s.DB.AddAudit(r.Context(), v.AccountID, "developers."+action, id); err != nil {
			s.log.Error("developer audit failed", "err", err)
		}
		http.Redirect(w, r, "/account/developers", 303)
		return
	}
	v := s.viewerOf(w, r)
	if v == nil {
		http.Redirect(w, r, "/login?next=/account/developers", http.StatusSeeOther)
		return
	}
	ids, err := s.DB.DeveloperIDs(r.Context())
	if err != nil {
		s.log.Error("read developer grants", "err", err)
		http.Error(w, "Access unavailable", 503)
		return
	}
	admin := slices.Contains(s.AdminAccountIDs, v.AccountID)
	allowed := admin || slices.Contains(ids, v.AccountID)
	if !admin {
		ids = nil
	}
	_ = accessPage.Execute(w, struct {
		ID, CSRF       string
		Admin, Allowed bool
		IDs            []string
	}{v.AccountID, s.Sessions.CSRFToken(v.CoreSessionID), admin, allowed, ids})
}

type devSession struct {
	account, core string
	expires       time.Time
}
type workspace struct {
	site     *Server
	mu       sync.Mutex
	sessions map[string]devSession
	assets   http.Handler
}

func (s *Server) DeveloperWorkspace() http.Handler {
	return &workspace{site: s, sessions: make(map[string]devSession), assets: workspaceAssets()}
}
func devRandom() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func setDevCookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, MaxAge: seconds, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}
func (d *workspace) begin(w http.ResponseWriter, r *http.Request) {
	state, proof := devRandom(), devRandom()
	setDevCookie(w, proofCookie, state+"."+proof, 300)
	sum := sha256.Sum256([]byte(proof))
	q := url.Values{"client": {"developers"}, "redirect_uri": {sso.DeveloperCallback}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	http.Redirect(w, r, "https://openpak.org/account/sso/authorize?"+q.Encode(), 303)
}
func (d *workspace) callback(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(proofCookie)
	if err != nil {
		http.Error(w, "Sign in again", 400)
		return
	}
	state, proof, ok := strings.Cut(c.Value, ".")
	if !ok || state == "" || state != r.URL.Query().Get("state") {
		http.Error(w, "Invalid state", 400)
		return
	}
	setDevCookie(w, proofCookie, "", -1)
	g, ok := d.site.SSO.Redeem("developers", r.URL.Query().Get("code"), sso.DeveloperCallback, proof)
	if !ok || g.SessionID == "" {
		http.Error(w, "Sign in again", 403)
		return
	}
	token := devRandom()
	d.mu.Lock()
	for k, v := range d.sessions {
		if time.Now().After(v.expires) || v.core == g.SessionID {
			delete(d.sessions, k)
		}
	}
	d.sessions[token] = devSession{g.AccountID, g.SessionID, time.Now().Add(time.Hour)}
	d.mu.Unlock()
	setDevCookie(w, devCookie, token, 3600)
	http.Redirect(w, r, "/", 303)
}
func (d *workspace) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; worker-src blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.Host != "developer.openpak.org" {
		http.NotFound(w, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/callback" {
		d.callback(w, r)
		return
	}
	var token string
	if c, err := r.Cookie(devCookie); err == nil {
		token = c.Value
	}
	d.mu.Lock()
	session, ok := d.sessions[token]
	d.mu.Unlock()
	if ok && time.Now().Before(session.expires) {
		ws, err := d.site.DB.GetWebSession(r.Context(), session.core)
		if err == nil && ws.AccountID == session.account {
			if _, err = d.site.Core.ListSessions(r.Context(), session.core); err == nil {
				ids, err := d.site.DB.DeveloperIDs(r.Context())
				if err != nil {
					d.site.log.Error("read developer grants", "err", err)
					http.Error(w, "Access unavailable", 503)
					return
				}
				if !slices.Contains(ids, session.account) && !slices.Contains(d.site.AdminAccountIDs, session.account) {
					http.Error(w, "Developer access required. Find your account ID at https://openpak.org/account/developers", 403)
					return
				}
				d.assets.ServeHTTP(w, r)
				return
			}
		}
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		d.begin(w, r)
		return
	}
	http.Error(w, "Sign in at "+devOrigin, 401)
}
