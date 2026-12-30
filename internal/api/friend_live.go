package api

import (
	"context"
	"os"
	"time"

	"github.com/openpak/website/internal/core"
)

// FollowFriends is independent of the optional phone push provider. A socket
// reconnect always fetches a fresh snapshot, so this cursor is process-local.
func (s *Server) FollowFriends(ctx context.Context, events core.Events) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	var cursor uint64
	initialized := false
	for {
		check, cancel := context.WithTimeout(ctx, 10*time.Second)
		if !initialized {
			head, err := core.EventHead(check, events, cursor)
			cursor = head
			initialized = err == nil
		} else {
			page, next, err := events.Poll(check, cursor, core.EventPage)
			if err == nil && next > cursor {
				s.live.friendChanges(page)
				s.autoEnrollAccounts(check, page)
				s.revokeFriendMiiOnEvents(check, page)
				cursor = next
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// The account event is addressed to one party. Both parties can have several
// sessions. Coalesce duplicate removal events and never forward IDs or actions.
func (h *liveHub) friendChanges(page []core.Event) {
	changed := map[string]bool{}
	for _, e := range page {
		switch e.Type {
		case "friend_requested", "friend_accepted", "friend_removed", "friend_changed":
			changed[e.AccountID], changed[e.SubjectID] = true, true
		}
	}
	if len(changed) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if changed[c.account] {
			c.offer(liveEvent{kind: "friends"})
		}
	}
}

func (s *Server) autoEnrollAccounts(ctx context.Context, page []core.Event) {
	if os.Getenv("COMMUNITY_OPEN_ENROLLMENT") != "1" || s.Chat == nil || s.Chat.CommunityEligible == nil {
		return
	}
	seen := make(map[string]bool)
	var eligible []string
	for _, ev := range page {
		switch ev.Type {
		case "account_created", "handle_assigned", "account_restored", "profile_updated", "account_unbanned":
		default:
			continue
		}
		if ev.AccountID == "" || seen[ev.AccountID] {
			continue
		}
		seen[ev.AccountID] = true
		if s.Chat.CommunityEligible(ctx, ev.AccountID) {
			eligible = append(eligible, ev.AccountID)
		}
	}
	if len(eligible) == 0 {
		return
	}
	enrolledAny := false
	const chunkSize = 500
	for start := 0; start < len(eligible); start += chunkSize {
		end := min(start+chunkSize, len(eligible))
		if err := s.Chat.EnrollCommunity(ctx, eligible[start:end]...); err != nil {
			if s.log != nil {
				s.log.Warn("community auto-enroll failed", "err", err)
			}
			continue
		}
		enrolledAny = true
	}
	if enrolledAny {
		s.invalidateRosterCache()
	}
}
