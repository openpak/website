package api

import (
	"context"
	"encoding/json"
	"github.com/coder/websocket"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLiveDelivery(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := mintFor(t, s, "a@x.test", "password-A-1")
	b := mintFor(t, s, "b@x.test", "password-B-1")
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}
	keys := make(chan string, 2)
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("bad request")
		}
		keys <- body["dedup_key"]
		w.WriteHeader(201)
		w.Write([]byte(`{"message":{"id":1,"body":"private","to_account":"acct-b@x.test"}}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	s.Chat.OnStored = s.MessageStored
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/me/live"
	if _, res, e := websocket.Dial(ctx, url, nil); e == nil || res == nil || res.StatusCode != 401 {
		t.Fatal("missing authentication")
	}
	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + b}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	read := func(want string) {
		t.Helper()
		_, v, e := ws.Read(ctx)
		if e != nil || string(v) != want {
			t.Fatalf("want %q got %q %v", want, v, e)
		}
	}
	read("ready")
	path := "/api/v1/me/chat/acct-b@x.test"
	do(t, s, "POST", path+"/typing", a, nil)
	read("typing:acct-a@x.test")
	if _, err := s.DB.SetCommunityPresence(ctx, "acct-a@x.test", "invisible", false, store.PresenceOptions{}); err != nil {
		t.Fatal(err)
	}
	do(t, s, "POST", path+"/typing", a, nil)
	if v := do(t, s, "POST", path, a, map[string]string{"body": "private", "nonce": strings.Repeat("a", 32)}); v.Code != 201 {
		t.Fatal(v.Body.String())
	}
	read("dm")
	key := <-keys
	if !strings.HasPrefix(key, "native-") {
		t.Fatal("missing dedup key")
	}
	if v := do(t, s, "POST", path, a, map[string]string{"body": "private", "nonce": strings.Repeat("a", 32)}); v.Code != 201 || <-keys != key {
		t.Fatal("unstable retry key")
	}
	read("dm")
	if v := do(t, s, "POST", path, a, map[string]string{"body": "private", "nonce": "bad"}); v.Code != 400 {
		t.Fatal("invalid nonce accepted")
	}
	if err := s.DB.RevokeAPITokensForAccount(ctx, "acct-b@x.test"); err != nil {
		t.Fatal(err)
	}
	s.MessageStored("acct-a@x.test", "acct-b@x.test")
	if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("expected prompt revocation: %v", err)
	}
}
func TestLiveRoomIsolation(t *testing.T) {
	var h liveHub
	a := h.add(store.APIToken{ID: "a"})
	b := h.add(store.APIToken{ID: "b"})
	h.room("a", "verse", "1", false)
	h.room("b", "verse", "2", true)
	h.room("b", "channel", "1", true)
	if len(a.pending)+len(b.pending) != 0 {
		t.Fatal("unrelated update")
	}
	h.room("b", "verse", "1", true)
	if len(a.pending) != 1 || len(b.pending) != 0 {
		t.Fatal("incorrect routing")
	}
	h.remove(a)
	h.room("b", "verse", "1", true)
	if len(a.pending) != 1 {
		t.Fatal("stale registration")
	}
}

func TestLiveSubprotocolAuth(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := mintFor(t, s, "a@x.test", "password-A-1")
	b := mintFor(t, s, "b@x.test", "password-B-1")
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}

	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		w.Write([]byte(`{"message":{"id":1,"body":"hello","to_account":"acct-b@x.test"}}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	s.Chat.OnStored = s.MessageStored

	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/me/live"

	if _, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		Subprotocols: []string{"openpak-live", "bearer.invalid-token"},
		HTTPHeader:   http.Header{"Origin": {"https://community.openpak.org"}},
	}); err == nil || res == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid subprotocol token, got res=%v err=%v", res, err)
	}

	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		Subprotocols: []string{"openpak-live", "bearer." + b},
		HTTPHeader:   http.Header{"Origin": {"https://community.openpak.org"}},
	})
	if err != nil {
		t.Fatalf("subprotocol dial failed: %v", err)
	}
	defer ws.CloseNow()

	if got := ws.Subprotocol(); got != "openpak-live" {
		t.Fatalf("expected negotiated subprotocol openpak-live, got %q", got)
	}

	read := func(want string) {
		t.Helper()
		_, v, e := ws.Read(ctx)
		if e != nil || string(v) != want {
			t.Fatalf("want %q got %q %v", want, v, e)
		}
	}

	read("ready")

	path := "/api/v1/me/chat/acct-b@x.test"
	do(t, s, "POST", path+"/typing", a, nil)
	read("typing:acct-a@x.test")

	if v := do(t, s, "POST", path, a, map[string]string{"body": "hello"}); v.Code != 201 {
		t.Fatalf("unexpected send status %d: %s", v.Code, v.Body.String())
	}
	read("dm")

	if err := s.DB.RevokeAPITokensForAccount(ctx, "acct-b@x.test"); err != nil {
		t.Fatal(err)
	}
	s.MessageStored("acct-a@x.test", "acct-b@x.test")
	if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("expected prompt revocation on subprotocol connection: %v", err)
	}
}

func TestLiveCommunityDM(t *testing.T) {
	for _, tc := range []struct {
		name, query, handle string
		want                bool
	}{
		{"enabled", "?community_alerts=1", "player", true},
		{"legacy", "", "player", false},
		{"denied", "?community_alerts=1", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := newTestAPI(t)
			token := mintFor(t, s, "a@x.test", "password-A-1")
			const owner = "acct-a@x.test"
			s.FluxerHandle = func(ctx context.Context, id string) (string, error) {
				if id != owner {
					t.Error("unexpected account")
				}
				return tc.handle, nil
			}
			mux := http.NewServeMux()
			s.RegisterRoutes(mux)
			server := httptest.NewServer(mux)
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/me/live" + tc.query
			ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"openpak-live", "bearer." + token}})
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			read := func(want string) {
				t.Helper()
				_, data, err := ws.Read(ctx)
				if err != nil || string(data) != want {
					t.Fatalf("expected %q got %q %v", want, data, err)
				}
			}
			read("ready")
			s.CommunityDM("unrelated")
			s.CommunityDM(owner)
			// An ordered marker proves suppression without depending on a read timeout.
			s.live.account(owner, "friends")
			if tc.want {
				read("community-dm")
			}
			read("friends")
		})
	}
}
