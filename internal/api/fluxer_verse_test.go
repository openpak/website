package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/sso"
	"github.com/openpak/website/internal/store"
)

func TestFluxerVerse(t *testing.T) {
	s, _, db := newTestAPI(t)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	s.Social = mentionSocial{Social: s.Social}
	var writes atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/verse" {
			fmt.Fprint(w, `{"channels":[{"name":"english","history":true,"private":false,"write":true},{"name":"staff","private":true,"history":true,"write":true}]}`)
			return
		}
		var in struct {
			Account, Community, Action, Post, Body, Emoji string
			Spoiler                                       bool
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.Account != "acct-a@x.test" || r.Header.Get("X-Community-Key") != "test" {
			t.Error("wrong account")
			w.WriteHeader(403)
			return
		}
		if in.Action == "profile" {
			fmt.Fprint(w, `{"account":"acct-b@x.test"}`)
			return
		}
		if in.Action == "reply" || in.Action == "post" {
			if in.Body != "test" || in.Community != "123" || !in.Spoiler {
				t.Errorf("bad publication %+v", in)
			}
			writes.Add(1)
			fmt.Fprint(w, `{"community":"123","posts":[{"id":"456","body":"test"}],"bindings":{"456":{"account":"acct-a@x.test"}}}`)
			return
		}
		if in.Action == "react" {
			if in.Emoji != "🎮" {
				t.Error("emoji")
			}
			writes.Add(1)
		}
		fmt.Fprintf(w, `{"community":%q,"name":"Weekly","writable":true,"posts":[{"id":"987","body":"surprise","spoiler":true}],"bindings":{"987":{"account":"acct-b@x.test"}}}`, in.Community)
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123","staff":"234"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(ctx context.Context, id string) bool { return id == "acct-a@x.test" }
	game, err := db.CreateRequest(t.Context(), store.Request{Kind: "title", Console: "Switch", Status: "live", Name: "Race"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if card := s.FluxerGameExcerpt(t.Context(), "acct-a@x.test", game.ID); !strings.Contains(card, "Spoiler hidden") || strings.Contains(card, "surprise") || strings.Contains(card, "acct-") {
		t.Fatal(card)
	}
	run := func(command, want string) string {
		t.Helper()
		v, ok := s.FluxerVerse(t.Context(), "acct-a@x.test", "!verse "+command)
		if !ok || !strings.Contains(v, want) || strings.Contains(v, "acct-") {
			t.Fatal(command, v)
		}
		return v
	}
	menu := func(action string, okWant bool) string {
		t.Helper()
		r, ok := s.FluxerVerseMenu(t.Context(), "acct-a@x.test", "!verse "+action, nil)
		if ok != okWant {
			t.Fatal("unexpected menu access", action)
		}
		if !ok {
			return ""
		}
		if r.Game != fmt.Sprint(game.ID) || r.Name != "" && r.Name != "Weekly" {
			t.Fatal("wrong game", r.Game)
		}
		if r.Draft == "" {
			if !r.Writable || strings.Contains(r.Value, "draft Your message") {
				t.Fatal("missing composer or duplicate instructions")
			}
		} else if len(r.Draft) != 16 || !r.Spoiler || strings.Contains(r.Value, r.Draft) || !strings.Contains(r.Value, "Private preview") {
			t.Fatal("invalid draft metadata")
		}
		return r.Draft
	}
	for _, op := range []string{"", " thread 987", " reveal 987", " spoiler-reply 987 hello"} {
		r, ok := s.FluxerVerseMenu(t.Context(), "acct-a@x.test", fmt.Sprintf("!verse %d%s", game.ID, op), nil)
		if !ok || strings.Contains(r.Value, "!verse") || strings.Contains(r.Value, "surprise") != (op == " reveal 987") {
			t.Fatal(op, r.Value)
		}
		if op == "" {
			if len(r.Posts) != 1 || r.Posts[0] != "987" || !r.Hidden {
				t.Fatal("missing root")
			}
		} else if r.Thread != "987" || len(r.Posts) != 0 {
			t.Fatal("wrong root", op)
		}
	}
	menu(fmt.Sprint(game.ID), true)
	c := menu(fmt.Sprint(game.ID)+" spoiler test", true)
	if c == "" {
		t.Fatal("missing challenge")
	}
	menu("publish "+c, false)
	menu(fmt.Sprint(game.ID)+" react 987 🎮", false)
	menu("#english draft test", false)
	run("cancel "+c, "cancelled")
	run("publish "+c, "expired")
	if writes.Load() != 0 {
		t.Fatal("draft wrote to OpenVerse")
	}
	run(fmt.Sprint(game.ID)+" popular", "Spoiler hidden")
	run("#staff", "unavailable")
	run("#english reveal 987", "surprise")
	run("#english react 987 🎮", "Reaction updated")
	draft := func() string {
		v := run("#english spoiler-reply 987 test", "Public OpenVerse")
		_, tail, ok := strings.Cut(v, "!verse publish ")
		if !ok {
			t.Fatal(v)
		}
		return strings.Split(tail, "`")[0]
	}
	code := draft()
	if writes.Load() != 1 {
		t.Fatal("draft published")
	}
	run("cancel "+code, "cancelled")
	run("publish "+code, "expired")
	code = draft()
	if _, ok := s.verseDrafts.consume("someone", code); ok {
		t.Fatal("wrong actor")
	}
	run("publish "+code, "Published publicly")
	run("publish "+code, "expired")
	code = draft()
	s.Social = mentionSocial{Social: s.Social, blocked: true}
	run("publish "+code, "discarded")
	run("#english react 987 🎮", "unavailable")
	run("#english", "No visible")
	s.Social = mentionSocial{Social: s.Social}
	code = draft()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"999"}`)
	run("publish "+code, "discarded")
	if writes.Load() != 2 {
		t.Fatal(writes.Load())
	}
}

func TestVerseDraftExpiryAndBounds(t *testing.T) {
	d := fluxerDrafts{entries: map[string]fluxerDraft{"a": {until: time.Now(), code: "expired"}}}
	if _, ok := d.consume("a", "expired"); ok {
		t.Fatal("expired")
	}
	feed := fluxerFeed{Name: "Test", More: true, Writable: true}
	for i := range 20 {
		feed.Posts = append(feed.Posts, fluxerPost{ID: fmt.Sprint(i), Body: strings.Repeat("🎮", 280)})
	}
	text := formatVerse(feed, fluxerQuery{Action: "fresh"}, "fresh", "42", 1, 0, nil, nil)
	if !strings.Contains(text, "!verse 42 fresh 1.2") || len([]rune(text)) > 1000 {
		t.Fatal(text)
	}
}

func TestFluxerVerseUnlinkedConsole(t *testing.T) {
	if got := new(Server).versePeer(t.Context(), verseBinding{Console: "1234"}); got != "" {
		t.Fatal(got)
	}
}

func TestFluxerVerseConfirmOnce(t *testing.T) {
	d := new(fluxerDrafts)
	code := d.save("actor", fluxerQuery{Action: "post", Body: "tentative"}, "123")
	var n atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := d.consume("actor", code); ok {
				n.Add(1)
			}
		}()
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatal(n.Load())
	}
}

func TestFluxerVerseAttachment(t *testing.T) {
	s, _, db := newTestAPI(t)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	var writes atomic.Int32
	const file = "GIF89aTEST"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") == "application/json" {
			var in struct{ Community string }
			json.NewDecoder(r.Body).Decode(&in)
			fmt.Fprintf(w, `{"community":%q,"name":"Demo","writable":true,"posts":[],"bindings":{}}`, in.Community)
			return
		}
		metadata, err := base64.URLEncoding.DecodeString(r.Header.Get("X-OpenVerse-Post"))
		var in struct {
			Account, Body, Action, Community string
			Spoiler                          bool
		}
		raw, e := io.ReadAll(r.Body)
		if err != nil || e != nil || json.Unmarshal(metadata, &in) != nil || in.Account != "acct-a@x.test" || in.Body != "Race" || in.Action != "post" || !in.Spoiler || r.Header.Get("Content-Type") != "image/gif" || string(raw) != file {
			t.Error("wrong attachment or caption")
		}
		writes.Add(1)
		fmt.Fprintf(w, `{"community":%q,"posts":[{"id":"456","body":"Race","attachment":true}],"bindings":{"456":{"account":"acct-a@x.test"}}}`, in.Community)
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(ctx context.Context, id string) bool { return id == "acct-a@x.test" }
	game, err := db.CreateRequest(t.Context(), store.Request{Kind: "title", Console: "Switch", Status: "live", Name: "Race"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	actor := "acct-a@x.test"
	cmd := fmt.Sprintf("!verse %d spoiler Race", game.ID)
	for _, bad := range [][]byte{[]byte("not an image"), append([]byte(file), make([]byte, 8<<20)...)} {
		if v, _ := s.FluxerVerseMedia(t.Context(), actor, cmd, bad); strings.Contains(v, "publish") {
			t.Fatal(v)
		}
	}
	preview, ok := s.FluxerVerseMedia(t.Context(), actor, cmd, []byte(file))
	if !ok || !strings.Contains(preview, "image/gif") || !strings.Contains(preview, "spoiler") || writes.Load() != 0 {
		t.Fatal(preview)
	}
	_, tail, found := strings.Cut(preview, "!verse publish ")
	if !found {
		t.Fatal("missing confirmation")
	}
	publish := "!verse publish " + strings.Split(tail, "`")[0]
	if v, _ := s.FluxerVerseMedia(t.Context(), actor, publish, []byte("GIF89aOTHER")); !strings.Contains(v, "only") {
		t.Fatal("attachment substitution")
	}
	if v, _ := s.FluxerVerse(t.Context(), actor, publish); !strings.Contains(v, "Published publicly") {
		t.Fatal(v)
	}
	s.FluxerVerse(t.Context(), actor, publish)
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
}

func TestFluxerVerseDraftByteBudget(t *testing.T) {
	var d fluxerDrafts
	q := fluxerQuery{media: make([]byte, 16<<20)}
	for _, id := range []string{"a", "b", "c", "d", "a"} {
		if d.save(id, q, "123") == "" {
			t.Fatal("valid draft or replacement refused")
		}
	}
	if d.save("e", q, "123") != "" {
		t.Fatal("draft storage limit")
	}
	if d.save("a", fluxerQuery{}, "123") == "" || d.save("e", q, "123") == "" {
		t.Fatal("replaced attachment retained")
	}
}

func TestFluxerVersePreview(t *testing.T) {
	s, _, _ := newTestAPI(t)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	s.Social = mentionSocial{Social: s.Social}
	var downloads atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			downloads.Add(1)
			if r.Header.Get("X-Community-Key") != "" || r.Header.Get("Authorization") != "" {
				t.Error("credential on media request")
			}
			w.Header().Set("Content-Type", "image/gif")
			switch r.URL.Path {
			case "/posts/first/media":
				fmt.Fprint(w, "GIF89aFIRST")
			case "/posts/last/media":
				fmt.Fprint(w, "GIF89aLAST")
			case "/posts/redirect/media":
				http.Redirect(w, r, "/posts/first/media", 302)
			case "/posts/invalid/media":
				fmt.Fprint(w, "html")
			default:
				t.Error(r.URL.Path)
				w.WriteHeader(404)
			}
			return
		}
		if r.URL.Path != "/internal/community/verse" {
			fmt.Fprint(w, `{"channels":[{"name":"english","history":true,"private":false,"write":true}]}`)
			return
		}
		var in struct{ Action string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.Action != "fresh" && in.Action != "thread" {
			t.Error("unexpected write")
		}
		fmt.Fprint(w, `{"community":"123","name":"Demo","writable":true,"posts":[{"id":"first","attachment":true,"body":"hidden","spoiler":true},{"id":"last","attachment":true,"body":"visible"}],"bindings":{"first":{"account":"acct-b@x.test"},"last":{"account":"acct-b@x.test"}}}`)
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(ctx context.Context, id string) bool { return id == "acct-a@x.test" }
	check := func(cmd, want string) {
		t.Helper()
		_, data, ok := s.FluxerVersePreview(t.Context(), "acct-a@x.test", "!verse "+cmd)
		if !ok || string(data) != want {
			t.Fatal(cmd, ok, string(data))
		}
	}
	check("#english", "GIF89aLAST")
	check("#english reveal first", "GIF89aFIRST")
	check("#english reveal first 1.2", "GIF89aLAST")
	guided := func(command, want string) {
		t.Helper()
		_, data, ok := s.FluxerVersePreview(t.Context(), "acct-a@x.test", "file "+command)
		if !ok || string(data) != want {
			t.Fatal(command, ok, string(data))
		}
	}
	guided("first !verse #english thread first", "")
	guided("last !verse #english reveal first", "")
	guided("first !verse #english reveal first", "GIF89aFIRST")
	guided("last !verse #english reveal first 1.2", "GIF89aLAST")
	if _, _, ok := s.FluxerVersePreview(t.Context(), "acct-a@x.test", "file ../first !verse #english reveal first"); ok {
		t.Fatal("invalid ID accepted")
	}
	s.Social = mentionSocial{Social: s.Social, blocked: true}
	check("#english", "")
	check("#english reveal first", "")
	for _, cmd := range []string{"publish deadbeef", "#english draft hello", "#english react first 🎮"} {
		if _, _, ok := s.FluxerVersePreview(t.Context(), "acct-a@x.test", "!verse "+cmd); ok {
			t.Fatal("write allowed on preview")
		}
	}
	guided("first !verse #english reveal first", "")
	if downloads.Load() != 5 {
		t.Fatal(downloads.Load())
	}
	before := downloads.Load()
	for _, id := range []string{"redirect", "invalid", "../first"} {
		if readVerseAttachment(t.Context(), fluxerPost{ID: id, Attachment: true}) != nil {
			t.Fatal(id)
		}
	}
	if downloads.Load()-before != 2 {
		t.Fatal("path traversal or redirect")
	}
}

func TestFluxerVerseMenuPage(t *testing.T) {
	feed := fluxerFeed{Posts: []fluxerPost{{ID: "invalid id"}, {ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}, {ID: "f", Spoiler: true, Body: "secret"}}}
	var first, second sso.VerseMenuReply
	q := fluxerQuery{Action: "fresh"}
	formatVerse(feed, q, "fresh", "1", 1, 0, nil, &first)
	body := formatVerse(feed, q, "fresh", "1", 1, 6, nil, &second)
	if strings.Join(first.Posts, "") != "abcde" || first.Next != "1.7" || first.Hidden || strings.Join(second.Posts, "") != "f" || second.Next != "" || !second.Hidden || strings.Contains(body, "secret") {
		t.Fatal(first, second)
	}
}

func TestFluxerVerseDiscussionFile(t *testing.T) {
	feed := fluxerFeed{Posts: []fluxerPost{{ID: "a", Attachment: true, Spoiler: true}, {ID: "b", Video: true}}}
	q := fluxerQuery{Action: "thread", Post: "a"}
	var visible, revealed sso.VerseMenuReply
	formatVerse(feed, q, "thread", "1", 1, 0, nil, &visible)
	formatVerse(feed, q, "reveal", "1", 1, 0, nil, &revealed)
	if visible.File != "b" || !visible.Video || !visible.Hidden || revealed.File != "a" || revealed.Video || revealed.Next != "1.2" {
		t.Fatal(visible, revealed)
	}
}

func TestFluxerVerseReactionTargets(t *testing.T) {
	feed := fluxerFeed{CanReactEmoji: true, Posts: []fluxerPost{
		{ID: "root", Body: "Demo", MyReactions: map[string]bool{"🔥": true, "other": true}, Reactions: map[string]int{"🔥": 3, "other": 4}},
		{ID: "hidden", Spoiler: true, Body: "secret"},
		{ID: "reply", Body: "Second"},
	}}
	q := fluxerQuery{Action: "thread", Post: "root"}
	var m sso.VerseMenuReply
	content := formatVerse(feed, q, "thread", "17", 1, 0, nil, &m)
	if len(m.Targets) != 2 || m.Targets[1].ID != "reply" || !strings.Contains(content, "2️⃣") || strings.Contains(content, "secret") {
		t.Fatal(m, content)
	}
	first := m.Targets[0]
	if len(first.Mine) != 1 || !first.Mine["🔥"] || len(first.Counts) != 1 || first.Counts["🔥"] != 3 {
		t.Fatal(first)
	}
	m = sso.VerseMenuReply{}
	formatVerse(feed, q, "reveal", "17", 1, 0, nil, &m)
	if len(m.Targets) != 3 || m.Targets[1].ID != "hidden" {
		t.Fatal(m)
	}
	feed.CanReactEmoji = false
	m = sso.VerseMenuReply{}
	formatVerse(feed, q, "reveal", "17", 1, 0, nil, &m)
	if len(m.Targets) != 0 {
		t.Fatal(m)
	}
}
