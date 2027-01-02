package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

func TestCommunityAvailability(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := mintFor(t, s, "a@x.test", "password-A-1")
	b := mintFor(t, s, "b@x.test", "password-B-1")
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}
	const path = "/api/v1/me/community/presence"
	if do(t, s, "POST", path, b, nil).Code != 403 {
		t.Fatal("not eligible")
	}
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return true }}
	set := func(mode string, idle bool) {
		rec := do(t, s, "POST", path, b, map[string]any{"mode": mode, "idle": idle})
		if rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
	}
	list := func() string { return do(t, s, "GET", "/api/v1/me/friends", a, nil).Body.String() }
	for _, mode := range []string{"online", "away", "dnd"} {
		set(mode, false)
		if !strings.Contains(list(), `"status":"`+mode+`"`) {
			t.Fatal(list())
		}
	}
	set("online", true)
	if !strings.Contains(list(), `"status":"away"`) {
		t.Fatal(list())
	}
	set("", false)
	if !strings.Contains(list(), `"status":"online"`) {
		t.Fatal(list())
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Key") != "key" || r.URL.Path != "/internal/community/lobbies" {
			t.Error("wrong request")
		}
		w.Write([]byte(`{"arms":[{"capacity":4,"players":["acct-a@x.test","acct-b@x.test","stranger"]}]}`))
	}))
	defer server.Close()
	t.Setenv("NX_INTERNAL_KEY", "key")
	t.Setenv("COMMUNITY_LOBBY_URLS", `{"arms":"`+server.URL+`","splatoon-2":"`+server.URL+`"}`)
	rooms := func() string { return do(t, s, "POST", "/api/v1/me/community/lobbies", a, nil).Body.String() }
	if v := rooms(); !strings.Contains(v, "acct-b@x.test") || strings.Contains(v, "stranger") || !strings.Contains(v, `"available":false`) {
		t.Fatal(v)
	}
	fc.presence = map[string]core.Presence{"acct-b@x.test": {Namespace: "switch", TitleID: "0100E65002BB8000", Since: time.Now()}}
	set("invisible", false)
	set("", true)
	if v := list(); !strings.Contains(v, `"online":false`) || strings.Contains(v, "title_id") || strings.Contains(v, "invisible") || strings.Contains(rooms(), "acct-b@x.test") {
		t.Fatal("hidden player exposed", v)
	}
}

type memberIdentity struct{ core.Identity }

func (m memberIdentity) GetAccount(ctx context.Context, id string) (core.Account, error) {
	a, e := m.Identity.GetAccount(ctx, id)
	a.Handle = "player"
	return a, e
}

type memberSocial struct {
	core.Social
	relation core.Relationship
}

func (m memberSocial) Relationship(context.Context, string, string) (core.Relationship, error) {
	return m.relation, nil
}

func TestRosterPrivacy(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := mintFor(t, s, "a@x.test", "password-A-1")
	b := mintFor(t, s, "b@x.test", "password-B-1")
	fc.presence = map[string]core.Presence{"acct-b@x.test": {Namespace: "switch", TitleID: "0100E65002BB8000"}}
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}
	s.Identity = memberIdentity{s.Identity}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"roles":["moderator","developer","private-team"]}`))
	}))
	defer server.Close()
	s.Chat = &chat.Client{HTTP: server.Client(), BaseURL: server.URL, CommunityEligible: func(context.Context, string) bool { return true }}
	const path = "/api/v1/me/community/presence"
	for _, tc := range []struct {
		mode, audience string
		idle           bool
		rel            core.Relationship
		listed, game   bool
	}{
		{"online", "", false, core.RelNone, true, true},
		{"online", "friends", false, core.RelNone, true, false},
		{"online", "friends", false, core.RelFriends, true, true},
		{"online", "community", false, core.RelNone, true, true},
		{"online", "community", true, core.RelNone, true, true},
		{"away", "community", false, core.RelNone, true, true},
		{"dnd", "community", false, core.RelNone, true, true},
		{"online", "nobody", false, core.RelFriends, true, false},
		{"", "friends", false, core.RelFriends, true, true},
		{"invisible", "community", false, core.RelFriends, false, false},
		{"online", "community", false, core.RelBlockedByOther, false, false},
	} {
		s.Social = memberSocial{fc, tc.rel}
		r := do(t, s, "POST", path, b, map[string]any{"role": "admin", "mode": tc.mode, "idle": tc.idle, "audience": tc.audience})
		if r.Code != 200 {
			t.Fatal(r.Body.String())
		}
		out := do(t, s, "POST", path, a, map[string]any{"roster": true, "mode": "invisible"}).Body.String()
		if strings.Contains(out, "moderator") != tc.listed || strings.Contains(out, "Stardew Valley") != tc.game || strings.Contains(out, "game_activity") != tc.game || strings.Contains(out, "private-team") || strings.Contains(out, "admin") {
			t.Fatalf("%+v %s", tc, out)
		}
		if tc.rel == core.RelFriends && !tc.game && strings.Contains(do(t, s, "GET", "/api/v1/me/friends", a, nil).Body.String(), "title_id") {
			t.Fatal("friend activity leaked")
		}
	}
}

type scaledSocial struct {
	core.Social
	blockedSelf  map[string]bool
	blockedOther map[string]bool
}

func (s *scaledSocial) Relationship(_ context.Context, _, target string) (core.Relationship, error) {
	if s.blockedSelf[target] {
		return core.RelBlockedBySelf, nil
	}
	if s.blockedOther[target] {
		return core.RelBlockedByOther, nil
	}
	return core.RelFriends, nil
}

type chunkRecordingInvites struct {
	core.InvitationsView
	mu      sync.Mutex
	chunks  []int
	offline map[string]bool
}

func (c *chunkRecordingInvites) Presence(_ context.Context, ids []string) (map[string]core.Presence, error) {
	c.mu.Lock()
	c.chunks = append(c.chunks, len(ids))
	c.mu.Unlock()
	out := make(map[string]core.Presence, len(ids))
	for _, id := range ids {
		if c.offline[id] {
			continue
		}
		out[id] = core.Presence{Namespace: "switch", TitleID: "0100F8F0000A2000"}
	}
	return out, nil
}

type rosterIdentity struct {
	core.Identity
	mu    sync.Mutex
	calls map[string]int
}

func (r *rosterIdentity) GetAccount(_ context.Context, id string) (core.Account, error) {
	r.mu.Lock()
	r.calls[id]++
	r.mu.Unlock()
	return core.Account{ID: id, Handle: strings.TrimPrefix(id, "acct-"), Status: "active"}, nil
}

func TestRosterIncludeOfflineBlockingCacheAndChunking(t *testing.T) {
	s, _, _ := newTestAPI(t)
	viewer := "acct-a@x.test"
	token := mintFor(t, s, "a@x.test", "password-A-1")

	ident := &rosterIdentity{Identity: s.Identity, calls: map[string]int{}}
	s.Identity = ident
	s.Social = &scaledSocial{
		Social:       s.Social,
		blockedSelf:  map[string]bool{"acct-blocked-self": true},
		blockedOther: map[string]bool{"acct-blocked-other": true},
	}
	inv := &chunkRecordingInvites{
		InvitationsView: s.Invites,
		offline: map[string]bool{
			"acct-dev-offline": true,
			"acct-mod-offline": true,
			"acct-mem-offline": true,
		},
	}
	s.Invites = inv

	var rosterHits atomic.Int32
	rosterJSON := map[string]string{
		viewer:               "admin",
		"acct-dev-offline":   "developer",
		"acct-mod-offline":   "moderator",
		"acct-mem-offline":   "member",
		"acct-blocked-self":  "member",
		"acct-blocked-other": "member",
	}
	for i := range 205 {
		id := fmt.Sprintf("acct-on-%03d", i)
		rosterJSON[id] = "member"
		if _, err := s.DB.SetCommunityPresence(context.Background(), id, "online", false, store.PresenceOptions{Audience: "friends"}); err != nil {
			t.Fatal(err)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/community/roster":
			rosterHits.Add(1)
			_ = json.NewEncoder(w).Encode(rosterJSON)
		case "/internal/accounts/" + viewer + "/community":
			_, _ = w.Write([]byte(`{"roles":["admin"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s.RosterCacheTTL = time.Minute
	s.Chat = &chat.Client{
		HTTP:    srv.Client(),
		BaseURL: srv.URL,
		CommunityEligible: func(_ context.Context, id string) bool {
			return id != "acct-ineligible"
		},
	}

	rec := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
		"mode":            "online",
		"roster":          true,
		"include_offline": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var parsed struct {
		Members []map[string]string `json:"members"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]map[string]string, len(parsed.Members))
	for _, m := range parsed.Members {
		byID[m["account_id"]] = m
	}

	if byID["acct-dev-offline"]["status"] != "offline" || byID["acct-dev-offline"]["role"] != "developer" {
		t.Fatalf("unexpected dev offline entry: %+v", byID["acct-dev-offline"])
	}
	if byID["acct-mod-offline"]["status"] != "offline" || byID["acct-mod-offline"]["role"] != "moderator" {
		t.Fatalf("unexpected mod offline entry: %+v", byID["acct-mod-offline"])
	}
	if byID["acct-mem-offline"]["status"] != "offline" || byID["acct-mem-offline"]["role"] != "member" {
		t.Fatalf("unexpected mem offline entry: %+v", byID["acct-mem-offline"])
	}
	if _, ok := byID["acct-blocked-self"]; ok {
		t.Fatal("RelBlockedBySelf exposed")
	}
	if _, ok := byID["acct-blocked-other"]; ok {
		t.Fatal("RelBlockedByOther exposed")
	}
	if len(inv.chunks) != 2 || inv.chunks[0] != 200 || inv.chunks[1] != 9 {
		t.Fatalf("presence chunks = %v, want [200 9]", inv.chunks)
	}
	if byID["acct-on-204"]["game"] != "Splatoon 2" {
		t.Fatalf("expected 205th online player game resolved, got %+v", byID["acct-on-204"])
	}

	// Second request hits RosterCacheTTL without calling /internal/community/roster again.
	rec2 := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
		"mode":            "online",
		"roster":          true,
		"include_offline": true,
	})
	if rec2.Code != http.StatusOK || rosterHits.Load() != 1 {
		t.Fatalf("cache miss or bad status: code=%d hits=%d", rec2.Code, rosterHits.Load())
	}

	s.invalidateRosterCache()
	rec3 := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
		"mode":            "online",
		"roster":          true,
		"include_offline": true,
	})
	if rec3.Code != http.StatusOK || rosterHits.Load() != 2 {
		t.Fatalf("expected refresh after invalidateRosterCache: code=%d hits=%d", rec3.Code, rosterHits.Load())
	}
}

func TestAutoEnrollAccounts(t *testing.T) {
	s, _, _ := newTestAPI(t)
	var mu sync.Mutex
	var enrolledBatches [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/enroll" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Internal-Key") != "chat-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Accounts []string `json:"accounts"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		enrolledBatches = append(enrolledBatches, body.Accounts)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"enrolled":1}`))
	}))
	defer srv.Close()

	s.Chat = &chat.Client{
		HTTP:    srv.Client(),
		BaseURL: srv.URL,
		Key:     "chat-key",
		CommunityEligible: func(_ context.Context, id string) bool {
			return id != "acct-minor"
		},
	}
	s.rosterMu.Lock()
	s.rosterAt = time.Now()
	s.rosterEntries = []rosterEntry{{AccountID: "existing"}}
	s.rosterMu.Unlock()

	events := []core.Event{
		{Type: "account_created", AccountID: "acct-new-1"},
		{Type: "handle_assigned", AccountID: "acct-new-2"},
		{Type: "handle_assigned", AccountID: "acct-new-2"},
		{Type: "account_restored", AccountID: "acct-restored"},
		{Type: "profile_updated", AccountID: "acct-minor"},
		{Type: "account_unbanned", AccountID: "acct-unbanned"},
		{Type: "friend_requested", AccountID: "acct-ignored"},
	}

	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "0")
	s.autoEnrollAccounts(context.Background(), events)
	if len(enrolledBatches) != 0 {
		t.Fatalf("unexpected enroll when open enrollment disabled: %v", enrolledBatches)
	}

	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	s.autoEnrollAccounts(context.Background(), events)

	want := []string{"acct-new-1", "acct-new-2", "acct-restored", "acct-unbanned"}
	if len(enrolledBatches) != 1 || strings.Join(enrolledBatches[0], ",") != strings.Join(want, ",") {
		t.Fatalf("enrolledBatches = %v, want [%v]", enrolledBatches, want)
	}
	s.rosterMu.Lock()
	entries := s.rosterEntries
	s.rosterMu.Unlock()
	if entries != nil {
		t.Fatalf("expected roster cache invalidated, got %v", entries)
	}
}

type consolePresenceSocial struct {
	core.Social
	friends map[string]bool
}

func (c consolePresenceSocial) Relationship(_ context.Context, _, target string) (core.Relationship, error) {
	if c.friends[target] {
		return core.RelFriends, nil
	}
	return core.RelNone, nil
}

func TestRosterConsoleAndEmulatorSessions(t *testing.T) {
	s, _, _ := newTestAPI(t)
	viewer := "acct-a@x.test"
	token := mintFor(t, s, "a@x.test", "password-A-1")

	s.Identity = &rosterIdentity{Identity: s.Identity, calls: map[string]int{}}
	s.Social = consolePresenceSocial{
		Social:  s.Social,
		friends: map[string]bool{"acct-harbor": true},
	}
	s.Chat = &chat.Client{
		CommunityEligible: func(_ context.Context, id string) bool { return true },
	}

	// acct-switch: non-friend, no app heartbeat -> sees console ("Switch") AND game ("Stardew Valley") by default.
	// acct-friends: non-friend with explicit audience=friends -> sees console ("Switch"), no game.
	// acct-idle: non-friend with mode=online idle=true audience=community -> sees "away", "Harbor", and "Stardew Valley".
	// acct-harbor: friend, multi-session (titleless harbor + titled switch) -> preserves "Harbor" and game "Stardew Valley".
	// acct-harbor-post: friend, multi-session (titled switch older + titleless harbor newer) -> preserves "Harbor" and game "Stardew Valley".
	// acct-comm: non-friend with audience=community -> sees "Harbor" and game "Stardew Valley".
	// acct-inv: mode=invisible -> stays hidden even with live console session.
	// acct-nobody: audience=nobody -> online without console/game fields.
	if _, err := s.DB.SetCommunityPresence(context.Background(), "acct-friends", "online", false, store.PresenceOptions{Audience: "friends"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.SetCommunityPresence(context.Background(), "acct-idle", "online", true, store.PresenceOptions{Audience: "community"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.SetCommunityPresence(context.Background(), "acct-comm", "online", false, store.PresenceOptions{Audience: "community"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.SetCommunityPresence(context.Background(), "acct-inv", "invisible", false, store.PresenceOptions{Audience: "community"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.SetCommunityPresence(context.Background(), "acct-nobody", "online", false, store.PresenceOptions{Audience: "nobody"}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	s.ActiveSessionsCacheTTL = time.Minute
	s.ActiveSessions = func(context.Context) ([]core.ActiveSession, error) {
		calls.Add(1)
		return []core.ActiveSession{
			{AccountID: "acct-switch", Namespace: "switch", Client: "switch", TitleID: "0100E65002BB8000", SinceUnix: 100},
			{AccountID: "acct-friends", Namespace: "switch", Client: "switch", TitleID: "0100E65002BB8000", SinceUnix: 110},
			{AccountID: "acct-idle", Namespace: "switch", Client: "harbor", TitleID: "0100E65002BB8000", SinceUnix: 120},
			{AccountID: "acct-harbor", Namespace: "switch", Client: "switch", TitleID: "0100E65002BB8000", SinceUnix: 200},
			{AccountID: "acct-harbor", Namespace: "switch", Client: "harbor", TitleID: "", SinceUnix: 300},
			{AccountID: "acct-harbor-post", Namespace: "switch", Client: "harbor", TitleID: "", SinceUnix: 300},
			{AccountID: "acct-harbor-post", Namespace: "switch", Client: "switch", TitleID: "0100E65002BB8000", SinceUnix: 200},
			{AccountID: "acct-comm", Namespace: "switch", Client: "harbor", TitleID: "0100E65002BB8000", SinceUnix: 150},
			{AccountID: "acct-inv", Namespace: "switch", Client: "harbor", TitleID: "0100E65002BB8000", SinceUnix: 250},
			{AccountID: "acct-nobody", Namespace: "switch", Client: "switch", TitleID: "0100E65002BB8000", SinceUnix: 250},
		}, nil
	}

	fetch := func(includeOffline bool) map[string]map[string]string {
		t.Helper()
		rec := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
			"mode":            "online",
			"roster":          true,
			"include_offline": includeOffline,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("include_offline=%v status=%d body=%s", includeOffline, rec.Code, rec.Body.String())
		}
		var parsed struct {
			Members []map[string]string `json:"members"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]map[string]string, len(parsed.Members))
		for _, m := range parsed.Members {
			byID[m["account_id"]] = m
		}
		return byID
	}

	for _, includeOffline := range []bool{true, false} {
		byID := fetch(includeOffline)

		if _, ok := byID[viewer]; !ok {
			t.Fatalf("viewer missing (includeOffline=%v)", includeOffline)
		}
		sw := byID["acct-switch"]
		if sw["status"] != "online" || sw["platform"] != "switch" || sw["client"] != "switch" || sw["console"] != "Switch" || sw["game"] != "Stardew Valley" {
			t.Fatalf("includeOffline=%v switch=%+v", includeOffline, sw)
		}
		fr := byID["acct-friends"]
		if fr["status"] != "online" || fr["platform"] != "switch" || fr["client"] != "switch" || fr["console"] != "Switch" || fr["game"] != "" {
			t.Fatalf("includeOffline=%v friends=%+v", includeOffline, fr)
		}
		id := byID["acct-idle"]
		if id["status"] != "away" || id["platform"] != "switch" || id["client"] != "harbor" || id["console"] != "Harbor" || id["game"] != "Stardew Valley" {
			t.Fatalf("includeOffline=%v idle=%+v", includeOffline, id)
		}
		hb := byID["acct-harbor"]
		if hb["status"] != "online" || hb["platform"] != "switch" || hb["client"] != "harbor" || hb["console"] != "Harbor" || hb["game"] != "Stardew Valley" {
			t.Fatalf("includeOffline=%v harbor=%+v", includeOffline, hb)
		}
		hbp := byID["acct-harbor-post"]
		if hbp["status"] != "online" || hbp["platform"] != "switch" || hbp["client"] != "harbor" || hbp["console"] != "Harbor" || hbp["game"] != "Stardew Valley" {
			t.Fatalf("includeOffline=%v harbor-post=%+v", includeOffline, hbp)
		}
		cm := byID["acct-comm"]
		if cm["status"] != "online" || cm["console"] != "Harbor" || cm["game"] != "Stardew Valley" {
			t.Fatalf("includeOffline=%v comm=%+v", includeOffline, cm)
		}
		nb := byID["acct-nobody"]
		if nb["status"] != "online" || nb["console"] != "" || nb["platform"] != "" || nb["client"] != "" || nb["game"] != "" {
			t.Fatalf("includeOffline=%v nobody leaked device/game=%+v", includeOffline, nb)
		}
		inv := byID["acct-inv"]
		if includeOffline {
			if inv["status"] != "offline" || inv["console"] != "" || inv["platform"] != "" || inv["client"] != "" || inv["game"] != "" {
				t.Fatalf("includeOffline=true invisible leaked=%+v", inv)
			}
		} else if len(inv) != 0 {
			t.Fatalf("includeOffline=false invisible should be omitted, got=%+v", inv)
		}
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("ActiveSessions calls = %d, want 1 within cache TTL", got)
	}
}

func TestFriendPublicLobbyVisibility(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	const id = "acct-b@x.test"
	fc.friends["acct-a@x.test"] = []string{id}
	fc.presence = map[string]core.Presence{id: {Namespace: "switch", TitleID: "0100152000022000"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/lobbies" || r.Header.Get("X-Community-Scope") != "" || r.Header.Get("X-Internal-Key") != "fixture" {
			t.Error("expected a public roster request")
			w.WriteHeader(403)
			return
		}
		w.Write([]byte(`{"mario-kart-8-deluxe":[{"capacity":12,"players":["acct-b@x.test","other-player"]}]}`))
	}))
	defer server.Close()
	t.Setenv("NX_INTERNAL_KEY", "fixture")
	t.Setenv("COMMUNITY_LOBBY_URLS", `{"mario-kart-8-deluxe":"`+server.URL+`"}`)
	body := do(t, s, "GET", "/api/v1/me/friends", tok, nil).Body.String()
	if strings.Count(body, `"game_activity":"lobby"`) != 2 || strings.Contains(body, "other-player") {
		t.Fatal("expected only the friend's public activity on both projections")
	}
}

type countingSocial struct {
	core.Social
	calls atomic.Int64
}

func (c *countingSocial) Relationship(ctx context.Context, a, b string) (core.Relationship, error) {
	c.calls.Add(1)
	return c.Social.Relationship(ctx, a, b)
}

func TestRosterSingleflightAndRelationCache(t *testing.T) {
	s, _, _ := newTestAPI(t)
	token := mintFor(t, s, "a@x.test", "password-A-1")
	const viewer = "acct-a@x.test"
	const peer = "acct-peer"
	s.Identity = &rosterIdentity{Identity: s.Identity, calls: map[string]int{}}
	cs := &countingSocial{Social: s.Social}
	s.Social = cs

	gate := make(chan struct{})
	var rosterHits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/community/roster":
			if rosterHits.Add(1) == 1 {
				<-gate
			}
			_ = json.NewEncoder(w).Encode(map[string]string{viewer: "member", peer: "member"})
		case "/internal/accounts/" + viewer + "/community":
			_, _ = w.Write([]byte(`{"roles":["member"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s.RosterCacheTTL = time.Minute
	s.Chat = &chat.Client{
		HTTP:              srv.Client(),
		BaseURL:           srv.URL,
		CommunityEligible: func(context.Context, string) bool { return true },
	}

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
				"mode":            "online",
				"roster":          true,
				"include_offline": true,
			})
			if rec.Code != http.StatusOK {
				t.Errorf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		}()
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := rosterHits.Load(); got != 1 {
		t.Fatalf("concurrent cold rosterHits = %d, want 1", got)
	}
	afterCold := cs.calls.Load()

	// Next request should reuse both roster directory and per-viewer relation cache.
	rec := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
		"mode":            "online",
		"roster":          true,
		"include_offline": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if cs.calls.Load() != afterCold {
		t.Fatalf("expected cached relations, calls grew %d -> %d", afterCold, cs.calls.Load())
	}

	// Invalidating peer relation forces re-query on next call.
	s.invalidateViewerRelations(viewer, peer)
	rec2 := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
		"mode":            "online",
		"roster":          true,
		"include_offline": true,
	})
	if rec2.Code != http.StatusOK || cs.calls.Load() <= afterCold {
		t.Fatalf("expected relation re-query after invalidation: code=%d calls=%d (was %d)", rec2.Code, cs.calls.Load(), afterCold)
	}

	// Stale cache returns immediately and triggers one background refresh.
	s.rosterMu.Lock()
	s.rosterAt = time.Now().Add(-2 * time.Minute)
	s.rosterMu.Unlock()
	rec3 := do(t, s, http.MethodPost, "/api/v1/me/community/presence", token, map[string]any{
		"mode":            "online",
		"roster":          true,
		"include_offline": true,
	})
	if rec3.Code != http.StatusOK {
		t.Fatalf("stale call status=%d", rec3.Code)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && rosterHits.Load() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := rosterHits.Load(); got != 2 {
		t.Fatalf("expected background stale refresh, rosterHits = %d, want 2", got)
	}
}

func TestIsSyntheticActor(t *testing.T) {
	for _, s := range []string{"api-key", "Pakka", "pakka:timeout", "tobagind (discord:928370379347599451)", "system"} {
		if !isSyntheticActor(s) {
			t.Errorf("isSyntheticActor(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"123e4567-e89b-12d3-a456-426614174000", "acct-a@x.test"} {
		if isSyntheticActor(s) {
			t.Errorf("isSyntheticActor(%q) = true, want false", s)
		}
	}
}
