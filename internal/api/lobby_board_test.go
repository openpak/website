package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLobbyBoardPrivateAggregate(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Internal-Key") != "games" || r.Header.Get("X-Community-Scope") != "" || r.Header.Get("Authorization") != "" {
			t.Error("wrong credentials or scope")
		}
		fmt.Fprint(w, `{"arms":[
 {"players":["one","two"],"capacity":4,"host":"sensitive","description":"sensitive","members":[{"handle":"sensitive"}]},
 {"players":["three"],"capacity":3,"private":true},
 {"players":["four"],"capacity":3,"has_password":true},
 {"players":["five"],"capacity":3,"code":"restricted"},
 {"players":["six"],"capacity":3,"open":false},
 {"players":["seven"],"capacity":3,"policy":1},
 {"players":[],"capacity":3}
 ],"duck-game":[],"splatoon-2":[{"players":["over"],"capacity":0}]}`)
	}))
	defer upstream.Close()
	t.Setenv("NX_INTERNAL_KEY", "games")
	t.Setenv("COMMUNITY_RESTRICTED_COUNTS", "1")
	t.Setenv("COMMUNITY_LOBBY_URLS", fmt.Sprintf(`{"arms":%[1]q,"duck-game":%[1]q,"splatoon-2":%[1]q,"splatoon-3":%[1]q,"unknown":%[1]q}`, upstream.URL))
	request := func(key string, status int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/internal/community/lobby-board", nil)
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		handleLobbyBoard(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(w.Code)
		}
		return strings.TrimSpace(w.Body.String())
	}
	t.Setenv("WEBSITE_INTERNAL_KEY", "")
	request("test", 503)
	t.Setenv("WEBSITE_INTERNAL_KEY", "private")
	request("test", 401)
	if calls.Load() != 0 {
		t.Fatal("unauthorized upstream request")
	}
	got := request("private", 200)
	if got != `{"Total":5,"Responding":2,"Games":[{"Title":"ARMS","Rooms":1,"Players":2,"Capacity":4}]}` {
		t.Fatal(got)
	}
	t.Setenv("COMMUNITY_LOBBY_URLS", "{}")
	request("private", 503)
}
