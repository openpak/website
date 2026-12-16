package sso

import (
	"context"
	"encoding/base64"
	"sync"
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
