package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	if len(cmd) > 6<<20 || !json.Valid([]byte(cmd)) {
		http.Error(w, "Invalid command", 400)
		return false
	}
	rooms := roomBindings()
	readOnly := os.Getenv("WEBSITE_COMMUNITY_ROOMS_READ_ONLY") == "true"
	if len(rooms) > 0 || readOnly {
		var target struct{ Action, Channel string }
		if json.Unmarshal([]byte(cmd), &target) != nil {
			http.Error(w, "Invalid command", 400)
			return false
		}
		// Retain history, safety reports, appeals and deletion during the archive window.
		if readOnly {
			switch target.Action {
			case "send", "like", "pin", "join", "host_lobby":
				http.Error(w, "Community rooms are read-only", http.StatusForbidden)
				return false
			}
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
		_, err = io.Copy(w, io.LimitReader(res.Body, 8<<20))
		return err == nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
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
	Category                        string
	Private, History, Manage, Write bool
}

// CommunityChannelInfo is the lightweight metadata returned from chat's live
// channel list so broadcast mentions and platform lookups stay server-driven.
type CommunityChannelInfo struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Private  bool   `json:"private"`
}

// CommunityChannels returns the live community channels visible to account.
func (c *Client) CommunityChannels(ctx context.Context, account string) []CommunityChannelInfo {
	if c == nil || account == "" {
		return nil
	}
	var snap struct {
		Channels []CommunityChannelInfo `json:"channels"`
	}
	if !c.readSnapshot(ctx, account, "list", "updates", &snap) {
		return nil
	}
	return snap.Channels
}

type Activity struct {
	Scopes []string `json:"activity_scopes"`
	Events []struct {
		Action  string    `json:"action"`
		Channel string    `json:"channel"`
		At      time.Time `json:"at"`
		Actor   string    `json:"actor,omitempty"`
		Subject string    `json:"subject,omitempty"`
		Post    int64     `json:"post,omitempty"`
		Detail  string    `json:"detail,omitempty"`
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
	return c.readSnapshotCmd(ctx, account, map[string]any{"action": action, "channel": slug}, dest)
}

func (c *Client) readSnapshotCmd(ctx context.Context, account string, cmd map[string]any, dest any) bool {
	raw, err := json.Marshal(cmd)
	if err != nil {
		return false
	}
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	if c == nil || c.HTTP == nil || c.BaseURL == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/community", bytes.NewReader(raw))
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

// CommunityPost loads a single chat-backed community channel post as seen by
// account so mention read-back enforces channel access and non-removed status.
func (c *Client) CommunityPost(ctx context.Context, account, channel string, postID int64) (body, author string, ok bool) {
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) || channel == "" || postID < 1 {
		return "", "", false
	}
	var snap struct {
		Channels []channelAccess
		Posts    []struct {
			ID     int64
			Author string
			Body   string
		}
	}
	if !c.readSnapshotCmd(ctx, account, map[string]any{
		"action":  "list",
		"channel": channel,
		"before":  postID + 1,
	}, &snap) {
		return "", "", false
	}
	var readable bool
	for _, ch := range snap.Channels {
		if ch.Name == channel && ch.History {
			readable = true
			break
		}
	}
	if !readable {
		return "", "", false
	}
	for _, p := range snap.Posts {
		if p.ID == postID {
			return p.Body, p.Author, true
		}
	}
	return "", "", false
}

// CommunityAnnouncement loads an official Pakka bulletin announcement from
// #updates as seen by account.
func (c *Client) CommunityAnnouncement(ctx context.Context, account, key string, revision int) (title, body string, ok bool) {
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) || key == "" {
		return "", "", false
	}
	var snap struct {
		Channels      []channelAccess
		Announcements []struct {
			Key      string
			Revision int
			Title    string
			Body     string
		}
	}
	if !c.readSnapshot(ctx, account, "list", "updates", &snap) {
		return "", "", false
	}
	var readable bool
	for _, ch := range snap.Channels {
		if ch.Name == "updates" && ch.History {
			readable = true
			break
		}
	}
	if !readable {
		return "", "", false
	}
	for _, a := range snap.Announcements {
		if a.Key == key && (revision == 0 || a.Revision == revision) {
			return a.Title, a.Body, true
		}
	}
	return "", "", false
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

// CommunityRoster fetches enrolled community members and their public role badge.
func (c *Client) CommunityRoster(ctx context.Context) map[string]string {
	if c == nil {
		return nil
	}
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	if c.HTTP == nil || c.BaseURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/internal/community/roster", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("X-Internal-Key", c.Key)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil
	}
	var out map[string]string
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out) != nil {
		return nil
	}
	return out
}

// EnrollCommunity batch-enrolls eligible accounts in the Community chat backend.
func (c *Client) EnrollCommunity(ctx context.Context, accounts ...string) error {
	if c == nil || len(accounts) == 0 {
		return nil
	}
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	if c.HTTP == nil || c.BaseURL == "" {
		return nil
	}
	payload, err := json.Marshal(struct {
		Accounts []string `json:"accounts"`
	}{Accounts: accounts})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/community/enroll", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("X-Internal-Key", c.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("chat enroll status %d", res.StatusCode)
	}
	return nil
}

// ModerationAction mirrors chat's profile moderation timeline row.
type ModerationAction struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Hours  int       `json:"hours,omitempty"`
	Reason string    `json:"reason,omitempty"`
	Actor  string    `json:"actor,omitempty"`
}

// MemberModerationInfo is returned by GET /internal/community/members/{account}.
type MemberModerationInfo struct {
	AccountID       string             `json:"account_id"`
	Enrolled        bool               `json:"enrolled"`
	Roles           []string           `json:"roles"`
	Restricted      bool               `json:"restricted"`
	RestrictedUntil *time.Time         `json:"restricted_until,omitempty"`
	NoticesCount    int                `json:"notices_count"`
	WarningsCount   int                `json:"warnings_count"`
	RecentActions   []ModerationAction `json:"recent_actions"`
}

// MemberModeration fetches a member's Community roles, mute state, and moderation timeline.
func (c *Client) MemberModeration(ctx context.Context, accountID string) (MemberModerationInfo, bool) {
	if c == nil || accountID == "" {
		return MemberModerationInfo{}, false
	}
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	if c.HTTP == nil || c.BaseURL == "" {
		return MemberModerationInfo{}, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/internal/community/members/"+url.PathEscape(accountID), nil)
	if err != nil {
		return MemberModerationInfo{}, false
	}
	req.Header.Set("X-Internal-Key", c.Key)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return MemberModerationInfo{}, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return MemberModerationInfo{}, false
	}
	var out MemberModerationInfo
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return MemberModerationInfo{}, false
	}
	return out, true
}

// ModerateMember issues a warn, temporary mute (restrict), or lift (restore) via chat.
func (c *Client) ModerateMember(ctx context.Context, actorID, targetID, action string, hours int, reason string) (MemberModerationInfo, int, string, error) {
	if c == nil {
		return MemberModerationInfo{}, http.StatusServiceUnavailable, "Community unavailable", ErrUnavailable
	}
	if c.CommunityBackend != nil {
		c = c.CommunityBackend
	}
	if c.HTTP == nil || c.BaseURL == "" {
		return MemberModerationInfo{}, http.StatusServiceUnavailable, "Community unavailable", ErrUnavailable
	}
	payload, err := json.Marshal(struct {
		Actor  string `json:"actor"`
		Action string `json:"action"`
		Hours  int    `json:"hours,omitempty"`
		Reason string `json:"reason,omitempty"`
	}{
		Actor:  actorID,
		Action: action,
		Hours:  hours,
		Reason: reason,
	})
	if err != nil {
		return MemberModerationInfo{}, http.StatusBadRequest, "Invalid moderation request", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/community/members/"+url.PathEscape(targetID)+"/moderate", bytes.NewReader(payload))
	if err != nil {
		return MemberModerationInfo{}, http.StatusServiceUnavailable, "Community unavailable", err
	}
	req.Header.Set("X-Internal-Key", c.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return MemberModerationInfo{}, http.StatusServiceUnavailable, "Community unavailable", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error
		if msg == "" {
			msg = "Moderation action failed"
		}
		return MemberModerationInfo{}, res.StatusCode, msg, fmt.Errorf("chat moderate status %d: %s", res.StatusCode, msg)
	}
	var out MemberModerationInfo
	if err := json.Unmarshal(raw, &out); err != nil {
		return MemberModerationInfo{}, http.StatusBadGateway, "Invalid community response", err
	}
	return out, http.StatusOK, "", nil
}

// ManagedStaffStreams checks live channel rules, including individual denies.
func (c *Client) ManagedStaffStreams(ctx context.Context, account string) map[string]bool {
	var snap struct{ Channels []channelAccess }
	if !c.readSnapshot(ctx, account, "list", "updates", &snap) {
		return nil
	}
	allowed := map[string]bool{}
	for _, ch := range snap.Channels {
		if ch.Private && ch.History && ch.Manage {
			allowed[ch.Name] = true
		}
	}
	if !allowed["logs"] {
		return nil
	}
	return allowed
}

func staffSender(roles []string) bool {
	for _, r := range roles {
		if r == "admin" || r == "developer" || r == "moderator" {
			return true
		}
	}
	return false
}

// ChannelDraftContext reads the original post and preceding visible messages
// as the requester, never accepting message text from a client.
func (c *Client) ChannelDraftContext(ctx context.Context, account, channel string, id int64) (string, []string, bool) {
	if c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) || id <= 0 || id+1 < 0 || channel == "" {
		return "", nil, false
	}
	var snap struct {
		Roles    []string
		Channels []channelAccess
		Posts    []struct {
			ID   int64
			Body string
		}
	}
	if !c.readSnapshotCmd(ctx, account, map[string]any{"action": "list", "channel": channel, "before": id + 1}, &snap) || !staffSender(snap.Roles) {
		return "", nil, false
	}
	for _, ch := range snap.Channels {
		if ch.Name != channel || !ch.History || !ch.Write {
			continue
		}
		var previous []string
		for _, p := range snap.Posts {
			if p.ID == id && strings.TrimSpace(p.Body) != "" {
				return p.Body, previous[max(0, len(previous)-8):], true
			}
			if p.ID < id {
				v := []rune(p.Body)
				previous = append(previous, string(v[:min(len(v), 400)]))
			}
		}
	}
	return "", nil, false
}
