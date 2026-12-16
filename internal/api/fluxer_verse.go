package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/openpak/website/internal/sso"
	"github.com/openpak/website/internal/store"
)

// Fluxer receives only the fields needed for text discussions.
type fluxerPost struct {
	Reactions         map[string]int
	MyReactions       map[string]bool
	Attachment, Video bool
	ID, Author, Body  string
	Spoiler           bool
	Replies, Yeahs    int
}
type fluxerFeed struct {
	CanReactEmoji   bool
	Community, Name string
	Writable, More  bool
	Posts           []fluxerPost
}
type fluxerQuery struct {
	media                              []byte
	Game                               int64
	Channel, Action, Post, Body, Emoji string
	Spoiler                            bool
	Page                               int
}
type fluxerDraft struct {
	query           fluxerQuery
	code, community string
	until           time.Time
}
type fluxerDrafts struct {
	sync.Mutex
	entries map[string]fluxerDraft
}

func (d *fluxerDrafts) save(account string, q fluxerQuery, community string) string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return ""
	}
	code := hex.EncodeToString(buf[:])
	d.Lock()
	defer d.Unlock()
	if d.entries == nil {
		d.entries = make(map[string]fluxerDraft)
	}
	now := time.Now()
	for id, v := range d.entries {
		if !now.Before(v.until) {
			delete(d.entries, id)
		}
	}
	// Enforce a separate byte budget, excluding the draft being replaced.
	size := len(q.media)
	for id, v := range d.entries {
		if id != account {
			size += len(v.query.media)
		}
	}
	if size > 64<<20 || len(d.entries) >= 2048 {
		return ""
	}
	d.entries[account] = fluxerDraft{q, code, community, now.Add(5 * time.Minute)}
	time.AfterFunc(5*time.Minute, func() { d.consume(account, code) })
	return code
}
func (d *fluxerDrafts) consume(account, code string) (fluxerDraft, bool) {
	d.Lock()
	defer d.Unlock()
	v, ok := d.entries[account]
	if !ok || v.code != code {
		return fluxerDraft{}, false
	}
	delete(d.entries, account)
	return v, time.Now().Before(v.until)
}

// Use the app's authorized handler, including its identity binding, block
// checks, mention notifications and live updates. No bearer is issued.
type verseBuffer struct {
	bytes.Buffer
	status int
	header http.Header
}

func (b *verseBuffer) Header() http.Header    { return b.header }
func (b *verseBuffer) WriteHeader(status int) { b.status = status }
func (s *Server) fluxerFeed(ctx context.Context, account string, q fluxerQuery, expected string) (fluxerFeed, bool) {
	raw, _ := json.Marshal(q)
	body := raw
	if len(q.media) > 0 {
		body = q.media
	}
	r, err := http.NewRequestWithContext(ctx, "POST", "/me/community/verse", bytes.NewReader(body))
	if err != nil {
		return fluxerFeed{}, false
	}
	if len(q.media) > 0 {
		r.Header.Set("Content-Type", http.DetectContentType(q.media))
		r.Header.Set("X-OpenVerse-Post", base64.URLEncoding.EncodeToString(raw))
	}
	b := verseBuffer{status: 200, header: make(http.Header)}
	s.communityVerse(&b, r, store.APIToken{AccountID: account, ID: "fluxer-" + account}, expected)
	var feed fluxerFeed
	if b.status != 200 || json.Unmarshal(b.Bytes(), &feed) != nil || feed.Community == "" || expected != "" && feed.Community != expected {
		return fluxerFeed{}, false
	}
	return feed, true
}

var verseRef = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var verseRoom = regexp.MustCompile("^#[a-z0-9-]{1,48}$")

const verseHelp = "**OpenVerse** · Find a game with `!games`. Send `!verse 42` with its number, or `!verse #english` for a connected channel. Add `popular` for popular posts.\nUse `!verse 42 draft Hello` or `!verse 42 reply POST Hello`. For spoilers, use `spoiler` or `spoiler-reply` instead. Review the preview before publishing publicly."
const verseUnavailable = "OpenVerse unavailable or access denied. Check the game, channel or post."

func versePlain(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || (unicode.In(r, unicode.Cf) && r != 0x200D) {
			return ' '
		}
		if r == 96 {
			return 'ˋ'
		}
		return r
	}, s)
	runes := []rune(s)
	if len(runes) > n {
		return string(runes[:n]) + "…"
	}
	return s
}
func verseRead(q fluxerQuery) fluxerQuery {
	read := fluxerQuery{Game: q.Game, Channel: q.Channel, Action: "fresh"}
	if q.Post != "" {
		read.Action = "thread"
		read.Post = q.Post
	}
	return read
}

func (s *Server) FluxerVerse(ctx context.Context, account, command string) (string, bool) {
	return s.FluxerVerseMedia(ctx, account, command, nil)
}

// FluxerVerseMedia takes ownership of one bounded file from the private
// socket. It never follows a message URL or sends a draft to OpenVerse.
func (s *Server) FluxerVerseMedia(ctx context.Context, account, command string, media []byte) (string, bool) {
	return s.fluxerVerse(ctx, account, command, media, nil, nil)
}

// FluxerVersePreview gets one stored attachment only after the app has
// resolved the viewer, public community and visible posts. No arbitrary
// URLs, forwarded credentials, external embeds or redirects are accepted.
func (s *Server) FluxerVersePreview(ctx context.Context, account, command string) (string, []byte, bool) {
	// Only menu actions can request an exact file. Re-read the visible
	// thread page, then check the selected ID before fetching any bytes.
	var file string
	if rest, guided := strings.CutPrefix(command, "file "); guided {
		file, command, _ = strings.Cut(rest, " ")
		if !verseRef.MatchString(file) || !strings.HasPrefix(command, "!verse ") {
			return "", nil, false
		}
	}
	var selected fluxerPost
	text, ok := s.fluxerVerse(ctx, account, command, nil, &selected, nil)
	if file != "" {
		if !ok || selected.ID != file {
			return "This attachment is no longer available on this page.", nil, true
		}
		text = "OpenVerse · `" + versePlain(selected.Author, 36) + "`"
	}
	if !ok || selected.ID == "" {
		return text, nil, ok
	}
	data := readVerseAttachment(ctx, selected)
	if len(data) == 0 {
		text += "\nAttachment unavailable."
	}
	return text, data, true
}

func readVerseAttachment(ctx context.Context, post fluxerPost) []byte {
	if !verseRef.MatchString(post.ID) || post.Video == post.Attachment {
		return nil
	}
	suffix, limit := "/media", int64(8<<20)
	if post.Video {
		suffix, limit = "/video", 16<<20
	}
	url := strings.TrimRight(os.Getenv("COMMUNITY_VERSE_URL"), "/") + "/posts/" + post.ID + suffix
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > limit {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil
	}
	mime := http.DetectContentType(raw)
	if mime != res.Header.Get("Content-Type") {
		return nil
	}
	if post.Video && mime == "video/mp4" || post.Attachment && (mime == "image/gif" || mime == "image/png" || mime == "image/jpeg") {
		return raw
	}
	return nil
}

// FluxerVerseMenu only reads game feeds and stages private drafts. Publishing
// and cancellation still require the account-bound, single-use operation.
func (s *Server) FluxerVerseMenu(ctx context.Context, account, command string, media []byte) (sso.VerseMenuReply, bool) {
	var m sso.VerseMenuReply
	value, ok := s.fluxerVerse(ctx, account, command, media, nil, &m)
	m.Value = value
	return m, ok
}

func (s *Server) fluxerVerse(ctx context.Context, account, command string, media []byte, preview *fluxerPost, menu *sso.VerseMenuReply) (string, bool) {
	if account == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, account) {
		return "", false
	}
	args := strings.SplitN(command, " ", 3)
	if args[0] != "!verse" || len(args) < 2 || strings.ContainsAny(command, "\n\r") {
		return verseHelp, true
	}
	target := args[1]
	if menu != nil {
		if game, err := strconv.ParseInt(target, 10, 64); err != nil || game <= 0 || strconv.FormatInt(game, 10) != target {
			return "", false
		}
		if len(args) == 3 {
			op, _, _ := strings.Cut(args[2], " ")
			switch op {
			case "fresh", "popular", "draft", "spoiler", "thread", "reveal", "reply", "spoiler-reply":
			default:
				return "", false
			}
		}
	}
	if preview != nil {
		if target == "publish" || target == "cancel" {
			return "", false
		}
		if len(args) == 3 {
			action, _, _ := strings.Cut(args[2], " ")
			switch action {
			case "fresh", "popular", "thread", "reveal":
			default:
				return "", false
			}
		}
	}
	attachment := ""
	if media != nil {
		if len(args) != 3 || target == "publish" || target == "cancel" {
			return "Attach a file only to a new draft or reply.", true
		}
		action, _, _ := strings.Cut(args[2], " ")
		switch action {
		case "draft", "reply", "spoiler", "spoiler-reply":
		default:
			return "Attach a file only to a new draft or reply.", true
		}
		mime := http.DetectContentType(media)
		switch mime {
		case "image/png", "image/jpeg", "image/gif":
			if len(media) > 8<<20 {
				return "Images and GIFs must be at most 8 MiB.", true
			}
		case "video/mp4":
			if len(media) > 16<<20 {
				return "MP4 videos must be at most 16 MiB.", true
			}
		default:
			return "Unsupported attachment. Choose a PNG, JPEG, GIF or MP4.", true
		}
		digest := sha256.Sum256(media)
		attachment = fmt.Sprintf("Attachment · %s · %d bytes · SHA-256 `%x`\n", mime, len(media), digest[:8])
	}
	if target == "publish" || target == "cancel" {
		if len(args) != 3 {
			return verseHelp, true
		}
		d, ok := s.verseDrafts.consume(account, args[2])
		if !ok {
			return "Draft expired, cancelled or already used. Check the feed before trying again.", true
		}
		if target == "cancel" {
			return "Draft cancelled.", true
		}
		feed, ok := s.fluxerFeed(ctx, account, verseRead(d.query), d.community)
		if !ok || !feed.Writable {
			return "Draft discarded. The destination is no longer available for posting.", true
		}
		published, ok := s.fluxerFeed(ctx, account, d.query, d.community)
		if !ok || len(published.Posts) != 1 || !verseRef.MatchString(published.Posts[0].ID) {
			return "Publication unconfirmed. Check the feed before trying again.", true
		}
		if len(d.query.media) > 0 {
			post := published.Posts[0]
			video := http.DetectContentType(d.query.media) == "video/mp4"
			if video != post.Video || video == post.Attachment {
				return "Post created, but the attachment was not confirmed. Check OpenVerse before trying again.", true
			}
		}
		return fmt.Sprintf("Published publicly in OpenVerse · `%s` · post `%s`.", versePlain(feed.Name, 70), published.Posts[0].ID), true
	}
	var q fluxerQuery
	if verseRoom.MatchString(target) {
		q.Channel = target[1:]
	} else {
		game, err := strconv.ParseInt(target, 10, 64)
		if err != nil || game < 1 || strconv.FormatInt(game, 10) != target {
			return verseHelp, true
		}
		q.Game = game
	}
	op, rest := "fresh", ""
	if len(args) == 3 {
		op, rest, _ = strings.Cut(args[2], " ")
	}
	switch op {
	case "draft", "spoiler", "reply", "spoiler-reply":
		q.Action = "post"
		q.Spoiler = strings.HasPrefix(op, "spoiler")
		if strings.HasSuffix(op, "reply") {
			q.Action = "reply"
			q.Post, rest, _ = strings.Cut(rest, " ")
			if !verseRef.MatchString(q.Post) {
				return verseHelp, true
			}
		}
		q.Body = strings.TrimSpace(rest)
		if versePlain(q.Body, 280) != q.Body && utf8.RuneCountInString(q.Body) <= 280 {
			return "Remove control characters and backticks before previewing.", true
		}
		if q.Body == "" || utf8.RuneCountInString(q.Body) > 280 {
			return "Use 1–280 characters for the message.", true
		}
		feed, ok := s.fluxerFeed(ctx, account, verseRead(q), "")
		if !ok || !feed.Writable {
			return "This destination is read-only or unavailable.", true
		}
		q.media = media
		code := s.verseDrafts.save(account, q, feed.Community)
		if code == "" {
			return "Could not save this draft.", true
		}
		kind := "post"
		if q.Post != "" {
			kind = "reply to " + q.Post
		}
		if q.Spoiler {
			kind += " · spoiler"
		}
		if menu != nil {
			menu.Thread = q.Post
			menu.Game, menu.Draft, menu.Spoiler = target, code, q.Spoiler
			return fmt.Sprintf("**Private preview · %s** · `%s` · %s\n```\n%s\n```\n%s", kind, versePlain(feed.Name, 70), target, versePlain(q.Body, 280), attachment), true
		}
		return fmt.Sprintf("**Public OpenVerse %s** · `%s` · %s\n```\n%s\n```\n%sPublishes under your OpenPak account. Within 5 minutes send `!verse publish %s` or `!verse cancel %s`.", kind, versePlain(feed.Name, 70), target, versePlain(q.Body, 280), attachment, code, code), true
	case "thread", "reveal":
		q.Post, rest, _ = strings.Cut(rest, " ")
		if !verseRef.MatchString(q.Post) {
			return verseHelp, true
		}
		q.Action = "thread"
	case "fresh", "popular":
		q.Action = op
	case "react", "unreact":
		emoji := ""
		q.Post, emoji, _ = strings.Cut(rest, " ")
		if !verseRef.MatchString(q.Post) || emoji == "" || len(emoji) > 64 || strings.Contains(emoji, " ") {
			return verseHelp, true
		}
		q.Action = op
		q.Emoji = emoji
		feed, ok := s.fluxerFeed(ctx, account, q, "")
		if !ok || len(feed.Posts) != 1 || feed.Posts[0].ID != q.Post {
			return verseUnavailable, true
		}
		return "Reaction updated.", true
	default:
		return verseHelp, true
	}
	page := 1
	offset := 0
	if part, index, ok := strings.Cut(rest, "."); ok {
		v, e := strconv.Atoi(index)
		if e != nil || v < 1 || v > 10000 {
			return verseHelp, true
		}
		offset = v - 1
		rest = part
	}
	if rest != "" {
		v, e := strconv.Atoi(rest)
		if e != nil || v < 1 || v > 10000 {
			return verseHelp, true
		}
		page = v
	}
	if q.Action != "thread" {
		q.Page = page
	}
	feed, ok := s.fluxerFeed(ctx, account, q, "")
	if !ok {
		return verseUnavailable, true
	}
	return formatVerse(feed, q, op, target, page, offset, preview, menu), true
}

func formatVerse(feed fluxerFeed, q fluxerQuery, op, target string, page, offset int, preview *fluxerPost, menu *sso.VerseMenuReply) string {
	if menu != nil {
		menu.Game, menu.Writable, menu.Name = target, feed.Writable, versePlain(feed.Name, 70)
		menu.Thread = q.Post
	}
	var out strings.Builder
	fmt.Fprintf(&out, "**OpenVerse** · `%s` · %s\n", versePlain(feed.Name, 60), target)
	if q.Action == "thread" {
		op += " " + q.Post
	}
	if offset >= len(feed.Posts) {
		out.WriteString("No visible posts on this page.\n")
	}
	i := offset
	for ; i < len(feed.Posts); i++ {
		p := feed.Posts[i]
		if !verseRef.MatchString(p.ID) {
			continue
		}
		canPick := feed.CanReactEmoji && (!p.Spoiler || strings.HasPrefix(op, "reveal "))
		body := versePlain(p.Body, 280)
		if p.Video {
			body += " [Video]"
		} else if p.Attachment {
			body += " [Image]"
		}
		if p.Spoiler && !strings.HasPrefix(op, "reveal ") {
			body = "[Spoiler hidden]"
		}
		if body == "" {
			body = "[Media]"
		}
		replies, hearts := "replies", "hearts"
		if p.Replies == 1 {
			replies = "reply"
		}
		if p.Yeahs == 1 {
			hearts = "heart"
		}
		line := fmt.Sprintf("`%s` · `%s` · %d %s · %d %s\n```\n%s\n```\n", versePlain(p.Author, 36), p.ID, p.Replies, replies, p.Yeahs, hearts, body)
		if menu != nil {
			if len(menu.Posts) >= 5 || len(menu.Targets) >= 5 {
				break
			}
			prefix := ""
			if q.Action != "thread" {
				prefix = fmt.Sprintf("%d️⃣  ", len(menu.Posts)+1)
			} else if canPick {
				prefix = fmt.Sprintf("%d️⃣  ", len(menu.Targets)+1)
			}
			line = fmt.Sprintf("%s`%s` · %d %s · %d %s\n```\n%s\n```\n", prefix, versePlain(p.Author, 36), p.Replies, replies, p.Yeahs, hearts, body)
		}
		if out.Len()+len(line) > 1200 && i > offset {
			break
		}
		visibleFile := (p.Attachment != p.Video) && (!p.Spoiler || strings.HasPrefix(op, "reveal "))
		if menu != nil && q.Action == "thread" && visibleFile {
			if menu.File != "" {
				break
			}
			menu.File, menu.Video = p.ID, p.Video
		}
		if preview != nil && visibleFile {
			if preview.ID != "" {
				break
			}
			*preview = p
		}
		if menu != nil {
			if q.Action != "thread" {
				menu.Posts = append(menu.Posts, p.ID)
			} else if canPick {
				counts, mine := map[string]int{}, map[string]bool{}
				for _, emoji := range []string{"👍", "🔥", "😂", "🎮", "🎉", "😮"} {
					if p.Reactions[emoji] > 0 {
						counts[emoji] = p.Reactions[emoji]
					}
					if p.MyReactions[emoji] {
						mine[emoji] = true
					}
				}
				menu.Targets = append(menu.Targets, sso.VerseReactionTarget{
					ID: p.ID, Label: versePlain(p.Author, 36) + " · " + versePlain(body, 90), Counts: counts, Mine: mine,
				})
			}
			if p.Spoiler && !strings.HasPrefix(op, "reveal ") {
				menu.Hidden = true
			}
		}
		out.WriteString(line)
	}
	if menu != nil {
		if i < len(feed.Posts) {
			menu.Next = fmt.Sprintf("%d.%d", page, i+1)
		} else if feed.More && q.Action != "thread" && page < 10000 {
			menu.Next = strconv.Itoa(page + 1)
		}
		if !feed.Writable {
			out.WriteString("Read only")
		}
		return out.String()
	}
	if i < len(feed.Posts) {
		fmt.Fprintf(&out, "Next · `!verse %s %s %d.%d`\n", target, op, page, i+1)
	} else if feed.More && q.Action != "thread" {
		fmt.Fprintf(&out, "Next · `!verse %s %s %d`\n", target, op, page+1)
	}
	root := q.Post
	if q.Action != "thread" && offset < len(feed.Posts) {
		root = feed.Posts[offset].ID
	}
	if verseRef.MatchString(root) {
		if q.Action != "thread" {
			fmt.Fprintf(&out, "Read replies · `!verse %s thread %s`\n", target, root)
		}
		if !strings.HasPrefix(op, "reveal ") {
			fmt.Fprintf(&out, "Show spoilers · `!verse %s reveal %s`\n", target, root)
		}
	}
	if !feed.Writable {
		out.WriteString("Read only")
	} else if q.Action == "thread" {
		fmt.Fprintf(&out, "Preview reply · `!verse %s reply %s Your message`", target, q.Post)
	} else {
		fmt.Fprintf(&out, "Preview · `!verse %s draft Your message`", target)
	}
	return out.String()
}

// FluxerGameExcerpt is a per-reader projection. Do not copy it to a
// persistent forum post, search index, shared cache or gateway event.
func (s *Server) FluxerGameExcerpt(ctx context.Context, account string, game int64) string {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	feed, ok := s.fluxerFeed(ctx, account, fluxerQuery{Game: game, Action: "fresh", Page: 1}, "")
	if !ok {
		return "\n\nOpenVerse unavailable."
	}
	var out strings.Builder
	out.WriteString("\n\n**Latest on OpenVerse**")
	shown := 0
	for _, p := range feed.Posts {
		if !verseRef.MatchString(p.ID) {
			continue
		}
		body := versePlain(p.Body, 100)
		switch {
		case p.Spoiler:
			body = "[Spoiler hidden]"
		case p.Video:
			body += " [Video]"
		case p.Attachment:
			body += " [Image]"
		case body == "":
			body = "[Media]"
		}
		fmt.Fprintf(&out, "\n`%s` · `%s`\n```\n%s\n```", versePlain(p.Author, 32), p.ID, body)
		shown++
		if shown == 3 {
			break
		}
	}
	if shown == 0 {
		out.WriteString("\nNo visible posts yet.")
	}
	return out.String()
}
