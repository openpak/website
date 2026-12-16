package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
)

func TestFluxerLobby(t *testing.T) {
	s, _, db := newTestAPI(t)
	game, err := db.CreateRequest(t.Context(), store.Request{Kind: "title", Console: "Wii U", Name: "Trial Kart", Status: "planned"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		if _, err := db.CreateRequest(t.Context(), store.Request{Kind: "title", Console: "Wii U", Status: "live", Name: fmt.Sprintf("Test Game %d", i)}, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	var writes atomic.Int32
	var revoked atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd communityCommand
		if json.NewDecoder(r.Body).Decode(&cmd) != nil || r.Header.Get("X-Internal-Key") != "test" {
			t.Error("wrong request")
		}
		switch cmd.Action {
		case "lobbies":
			fmt.Fprintf(w, `{"channels":[{"category":"platforms","name":"wii-u","group_write":%t},{"category":"platforms","name":"staff","private":true,"group_write":true}],"lobbies":[{"id":11,"capacity":4,"channel":"wii-u","expires":%q,"body":"Trial`+"\u0060"+`\n@everyone","members":["PRIVATE"],"host":"PRIVATE"},{"id":12,"capacity":2,"count":2,"expires":%q},{"id":13,"capacity":4,"own":true,"expires":%q},{"id":14,"capacity":2,"expires":"2000-01-01T00:00:00Z"}]}`, !revoked.Load(), time.Now().Add(time.Hour).Format(time.RFC3339), time.Now().Add(time.Hour).Format(time.RFC3339), time.Now().Add(time.Hour).Format(time.RFC3339))
			return
		case "host_lobby":
			if cmd.Body != "Trial Kart · Race" || cmd.Channel != "wii-u" || cmd.Capacity != 4 || len(cmd.Nonce) != 32 || r.URL.Path != "/internal/accounts/north/community" {
				t.Error("wrong group")
			}
		case "join":
			if cmd.Channel != "wii-u" || cmd.Post != 11 {
				t.Error("wrong group")
			}
		default:
			t.Error(cmd.Action)
		}
		writes.Add(1)
		fmt.Fprint(w, "{}")
	}))
	defer mock.Close()
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return id == "north" || id == "south" }
	groups, ok := s.FluxerLobbyMenu(t.Context(), "north", "!lobbies")
	if !ok || len(groups.Groups) != 3 || groups.Groups[0].Action != "!lobby join 11" || groups.Groups[1].Action != "" || groups.Groups[2].Action != "!lobby close 13" || strings.Contains(fmt.Sprint(groups), "PRIVATE") || strings.ContainsAny(groups.Groups[0].Label, "\n`") {
		t.Fatal(groups)
	}
	games, ok := s.FluxerLobbyMenu(t.Context(), "north", "!lobby games Test")
	if !ok || len(games.Groups) != 6 || games.Next != "!lobby games page=2 Test" || !strings.HasPrefix(games.Groups[0].Action, "!lobby host ") {
		t.Fatal(games)
	}
	run := func(id, command string) string {
		text, _ := s.FluxerLobby(t.Context(), id, command)
		return text
	}
	if !strings.Contains(run("north", "!lobby games Test"), "!lobby games page=2 Test") || !strings.Contains(run("north", "!lobby games page=2 Test"), "!lobby host") {
		t.Fatal("pagination")
	}
	if run("blocked", "!lobbies") != "" {
		t.Fatal("blocked")
	}
	if list := run("north", "!lobbies"); strings.Contains(list, "PRIVATE") || !strings.Contains(list, "!lobby join 11") || strings.Contains(list, "join 14") || !strings.Contains(list, "close 13") {
		t.Fatal(list)
	}
	for _, cmd := range []string{"close 11", "leave 13", "join 12", "join 14", "join 11 staff", "host 1 1", "host 1 65"} {
		run("north", "!lobby "+cmd)
	}
	host := fmt.Sprintf("!lobby host %d 4 Race", game.ID)
	preview := func() string {
		text := run("north", host)
		code := regexp.MustCompile("!lobby confirm [0-9a-f]{32}").FindString(text)
		if code == "" {
			t.Fatal(text)
		}
		return code
	}
	code := preview()
	run("south", code)
	revoked.Store(true)
	run("north", code)
	revoked.Store(false)
	run("north", code)
	code = preview()
	run("north", strings.Replace(code, "confirm", "cancel", 1))
	run("north", code)
	if writes.Load() != 0 {
		t.Fatal("unconfirmed write")
	}
	code = preview()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { run("north", code) })
	}
	wg.Wait()
	if writes.Load() != 1 {
		t.Fatal("replayed publish")
	}
	run("south", "!lobby join 11")
	if writes.Load() != 2 {
		t.Fatal("join failed")
	}
}

func TestFluxerLobbyFirstVisit(t *testing.T) {
	s, _, _ := newTestAPI(t)
	var calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd communityCommand
		json.NewDecoder(r.Body).Decode(&cmd)
		switch calls.Add(1) {
		case 1, 2:
			if cmd.Action != "lobbies" {
				t.Error("wrong initial action")
			}
			w.WriteHeader(403)
			return
		case 3:
			if cmd.Action != "list" || r.Header.Get("X-Community-Enroll") != "member" {
				t.Error("incorrect enrollment")
			}
		case 4:
			if cmd.Action != "lobbies" {
				t.Error("wrong retry")
			}
		default:
			t.Error("unexpected request")
		}
		fmt.Fprint(w, "{}")
	}))
	defer mock.Close()
	s.Chat = chat.New("http://unused", "test")
	s.Chat.CommunityBackend = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return id == "north" }
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "0")
	if _, ok := s.communityCall(t.Context(), "north", communityCommand{Action: "lobbies"}); ok || calls.Load() != 1 {
		t.Fatal("enrollment disabled")
	}
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	if _, ok := s.communityCall(t.Context(), "north", communityCommand{Action: "lobbies"}); !ok || calls.Load() != 4 {
		t.Fatal("first visit")
	}
}
