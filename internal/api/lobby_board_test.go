package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLobbyBoardPublicCounts(t *testing.T) {
	t.Setenv("WEBSITE_INTERNAL_KEY", "test")
	t.Setenv("NX_INTERNAL_KEY", "backend")
	t.Setenv("COMMUNITY_RESTRICTED_COUNTS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Community-Scope") != "" || r.Header.Get("X-Internal-Key") != "backend" {
			t.Error("wrong upstream scope")
		}
		fmt.Fprint(w, `{"pico-park":[{"private":true,"players":["secret"],"capacity":7},{"players":["alice","bob"],"capacity":8},{"players":[],"capacity":3},{"players":["invalid"],"capacity":0}],"arms":[]}`)
	}))
	defer srv.Close()
	call := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/internal/community/lobby-board", nil)
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		new(Server).handleLobbyBoard(w, r)
		return w
	}
	t.Setenv("COMMUNITY_LOBBY_URLS", "{}")
	if call("bad").Code != 401 || call("test").Code != 503 {
		t.Fatal("missing authorization or configuration guard")
	}
	t.Setenv("COMMUNITY_LOBBY_URLS", fmt.Sprintf(`{"arms":%q,"pico-park":%q,"missing":%q}`, srv.URL, srv.URL, srv.URL))
	w := call("test")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"Total":3,"Responding":2,"Games":[{"Title":"Pico Park","Rooms":1,"Players":2,"Capacity":8}]}` {
		t.Fatal(w.Code, w.Body.String())
	}
}
