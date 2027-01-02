package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/session"
	"github.com/openpak/website/internal/store"
)

type staffRoleKey struct{}

func (s *Server) reviewerEligible(ctx context.Context, a core.Account) bool {
	return s.StaffPilot && a.TwoFactorEnabled && a.Status == "active" && s.FluxerReviewer != nil && s.FluxerReviewer(ctx, a.ID)
}

func (s *Server) staffRole(ctx context.Context, a core.Account) string {
	if !s.StaffPilot || !a.TwoFactorEnabled || a.Status != "active" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, a.ID) {
		return ""
	}
	role := s.Chat.CommunityRole(ctx, a.ID)
	if !slices.Contains([]string{"admin", "moderator", "developer"}, role) {
		return ""
	}
	return role
}

func (s *Server) registerStaffPilot(mux *http.ServeMux) {
	if s.StaffPilot {
		mux.HandleFunc("POST /api/v1/staff/token", s.handleMintToken)
		mux.HandleFunc("POST /api/v1/staff/token/2fa", s.handleMintToken2FA)
		mux.HandleFunc("GET /api/v1/staff/suggestions", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/suggestions", s.auth(s.staffWorkspace))
		mux.HandleFunc("GET /api/v1/staff/session", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/presence", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/alerts", s.auth(s.staffWorkspace))
		mux.HandleFunc("GET /api/v1/staff/history/{account}", s.auth(s.staffWorkspace))
		mux.HandleFunc("GET /api/v1/staff/reports", s.auth(s.staffWorkspace))
		mux.HandleFunc("GET /api/v1/staff/reports/{id}", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/reports/{id}", s.auth(s.staffWorkspace))
		mux.HandleFunc("GET /api/v1/staff/assignments", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/assignments/{id}", s.auth(s.staffWorkspace))
		mux.HandleFunc("GET /api/v1/staff/acknowledgements", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/acknowledgements", s.auth(s.staffWorkspace))
		mux.HandleFunc("POST /api/v1/staff/threads", s.auth(s.handleStaffThreads))
		mux.HandleFunc("POST /api/v1/staff/chat", s.auth(s.handleStaffChat))
		mux.HandleFunc("GET /api/v1/staff/chat/stream", s.auth(s.handleStaffChatStream))
		mux.HandleFunc("POST /api/v1/staff/players", s.auth(s.handleStaffPlayers))
		mux.HandleFunc("POST /api/v1/staff/violations", s.auth(s.handleStaffViolations))
		mux.HandleFunc("POST /api/v1/staff/moderation", s.auth(s.handleStaffModerationCases))
	}
	if len(s.DiscordBridgeKey) >= 32 && discordlink.ValidID(s.DiscordGuildID) {
		if s.StaffPilot {
			mux.HandleFunc("POST /internal/discord/suggestions", s.discordBridge)
			mux.HandleFunc("POST /internal/discord/reports", s.discordBridge)
			mux.HandleFunc("POST /internal/discord/report-status", s.discordBridge)
		}
		mux.HandleFunc("POST /internal/discord/membership", s.discordBridge)
		mux.HandleFunc("POST /internal/discord/memberships", s.discordBridge)
		mux.HandleFunc("POST /internal/discord/support", s.discordBridge)
		mux.HandleFunc("POST /internal/discord/profile", s.discordBridge)
		mux.HandleFunc("POST /internal/discord/rewards", s.discordBridge)
	}
}

var incidentKey = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,160}$`)

func (s *Server) staffWorkspace(w http.ResponseWriter, r *http.Request, t store.APIToken) {
	ctx := r.Context()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	if role == "" {
		writeError(w, 403, "dedicated staff session required")
		return
	}
	if r.URL.Path == "/api/v1/staff/suggestions" {
		s.suggestions(w, r, t.AccountID, false)
		return
	}
	actor := t.AccountID
	admin := role == "admin"
	mod := admin || role == "moderator"
	tickets := func() bool { return slices.Contains(s.AdminIDs, actor) && s.Chat.CanManageTickets(ctx, actor) }
	ops := func() bool {
		a, ok := s.Chat.StaffActivity(ctx, actor)
		return ok && (slices.Contains(a.Scopes, "services") || slices.Contains(a.Scopes, "admin") && slices.Contains(s.AdminIDs, actor))
	}
	switch r.Pattern {
	case "POST /api/v1/staff/presence":
		s.staffPresence(w, r, actor)
		return
	case "POST /api/v1/staff/alerts":
		s.staffAlerts(w, r, t, mod, tickets())
		return
	case "GET /api/v1/staff/history/{account}":
		s.staffHistory(w, r, actor, mod, tickets())
		return
	}
	if r.Pattern == "GET /api/v1/staff/session" {
		reviewOnly := role == "reviewer"
		writeJSON(w, 200, map[string]any{
			"account_id": actor, "role": role,
			"can_moderate":         mod,
			"can_manage_tickets":   !reviewOnly && tickets(),
			"can_acknowledge":      !reviewOnly && ops(),
			"can_review_community": reviewOnly || s.FluxerReviewer != nil && s.FluxerReviewer(ctx, actor),
		})
		return
	}
	db, ok := s.DB.(store.StaffQueue)
	if !ok {
		writeError(w, 503, "staff queue unavailable")
		return
	}
	respond := func(name string, v any, err error) {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, 404, "case unavailable")
		case errors.Is(err, store.ErrStaffConflict):
			writeError(w, 409, "case changed or assigned elsewhere")
		case err != nil:
			writeError(w, 503, "staff queue unavailable")
		default:
			writeJSON(w, 200, map[string]any{name: v})
		}
	}
	if strings.HasSuffix(r.Pattern, "/acknowledgements") {
		if !ops() {
			writeError(w, 403, "operations access required")
			return
		}
		if r.Method == "GET" {
			rows, err := db.StaffAcknowledgements(ctx)
			respond("acknowledgements", rows, err)
			return
		}
		var in struct{ Key string }
		if !decodeSmall(w, r, &in) {
			return
		}
		if !incidentKey.MatchString(in.Key) {
			writeError(w, 400, "invalid incident key")
			return
		}
		row, err := db.Acknowledge(ctx, in.Key, actor)
		if err == nil && row.Actor == actor {
			s.recordActivity(ctx, "service", "incident.acknowledge", "", actor, "Acknowledged incident", map[string]string{"key": in.Key})
		}
		respond("acknowledgement", row, err)
		return
	}
	guild, kind := "", "assignment"
	if strings.Contains(r.Pattern, "/reports") {
		if !mod || !discordlink.ValidID(s.DiscordGuildID) {
			writeError(w, 403, "report access unavailable")
			return
		}
		guild, kind = s.DiscordGuildID, "report"
		if r.Pattern == "GET /api/v1/staff/reports/{id}" {
			s.discordReportDetail(w, r, db, actor, guild)
			return
		}
		if r.Method == "GET" {
			rows, err := db.DiscordReports(ctx, guild)
			if err == nil {
				err = s.DB.AddAudit(ctx, actor, "discord_report.list", fmt.Sprintf("count=%d", len(rows)))
			}
			respond("reports", rows, err)
			return
		}
	} else {
		if !tickets() {
			writeError(w, 403, "ticket access required")
			return
		}
		if r.Method == "GET" {
			rows, err := db.TicketAssignments(ctx)
			respond("assignments", rows, err)
			return
		}
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var in struct{ Action, Reason string }
	if !decodeSmall(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	basic := in.Action == "assign" || in.Action == "release"
	review := in.Action == "escalate" || guild != "" && (in.Action == "close" || in.Action == "reopen")
	if err != nil || id < 1 || len(in.Reason) > 1024 || (!basic && (!review || in.Reason == "")) {
		writeError(w, 400, "invalid action, case id or reason")
		return
	}
	out, err := db.UpdateStaffCase(ctx, guild, id, actor, in.Action, in.Reason, admin)
	if err == nil {
		s.recordActivity(ctx, "moderation", kind+"."+in.Action, "", actor, fmt.Sprintf("Staff %s #%d: %s", kind, id, in.Action), nil)
	}
	respond(kind, out, err)
}

func (s *Server) discordBridge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if subtle.ConstantTimeCompare([]byte(session.BearerFromRequest(r)), []byte(s.DiscordBridgeKey)) != 1 {
		writeError(w, 401, "bridge key required")
		return
	}
	ctx := r.Context()
	if r.Pattern == "POST /internal/discord/suggestions" {
		s.suggestions(w, r, "", true)
		return
	}
	if r.Pattern == "POST /internal/discord/report-status" {
		var in struct {
			GuildID    string `json:"guild_id"`
			ReporterID string `json:"reporter_id"`
			ID         int64  `json:"id"`
		}
		if !decodeSmall(w, r, &in) {
			return
		}
		if in.GuildID != s.DiscordGuildID || !discordlink.ValidID(in.ReporterID) || in.ID <= 0 {
			writeError(w, 404, "report unavailable")
			return
		}
		db, ok := s.DB.(store.StaffQueue)
		if !ok {
			writeError(w, 503, "reports unavailable")
			return
		}
		status, err := db.DiscordReportStatus(ctx, in.GuildID, in.ReporterID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "report unavailable")
			return
		}
		if err != nil {
			writeError(w, 503, "reports unavailable")
			return
		}
		writeJSON(w, 200, map[string]any{"id": in.ID, "status": status})
		return
	}
	if r.Pattern == "POST /internal/discord/reports" {
		var in struct {
			store.DiscordReport
			Key string `json:"idempotency_key"`
		}
		if !decodeSmall(w, r, &in) {
			return
		}
		in.Reason = strings.TrimSpace(in.Reason)
		if in.GuildID != s.DiscordGuildID || !discordlink.ValidID(in.ChannelID) || !discordlink.ValidID(in.MessageID) || !discordlink.ValidID(in.ReporterID) || (in.SubjectID != "" && !discordlink.ValidID(in.SubjectID)) || in.Reason == "" || len(in.Reason) > 2048 || !incidentKey.MatchString(in.Key) {
			writeError(w, 400, "invalid report")
			return
		}
		db, ok := s.DB.(store.StaffQueue)
		if !ok {
			writeError(w, 503, "reports unavailable")
			return
		}
		id, err := db.SubmitDiscordReport(ctx, in.DiscordReport, in.Key)
		if errors.Is(err, store.ErrStaffConflict) {
			writeError(w, 409, "report key already used")
			return
		}
		if err != nil {
			writeError(w, 503, "reports unavailable")
			return
		}
		writeJSON(w, 200, map[string]int64{"id": id})
		return
	}
	var in struct {
		DiscordID string `json:"discord_id"`
		GuildID   string `json:"guild_id"`
	}
	if !decodeSmall(w, r, &in) {
		return
	}
	if r.Pattern == "POST /internal/discord/memberships" {
		s.discordMemberships(w, r, in.GuildID)
		return
	}
	if !discordlink.ValidID(in.DiscordID) {
		writeError(w, 400, "invalid Discord id")
		return
	}
	if r.Pattern == "POST /internal/discord/membership" {
		s.discordMembership(w, r, in.GuildID, in.DiscordID)
		return
	}
	link, err := s.DB.DiscordLinkByDiscordID(ctx, in.DiscordID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "lookup unavailable")
		return
	}
	if err != nil {
		writeError(w, 503, "lookup unavailable")
		return
	}
	a, err := s.Identity.GetAccount(ctx, link.AccountID)
	if err != nil || a.ID != link.AccountID || a.Status != "active" || !accounts.IsAdult(a.Birthday, time.Now()) || s.Supervision == nil || s.Supervision.SupervisedOrUnknown(ctx, a.ID) {
		writeError(w, 404, "lookup unavailable")
		return
	}
	if r.Pattern == "POST /internal/discord/profile" {
		profile := map[string]any{"display_name": a.DisplayName, "handle": a.Handle}
		if s.Companion != nil {
			if recent, err := s.Companion.Activity(ctx, a.ID); err == nil {
				profile["play_minutes"], profile["games_played"] = recent.TotalSeconds/60, len(recent.Titles)
			}
		}
		writeJSON(w, 200, profile)
		return
	}
	if r.Pattern == "POST /internal/discord/support" {
		rows, err := s.DB.ListTicketsForDiscord(ctx, in.DiscordID, a.ID, "active", 25)
		if err != nil {
			writeError(w, 503, "support unavailable")
			return
		}
		tickets := []map[string]any{}
		for _, t := range rows {
			// A Discord user may have changed OpenPak accounts.
			if t.AccountID != a.ID && !(t.AccountID == "" && t.DiscordUserID == in.DiscordID) {
				continue
			}
			tickets = append(tickets, map[string]any{"id": t.ID, "status": t.Status, "updated_at": t.UpdatedAt})
		}
		writeJSON(w, 200, map[string]any{"open_tickets": tickets})
		return
	}
	if s.DiscordRewardsActor == "" || s.Rewards == nil {
		writeError(w, 404, "lookup unavailable")
		return
	}
	sum, err := s.Rewards.AdminAccount(ctx, s.DiscordRewardsActor, a.ID)
	if err != nil {
		writeError(w, 503, "lookup unavailable")
		return
	}
	writeJSON(w, 200, map[string]int{"balance": sum.Balance})
}

func (s *Server) suggestions(w http.ResponseWriter, r *http.Request, actor string, bridge bool) {
	db, ok := s.DB.(store.Suggestions)
	if !ok || !discordlink.ValidID(s.DiscordGuildID) {
		writeError(w, 503, "suggestions unavailable")
		return
	}
	ctx := r.Context()
	if r.Method == "POST" {
		var in struct {
			store.Suggestion
			Guild string `json:"guild"`
		}
		if !decodeSmall(w, r, &in) {
			return
		}
		if bridge && in.Guild != s.DiscordGuildID {
			writeError(w, 403, "invalid guild")
			return
		}
		if !bridge || in.ID != "" {
			if !discordlink.ValidID(in.ID) || len(in.Target) > 0 && (!discordlink.ValidID(in.Target) || in.Status != "Duplicate") {
				writeError(w, 400, "invalid suggestion")
				return
			}
			var err error
			if bridge {
				if in.Delivered <= 0 && (strings.TrimSpace(in.Title) == "" || len(in.Title) > 600 || in.Votes < 0 || !store.ValidIdeaStatus(in.Status)) {
					writeError(w, 400, "invalid post")
					return
				}
				err = db.SyncIdea(ctx, s.DiscordGuildID, in.Suggestion)
			} else {
				err = db.DecideIdea(ctx, s.DiscordGuildID, actor, in.Suggestion)
			}
			if errors.Is(err, store.ErrStaffConflict) {
				writeError(w, 409, "Refresh the queue and check the status and duplicate target.")
				return
			}
			if err != nil {
				writeError(w, 503, "suggestion update failed")
				return
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
	}
	rows, err := db.Ideas(ctx, s.DiscordGuildID, bridge)
	if err != nil {
		writeError(w, 503, "suggestions unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{"guild": s.DiscordGuildID, "ideas": rows})
}
