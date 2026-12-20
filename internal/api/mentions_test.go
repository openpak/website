package api

import (
	"context"
	"encoding/json"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type mentionIdentity struct{ *handleIdentity }

func (m mentionIdentity) ResolveHandle(_ context.Context, h string) (string, error) {
	if h == "friend1" {
		return "acct-b@x.test", nil
	}
	return "", core.ErrNotFound
}
func (m mentionIdentity) GetAccount(ctx context.Context, id string) (core.Account, error) {
	a, e := m.Identity.GetAccount(ctx, id)
	a.Handle = "author1"
	return a, e
}

type mentionSocial struct {
	core.Social
	blocked bool
}

func (m mentionSocial) Relationship(context.Context, string, string) (core.Relationship, error) {
	if m.blocked {
		return core.RelBlockedByOther, nil
	}
	return core.RelNone, nil
}
func TestMentionHandles(t *testing.T) {
	text := "Hi @Friend1, @friend1 test@notthis https://example.test/@notthis @skipthis_1 @abcdefghijklmnop @ABCDEF @abcdef2 @abcdef3 @abcdef4 @abcdef5"
	if got := strings.Join(mentionHandles(text), ","); got != "friend1,abcdef,abcdef2,abcdef3,abcdef4" {
		t.Fatal(got)
	}
}

type multiHandleIdentity struct {
	core.Identity
	handles map[string]string // lower handle -> accountID
	names   map[string]string // accountID -> handle
}

func (m *multiHandleIdentity) ResolveHandle(_ context.Context, h string) (string, error) {
	if id, ok := m.handles[strings.ToLower(h)]; ok {
		return id, nil
	}
	return "", core.ErrNotFound
}

func (m *multiHandleIdentity) CheckHandle(context.Context, string) (core.HandleCheck, error) {
	return core.HandleCheck{Valid: true, Available: false}, nil
}

func (m *multiHandleIdentity) GetAccount(ctx context.Context, id string) (core.Account, error) {
	a, e := m.Identity.GetAccount(ctx, id)
	if h, ok := m.names[id]; ok {
		a.Handle = h
	}
	return a, e
}

func TestBroadcastMentionsStaffAndSidebar(t *testing.T) {
	s, fc, db := newTestAPI(t)
	s.Identity = &multiHandleIdentity{
		Identity: s.Identity,
		handles: map[string]string{
			"staff1":  "acct-a@x.test",
			"friend1": "acct-b@x.test",
			"player2": "acct-c@x.test",
			"player3": "acct-d@x.test",
		},
		names: map[string]string{
			"acct-a@x.test": "staff1",
			"acct-b@x.test": "friend1",
			"acct-c@x.test": "player2",
			"acct-d@x.test": "player3",
		},
	}
	for _, info := range []struct{ email, pw string }{
		{"b@x.test", "password-B-1"},
		{"c@x.test", "password-C-1"},
		{"d@x.test", "password-D-1"},
	} {
		fc.accounts[info.email], fc.verified[info.email] = info.pw, true
	}
	staffTok := signIn(t, s)
	tokB := mintFor(t, s, "b@x.test", "password-B-1")
	tokC := mintFor(t, s, "c@x.test", "password-C-1")
	tokD := mintFor(t, s, "d@x.test", "password-D-1")

	ctx := t.Context()
	if err := db.SeedRequests(ctx, []store.Request{
		{Kind: "title", Name: "Mario Kart 8 Deluxe", Console: "Switch", Status: "live"},
		{Kind: "title", Name: "Super Smash Bros. Ultimate", Console: "Switch", Status: "beta"},
	}); err != nil {
		t.Fatal(err)
	}
	titles, err := db.ListRequests(ctx, "title", "")
	if err != nil || len(titles) != 2 {
		t.Fatal(titles, err)
	}
	var mk8dID, ssbuID int64
	for _, tl := range titles {
		if tl.Name == "Mario Kart 8 Deluxe" {
			mk8dID = tl.ID
		} else if tl.Name == "Super Smash Bros. Ultimate" {
			ssbuID = tl.ID
		}
	}
	// friend1 pins MK8D + Switch; player2 pins MK8D only; player3 pins SSBU only.
	if _, err := db.SetCommunityChannelPrefs(ctx, "acct-b@x.test", []int64{mk8dID}, []string{"switch"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetCommunityChannelPrefs(ctx, "acct-c@x.test", []int64{mk8dID}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetCommunityChannelPrefs(ctx, "acct-d@x.test", []int64{ssbuID}, nil); err != nil {
		t.Fatal(err)
	}

	var staffOnly atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/internal/community/roster":
			json.NewEncoder(w).Encode(map[string]string{
				"acct-a@x.test": "admin",
				"acct-b@x.test": "member",
				"acct-c@x.test": "member",
				"acct-d@x.test": "member",
			})
		case strings.HasPrefix(r.URL.Path, "/internal/accounts/"):
			acctID := strings.Split(strings.TrimPrefix(r.URL.Path, "/internal/accounts/"), "/")[0]
			role := "member"
			if acctID == "acct-a@x.test" {
				role = "admin"
			}
			var cmd struct {
				Action, Channel, Body string
				Before                int64
			}
			_ = json.NewDecoder(r.Body).Decode(&cmd)
			isPriv := cmd.Channel == "staff" || staffOnly.Load()
			hasHist := cmd.Channel != "staff" || acctID == "acct-a@x.test" || acctID == "acct-b@x.test"
			channels := []map[string]any{
				{"name": "updates", "history": true, "private": false, "write": false},
				{"name": "english", "history": true, "private": isPriv, "write": true},
				{"name": "staff", "history": hasHist, "private": true, "write": acctID == "acct-a@x.test"},
			}
			if cmd.Action == "send" && cmd.Channel == "staff" {
				json.NewEncoder(w).Encode(map[string]any{
					"roles":    []string{role},
					"channels": channels,
					"posts":    []map[string]any{{"id": 77, "own": true, "author": acctID, "body": cmd.Body}},
				})
				return
			}
			if cmd.Channel == "staff" && hasHist {
				json.NewEncoder(w).Encode(map[string]any{
					"roles":    []string{role},
					"channels": channels,
					"posts":    []map[string]any{{"id": 77, "own": false, "author": "acct-a@x.test", "body": "@everyone Staff sync"}},
				})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"roles":    []string{role},
				"channels": channels,
				"posts":    []any{},
			})
		case r.URL.Path == "/internal/community/verse":
			var input struct {
				Action, Community, Post, Body string
			}
			_ = json.NewDecoder(r.Body).Decode(&input)
			postID := input.Post
			if postID == "" {
				postID = "101"
			}
			bodyText := "Ping"
			switch postID {
			case "101":
				bodyText = "Non-staff trying @everyone @mk8d @switch and @friend1"
			case "102":
				bodyText = "@friend1 @mk8d @everyone tournament tonight!"
			case "103":
				bodyText = "@ssbu bracket open!"
			case "104":
				bodyText = "@switch maintenance notice"
			}
			json.NewEncoder(w).Encode(map[string]any{
				"community": input.Community,
				"posts":     []any{map[string]any{"id": postID, "body": bodyText}},
				"bindings":  map[string]any{postID: map[string]string{"account": "acct-a@x.test"}},
			})
		}
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }

	// 0. Catalogue exposes mention_tag & aliases for MK8D / SSBU.
	catRec := do(t, s, "GET", "/api/v1/requests?kind=title", "", nil)
	if catRec.Code != 200 || !strings.Contains(catRec.Body.String(), `"mention_tag":"mk8d"`) || !strings.Contains(catRec.Body.String(), `"mention_tag":"ssbu"`) {
		t.Fatalf("catalogue missing mention_tag: %d %s", catRec.Code, catRec.Body.String())
	}

	// 1. Non-staff (tokB) tries @everyone @mk8d @switch + @staff1 -> only direct user @staff1 should be recorded, ZERO broadcast mentions.
	res := do(t, s, "POST", "/api/v1/me/community/verse", tokB, map[string]any{"action": "post", "body": "Non-staff trying @everyone @mk8d @switch and @staff1", "channel": "english"})
	if res.Code != 200 {
		t.Fatalf("non-staff post: %d %s", res.Code, res.Body.String())
	}
	if rows, err := db.Mentions(ctx, "acct-c@x.test", 0, false, true); err != nil || len(rows) != 0 {
		t.Fatalf("non-staff broadcast leaked to acct-c: %+v %v", rows, err)
	}
	if rows, err := db.Mentions(ctx, "acct-d@x.test", 0, false, true); err != nil || len(rows) != 0 {
		t.Fatalf("non-staff broadcast leaked to acct-d: %+v %v", rows, err)
	}

	// 2. Staff posts "@friend1 @mk8d @everyone tournament tonight!" directly via recordMentions -> check deduplication & target priority.
	s.recordMentions(ctx, store.Mention{Author: "acct-a@x.test", Channel: "english", Community: "123", Root: "102", Post: "102"}, "@friend1 @mk8d @everyone tournament tonight!", true)
	rB, _ := db.Mentions(ctx, "acct-b@x.test", 0, false, false)
	rC, _ := db.Mentions(ctx, "acct-c@x.test", 0, false, false)
	rD, _ := db.Mentions(ctx, "acct-d@x.test", 0, false, false)
	if len(rB) != 1 || rB[0].Target != "" {
		t.Fatalf("friend1 want 1 direct mention with empty target, got %+v", rB)
	}
	if len(rC) != 1 || rC[0].Target != "@mk8d" {
		t.Fatalf("player2 want 1 @mk8d mention, got %+v", rC)
	}
	if len(rD) != 1 || rD[0].Target != "@everyone" {
		t.Fatalf("player3 want 1 @everyone mention, got %+v", rD)
	}

	// 3. Staff posts "@ssbu bracket open!" -> ONLY player3 gets @ssbu.
	s.recordMentions(ctx, store.Mention{Author: "acct-a@x.test", Channel: "english", Community: "123", Root: "103", Post: "103"}, "@ssbu bracket open!", true)
	if rC, _ = db.Mentions(ctx, "acct-c@x.test", 0, false, false); len(rC) != 1 {
		t.Fatalf("player2 should not get @ssbu, got %+v", rC)
	}
	if rD, _ = db.Mentions(ctx, "acct-d@x.test", 0, false, false); len(rD) != 2 || rD[0].Target != "@ssbu" {
		t.Fatalf("player3 want @ssbu at top, got %+v", rD)
	}

	// 4. Staff posts "@switch maintenance notice" -> ONLY friend1 (subscribed to switch) gets @switch.
	s.recordMentions(ctx, store.Mention{Author: "acct-a@x.test", Channel: "english", Community: "123", Root: "104", Post: "104"}, "@switch maintenance notice", true)
	if rB, _ = db.Mentions(ctx, "acct-b@x.test", 0, false, false); len(rB) != 2 || rB[0].Target != "@switch" {
		t.Fatalf("friend1 want @switch, got %+v", rB)
	}
	if rD, _ = db.Mentions(ctx, "acct-d@x.test", 0, false, false); len(rD) != 2 {
		t.Fatalf("player3 should not get @switch, got %+v", rD)
	}

	// 5. GET /api/v1/me/community/mentions returns target & respects channel permissions on chat-backed #staff channel.
	staffSend := do(t, s, "POST", "/api/v1/me/community", staffTok, map[string]any{"action": "send", "channel": "staff", "body": "@everyone Staff sync"})
	if staffSend.Code != 200 {
		t.Fatalf("staff channel send: %d %s", staffSend.Code, staffSend.Body.String())
	}
	if mD := do(t, s, "GET", "/api/v1/me/community/mentions?private=1", tokD, nil); strings.Contains(mD.Body.String(), "Staff sync") {
		t.Fatalf("non-reader acct-d received #staff mention: %s", mD.Body.String())
	}
	if mB := do(t, s, "GET", "/api/v1/me/community/mentions?private=1", tokB, nil); !strings.Contains(mB.Body.String(), "Staff sync") || !strings.Contains(mB.Body.String(), `"target":"@switch"`) {
		t.Fatalf("reader acct-b missing #staff or target: %s", mB.Body.String())
	}
	_ = tokC
}

func TestInternalPakkaMentions(t *testing.T) {
	t.Setenv("WEBSITE_INTERNAL_KEY", "pakka-secret")
	s, fc, db := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	tokB := mintFor(t, s, "b@x.test", "password-B-1")
	ctx := t.Context()
	if err := db.SeedRequests(ctx, []store.Request{
		{Kind: "title", Name: "Mario Kart 8 Deluxe", Console: "Switch", Status: "live"},
	}); err != nil {
		t.Fatal(err)
	}
	titles, _ := db.ListRequests(ctx, "title", "")
	mk8dID := titles[0].ID
	if _, err := db.SetCommunityChannelPrefs(ctx, "acct-b@x.test", []int64{mk8dID}, nil); err != nil {
		t.Fatal(err)
	}

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/internal/accounts/"):
			json.NewEncoder(w).Encode(map[string]any{
				"roles": []string{"member"},
				"channels": []map[string]any{
					{"name": "updates", "history": true, "private": false, "write": false},
					{"name": "english", "history": true, "private": false, "write": true},
				},
				"announcements": []map[string]any{
					{"key": "mk-cup", "revision": 1, "title": "Weekend Cup", "body": "@mk8d racers report to track!"},
				},
			})
		case r.URL.Path == "/internal/community/verse":
			json.NewEncoder(w).Encode(map[string]any{
				"community": "123",
				"posts":     []any{map[string]any{"id": "pk-99", "body": "@mk8d Weekend Cup starts in 30m!"}},
				"bindings":  map[string]any{"pk-99": map[string]string{"service": "pakka"}},
			})
		}
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }

	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	callInternal := func(auth string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/internal/community/mentions", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	if rec := callInternal("", map[string]any{"community": "123", "root": "pk-99", "post": "pk-99", "body": "@mk8d test"}); rec.Code != 401 {
		t.Fatalf("missing auth want 401, got %d", rec.Code)
	}
	if rec := callInternal("Bearer wrong", map[string]any{"community": "123", "root": "pk-99", "post": "pk-99", "body": "@mk8d test"}); rec.Code != 401 {
		t.Fatalf("wrong auth want 401, got %d", rec.Code)
	}
	if rec := callInternal("Bearer pakka-secret", map[string]any{
		"source":    "",
		"community": "123",
		"root":      "pk-99",
		"post":      "pk-99",
		"body":      "@mk8d Weekend Cup starts in 30m!",
	}); rec.Code != 200 {
		t.Fatalf("pakka verse mentions failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := callInternal("Bearer pakka-secret", map[string]any{
		"source":   "announcement",
		"channel":  "updates",
		"root":     "mk-cup",
		"post":     "announcement:mk-cup:1",
		"revision": 1,
		"body":     "Weekend Cup\n@mk8d racers report to track!",
	}); rec.Code != 200 {
		t.Fatalf("pakka announcement mentions failed: %d %s", rec.Code, rec.Body.String())
	}

	inbox := do(t, s, "GET", "/api/v1/me/community/mentions?private=1", tokB, nil)
	text := inbox.Body.String()
	if inbox.Code != 200 ||
		!strings.Contains(text, `"author":"@pakka"`) ||
		!strings.Contains(text, `"official":true`) ||
		!strings.Contains(text, `"target":"@mk8d"`) ||
		!strings.Contains(text, `"source":"announcement"`) ||
		!strings.Contains(text, "pk-99") {
		t.Fatalf("unexpected pakka mentions inbox: %d %s", inbox.Code, text)
	}
}

func TestMentionInbox(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := signIn(t, s)
	b := mintFor(t, s, "b@x.test", "password-B-1")
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	var removed, private, spoiler atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/verse" {
			json.NewEncoder(w).Encode(map[string]any{"channels": []any{map[string]any{"name": "english", "history": true, "private": private.Load(), "write": true}}})
			return
		}
		if removed.Load() {
			w.WriteHeader(404)
			return
		}
		var input struct{ Action, Account, Community string }
		json.NewDecoder(r.Body).Decode(&input)
		if input.Community != "123" || input.Action == "thread" && input.Account != "acct-b@x.test" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"community": "123", "posts": []any{map[string]any{"id": "987", "body": "Hi @Friend1", "spoiler": spoiler.Load()}}, "bindings": map[string]any{"987": map[string]string{"account": "acct-a@x.test"}}})
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	const url = "/api/v1/me/community/mentions"
	res := do(t, s, "POST", "/api/v1/me/community/verse", a, map[string]any{"action": "post", "body": "Hi @Friend1", "channel": "english"})
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	check := func(token string, visible bool) {
		t.Helper()
		r := do(t, s, "GET", url+"?unread=1", token, nil)
		body := r.Body.String()
		if r.Code != 200 || strings.Contains(body, "acct-") || strings.Contains(body, "@author1") != visible || strings.Contains(body, "Hi @Friend1") != (visible && !spoiler.Load()) {
			t.Fatal(r.Code, body)
		}
	}
	check(b, true)
	check(a, false)
	spoiler.Store(true)
	check(b, true)
	removed.Store(true)
	check(b, false)
	removed.Store(false)
	private.Store(true)
	check(b, false)
	private.Store(false)
	social := s.Social
	s.Social = mentionSocial{social, true}
	check(b, false)
	s.Social = social
	for _, token := range []string{a, b} {
		res := do(t, s, "POST", url+"/read", token, map[string]any{"posts": []string{"987"}})
		if res.Code != 200 {
			t.Fatal(res.Code)
		}
		check(b, token == a)
	}
}

func TestPrivateMentionInbox(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	const author = "acct-a@x.test"
	const recipient = "acct-b@x.test"
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	fc.friends[author] = []string{recipient}
	a := signIn(t, s)
	b := mintFor(t, s, "b@x.test", "password-B-1")
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	var left, removed, edited atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text := "Hello @AUTHOR1"
		if edited.Load() {
			text = "untagged"
		}
		enc := json.NewEncoder(w)
		if strings.HasSuffix(r.URL.Path, "/groups") {
			var cmd chat.GroupCommand
			json.NewDecoder(r.Body).Decode(&cmd)
			if cmd.Action == "send" {
				enc.Encode(chat.GroupResult{Room: "private", Stored: 9, Notify: []string{author, recipient}})
				return
			}
			if left.Load() || cmd.Before != 10 || cmd.Action != "history" {
				w.WriteHeader(403)
				return
			}
			enc.Encode(chat.GroupResult{Room: "private", Title: "Game night", Members: []string{author, recipient}, Messages: []chat.GroupLine{{ID: 9, Author: author, Body: text, Deleted: removed.Load()}}})
			return
		}
		msg := chat.Message{From: author, To: recipient, ID: 9, Body: text, Deleted: removed.Load()}
		if r.Method == "POST" {
			enc.Encode(map[string]any{"message": msg})
			return
		}
		if r.URL.Query().Get("limit") != "1" || r.URL.Query().Get("after") != "8" {
			w.WriteHeader(400)
			return
		}
		enc.Encode(map[string]any{"messages": []chat.Message{msg}})
	}))
	defer mock.Close()
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	s.Chat.OnPrivateMessage = s.PrivateMentions
	ctx := t.Context()
	if _, err := s.Chat.Send(ctx, author, recipient, "Hello @AUTHOR1", ""); err != nil {
		t.Fatal(err)
	}
	g, err := s.Chat.Group(ctx, author, chat.GroupCommand{Action: "send", Room: "private", Body: "Hello @AUTHOR1"})
	if err != nil || g.Stored != 0 || len(g.Notify) != 0 {
		t.Fatal(g, err)
	}
	const url = "/api/v1/me/community/mentions"
	check := func(token, query string, dm, group bool) {
		t.Helper()
		res := do(t, s, "GET", url+query, token, nil)
		text := res.Body.String()
		if res.Code != 200 || strings.Contains(text, "dm:9") != dm || strings.Contains(text, "group:9") != group || strings.Contains(text, "Game night") != group || strings.Contains(text, "untagged") {
			t.Fatal(res.Code, text)
		}
	}
	check(a, "?private=1", false, false)
	check(b, "", false, false)
	check(b, "?private=1", true, true)
	removed.Store(true)
	check(b, "?private=1", false, false)
	removed.Store(false)
	edited.Store(true)
	check(b, "?private=1", false, false)
	edited.Store(false)
	left.Store(true)
	check(b, "?private=1", true, false)
	left.Store(false)
	s.Social = mentionSocial{fc, true}
	check(b, "?private=1", false, false)
	s.Social = fc
	fc.friends[author] = nil
	if do(t, s, "GET", "/api/v1/me/chat/"+author+"?from_mention=1", b, nil).Code != 403 {
		t.Fatal("mention jump bypassed access")
	}
	check(b, "?private=1", false, true)
	fc.friends[author] = []string{recipient}
	if do(t, s, "POST", url+"/read", b, map[string]any{"posts": []string{"dm:9"}}).Code != 200 {
		t.Fatal("read")
	}
	check(b, "?private=1&unread=1", false, true)
}
