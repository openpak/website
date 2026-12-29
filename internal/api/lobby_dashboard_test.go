package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/openpak/website/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type dashboardSocial struct{ core.Social }

func (dashboardSocial) Relationship(_ context.Context, a, b string) (core.Relationship, error) {
	if a == "viewer" && b == "friend" {
		return core.RelFriends, nil
	}
	return core.RelNone, nil
}
func TestLobbyDashboard(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	s.Social = dashboardSocial{fc}
	fc.friends["viewer"] = []string{"friend", "former"}
	s.ActiveSessions = func(context.Context) ([]core.ActiveSession, error) {
		return []core.ActiveSession{{AccountID: "friend"}, {AccountID: "friend"}, {AccountID: "other"}}, nil
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch, e := hex.DecodeString(r.Header.Get("X-Room-Challenge"))
		if e != nil || len(ch) != 32 || r.Header.Get("X-Community-Scope") != "pilot-counts" {
			t.Error("wrong scope")
		}
		fmt.Fprintf(w, `{"arms":[{"players":["friend","former","other"],"capacity":4,"host":"secret"},{"private":true,"players":["%s","unknown"],"capacity":3,"code":"secret"},{"private":true,"players":["friend"],"capacity":2}]}`, roomProof("key", ch, "friend"))
	}))
	defer srv.Close()
	t.Setenv("NX_INTERNAL_KEY", "key")
	t.Setenv("COMMUNITY_RESTRICTED_COUNTS", "1")
	t.Setenv("COMMUNITY_LOBBY_URLS", `{"arms":"`+srv.URL+`"}`)
	for _, a := range []string{"viewer", "stranger"} {
		v, e := s.LobbyDashboard(context.Background(), a, func(id string) string { return "visible" })
		if e != nil {
			t.Fatal(e)
		}
		b, _ := json.Marshal(v)
		text := string(b)
		if strings.Contains(text, "secret") || strings.Contains(text, "former") || strings.Contains(text, "other") || !strings.Contains(text, `"online":2`) || strings.Count(text, `"private":true`) != 2 {
			t.Fatal(text)
		}
		expected := 0
		if a == "viewer" {
			expected = 2
		}
		if strings.Count(text, "visible") != expected {
			t.Fatal(text)
		}
	}
}
