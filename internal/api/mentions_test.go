package api

import (
	"context"
	"encoding/json"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type mentionIdentity struct{ *handleIdentity }

func (m mentionIdentity) ResolveHandle(_ context.Context, h string) (string, error) {
	if h == "friend1" {
		return "acct-b@x.test", nil
	}
	return "", core.ErrNotFound
}
func (m mentionIdentity) GetAccount(ctx context.Context, id string) (core.Account, error) {
	a, e := m.Identity.GetAccount(ctx, id)
	a.Handle = "author1"
	return a, e
}

type mentionSocial struct {
	core.Social
	blocked bool
}

func (m mentionSocial) Relationship(context.Context, string, string) (core.Relationship, error) {
	if m.blocked {
		return core.RelBlockedByOther, nil
	}
	return core.RelNone, nil
}
func TestMentionHandles(t *testing.T) {
	text := "Hi @Friend1, @friend1 test@notthis https://example.test/@notthis @skipthis_1 @abcdefghijklmnop @ABCDEF @abcdef2 @abcdef3 @abcdef4 @abcdef5"
	if got := strings.Join(mentionHandles(text), ","); got != "friend1,abcdef,abcdef2,abcdef3,abcdef4" {
		t.Fatal(got)
	}
}
func TestMentionInbox(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := signIn(t, s)
	b := mintFor(t, s, "b@x.test", "password-B-1")
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	var removed, private, spoiler atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/verse" {
			json.NewEncoder(w).Encode(map[string]any{"channels": []any{map[string]any{"name": "english", "history": true, "private": private.Load(), "write": true}}})
			return
		}
		if removed.Load() {
			w.WriteHeader(404)
			return
		}
		var input struct{ Action, Account, Community string }
		json.NewDecoder(r.Body).Decode(&input)
		if input.Community != "123" || input.Action == "thread" && input.Account != "acct-b@x.test" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"community": "123", "posts": []any{map[string]any{"id": "987", "body": "Hi @Friend1", "spoiler": spoiler.Load()}}, "bindings": map[string]any{"987": map[string]string{"account": "acct-a@x.test"}}})
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	const url = "/api/v1/me/community/mentions"
	res := do(t, s, "POST", "/api/v1/me/community/verse", a, map[string]any{"action": "post", "body": "Hi @Friend1", "channel": "english"})
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	check := func(token string, visible bool) {
		t.Helper()
		r := do(t, s, "GET", url+"?unread=1", token, nil)
		body := r.Body.String()
		if r.Code != 200 || strings.Contains(body, "acct-") || strings.Contains(body, "@author1") != visible || strings.Contains(body, "Hi @Friend1") != (visible && !spoiler.Load()) {
			t.Fatal(r.Code, body)
		}
	}
	check(b, true)
	check(a, false)
	spoiler.Store(true)
	check(b, true)
	removed.Store(true)
	check(b, false)
	removed.Store(false)
	private.Store(true)
	check(b, false)
	private.Store(false)
	social := s.Social
	s.Social = mentionSocial{social, true}
	check(b, false)
	s.Social = social
	for _, token := range []string{a, b} {
		res := do(t, s, "POST", url+"/read", token, map[string]any{"posts": []string{"987"}})
		if res.Code != 200 {
			t.Fatal(res.Code)
		}
		check(b, token == a)
	}
}
