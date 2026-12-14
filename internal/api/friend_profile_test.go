package api

import (
	"context"
	"encoding/json"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
	"strings"
	"testing"
)

func TestPrivateFriendProfile(t *testing.T) {
	s, fc, db := newTestAPI(t)
	c := companion.New(db)
	c.History = apiHistory{}
	c.Catalogue = func(context.Context) map[string]string { return map[string]string{"0100E65002BB8000": "Race"} }
	s.Companion = c
	eligible := true
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return eligible }}
	var minted struct{ Token string }
	json.Unmarshal(do(t, s, "POST", "/api/v1/token", "", tokenRequest{Email: "a@x.test", Password: "password-A-1"}).Body.Bytes(), &minted)
	get := func(want int) string {
		rec := do(t, s, "GET", "/api/v1/me/friends/peer/profile", minted.Token, nil)
		if rec.Code != want {
			t.Fatalf("%d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	get(404)
	fc.friends["acct-a@x.test"] = []string{"peer"}
	body := get(200)
	if !strings.Contains(body, "Race") || !strings.Contains(body, "handle") || strings.Contains(body, "display_name") || strings.Contains(body, "last_played") {
		t.Fatal(body)
	}
	eligible = false
	if body = get(200); strings.Contains(body, "recent") {
		t.Fatal(body)
	}
	fc.blocks = append(fc.blocks, [2]string{"peer", "acct-a@x.test"})
	get(404)
}
