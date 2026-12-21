package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

// Internal ticket routes for Pakka's Discord bridge. Authenticated with the
// shared WEBSITE_INTERNAL_KEY and registered directly on the mux (not /api/v1),
// so they are never published in OpenAPI or reachable from browsers.
//
// Discord users do NOT need a linked OpenPak account to open or reply to a
// ticket: if a Discord link exists and the account is active, the ticket is
// attached to their real OpenPak account (so it also appears on openpak.org/help
// and in the app); otherwise it is stored under account_id="discord:<snowflake>".
func (s *Server) registerInternalTickets(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/tickets", s.handleInternalOpenTicket)
	mux.HandleFunc("GET /internal/tickets", s.handleInternalListTickets)
	mux.HandleFunc("GET /internal/tickets/by-thread/{thread_id}", s.handleInternalTicketByThread)
	mux.HandleFunc("GET /internal/tickets/{id}", s.handleInternalGetTicket)
	mux.HandleFunc("POST /internal/tickets/{id}/discord", s.handleInternalBindTicketDiscord)
	mux.HandleFunc("POST /internal/tickets/{id}/reply", s.handleInternalPlayerReply)
	mux.HandleFunc("POST /internal/tickets/{id}/resolve-opening", s.handleResolveOpening)
	mux.HandleFunc("POST /internal/tickets/{id}/staff-reply", s.handleInternalStaffReply)
	mux.HandleFunc("PATCH /internal/tickets/{id}", s.handleInternalUpdateTicket)
	mux.HandleFunc("GET /internal/tickets/{id}/attachments/{message}", s.handleInternalTicketAttachment)
}

func (s *Server) resolveDiscordIdentity(ctx context.Context, discordID, discordUsername string) (accountID, displayName string, linked bool) {
	displayName = strings.TrimSpace(discordUsername)
	if displayName == "" {
		displayName = "Discord user " + discordID
	}
	if l, err := s.DB.DiscordLinkByDiscordID(ctx, discordID); err == nil {
		if s.Identity != nil {
			if acct, err := s.Identity.GetAccount(ctx, l.AccountID); err == nil && (acct.Status == "" || acct.Status == "active") {
				name := strings.TrimSpace(acct.DisplayName)
				if name == "" {
					name = displayName
				}
				return l.AccountID, name, true
			}
		} else {
			return l.AccountID, displayName, true
		}
	}
	return "discord:" + discordID, displayName, false
}

func (s *Server) linkedAccountForDiscord(ctx context.Context, discordID string) string {
	l, err := s.DB.DiscordLinkByDiscordID(ctx, discordID)
	if err != nil {
		return ""
	}
	if s.Identity != nil {
		acct, err := s.Identity.GetAccount(ctx, l.AccountID)
		if err != nil || (acct.Status != "" && acct.Status != "active") {
			if !errors.Is(err, core.ErrNotFound) && err != nil {
				return ""
			}
			return ""
		}
	}
	return l.AccountID
}

func internalTicketPayload(t store.Ticket, notifyDiscord string) map[string]any {
	return map[string]any{
		"ticket":                 support.TicketToEvent(t),
		"notify_discord_user_id": notifyDiscord,
	}
}

// handleInternalOpenTicket opens a ticket initiated on Discord (linked or unlinked).
func (s *Server) handleInternalOpenTicket(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, support.MaxAttachment+1<<20)
	var discordID, username, subject, category, message string
	var up *support.Upload
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "the attachment is larger than 10 MB")
			return
		}
		discordID = strings.TrimSpace(r.FormValue("discord_user_id"))
		username = strings.TrimSpace(r.FormValue("discord_username"))
		subject = strings.TrimSpace(r.FormValue("subject"))
		category = strings.TrimSpace(r.FormValue("category"))
		message = r.FormValue("message")
		if f, h, err := r.FormFile("attachment"); err == nil {
			defer f.Close()
			up = &support.Upload{Name: h.Filename, Body: f}
		}
	} else {
		var req struct {
			DiscordUserID   string `json:"discord_user_id"`
			DiscordUsername string `json:"discord_username"`
			Subject         string `json:"subject"`
			Category        string `json:"category"`
			Message         string `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		discordID = strings.TrimSpace(req.DiscordUserID)
		username = strings.TrimSpace(req.DiscordUsername)
		subject = strings.TrimSpace(req.Subject)
		category = strings.TrimSpace(req.Category)
		message = req.Message
	}
	if !discordlink.ValidID(discordID) {
		writeError(w, http.StatusBadRequest, "valid discord_user_id is required")
		return
	}
	if category == "" {
		category = "other"
	}
	accountID, displayName, linked := s.resolveDiscordIdentity(r.Context(), discordID, username)
	t, err := s.Support.OpenFrom(r.Context(), "discord", store.Ticket{
		AccountID:     accountID,
		DisplayName:   displayName,
		Subject:       subject,
		Category:      category,
		DiscordUserID: discordID,
	}, message, up)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	var first *support.TicketEventMessage
	if msgs, err := s.DB.TicketMessages(r.Context(), t.ID, false); err == nil && len(msgs) > 0 {
		first = support.MessageToEvent(msgs[0])
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ticket":                 support.TicketToEvent(t),
		"message":                first,
		"linked":                 linked,
		"notify_discord_user_id": discordID,
	})
}

// handleInternalListTickets lists tickets belonging to a Discord user (including
// their web/app tickets if they linked their OpenPak account).
func (s *Server) handleInternalListTickets(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	q := r.URL.Query()
	discordID := strings.TrimSpace(q.Get("discord_user_id"))
	status := strings.TrimSpace(q.Get("status"))
	if discordID != "" {
		if !discordlink.ValidID(discordID) {
			writeError(w, http.StatusBadRequest, "invalid discord_user_id")
			return
		}
		accountID := s.linkedAccountForDiscord(r.Context(), discordID)
		ts, err := s.DB.ListTicketsForDiscord(r.Context(), discordID, accountID, status, 25)
		if err != nil {
			s.ticketFailed(w, err)
			return
		}
		out := make([]support.TicketEventTicket, 0, len(ts))
		for _, t := range ts {
			out = append(out, support.TicketToEvent(t))
		}
		writeJSON(w, http.StatusOK, map[string]any{"tickets": out})
		return
	}
	ts, err := s.DB.ListTickets(r.Context(), store.TicketFilter{Status: status}, 50)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	out := make([]support.TicketEventTicket, 0, len(ts))
	for _, t := range ts {
		out = append(out, support.TicketToEvent(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": out})
}

func (s *Server) handleInternalTicketByThread(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	threadID := strings.TrimSpace(r.PathValue("thread_id"))
	if !discordlink.ValidID(threadID) {
		writeError(w, http.StatusBadRequest, "invalid thread_id")
		return
	}
	t, err := s.DB.GetTicketByDiscordThread(r.Context(), threadID)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, internalTicketPayload(t, s.Support.NotifyDiscordUserID(r.Context(), t)))
}

func (s *Server) handleInternalGetTicket(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	t, err := s.DB.GetTicket(r.Context(), id)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	msgs, err := s.DB.TicketMessages(r.Context(), id, true)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	outMsgs := make([]*support.TicketEventMessage, 0, len(msgs))
	for _, m := range msgs {
		outMsgs = append(outMsgs, support.MessageToEvent(m))
	}
	res := internalTicketPayload(t, s.Support.NotifyDiscordUserID(r.Context(), t))
	res["messages"] = outMsgs
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleInternalBindTicketDiscord(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		ThreadID        string `json:"discord_thread_id"`
		HeaderMessageID string `json:"discord_header_message_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !discordlink.ValidID(req.ThreadID) {
		writeError(w, http.StatusBadRequest, "valid discord_thread_id is required")
		return
	}
	if req.HeaderMessageID != "" && !discordlink.ValidID(req.HeaderMessageID) {
		writeError(w, http.StatusBadRequest, "invalid discord_header_message_id")
		return
	}
	if err := s.DB.SetTicketDiscord(r.Context(), id, req.ThreadID, req.HeaderMessageID); err != nil {
		s.ticketFailed(w, err)
		return
	}
	t, err := s.DB.GetTicket(r.Context(), id)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, internalTicketPayload(t, s.Support.NotifyDiscordUserID(r.Context(), t)))
}

// handleInternalPlayerReply appends a player reply originating from Discord.
func (s *Server) handleInternalPlayerReply(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	r.Body = http.MaxBytesReader(w, r.Body, support.MaxAttachment+1<<20)
	var discordID, message string
	var up *support.Upload
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "the attachment is larger than 10 MB")
			return
		}
		discordID = strings.TrimSpace(r.FormValue("discord_user_id"))
		message = r.FormValue("message")
		if f, h, err := r.FormFile("attachment"); err == nil {
			defer f.Close()
			up = &support.Upload{Name: h.Filename, Body: f}
		}
	} else {
		var req struct {
			DiscordUserID string `json:"discord_user_id"`
			Message       string `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		discordID = strings.TrimSpace(req.DiscordUserID)
		message = req.Message
	}
	if !discordlink.ValidID(discordID) {
		writeError(w, http.StatusBadRequest, "valid discord_user_id is required")
		return
	}
	t, err := s.DB.GetTicket(r.Context(), id)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	// Verify the Discord user owns this ticket (either via DiscordUserID or via
	// a currently linked OpenPak account).
	allowed := t.DiscordUserID == discordID
	if !allowed {
		if acct := s.linkedAccountForDiscord(r.Context(), discordID); acct != "" && acct == t.AccountID {
			allowed = true
		}
	}
	if !allowed {
		writeError(w, http.StatusNotFound, "no such ticket")
		return
	}
	m, err := s.Support.ReplyFrom(r.Context(), "discord", id, t.AccountID, message, up)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	t, _ = s.DB.GetTicket(r.Context(), id)
	writeJSON(w, http.StatusCreated, map[string]any{
		"ticket":  support.TicketToEvent(t),
		"message": support.MessageToEvent(m),
	})
}

// handleInternalStaffReply appends a staff reply or internal note from Discord.
func (s *Server) handleInternalStaffReply(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	r.Body = http.MaxBytesReader(w, r.Body, support.MaxAttachment+1<<20)
	var actor, body string
	var internal, closeTicket bool
	var up *support.Upload
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "the attachment is larger than 10 MB")
			return
		}
		actor = strings.TrimSpace(r.FormValue("actor"))
		body = r.FormValue("message")
		internal = r.FormValue("internal") == "1" || strings.EqualFold(r.FormValue("internal"), "true")
		closeTicket = r.FormValue("close") == "1" || strings.EqualFold(r.FormValue("close"), "true")
		if f, h, err := r.FormFile("attachment"); err == nil {
			defer f.Close()
			up = &support.Upload{Name: h.Filename, Body: f}
		}
	} else {
		var req struct {
			Actor    string `json:"actor"`
			Message  string `json:"message"`
			Internal bool   `json:"internal"`
			Close    bool   `json:"close"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		actor = strings.TrimSpace(req.Actor)
		body = req.Message
		internal = req.Internal
		closeTicket = req.Close
	}
	if actor == "" {
		actor = "discord:staff"
	}
	status := ""
	if closeTicket && !internal {
		status = store.TicketClosed
	}
	m, err := s.Support.StaffReplyFrom(r.Context(), "discord", id, actor, body, internal, up, status)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	action := "ticket.reply"
	if internal {
		action = "ticket.note"
	}
	_ = s.DB.AddAudit(r.Context(), actor, action, fmt.Sprintf("ticket=%d (discord)", id))
	if status == store.TicketClosed {
		_ = s.DB.AddAudit(r.Context(), actor, "ticket.close", fmt.Sprintf("ticket=%d (discord)", id))
	}
	t, _ := s.DB.GetTicket(r.Context(), id)
	notifyDiscord := ""
	if !internal {
		notifyDiscord = s.Support.NotifyDiscordUserID(r.Context(), t)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ticket":                 support.TicketToEvent(t),
		"message":                support.MessageToEvent(m),
		"notify_discord_user_id": notifyDiscord,
	})
}

// handleInternalUpdateTicket updates status and/or assignee from Discord buttons/commands.
func (s *Server) handleInternalUpdateTicket(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Actor    string  `json:"actor"`
		Status   *string `json:"status"`
		Assignee *string `json:"assignee"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "discord:staff"
	}
	t, err := s.Support.UpdateFrom(r.Context(), "discord", id, actor, req.Status, req.Assignee)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	if req.Status != nil {
		action := "ticket.update"
		switch *req.Status {
		case store.TicketClosed:
			action = "ticket.close"
		case store.TicketOpen:
			action = "ticket.reopen"
		}
		_ = s.DB.AddAudit(r.Context(), actor, action, fmt.Sprintf("ticket=%d (discord)", id))
	}
	if req.Assignee != nil {
		_ = s.DB.AddAudit(r.Context(), actor, "ticket.assign", fmt.Sprintf("ticket=%d assignee=%q (discord)", id, *req.Assignee))
	}
	writeJSON(w, http.StatusOK, internalTicketPayload(t, s.Support.NotifyDiscordUserID(r.Context(), t)))
}

func (s *Server) handleInternalTicketAttachment(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	ticketID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	msgID, _ := strconv.ParseInt(r.PathValue("message"), 10, 64)
	m, err := s.DB.GetTicketMessage(r.Context(), msgID)
	if err != nil || m.TicketID != ticketID || m.Attachment.Key == "" {
		writeError(w, http.StatusNotFound, "no such attachment")
		return
	}
	s.Support.Files.Serve(w, r, m.Attachment.Key, m.Attachment.Name)
}

func (s *Server) handleResolveOpening(w http.ResponseWriter, r *http.Request) {
	if !internalAuthorized(w, r) || s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		OpeningID int64  `json:"opening_id"`
		Message   string `json:"message"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil || id <= 0 || req.OpeningID <= 0 {
		writeError(w, 400, "invalid opening")
		return
	}
	m, err := s.Support.ResolveOpening(r.Context(), id, req.OpeningID, req.Message)
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, 409, "opening no longer eligible")
		return
	}
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	_ = s.DB.AddAudit(r.Context(), "pakka:auto", "ticket.resolve-opening", fmt.Sprintf("ticket=%d opening=%d", id, req.OpeningID))
	t, err := s.DB.GetTicket(r.Context(), id)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ticket": support.TicketToEvent(t), "message": support.MessageToEvent(m), "notify_discord_user_id": s.Support.NotifyDiscordUserID(r.Context(), t)})
}
