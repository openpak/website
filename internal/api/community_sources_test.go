package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openpak/website/internal/lobbies"
)

func TestVerseBinding(t *testing.T) {
	s := Server{Links: &fakeCore{subjectToAc: map[string]string{"42": "current"}}}
	for _, tc := range []struct {
		b    verseBinding
		want string
	}{
		{verseBinding{Console: "42", Account: "stale"}, "current"},
		{verseBinding{Console: "43", Account: "stale"}, ""},
		{verseBinding{Console: "1800000001"}, ""},
		{verseBinding{Account: "web"}, "web"},
	} {
		if got := s.versePeer(context.Background(), tc.b); got != tc.want {
			t.Fatal(got)
		}
	}
}
func TestAdditionalGameFeed(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Key") != "test" || r.URL.Path != "/internal/community/lobbies" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"new-title":[]}`))
	}))
	defer h.Close()
	for _, tc := range []struct {
		slug, key string
		ok        bool
	}{{"new-title", "test", true}, {"other", "test", false}, {"new-title", "wrong", false}} {
		if _, ok := lobbies.FetchGame(context.Background(), tc.slug, h.URL, tc.key, false); ok != tc.ok {
			t.Fatal(tc)
		}
	}
}

func TestPilotCounts(t *testing.T) {
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "owner")
	t.Setenv("COMMUNITY_PILOT_COUNTS", "1")
	if !pilotCounts("owner") || pilotCounts("stranger") {
		t.Fatal("owner gate")
	}
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	if pilotCounts("owner") {
		t.Fatal("open membership exposed private rooms")
	}
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "owner,another")
	if pilotCounts("owner") {
		t.Fatal("enrollment must disable private counts")
	}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Community-Scope") != "pilot-counts" {
			w.Write([]byte(`{"test":[]}`))
			return
		}
		w.Write([]byte(`{"test":[{"private":true,"capacity":2,"players":["secret"]}]}`))
	}))
	defer h.Close()
	for _, pilot := range []bool{false, true} {
		rooms, ok := lobbies.FetchGame(context.Background(), "test", h.URL, "key", pilot)
		if !ok || (!pilot && len(rooms) != 0) || (pilot && (len(rooms) != 1 || rooms[0].Players[0] != "")) {
			t.Fatal(rooms)
		}
	}
}

func TestPublicLobbyRequestDoesNotForwardPilotScope(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Community-Scope") != "" {
			t.Error("unexpected pilot scope")
		}
		w.Write([]byte(`{"test":[{"private":true,"capacity":2,"players":["secret"]}]}`))
	}))
	defer h.Close()
	rooms, ok := lobbies.FetchGame(context.Background(), "test", h.URL, "key", false)
	if !ok || len(rooms) != 0 {
		t.Fatal("private lobby exposed")
	}
}

func TestRestrictedCountsOpenEnrollment(t *testing.T) {
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	t.Setenv("COMMUNITY_PILOT_COUNTS", "1")
	t.Setenv("COMMUNITY_ACCOUNT_IDS", "owner")
	t.Setenv("COMMUNITY_RESTRICTED_COUNTS", "0")
	if restrictedCounts("owner") || restrictedCounts("member") {
		t.Fatal("pilot leaked to open enrollment")
	}
	t.Setenv("COMMUNITY_RESTRICTED_COUNTS", "1")
	if !restrictedCounts("member") || restrictedCounts("") {
		t.Fatal("expected explicit member opt-in")
	}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Community-Scope") != "pilot-counts" {
			t.Error("missing count scope")
		}
		w.Write([]byte(`{"test":[{"private":true,"capacity":8,"players":["member","friend"],"code":"hidden"},{"private":true,"capacity":1,"players":["a","b"]},{"private":true,"capacity":4,"players":[]},{"capacity":4,"players":["member"]}]}`))
	}))
	defer h.Close()
	rooms, ok := lobbies.FetchGame(context.Background(), "test", h.URL, "key", restrictedCounts("member"))
	if !ok || len(rooms) != 2 || !rooms[0].Private || rooms[0].Capacity != 8 || len(rooms[0].Players) != 2 || rooms[0].Players[0] != "" || rooms[0].Players[1] != "" || rooms[1].Players[0] != "member" {
		t.Fatal("expected anonymous restricted slots and intact public room")
	}
}
