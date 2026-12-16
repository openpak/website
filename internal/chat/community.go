package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ForwardCommunity binds both transports to their verified principal. No
// account or staff identity is accepted from a command body.
func (c *Client) ForwardCommunity(w http.ResponseWriter, ctx context.Context, account string, cmd string) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) {
		http.Error(w, "Community unavailable", 403)
		return false
	}
	if len(cmd) > 1500000 || !json.Valid([]byte(cmd)) {
		http.Error(w, "Invalid command", 400)
		return false
	}
	rooms := roomBindings()
	if len(rooms) > 0 {
		var target struct{ Action, Channel string }
		if json.Unmarshal([]byte(cmd), &target) != nil {
			http.Error(w, "Invalid command", 400)
			return false
		}
		if target.Channel == "" {
			target.Channel = "updates"
		}
		if target.Action == "send" && rooms[target.Channel] != "" {
			http.Error(w, "Post in OpenVerse", 403)
			return false
		}
	}
	enroll := c.CommunityBackend != nil && os.Getenv("COMMUNITY_OPEN_ENROLLMENT") == "1"
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/community", strings.NewReader(cmd))
	if err != nil {
		http.Error(w, "Community unavailable", 503)
		return false
	}
	if enroll {
		req.Header.Set("X-Community-Enroll", "member")
	}
	req.Header.Set("X-Internal-Key", c.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		http.Error(w, "Community unavailable", 503)
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		status := 503
		if res.StatusCode == 400 || res.StatusCode == 403 {
			status = res.StatusCode
		}
		http.Error(w, "Community unavailable", status)
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(rooms) == 0 {
		_, err = io.Copy(w, io.LimitReader(res.Body, 2<<20))
		return err == nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err == nil {
		data, err = projectRooms(data, rooms)
	}
	if err != nil {
		http.Error(w, "Community unavailable", 503)
		return false
	}
	w.Write(data)
	return true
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

type Activity struct {
	Scopes []string `json:"activity_scopes"`
	Events []struct {
		Action, Channel string
		At              time.Time
	} `json:"activity"`
}

func (c *Client) StaffActivity(ctx context.Context, account string) (Activity, bool) {
	var a Activity
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) || !c.readSnapshot(ctx, account, "activity", "logs", &a) || len(a.Scopes) == 0 {
		return Activity{}, false
	}
	return a, true
}

func (c *Client) readSnapshot(ctx context.Context, account, action, slug string, dest any) bool {
	cmd, _ := json.Marshal(map[string]string{"action": action, "channel": slug})
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/community", strings.NewReader(string(cmd)))
	if err != nil {
		return false
	}
	req.Header.Set("X-Internal-Key", c.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(dest) == nil
}
func (c *Client) channelAccess(ctx context.Context, account, slug string) (channelAccess, bool) {
	var access struct {
		Channels []channelAccess
	}
	if !c.readSnapshot(ctx, account, "list", slug, &access) {
		return channelAccess{}, false
	}
	for _, ch := range access.Channels {
		if ch.Name == slug {
			return ch, true
		}
	}
	return channelAccess{}, false
}

// CommunityRole projects only public staff badges from the actor's own snapshot.
func (c *Client) CommunityRole(ctx context.Context, id string) string {
	var v struct{ Roles []string }
	if c.HTTP != nil || c.CommunityBackend != nil {
		if c.readSnapshot(ctx, id, "list", "updates", &v) {
			for _, role := range []string{"admin", "moderator", "developer"} {
				for _, r := range v.Roles {
					if r == role {
						return r
					}
				}
			}
		}
	}
	return "member"
}

func (c *Client) CanReadChannel(ctx context.Context, id, slug string) bool {
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, id) {
		return false
	}
	ch, ok := c.channelAccess(ctx, id, slug)
	return ok && ch.History
}

// StaffRoles reads only the Community backend. The response is private to
// the website and account identifiers must never leave the identity boundary.
func (c *Client) StaffRoles(ctx context.Context) (map[string][]string, error) {
	if c == nil || c.CommunityBackend == nil || c.CommunityEligible == nil {
		return nil, ErrUnavailable
	}
	b := c.CommunityBackend
	if b.HTTP == nil || b.Key == "" || b.BaseURL == "" {
		return nil, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, "GET", b.BaseURL+"/internal/community/staff-roles", nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("X-Internal-Key", b.Key)
	client := *b.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	var staff map[string][]string
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 || err != nil || len(data) >= 1<<20 || json.Unmarshal(data, &staff) != nil || staff == nil {
		return nil, ErrUnavailable
	}
	for id := range staff {
		if id == "" || !c.CommunityEligible(ctx, id) {
			delete(staff, id)
		}
	}
	return staff, ctx.Err()
}
