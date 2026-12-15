package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

var mentionToken = regexp.MustCompile(`@[A-Za-z][A-Za-z0-9]{5,14}`)

// Limit per-post fanout. Ignore addresses, URLs and longer identifier prefixes.
func mentionHandles(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, word := range strings.Fields(text) {
		if strings.Contains(word, "://") {
			continue
		}
		for _, span := range mentionToken.FindAllStringIndex(word, -1) {
			if span[0] > 0 && !strings.ContainsRune("([{<'\"", rune(word[span[0]-1])) {
				continue
			}
			if rest := word[span[1]:]; rest != "" {
				r := []rune(rest)[0]
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '@' {
					continue
				}
			}
			h := strings.ToLower(word[span[0]+1 : span[1]])
			if !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
			if len(out) == 5 {
				return out
			}
		}
	}
	return out
}

func (s *Server) canMention(ctx context.Context, a, b string) bool {
	if a == b || b == "" || s.Social == nil {
		return false
	}
	rel, err := s.Social.Relationship(ctx, a, b)
	return err == nil && rel != core.RelBlockedBySelf && rel != core.RelBlockedByOther
}

func (s *Server) mentionHint(owner string) {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	for c := range s.live.clients {
		if c.account == owner {
			c.offer(liveEvent{"mentions", ""})
		}
	}
}

func (s *Server) recordMentions(parent context.Context, r store.Mention, text string) {
	handles, ok := s.Identity.(core.Handles)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	for _, handle := range mentionHandles(text) {
		id, err := handles.ResolveHandle(ctx, handle)
		if err != nil || !s.canMention(ctx, id, r.Author) || !s.Chat.CommunityEligible(ctx, id) {
			continue
		}
		if r.Channel != "" {
			if room, _ := s.Chat.VerseRoom(ctx, id, r.Channel); room != r.Community {
				continue
			}
		}
		r.Owner = id
		if s.DB.AddMention(ctx, r) == nil {
			s.mentionHint(id)
		}
	}
}

func (s *Server) handleReadMentions(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	var args struct{ Posts []string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&args) != nil || len(args.Posts) < 1 || len(args.Posts) > store.MentionPage {
		writeError(w, 400, "invalid selection")
		return
	}
	if err := s.DB.ReadMentions(r.Context(), tok.AccountID, args.Posts); err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	s.mentionHint(tok.AccountID)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

type mentionPost struct {
	ID, Body string
	Spoiler  bool
}
type mentionThread struct {
	Community string
	Posts     []mentionPost
	Bindings  map[string]verseBinding
}

func (s *Server) handleMentions(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	owner := tok.AccountID
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	base, key := os.Getenv("COMMUNITY_VERSE_URL"), os.Getenv("COMMUNITY_VERSE_KEY")
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, owner) {
		writeError(w, 403, "unavailable")
		return
	}
	q := r.URL.Query()
	offset, err := strconv.Atoi(q.Get("offset"))
	if q.Has("offset") && (err != nil || offset < 0 || offset > 100000) {
		writeError(w, 400, "invalid offset")
		return
	}
	rows, err := s.DB.Mentions(ctx, owner, offset, q.Get("unread") == "1", q.Get("private") == "1")
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	more := len(rows) > store.MentionPage
	items := []map[string]any{}
	if len(rows) > 0 {
		acct, err := s.Identity.GetAccount(ctx, owner)
		if err != nil || acct.Status != "active" {
			writeError(w, 403, "unavailable")
			return
		}
		var pid *int64
		var resolved bool
		rooms := map[string]string{}
		var games map[int64]store.Request
		threads := map[string]mentionThread{}
		for _, ref := range rows[:min(len(rows), store.MentionPage)] {
			if !s.canMention(ctx, owner, ref.Author) {
				continue
			}
			if ref.Source != "" {
				if item := s.privateMention(ctx, ref, acct.Handle); item != nil {
					items = append(items, item)
				}
				continue
			}
			if base == "" || key == "" {
				continue
			}
			if !resolved {
				pid = versePID(ctx, owner)
				resolved = true
			}
			name := "#" + ref.Channel
			if ref.Channel != "" {
				if _, seen := rooms[ref.Channel]; !seen {
					rooms[ref.Channel], _ = s.Chat.VerseRoom(ctx, owner, ref.Channel)
				}
				if rooms[ref.Channel] != ref.Community {
					continue
				}
			} else {
				if games == nil {
					titles, err := s.DB.ListRequests(ctx, "title", "")
					if err != nil {
						writeError(w, 503, "unavailable")
						return
					}
					games = map[int64]store.Request{}
					for _, g := range titles {
						games[g.ID] = g
					}
				}
				game, ok := games[ref.Game]
				if !ok || pages.VerseURL(game) != "https://verse.openpak.org/communities/"+ref.Community {
					continue
				}
				name = game.Name
			}
			thread, known := threads[ref.Root]
			if !known {
				body, _ := json.Marshal(map[string]any{"account": owner, "name": acct.DisplayName, "pid": pid, "community": ref.Community, "action": "thread", "post": ref.Root})
				data, status := verseData(ctx, base, key, body, nil)
				if status == 403 || status == 404 {
					continue
				}
				if status != 200 || json.Unmarshal(data, &thread) != nil {
					writeError(w, 503, "unavailable")
					return
				}
				threads[ref.Root] = thread
			}
			if thread.Community != ref.Community || len(thread.Posts) == 0 || thread.Posts[0].ID != ref.Root || s.versePeer(ctx, thread.Bindings[ref.Post]) != ref.Author {
				continue
			}
			parent := thread.Bindings[ref.Root]
			if parent.Service != "pakka" {
				author := s.versePeer(ctx, parent)
				if author != owner && author != ref.Author && !s.canMention(ctx, owner, author) {
					continue
				}
			}
			for _, p := range thread.Posts {
				if p.ID != ref.Post {
					continue
				}
				a, err := s.Identity.GetAccount(ctx, ref.Author)
				if err != nil || a.ID != ref.Author || a.Status != "active" || a.Handle == "" {
					continue
				}
				preview := p.Body
				if p.Spoiler {
					preview = ""
				}
				items = append(items, map[string]any{"channel": ref.Channel, "game": ref.Game, "name": name, "url": "https://verse.openpak.org/communities/" + ref.Community, "root": ref.Root, "post": ref.Post, "seen": ref.Seen, "created": ref.Created, "author": "@" + strings.TrimPrefix(a.Handle, "@"), "preview": preview, "spoiler": p.Spoiler})
				break
			}
		}
	}
	if ctx.Err() != nil {
		writeError(w, 503, "unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{"mentions": items, "more": more})
}
