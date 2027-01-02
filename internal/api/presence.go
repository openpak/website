package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/lobbies"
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

type cachedRel struct {
	visible bool
	friend  bool
}

type cachedViewerRels struct {
	at   time.Time
	rels map[string]cachedRel
}

const (
	rosterRefreshTimeout = 30 * time.Second
	rosterRelCacheMaxTTL = 30 * time.Second
	rosterRelCacheMaxCap = 256
)

func (s *Server) invalidateRosterCache() {
	s.rosterMu.Lock()
	s.rosterGen++
	s.rosterAt = time.Time{}
	s.rosterEntries = nil
	s.rosterWait = nil
	s.rosterMu.Unlock()

	s.rosterRelMu.Lock()
	s.rosterRels = nil
	s.rosterRelMu.Unlock()
}

func (s *Server) invalidateViewerRelations(ids ...string) {
	s.rosterRelMu.Lock()
	defer s.rosterRelMu.Unlock()
	if len(s.rosterRels) == 0 {
		return
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		delete(s.rosterRels, id)
	}
	// Also drop any cached viewer entry that references an invalidated peer.
	for viewer, entry := range s.rosterRels {
		for _, id := range ids {
			if _, ok := entry.rels[id]; ok {
				delete(s.rosterRels, viewer)
				break
			}
		}
	}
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

func (s *Server) viewerRelations(ctx context.Context, viewer string, ids []string) ([]bool, []bool) {
	vis := make([]bool, len(ids))
	fri := make([]bool, len(ids))
	if len(ids) == 0 {
		return vis, fri
	}
	if s.RosterCacheTTL <= 0 {
		forEachIndex(ctx, len(ids), rosterWorkers, func(i int) {
			vis[i], fri[i] = s.visibleRelation(ctx, viewer, ids[i])
		})
		return vis, fri
	}

	relTTL := min(rosterRelCacheMaxTTL, s.RosterCacheTTL)
	var cached map[string]cachedRel
	s.rosterRelMu.Lock()
	if entry, ok := s.rosterRels[viewer]; ok && time.Since(entry.at) < relTTL {
		cached = entry.rels
	}
	s.rosterRelMu.Unlock()

	missingIdx := make([]int, 0)
	for i, id := range ids {
		if cached != nil {
			if rel, ok := cached[id]; ok {
				vis[i], fri[i] = rel.visible, rel.friend
				continue
			}
		}
		missingIdx = append(missingIdx, i)
	}
	if len(missingIdx) == 0 {
		return vis, fri
	}

	forEachIndex(ctx, len(missingIdx), rosterWorkers, func(j int) {
		idx := missingIdx[j]
		vis[idx], fri[idx] = s.visibleRelation(ctx, viewer, ids[idx])
	})
	if ctx.Err() != nil {
		return vis, fri
	}

	merged := make(map[string]cachedRel, len(ids))
	for k, v := range cached {
		merged[k] = v
	}
	for _, idx := range missingIdx {
		merged[ids[idx]] = cachedRel{visible: vis[idx], friend: fri[idx]}
	}

	now := time.Now()
	s.rosterRelMu.Lock()
	if s.rosterRels == nil {
		s.rosterRels = make(map[string]cachedViewerRels)
	} else if len(s.rosterRels) >= rosterRelCacheMaxCap {
		for k, v := range s.rosterRels {
			if now.Sub(v.at) >= relTTL {
				delete(s.rosterRels, k)
			}
		}
		if len(s.rosterRels) >= rosterRelCacheMaxCap {
			s.rosterRels = make(map[string]cachedViewerRels)
		}
	}
	s.rosterRels[viewer] = cachedViewerRels{at: now, rels: merged}
	s.rosterRelMu.Unlock()
	return vis, fri
}

func (s *Server) buildRosterDirectory(ctx context.Context) ([]rosterEntry, bool) {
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
	return entries, true
}

func (s *Server) startRosterRefreshLocked(baseCtx context.Context) chan struct{} {
	if s.rosterWait != nil {
		return s.rosterWait
	}
	done := make(chan struct{})
	gen := s.rosterGen
	s.rosterWait = done
	go func() {
		defer close(done)
		rctx, cancel := context.WithTimeout(baseCtx, rosterRefreshTimeout)
		defer cancel()
		entries, ok := s.buildRosterDirectory(rctx)
		s.rosterMu.Lock()
		if s.rosterGen == gen {
			if ok {
				s.rosterEntries = entries
				s.rosterAt = time.Now()
			}
			if s.rosterWait == done {
				s.rosterWait = nil
			}
		}
		s.rosterMu.Unlock()
	}()
	return done
}

func (s *Server) rosterDirectory(ctx context.Context) ([]rosterEntry, bool) {
	if s.RosterCacheTTL <= 0 {
		return s.buildRosterDirectory(ctx)
	}

	s.rosterMu.Lock()
	if s.rosterEntries != nil {
		cached := s.rosterEntries
		stale := time.Since(s.rosterAt) >= s.RosterCacheTTL
		if stale {
			s.startRosterRefreshLocked(context.Background())
		}
		s.rosterMu.Unlock()
		return cached, true
	}
	// Cold cache: coalesce concurrent callers onto one detached build so one
	// impatient client disconnecting cannot abort the warm-up for others.
	wait := s.startRosterRefreshLocked(context.WithoutCancel(ctx))
	s.rosterMu.Unlock()

	select {
	case <-wait:
	case <-ctx.Done():
		return nil, false
	}

	s.rosterMu.Lock()
	entries := s.rosterEntries
	s.rosterMu.Unlock()
	if entries == nil {
		return nil, false
	}
	return entries, true
}

func isSpecificClient(ns, client string) bool {
	c := strings.ToLower(strings.TrimSpace(client))
	return c != "" && c != strings.ToLower(strings.TrimSpace(ns)) && core.ClientLabel(ns, c) != core.ClientLabel(ns, "")
}

func (s *Server) activeConsoleSessions(ctx context.Context) (map[string]core.Presence, bool) {
	if s.ActiveSessions == nil {
		return nil, false
	}
	var rows []core.ActiveSession
	var fromCache bool
	if s.ActiveSessionsCacheTTL > 0 {
		s.activeSessMu.Lock()
		if s.activeSessRows != nil && time.Since(s.activeSessAt) < s.ActiveSessionsCacheTTL {
			rows = s.activeSessRows
			fromCache = true
		}
		s.activeSessMu.Unlock()
	}
	if !fromCache {
		var err error
		rows, err = s.ActiveSessions(ctx)
		if err != nil {
			return nil, false
		}
		if s.ActiveSessionsCacheTTL > 0 {
			s.activeSessMu.Lock()
			s.activeSessRows = rows
			s.activeSessAt = time.Now()
			s.activeSessMu.Unlock()
		}
	}
	out := make(map[string]core.Presence, len(rows))
	for _, sess := range rows {
		if sess.AccountID == "" {
			continue
		}
		old, ok := out[sess.AccountID]
		newNs := strings.ToLower(strings.TrimSpace(sess.Namespace))
		newClient := strings.ToLower(strings.TrimSpace(sess.Client))
		newHasTitle := strings.TrimSpace(sess.TitleID) != ""
		oldHasTitle := strings.TrimSpace(old.TitleID) != ""
		if !ok || (newHasTitle && !oldHasTitle) || (newHasTitle == oldHasTitle && sess.SinceUnix > old.Since.Unix()) {
			client := newClient
			if ok && old.Namespace == newNs && !isSpecificClient(newNs, client) && isSpecificClient(old.Namespace, old.Client) {
				client = old.Client
			}
			out[sess.AccountID] = core.Presence{
				Namespace: newNs,
				TitleID:   strings.TrimSpace(sess.TitleID),
				Client:    client,
				NodeID:    sess.NodeID,
				Since:     time.Unix(sess.SinceUnix, 0),
			}
		} else if ok && old.Namespace == newNs && !isSpecificClient(old.Namespace, old.Client) && isSpecificClient(newNs, newClient) {
			old.Client = newClient
			out[sess.AccountID] = old
		}
	}
	return out, true
}

func (s *Server) communityMembers(ctx context.Context, viewer string, includeOffline bool) []map[string]string {
	var (
		dir    []rosterEntry
		states map[string]store.CommunityPresence
		vis    []bool
		fri    []bool
		err    error
	)

	consoleMap, hasActiveFeed := s.activeConsoleSessions(ctx)

	if includeOffline {
		cachedDir, ok := s.rosterDirectory(ctx)
		if !ok {
			return nil
		}
		dir = append([]rosterEntry(nil), cachedDir...)
		if hasActiveFeed && len(consoleMap) > 0 {
			seen := make(map[string]bool, len(dir))
			for _, entry := range dir {
				seen[entry.AccountID] = true
			}
			var extraIDs []string
			for id := range consoleMap {
				if !seen[id] {
					extraIDs = append(extraIDs, id)
				}
			}
			if len(extraIDs) > 0 {
				sort.Strings(extraIDs)
				extraSlots := make([]rosterEntry, len(extraIDs))
				extraOK := make([]bool, len(extraIDs))
				forEachIndex(ctx, len(extraIDs), rosterWorkers, func(i int) {
					extraSlots[i], extraOK[i] = s.resolveMemberEntry(ctx, extraIDs[i], "")
				})
				for i := range extraIDs {
					if extraOK[i] {
						dir = append(dir, extraSlots[i])
					}
				}
			}
		}
		allIDs := make([]string, len(dir))
		for i, entry := range dir {
			allIDs[i] = entry.AccountID
		}
		states, err = s.DB.CommunityStatuses(ctx, allIDs)
		if err != nil {
			return nil
		}
		vis, fri = s.viewerRelations(ctx, viewer, allIDs)
	} else {
		var ids []string
		ids, err = s.DB.ActiveCommunity(ctx)
		if err != nil {
			return nil
		}
		if hasActiveFeed && len(consoleMap) > 0 {
			seen := make(map[string]bool, len(ids))
			for _, id := range ids {
				seen[id] = true
			}
			var extra []string
			for id := range consoleMap {
				if !seen[id] {
					seen[id] = true
					extra = append(extra, id)
				}
			}
			if len(extra) > 0 {
				sort.Strings(extra)
				ids = append(ids, extra...)
			}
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
			appStatus := p.Status()
			if appStatus == "invisible" {
				return
			}
			_, hasConsole := consoleMap[id]
			if appStatus == "" && !hasConsole {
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

	if !hasActiveFeed && s.Invites != nil {
		candidates := make([]string, 0, len(dir))
		for i, entry := range dir {
			if vis[i] && states[entry.AccountID].Mode != "invisible" {
				candidates = append(candidates, entry.AccountID)
			}
		}
		if len(candidates) > 0 {
			consoleMap = make(map[string]core.Presence, len(candidates))
			const chunkSize = 200
			for start := 0; start < len(candidates); start += chunkSize {
				end := min(start+chunkSize, len(candidates))
				if batch, e := s.Invites.Presence(ctx, candidates[start:end]); e == nil {
					for k, v := range batch {
						consoleMap[k] = v
					}
				}
			}
		}
	}

	var (
		titles       map[string]string
		visibleGames = make(map[string]core.Presence)
	)
	for i, entry := range dir {
		if !vis[i] {
			continue
		}
		p := states[entry.AccountID]
		if p.Status() == "invisible" {
			continue
		}
		if g, hasConsole := consoleMap[entry.AccountID]; hasConsole && p.CanShowGame() && (fri[i] || p.EffectiveAudience() == "community") && g.TitleID != "" {
			visibleGames[entry.AccountID] = g
		}
	}
	activity := lobbies.Activity(ctx, visibleGames)
	if len(visibleGames) > 0 {
		titles = pages.TitleCatalogue(ctx, s.DB)
	}

	members := []map[string]string{}
	for i, entry := range dir {
		if !vis[i] {
			continue
		}
		p := states[entry.AccountID]
		appStatus := p.Status()
		if appStatus == "invisible" {
			if !includeOffline {
				continue
			}
			members = append(members, map[string]string{
				"account_id": entry.AccountID,
				"handle":     entry.Handle,
				"avatar_url": entry.AvatarURL,
				"role":       effectiveRole(entry.Role, p.Role),
				"status":     "offline",
			})
			continue
		}
		g, hasConsole := consoleMap[entry.AccountID]
		status := appStatus
		if status == "" && hasConsole {
			status = "online"
		}
		if status == "" {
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
		if hasConsole && p.CanShowGame() {
			if g.Namespace != "" {
				row["platform"] = g.Namespace
			}
			if g.Client != "" {
				row["client"] = g.Client
				if kind := core.ClientKind(g.Namespace, g.Client); kind != "" {
					row["client_kind"] = kind
				}
			}
			if label := g.Label(); label != "" {
				row["console"] = label
			}
		}
		if hasConsole && p.CanShowGame() && (fri[i] || p.EffectiveAudience() == "community") && g.TitleID != "" {
			if name, _ := pages.FriendGame(ctx, titles, g.Namespace, g.TitleID); name != "" {
				row["game"] = name
				row["game_activity"] = activity[entry.AccountID]
			}
		}
		members = append(members, row)
	}
	if ctx.Err() != nil {
		return nil
	}
	return members
}
