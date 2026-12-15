package api

import (
	"context"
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
