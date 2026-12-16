package api

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

const linkPage = "/account/community/connect"

// Grants live only in this process and are never accepted as app bearers.
// The browser sees a short approval code. Only the trusted plugin server has
// the independent device secret, bound to its authenticated local user.
type communityGrant struct {
	user                   int64
	code, account, session string
	until                  time.Time
}
type communityLinks struct {
	*Server
	key    string
	mu     sync.Mutex
	grants map[string]communityGrant
}

func (s *Server) registerCommunityLink(mux *http.ServeMux) {
	key := os.Getenv("COMMUNITY_SHARKORD_KEY")
	if len(key) < 32 {
		return
	}
	l := &communityLinks{Server: s, key: key, grants: make(map[string]communityGrant)}
	if s.SharkordIdentity == nil {
		mux.HandleFunc("GET "+linkPage, l.approve)
		mux.HandleFunc("POST "+linkPage, l.approve)
	}
	mux.HandleFunc("POST /internal/community/sharkord", l.bridge)
}

func (l *communityLinks) eligible(r *http.Request, account string) bool {
	return l.Chat != nil && l.Chat.CommunityEligible != nil && l.Chat.CommunityEligible(r.Context(), account)
}
func (l *communityLinks) clean() {
	now := time.Now()
	for k, g := range l.grants {
		if !now.Before(g.until) {
			delete(l.grants, k)
		}
	}
}

var approval = template.Must(template.New("connect").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Connect OpenPak Community</title>
<style>body{background:#0a0a0a;color:#fafafa;font:16px/1.5 system-ui;margin:0}main{max-width:28rem;margin:8vh auto;padding:24px;border:1px solid #333;border-radius:12px;background:#171717}h1{font-size:21px}p{color:#ccc}button,input{font:inherit;border:1px solid #444;border-radius:7px;padding:8px 12px}input{display:block;color:white;background:#101010;letter-spacing:2px;margin:6px 0 16px}button{cursor:pointer}form+form{margin-top:24px}</style>
<main><h1>Connect OpenPak Community</h1>
{{if .Message}}<p role="status">{{.Message}}</p>{{end}}
{{if .Connected}}<p>Community is connected. You can return to Sharkord.</p>{{else}}
<p>Only enter a code you requested in your own OpenPak Community window. Never enter a code someone sent you.</p>
<p>For up to eight hours, Sharkord can show your friend handles and player cards, view the calendar and lobbies, host or join groups and read and interact with game communities as you. Signing out of this OpenPak session ends access.</p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><label>Community code<input name="code" required maxlength="12" autocomplete="off" spellcheck="false"></label><button name="action" value="allow">Allow access</button></form>
{{end}}
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><button name="action" value="revoke">Disconnect all Community links</button></form></main></html>`))

func (l *communityLinks) approve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	sid := l.Sessions.CoreSessionID(r)
	if sid == "" {
		http.Redirect(w, r, "/login?next=%2Faccount%2Fcommunity%2Fconnect", 303)
		return
	}
	a, err := l.Core.Whoami(r.Context(), sid)
	if errors.Is(err, core.ErrSessionInvalid) {
		http.Redirect(w, r, "/login?next=%2Faccount%2Fcommunity%2Fconnect", 303)
		return
	}
	if err != nil {
		http.Error(w, "OpenPak unavailable", 503)
		return
	}
	view := struct {
		CSRF, Message string
		Connected     bool
	}{CSRF: l.Sessions.CSRFToken(sid)}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		if r.ParseForm() != nil || !l.Sessions.CheckCSRF(sid, r.PostFormValue("csrf")) {
			http.Error(w, "Invalid form", 403)
			return
		}
		revoke := r.PostFormValue("action") == "revoke"
		if !revoke {
			if r.PostFormValue("action") != "allow" || a.Status != "active" || !l.eligible(r, a.ID) {
				http.Error(w, "Community unavailable", 403)
				return
			}
			if !l.PairLimit.Allow("community:" + a.ID) {
				http.Error(w, "Try again later", 429)
				return
			}
		}
		code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(r.PostFormValue("code")), "-", ""))
		view.Message = "This code is invalid or expired."
		l.mu.Lock()
		l.clean()
		if revoke {
			view.Message = "All Community links disconnected."
		}
		for k, g := range l.grants {
			if revoke {
				if g.account == a.ID {
					delete(l.grants, k)
				}
				continue
			}
			if g.code != "" && g.code == code {
				g.account = a.ID
				g.session = sid
				g.code = ""
				g.until = time.Now().Add(8 * time.Hour)
				l.grants[k] = g
				view.Connected = true
				view.Message = ""
				break
			}
		}
		l.mu.Unlock()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = approval.Execute(w, view)
}

type communityCall struct {
	Subject string          `json:"subject"`
	User    int64           `json:"user"`
	Device  string          `json:"device"`
	Path    string          `json:"path"`
	Payload json.RawMessage `json:"payload"`
}

func (l *communityLinks) bridge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+l.key)) != 1 {
		writeError(w, 401, "unavailable")
		return
	}
	var call communityCall
	if !decodeSmall(w, r, &call) {
		return
	}
	if call.User <= 0 {
		writeError(w, 400, "invalid caller")
		return
	}
	if l.SharkordIdentity != nil {
		// Only the authenticated plugin can attest to the issuer-bound subject.
		// Reject legacy challenges and browser-provided device secrets in this mode.
		if call.Device != "" || call.Subject == "" || call.Path == "start" || call.Path == "disconnect" {
			writeError(w, 403, "OpenPak sign-in required")
			return
		}
		k := l.Sessions.HashToken(call.Subject)
		if !l.PerToken.Allow("sharkord:" + k) {
			writeError(w, 429, "busy")
			return
		}
		id := l.SharkordIdentity(r.Context(), call.Subject)
		if id == "" || !l.eligible(r, id) {
			writeError(w, 403, "Community unavailable")
			return
		}
		l.dispatchCommunity(w, r, call, communityGrant{account: id}, k)
		return
	}
	l.mu.Lock()
	l.clean()
	if call.Path == "start" {
		defer l.mu.Unlock()
		if len(l.grants) >= 4096 {
			writeError(w, 429, "busy")
			return
		}
		var data [5]byte
		rand.Read(data[:])
		code := base32.StdEncoding.EncodeToString(data[:])
		for _, v := range l.grants {
			if v.code == code || v.user == call.User && v.account != "" {
				writeError(w, 409, "already linked")
				return
			}
		}
		for k, v := range l.grants {
			if v.user == call.User {
				delete(l.grants, k)
			}
		}
		device := rand.Text()
		l.grants[l.Sessions.HashToken(device)] = communityGrant{user: call.User, code: code, until: time.Now().Add(5 * time.Minute)}
		writeJSON(w, 200, map[string]string{"device": device, "code": code})
		return
	}
	k := l.Sessions.HashToken(call.Device)
	g, ok := l.grants[k]
	if !ok || g.user != call.User {
		l.mu.Unlock()
		writeError(w, 401, "expired")
		return
	}
	if call.Path == "disconnect" {
		delete(l.grants, k)
		l.mu.Unlock()
		writeJSON(w, 200, struct{}{})
		return
	}
	l.mu.Unlock()
	if g.account == "" {
		if call.Path != "viewer" {
			writeError(w, 403, "approval required")
			return
		}
		writeJSON(w, 200, map[string]string{"code": g.code})
		return
	}
	if !l.PerToken.Allow("community:" + k) {
		writeError(w, 429, "busy")
		return
	}
	a, err := l.Core.Whoami(r.Context(), g.session)
	if err != nil && !errors.Is(err, core.ErrSessionInvalid) {
		writeError(w, 503, "unavailable")
		return
	}
	if err != nil || a.ID != g.account || a.Status != "active" || !l.eligible(r, g.account) {
		l.mu.Lock()
		delete(l.grants, k)
		l.mu.Unlock()
		writeError(w, 401, "expired")
		return
	}
	l.mu.Lock()
	current, valid := l.grants[k]
	l.mu.Unlock()
	if !valid || current != g || !time.Now().Before(g.until) {
		writeError(w, 401, "expired")
		return
	}
	l.dispatchCommunity(w, r, call, g, k)
}

func (l *communityLinks) dispatchCommunity(w http.ResponseWriter, r *http.Request, call communityCall, g communityGrant, k string) {
	tok := store.APIToken{AccountID: g.account, ID: "community-" + k}
	switch call.Path {
	case "viewer":
		writeJSON(w, 200, map[string]string{"account_id": g.account})
		return
	case "/me/community/calendar":
		// Never forward caller-selected actions or the rest of the snapshot.
		rec := httptest.NewRecorder()
		if !l.Chat.ForwardCommunity(rec, r.Context(), g.account, `{"action":"list"}`) {
			writeError(w, rec.Code, "schedule unavailable")
			return
		}
		var snap struct {
			Events []struct {
				ID     string    `json:"id"`
				Game   string    `json:"game"`
				Title  string    `json:"title"`
				Start  time.Time `json:"start"`
				End    time.Time `json:"end"`
				Detail string    `json:"detail,omitempty"`
				Code   string    `json:"code,omitempty"`
			} `json:"events"`
			Offline []string `json:"offline"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &snap) != nil {
			writeError(w, 502, "invalid schedule")
			return
		}
		writeJSON(w, 200, snap)
		return
	case "/me/community/lobbies":
		l.handleLobbies(w, r, tok)
		return
	case "/me/friends":
		friends, e := l.Social.ListFriends(r.Context(), g.account)
		if e != nil {
			writeError(w, 503, "unavailable")
			return
		}
		rows := make([]map[string]string, 0, len(friends))
		for _, f := range friends {
			rows = append(rows, map[string]string{"account_id": f.AccountID, "handle": f.Handle})
		}
		writeJSON(w, 200, map[string]any{"friends": rows})
		return
	case "/me/community/verse":
		var v struct {
			Game            int64
			Channel, Action string
		}
		if json.Unmarshal(call.Payload, &v) != nil || v.Game < 1 || v.Channel != "" {
			break
		}
		switch v.Action {
		case "fresh", "popular", "thread", "profile", "post", "reply", "delete", "report", "yeah", "unyeah", "react", "unreact":
			r.Body = io.NopCloser(bytes.NewReader(call.Payload))
			r.Header.Set("Content-Type", "application/json")
			l.handleCommunityVerse(w, r, tok)
			return
		}
	case "/me/community":
		l.groups(w, r, g.account, call.Payload)
		return
	default:
		if peer, found := strings.CutPrefix(call.Path, "/me/community/players/"); found && peer != "" && !strings.ContainsAny(peer, "/?.#") {
			r.SetPathValue("peer", peer)
			l.handlePlayerCard(w, r, tok)
			return
		}
	}
	writeError(w, 400, "unsupported action")
}

func (l *communityLinks) groups(w http.ResponseWriter, r *http.Request, account string, raw []byte) {
	var cmd struct {
		Action   string `json:"action"`
		Channel  string `json:"channel,omitempty"`
		Body     string `json:"body,omitempty"`
		Capacity int    `json:"capacity,omitempty"`
		Nonce    string `json:"nonce,omitempty"`
		Post     int64  `json:"post,omitempty"`
	}
	if json.Unmarshal(raw, &cmd) != nil {
		writeError(w, 400, "invalid group")
		return
	}
	switch cmd.Action {
	case "lobbies":
		cmd.Channel = ""
	case "host_lobby", "join", "leave":
	default:
		writeError(w, 400, "invalid group")
		return
	}
	rec := httptest.NewRecorder()
	if !l.Chat.ForwardCommunity(rec, r.Context(), account, `{"action":"lobbies"}`) {
		writeError(w, rec.Code, "group unavailable")
		return
	}
	var snap struct {
		Channels []struct {
			Name       string `json:"name"`
			Category   string `json:"category"`
			GroupWrite bool   `json:"group_write"`
			Private    bool   `json:"private"`
		} `json:"channels"`
		Lobbies []struct {
			ID       int64    `json:"id"`
			Channel  string   `json:"channel"`
			Body     string   `json:"body"`
			Host     string   `json:"host"`
			Capacity int      `json:"capacity"`
			Expires  string   `json:"expires"`
			Members  []string `json:"members"`
			Own      bool     `json:"own"`
			Joined   bool     `json:"joined"`
			Count    int      `json:"count"`
		} `json:"lobbies"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &snap) != nil {
		writeError(w, 503, "groups unavailable")
		return
	}
	writable := false
	channels := snap.Channels[:0]
	for _, c := range snap.Channels {
		if c.Category == "platforms" && !c.Private {
			channels = append(channels, c)
			if c.Name == cmd.Channel && c.GroupWrite {
				writable = true
			}
		}
	}
	snap.Channels = channels
	if cmd.Action == "lobbies" {
		writeJSON(w, 200, snap)
		return
	}
	allowed := cmd.Action == "host_lobby" && writable
	for _, room := range snap.Lobbies {
		if room.Channel == cmd.Channel && room.ID == cmd.Post && cmd.Post > 0 {
			allowed = cmd.Action == "join" || cmd.Action == "leave"
			break
		}
	}
	if !allowed {
		writeError(w, 403, "group unavailable")
		return
	}
	body, _ := json.Marshal(cmd)
	result := httptest.NewRecorder()
	if !l.Chat.ForwardCommunity(result, r.Context(), account, string(body)) {
		writeError(w, result.Code, "group unavailable")
		return
	}
	writeJSON(w, 200, struct{}{})
}
