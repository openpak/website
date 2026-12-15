package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/chat"
)

func TestVerseReactionAuthority(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	token := signIn(t, s)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	var writes atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/verse" {
			json.NewEncoder(w).Encode(map[string]any{"channels": []any{map[string]any{"name": "english", "history": true, "private": false, "write": false}}})
			return
		}
		var input struct{ Action, Post, Community, Account, Emoji string }
		json.NewDecoder(r.Body).Decode(&input)
		if input.Account != "acct-a@x.test" || input.Community != "123" || input.Post != "987" || r.Header.Get("X-Community-Key") != "test" {
			t.Error("wrong target")
			w.WriteHeader(403)
			return
		}
		if input.Action == "profile" {
			w.Write([]byte(`{"account":"acct-b@x.test"}`))
			return
		}
		if input.Emoji != "🎮" || (input.Action != "react" && input.Action != "unreact") {
			t.Error("wrong action")
		}
		writes.Add(1)
		w.Write([]byte(`{"canReactEmoji":true,"community":"123","posts":[{"id":"987","reactions":{"🎮":1},"myReactions":{"🎮":true}}],"bindings":{"987":{"account":"acct-b@x.test"}}}`))
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	for _, blocked := range []bool{false, true} {
		s.Social = mentionSocial{Social: s.Social, blocked: blocked}
		for _, action := range []string{"react", "unreact"} {
			res := do(t, s, "POST", "/api/v1/me/community/verse", token, map[string]any{"action": action, "post": "987", "emoji": "🎮", "channel": "english"})
			body := res.Body.String()
			if strings.Contains(body, "acct-") || blocked && res.Code != 404 || !blocked && (res.Code != 200 || !strings.Contains(body, "🎮")) {
				t.Fatal(res.Code, body)
			}
		}
	}
	if writes.Load() != 2 {
		t.Fatal(writes.Load())
	}
}
