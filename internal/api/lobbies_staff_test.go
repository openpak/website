package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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
