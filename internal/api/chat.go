package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

// The chat surface of the mobile API (universal-social-prd US-5): the same
// messages the website shows, readable and sendable from the phone. A message
// sent here is announced to the recipient's consoles by the chat service.
//
//	GET  /api/v1/me/chat                      conversations, newest message first
//	GET  /api/v1/me/chat/{peer}?after=<id>    history with one peer, oldest first
//	POST /api/v1/me/chat/{peer}               {"body"} -> 201, the stored message
func (s *Server) registerChat(mux *http.ServeMux) {
	g := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("GET /api/v1"+pattern, h) }
	h := func(pattern string, hh http.HandlerFunc) { mux.HandleFunc("POST /api/v1"+pattern, hh) }
	g("/me/community/dms", s.auth(s.communityDM("list")))
	g("/me/community/dms/{peer}", s.auth(s.communityDM("history")))
	h("/me/community/dms/{peer}", s.auth(s.communityDM("send")))
	h("/me/community/dms/{peer}/read", s.auth(s.communityDM("read")))
	g("/me/community/news", s.auth(s.handleCommunityNews))
	g("/me/community/gifs", s.auth(s.handleCommunityGifs))
	g("/community/gif-media", s.handleCommunityGifMedia)
	g("/me/community/mentions", s.auth(s.handleMentions))
	h("/me/community/mentions/read", s.auth(s.handleReadMentions))
	h("/me/community/verse", s.auth(s.handleCommunityVerse))
	g("/me/live", bearerFromSubprotocol(s.auth(s.handleLive)))
	h("/me/chat/{peer}/read", s.auth(s.handleChatRead))
	h("/me/chat/{peer}/messages/{id}", s.auth(s.handleChatChange))
	h("/me/chat/{peer}/typing", s.auth(s.handleTyping))
	h("/me/chat-groups", s.auth(s.handleGroups))
	g("/me/chat", s.auth(s.handleChatConversations))
	g("/me/chat/{peer}", s.auth(s.handleChatHistory))
	h("/me/chat/{peer}", s.auth(s.handleChatSend))
	h("/me/community/results", s.auth(func(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
		if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), tok.AccountID) {
			writeError(w, 403, "unavailable")
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if err != nil {
			writeError(w, 400, "invalid result")
			return
		}
		pages.CommunityResults(w, r, s.DB, tok.AccountID, string(data))
	}))
	h("/me/community", s.auth(func(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 6<<20))
		if err != nil {
			http.Error(w, "Invalid command", 400)
			return
		}
		var cmd struct {
			Action, Channel, Body, Reason string
			Post                          int64
		}
		_ = json.Unmarshal(data, &cmd)
		if cmd.Channel == "" {
			cmd.Channel = "updates"
		}
		if cmd.Action == "draft_reply" {
			w.Header().Set("Cache-Control", "private, no-store")
			target, previous, allowed := s.Chat.ChannelDraftContext(r.Context(), tok.AccountID, cmd.Channel, cmd.Post)
			if !allowed {
				writeError(w, 403, "channel unavailable")
				return
			}
			if s.Support == nil {
				writeError(w, 503, "draft unavailable")
				return
			}
			bridge, _ := s.Support.Bridge.(*support.PakkaBridge)
			text, e := bridge.ChannelDraft(r.Context(), target, previous)
			if e != nil {
				writeError(w, 502, "draft unavailable")
				return
			}
			writeJSON(w, 200, map[string]string{"result": text})
			return
		}
		if cmd.Action == "download" {
			_ = s.Chat.ForwardCommunity(w, r.Context(), tok.AccountID, string(data))
			return
		}
		rec := httptest.NewRecorder()
		if _, staff := r.Context().Value(staffRoleKey{}).(string); staff {
			switch cmd.Action {
			case "dismiss", "remove", "reverse", "uphold":
				reason := strings.TrimSpace(cmd.Reason)
				if reason == "" || len(reason) > 1024 || cmd.Post <= 0 {
					writeError(w, 400, "post and moderation reason required")
					return
				}
				// Keep the reason in the private audit. Only forward the
				// existing command fields to the channel service.
				data, _ = json.Marshal(map[string]any{"action": cmd.Action, "channel": cmd.Channel, "post": cmd.Post})
				ref := fmt.Sprintf("ref=%s channel=%q post=%d", newID(), cmd.Channel, cmd.Post)
				if err := s.DB.AddAudit(r.Context(), tok.AccountID, "community."+cmd.Action+".request", ref+fmt.Sprintf(" reason=%q", reason)); err != nil {
					writeError(w, 503, "audit unavailable")
					return
				}
				defer func() {
					ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
					defer cancel()
					if err := s.DB.AddAudit(ctx, tok.AccountID, "community."+cmd.Action+".result", fmt.Sprintf("%s status=%d", ref, rec.Code)); err != nil {
						s.log.Error("community decision audit missing result", "reference", ref)
					}
				}()
			}
		}
		if !s.Chat.ForwardCommunity(rec, r.Context(), tok.AccountID, string(data)) {
			maps.Copy(w.Header(), rec.Header())
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		if cmd.Action == "read_all" && s.DB != nil {
			_ = s.DB.MarkAllVerseRead(r.Context(), tok.AccountID)
		}
		body := s.enrichCommunityUnreads(r.Context(), tok.AccountID, cmd.Action, cmd.Channel, rec.Body.Bytes())
		maps.Copy(w.Header(), rec.Header())
		w.Header().Del("Content-Length")
		w.WriteHeader(rec.Code)
		_, _ = w.Write(body)
		switch cmd.Action {
		case "", "list":
			s.live.room(tok.ID, "channel", cmd.Channel, false)
		case "send":
			if strings.Contains(cmd.Body, "@") {
				if postID := newestOwnCommunityPostID(rec.Body.Bytes(), cmd.Body); postID > 0 {
					idStr := strconv.FormatInt(postID, 10)
					s.recordMentions(r.Context(), store.Mention{
						Author:  tok.AccountID,
						Source:  "channel",
						Channel: cmd.Channel,
						Root:    idStr,
						Post:    "channel:" + idStr,
					}, cmd.Body, s.canBroadcastMentions(r.Context(), tok.AccountID, tok.ID))
				}
			}
			s.live.notifyChannelActivity(tok.ID, "channel", cmd.Channel)
		case "remove", "pin", "unpin", "like", "unlike", "join", "leave":
			s.live.room(tok.ID, "channel", cmd.Channel, true)
		}
	}))
}

func newestOwnCommunityPostID(raw []byte, expectedBody string) int64 {
	var snap struct {
		Posts []struct {
			ID   int64  `json:"id"`
			Own  bool   `json:"own"`
			Body string `json:"body"`
		} `json:"posts"`
	}
	if json.Unmarshal(raw, &snap) != nil {
		return 0
	}
	want := strings.TrimSpace(expectedBody)
	var best int64
	for _, p := range snap.Posts {
		if p.Own && strings.TrimSpace(p.Body) == want && p.ID > best {
			best = p.ID
		}
	}
	return best
}

func (s *Server) enrichCommunityUnreads(ctx context.Context, accountID, action, activeChannel string, raw []byte) []byte {
	if s.DB == nil {
		return raw
	}
	var snap map[string]json.RawMessage
	if json.Unmarshal(raw, &snap) != nil || snap["channels"] == nil {
		return raw
	}
	var channels []map[string]any
	if json.Unmarshal(snap["channels"], &channels) != nil {
		return raw
	}
	commSet := map[string]bool{}
	channelComm := make(map[int]string)
	for i, ch := range channels {
		verseURL, _ := ch["verse_url"].(string)
		cid, ok := strings.CutPrefix(verseURL, "https://verse.openpak.org/communities/")
		if !ok || cid == "" {
			continue
		}
		name, _ := ch["name"].(string)
		if action == "read" && name == activeChannel {
			_ = s.DB.MarkVerseRead(ctx, accountID, cid)
		}
		channelComm[i] = cid
		commSet[cid] = true
	}
	gameComm := map[int64]string{}
	if prefs, err := s.DB.GetCommunityChannelPrefs(ctx, accountID); err == nil && len(prefs.Games) > 0 {
		wantGames := make(map[int64]bool, len(prefs.Games))
		for _, gid := range prefs.Games {
			wantGames[gid] = true
		}
		if titles, err := s.DB.ListRequests(ctx, "title", ""); err == nil {
			for _, t := range titles {
				if !wantGames[t.ID] {
					continue
				}
				if cid, ok := strings.CutPrefix(pages.VerseURL(t), "https://verse.openpak.org/communities/"); ok && cid != "" {
					gameComm[t.ID] = cid
					commSet[cid] = true
				}
			}
		}
	}
	if len(commSet) == 0 {
		return raw
	}
	cids := make([]string, 0, len(commSet))
	for cid := range commSet {
		cids = append(cids, cid)
	}
	byAuthor, err := s.DB.VerseUnreadByAuthor(ctx, accountID, cids)
	if err != nil || len(byAuthor) == 0 {
		return raw
	}
	blocked := map[string]bool{accountID: false}
	countsByComm := map[string]int{}
	for _, row := range byAuthor {
		if row.Count <= 0 {
			continue
		}
		b, known := blocked[row.AuthorID]
		if !known {
			if s.Social != nil && !isSyntheticVerseAuthor(row.AuthorID) {
				rel, relErr := s.Social.Relationship(ctx, accountID, row.AuthorID)
				b = relErr == nil && (rel == core.RelBlockedBySelf || rel == core.RelBlockedByOther)
			}
			blocked[row.AuthorID] = b
		}
		if !b {
			countsByComm[row.CommunityID] += row.Count
		}
	}
	changed := false
	for i, cid := range channelComm {
		if cnt := countsByComm[cid]; cnt > 0 {
			existing := 0
			if v, ok := channels[i]["unread_count"].(float64); ok && v > 0 {
				existing = int(v)
			}
			channels[i]["unread"] = true
			channels[i]["unread_count"] = existing + cnt
			changed = true
		}
	}
	if len(gameComm) > 0 {
		gameUnreads := map[string]int{}
		for gid, cid := range gameComm {
			if cnt := countsByComm[cid]; cnt > 0 {
				gameUnreads[strconv.FormatInt(gid, 10)] = cnt
			}
		}
		if len(gameUnreads) > 0 {
			if encoded, err := json.Marshal(gameUnreads); err == nil {
				snap["game_unreads"] = encoded
				changed = true
			}
		}
	}
	if !changed {
		return raw
	}
	if encodedCh, err := json.Marshal(channels); err == nil {
		snap["channels"] = encodedCh
	}
	if out, err := json.Marshal(snap); err == nil {
		return out
	}
	return raw
}

func isSyntheticVerseAuthor(authorID string) bool {
	return authorID == "" || authorID == "pakka" || strings.HasPrefix(authorID, "openverse:")
}

func chatErr(w http.ResponseWriter, err error) {
	if errors.Is(err, chat.ErrUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "chat is not available on this deployment")
		return
	}
	writeError(w, http.StatusBadGateway, "chat service error")
}

func (s *Server) handleChatConversations(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	convs, err := s.Chat.Conversations(r.Context(), tok.AccountID)
	if err != nil {
		chatErr(w, err)
		return
	}
	if convs == nil {
		convs = []chat.Conversation{}
	}
	// Each conversation also names the peer's picture, as friends do.
	out := make([]map[string]any, 0, len(convs))
	for _, c := range convs {
		out = append(out, map[string]any{"peer": c.Peer, "unread": c.Unread, "newest": c.Newest, "peer_avatar_url": s.avatarURL(r.Context(), c.Peer)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": out})
}

func (s *Server) handleChatHistory(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if r.URL.Query().Get("from_mention") == "1" {
		peer := r.PathValue("peer")
		if !s.canMention(r.Context(), tok.AccountID, peer) || s.Social.CanMessage(r.Context(), tok.AccountID, peer) != nil || s.Social.CanMessage(r.Context(), peer, tok.AccountID) != nil {
			writeError(w, 403, "conversation unavailable")
			return
		}
	}
	after := int64(0)
	if v := r.URL.Query().Get("after"); v != "" {
		var perr error
		after, perr = strconv.ParseInt(v, 10, 64)
		if perr != nil {
			writeError(w, http.StatusBadRequest, "after must be a message id")
			return
		}
	}
	ms, err := s.Chat.HistoryMode(r.Context(), tok.AccountID, r.PathValue("peer"), after, r.URL.Query().Get("sync") == "1")
	if err != nil {
		chatErr(w, err)
		return
	}
	if ms == nil {
		ms = []chat.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": ms})
}

func (s *Server) handleChatSend(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var in struct {
		Filename   string `json:"filename,omitempty"`
		Attachment []byte `json:"attachment,omitempty"`
		Body       string `json:"body"`
		Nonce      string `json:"nonce"`
		ReplyTo    int64  `json:"reply_to"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.ReplyTo < 0 {
		writeError(w, 400, "invalid reply")
		return
	}
	if strings.TrimSpace(in.Body) == "" && in.Filename == "" {
		writeError(w, http.StatusBadRequest, "body required")
		return
	}
	// The core decides who may message whom; the chat service only checks friendship, and a
	// block does not end a friendship.
	switch err := s.Social.CanMessage(r.Context(), tok.AccountID, r.PathValue("peer")); {
	case errors.Is(err, core.ErrBlocked):
		writeError(w, http.StatusForbidden, "you cannot message this account")
		return
	case errors.Is(err, core.ErrNotAllowed):
		writeError(w, http.StatusForbidden, "you can only message friends")
		return
	case err != nil:
		s.log.Error("api chat: check interaction", "err", err)
		writeError(w, http.StatusBadGateway, "could not check who may be messaged")
		return
	}
	key := ""
	if in.Nonce != "" {
		if _, err := hex.DecodeString(in.Nonce); len(in.Nonce) != 32 || err != nil {
			writeError(w, 400, "invalid nonce")
			return
		}
		digest := sha256.Sum256([]byte(r.PathValue("peer") + "\x00" + in.Nonce))
		key = "native-" + hex.EncodeToString(digest[:])
	}
	m, err := s.Chat.SendFile(r.Context(), tok.AccountID, r.PathValue("peer"), in.Body, key, in.ReplyTo, in.Filename, in.Attachment)
	if err != nil {
		chatErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"message": m})
}

func (s *Server) handleChatChange(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	peer := r.PathValue("peer")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var in struct{ Action, Value string }
	if err != nil || id < 1 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in) != nil {
		writeError(w, 400, "invalid change")
		return
	}
	switch in.Action {
	case "edit", "react", "react_add", "react_remove", "pin", "unpin":
		if s.Social.CanMessage(r.Context(), tok.AccountID, peer) != nil {
			writeError(w, 403, "cannot message this account")
			return
		}
	case "delete":
	default:
		writeError(w, 400, "invalid action")
		return
	}
	m, err := s.Chat.Change(r.Context(), tok.AccountID, peer, id, in.Action, in.Value)
	if err != nil {
		chatErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"message": m})
}

func (s *Server) handleChatRead(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var in struct{ Through int64 }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&in) != nil || in.Through < 1 {
		writeError(w, 400, "invalid position")
		return
	}
	if err := s.Chat.Read(r.Context(), tok.AccountID, r.PathValue("peer"), in.Through); err != nil {
		chatErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var in chat.GroupCommand
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil {
		writeError(w, 400, "invalid group request")
		return
	}
	result, err := s.Chat.Group(r.Context(), tok.AccountID, in)
	if errors.Is(err, chat.ErrGroupUnavailable) {
		writeError(w, 403, "group unavailable")
		return
	}
	if err != nil {
		chatErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, result)
}

func (s *Server) GroupChanged(actor string, recipients []string) {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	for c := range s.live.clients {
		for _, id := range recipients {
			if c.account == id {
				c.offer(liveEvent{"groups", actor})
				break
			}
		}
	}
}
