package sso

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
)

// NativeBridge is private to the Fluxer server process. Never mount it on
// the website router. Only verified issuer subjects are valid addresses.
type NativeBridge struct {
	SwitchLinks       core.Links
	Lobbies           func(context.Context, string, func(string) string) (any, error)
	Calendar          fs.FS
	CompanionAlert    func(context.Context, string) error
	RecentPictures    func(context.Context) []string
	PresetPNG         func(string) ([]byte, error)
	SetPicture        func(context.Context, string, string) error
	SwitchEligibility func(context.Context, string) (handle, stage string, err error)
	SwitchProfile     func(context.Context, string) (string, string)
	SwitchTheme       func(context.Context, string) any
	exchange          http.Handler
	Provider          *Provider
	Home              HomeDirectory
	Eligible          func(context.Context, string) (string, error)
	mu                sync.RWMutex
	index             map[string]string
	until             time.Time
	refresh           sync.Mutex
}

// WarmDirectory builds the same verified index as a private directory read.
// It does not enroll anyone in Fluxer or restore any previous snapshot.
func (b *NativeBridge) WarmDirectory(ctx context.Context) error {
	b.refresh.Lock()
	defer b.refresh.Unlock()
	// A normal sync may have reached the socket first.
	b.mu.RLock()
	fresh := time.Now().Before(b.until)
	b.mu.RUnlock()
	if fresh {
		return nil
	}
	_, err := b.readDirectory(ctx)
	return err
}

func (b *NativeBridge) directory(ctx context.Context) (*Directory, error) {
	b.refresh.Lock()
	defer b.refresh.Unlock()
	return b.readDirectory(ctx)
}

// Caller holds refresh until publication.
func (b *NativeBridge) readDirectory(ctx context.Context) (*Directory, error) {
	next := map[string]string{}
	d, err := b.Provider.snapshot(ctx, b.Home, false, func(ctx context.Context, id string) (string, error) {
		if !b.Provider.included(id) {
			return "", nil
		}
		handle, e := b.Eligible(ctx, id)
		if e == nil && handle != "" {
			sub := b.Provider.claims(Profile{ID: id})["sub"].(string)
			next[sub] = id
		}
		return handle, e
	})
	if err != nil {
		return nil, err
	}
	box, err := b.Provider.accessCipher()
	if err != nil {
		return nil, err
	}
	for i, m := range d.Members {
		d.Members[i].Reference = b64(box.Seal(nil, nil, []byte(next[m.Subject]), []byte(m.Subject)))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.index = next
	b.until = time.Now().Add(5 * time.Minute)
	b.mu.Unlock()
	return d, nil
}

// Only emit opaque subjects already present in this private snapshot.
// This is a scheduling hint. /picture still rechecks eligibility.
func (b *NativeBridge) recentSubjects(ctx context.Context, d *Directory) []string {
	if b.RecentPictures == nil || b.Provider.AvatarPNG == nil {
		return nil
	}
	allowed := make(map[string]bool, len(d.Members))
	for _, m := range d.Members {
		allowed[m.Subject] = true
	}
	var recent []string
	for _, id := range b.RecentPictures(ctx) {
		sub := b.Provider.claims(Profile{ID: id})["sub"].(string)
		if allowed[sub] {
			recent = append(recent, sub)
			delete(allowed, sub)
			if len(recent) == 20 {
				break
			}
		}
	}
	return recent
}

type nativeRequest struct{ Actor, Peer, Action string }

var errDenied = errors.New("access denied")

func (b *NativeBridge) apply(ctx context.Context, q nativeRequest) (string, error) {
	b.mu.RLock()
	a := b.index[q.Actor]
	fresh := time.Now().Before(b.until)
	b.mu.RUnlock()
	if !fresh || !b.Provider.included(a) {
		return "", errDenied
	}
	if handle, err := b.Eligible(ctx, a); err != nil || handle == "" {
		return "", errDenied
	} else if q.Action == "member" && q.Peer == "" {
		return handle, nil
	}
	return "", errDenied
}

// WithExchange adds only server-to-server OIDC routes before serving.
func (b *NativeBridge) WithExchange(resolve Resolve) *NativeBridge {
	if resolve != nil && b.Provider != nil {
		mux := http.NewServeMux()
		b.Provider.registerExchange(mux, resolve)
		b.exchange = mux
	}
	return b
}

func (b *NativeBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	addr, unix := r.Context().Value(http.LocalAddrContextKey).(*net.UnixAddr)
	if r.URL.RawPath != "" || r.URL.RawQuery != "" || !unix || addr.Net != "unix" || b.Provider == nil || b.Home == nil || b.Eligible == nil {
		w.WriteHeader(403)
		return
	}
	if b.exchange != nil {
		switch r.Method + " " + r.URL.Path {
		case "GET /oidc/jwks", "GET /oidc/userinfo", "POST /oidc/token":
			b.exchange.ServeHTTP(w, r)
			return
		}
	}
	if r.Method != "POST" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var q nativeRequest
	limit := int64(1024)
	if r.URL.Path == "/set-picture" {
		limit = 6 << 20
	}
	if r.URL.Path == "/switch-profile" || r.URL.Path == "/switch-login" {
		limit = 17408
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	switch r.URL.Path {
	case "/switch-profile", "/switch-login":
		login := r.URL.Path == "/switch-login"
		homeAlerts := !login && q.Action == "home-alerts"
		if b.SwitchProfile == nil || (q.Actor == "") != login || (!homeAlerts && q.Action != "") || len(q.Peer) == 0 || len(q.Peer) > 16384 {
			w.WriteHeader(403)
			return
		}
		account, link := b.SwitchProfile(ctx, q.Peer)
		// Record only fixed stages. The public response stays identical.
		refuse := func(stage string) {
			log.Printf("Community Switch verification refused stage=%s", stage)
			w.WriteHeader(http.StatusForbidden)
		}
		if account == "" || link == "" {
			refuse("profile")
			return
		}
		if login {
			q.Actor = b.Provider.claims(Profile{ID: account})["sub"].(string)
		}
		b.mu.RLock()
		match := b.index[q.Actor] == account
		fresh := time.Now().Before(b.until)
		b.mu.RUnlock()
		switch {
		case !fresh:
			refuse("stale")
			return
		case !match && !login:
			refuse("binding")
			return
		case !b.Provider.included(account):
			refuse("audience")
			return
		}
		// A first login may be absent from the snapshot because policy
		// excluded it. Check live policy before attributing a miss to sync.
		var handle, stage string
		var err error
		if !match && b.SwitchEligibility != nil {
			handle, stage, err = b.SwitchEligibility(ctx, account)
		} else {
			handle, err = b.Eligible(ctx, account)
		}
		if err != nil {
			refuse("policy-unavailable")
			return
		}
		if handle == "" {
			switch stage {
			case "audience", "account", "handle", "birthday", "age", "supervision":
				refuse(stage)
			default:
				refuse("eligibility")
			}
			return
		}
		if !match {
			refuse("enrollment")
			return
		}
		if login {
			digest := sha256.Sum256([]byte("switch-alert-link-v1\x00" + link))
			resp := map[string]any{"value": q.Actor, "link": hex.EncodeToString(digest[:])}
			if b.SwitchTheme != nil {
				if theme := b.SwitchTheme(ctx, account); theme != nil {
					resp["theme"] = theme
				}
			}
			json.NewEncoder(w).Encode(resp)
			return
		}
		// Keep the account and link identifiers out of the community database.
		if homeAlerts {
			digest := sha256.Sum256([]byte("switch-alert-link-v1\x00" + link))
			json.NewEncoder(w).Encode(map[string]string{"value": hex.EncodeToString(digest[:])})
			return
		}
		digest := sha256.Sum256([]byte("switch-profile-v1\x00" + q.Actor + "\x00" + link))
		json.NewEncoder(w).Encode(map[string]string{"value": hex.EncodeToString(digest[:])})
	case "/directory":
		if q != (nativeRequest{}) {
			w.WriteHeader(400)
			return
		}
		d, err := b.directory(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(struct {
			*Directory
			CompanionAlerts bool     `json:"companionAlerts,omitempty"`
			RecentPictures  []string `json:"recentPictures,omitempty"`
		}{d, b.CompanionAlert != nil, b.recentSubjects(ctx, d)})
	case "/companion-alert":
		// The adapter decides whether the latest DM is unread and unmuted.
		// Never accept text, links, device tokens or an OpenPak account ID.
		b.mu.RLock()
		recipient := b.index[q.Actor]
		fresh := time.Now().Before(b.until)
		b.mu.RUnlock()
		if b.CompanionAlert == nil || !fresh || recipient == "" || q.Peer != "" || q.Action != "" || !b.Provider.included(recipient) {
			w.WriteHeader(403)
			return
		}
		ctx, stop := context.WithTimeout(ctx, 6*time.Second)
		defer stop()
		if handle, err := b.Eligible(ctx, recipient); err != nil || handle == "" {
			w.WriteHeader(403)
			return
		}
		if err := b.CompanionAlert(ctx, recipient); err != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "/picture", "/set-picture":
		// Serve one eligible member's public picture, never a caller-supplied URL.
		b.mu.RLock()
		id := b.index[q.Actor]
		fresh := time.Now().Before(b.until)
		b.mu.RUnlock()
		if q.Peer != "" || (r.URL.Path == "/picture" && q.Action != "" && (q.Action != "preset" || b.PresetPNG == nil)) || !fresh || !b.Provider.included(id) || b.Provider.AvatarPNG == nil {
			w.WriteHeader(403)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if handle, err := b.Eligible(ctx, id); err != nil || handle == "" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/set-picture" {
			if b.SetPicture == nil || q.Action == "" {
				w.WriteHeader(403)
				return
			}
			if err := b.SetPicture(ctx, id, q.Action); err != nil {
				w.WriteHeader(422)
				return
			}
			json.NewEncoder(w).Encode(map[string]bool{"saved": true})
			return
		}
		var data []byte
		var err error
		if q.Action == "preset" {
			data, err = b.PresetPNG(id)
		} else {
			data, err = b.Provider.AvatarPNG(ctx, id)
		}
		if err != nil || len(data) > 300*1024 || http.DetectContentType(data) != "image/png" {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]string{"sub": q.Actor, "openpak_avatar_png": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)})
	case "/switch-playing":
		// Only a live link digest supplied over the private console socket
		// can resolve a currently eligible member. Never return account IDs.
		if b.SwitchLinks == nil || q.Actor != "" || q.Peer == "" || len(q.Action) != 64 {
			w.WriteHeader(403)
			return
		}
		sub := b.Provider.claims(Profile{ID: q.Peer})["sub"].(string)
		b.mu.RLock()
		match := b.index[sub] == q.Peer && time.Now().Before(b.until)
		b.mu.RUnlock()
		if !match || !b.Provider.included(q.Peer) {
			w.WriteHeader(403)
			return
		}
		link, err := b.SwitchLinks.ActiveLinkByAccount(ctx, "switch", q.Peer)
		digest := sha256.Sum256([]byte("switch-alert-link-v1\x00" + link.LinkID))
		if err != nil || link.LinkID == "" || hex.EncodeToString(digest[:]) != q.Action {
			w.WriteHeader(403)
			return
		}
		if handle, err := b.Eligible(ctx, q.Peer); err != nil || handle == "" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": sub})
	case "/switch-match":
		// Never translate account IDs to subjects for callers. Confirm only
		// a known pair from the current eligible directory.
		b.mu.RLock()
		match := q.Actor != "" && q.Peer != "" && q.Action == "" && b.index[q.Actor] == q.Peer && time.Now().Before(b.until)
		b.mu.RUnlock()
		if !match || !b.Provider.included(q.Peer) {
			w.WriteHeader(403)
			return
		}
		if handle, err := b.Eligible(ctx, q.Peer); err != nil || handle == "" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": "allow"})
	case "/access":
		if q.Action != "" {
			w.WriteHeader(400)
			return
		}
		value, err := b.access(ctx, q.Actor, q.Peer)
		if err != nil {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	case "/lobbies":
		b.mu.RLock()
		actor := b.index[q.Actor]
		fresh := time.Now().Before(b.until)
		b.mu.RUnlock()
		if b.Lobbies == nil || !fresh || actor == "" || q.Peer != "" || q.Action != "" || !b.Provider.included(actor) {
			w.WriteHeader(403)
			return
		}
		if handle, err := b.Eligible(ctx, actor); err != nil || handle == "" {
			w.WriteHeader(403)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		result, err := b.Lobbies(ctx, actor, func(id string) string {
			if !b.Provider.included(id) {
				return ""
			}
			if handle, e := b.Eligible(ctx, id); e != nil || handle == "" {
				return ""
			}
			return b.Provider.claims(Profile{ID: id})["sub"].(string)
		})
		if err != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(result)
	case "/squad-calendar":
		if b.Calendar == nil || q != (nativeRequest{}) {
			w.WriteHeader(403)
			return
		}
		f, err := b.Calendar.Open("calendar.json")
		if err != nil {
			w.WriteHeader(503)
			return
		}
		defer f.Close()
		const limit = 2 << 20
		data, err := io.ReadAll(io.LimitReader(f, limit))
		if err != nil || len(data) >= limit || !json.Valid(data) {
			w.WriteHeader(503)
			return
		}
		w.Write(data)
	case "/squad-pair", "/switch-avatar":
		// Never disclose the direction of a block or either account ID.
		b.mu.RLock()
		a, peer := b.index[q.Actor], b.index[q.Peer]
		fresh := time.Now().Before(b.until)
		b.mu.RUnlock()
		if !fresh || q.Action != "" || a == "" || peer == "" || a == peer ||
			!b.Provider.included(a) || !b.Provider.included(peer) {
			w.WriteHeader(403)
			return
		}
		for _, id := range []string{a, peer} {
			if handle, err := b.Eligible(ctx, id); err != nil || handle == "" {
				w.WriteHeader(403)
				return
			}
		}
		rel, err := b.Home.Relationship(ctx, a, peer)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		value := "deny"
		switch rel {
		case core.RelNone, core.RelPendingIncoming, core.RelPendingOutgoing, core.RelFriends:
			value = "allow"
		}
		if r.URL.Path == "/switch-avatar" {
			if value != "allow" || b.SwitchLinks == nil {
				w.WriteHeader(403)
				return
			}
			link, err := b.SwitchLinks.ActiveLinkByAccount(ctx, "switch", peer)
			value = ""
			if err == nil && link.LinkID != "" {
				value = link.SubjectID
			}
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	case "/relationship":
		value, err := b.apply(ctx, q)
		if err != nil {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	default:
		w.WriteHeader(404)
	}
}
