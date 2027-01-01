package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/push"
	"github.com/openpak/website/internal/session"
	"github.com/openpak/website/internal/store"
)

type staffDesk struct {
	sync.Mutex
	online  map[string]time.Time
	devices map[string]*deskDevice
}
type deskDevice struct {
	Token                    string
	Tickets, Reports, Urgent bool
	Start, End, Offset       int
	hash, actor              string
	seen                     map[string]bool
}

func (s *Server) staffPresence(w http.ResponseWriter, r *http.Request, actor string) {
	d := &s.staffDesk
	d.Lock()
	if d.online == nil {
		d.online = make(map[string]time.Time)
	}
	now := time.Now()
	d.online[actor] = now
	var ids []string
	for k, last := range d.online {
		if now.Sub(last) > 90*time.Second {
			delete(d.online, k)
		} else {
			ids = append(ids, k)
		}
	}
	d.Unlock()
	slices.Sort(ids)
	writeJSON(w, 200, map[string]any{"online": ids})
}

func (s *Server) staffHistory(w http.ResponseWriter, r *http.Request, actor string, mod, tickets bool) {
	id := r.PathValue("account")
	if !mod || !incidentKey.MatchString(id) {
		writeError(w, 403, "moderator access required")
		return
	}
	ctx := r.Context()
	a, err := s.Identity.GetAccount(ctx, id)
	if err != nil || a.ID != id {
		writeError(w, 404, "account unavailable")
		return
	}
	if s.DB.AddAudit(ctx, actor, "staff.history", id) != nil {
		writeError(w, 503, "audit unavailable")
		return
	}
	out := map[string]any{}
	if tickets {
		rows, e := s.DB.ListTickets(ctx, store.TicketFilter{AccountID: id}, 100)
		if e == nil {
			result := []any{}
			for _, t := range rows {
				if t.AccountID == id {
					result = append(result, ticketJSON(t))
				}
			}
			out["tickets"] = result
		}
	}
	if db, ok := s.DB.(store.StaffQueue); ok && discordlink.ValidID(s.DiscordGuildID) {
		link, e := s.DB.DiscordLinkByAccount(ctx, id)
		if errors.Is(e, store.ErrNotFound) {
			out["reports"] = []any{}
		}
		if e == nil && link.AccountID == id && discordlink.ValidID(link.DiscordID) && !link.LinkedAt.IsZero() {
			rows, e := db.DiscordReports(ctx, s.DiscordGuildID)
			if e == nil {
				result := []any{}
				for _, v := range rows {
					if v.GuildID == s.DiscordGuildID && v.SubjectID == link.DiscordID && !v.CreatedAt.Before(link.LinkedAt) {
						result = append(result, map[string]any{"id": v.ID, "status": v.Status, "created_at": v.CreatedAt})
					}
				}
				out["reports"] = result
			}
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) staffAlerts(w http.ResponseWriter, r *http.Request, t store.APIToken, mod, tickets bool) {
	d := &s.staffDesk
	var p deskDevice
	if !decodeSmall(w, r, &p) {
		return
	}
	if p.Start < 0 || p.End < 0 || p.Start >= 1440 || p.End >= 1440 || p.Offset < -840 || p.Offset > 840 || len(p.Token) > 4096 || !s.Delivery.Accepts(p.Token) {
		writeError(w, 400, "invalid alert preferences")
		return
	}
	p.actor = t.AccountID
	p.hash = s.Sessions.HashToken(session.BearerFromRequest(r))
	p.Tickets = p.Tickets && tickets
	p.Reports = p.Reports && mod
	d.Lock()
	defer d.Unlock()
	if d.devices == nil {
		writeError(w, 503, "Background alerts are not configured on this server.")
		return
	}
	for key, old := range d.devices {
		if old.hash == p.hash || (old.Token == p.Token && old.actor == p.actor) {
			if old.hash == p.hash && old.Token == p.Token {
				p.seen = old.seen
			}
			delete(d.devices, key)
		}
	}
	if p.Token != "" && (p.Tickets || p.Reports) {
		d.devices[p.hash] = &p
	}
	writeJSON(w, 200, map[string]bool{"enabled": d.devices[p.hash] != nil})
}

func (s *Server) StartStaffPush(ctx context.Context, sender push.Sender) {
	d := &s.staffDesk
	d.devices = make(map[string]*deskDevice)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				d.Lock()
				var devices []*deskDevice
				for _, p := range d.devices {
					devices = append(devices, p)
				}
				d.Unlock()
				for _, p := range devices {
					c, cancel := context.WithTimeout(ctx, 20*time.Second)
					s.checkDesk(c, p, sender)
					cancel()
				}
			}
		}
	}()
}

func (p *deskDevice) quiet(now time.Time) bool {
	m := (now.UTC().Hour()*60 + now.UTC().Minute() - p.Offset + 1440) % 1440
	if p.Start > p.End {
		return m >= p.Start || m < p.End
	}
	return m >= p.Start && m < p.End
}

func (s *Server) checkDesk(ctx context.Context, p *deskDevice, sender push.Sender) {
	d := &s.staffDesk
	remove := func() {
		d.Lock()
		defer d.Unlock()
		if d.devices[p.hash] == p {
			delete(d.devices, p.hash)
		}
	}
	t, err := s.DB.APITokenByHash(ctx, p.hash)
	if err != nil || t.AccountID != p.actor || staffTokenIdle(t, time.Now()) {
		remove()
		return
	}
	if _, err = s.Core.ListSessions(ctx, t.CoreSessionID); err != nil {
		return
	}
	a, err := s.Identity.GetAccount(ctx, p.actor)
	if err != nil || a.ID != p.actor {
		return
	}
	role := s.staffRole(ctx, a)
	if role == "" {
		remove()
		return
	}
	db, ok := s.DB.(store.StaffQueue)
	if !ok {
		return
	}
	next := map[string]bool{}
	target := ""
	add := func(kind string, id int64, urgent bool) {
		if p.Urgent && !urgent {
			return
		}
		route := kind + "/" + strconv.FormatInt(id, 10)
		key := route
		if urgent {
			key += "!"
		}
		next[key] = true
		if p.seen != nil && !p.seen[key] && (target == "" || urgent) {
			target = route
		}
	}
	if p.Tickets && slices.Contains(s.AdminIDs, p.actor) && s.Chat.CanManageTickets(ctx, p.actor) {
		rows, e := s.DB.ListTickets(ctx, store.TicketFilter{Status: "open"}, 100)
		if e != nil {
			return
		}
		assignments, e := db.TicketAssignments(ctx)
		if e != nil {
			return
		}
		for _, v := range rows {
			add("support/open", v.ID, false)
		}
		for _, v := range assignments {
			if v.Status == "escalated" {
				add("support/escalated", v.ID, true)
			}
		}
	}
	if p.Reports && (role == "moderator" || role == "admin") && discordlink.ValidID(s.DiscordGuildID) {
		rows, e := db.DiscordReports(ctx, s.DiscordGuildID)
		if e != nil {
			return
		}
		for _, v := range rows {
			if v.Status != "closed" {
				add("reports", v.ID, v.Status == "escalated")
			}
		}
	}
	d.Lock()
	current := d.devices[p.hash] == p
	d.Unlock()
	if !current {
		return
	}
	if target != "" && !p.quiet(time.Now()) {
		err = sender.Send(ctx, p.Token, "OpenPak Staff", "New queue activity. Sign in to review.", map[string]string{"type": "staff", "route": target})
		if errors.Is(err, push.ErrGone) {
			remove()
			return
		}
		if err != nil {
			return
		}
	}
	d.Lock()
	p.seen = next
	d.Unlock()
}
