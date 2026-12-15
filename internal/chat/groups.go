package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

type GroupCommand struct {
	Filename   string `json:"filename,omitempty"`
	Attachment []byte `json:"attachment,omitempty"`

	Message int64    `json:"message,omitempty"`
	ReplyTo int64    `json:"reply_to,omitempty"`
	Emoji   string   `json:"emoji,omitempty"`
	Pins    bool     `json:"pins,omitempty"`
	Query   string   `json:"query,omitempty"`
	Target  string   `json:"target,omitempty"`
	Action  string   `json:"action"`
	Room    string   `json:"room"`
	Title   string   `json:"title"`
	Invite  []string `json:"invite"`
	Body    string   `json:"body"`
	Nonce   string   `json:"nonce"`
	Before  int64    `json:"before"`
	Through int64    `json:"through"`
	Muted   bool     `json:"muted"`
}
type GroupSummary struct {
	ID          string `json:"id"`
	Owner       string `json:"owner,omitempty"`
	Title       string `json:"title,omitempty"`
	Joined      bool   `json:"joined"`
	Mine        bool   `json:"mine"`
	Muted       bool   `json:"muted"`
	Unread      int    `json:"unread"`
	Latest      int64  `json:"latest,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`
}
type GroupLine struct {
	Filename string `json:"filename,omitempty"`

	Edited    bool           `json:"edited,omitempty"`
	Deleted   bool           `json:"deleted,omitempty"`
	Pinned    bool           `json:"pinned,omitempty"`
	ReplyTo   int64          `json:"reply_to,omitempty"`
	Preview   string         `json:"preview,omitempty"`
	Reactions map[string]int `json:"reactions,omitempty"`
	Mine      []string       `json:"mine,omitempty"`
	ID        int64          `json:"id"`
	Author    string         `json:"author"`
	Body      string         `json:"body"`
	At        time.Time      `json:"at"`
}

// Only the authenticated internal caller may see Notify. The gateway strips
// it before responding. Never return other invitees to a pending participant.
type GroupResult struct {
	Stored     int64  `json:"stored,omitempty"`
	Filename   string `json:"filename,omitempty"`
	Attachment []byte `json:"attachment,omitempty"`

	Owner    string         `json:"owner,omitempty"`
	Title    string         `json:"title,omitempty"`
	Pending  []string       `json:"pending,omitempty"`
	Room     string         `json:"room,omitempty"`
	Groups   []GroupSummary `json:"groups,omitempty"`
	Members  []string       `json:"members,omitempty"`
	Messages []GroupLine    `json:"messages,omitempty"`
	Notify   []string       `json:"notify,omitempty"`
}

func (c *Client) Group(ctx context.Context, a string, in GroupCommand) (GroupResult, error) {
	var out GroupResult
	if c == nil {
		return out, ErrUnavailable
	}
	data, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	if err = c.call(ctx, http.MethodPost, "/internal/accounts/"+url.PathEscape(a)+"/groups", bytes.NewReader(data), &out); err != nil {
		return GroupResult{}, err
	}
	if c.OnPrivateMessage != nil && len(out.Notify) > 0 && out.Room != "" && out.Room == in.Room {
		if in.Action == "send" && out.Stored > 0 {
			c.OnPrivateMessage(ctx, a, out.Room, out.Stored, in.Body, out.Notify)
		} else if in.Action == "edit" && in.Message > 0 {
			c.OnPrivateMessage(ctx, a, out.Room, in.Message, in.Body, out.Notify)
		}
	}
	out.Stored = 0
	if c.OnGroup != nil && len(out.Notify) > 0 {
		c.OnGroup(a, out.Notify)
	}
	out.Notify = nil
	return out, nil
}
