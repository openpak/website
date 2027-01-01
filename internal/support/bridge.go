package support

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/openpak/website/internal/store"
)

// TicketEvent describes a ticket lifecycle mutation sent from website to Pakka
// so the staff Discord forum stays in sync with /help, the app, and /admin/tickets.
type TicketEvent struct {
	Type          string              `json:"type"`   // "opened", "player_reply", "staff_reply", "updated"
	Source        string              `json:"source"` // "web", "app", "admin", "discord"
	Ticket        TicketEventTicket   `json:"ticket"`
	Message       *TicketEventMessage `json:"message,omitempty"`
	Actor         string              `json:"actor,omitempty"`
	NotifyDiscord string              `json:"notify_discord_user_id,omitempty"`
}

// TicketEventTicket is the wire summary of a store.Ticket.
type TicketEventTicket struct {
	ID                     int64     `json:"id"`
	AccountID              string    `json:"account_id"`
	DisplayName            string    `json:"display_name"`
	Subject                string    `json:"subject"`
	Category               string    `json:"category"`
	Status                 string    `json:"status"`
	Assignee               string    `json:"assignee"`
	DiscordUserID          string    `json:"discord_user_id,omitempty"`
	DiscordThreadID        string    `json:"discord_thread_id,omitempty"`
	DiscordHeaderMessageID string    `json:"discord_header_message_id,omitempty"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
	Messages               int       `json:"messages"`
}

// TicketEventMessage is the wire summary of one store.TicketMessage.
type TicketEventMessage struct {
	ID             int64     `json:"id"`
	TicketID       int64     `json:"ticket_id"`
	AuthorID       string    `json:"author_id"`
	Sender         string    `json:"sender,omitempty"`
	Staff          bool      `json:"staff"`
	Internal       bool      `json:"internal"`
	Body           string    `json:"body"`
	AttachmentName string    `json:"attachment_name,omitempty"`
	AttachmentType string    `json:"attachment_type,omitempty"`
	AttachmentSize int64     `json:"attachment_size,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// TicketBridge delivers ticket events to an external consumer (Pakka).
type TicketBridge interface {
	SendTicketEvent(ctx context.Context, ev TicketEvent) error
}

// TicketToEvent converts a store.Ticket to its wire representation.
func TicketToEvent(t store.Ticket) TicketEventTicket {
	return TicketEventTicket{
		ID:                     t.ID,
		AccountID:              t.AccountID,
		DisplayName:            t.DisplayName,
		Subject:                t.Subject,
		Category:               t.Category,
		Status:                 t.Status,
		Assignee:               t.Assignee,
		DiscordUserID:          t.DiscordUserID,
		DiscordThreadID:        t.DiscordThreadID,
		DiscordHeaderMessageID: t.DiscordHeaderMessageID,
		CreatedAt:              t.CreatedAt.UTC(),
		UpdatedAt:              t.UpdatedAt.UTC(),
		Messages:               t.Messages,
	}
}

// MessageToEvent converts a store.TicketMessage to its wire representation.
func MessageToEvent(m store.TicketMessage) *TicketEventMessage {
	sender := ""
	if m.Staff && !m.Internal {
		sender = "Pakka"
		if m.Sender != "" {
			sender = m.Sender
		}
	}
	return &TicketEventMessage{
		ID:             m.ID,
		TicketID:       m.TicketID,
		AuthorID:       m.AuthorID,
		Sender:         sender,
		Staff:          m.Staff,
		Internal:       m.Internal,
		Body:           m.Body,
		AttachmentName: m.Attachment.Name,
		AttachmentType: m.Attachment.ContentType,
		AttachmentSize: m.Attachment.Size,
		CreatedAt:      m.CreatedAt.UTC(),
	}
}

// PakkaBridge relays ticket events to Pakka's POST /v1/tickets/events endpoint.
type PakkaBridge struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
	Log     *slog.Logger
}

// NewPakkaBridge returns nil when baseURL is empty (bridge disabled).
func NewPakkaBridge(baseURL, key string, log *slog.Logger) *PakkaBridge {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil
	}
	return &PakkaBridge{
		BaseURL: baseURL,
		Key:     strings.TrimSpace(key),
		HTTP:    &http.Client{Timeout: 8 * time.Second},
		Log:     log,
	}
}

// SendTicketEvent posts one ticket event to Pakka.
func (b *PakkaBridge) SendTicketEvent(ctx context.Context, ev TicketEvent) error {
	if b == nil || b.BaseURL == "" {
		return nil
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.BaseURL+"/v1/tickets/events", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if b.Key != "" {
		req.Header.Set("Authorization", "Bearer "+b.Key)
	}
	cli := b.HTTP
	if cli == nil {
		cli = &http.Client{Timeout: 8 * time.Second}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("pakka ticket event: status %d", resp.StatusCode)
	}
	return nil
}

// AssistResult mirrors Pakka's structured POST /v1/tickets/assist response.
type AssistResult struct {
	StaffSummary string `json:"staff_summary,omitempty"`
	Result       string `json:"result,omitempty"`
	Status       string `json:"status,omitempty"`
	ReportID     string `json:"report_id,omitempty"`
	ThreadID     string `json:"t3_thread_id,omitempty"`
	ThreadURL    string `json:"t3_thread_url,omitempty"`
	DeliveryID   string `json:"t3_delivery_id,omitempty"`
}

func (p *PakkaBridge) Assist(ctx context.Context, id int64, actor, action string) (string, error) {
	res, err := p.AssistWithNote(ctx, id, actor, action, "")
	if err != nil {
		return "", err
	}
	return res.Result, nil
}

func (p *PakkaBridge) AssistWithNote(ctx context.Context, id int64, actor, action, note string) (AssistResult, error) {
	unavailable := fmt.Errorf("ticket assistance unavailable")
	if p == nil || p.Key == "" {
		return AssistResult{}, unavailable
	}
	payload := map[string]any{"id": id, "actor": actor, "action": action}
	if note != "" {
		payload["note"] = note
	}
	data, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(p.BaseURL, "/")+"/v1/tickets/assist", bytes.NewReader(data))
	if err != nil {
		return AssistResult{}, unavailable
	}
	req.Header.Set("Authorization", "Bearer "+p.Key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 80 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return AssistResult{}, unavailable
	}
	defer res.Body.Close()
	var v AssistResult
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&v) != nil {
		return AssistResult{}, unavailable
	}
	if action != "t3_status" && v.Result == "" {
		return AssistResult{}, unavailable
	}
	return v, nil
}

type Suggestion struct {
	Answer string `json:"answer"`
	Guide  string `json:"guide"`
}

// Suggest sends only player-selected text. It never creates a ticket or sends files.
func (s *Service) Suggest(ctx context.Context, subject, category, message string) Suggestion {
	b, ok := s.Bridge.(*PakkaBridge)
	if !ok || b == nil || b.Key == "" || store.ValidateTicket(subject, category, message) != nil {
		return Suggestion{}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, _ := json.Marshal(map[string]string{"subject": subject, "category": category, "message": message})
	req, err := http.NewRequestWithContext(ctx, "POST", b.BaseURL+"/v1/tickets/suggest", bytes.NewReader(raw))
	if err != nil {
		return Suggestion{}
	}
	req.Header.Set("Authorization", "Bearer "+b.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.HTTP.Do(req)
	if err != nil {
		return Suggestion{}
	}
	defer resp.Body.Close()
	var out Suggestion
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&out) != nil {
		return Suggestion{}
	}
	return out
}

func (p *PakkaBridge) ChannelDraft(ctx context.Context, target string, previous []string) (string, error) {
	unavailable := fmt.Errorf("channel draft unavailable")
	if p == nil || p.Key == "" {
		return "", unavailable
	}
	data, _ := json.Marshal(map[string]any{"target": target, "context": previous})
	req, err := http.NewRequestWithContext(ctx, "POST", p.BaseURL+"/v1/community/draft", bytes.NewReader(data))
	if err != nil {
		return "", unavailable
	}
	req.Header.Set("Authorization", "Bearer "+p.Key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 65 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", unavailable
	}
	defer res.Body.Close()
	var out struct{ Result string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 32<<10)).Decode(&out) != nil || strings.TrimSpace(out.Result) == "" {
		return "", unavailable
	}
	return out.Result, nil
}
