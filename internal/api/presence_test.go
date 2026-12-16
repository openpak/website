package api

import (
	"context"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
	set("online", false)
	if v := list(); strings.Count(v, `"game_activity":"connected"`) != 2 {
		t.Fatal(v)
	}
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
		{"online", "", false, core.RelNone, true, false},
		{"online", "", false, core.RelFriends, true, true},
		{"online", "community", false, core.RelNone, true, true},
		{"online", "", true, core.RelFriends, true, false},
		{"away", "", false, core.RelFriends, true, false},
		{"dnd", "", false, core.RelFriends, true, false},
		{"online", "nobody", false, core.RelFriends, true, false},
		{"", "", false, core.RelFriends, true, false},
		{"invisible", "community", false, core.RelFriends, false, false},
		{"online", "community", false, core.RelBlockedByOther, false, false},
	} {
		s.Social = memberSocial{fc, tc.rel}
		r := do(t, s, "POST", path, b, map[string]any{"role": "admin", "mode": tc.mode, "idle": tc.idle, "audience": tc.audience})
		if r.Code != 200 {
			t.Fatal(r.Body.String())
		}
		out := do(t, s, "POST", path, a, map[string]any{"roster": true, "mode": "invisible"}).Body.String()
		if strings.Contains(out, "moderator") != tc.listed || strings.Contains(out, "Stardew Valley") != tc.game || strings.Contains(out, `"game_activity":"connected"`) != tc.game || strings.Contains(out, "private-team") || strings.Contains(out, "admin") {
			t.Fatalf("%+v %s", tc, out)
		}
		if tc.rel == core.RelFriends && !tc.game && strings.Contains(do(t, s, "GET", "/api/v1/me/friends", a, nil).Body.String(), "title_id") {
			t.Fatal("friend activity leaked")
		}
	}
}
