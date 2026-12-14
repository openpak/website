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
	rooms := roomBindings()
	if len(rooms) > 0 {
		var target struct{ Action, Channel string }
		if json.Unmarshal([]byte(cmd), &target) != nil {
			http.Error(w, "Invalid command", 400)
			return
		}
		if target.Channel == "" {
			target.Channel = "updates"
		}
		if target.Action == "send" && rooms[target.Channel] != "" {
			http.Error(w, "Post in OpenVerse", 403)
			return
		}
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
	if len(rooms) == 0 {
		_, _ = io.Copy(w, io.LimitReader(res.Body, 2<<20))
		return
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err == nil {
		data, err = projectRooms(data, rooms)
	}
	if err != nil {
		http.Error(w, "Community unavailable", 503)
		return
	}
	w.Write(data)
}

// Ticket access follows the live channel policy, including pilot eligibility.
func (c *Client) CanManageTickets(ctx context.Context, account string) bool {
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) {
		return false
	}
	ch, ok := c.channelAccess(ctx, account, "tickets")
	return ok && ch.Private && ch.History && ch.Manage
}

type channelAccess struct {
	Name                            string
	Private, History, Manage, Write bool
}

func (c *Client) channelAccess(ctx context.Context, account, slug string) (channelAccess, bool) {
	cmd, _ := json.Marshal(map[string]string{"action": "list", "channel": slug})
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/community", strings.NewReader(string(cmd)))
	if err != nil {
		return channelAccess{}, false
	}
	req.Header.Set("X-Internal-Key", c.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return channelAccess{}, false
	}
	defer res.Body.Close()
	var access struct {
		Channels []channelAccess
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&access) != nil {
		return channelAccess{}, false
	}
	for _, ch := range access.Channels {
		if ch.Name == slug {
			return ch, true
		}
	}
	return channelAccess{}, false
}
