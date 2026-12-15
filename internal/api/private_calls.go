package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/voice"
)

// Private IDs locate a call. They never confer membership.
func (s *Server) participants(ctx context.Context, a string, key voice.Conversation) ([]string, bool) {
	if key.Group != "" {
		// Before the first message: check current access without fetching any content.
		g, err := s.Chat.Group(ctx, a, chat.GroupCommand{Action: "history", Room: key.Group, Before: 1})
		return g.Members, err == nil && g.Room == key.Group && slices.Contains(g.Members, a)
	}
	if a != key.First && a != key.Second || key.First == key.Second || key.First == "" {
		return nil, false
	}
	return []string{key.First, key.Second}, s.Social.CanMessage(ctx, key.First, key.Second) == nil && s.Social.CanMessage(ctx, key.Second, key.First) == nil
}

func (s *Server) handleConversationCall(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Peer  string `json:"peer"`
		Group string `json:"group"`
		Start bool   `json:"start"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || (in.Peer == "") == (in.Group == "") {
		writeError(w, 400, "invalid conversation")
		return
	}
	key := voice.Conversation{Group: strings.ToLower(in.Group)}
	if in.Peer != "" {
		key.First, key.Second = tok.AccountID, strings.ToLower(in.Peer)
		if key.First > key.Second {
			key.First, key.Second = key.Second, key.First
		}
	}
	if _, ok := s.participants(r.Context(), tok.AccountID, key); !ok {
		writeError(w, 403, "conversation unavailable")
		return
	}
	room := s.Voice.ConversationRoom(key, in.Start)
	if room.Code == "" {
		writeJSON(w, 200, map[string]any{"room": nil})
		return
	}
	writeJSON(w, 200, map[string]any{"room": s.describeRoom(room, nil)})
}

func (s *Server) allowCall(ctx context.Context, a string, room voice.Room) bool {
	if room.Kind != "conversation" {
		return true
	}
	_, ok := s.participants(ctx, a, room.Conversation)
	return ok
}

type ringNotice struct {
	code    string
	members []string
	until   time.Time
}
type callAlert struct {
	recipient, code string
	deadline        time.Time
}

// StartCallPush must run before serving requests. Never block voice signaling
// on a slow provider and discard work that waited too long in the queue.
func (s *Server) StartCallPush(ctx context.Context, send func(context.Context, string) error) {
	s.callPush = make(chan callAlert, 128)
	for range 4 {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case alert := <-s.callPush:
					s.deliverCallAlert(ctx, alert, send)
				}
			}
		}()
	}
}
func (s *Server) deliverCallAlert(parent context.Context, alert callAlert, send func(context.Context, string) error) {
	ctx, cancel := context.WithDeadline(parent, alert.deadline)
	defer cancel()
	if ctx.Err() == nil && s.allowRing(ctx, alert.recipient, alert.code) && ctx.Err() == nil && s.Voice.Ringing(alert.code, alert.recipient) {
		_ = send(ctx, alert.recipient)
	}
}

func (s *Server) ring(a, code string, members []string) {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	now := time.Now()
	if s.live.rings == nil {
		s.live.rings = map[string]ringNotice{}
	}
	for id, notice := range s.live.rings {
		if now.After(notice.until) {
			delete(s.live.rings, id)
		}
	}
	if now.Before(s.live.rings[a].until) {
		return
	}
	s.live.rings[a] = ringNotice{code, slices.Clone(members), now.Add(30 * time.Second)}
	if s.callPush != nil {
		for _, id := range members {
			if id == a {
				continue
			}
			select {
			case s.callPush <- callAlert{id, code, now.Add(8 * time.Second)}:
			default:
			}
		}
	}
	for c := range s.live.clients {
		if c.account != a && slices.Contains(members, c.account) {
			c.offer(liveEvent{"call", code})
		}
	}
}

func (s *Server) allowRing(ctx context.Context, a, code string) bool {
	room, peers, ok := s.Voice.Lookup(code)
	if !ok || room.Kind != "conversation" || !s.Voice.Ringing(code, a) || len(peers) == 0 || !s.allowCall(ctx, a, room) {
		return false
	}
	for _, p := range peers {
		if p.ID == a {
			return false
		}
	}
	states, err := s.DB.CommunityStatuses(ctx, []string{a})
	if err != nil || states[a].Mode == "dnd" {
		return false
	}
	if id := room.Conversation.Group; id != "" {
		result, err := s.Chat.Group(ctx, a, chat.GroupCommand{Action: "list"})
		if err != nil {
			return false
		}
		for _, g := range result.Groups {
			if g.ID == id {
				return g.Joined && !g.Unavailable && !g.Muted
			}
		}
		return false
	}
	return true
}

func (s *Server) monitorCall(ctx context.Context, cancel context.CancelFunc, tok store.APIToken, hash string, room voice.Room) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		check, stop := context.WithTimeout(ctx, 5*time.Second)
		current, err := s.DB.APITokenByHash(check, hash)
		if err == nil {
			_, err = s.Core.ListSessions(check, tok.CoreSessionID)
		}
		allowed := err == nil && current.ID == tok.ID && current.AccountID == tok.AccountID && s.allowCall(check, tok.AccountID, room)
		stop()
		if !allowed {
			return
		}
	}
}

func (s *Server) stopRinging(a, code string) {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	for c := range s.live.clients {
		if c.account == a {
			c.offer(liveEvent{"call-stop", code})
		}
	}
}

func (s *Server) handleDeclineCall(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	room, _, ok := s.Voice.Lookup(r.PathValue("code"))
	if !ok || room.Kind != "conversation" || !s.allowCall(r.Context(), tok.AccountID, room) || !s.Voice.Decline(room.Code, tok.AccountID) {
		writeError(w, 404, "no pending invitation")
		return
	}
	s.stopRinging(tok.AccountID, room.Code)
	writeJSON(w, 200, map[string]bool{"declined": true})
}
