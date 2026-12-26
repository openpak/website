package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

// Only the website resolves the requested catalogue row and signed-in account.
// Neither credentials nor caller-supplied community IDs reach OpenVerse.
func (s *Server) handleCommunityVerse(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	base, key := os.Getenv("COMMUNITY_VERSE_URL"), os.Getenv("COMMUNITY_VERSE_KEY")
	ctx := r.Context()
	if base == "" || key == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, 403, "unavailable")
		return
	}
	var input struct {
		Game                               int64
		Action, Post, Body, Channel, Emoji string
		Spoiler                            bool
		Page, Reason                       int
	}
	mediaType := r.Header.Get("Content-Type")
	video := mediaType == "video/mp4" || mediaType == "image/gif" || mediaType == "image/jpeg" || mediaType == "image/png"
	var metadata io.Reader = http.MaxBytesReader(w, r.Body, 4096)
	if video {
		if r.ContentLength < 1 || r.ContentLength > 16<<20 {
			writeError(w, 413, "Clip must be 16 MiB or smaller")
			return
		}
		h := r.Header.Get("X-OpenVerse-Post")
		if len(h) > 5464 {
			writeError(w, 400, "Invalid metadata")
			return
		}
		metadata = base64.NewDecoder(base64.URLEncoding, strings.NewReader(h))
	}
	dec := json.NewDecoder(metadata)
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF || (input.Channel == "" && input.Game < 1) || (input.Channel != "" && input.Game != 0) {
		writeError(w, 400, "invalid request")
		return
	}
	if video && input.Action != "post" && input.Action != "reply" {
		writeError(w, 400, "Expected post or reply")
		return
	}
	var id string
	canWrite := true
	if input.Channel != "" {
		id, canWrite = s.Chat.VerseRoom(ctx, tok.AccountID, input.Channel)
		if !canWrite && (input.Action == "post" || input.Action == "reply" || input.Action == "delete") {
			writeError(w, 403, "Read only")
			return
		}
	} else {
		titles, err := s.DB.ListRequests(ctx, "title", "")
		if err != nil {
			writeError(w, 503, "unavailable")
			return
		}

		for _, t := range titles {
			if t.ID == input.Game {
				id, _ = strings.CutPrefix(pages.VerseURL(t), "https://verse.openpak.org/communities/")
				break
			}
		}
	}
	if id == "" {
		writeError(w, 404, "unknown game")
		return
	}
	acct, err := s.Identity.GetAccount(ctx, tok.AccountID)
	if err != nil {
		writeError(w, 403, "unavailable")
		return
	}
	pid := versePID(ctx, tok.AccountID)
	payload := map[string]any{"account": tok.AccountID, "name": acct.DisplayName, "pid": pid, "community": id, "action": input.Action, "post": input.Post, "body": input.Body, "spoiler": input.Spoiler, "page": input.Page}
	deleting := input.Action == "delete"
	reporting := input.Action == "report"
	if reporting || deleting || input.Action == "react" || input.Action == "unreact" {
		if input.Post == "" || (!deleting && !reporting && (input.Emoji == "" || len(input.Emoji) > 64)) {
			writeError(w, 400, "Invalid post action")
			return
		}
		// Resolve the visible author before writing. Filtering the returned
		// card alone would let blocked accounts react by guessing a post ID.
		lookup, _ := json.Marshal(map[string]any{"account": tok.AccountID, "name": acct.DisplayName, "pid": pid, "community": id, "action": "profile", "post": input.Post})
		raw, status := verseData(ctx, base, key, lookup, nil)
		var binding verseBinding
		if status != 200 || json.Unmarshal(raw, &binding) != nil {
			writeError(w, 404, "Post unavailable")
			return
		}
		if deleting {
			if binding.Service != "" || s.versePeer(ctx, binding) != tok.AccountID {
				writeError(w, 404, "Post unavailable")
				return
			}
		} else if binding.Service != "pakka" {
			peer := s.versePeer(ctx, binding)
			if peer == "" || reporting && peer == tok.AccountID || peer != tok.AccountID && !s.canMention(ctx, tok.AccountID, peer) {
				writeError(w, 404, "Post unavailable")
				return
			}
		}
		if reporting {
			payload["reason"] = input.Reason
		} else if !deleting {
			payload["emoji"] = input.Emoji
		}
	}
	body, _ := json.Marshal(payload)
	var media *http.Request
	if video {
		media = r
	}
	data, status := verseData(ctx, base, key, body, media)
	if status != 200 {
		switch status {
		case 400, 403, 404, 413, 422, 429:
			writeError(w, status, "OpenVerse request declined")
		default:
			writeError(w, 503, "OpenVerse unavailable")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if reporting {
		var ack struct{ Reported string }
		if json.Unmarshal(data, &ack) != nil || ack.Reported != input.Post {
			writeError(w, 503, "Report unconfirmed")
			return
		}
		// Never echo the report note or broadcast a feed change.
		writeJSON(w, 200, map[string]string{"reported": ack.Reported})
		return
	}
	if deleting {
		var ack struct{ Deleted string }
		if json.Unmarshal(data, &ack) != nil || ack.Deleted != input.Post {
			writeError(w, 503, "Removal unconfirmed")
			return
		}
		if s.DB != nil {
			_ = s.DB.DeleteVersePost(ctx, input.Post)
		}
		s.live.notifyChannelActivity(tok.ID, "verse", id)
		writeJSON(w, 200, map[string]string{"deleted": ack.Deleted})
		return
	}
	if input.Action == "profile" {
		var binding verseBinding
		if json.Unmarshal(data, &binding) != nil {
			writeError(w, 503, "unavailable")
			return
		}
		if binding.Service == "pakka" {
			writeJSON(w, 200, map[string]string{"handle": "pakka", "relationship": "official"})
			return
		}
		peer := s.versePeer(ctx, binding)
		if peer == "" {
			writeError(w, 404, "unavailable")
			return
		}
		r.SetPathValue("peer", peer)
		s.handlePlayerCard(w, r, tok)
		return
	}
	var result map[string]json.RawMessage
	var posts []map[string]any
	var bindings map[string]verseBinding
	if json.Unmarshal(data, &result) != nil || json.Unmarshal(result["bindings"], &bindings) != nil || json.Unmarshal(result["posts"], &posts) != nil {
		writeError(w, 503, "unavailable")
		return
	}
	delete(result, "bindings")
	visible := posts[:0]
	handles := map[string]string{}
	for _, p := range posts {
		postID, _ := p["id"].(string)
		b := bindings[postID]
		if b.Service == "pakka" {
			delete(p, "canDelete")
			p["author"] = "@pakka"
		} else {
			peer := s.versePeer(ctx, b)
			if peer == "" {
				continue
			}
			handle, seen := handles[peer]
			if !seen {
				a, e := s.Identity.GetAccount(ctx, peer)
				if e == nil && a.Status == "active" && a.ID == peer && (peer == tok.AccountID || s.canMention(ctx, tok.AccountID, peer)) {
					handle = strings.TrimSpace(a.Handle)
				}
				handles[peer] = handle
			}
			if handle == "" {
				continue
			}
			if peer == tok.AccountID {
				delete(p, "canReport")
			}
			if !canWrite || peer != tok.AccountID {
				delete(p, "canDelete")
			}
			p["author"] = "@" + strings.TrimPrefix(handle, "@")
		}
		visible = append(visible, p)
	}
	if !canWrite {
		result["writable"] = json.RawMessage("false")
	}
	if input.Action == "thread" && (len(visible) == 0 || visible[0]["id"] != input.Post) {
		writeError(w, 404, "Thread unavailable")
		return
	}
	if (input.Action == "post" || input.Action == "reply") && len(visible) == 1 {
		post, _ := visible[0]["id"].(string)
		root := post
		if input.Action == "reply" {
			root = input.Post
		}
		if post != "" && s.versePeer(ctx, bindings[post]) == tok.AccountID {
			if s.DB != nil {
				_ = s.DB.RecordVersePost(ctx, id, tok.AccountID, post)
			}
			published, _ := visible[0]["body"].(string)
			s.recordMentions(ctx, store.Mention{Author: tok.AccountID, Channel: input.Channel, Game: input.Game, Community: id, Post: post, Root: root}, published, s.canBroadcastMentions(ctx, tok.AccountID, tok.ID))
		}
	}
	if s.DB != nil && input.Page <= 1 && (input.Action == "fresh" || input.Action == "popular" || input.Action == "thread") {
		_ = s.DB.MarkVerseRead(ctx, tok.AccountID, id)
	}
	result["posts"], _ = json.Marshal(visible)
	result["unavailable"], _ = json.Marshal(len(posts) - len(visible))
	switch input.Action {
	case "post", "reply", "yeah", "unyeah", "react", "unreact":
		s.live.notifyChannelActivity(tok.ID, "verse", id)
	case "fresh", "popular", "thread":
		s.live.room(tok.ID, "verse", id, false)
	}
	writeJSON(w, 200, result)
}

type verseBinding struct{ Account, Console, Service string }

func (s *Server) versePeer(ctx context.Context, b verseBinding) string {
	if b.Console == "" {
		return b.Account
	}
	pid, err := strconv.ParseInt(b.Console, 10, 64)
	if err != nil || pid < 1 || pid >= 1800000000 {
		return ""
	}
	peer, err := s.Links.AccountBySubject(ctx, "wiiu", b.Console)
	if err != nil {
		return ""
	}
	return peer
}

func versePID(ctx context.Context, account string) *int64 {
	var pid *int64
	if adapter := nnAdapter(); adapter != nil {
		if info, e := adapter.Console(ctx, "wiiu", account); e == nil {
			if f, ok := info["pid"].(float64); ok && f > 0 {
				v := int64(f)
				pid = &v
			}
		}
	}

	return pid
}
func verseData(ctx context.Context, base, key string, body []byte, media *http.Request) ([]byte, int) {
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/internal/community/verse", bytes.NewReader(body))
	if err != nil {
		return nil, 503
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Community-Key", key)
	req.Header.Set("X-Community-Projection", "cards-v2")
	if os.Getenv("COMMUNITY_OPEN_ENROLLMENT") == "1" {
		req.Header.Set("X-Community-Enroll", "member")
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if media != nil {
		req.Header.Set("Content-Type", media.Header.Get("Content-Type"))
		req.Header.Set("X-OpenVerse-Post", base64.URLEncoding.EncodeToString(body))
		req.Body = media.Body
		req.ContentLength = media.ContentLength
		req.GetBody = nil
		client.Timeout = 55 * time.Second
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, 503
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, res.StatusCode
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || !json.Valid(data) {
		return nil, 503
	}

	return data, 200
}
