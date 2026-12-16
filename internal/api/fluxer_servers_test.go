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
)

func TestFluxerServerRooms(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("X-Community-Scope") != "" || r.Header.Get("X-Internal-Key") != "fixture" {
			t.Error("wrong scope")
		}
		fmt.Fprint(w, `{"pico-park":[{"private":true,"players":["secret"],"capacity":7},{"players":["alice","bob"],"capacity":2},{"players":["c"],"capacity":4},{"players":["x"],"capacity":0},{"players":[],"capacity":3}],"arms":[]}`)
	}))
	defer upstream.Close()
	t.Setenv("NX_INTERNAL_KEY", "fixture")
	t.Setenv("COMMUNITY_RESTRICTED_COUNTS", "1")
	t.Setenv("COMMUNITY_LOBBY_URLS", fmt.Sprintf(`{"arms":%q,"pico-park":%q,"missing":%q}`, upstream.URL, upstream.URL, upstream.URL))
	allowed := true
	s := Server{Chat: &chat.Client{CommunityEligible: func(context.Context, string) bool { return allowed }}}
	for _, actor := range []string{"a", "b"} {
		r, ok := s.FluxerLobbyMenu(t.Context(), actor, "!lobby servers")
		if !ok || r.Servers == nil || r.Servers.Total != 3 || r.Servers.Responding != 2 || len(r.Servers.Games) != 1 {
			t.Fatal(r)
		}
		game := r.Servers.Games[0]
		if game.Title != "Pico Park" || len(game.Seats) != 2 || game.Seats[0] != [2]int{1, 4} || game.Seats[1] != [2]int{2, 2} {
			t.Fatal(game)
		}
		raw, _ := json.Marshal(r)
		for _, sensitive := range []string{"alice", "secret", "bob", "private", "players", "1,7"} {
			if strings.Contains(string(raw), sensitive) {
				t.Fatal(string(raw))
			}
		}
	}
	if requests.Load() != 3 {
		t.Fatal("cache missed", requests.Load())
	}
	allowed = false
	if r, ok := s.FluxerLobbyMenu(t.Context(), "a", "!lobby servers"); ok || r.Servers != nil {
		t.Fatal("stale authorization")
	}
	allowed = true
	s.publicRooms.expires = time.Time{}
	t.Setenv("COMMUNITY_LOBBY_URLS", "{}")
	if r, ok := s.FluxerLobbyMenu(t.Context(), "a", "!lobby servers"); !ok || r.Servers != nil || !strings.Contains(r.Value, "unavailable") {
		t.Fatal(r)
	}
}
