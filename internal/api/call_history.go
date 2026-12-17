package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/voice"
)

func (s *Server) saveCall(key voice.Conversation, results []voice.CallResult) {
	rows := make([]store.CallRecord, 0, len(results))
	for _, result := range results {
		target := key.Group
		if target == "" {
			target = key.First
			if result.Owner == target {
				target = key.Second
			}
		}
		rows = append(rows, store.CallRecord{Owner: result.Owner, Target: target, Group: key.Group != "", Started: result.Started, Seconds: result.Seconds, Outcome: result.Outcome})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := s.DB.RecordCalls(ctx, rows); err != nil {
		s.log.Warn("private call history write failed")
		return
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	for c := range s.live.clients {
		for _, row := range rows {
			if c.account == row.Owner {
				c.offer(liveEvent{"calls", ""})
				break
			}
		}
	}
}

func (s *Server) handleCallHistory(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, a := r.Context(), tok.AccountID
	if r.Method == http.MethodDelete {
		if err := s.DB.ClearCalls(ctx, a); err != nil {
			writeError(w, 503, "history unavailable")
			return
		}
		s.live.mu.Lock()
		for c := range s.live.clients {
			if c.account == a {
				c.offer(liveEvent{"calls", ""})
			}
		}
		s.live.mu.Unlock()
		writeJSON(w, 200, map[string]bool{"cleared": true})
		return
	}
	rows, err := s.DB.RecentCalls(ctx, a)
	if err != nil {
		writeError(w, 503, "history unavailable")
		return
	}
	type entry struct {
		store.CallRecord
		Name string `json:"name"`
	}
	out := []entry{}
	// Resolve current labels only after checking current access. Avoid repeating
	// relationship checks for multiple calls to the same person.
	var groups map[string]string
	friends := map[string]string{}
	for _, row := range rows {
		var name string
		if row.Group {
			if groups == nil {
				groups = map[string]string{}
				result, err := s.Chat.Group(ctx, a, chat.GroupCommand{Action: "list"})
				if err != nil {
					writeError(w, 503, "history unavailable")
					return
				}
				for _, g := range result.Groups {
					if g.Joined && !g.Unavailable {
						groups[g.ID] = g.Title
					}
				}
			}
			name = groups[row.Target]
		} else {
			if _, known := friends[row.Target]; !known {
				friends[row.Target] = ""
				if _, ok := s.participants(ctx, a, voice.Conversation{First: a, Second: row.Target}); ok {
					if acct, err := s.Identity.GetAccount(ctx, row.Target); err == nil {
						label := "Friend"
						if acct.Handle != "" {
							label = "@" + strings.TrimPrefix(acct.Handle, "@")
						}
						friends[row.Target] = label
					}
				}
			}
			name = friends[row.Target]
		}
		if name != "" {
			out = append(out, entry{row, name})
		}
	}
	writeJSON(w, 200, map[string]any{"calls": out})
}
