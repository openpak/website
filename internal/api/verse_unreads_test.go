package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

func TestVerseUnreadsAndReadTracking(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	fc.accounts["c@x.test"], fc.verified["c@x.test"] = "password-C-1", true
	tokA := mintFor(t, s, "a@x.test", "password-A-1")
	tokB := mintFor(t, s, "b@x.test", "password-B-1")
	tokC := mintFor(t, s, "c@x.test", "password-C-1")

	const switchComm = "10932996903433182699"
	req, err := s.DB.CreateRequest(context.Background(), store.Request{
		Kind:    "title",
		Name:    "Splatoon 3",
		Console: "Switch",
		Status:  "live",
	}, "ops")
	if err != nil {
		t.Fatal(err)
	}
	reqID := req.ID
	if _, err := s.DB.SetCommunityChannelPrefs(context.Background(), "acct-b@x.test", []int64{reqID}, []string{"switch"}); err != nil {
		t.Fatal(err)
	}

	var seq atomic.Int64
	postOwners := map[string]string{}
	verseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Account, Community, Action, Post, Body string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		switch in.Action {
		case "profile":
			_ = json.NewEncoder(w).Encode(map[string]any{"account": postOwners[in.Post]})
		case "post", "reply":
			pid := fmt.Sprintf("vpost-%d", seq.Add(1))
			postOwners[pid] = in.Account
			_ = json.NewEncoder(w).Encode(map[string]any{
				"bindings": map[string]any{pid: map[string]any{"account": in.Account}},
				"posts":    []map[string]any{{"id": pid, "body": in.Body}},
			})
		case "fresh", "popular", "thread":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"bindings": map[string]any{},
				"posts":    []map[string]any{},
			})
		case "delete":
			delete(postOwners, in.Post)
			_ = json.NewEncoder(w).Encode(map[string]any{"deleted": in.Post})
		default:
			w.WriteHeader(400)
		}
	}))
	defer verseSrv.Close()

	chatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path != "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"channel": "updates",
				"channels": []map[string]any{
					{"name": "updates", "category": "community", "history": true, "unread": false},
					{"name": "switch", "category": "platforms", "history": true, "write": true, "private": false, "unread": false, "verse_url": "https://verse.openpak.org/communities/" + switchComm},
				},
				"posts": []any{},
				"roles": []string{},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer chatSrv.Close()

	t.Setenv("COMMUNITY_VERSE_URL", verseSrv.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test-verse-key")
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"switch":"`+switchComm+`"}`)
	s.Chat = &chat.Client{
		HTTP:              chatSrv.Client(),
		BaseURL:           chatSrv.URL,
		CommunityEligible: func(context.Context, string) bool { return true },
	}

	// Author A posts twice in #switch and once in Splatoon 3; Author C posts once in #switch.
	for i := 0; i < 2; i++ {
		res := do(t, s, http.MethodPost, "/api/v1/me/community/verse", tokA, map[string]any{"channel": "switch", "action": "post", "body": fmt.Sprintf("hi %d", i)})
		if res.Code != 200 {
			t.Fatalf("post %d in #switch: %d %s", i, res.Code, res.Body.String())
		}
	}
	resC := do(t, s, http.MethodPost, "/api/v1/me/community/verse", tokC, map[string]any{"channel": "switch", "action": "post", "body": "from c"})
	if resC.Code != 200 {
		t.Fatalf("post by C: %d %s", resC.Code, resC.Body.String())
	}
	var resCData struct {
		Posts []struct{ ID string } `json:"posts"`
	}
	_ = json.Unmarshal(resC.Body.Bytes(), &resCData)
	cPostID := resCData.Posts[0].ID

	if resG := do(t, s, http.MethodPost, "/api/v1/me/community/verse", tokA, map[string]any{"game": reqID, "action": "post", "body": "splat"}); resG.Code != 200 {
		t.Fatalf("post in game: %d %s", resG.Code, resG.Body.String())
	}

	fetchSnap := func(tok string, action string) struct {
		Channels []struct {
			Name        string `json:"name"`
			Unread      bool   `json:"unread"`
			UnreadCount int    `json:"unread_count"`
		} `json:"channels"`
		GameUnreads map[string]int `json:"game_unreads"`
	} {
		t.Helper()
		rec := do(t, s, http.MethodPost, "/api/v1/me/community", tok, map[string]any{"action": action, "channel": "updates"})
		if rec.Code != 200 {
			t.Fatalf("community(%s): %d %s", action, rec.Code, rec.Body.String())
		}
		var out struct {
			Channels []struct {
				Name        string `json:"name"`
				Unread      bool   `json:"unread"`
				UnreadCount int    `json:"unread_count"`
			} `json:"channels"`
			GameUnreads map[string]int `json:"game_unreads"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// B sees 3 unread on #switch (2 from A + 1 from C) and 1 on game Splatoon 3.
	snapB := fetchSnap(tokB, "list")
	if snapB.Channels[1].UnreadCount != 3 || !snapB.Channels[1].Unread {
		t.Fatalf("B #switch unread = %+v, want unread=true count=3", snapB.Channels[1])
	}
	if snapB.GameUnreads[fmt.Sprint(reqID)] != 1 {
		t.Fatalf("B game_unreads = %+v, want %d=1", snapB.GameUnreads, reqID)
	}

	// Author A only sees C's 1 post on #switch (never counts own posts).
	snapA := fetchSnap(tokA, "list")
	if snapA.Channels[1].UnreadCount != 1 {
		t.Fatalf("A #switch unread = %+v, want count=1", snapA.Channels[1])
	}

	// Blocking C hides C's post from B's unread count (3 -> 2).
	s.Social = selectiveBlockSocial{Social: fc, blocked: map[string]bool{"acct-c@x.test": true}}
	snapBBlocked := fetchSnap(tokB, "list")
	if snapBBlocked.Channels[1].UnreadCount != 2 {
		t.Fatalf("B blocked #switch unread = %+v, want count=2", snapBBlocked.Channels[1])
	}
	s.Social = fc

	// C deletes C's own post -> B drops from 3 to 2 even without blocking.
	if delRes := do(t, s, http.MethodPost, "/api/v1/me/community/verse", tokC, map[string]any{"channel": "switch", "action": "delete", "post": cPostID}); delRes.Code != 200 {
		t.Fatalf("delete post: %d %s", delRes.Code, delRes.Body.String())
	}
	snapBAfterDel := fetchSnap(tokB, "list")
	if snapBAfterDel.Channels[1].UnreadCount != 2 {
		t.Fatalf("after delete #switch unread = %+v, want count=2", snapBAfterDel.Channels[1])
	}

	// B reads #switch via verse(fresh) -> #switch clears to 0 while game unread remains 1.
	if rFresh := do(t, s, http.MethodPost, "/api/v1/me/community/verse", tokB, map[string]any{"channel": "switch", "action": "fresh", "page": 1}); rFresh.Code != 200 {
		t.Fatalf("verse fresh: %d %s", rFresh.Code, rFresh.Body.String())
	}
	snapBAfterRead := fetchSnap(tokB, "list")
	if snapBAfterRead.Channels[1].Unread || snapBAfterRead.Channels[1].UnreadCount != 0 {
		t.Fatalf("after reading #switch: %+v", snapBAfterRead.Channels[1])
	}
	if snapBAfterRead.GameUnreads[fmt.Sprint(reqID)] != 1 {
		t.Fatalf("game unread should stay 1, got %+v", snapBAfterRead.GameUnreads)
	}

	// read_all clears remaining game unreads cleanly.
	snapBAfterAll := fetchSnap(tokB, "read_all")
	if len(snapBAfterAll.GameUnreads) != 0 {
		t.Fatalf("after read_all game_unreads = %+v, want empty", snapBAfterAll.GameUnreads)
	}
}

type selectiveBlockSocial struct {
	core.Social
	blocked map[string]bool
	seen    *[]string
}

func (s selectiveBlockSocial) Relationship(_ context.Context, _, target string) (core.Relationship, error) {
	if s.seen != nil {
		*s.seen = append(*s.seen, target)
	}
	if s.blocked[target] {
		return core.RelBlockedBySelf, nil
	}
	return core.RelNone, nil
}

func TestSyncRecentVersePosts(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	tokB := mintFor(t, s, "b@x.test", "password-B-1")

	const updatesComm = "15595937667962066637"
	const switchComm = "10932996903433182699"
	req, err := s.DB.CreateRequest(context.Background(), store.Request{
		Kind:    "title",
		Name:    "Mario Kart 8 Deluxe",
		Console: "Switch",
		Status:  "live",
	}, "ops")
	if err != nil {
		t.Fatal(err)
	}
	gameComm, ok := cutVerseID(req)
	if !ok {
		t.Fatalf("missing game community ID")
	}
	if _, err := s.DB.SetCommunityChannelPrefs(context.Background(), "acct-b@x.test", []int64{req.ID}, []string{"switch"}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	recentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/recent-posts" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Community-Key") != "test-sync-key" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{
					"id":        "upd-1",
					"community": updatesComm,
					"created":   now.Add(-2 * time.Minute).Format(time.RFC3339Nano),
					"binding":   map[string]string{"service": "pakka"},
				},
				{
					"id":        "sw-1",
					"community": switchComm,
					"created":   now.Add(-1 * time.Minute).Format(time.RFC3339Nano),
					"binding":   map[string]string{"account": "acct-a@x.test"},
				},
				{
					"id":        "sw-2",
					"community": switchComm,
					"created":   now.Add(-45 * time.Second).Format(time.RFC3339Nano),
					"binding":   map[string]string{},
				},
				{
					"id":        "mk-1",
					"community": gameComm,
					"created":   now.Add(-30 * time.Second).Format(time.RFC3339Nano),
					"binding":   map[string]string{"service": "pakka"},
				},
			},
		})
	}))
	defer recentSrv.Close()

	chatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"channel": "updates",
			"channels": []map[string]any{
				{"name": "updates", "category": "community", "history": true, "private": false, "unread": false, "verse_url": "https://verse.openpak.org/communities/" + updatesComm},
				{"name": "switch", "category": "platforms", "history": true, "private": false, "unread": false, "verse_url": "https://verse.openpak.org/communities/" + switchComm},
			},
			"posts": []any{},
			"roles": []string{},
		})
	}))
	defer chatSrv.Close()

	t.Setenv("COMMUNITY_VERSE_URL", recentSrv.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test-sync-key")
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"updates":"`+updatesComm+`","switch":"`+switchComm+`"}`)
	s.Chat = &chat.Client{
		HTTP:              chatSrv.Client(),
		BaseURL:           chatSrv.URL,
		CommunityEligible: func(context.Context, string) bool { return true },
	}
	var seenTargets []string
	s.Social = selectiveBlockSocial{Social: fc, seen: &seenTargets}

	if got := s.syncRecentVersePosts(context.Background()); got != 4 {
		t.Fatalf("first sync inserted %d, want 4", got)
	}
	if got := s.syncRecentVersePosts(context.Background()); got != 0 {
		t.Fatalf("second sync inserted %d, want 0", got)
	}

	rec := do(t, s, http.MethodPost, "/api/v1/me/community", tokB, map[string]any{"action": "list", "channel": "updates"})
	if rec.Code != 200 {
		t.Fatalf("community(list): %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Channels []struct {
			Name        string `json:"name"`
			Unread      bool   `json:"unread"`
			UnreadCount int    `json:"unread_count"`
		} `json:"channels"`
		GameUnreads map[string]int `json:"game_unreads"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Channels[0].Unread || out.Channels[0].UnreadCount != 1 {
		t.Fatalf("updates unread = %+v, want unread=true count=1", out.Channels[0])
	}
	if !out.Channels[1].Unread || out.Channels[1].UnreadCount != 2 {
		t.Fatalf("switch unread = %+v, want unread=true count=2", out.Channels[1])
	}
	if out.GameUnreads[fmt.Sprint(req.ID)] != 1 {
		t.Fatalf("game_unreads = %+v, want %d=1", out.GameUnreads, req.ID)
	}
	if len(seenTargets) != 1 || seenTargets[0] != "acct-a@x.test" {
		t.Fatalf("Relationship targets = %v, want only [acct-a@x.test] (no synthetic pakka/openverse IDs)", seenTargets)
	}
}

func cutVerseID(t store.Request) (string, bool) {
	u := pages.VerseURL(t)
	return strings.CutPrefix(u, "https://verse.openpak.org/communities/")
}
