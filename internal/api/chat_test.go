package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
)

// A block stops a message before it reaches the chat service, which only checks friendship
// and would otherwise deliver it: blocking does not end a friendship.
func TestChatSendRefusedWhenBlocked(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	sent := 0
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"message":{"id":1,"body":"hi"}}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	tok := signIn(t, s)
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}
	fc.blocks = [][2]string{{"acct-b@x.test", "acct-a@x.test"}}

	rec := do(t, s, http.MethodPost, "/api/v1/me/chat/acct-b@x.test", tok, map[string]string{"body": "hi"})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"error"`) || sent != 0 {
		t.Fatalf("blocked: %d %s, %d sent", rec.Code, rec.Body.String(), sent)
	}
	if rec := do(t, s, http.MethodPost, "/api/v1/me/chat/acct-c@x.test", tok, map[string]string{"body": "hi"}); rec.Code != http.StatusForbidden || sent != 0 {
		t.Fatalf("not a friend: %d, %d sent", rec.Code, sent)
	}
	fc.blocks = nil
	if rec := do(t, s, http.MethodPost, "/api/v1/me/chat/acct-b@x.test", tok, map[string]string{"body": "hi"}); rec.Code != http.StatusCreated || sent != 1 {
		t.Fatalf("unblocked: %d %s, %d sent", rec.Code, rec.Body.String(), sent)
	}
}

func TestChatChange(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	tok := signIn(t, s)
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}
	called := 0
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/accounts/acct-a@x.test/messages/acct-b@x.test/9" || r.Header.Get("X-Internal-Key") != "k" {
			t.Error("wrong change target")
		}
		called++
		w.Write([]byte(`{"id":9,"revision":45,"sender_reactions":["👩🏽‍💻","🎮"],"edited":true,"body":"new"}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	changes := 0
	s.Chat.OnStored = func(a, b string) { changes++ }
	path := "/api/v1/me/chat/acct-b@x.test/messages/9"
	submit := func(action string, want int) {
		rec := do(t, s, "POST", path, tok, map[string]string{"action": action, "value": "new", "from": "acct-other"})
		if rec.Code != want || want == 200 && (!strings.Contains(rec.Body.String(), `"revision":45`) || !strings.Contains(rec.Body.String(), `"sender_reactions":["👩🏽‍💻","🎮"]`)) {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	submit("edit", 200)
	submit("react_add", 200)
	submit("react_remove", 200)
	submit("unknown", 400)
	fc.blocks = [][2]string{{"acct-b@x.test", "acct-a@x.test"}}
	submit("react", 403)
	submit("react_add", 403)
	submit("react_remove", 403)
	submit("edit", 403)
	submit("delete", 200)
	if called != 4 || changes != 4 {
		t.Fatal(called, changes)
	}
}

func TestGroupAuthority(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := signIn(t, s)
	requests := 0
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/internal/accounts/acct-a@x.test/groups" || r.Header.Get("X-Internal-Key") != "key" {
			t.Error("wrong group request")
		}
		w.Write([]byte(`{"notify":["private-id"],"room":"my-room"}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "key")
	path := "/api/v1/me/chat-groups"
	for _, tc := range []struct {
		token string
		input map[string]string
		code  int
	}{
		{"", map[string]string{"action": "list"}, 401},
		{tok, map[string]string{"action": "history", "account": "someone"}, 400},
		{tok, map[string]string{"action": "send", "room": "my-room"}, 200},
		{tok, map[string]string{"action": "transfer", "room": "my-room", "target": "friend"}, 200},
		{tok, map[string]string{"action": "transfer", "room": "my-room", "owner": "friend"}, 400},
	} {
		rec := do(t, s, "POST", path, tc.token, tc.input)
		if rec.Code != tc.code || strings.Contains(rec.Body.String(), "private-id") {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	if requests != 2 {
		t.Fatal(requests)
	}
}
