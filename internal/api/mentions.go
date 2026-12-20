package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

var mentionToken = regexp.MustCompile(`@[A-Za-z][A-Za-z0-9]{5,14}`)

const maxMentionBroadcastTargets = 5

// Limit per-post fanout. Ignore addresses, URLs and longer identifier prefixes.
func mentionHandles(text string) []string {
	return extractMentionHandles(text, nil, 5)
}

func extractMentionHandles(text string, skip map[string]bool, limit int) []string {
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
			if skip[h] {
				continue
			}
			if !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
			if limit > 0 && len(out) == limit {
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

// canBroadcastMentions reports whether the caller holds a staff Community role
// (admin, moderator, developer) via a first-party session/token. Linked plugin
// grants and regular members cannot trigger @everyone or @game/@platform/@channel alerts.
func (s *Server) canBroadcastMentions(ctx context.Context, accountID, tokenID string) bool {
	if accountID == "" || strings.HasPrefix(tokenID, "community-") {
		return false
	}
	if slices.Contains(s.AdminIDs, accountID) {
		return true
	}
	if s.Chat == nil {
		return false
	}
	role := strings.ToLower(strings.TrimSpace(s.Chat.CommunityRole(ctx, accountID)))
	return role == "admin" || role == "moderator" || role == "developer"
}

func (s *Server) mentionHint(owner string) {
	s.mentionHints([]string{owner})
}

func (s *Server) mentionHints(owners []string) {
	if len(owners) == 0 {
		return
	}
	want := make(map[string]bool, len(owners))
	for _, owner := range owners {
		if owner != "" {
			want[owner] = true
		}
	}
	if len(want) == 0 {
		return
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	for c := range s.live.clients {
		if want[c.account] {
			c.offer(liveEvent{"mentions", ""})
		}
	}
}

func (s *Server) canReceiveMention(ctx context.Context, owner string, r store.Mention) bool {
	if owner == "" || owner == r.Author || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, owner) {
		return false
	}
	if r.Author != "pakka" && !s.canMention(ctx, owner, r.Author) {
		return false
	}
	if r.Channel != "" {
		switch r.Source {
		case "channel", "announcement":
			if !s.Chat.CanReadChannel(ctx, owner, r.Channel) {
				return false
			}
		case "":
			if room, _ := s.Chat.VerseRoom(ctx, owner, r.Channel); room != r.Community {
				return false
			}
		}
	}
	return true
}

func (s *Server) allCommunityAccounts(ctx context.Context) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if entries, ok := s.rosterDirectory(ctx); ok {
		for _, e := range entries {
			add(e.AccountID)
		}
	}
	if s.DB != nil {
		if ids, err := s.DB.CommunityRoster(ctx); err == nil {
			for _, id := range ids {
				add(id)
			}
		}
		if ids, err := s.DB.AllChannelPrefAccounts(ctx); err == nil {
			for _, id := range ids {
				add(id)
			}
		}
	}
	if s.Chat != nil {
		for id := range s.Chat.CommunityRoster(ctx) {
			add(id)
		}
	}
	return out
}

func (s *Server) filterEligibleRecipients(ctx context.Context, ids []string, r store.Mention) []string {
	if len(ids) == 0 {
		return nil
	}
	ok := make([]bool, len(ids))
	forEachIndex(ctx, len(ids), rosterWorkers, func(i int) {
		ok[i] = s.canReceiveMention(ctx, ids[i], r)
	})
	var out []string
	for i, id := range ids {
		if ok[i] {
			out = append(out, id)
		}
	}
	return out
}

type broadcastTarget struct {
	kind      string // "everyone", "game", "platform", "channel"
	label     string // "@everyone", "@mk8d", "@switch", "@staff"
	gameIDs   []int64
	slug      string
	community string // mapped OpenVerse community ID for OpenVerse-backed channels
}

func (s *Server) resolveBroadcastTargets(ctx context.Context, author, text string) ([]broadcastTarget, map[string]bool) {
	tokens := mentionBroadcastTags(text)
	if len(tokens) == 0 {
		return nil, nil
	}

	type titleEntry struct {
		id      int64
		primary string
	}
	var titleIndex map[string][]titleEntry
	ensureTitleIndex := func() {
		if titleIndex != nil {
			return
		}
		titleIndex = map[string][]titleEntry{}
		if s.DB == nil {
			return
		}
		titles, err := s.DB.ListRequests(ctx, "title", "")
		if err != nil {
			return
		}
		for _, q := range titles {
			primary, aliases := titleMentionTags(q)
			if primary == "" {
				continue
			}
			entry := titleEntry{id: q.ID, primary: primary}
			for _, alias := range aliases {
				titleIndex[alias] = append(titleIndex[alias], entry)
			}
		}
	}

	var liveChannelsLoaded bool
	liveChannels := map[string]chat.CommunityChannelInfo{}
	ensureLiveChannels := func() {
		if liveChannelsLoaded {
			return
		}
		liveChannelsLoaded = true
		if s.Chat == nil || author == "" {
			return
		}
		for _, ch := range s.Chat.CommunityChannels(ctx, author) {
			name := strings.ToLower(strings.TrimSpace(ch.Name))
			if name != "" {
				liveChannels[name] = ch
			}
		}
	}

	claimed := map[string]bool{}
	seenLabels := map[string]bool{}
	var targets []broadcastTarget

	for _, tok := range tokens {
		if len(targets) >= maxMentionBroadcastTargets {
			break
		}
		if tok == "everyone" {
			claimed[tok] = true
			if !seenLabels["@everyone"] {
				seenLabels["@everyone"] = true
				targets = append(targets, broadcastTarget{kind: "everyone", label: "@everyone"})
			}
			continue
		}

		ensureTitleIndex()
		if matches := titleIndex[tok]; len(matches) > 0 {
			claimed[tok] = true
			gameIDs := make([]int64, 0, len(matches))
			primary := matches[0].primary
			for _, m := range matches {
				gameIDs = append(gameIDs, m.id)
			}
			label := "@" + primary
			if !seenLabels[label] {
				seenLabels[label] = true
				targets = append(targets, broadcastTarget{kind: "game", label: label, gameIDs: gameIDs})
			}
			continue
		}

		if platSlug, ok := platformMentionSlug(tok); ok {
			claimed[tok] = true
			label := "@" + platSlug
			if !seenLabels[label] {
				seenLabels[label] = true
				targets = append(targets, broadcastTarget{kind: "platform", label: label, slug: platSlug})
			}
			continue
		}

		ensureLiveChannels()
		if live, ok := liveChannels[tok]; ok {
			claimed[tok] = true
			if live.Category == "platforms" {
				label := "@" + live.Name
				if !seenLabels[label] {
					seenLabels[label] = true
					targets = append(targets, broadcastTarget{kind: "platform", label: label, slug: live.Name})
				}
				continue
			}
			cid := chat.RoomCommunityBySlug(live.Name)
			label := "@" + live.Name
			if !seenLabels[label] {
				seenLabels[label] = true
				targets = append(targets, broadcastTarget{kind: "channel", label: label, slug: live.Name, community: cid})
			}
			continue
		}

		if cid := chat.RoomCommunityBySlug(tok); cid != "" {
			claimed[tok] = true
			label := "@" + tok
			if !seenLabels[label] {
				seenLabels[label] = true
				targets = append(targets, broadcastTarget{kind: "channel", label: label, slug: tok, community: cid})
			}
			continue
		}

		if chSlug, ok := isChannelMentionSlug(tok); ok {
			claimed[tok] = true
			label := "@" + chSlug
			if !seenLabels[label] {
				seenLabels[label] = true
				targets = append(targets, broadcastTarget{kind: "channel", label: label, slug: chSlug})
			}
		}
	}

	return targets, claimed
}

func (s *Server) recordMentions(parent context.Context, r store.Mention, text string, allowBroadcast bool) {
	if s.DB == nil || !strings.Contains(text, "@") {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	var (
		targets []broadcastTarget
		claimed map[string]bool
	)
	if allowBroadcast {
		targets, claimed = s.resolveBroadcastTargets(ctx, r.Author, text)
	}

	// Higher-specificity direct @openpakid mentions win over @game/@platform/@channel,
	// which in turn win over @everyone.
	chosen := map[string]store.Mention{}
	assign := func(owner, target string) {
		if owner == "" || owner == r.Author {
			return
		}
		if _, exists := chosen[owner]; exists {
			return
		}
		row := r
		row.Owner = owner
		row.Target = target
		chosen[owner] = row
	}

	// 1. Direct @openpakid user handles (allowed for every community member).
	if handles, ok := s.Identity.(core.Handles); ok {
		for _, handle := range extractMentionHandles(text, claimed, 5) {
			id, err := handles.ResolveHandle(ctx, handle)
			if err != nil || !s.canReceiveMention(ctx, id, r) {
				continue
			}
			assign(id, "")
		}
	}

	// 2. Specific broadcast targets (@game, @platform, @channel) — staff & Pakka only.
	if allowBroadcast && len(targets) > 0 {
		var wantEveryone bool
		for _, tgt := range targets {
			switch tgt.kind {
			case "everyone":
				wantEveryone = true
			case "game":
				subSet := map[string]bool{}
				var subIDs []string
				for _, gid := range tgt.gameIDs {
					ids, err := s.DB.GameChannelSubscribers(ctx, gid)
					if err != nil {
						continue
					}
					for _, id := range ids {
						if !subSet[id] {
							subSet[id] = true
							subIDs = append(subIDs, id)
						}
					}
				}
				for _, id := range s.filterEligibleRecipients(ctx, subIDs, r) {
					assign(id, tgt.label)
				}
			case "platform":
				ids, err := s.DB.PlatformChannelSubscribers(ctx, tgt.slug)
				if err != nil {
					continue
				}
				for _, id := range s.filterEligibleRecipients(ctx, ids, r) {
					assign(id, tgt.label)
				}
			case "channel":
				if tgt.community != "" {
					ids, err := s.DB.VerseCommunityParticipants(ctx, tgt.community)
					if err != nil {
						continue
					}
					for _, id := range s.filterEligibleRecipients(ctx, ids, r) {
						assign(id, tgt.label)
					}
				} else if s.Chat != nil {
					allIDs := s.allCommunityAccounts(ctx)
					allowed := make([]bool, len(allIDs))
					forEachIndex(ctx, len(allIDs), rosterWorkers, func(i int) {
						id := allIDs[i]
						if s.Chat.CanReadChannel(ctx, id, tgt.slug) && s.canReceiveMention(ctx, id, r) {
							allowed[i] = true
						}
					})
					for i, id := range allIDs {
						if allowed[i] {
							assign(id, tgt.label)
						}
					}
				}
			}
		}

		// 3. @everyone — staff & Pakka only.
		if wantEveryone {
			for _, id := range s.filterEligibleRecipients(ctx, s.allCommunityAccounts(ctx), r) {
				assign(id, "@everyone")
			}
		}
	}

	if len(chosen) == 0 {
		return
	}
	batch := make([]store.Mention, 0, len(chosen))
	owners := make([]string, 0, len(chosen))
	for owner, row := range chosen {
		batch = append(batch, row)
		owners = append(owners, owner)
	}
	if s.DB.AddMentions(ctx, batch) == nil {
		s.mentionHints(owners)
	}
}

func truncateMentionPreview(text string) string {
	preview := []rune(strings.TrimSpace(text))
	if len(preview) > 180 {
		return string(preview[:180]) + "…"
	}
	return string(preview)
}

func (s *Server) channelMention(ctx context.Context, ref store.Mention, viewerHandle string) map[string]any {
	id, err := strconv.ParseInt(ref.Root, 10, 64)
	if err != nil || id < 1 || ref.Post != "channel:"+ref.Root || s.Chat == nil {
		return nil
	}
	body, authorID, ok := s.Chat.CommunityPost(ctx, ref.Owner, ref.Channel, id)
	if !ok {
		return nil
	}
	if ref.Author != "pakka" && authorID != ref.Author {
		return nil
	}
	if ref.Target == "" {
		if !slices.Contains(extractMentionHandles(body, nil, 0), normalizedMention(viewerHandle)) {
			return nil
		}
	}
	authorLabel := "@pakka"
	if ref.Author != "pakka" {
		a, err := s.Identity.GetAccount(ctx, ref.Author)
		if err != nil || a.ID != ref.Author || a.Status != "active" || a.Handle == "" {
			return nil
		}
		authorLabel = "@" + strings.TrimPrefix(a.Handle, "@")
	}
	item := map[string]any{
		"source":  "channel",
		"channel": ref.Channel,
		"name":    "#" + ref.Channel,
		"root":    ref.Root,
		"post":    ref.Post,
		"message": id,
		"seen":    ref.Seen,
		"created": ref.Created,
		"author":  authorLabel,
		"preview": truncateMentionPreview(body),
	}
	if ref.Author == "pakka" {
		item["official"] = true
	}
	if ref.Target != "" {
		item["target"] = ref.Target
	}
	return item
}

func (s *Server) announcementMention(ctx context.Context, ref store.Mention) map[string]any {
	if ref.Root == "" || !strings.HasPrefix(ref.Post, "announcement:"+ref.Root+":") || s.Chat == nil {
		return nil
	}
	revStr := strings.TrimPrefix(ref.Post, "announcement:"+ref.Root+":")
	rev, err := strconv.Atoi(revStr)
	if err != nil || rev < 1 {
		rev = 0
	}
	title, body, ok := s.Chat.CommunityAnnouncement(ctx, ref.Owner, ref.Root, rev)
	if !ok {
		return nil
	}
	preview := title
	if body != "" {
		if preview != "" {
			preview += "\n" + body
		} else {
			preview = body
		}
	}
	item := map[string]any{
		"source":   "announcement",
		"channel":  "updates",
		"name":     "#updates",
		"root":     ref.Root,
		"post":     ref.Post,
		"seen":     ref.Seen,
		"created":  ref.Created,
		"author":   "@pakka",
		"official": true,
		"preview":  truncateMentionPreview(preview),
	}
	if ref.Target != "" {
		item["target"] = ref.Target
	}
	return item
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
			if ref.Author != "pakka" && !s.canMention(ctx, owner, ref.Author) {
				continue
			}
			switch ref.Source {
			case "dm", "group":
				if item := s.privateMention(ctx, ref, acct.Handle); item != nil {
					items = append(items, item)
				}
				continue
			case "channel":
				if item := s.channelMention(ctx, ref, acct.Handle); item != nil {
					items = append(items, item)
				}
				continue
			case "announcement":
				if item := s.announcementMention(ctx, ref); item != nil {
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
			binding := thread.Bindings[ref.Post]
			authorMatches := (ref.Author == "pakka" && binding.Service == "pakka") ||
				(ref.Author != "pakka" && s.versePeer(ctx, binding) == ref.Author)
			if thread.Community != ref.Community || len(thread.Posts) == 0 || thread.Posts[0].ID != ref.Root || !authorMatches {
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
				authorLabel := "@pakka"
				official := ref.Author == "pakka"
				if !official {
					a, err := s.Identity.GetAccount(ctx, ref.Author)
					if err != nil || a.ID != ref.Author || a.Status != "active" || a.Handle == "" {
						continue
					}
					authorLabel = "@" + strings.TrimPrefix(a.Handle, "@")
				}
				preview := p.Body
				if p.Spoiler {
					preview = ""
				}
				item := map[string]any{
					"channel": ref.Channel,
					"game":    ref.Game,
					"name":    name,
					"url":     "https://verse.openpak.org/communities/" + ref.Community,
					"root":    ref.Root,
					"post":    ref.Post,
					"seen":    ref.Seen,
					"created": ref.Created,
					"author":  authorLabel,
					"preview": preview,
					"spoiler": p.Spoiler,
				}
				if official {
					item["official"] = true
				}
				if ref.Target != "" {
					item["target"] = ref.Target
				}
				items = append(items, item)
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
