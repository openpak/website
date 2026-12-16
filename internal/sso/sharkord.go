package sso

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// SharkordResolver maps a pairwise subject to an immutable account ID.
// The cache contains no credentials or authorization decisions. The caller
// must recheck the account and Community policy for every request.
func (p *Provider) SharkordResolver(home HomeDirectory) func(context.Context, string) string {
	var cache sync.Map
	return func(ctx context.Context, sub string) string {
		if p == nil || p.client.ID != "sharkord" || len(sub) != 43 || home == nil {
			return ""
		}
		if _, err := base64.RawURLEncoding.Strict().DecodeString(sub); err != nil {
			return ""
		}
		if id, ok := cache.Load(sub); ok {
			return id.(string)
		}
		seen := map[string]bool{}
		for after := ""; !seen[after] && ctx.Err() == nil; {
			seen[after] = true
			page, next, err := home.ActiveIDs(ctx, after)
			if err != nil {
				return ""
			}
			for _, id := range page {
				if id != "" && p.claims(Profile{ID: id})["sub"] == sub {
					cache.Store(sub, id)
					return id
				}
			}
			if next == "" {
				break
			}
			after = next
		}
		return ""
	}
}

type pendingAvatar struct {
	grant Grant
	until time.Time
}

// SharkordDirectory also supplies short-lived, consented picture tickets for
// pre-created members. Stock OIDC only imports pictures when creating a user.
func (p *Provider) SharkordDirectory(key string, home HomeDirectory, eligible func(context.Context, string) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if p == nil || p.client.ID != "sharkord" || len(key) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 {
			w.WriteHeader(401)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		d, err := p.snapshot(ctx, home, eligible, false)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		tickets := map[string]string{}
		allowed := map[string]bool{}
		for _, member := range d.Members {
			allowed[member.Subject] = true
		}
		p.avatarConsents.Range(func(k, v any) bool {
			a := v.(pendingAvatar)
			if !time.Now().Before(a.until) || !allowed[k.(string)] {
				p.avatarConsents.CompareAndDelete(k, v)
				return true
			}
			if p.pictures != nil {
				tickets[k.(string)] = p.pictures.issue(Grant{Client: p.client.ID, AccountID: a.grant.AccountID, SessionID: a.grant.SessionID})
			}
			return true
		})
		json.NewEncoder(w).Encode(map[string]any{"complete": true, "members": d.Members, "pictures": tickets})
	}
}
