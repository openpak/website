package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

const rosterWorkers = 16

type rosterEntry struct {
	AccountID string
	Handle    string
	AvatarURL string
	Role      string
}

func (s *Server) handlePresence(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), tok.AccountID) {
		writeError(w, 403, "Community unavailable")
		return
	}
	var input struct {
		Mode           string
		Idle, Roster   bool
		IncludeOffline bool `json:"include_offline"`
		Audience       string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || !slices.Contains([]string{"", "friends", "community", "nobody"}, input.Audience) || !slices.Contains([]string{"", "online", "away", "dnd", "invisible"}, input.Mode) {
		writeError(w, 400, "unknown status")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	role := s.Chat.CommunityRole(ctx, tok.AccountID)
	p, e := s.DB.SetCommunityPresence(r.Context(), tok.AccountID, input.Mode, input.Idle, store.PresenceOptions{Role: role, Audience: input.Audience})
	if e != nil {
		writeError(w, 503, "status unavailable")
		return
	}
	out := map[string]any{"mode": p.Mode, "status": p.Status(), "audience": p.Audience}
	if input.Roster {
		timeout := 4 * time.Second
		if input.IncludeOffline {
			timeout = 10 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		out["members"] = s.communityMembers(ctx, tok.AccountID, input.IncludeOffline)
	}
	writeJSON(w, 200, out)
}

func forEachIndex(ctx context.Context, total, workers int, fn func(int)) {
	if total <= 0 {
		return
	}
	if workers > total {
		workers = total
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(next.Add(1) - 1)
				if idx >= total {
					return
				}
				fn(idx)
			}
		}()
	}
	wg.Wait()
}

func effectiveRole(entryRole, stateRole string) string {
	if entryRole != "" && entryRole != "member" {
		return entryRole
	}
	if stateRole != "" {
		return stateRole
	}
	if entryRole != "" {
		return entryRole
	}
	return "member"
}

func (s *Server) invalidateRosterCache() {
	s.rosterMu.Lock()
	s.rosterAt = time.Time{}
	s.rosterEntries = nil
	s.rosterMu.Unlock()
}

func (s *Server) resolveMemberEntry(ctx context.Context, id, role string) (rosterEntry, bool) {
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, id) {
		return rosterEntry{}, false
	}
	acct, err := s.Identity.GetAccount(ctx, id)
	if err != nil || acct.Status != "active" || acct.ID != id || acct.Handle == "" {
		return rosterEntry{}, false
	}
	return rosterEntry{
		AccountID: id,
		Handle:    acct.Handle,
		AvatarURL: s.avatarURL(ctx, id),
		Role:      role,
	}, true
}

func (s *Server) visibleRelation(ctx context.Context, viewer, id string) (visible, friend bool) {
	if viewer == id {
		return true, true
	}
	rel, err := s.Social.Relationship(ctx, viewer, id)
	if err != nil || rel == core.RelBlockedByOther || rel == core.RelBlockedBySelf {
		return false, false
	}
	return true, rel == core.RelFriends
}

func (s *Server) rosterDirectory(ctx context.Context) ([]rosterEntry, bool) {
	if s.RosterCacheTTL > 0 {
		s.rosterMu.Lock()
		if s.rosterEntries != nil && time.Since(s.rosterAt) < s.RosterCacheTTL {
			cached := s.rosterEntries
			s.rosterMu.Unlock()
			return cached, true
		}
		s.rosterMu.Unlock()
	}

	ids, err := s.DB.CommunityRoster(ctx)
	if err != nil {
		return nil, false
	}
	var rosterRoles map[string]string
	if s.Chat != nil {
		rosterRoles = s.Chat.CommunityRoster(ctx)
		if len(rosterRoles) > 0 {
			seen := make(map[string]bool, len(ids))
			for _, id := range ids {
				seen[id] = true
			}
			extra := make([]string, 0, len(rosterRoles))
			for id := range rosterRoles {
				if !seen[id] {
					seen[id] = true
					extra = append(extra, id)
				}
			}
			sort.Strings(extra)
			ids = append(ids, extra...)
		}
	}

	slots := make([]rosterEntry, len(ids))
	ok := make([]bool, len(ids))
	forEachIndex(ctx, len(ids), rosterWorkers, func(i int) {
		slots[i], ok[i] = s.resolveMemberEntry(ctx, ids[i], rosterRoles[ids[i]])
	})
	if ctx.Err() != nil {
		return nil, false
	}

	entries := make([]rosterEntry, 0, len(ids))
	for i := range ids {
		if ok[i] {
			entries = append(entries, slots[i])
		}
	}
	if s.RosterCacheTTL > 0 {
		s.rosterMu.Lock()
		s.rosterEntries = entries
		s.rosterAt = time.Now()
		s.rosterMu.Unlock()
	}
	return entries, true
}

func (s *Server) communityMembers(ctx context.Context, viewer string, includeOffline bool) []map[string]string {
	var (
		dir    []rosterEntry
		states map[string]store.CommunityPresence
		vis    []bool
		fri    []bool
		err    error
	)

	if includeOffline {
		var ok bool
		dir, ok = s.rosterDirectory(ctx)
		if !ok {
			return nil
		}
		allIDs := make([]string, len(dir))
		for i, entry := range dir {
			allIDs[i] = entry.AccountID
		}
		states, err = s.DB.CommunityStatuses(ctx, allIDs)
		if err != nil {
			return nil
		}
		vis = make([]bool, len(dir))
		fri = make([]bool, len(dir))
		forEachIndex(ctx, len(dir), rosterWorkers, func(i int) {
			vis[i], fri[i] = s.visibleRelation(ctx, viewer, dir[i].AccountID)
		})
	} else {
		var ids []string
		ids, err = s.DB.ActiveCommunity(ctx)
		if err != nil {
			return nil
		}
		states, err = s.DB.CommunityStatuses(ctx, ids)
		if err != nil {
			return nil
		}
		dir = make([]rosterEntry, len(ids))
		vis = make([]bool, len(ids))
		fri = make([]bool, len(ids))
		forEachIndex(ctx, len(ids), rosterWorkers, func(i int) {
			id := ids[i]
			p := states[id]
			status := p.Status()
			if status == "" || status == "invisible" {
				return
			}
			v, fr := s.visibleRelation(ctx, viewer, id)
			if !v {
				return
			}
			entry, ok := s.resolveMemberEntry(ctx, id, "")
			if !ok {
				return
			}
			dir[i] = entry
			vis[i] = true
			fri[i] = fr
		})
	}

	if ctx.Err() != nil {
		return nil
	}

	members := []map[string]string{}
	var playing []string
	for i, entry := range dir {
		if !vis[i] {
			continue
		}
		p := states[entry.AccountID]
		status := p.Status()
		onlineVisible := status != "" && status != "invisible"
		if !onlineVisible {
			if !includeOffline {
				continue
			}
			status = "offline"
		}
		row := map[string]string{
			"account_id": entry.AccountID,
			"handle":     entry.Handle,
			"avatar_url": entry.AvatarURL,
			"role":       effectiveRole(entry.Role, p.Role),
			"status":     status,
		}
		members = append(members, row)
		if onlineVisible && p.CanShowGame() && (fri[i] || p.Audience == "community") {
			playing = append(playing, entry.AccountID)
		}
	}

	if len(playing) > 0 {
		games := make(map[string]core.Presence, len(playing))
		const chunkSize = 200
		for start := 0; start < len(playing); start += chunkSize {
			end := min(start+chunkSize, len(playing))
			if batch, e := s.Invites.Presence(ctx, playing[start:end]); e == nil {
				for k, v := range batch {
					games[k] = v
				}
			}
		}
		if len(games) > 0 {
			titles := pages.TitleCatalogue(ctx, s.DB)
			for _, m := range members {
				if g, ok := games[m["account_id"]]; ok && slices.Contains(playing, m["account_id"]) {
					if name, _ := pages.FriendGame(ctx, titles, g.Namespace, g.TitleID); name != "" {
						m["game"] = name
					}
				}
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return members
}
