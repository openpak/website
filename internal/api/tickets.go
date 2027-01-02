package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

// Help tickets for the app: the same threads the website's /help shows
// (internal/support). JSON bodies, or multipart when a file comes along.
func (s *Server) registerTickets(mux *http.ServeMux) {
	h := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("POST /api/v1"+pattern, h) }
	g := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("GET /api/v1"+pattern, h) }
	g("/me/tickets", s.auth(s.handleTickets))
	h("/me/community/staff/tickets", s.auth(s.handleStaffTickets))
	h("/me/tickets", s.auth(s.handleOpenTicket))
	h("/me/tickets/suggest", s.auth(s.handleTicketSuggestion))
	g("/me/tickets/{id}", s.auth(s.handleTicket))
	h("/me/tickets/{id}/messages", s.auth(s.handleTicketReply))
	g("/me/tickets/{id}/attachments/{message}", s.auth(s.handleTicketAttachment))
	g("/me/community/staff/tickets/{id}/attachments/{message}", s.auth(s.handleStaffTicketAttachment))
}

func ticketPublicSender(t store.Ticket) (mode, name, avatar string) {
	if t.ManualHandoff && strings.TrimSpace(t.HandoffHandle) != "" {
		return "human", t.HandoffHandle, ""
	}
	return "pakka", "Pakka", "/static/pakka.png"
}

func ticketJSON(t store.Ticket) map[string]any {
	mode, sender, avatar := ticketPublicSender(t)
	out := map[string]any{
		"id":                   t.ID,
		"subject":              t.Subject,
		"category":             t.Category,
		"status":               t.Status,
		"messages":             t.Messages,
		"public_sender_mode":   mode,
		"public_sender":        sender,
		"public_sender_avatar": avatar,
		"manual_handoff":       t.ManualHandoff,
		"created_at":           t.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":           t.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if t.HandoffAt != nil {
		out["handoff_at"] = t.HandoffAt.UTC().Format(time.RFC3339)
	}
	if t.LatestMessage != "" {
		out["latest_message"] = t.LatestMessage
	}
	if t.LatestFrom != "" {
		out["latest_from"] = t.LatestFrom
	}
	if t.LatestMessageID > 0 {
		out["latest_message_id"] = t.LatestMessageID
	}
	return out
}

func ticketMessageJSON(m store.TicketMessage) map[string]any {
	from := "you"
	if m.Staff {
		from = "staff"
	}
	out := map[string]any{"id": m.ID, "from": from, "body": m.Body,
		"created_at": m.CreatedAt.UTC().Format(time.RFC3339), "attachment": nil}
	if m.Staff && !m.Internal {
		out["sender"] = "Pakka"
		out["sender_avatar"] = "/static/pakka.png"
		if m.Sender != "" {
			out["sender"] = m.Sender
			out["sender_avatar"] = ""
		}
	}
	if m.Attachment.Key != "" {
		out["attachment"] = map[string]any{"name": m.Attachment.Name, "size": m.Attachment.Size,
			"content_type": m.Attachment.ContentType,
			"url":          "/api/v1/me/tickets/" + strconv.FormatInt(m.TicketID, 10) + "/attachments/" + strconv.FormatInt(m.ID, 10)}
	}
	return out
}

func (s *Server) ticketsOff(w http.ResponseWriter) bool {
	if s.Support == nil {
		writeError(w, http.StatusServiceUnavailable, "help tickets are not available on this deployment")
		return true
	}
	return false
}

// ticketInput reads subject, category, message and an optional file from a
// JSON or multipart body. The body is capped at the attachment limit plus a
// margin for the text.
func ticketInput(w http.ResponseWriter, r *http.Request) (subject, category, message string, up *support.Upload, done func(), ok bool) {
	done = func() {}
	r.Body = http.MaxBytesReader(w, r.Body, support.MaxAttachment+1<<20)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "the attachment is larger than 10 MB")
			return
		}
		if f, h, err := r.FormFile("attachment"); err == nil {
			up, done = &support.Upload{Name: h.Filename, Body: f}, func() { f.Close() }
		}
		return r.FormValue("subject"), r.FormValue("category"), r.FormValue("message"), up, done, true
	}
	var req struct{ Subject, Category, Message string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	return req.Subject, req.Category, req.Message, nil, done, true
}

// ticketFailed answers a refused open or reply.
func (s *Server) ticketFailed(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such ticket")
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid request: "))
	case errors.Is(err, attachments.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "the attachment is larger than 10 MB")
	case errors.Is(err, support.ErrNoAttachments):
		writeError(w, http.StatusBadRequest, "attachments are not available on this deployment")
	default:
		s.log.Error("tickets", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func (s *Server) handleTickets(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.ticketsOff(w) {
		return
	}
	ts, err := s.DB.ListTickets(r.Context(), store.TicketFilter{AccountID: tok.AccountID}, 100)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	out := make([]map[string]any, 0, len(ts))
	for _, t := range ts {
		out = append(out, ticketJSON(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": out, "categories": store.TicketCategories,
		"attachments": s.Support.Files != nil})
}

func (s *Server) handleOpenTicket(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.ticketsOff(w) {
		return
	}
	subject, category, message, up, done, ok := ticketInput(w, r)
	defer done()
	if !ok {
		return
	}
	t := store.Ticket{AccountID: tok.AccountID, Subject: subject, Category: category}
	if acct, err := s.Identity.GetAccount(r.Context(), tok.AccountID); err == nil {
		t.DisplayName = acct.DisplayName
	}
	if me, err := s.Core.Whoami(r.Context(), tok.CoreSessionID); err == nil {
		t.Email = me.Email
	}
	t, err := s.Support.OpenFrom(r.Context(), "app", t, message, up)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	s.writeThread(w, r, http.StatusCreated, t.ID, tok.AccountID)
}

func (s *Server) writeThread(w http.ResponseWriter, r *http.Request, code int, id int64, accountID string) {
	t, msgs, err := s.Support.Own(r.Context(), id, accountID)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	out := ticketJSON(t)
	thread := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		thread = append(thread, ticketMessageJSON(m))
	}
	out["thread"] = thread
	writeJSON(w, code, out)
}

func (s *Server) handleTicket(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	s.writeThread(w, r, http.StatusOK, id, tok.AccountID)
}

func (s *Server) handleTicketReply(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.ticketsOff(w) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_, _, message, up, done, ok := ticketInput(w, r)
	defer done()
	if !ok {
		return
	}
	m, err := s.Support.ReplyFrom(r.Context(), "app", id, tok.AccountID, message, up)
	if err != nil {
		s.ticketFailed(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ticketMessageJSON(m))
}

func (s *Server) handleTicketAttachment(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.ticketsOff(w) {
		return
	}
	ticketID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	id, _ := strconv.ParseInt(r.PathValue("message"), 10, 64)
	m, err := s.DB.GetTicketMessage(r.Context(), id)
	if err != nil || m.TicketID != ticketID || m.Attachment.Key == "" {
		writeError(w, http.StatusNotFound, "no such attachment")
		return
	}
	att, err := s.Support.Attachment(r.Context(), id, tok.AccountID, false)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such attachment")
		return
	}
	if r.URL.Query().Get("inline") == "1" {
		s.Support.Files.ServeInlineImage(w, r, att.Key, att.Name)
		return
	}
	s.Support.Files.Serve(w, r, att.Key, att.Name)
}

func (s *Server) handleStaffTicketAttachment(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !slices.Contains(s.AdminIDs, tok.AccountID) || !s.Chat.CanManageTickets(r.Context(), tok.AccountID) {
		writeError(w, http.StatusForbidden, "staff access required")
		return
	}
	if s.ticketsOff(w) {
		return
	}
	ticketID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	msgID, _ := strconv.ParseInt(r.PathValue("message"), 10, 64)
	m, err := s.DB.GetTicketMessage(r.Context(), msgID)
	if err != nil || m.TicketID != ticketID || m.Attachment.Key == "" {
		writeError(w, http.StatusNotFound, "no such attachment")
		return
	}
	if r.URL.Query().Get("inline") == "1" {
		s.Support.Files.ServeInlineImage(w, r, m.Attachment.Key, m.Attachment.Name)
		return
	}
	s.Support.Files.Serve(w, r, m.Attachment.Key, m.Attachment.Name)
}

func (s *Server) handleStaffTickets(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	if !slices.Contains(s.AdminIDs, tok.AccountID) || !s.Chat.CanManageTickets(ctx, tok.AccountID) {
		writeError(w, 403, "staff access required")
		return
	}
	if s.ticketsOff(w) {
		return
	}
	var cmd struct {
		Action             string `json:"action"`
		Message            string `json:"message"`
		Note               string `json:"note"`
		Reason             string `json:"reason"`
		Status             string `json:"status"`
		TargetStatus       string `json:"target_status"`
		ExpectedSenderMode string `json:"expected_sender_mode"`
		ExpectedSender     string `json:"expected_sender"`
		LastMessageID      int64  `json:"last_message_id"`
		Force              bool   `json:"force"`
		ID                 int64  `json:"id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&cmd) != nil {
		writeError(w, 400, "invalid request")
		return
	}
	if cmd.Action == "list" && slices.Contains([]string{"open", "waiting", "closed"}, cmd.Status) {
		list, e := s.DB.ListTickets(ctx, store.TicketFilter{Status: cmd.Status}, 100)
		if e != nil {
			writeError(w, 503, "queue unavailable")
			return
		}
		rows := []any{}
		for _, t := range list {
			rows = append(rows, ticketJSON(t))
		}
		writeJSON(w, 200, map[string]any{"tickets": rows})
		return
	}
	if cmd.ID <= 0 {
		writeError(w, 400, "ticket required")
		return
	}
	t, e := s.DB.GetTicket(ctx, cmd.ID)
	if e != nil {
		writeError(w, 404, "ticket unavailable")
		return
	}
	checkNewerPlayerReply := func() bool {
		if cmd.LastMessageID <= 0 || cmd.Force {
			return true
		}
		msgs, err := s.DB.TicketMessages(ctx, t.ID, false)
		if err != nil {
			return true
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			if !msgs[i].Staff && msgs[i].ID > cmd.LastMessageID {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":             "A newer player reply arrived while you were writing. Review it before resolving.",
					"code":              "newer_player_reply",
					"latest_message_id": msgs[i].ID,
				})
				return false
			}
		}
		return true
	}
	switch cmd.Action {
	case "view":
		msgs, e := s.DB.TicketMessages(ctx, t.ID, true)
		if e != nil {
			writeError(w, 503, "thread unavailable")
			return
		}
		rows := []any{}
		for _, m := range msgs {
			v := ticketMessageJSON(m)
			if !m.Staff {
				v["from"] = "player"
			}
			v["internal"] = m.Internal
			if a, ok := v["attachment"].(map[string]any); ok {
				a["url"] = "/api/v1/me/community/staff/tickets/" + strconv.FormatInt(m.TicketID, 10) + "/attachments/" + strconv.FormatInt(m.ID, 10)
			}
			rows = append(rows, v)
		}
		ticket := ticketJSON(t)
		if t.ManualHandoff {
			ticket["handoff_mine"] = t.HandoffBy == tok.AccountID
		}
		// Only show a verified current account on the authorised ticket detail view.
		// Unlinked Discord tickets must never be associated by name or email.
		if t.AccountID != "" && !strings.HasPrefix(t.AccountID, "discord:") && s.Identity != nil {
			if acct, err := s.Identity.GetAccount(ctx, t.AccountID); err == nil && acct.ID == t.AccountID && acct.Status == "active" && acct.Handle != "" {
				ticket["creator"] = map[string]string{"handle": acct.Handle, "avatar_url": s.avatarURL(ctx, acct.ID)}
			}
		}
		if t.ManualHandoff && t.HandoffBy != "" {
			ticket["public_sender_avatar"] = s.avatarURL(ctx, t.HandoffBy)
		}
		if bridge, ok := s.Support.Bridge.(*support.PakkaBridge); ok && bridge != nil {
			stCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if st, err := bridge.AssistWithNote(stCtx, t.ID, tok.AccountID, "t3_status", ""); err == nil && st.Status == "opened" {
				ticket["t3"] = map[string]any{
					"opened":      true,
					"report_id":   st.ReportID,
					"thread_id":   st.ThreadID,
					"thread_url":  st.ThreadURL,
					"delivery_id": st.DeliveryID,
				}
			}
			cancel()
		}
		writeJSON(w, 200, map[string]any{"ticket": ticket, "messages": rows})
		return
	case "player_context":
		role, _ := ctx.Value(staffRoleKey{}).(string)
		if role == "" {
			role = s.Chat.CommunityRole(ctx, tok.AccountID)
		}
		if role != "admin" && role != "moderator" {
			writeError(w, 403, "moderator access required")
			return
		}
		if t.AccountID == "" || strings.HasPrefix(t.AccountID, "discord:") || s.Identity == nil {
			writeJSON(w, 200, map[string]any{"player": nil})
			return
		}
		acct, err := s.Identity.GetAccount(ctx, t.AccountID)
		if err != nil || acct.ID != t.AccountID {
			writeJSON(w, 200, map[string]any{"player": nil})
			return
		}
		if s.DB.AddAudit(ctx, tok.AccountID, "staff.ticket_player_context", fmt.Sprintf("ticket=%d account=%s", t.ID, acct.ID)) != nil {
			writeError(w, 503, "audit unavailable")
			return
		}
		out := map[string]any{
			"account_id": acct.ID,
			"handle":     acct.Handle,
			"status":     acct.Status,
			"role":       s.Chat.CommunityRole(ctx, acct.ID),
			"avatar_url": s.avatarURL(ctx, acct.ID),
		}
		if modInfo, ok := s.Chat.MemberModeration(ctx, acct.ID); ok {
			out["recent_actions"] = modInfo.RecentActions
			out["warnings_count"] = modInfo.WarningsCount
			out["restricted"] = modInfo.Restricted
		}
		if list, err := s.DB.ListTickets(ctx, store.TicketFilter{AccountID: acct.ID}, 25); err == nil {
			tks := make([]any, 0, len(list))
			for _, tk := range list {
				if tk.AccountID == acct.ID {
					tks = append(tks, ticketJSON(tk))
				}
			}
			out["tickets"] = tks
		}
		if db, ok := s.DB.(store.StaffQueue); ok && discordlink.ValidID(s.DiscordGuildID) {
			if link, err := s.DB.DiscordLinkByAccount(ctx, acct.ID); err == nil && link.AccountID == acct.ID && discordlink.ValidID(link.DiscordID) && !link.LinkedAt.IsZero() {
				if rows, err := db.DiscordReports(ctx, s.DiscordGuildID); err == nil {
					reps := []any{}
					for _, v := range rows {
						if v.GuildID == s.DiscordGuildID && v.SubjectID == link.DiscordID && !v.CreatedAt.Before(link.LinkedAt) {
							reps = append(reps, map[string]any{"id": v.ID, "status": v.Status, "reason": v.Reason, "created_at": v.CreatedAt})
						}
					}
					out["reports"] = reps
				}
			}
		}
		writeJSON(w, 200, map[string]any{"player": out})
		return
	case "handoff_human":
		if t.Status == store.TicketClosed {
			writeError(w, 400, "open ticket required")
			return
		}
		if s.Identity == nil || t.DiscordUserID != "" {
			writeError(w, 403, "personal handoff unavailable for this ticket")
			return
		}
		acct, err := s.Identity.GetAccount(ctx, tok.AccountID)
		if err != nil || acct.ID != tok.AccountID || acct.Status != "active" || strings.TrimSpace(acct.Handle) == "" {
			writeError(w, 403, "staff handle required")
			return
		}
		handle := "@" + strings.TrimPrefix(strings.TrimSpace(acct.Handle), "@")
		reason := strings.TrimSpace(cmd.Reason)
		if len(reason) > 500 {
			writeError(w, 400, "reason too long")
			return
		}
		updated, err := s.DB.SetTicketPublicSender(ctx, t.ID, true, tok.AccountID, handle)
		if err != nil {
			writeError(w, 503, "handoff failed")
			return
		}
		_ = s.DB.AddAudit(ctx, tok.AccountID, "ticket.handoff.human", fmt.Sprintf("ticket=%d sender=%q reason=%q", t.ID, handle, reason))
		tk := ticketJSON(updated)
		tk["public_sender_avatar"] = s.avatarURL(ctx, tok.AccountID)
		writeJSON(w, 200, map[string]any{"ok": true, "ticket": tk})
		return
	case "handoff_pakka":
		reason := strings.TrimSpace(cmd.Reason)
		if len(reason) > 500 {
			writeError(w, 400, "reason too long")
			return
		}
		updated, err := s.DB.SetTicketPublicSender(ctx, t.ID, false, tok.AccountID, "")
		if err != nil {
			writeError(w, 503, "handoff reset failed")
			return
		}
		_ = s.DB.AddAudit(ctx, tok.AccountID, "ticket.handoff.pakka", fmt.Sprintf("ticket=%d reason=%q", t.ID, reason))
		writeJSON(w, 200, map[string]any{"ok": true, "ticket": ticketJSON(updated)})
		return
	case "reply", "note", "personal_reply":
		if t.Status == store.TicketClosed || strings.TrimSpace(cmd.Message) == "" {
			writeError(w, 400, "open ticket and message required")
			return
		}
		targetStatus := ""
		if cmd.Action != "note" {
			if cmd.TargetStatus != "" && cmd.TargetStatus != store.TicketWaiting && cmd.TargetStatus != store.TicketClosed {
				writeError(w, 400, "invalid target status")
				return
			}
			targetStatus = cmd.TargetStatus
			currentMode, currentSender, _ := ticketPublicSender(t)
			if (cmd.ExpectedSenderMode != "" && cmd.ExpectedSenderMode != currentMode) ||
				(cmd.ExpectedSender != "" && cmd.ExpectedSender != currentSender) {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":               "Public sender changed while drafting. Review the sender before sending.",
					"code":                "sender_changed",
					"current_sender_mode": currentMode,
					"current_sender":      currentSender,
				})
				return
			}
			if cmd.Action == "personal_reply" {
				if currentMode != "human" {
					writeError(w, 403, "manual handoff required before replying under a personal staff identity")
					return
				}
				if s.Identity == nil || t.DiscordUserID != "" {
					writeError(w, 403, "personal reply unavailable")
					return
				}
				acct, err := s.Identity.GetAccount(ctx, tok.AccountID)
				if err != nil || acct.ID != tok.AccountID || acct.Status != "active" || strings.TrimSpace(acct.Handle) == "" {
					writeError(w, 403, "staff handle required")
					return
				}
				handle := "@" + strings.TrimPrefix(strings.TrimSpace(acct.Handle), "@")
				if t.HandoffBy != tok.AccountID || currentSender != handle {
					writeJSON(w, http.StatusConflict, map[string]any{"code": "handoff_required", "error": "Confirm a new handoff to your current handle before replying."})
					return
				}
				if targetStatus == store.TicketClosed && !checkNewerPlayerReply() {
					return
				}
				_, e = s.Support.PersonalReplyWithStatus(ctx, t.ID, tok.AccountID, handle, cmd.Message, targetStatus)
				if e == nil {
					_ = s.DB.AddAudit(ctx, tok.AccountID, "ticket.reply.human", fmt.Sprintf("ticket=%d handle=%q status=%s", t.ID, "@"+strings.TrimPrefix(acct.Handle, "@"), targetStatus))
				}
				break
			}
			if currentMode != "pakka" {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":               "This ticket is in manual human handoff. Return to Pakka or review sender before sending.",
					"code":                "sender_changed",
					"current_sender_mode": currentMode,
					"current_sender":      currentSender,
				})
				return
			}
			if targetStatus == store.TicketClosed && !checkNewerPlayerReply() {
				return
			}
		}
		_, e = s.Support.StaffReply(ctx, t.ID, tok.AccountID, cmd.Message, cmd.Action == "note", nil, targetStatus)
		if e == nil && cmd.Action == "reply" {
			_ = s.DB.AddAudit(ctx, tok.AccountID, "ticket.reply.pakka", fmt.Sprintf("ticket=%d status=%s", t.ID, targetStatus))
		}
	case "close", "reopen", "waiting":
		if cmd.Action == "close" && !checkNewerPlayerReply() {
			return
		}
		status := store.TicketClosed
		if cmd.Action == "reopen" {
			status = store.TicketOpen
		} else if cmd.Action == "waiting" {
			status = store.TicketWaiting
		}
		_, e = s.Support.UpdateFrom(ctx, "admin", t.ID, tok.AccountID, &status, nil)
	case "t3_status":
		bridge, _ := s.Support.Bridge.(*support.PakkaBridge)
		res, err := bridge.AssistWithNote(ctx, t.ID, tok.AccountID, "t3_status", "")
		if err != nil {
			writeError(w, 502, "Pakka unavailable")
			return
		}
		writeJSON(w, 200, map[string]any{
			"opened":         res.Status == "opened",
			"status":         res.Status,
			"report_id":      res.ReportID,
			"t3_thread_id":   res.ThreadID,
			"t3_thread_url":  res.ThreadURL,
			"t3_delivery_id": res.DeliveryID,
		})
		return
	case "draft", "t3":
		bridge, _ := s.Support.Bridge.(*support.PakkaBridge)
		note := strings.TrimSpace(cmd.Note)
		if cmd.Action == "t3" && note == "" {
			note = strings.TrimSpace(cmd.Message)
		}
		res, err := bridge.AssistWithNote(ctx, t.ID, tok.AccountID, cmd.Action, note)
		if err != nil {
			writeError(w, 502, "Pakka unavailable")
			return
		}
		writeJSON(w, 200, map[string]string{
			"result":         res.Result,
			"staff_summary":  res.StaffSummary,
			"status":         res.Status,
			"report_id":      res.ReportID,
			"t3_thread_id":   res.ThreadID,
			"t3_thread_url":  res.ThreadURL,
			"t3_delivery_id": res.DeliveryID,
		})
		return
	default:
		writeError(w, 400, "invalid action")
		return
	}
	if errors.Is(e, store.ErrStaffConflict) {
		writeJSON(w, 409, map[string]string{"code": "handoff_required", "error": "The handoff changed. Confirm your identity again."})
		return
	}
	if e != nil {
		writeError(w, 400, "ticket update failed")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleTicketSuggestion(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.ticketsOff(w) {
		return
	}
	var input struct{ Subject, Category, Message string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&input) != nil {
		writeError(w, 400, "invalid question")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, s.Support.Suggest(r.Context(), input.Subject, input.Category, input.Message))
}
