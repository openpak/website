package sso

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Reviewer asks Fluxer for a fresh decision on the authenticated account.
// The socket is available only to the API and website containers.
func (p *Provider) Reviewer(socket string, eligible func(context.Context, string) (string, error)) func(context.Context, string) bool {
	return func(ctx context.Context, id string) bool {
		if p == nil || eligible == nil || !p.included(id) || !accountKey.MatchString(id) || !strings.HasPrefix(socket, "/") {
			return false
		}
		dir, err := os.Lstat(filepath.Dir(socket))
		if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
			return false
		}
		handle, err := eligible(ctx, id)
		if err != nil || handle == "" {
			return false
		}
		sub := p.claims(Profile{ID: id})["sub"].(string)
		req, err := http.NewRequestWithContext(ctx, "POST", "http://localhost/review", strings.NewReader(sub))
		if err != nil {
			return false
		}
		client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			}}}
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 204
	}
}
