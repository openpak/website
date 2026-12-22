package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/store"
)

type membership struct {
	DiscordID string   `json:"discord_id,omitempty"`
	Linked    bool     `json:"linked"`
	Platforms []string `json:"platforms"`
	Games     []string `json:"games"`
}

func (s *Server) activeMembership(ctx context.Context, l store.DiscordLink) (membership, error) {
	out := membership{Platforms: []string{}, Games: []string{}}
	if l.AccountID == "" || !discordlink.ValidID(l.DiscordID) {
		return out, errors.New("invalid link")
	}
	a, err := s.Identity.GetAccount(ctx, l.AccountID)
	if errors.Is(err, core.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if a.ID != l.AccountID || a.Status == "" {
		return out, errors.New("invalid identity")
	}
	if a.Status == "active" {
		out.Linked = true
		out.Platforms, out.Games = discordlink.SelectedRoles(l.Platforms, l.Games)
	}
	return out, nil
}

// A transient failure must never be treated as an unlink.
func (s *Server) discordMembership(w http.ResponseWriter, r *http.Request, guild, id string) {
	if guild != s.DiscordGuildID {
		writeError(w, 403, "server unavailable")
		return
	}
	l, err := s.DB.DiscordLinkByDiscordID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, 200, membership{Platforms: []string{}, Games: []string{}})
		return
	}
	if err != nil || l.DiscordID != id {
		writeError(w, 503, "membership unavailable")
		return
	}
	out, err := s.activeMembership(r.Context(), l)
	if err != nil {
		writeError(w, 503, "membership unavailable")
		return
	}
	writeJSON(w, 200, out)
}

// The bot uses a complete snapshot to remove roles on unlink. Never emit a
// partial snapshot, including during Account outages or request cancellation.
func (s *Server) discordMemberships(w http.ResponseWriter, r *http.Request, guild string) {
	if guild != s.DiscordGuildID {
		writeError(w, 403, "server unavailable")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	links, err := s.DB.ListDiscordLinks(ctx)
	if err != nil {
		writeError(w, 503, "membership unavailable")
		return
	}
	rows := make([]membership, len(links))
	var wg sync.WaitGroup
	const workers = 8
	for start := 0; start < min(workers, len(links)); start++ {
		wg.Go(func() {
			for i := start; i < len(links) && ctx.Err() == nil; i += workers {
				m, err := s.activeMembership(ctx, links[i])
				if err != nil {
					cancel()
					return
				}
				m.DiscordID = links[i].DiscordID
				rows[i] = m
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		writeError(w, 503, "membership unavailable")
		return
	}
	members := rows[:0]
	for _, m := range rows {
		if m.Linked {
			members = append(members, m)
		}
	}
	writeJSON(w, 200, map[string]any{"members": members})
}

// The report's verified Discord message author is the only subject. A link
// established after intake cannot identify the account at incident time.
func (s *Server) discordReportDetail(w http.ResponseWriter, r *http.Request, db store.StaffQueue, actor, guild string) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid report id")
		return
	}
	ctx := r.Context()
	report, err := db.DiscordReportByID(ctx, guild, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "case unavailable")
		return
	}
	if err != nil || report.ID != id || report.GuildID != guild {
		writeError(w, 503, "report unavailable")
		return
	}
	if err = s.DB.AddAudit(ctx, actor, "discord_report.inspect", fmt.Sprintf("id=%d", id)); err != nil {
		writeError(w, 503, "audit unavailable")
		return
	}
	out := map[string]any{"report": report}
	if !discordlink.ValidID(report.SubjectID) {
		writeJSON(w, 200, out)
		return
	}
	link, err := s.DB.DiscordLinkByDiscordID(ctx, report.SubjectID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && link.LinkedAt.After(report.CreatedAt)) {
		writeJSON(w, 200, out)
		return
	}
	if err != nil || link.DiscordID != report.SubjectID || link.AccountID == "" {
		writeError(w, 503, "link lookup unavailable")
		return
	}
	a, err := s.Identity.GetAccount(ctx, link.AccountID)
	if errors.Is(err, core.ErrNotFound) || (err == nil && a.Status != "active") {
		writeJSON(w, 200, out)
		return
	}
	if err != nil || a.ID != link.AccountID {
		writeError(w, 503, "account lookup unavailable")
		return
	}
	subject := map[string]any{"account_id": a.ID, "handle": a.Handle}
	if info, ok := s.Chat.MemberModeration(ctx, a.ID); ok && info.AccountID == a.ID {
		actions := []chat.ModerationAction{}
		for _, action := range info.RecentActions {
			action.Actor = ""
			actions = append(actions, action)
		}
		subject["history"] = actions
	}
	out["subject"] = subject
	writeJSON(w, 200, out)
}
