package api

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/openpak/website/internal/session"
	"github.com/openpak/website/internal/store"
)

// Only invalidations travel here. History, media and cursors stay behind the
// normal authorization checks. One pilot website process owns all connections.
type liveHub struct {
	rings   map[string]ringNotice
	mu      sync.Mutex
	clients map[*liveClient]struct{}
}
type liveClient struct {
	token, account string
	rooms          map[string]string
	pending        chan liveEvent
}
type liveEvent struct{ kind, target string }

func (h *liveHub) add(tok store.APIToken) *liveClient {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients == nil {
		h.clients = make(map[*liveClient]struct{})
	}
	n := 0
	for c := range h.clients {
		if c.token == tok.ID {
			n++
		}
	}
	if n >= 4 {
		return nil
	}
	c := &liveClient{tok.ID, tok.AccountID, map[string]string{}, make(chan liveEvent, 32)}
	h.clients[c] = struct{}{}
	// Recover the newest invitation on cold start. The normal writer still
	// validates current membership, pending state, mute and DND before disclosure.
	var latest ringNotice
	for caller, notice := range h.rings {
		if caller != c.account && time.Now().Before(notice.until) && notice.until.After(latest.until) && slices.Contains(notice.members, c.account) {
			latest = notice
		}
	}
	if latest.code != "" {
		c.offer(liveEvent{"call", latest.code})
	}
	return c
}
func (h *liveHub) remove(c *liveClient) { h.mu.Lock(); defer h.mu.Unlock(); delete(h.clients, c) }

// A successful HTTP read establishes interest, never a socket subscription
// supplied by another account. Slow clients recover dropped hints via cursor refresh.
func (h *liveHub) room(token, kind, target string, changed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.token == token {
			c.rooms[kind] = target
			continue
		}
		if changed && target != "" && c.rooms[kind] == target {
			c.offer(liveEvent{kind, target})
		}
	}
}

// notifyChannelActivity broadcasts an invalidation hint to other connected clients
// (subject to per-recipient authorization in handleLive) so sidebar unread badges
// refresh even when the viewer does not currently have that channel or game open.
func (h *liveHub) notifyChannelActivity(token, kind, target string) {
	if target == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.token == token {
			continue
		}
		c.offer(liveEvent{kind, target})
	}
}
func (c *liveClient) offer(e liveEvent) {
	select {
	case c.pending <- e:
	default:
	}
}
func (h *liveHub) direct(from, to string, typing bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.account == to {
			kind := "dm"
			if typing {
				kind = "typing"
			}
			c.offer(liveEvent{kind, from})
		} else if !typing && c.account == from {
			c.offer(liveEvent{"dm", to})
		}
	}
}

func (h *liveHub) account(accountID, kind string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.account == accountID {
			c.offer(liveEvent{kind: kind})
		}
	}
}

// CommunityDM is a recipient-only invalidation. The native bridge already
// checked the sender, mute settings and unread state. Never forward a DM payload.
func (s *Server) CommunityDM(recipient string) {
	if recipient != "" {
		s.live.account(recipient, "community-dm")
	}
}

// MessageStored also covers sends from the website using the shared chat client.
func (s *Server) MessageStored(from, to string) { s.live.direct(from, to, false) }

func (s *Server) handleTyping(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	peer := r.PathValue("peer")
	if s.Social.CanMessage(r.Context(), tok.AccountID, peer) == nil {
		s.live.direct(tok.AccountID, peer, true)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	community := r.URL.Query().Get("community_alerts") == "1"
	c := s.live.add(tok)
	if c == nil {
		writeError(w, 429, "too many connections")
		return
	}
	defer s.live.remove(c)
	// The bearer is the credential, not a cookie, so a page on another origin
	// gains nothing by opening this socket: the origin check is not needed.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{"openpak-live"},
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := ws.CloseRead(r.Context())
	raw := session.BearerFromRequest(r)
	hash := s.Sessions.HashToken(raw)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	write := func(text string) error {
		deadline, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		return ws.Write(deadline, websocket.MessageText, []byte(text))
	}
	// A stop hint only carries an ID already disclosed to this socket.
	ringing := map[string]time.Time{}
	if write("ready") != nil {
		return
	}
	for {
		var e liveEvent
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case e = <-c.pending:
		}
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		current, err := s.DB.APITokenByHash(check, hash)
		if err != nil || current.ID != tok.ID || current.AccountID != tok.AccountID {
			cancel()
			return
		}
		if _, err = s.Core.ListSessions(check, tok.CoreSessionID); err != nil {
			cancel()
			return
		}
		allow := true
		switch e.kind {
		case "":
			err = ws.Ping(check)
		case "community-dm":
			allow = false
			if community && s.FluxerHandle != nil {
				handle, checkErr := s.FluxerHandle(check, tok.AccountID)
				allow = checkErr == nil && handle != ""
			}
		case "channel":
			allow = s.Chat.CanReadChannel(check, tok.AccountID, e.target)
		case "verse":
			allow = s.Chat != nil && s.Chat.CommunityEligible != nil && s.Chat.CommunityEligible(check, tok.AccountID)
		case "call":
			allow = s.allowRing(check, tok.AccountID, e.target)
			for id, until := range ringing {
				if time.Now().After(until) {
					delete(ringing, id)
				}
			}
			if allow {
				ringing[e.target] = time.Now().Add(time.Minute)
			}
		case "call-stop":
			allow = time.Now().Before(ringing[e.target])
			delete(ringing, e.target)
		case "typing":
			states, x := s.DB.CommunityStatuses(check, []string{e.target})
			allow = x == nil && states[e.target].Status() != "invisible" && s.Social.CanMessage(check, e.target, tok.AccountID) == nil
		case "groups":
			allow = e.target == tok.AccountID || s.Social.CanMessage(check, e.target, tok.AccountID) == nil
		case "dm":
			allow = s.Social.CanMessage(check, tok.AccountID, e.target) == nil
		case "channel-prefs":
			allow = true
		}
		cancel()
		if err != nil {
			return
		}
		if !allow || e.kind == "" {
			continue
		}
		text := e.kind
		if e.kind == "typing" || e.kind == "call" || e.kind == "call-stop" {
			text += ":" + e.target
		}
		if write(text) != nil {
			return
		}
	}
}
