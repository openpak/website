package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ForwardCommunity binds both transports to their verified principal. No
// account or staff identity is accepted from a command body.
func (c *Client) ForwardCommunity(w http.ResponseWriter, ctx context.Context, account string, cmd string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) {
		http.Error(w, "Community unavailable", 403)
		return
	}
	if len(cmd) > 1500000 || !json.Valid([]byte(cmd)) {
		http.Error(w, "Invalid command", 400)
		return
	}
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/community", strings.NewReader(cmd))
	if err != nil {
		http.Error(w, "Community unavailable", 503)
		return
	}
	req.Header.Set("X-Internal-Key", c.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		http.Error(w, "Community unavailable", 503)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		status := 503
		if res.StatusCode == 400 || res.StatusCode == 403 {
			status = res.StatusCode
		}
		http.Error(w, "Community unavailable", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, io.LimitReader(res.Body, 2<<20))
}
