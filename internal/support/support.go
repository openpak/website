// Package support is the help-ticket logic shared by the website pages, the
// app's /api/v1/me/tickets and the admin queue: open, reply, note, and who
// may see what. The website has no mail path of its own (the account core
// sends only its account mails), so a staff reply reaches the person in the
// app and on the site, plus a push notification when FCM is configured.
package support

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/push"
	"github.com/openpak/website/internal/store"
)

// MaxAttachment is the largest file a ticket message may carry.
const MaxAttachment = 10 << 20

// ErrNoAttachments is a file sent to a deployment with no attachment storage.
var ErrNoAttachments = errors.New("support: attachments are not configured")

// Upload is an optional file with a message.
type Upload struct {
	Name string
	Body io.Reader
}

// Service holds what the ticket flows need.
type Service struct {
	DB     store.Store
	Files  *attachments.Store // nil: messages carry no files
	Push   push.Sender        // nil: no notification on a staff reply
	Bridge TicketBridge       // nil: no Discord/Pakka ticket sync
	// SyncBridge makes bridge delivery synchronous (used in tests); production
	// leaves it false so slow/down Pakka never blocks /help or the app.
	SyncBridge bool
	Log        *slog.Logger
}

func (s *Service) save(up *Upload) (store.Attachment, error) {
	if up == nil {
		return store.Attachment{}, nil
	}
	if s.Files == nil {
		return store.Attachment{}, ErrNoAttachments
	}
	saved, err := s.Files.Save("tickets", up.Body, MaxAttachment)
	if err != nil {
		return store.Attachment{}, err
	}
	return store.Attachment{Key: saved.Key, Name: attachments.CleanName(up.Name), ContentType: saved.ContentType, Size: saved.Size}, nil
}

// Open creates a ticket with its first message (origin "web").
func (s *Service) Open(ctx context.Context, t store.Ticket, body string, up *Upload) (store.Ticket, error) {
	return s.OpenFrom(ctx, "web", t, body, up)
}

// OpenFrom creates a ticket with its first message and records its origin
// ("web", "app", "discord") for bridge fan-out.
func (s *Service) OpenFrom(ctx context.Context, source string, t store.Ticket, body string, up *Upload) (store.Ticket, error) {
	if err := store.ValidateTicket(t.Subject, t.Category, body); err != nil {
		return t, err
	}
	att, err := s.save(up)
	if err != nil {
		return t, err
	}
	out, err := s.DB.CreateTicket(ctx, t, store.TicketMessage{Body: body, Attachment: att})
	if err != nil {
		if att.Key != "" {
			s.Files.Remove(att.Key)
		}
		return out, err
	}
	if source != "discord" {
		var first *TicketEventMessage
		if msgs, err := s.DB.TicketMessages(ctx, out.ID, false); err == nil && len(msgs) > 0 {
			first = MessageToEvent(msgs[0])
		}
		s.emit(ctx, TicketEvent{
			Type:    "opened",
			Source:  source,
			Ticket:  TicketToEvent(out),
			Message: first,
			Actor:   out.AccountID,
		})
	}
	return out, nil
}

// Own returns a ticket and its public thread if accountID opened it; anyone
// else gets store.ErrNotFound, so ticket ids reveal nothing.
func (s *Service) Own(ctx context.Context, id int64, accountID string) (store.Ticket, []store.TicketMessage, error) {
	t, err := s.DB.GetTicket(ctx, id)
	if err != nil || t.AccountID != accountID {
		return store.Ticket{}, nil, store.ErrNotFound
	}
	msgs, err := s.DB.TicketMessages(ctx, id, false)
	return t, msgs, err
}

// Reply adds the person's own message; it puts the ticket back in the queue
// (open), closed or not.
func (s *Service) Reply(ctx context.Context, id int64, accountID, body string, up *Upload) (store.TicketMessage, error) {
	return s.ReplyFrom(ctx, "web", id, accountID, body, up)
}

// ReplyFrom adds the person's own message from a specific surface ("web", "app", "discord").
func (s *Service) ReplyFrom(ctx context.Context, source string, id int64, accountID, body string, up *Upload) (store.TicketMessage, error) {
	if _, _, err := s.Own(ctx, id, accountID); err != nil {
		return store.TicketMessage{}, err
	}
	m, err := s.add(ctx, store.TicketMessage{TicketID: id, AuthorID: accountID, Body: body}, up, store.TicketOpen)
	if err != nil {
		return m, err
	}
	if source != "discord" {
		if t, err := s.DB.GetTicket(ctx, id); err == nil {
			s.emit(ctx, TicketEvent{
				Type:    "player_reply",
				Source:  source,
				Ticket:  TicketToEvent(t),
				Message: MessageToEvent(m),
				Actor:   accountID,
			})
		}
	}
	return m, nil
}

// ResolveOpening publishes a single reply only if the opening is untouched.
func (s *Service) ResolveOpening(ctx context.Context, id, opening int64, body string) (store.TicketMessage, error) {
	if opening <= 0 {
		return store.TicketMessage{}, store.ErrInvalid
	}
	m, err := s.add(ctx, store.TicketMessage{TicketID: id, OpeningID: opening, AuthorID: "pakka:auto", Staff: true, Body: body}, nil, store.TicketClosed)
	if err == nil {
		s.notify(ctx, id)
	}
	return m, err
}

// PersonalReply uses a server-resolved public handle. Keep the account ID private.
func (s *Service) PersonalReply(ctx context.Context, id int64, actor, handle, body string) (store.TicketMessage, error) {
	return s.PersonalReplyWithStatus(ctx, id, actor, handle, body, store.TicketWaiting)
}

// PersonalReplyWithStatus records a human-attributed public reply after explicit manual handoff
// and mirrors it to Pakka/notifications under the same public handle.
func (s *Service) PersonalReplyWithStatus(ctx context.Context, id int64, actor, handle, body, status string) (store.TicketMessage, error) {
	if status == "" {
		status = store.TicketWaiting
	}
	m, err := s.add(ctx, store.TicketMessage{TicketID: id, AuthorID: actor, Sender: "@" + strings.TrimPrefix(handle, "@"), Staff: true, Body: body}, nil, status)
	if err != nil {
		return m, err
	}
	s.notifyFrom(ctx, id, m.Sender)
	if t, err := s.DB.GetTicket(ctx, id); err == nil {
		s.emit(ctx, TicketEvent{
			Type:          "staff_reply",
			Source:        "admin",
			Ticket:        TicketToEvent(t),
			Message:       MessageToEvent(m),
			Actor:         actor,
			NotifyDiscord: s.NotifyDiscordUserID(ctx, t),
		})
	}
	return m, nil
}

// StaffReply is an operator's message (origin "admin"). internal notes change
// nothing the person can see; a public reply waits on the person unless status
// says otherwise (closed, to reply and close at once).
func (s *Service) StaffReply(ctx context.Context, id int64, actor, body string, internal bool, up *Upload, status string) (store.TicketMessage, error) {
	return s.StaffReplyFrom(ctx, "admin", id, actor, body, internal, up, status)
}

// StaffReplyFrom is an operator's message from a named surface ("admin" or "discord").
func (s *Service) StaffReplyFrom(ctx context.Context, source string, id int64, actor, body string, internal bool, up *Upload, status string) (store.TicketMessage, error) {
	if status == "" && !internal {
		status = store.TicketWaiting
	}
	m, err := s.add(ctx, store.TicketMessage{TicketID: id, AuthorID: actor, Staff: true, Internal: internal, Body: body}, up, status)
	if err != nil {
		return m, err
	}
	if !internal {
		s.notify(ctx, id)
	}
	if source != "discord" {
		if t, err := s.DB.GetTicket(ctx, id); err == nil {
			ev := TicketEvent{
				Type:    "staff_reply",
				Source:  source,
				Ticket:  TicketToEvent(t),
				Message: MessageToEvent(m),
				Actor:   actor,
			}
			if !internal {
				ev.NotifyDiscord = s.NotifyDiscordUserID(ctx, t)
			}
			s.emit(ctx, ev)
		}
	}
	return m, nil
}

// UpdateFrom updates a ticket's status and/or assignee and mirrors the change to
// Pakka unless it already came from Discord.
func (s *Service) UpdateFrom(ctx context.Context, source string, id int64, actor string, status, assignee *string) (store.Ticket, error) {
	t, err := s.DB.UpdateTicket(ctx, id, status, assignee)
	if err != nil {
		return t, err
	}
	if source != "discord" {
		s.emit(ctx, TicketEvent{
			Type:          "updated",
			Source:        source,
			Ticket:        TicketToEvent(t),
			Actor:         actor,
			NotifyDiscord: s.NotifyDiscordUserID(ctx, t),
		})
	}
	return t, nil
}

// NotifyDiscordUserID returns the Discord snowflake that should receive DM
// notifications for ticket t: the ticket's own DiscordUserID if set, otherwise
// the account's currently linked Discord ID (empty if unlinked).
func (s *Service) NotifyDiscordUserID(ctx context.Context, t store.Ticket) string {
	if t.DiscordUserID != "" {
		return t.DiscordUserID
	}
	if t.AccountID == "" || strings.HasPrefix(t.AccountID, "discord:") {
		return ""
	}
	if l, err := s.DB.DiscordLinkByAccount(ctx, t.AccountID); err == nil {
		return l.DiscordID
	}
	return ""
}

func (s *Service) emit(ctx context.Context, ev TicketEvent) {
	if s.Bridge == nil {
		return
	}
	send := func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.Bridge.SendTicketEvent(c, ev); err != nil && s.Log != nil {
			s.Log.Warn("support: pakka ticket bridge", "event", ev.Type, "ticket", ev.Ticket.ID, "err", err)
		}
	}
	if s.SyncBridge {
		send()
		return
	}
	if ev.Type == "opened" && (ev.Source == "web" || ev.Source == "app") && ev.Message != nil && ev.Message.AttachmentName == "" {
		// Give a fast answer time to appear in the initial thread on either
		// surface, without waiting for the staff bridge during a slow request.
		done := make(chan struct{})
		go func() { defer close(done); send() }()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
		}
		return
	}
	go send()
}

func (s *Service) add(ctx context.Context, m store.TicketMessage, up *Upload, status string) (store.TicketMessage, error) {
	if err := store.ValidateTicketBody(m.Body); err != nil {
		return m, err
	}
	att, err := s.save(up)
	if err != nil {
		return m, err
	}
	m.Attachment = att
	out, err := s.DB.AddTicketMessage(ctx, m, status)
	if err != nil && att.Key != "" {
		s.Files.Remove(att.Key)
	}
	return out, err
}

// notify tells the person's phones that staff answered. Best effort: the
// reply is saved whatever happens here.
func (s *Service) notify(ctx context.Context, id int64) { s.notifyFrom(ctx, id, "Pakka") }
func (s *Service) notifyFrom(ctx context.Context, id int64, sender string) {
	if s.Push == nil {
		return
	}
	t, err := s.DB.GetTicket(ctx, id)
	if err != nil {
		return
	}
	toks, err := s.DB.PushTokensForAccount(ctx, t.AccountID)
	if err != nil {
		return
	}
	for _, tok := range toks {
		if err := s.Push.Send(ctx, tok.Token, sender+" replied to your help request", t.Subject,
			map[string]string{"type": "ticket_reply", "ticket_id": strconv.FormatInt(id, 10)}); err != nil && s.Log != nil {
			s.Log.Info("support: push", "err", err)
		}
	}
}

// Attachment finds the file on one message the viewer may read: their own
// ticket's public messages, or any message for staff.
func (s *Service) Attachment(ctx context.Context, messageID int64, accountID string, staff bool) (store.Attachment, error) {
	m, err := s.DB.GetTicketMessage(ctx, messageID)
	if err != nil || m.Attachment.Key == "" {
		return store.Attachment{}, store.ErrNotFound
	}
	if !staff {
		t, err := s.DB.GetTicket(ctx, m.TicketID)
		if err != nil || t.AccountID != accountID || m.Internal {
			return store.Attachment{}, store.ErrNotFound
		}
	}
	return m.Attachment, nil
}
