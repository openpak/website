package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/store"
)

type lobbyIdentity struct {
	core.Identity
	calls map[string]int
}

func (l lobbyIdentity) GetAccount(_ context.Context, id string) (core.Account, error) {
	l.calls[id]++
	return core.Account{ID: id, Handle: "handle-" + id}, nil
}

func TestStaffLobbies(t *testing.T) {
	const path = "/api/v1/me/community/lobbies"
	const public = `"capacity":4,"players":["acct-a@x.test","other","pid:42",""],"host":"other","gid":17,"open":true,"code":"abc","password":"one","has_password":true,"game_mode":2,"policy":3,"description":"public"`
	const private = `"private":true,"capacity":3,"players":["other","hidden"],"host":"hidden","gid":18,"open":false,"code":"xyz","password":"two","has_password":true,"game_mode":4,"policy":5,"description":"private"`
	const staffRooms = `[{` + public + `,"members":[
 {"account_id":"acct-a@x.test","handle":"handle-acct-a@x.test","avatar_url":"/media/avatars/acct-a@x.test/256"},
 {"account_id":"other","handle":"handle-other","avatar_url":"/media/avatars/other/256","is_host":true},
 {"account_id":"pid:42"},{"account_id":""}]},
 {` + private + `,"members":[
 {"account_id":"other","handle":"handle-other","avatar_url":"/media/avatars/other/256"},
 {"account_id":"hidden","handle":"handle-hidden","avatar_url":"/media/avatars/hidden/256","is_host":true}]}]`
	const visible = `{"capacity":4,"players":["self","","",""]}`
	for _, tc := range []struct {
		name, role, counts, scope string
		linked                    bool
	}{
		{"admin", "admin", "0", "staff-inspect", false},
		{"developer", "developer", "1", "staff-inspect", false},
		{"moderator", "moderator", "0", "staff-inspect", false},
		{"member", "member", "0", "", false},
		{"counts", "member", "1", "pilot-counts", false},
		{"linked staff", "admin", "0", "", true},
		{"chat unavailable", "", "0", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := newTestAPI(t)
			token := mintFor(t, s, "a@x.test", "password-A-1")
			calls := map[string]int{}
			s.Identity = lobbyIdentity{s.Identity, calls}
			s.Media = media.New(media.NewMemStorage())
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/internal/accounts/acct-a@x.test/community" {
					t.Errorf("unexpected role request %s", r.URL.Path)
				}
				if tc.role == "" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				fmt.Fprintf(w, `{"roles":[%q]}`, tc.role)
			}))
			defer backend.Close()
			s.Chat = &chat.Client{HTTP: backend.Client(), BaseURL: backend.URL, CommunityEligible: func(context.Context, string) bool { return true }}
			feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if scope := r.Header.Get("X-Community-Scope"); scope != tc.scope {
					t.Errorf("scope = %q, want %q", scope, tc.scope)
				}
				// Send privileged fields regardless of scope to exercise response filtering.
				fmt.Fprint(w, `{"arms":[{`+public+`,"members":[{"account_id":"stale"}]},{`+private+`,"members":[{"account_id":"stale"}]}]}`)
			}))
			defer feed.Close()
			t.Setenv("NX_INTERNAL_KEY", "test")
			t.Setenv("COMMUNITY_LOBBY_URLS", `{"arms":"`+feed.URL+`"}`)
			t.Setenv("COMMUNITY_PILOT_COUNTS", "0")
			t.Setenv("COMMUNITY_RESTRICTED_COUNTS", tc.counts)
			var rec *httptest.ResponseRecorder
			if tc.linked {
				rec = httptest.NewRecorder()
				s.handleLobbies(rec, httptest.NewRequest(http.MethodPost, path, nil), store.APIToken{AccountID: "acct-a@x.test", ID: "community-test"})
			} else {
				rec = do(t, s, http.MethodPost, path, token, map[string]any{"role": "admin", "staff_view": true})
			}
			if rec.Code != 200 {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			rooms, flag := "["+visible+"]", ""
			wantCalls := map[string]int{}
			switch tc.scope {
			case "staff-inspect":
				rooms, flag = staffRooms, `,"staff_view":true`
				wantCalls = map[string]int{"acct-a@x.test": 1, "other": 1, "hidden": 1}
			case "pilot-counts":
				rooms = `[` + visible + `,{"private":true,"capacity":3,"players":["",""]}]`
			}
			expected := `{"games":[{"title":"ARMS","available":true,"rooms":` + rooms + `}]` + flag + `}`
			var got, want any
			if err := json.Unmarshal([]byte(expected), &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %s, want %s", rec.Body, expected)
			}
			if !reflect.DeepEqual(calls, wantCalls) {
				t.Errorf("account lookups = %v, want %v", calls, wantCalls)
			}
		})
	}
}

func TestStaffLobbiesActivePlayers(t *testing.T) {
	const path = "/api/v1/me/community/lobbies"
	setup := func(t *testing.T, role string) (*Server, string, *atomic.Int32, *error) {
		t.Helper()
		s, _, _ := newTestAPI(t)
		token := mintFor(t, s, "a@x.test", "password-A-1")
		s.Identity = lobbyIdentity{s.Identity, map[string]int{}}
		s.Media = media.New(media.NewMemStorage())
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"roles":[%q]}`, role)
		}))
		t.Cleanup(backend.Close)
		s.Chat = &chat.Client{HTTP: backend.Client(), BaseURL: backend.URL, CommunityEligible: func(context.Context, string) bool { return true }}
		feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"arms":[]}`)
		}))
		t.Cleanup(feed.Close)
		t.Setenv("NX_INTERNAL_KEY", "test")
		t.Setenv("COMMUNITY_LOBBY_URLS", `{"arms":"`+feed.URL+`"}`)

		var calls atomic.Int32
		var activeErr error
		s.ActiveSessions = func(context.Context) ([]core.ActiveSession, error) {
			calls.Add(1)
			if activeErr != nil {
				return nil, activeErr
			}
			return []core.ActiveSession{
				{AccountID: "acct-alice", Handle: "alice", Namespace: "switch", TitleID: "0100F8F0000A2000", Client: "switch", SinceUnix: 100},
				{AccountID: "acct-alice", Handle: "alice", Namespace: "switch", TitleID: "0100f8f0000a2000", Client: "switch", SinceUnix: 90},
				{AccountID: "acct-alice", Handle: "alice", Namespace: "switch", TitleID: "", Client: "switch", SinceUnix: 80},
				{AccountID: "acct-bob", Handle: "", Namespace: "switch", TitleID: "", Client: "harbor", OS: "linux", Idle: true, SinceUnix: 70},
				{AccountID: "acct-carol", Handle: "carol", Namespace: "wiiu", TitleID: "00050000deadbeef", Client: "wiiu", NodeID: "home", SinceUnix: 60},
			}, nil
		}
		return s, token, &calls, &activeErr
	}

	for _, role := range []string{"admin", "developer", "moderator"} {
		t.Run("staff_"+role, func(t *testing.T) {
			s, token, calls, _ := setup(t, role)
			rec := do(t, s, http.MethodPost, path, token, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if calls.Load() != 1 {
				t.Fatalf("ActiveSessions calls = %d, want 1", calls.Load())
			}
			var got struct {
				StaffView     bool                `json:"staff_view"`
				ActivePlayers []lobbyActivePlayer `json:"active_players"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !got.StaffView {
				t.Fatal("expected staff_view=true")
			}
			want := []lobbyActivePlayer{
				{
					AccountID: "acct-alice", Handle: "alice", AvatarURL: "/media/avatars/acct-alice/256",
					Namespace: "switch", TitleID: "0100F8F0000A2000", Title: "Splatoon 2", Client: "switch", SinceUnix: 100,
				},
				{
					AccountID: "acct-bob", Handle: "handle-acct-bob", AvatarURL: "/media/avatars/acct-bob/256",
					Namespace: "switch", Client: "harbor", OS: "linux", Idle: true, SinceUnix: 70,
				},
				{
					AccountID: "acct-carol", Handle: "carol", AvatarURL: "/media/avatars/acct-carol/256",
					Namespace: "wiiu", TitleID: "00050000deadbeef", Title: "00050000deadbeef", Client: "wiiu", NodeID: "home", SinceUnix: 60,
				},
			}
			if !reflect.DeepEqual(got.ActivePlayers, want) {
				t.Fatalf("active_players = %+v, want %+v", got.ActivePlayers, want)
			}
		})
	}

	t.Run("member_excluded", func(t *testing.T) {
		s, token, calls, _ := setup(t, "member")
		rec := do(t, s, http.MethodPost, path, token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		if calls.Load() != 0 {
			t.Fatalf("ActiveSessions calls = %d, want 0", calls.Load())
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["active_players"]; ok {
			t.Fatalf("unexpected active_players for member: %s", rec.Body)
		}
		if _, ok := raw["staff_view"]; ok {
			t.Fatalf("unexpected staff_view for member: %s", rec.Body)
		}
	})

	t.Run("linked_plugin_excluded", func(t *testing.T) {
		s, _, calls, _ := setup(t, "admin")
		rec := httptest.NewRecorder()
		s.handleLobbies(rec, httptest.NewRequest(http.MethodPost, path, nil), store.APIToken{AccountID: "acct-a@x.test", ID: "community-plugin"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		if calls.Load() != 0 {
			t.Fatalf("ActiveSessions calls = %d, want 0", calls.Load())
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["active_players"]; ok {
			t.Fatalf("unexpected active_players for linked plugin: %s", rec.Body)
		}
	})

	t.Run("active_sessions_error_degrades_gracefully", func(t *testing.T) {
		s, token, calls, activeErr := setup(t, "admin")
		*activeErr = errors.New("boom")
		rec := do(t, s, http.MethodPost, path, token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		if calls.Load() != 1 {
			t.Fatalf("ActiveSessions calls = %d, want 1", calls.Load())
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if raw["staff_view"] != true {
			t.Fatalf("expected staff_view=true on error fallback: %s", rec.Body)
		}
		if _, ok := raw["active_players"]; ok {
			t.Fatalf("expected active_players omitted on error: %s", rec.Body)
		}
	})
}
