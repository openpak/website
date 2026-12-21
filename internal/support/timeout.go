package support

import (
	"context"
	"fmt"
	"time"

	"github.com/openpak/website/internal/store"
)

const waitingClosure = "Hi! We haven’t heard back from you in 48 hours, so I’m closing this request for now. If you still need help, just reply here to reopen it. We’ll pick up where we left off. Thanks for getting in touch! — Pakka"

// RunWaitingClosures uses the shared website and app store. No Discord event
// is emitted and no model call is needed for this fixed reply.
func (s *Service) RunWaitingClosures(ctx context.Context, db *store.PG) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		sweep, cancel := context.WithTimeout(ctx, 15*time.Second)
		ids, err := db.CloseWaitingTickets(sweep, waitingClosure)
		cancel()
		if err != nil && ctx.Err() == nil {
			s.Log.Error("ticket timeout sweep failed", "err", err)
		}
		for _, id := range ids {
			notify, done := context.WithTimeout(ctx, 10*time.Second)
			if err := db.AddAudit(notify, "pakka:timeout", "ticket.close", fmt.Sprintf("ticket=%d waiting=48h", id)); err != nil {
				s.Log.Warn("ticket timeout audit failed", "err", err)
			}
			s.notify(notify, id)
			done()
		}
		if len(ids) > 0 {
			s.Log.Info("closed tickets waiting for player", "count", len(ids))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
