// Package chat talks to the chat service's internal API on behalf of a
// signed-in account. The website decides who the account is; the service
// holds the messages and applies the friendship rule. The same shape as the
// saves client, because it is the same relationship between two services.
package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	OnPrivateMessage func(ctx context.Context, author, room string, id int64, body string, members []string)

	OnGroup           func(string, []string)
	CommunityBackend  *Client
	CommunityEligible func(context.Context, string) bool
	OnDelivered       func(recipient string)
	OnStored          func(from, to string)
	BaseURL           string // e.g. http://openpak-chat:20130
	Key               string
	HTTP              *http.Client
}

// New returns nil when the service is not configured; every method on a nil
// client answers ErrUnavailable so the pages can say so instead of failing.
func New(baseURL, key string) *Client {
	if baseURL == "" {
		return nil
	}
	return &Client{BaseURL: baseURL, Key: key, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

var ErrGroupUnavailable = fmt.Errorf("group unavailable")
var ErrUnavailable = fmt.Errorf("chat service not configured")

type Message struct {
	Filename string `json:"filename,omitempty"`

	ReplyTo            int64    `json:"reply_to,omitempty"`
	Pinned             bool     `json:"pinned,omitempty"`
	Unread             bool     `json:"unread,omitempty"`
	Revision           int64    `json:"revision,omitempty"`
	Edited             bool     `json:"edited,omitempty"`
	Deleted            bool     `json:"deleted,omitempty"`
	SenderReactions    []string `json:"sender_reactions,omitempty"`
	RecipientReactions []string `json:"recipient_reactions,omitempty"`
	SenderReaction     string   `json:"sender_reaction,omitempty"`
	RecipientReaction  string   `json:"recipient_reaction,omitempty"`
	ID                 int64    `json:"id"`
	From               string   `json:"from_account"`
	To                 string   `json:"to_account"`
	Kind               string   `json:"kind"`
	Body               string   `json:"body"`
	SentAtUnix         int64    `json:"sent_at_unix"`
}

func (m Message) SentAt() time.Time { return time.Unix(m.SentAtUnix, 0) }

type Conversation struct {
	Unread int     `json:"unread"`
	Peer   string  `json:"peer"`
	Newest Message `json:"newest"`
}

func (c *Client) call(ctx context.Context, method, path string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-Internal-Key", c.Key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 && strings.HasSuffix(path, "/groups") {
		return ErrGroupUnavailable
	}
	if resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("chat service: %s: %s", resp.Status, string(detail))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) Conversations(ctx context.Context, account string) ([]Conversation, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	var wire struct {
		Conversations []struct {
			Unread int     `json:"unread"`
			Peer   string  `json:"peer"`
			Newest Message `json:"newest"`
		} `json:"conversations"`
	}
	if err := c.call(ctx, http.MethodGet, "/internal/accounts/"+account+"/conversations", nil, &wire); err != nil {
		return nil, err
	}
	out := []Conversation{}
	for _, w := range wire.Conversations {
		out = append(out, Conversation{Unread: w.Unread, Peer: w.Peer, Newest: w.Newest})
	}
	return out, nil
}

func (c *Client) History(ctx context.Context, account, peer string, after int64) ([]Message, error) {
	return c.HistoryMode(ctx, account, peer, after, false)
}
func (c *Client) DirectLine(ctx context.Context, owner, peer string, id int64) (Message, bool) {
	var out struct {
		Messages []Message `json:"messages"`
	}
	if id < 1 || c == nil {
		return Message{}, false
	}
	path := "/internal/accounts/" + url.PathEscape(owner) + "/messages/" + url.PathEscape(peer) + "?limit=1&after=" + strconv.FormatInt(id-1, 10)
	if c.call(ctx, http.MethodGet, path, nil, &out) != nil || len(out.Messages) == 0 {
		return Message{}, false
	}
	m := out.Messages[0]
	return m, m.ID == id && m.From == peer && m.To == owner && !m.Deleted
}

func (c *Client) HistoryMode(ctx context.Context, account, peer string, after int64, sync bool) ([]Message, error) {
	suffix := ""
	if sync {
		suffix = "&sync=1"
	}
	if c == nil {
		return nil, ErrUnavailable
	}
	var wire struct {
		Messages []Message `json:"messages"`
	}
	if err := c.call(ctx, http.MethodGet, "/internal/accounts/"+account+"/messages/"+url.PathEscape(peer)+"?after="+strconv.FormatInt(after, 10)+suffix, nil, &wire); err != nil {
		return nil, err
	}
	out := []Message{}
	out = append(out, wire.Messages...)
	return out, nil
}

// EraseAccount deletes every message the account sent or received (account
// erasure, after the grace period). Idempotent.
func (c *Client) EraseAccount(ctx context.Context, account string) error {
	if c == nil {
		return ErrUnavailable
	}
	return c.call(ctx, http.MethodDelete, "/internal/accounts/"+url.PathEscape(account)+"/messages", nil, nil)
}

// Send posts one message; the service announces it to the recipient's
// adapters. dedup may be empty from the website (a form post is its own
// dedup); adapters supply one.
func (c *Client) Send(ctx context.Context, account, peer, body, dedup string) (Message, error) {
	return c.SendReply(ctx, account, peer, body, dedup, 0)
}

func (c *Client) SendReply(ctx context.Context, account, peer, body, dedup string, replyTo int64) (Message, error) {
	return c.SendFile(ctx, account, peer, body, dedup, replyTo, "", nil)
}
func (c *Client) SendFile(ctx context.Context, account, peer, body, dedup string, replyTo int64, filename string, attachment []byte) (Message, error) {
	if c == nil {
		return Message{}, ErrUnavailable
	}
	data := map[string]any{"body": body, "dedup_key": dedup}
	if filename != "" || attachment != nil {
		data["filename"] = filename
		data["attachment"] = attachment
	}
	if replyTo > 0 {
		data["reply_to"] = replyTo
	}
	payload, _ := json.Marshal(data)
	var wire struct {
		Message   Message `json:"message"`
		Duplicate bool    `json:"duplicate"`
	}
	if err := c.call(ctx, http.MethodPost, "/internal/accounts/"+account+"/messages/"+peer, bytes.NewReader(payload), &wire); err != nil {
		return Message{}, err
	}
	if !wire.Duplicate && wire.Message.ID > 0 && wire.Message.To == peer {
		if c.OnStored != nil {
			c.OnStored(account, peer)
		}
		if c.OnPrivateMessage != nil && wire.Message.From == account && !wire.Message.Deleted {
			c.OnPrivateMessage(ctx, account, "", wire.Message.ID, wire.Message.Body, []string{peer})
		}
		if c.OnDelivered != nil {
			c.OnDelivered(peer)
		}
	}
	return wire.Message, nil
}

// Healthy asks the service's /healthz, for the admin monitor. A short deadline of its own:
// the client's timeout is generous for slow reads, and a health check that waits that long is
// not answering the question.
func (c *Client) Healthy(ctx context.Context) error {
	if c == nil {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", resp.Status)
	}
	return nil
}

func (c *Client) Change(ctx context.Context, account, peer string, id int64, action, value string) (Message, error) {
	if c == nil {
		return Message{}, ErrUnavailable
	}
	if id < 1 || peer == "" || peer == "." || peer == ".." {
		return Message{}, fmt.Errorf("invalid conversation")
	}
	data, err := json.Marshal(map[string]string{"action": action, "value": value})
	if err != nil {
		return Message{}, err
	}
	var m Message
	path := "/internal/accounts/" + url.PathEscape(account) + "/messages/" + url.PathEscape(peer) + "/" + strconv.FormatInt(id, 10)
	if err = c.call(ctx, http.MethodPost, path, bytes.NewReader(data), &m); err != nil {
		return Message{}, err
	}
	if action == "edit" && c.OnPrivateMessage != nil && m.From == account && m.To == peer && m.ID == id && !m.Deleted {
		c.OnPrivateMessage(ctx, account, "", id, m.Body, []string{peer})
	}
	if c.OnStored != nil {
		c.OnStored(account, peer)
	}
	return m, nil
}

func (c *Client) Read(ctx context.Context, account, peer string, through int64) error {
	if c == nil {
		return ErrUnavailable
	}
	if through < 1 || peer == "" || peer == "." || peer == ".." {
		return fmt.Errorf("invalid position")
	}
	data, _ := json.Marshal(map[string]int64{"through": through})
	return c.call(ctx, http.MethodPost, "/internal/accounts/"+url.PathEscape(account)+"/read/"+url.PathEscape(peer), bytes.NewReader(data), nil)
}
