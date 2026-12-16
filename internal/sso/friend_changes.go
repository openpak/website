package sso

import (
	"context"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
)

// This private, single-consumer cursor is a latency optimization. A restart
// skips history. Lost hints are covered by the regular directory sweep.
type friendCursor struct {
	sync.Mutex
	version uint64
	ready   bool
}
type friendHint struct {
	From string `json:"from"`
	To   string `json:"to"`
}
type friendBatch struct {
	Ready bool         `json:"ready"`
	Pairs []friendHint `json:"pairs"`
}

func (b *NativeBridge) friendChanges(ctx context.Context, events core.Events) (friendBatch, error) {
	cursor := &b.friendEvents
	cursor.Lock()
	defer cursor.Unlock()
	out := friendBatch{Pairs: []friendHint{}}
	// Bound startup work even on an installation with a large event log.
	if !cursor.ready {
		for range 4 {
			rows, next, err := events.Poll(ctx, cursor.version, core.EventPage)
			if err != nil {
				return out, err
			}
			cursor.version = next
			if len(rows) < core.EventPage {
				cursor.ready = true
				break
			}
		}
		out.Ready = cursor.ready
		return out, nil
	}
	b.mu.RLock()
	index, fresh := b.index, time.Now().Before(b.until)
	b.mu.RUnlock()
	if !fresh {
		return out, errDenied
	}
	rows, next, err := events.Poll(ctx, cursor.version, core.EventPage)
	if err != nil {
		return out, err
	}
	// directory() replaces this immutable index in one operation. Send only
	// opaque subjects already known to Fluxer. No event payload or direction
	// is authoritative. The receiver must recheck both users and current state.
	seen := map[friendHint]bool{}
	for _, row := range rows {
		switch row.Type {
		case "friend_requested", "friend_accepted", "friend_removed", "friend_changed":
		default:
			continue
		}
		if row.Namespace != "" || row.AccountID == "" || row.SubjectID == "" || row.AccountID == row.SubjectID {
			continue
		}
		a := b.Provider.claims(Profile{ID: row.AccountID})["sub"].(string)
		z := b.Provider.claims(Profile{ID: row.SubjectID})["sub"].(string)
		if index[a] != row.AccountID || index[z] != row.SubjectID {
			continue
		}
		if a > z {
			a, z = z, a
		}
		hint := friendHint{a, z}
		if !seen[hint] {
			seen[hint] = true
			out.Pairs = append(out.Pairs, hint)
			if len(out.Pairs) == 64 {
				next = row.Version
				break
			}
		}
	}
	cursor.version = next
	out.Ready = true
	return out, nil
}
