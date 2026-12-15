package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/voice"
)

func TestPrivateCall(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	tok := signIn(t, s)
	const a, b, c = "acct-a@x.test", "acct-b@x.test", "acct-c@x.test"
	fc.friends[a] = []string{b, c}
	path := "/api/v1/me/voice/call"
	create := func(peer string) voice.Room {
		rec := do(t, s, "POST", path, tok, map[string]any{"peer": peer, "start": true})
		var out struct{ Room voice.Room }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Room.Kind != "conversation" || strings.Contains(rec.Body.String(), peer) {
			t.Fatal(rec.Body.String())
		}
		return out.Room
	}
	room := create(b)
	if create(b).Code != room.Code || create(c).Code == room.Code {
		t.Fatal("not per conversation")
	}
	key := voice.Conversation{First: a, Second: b}
	ids := make(chan string, 20)
	for range 20 {
		go func() { ids <- s.Voice.ConversationRoom(key, true).Code }()
	}
	for range 20 {
		if <-ids != room.Code {
			t.Fatal("duplicate room")
		}
	}
	if s.Voice.ConversationRoom(key, false).Code != "" {
		t.Fatal("empty room visible")
	}
	if s.allowCall(context.Background(), c, s.Voice.ConversationRoom(key, true)) {
		t.Fatal("outsider")
	}
	recipient := s.live.add(store.APIToken{AccountID: b, ID: "B"})
	outsider := s.live.add(store.APIToken{AccountID: c, ID: "C"})
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/me/voice/ws?code=" + room.Code
	opts := &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + tok}}}
	ws, _, err := websocket.Dial(ctx, url, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if _, msg, err := ws.Read(ctx); err != nil || !strings.Contains(string(msg), "welcome") {
		t.Fatal(err)
	}
	select {
	case e := <-recipient.pending:
		if e.target != room.Code || e.kind != "call" {
			t.Fatal(e)
		}
	default:
		t.Fatal("no ring")
	}
	if len(outsider.pending) != 0 || len(s.Voice.Directory()) != 0 || !s.allowRing(ctx, b, room.Code) {
		t.Fatal("audience")
	}
	s.ring(a, room.Code, []string{b})
	if len(recipient.pending) != 0 {
		t.Fatal("no cooldown")
	}
	if s.Voice.ConversationRoom(key, false).Code != room.Code {
		t.Fatal("missing active room")
	}
	ws.Close(websocket.StatusNormalClosure, "")
	for range 100 {
		if _, _, ok := s.Voice.Lookup(room.Code); !ok {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if _, _, ok := s.Voice.Lookup(room.Code); ok {
		t.Fatal("stale")
	}
	room = create(b)
	fc.blocks = append(fc.blocks, [2]string{a, b})
	if do(t, s, "GET", "/api/v1/me/voice/rooms/"+room.Code, tok, nil).Code != 404 {
		t.Fatal("copied ID")
	}
	if do(t, s, "POST", path, tok, map[string]any{"peer": b}).Code != 403 {
		t.Fatal("blocked")
	}
	if do(t, s, "GET", "/api/v1/me/voice/ws?code="+room.Code, tok, nil).Code != 404 {
		t.Fatal("socket")
	}
}

func TestPrivateGroupCall(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := signIn(t, s)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in chat.GroupCommand
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Action != "history" || in.Before != 1 {
			http.Error(w, "bad lookup", 400)
			return
		}
		g := chat.GroupResult{Room: in.Room, Members: []string{"acct-b@x.test"}, Pending: []string{"acct-a@x.test"}}
		if in.Room == "joined" {
			g.Members = append(g.Members, "acct-a@x.test")
		}
		json.NewEncoder(w).Encode(g)
	}))
	defer mock.Close()
	s.Chat = chat.New(mock.URL, "test")
	for id, want := range map[string]int{"pending": 403, "joined": 200} {
		res := do(t, s, "POST", "/api/v1/me/voice/call", tok, map[string]any{"group": id, "start": true})
		if res.Code != want {
			t.Fatal(res.Code, res.Body.String())
		}
	}
}

func TestPrivateCallLiveAnswer(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	a := signIn(t, s)
	b := mintFor(t, s, "b@x.test", "password-B-1")
	fc.friends["acct-a@x.test"] = []string{"acct-b@x.test"}
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func(path, token string) *websocket.Conn {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/me/"+path, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	read := func(ws *websocket.Conn) string {
		_, msg, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(msg)
	}
	live := dial("live", b)
	defer live.CloseNow()
	if read(live) != "ready" {
		t.Fatal("not ready")
	}
	call := func(actor, peer string, start bool) voiceRoom {
		rec := do(t, s, "POST", "/api/v1/me/voice/call", actor, map[string]any{"peer": peer, "start": start})
		var out struct{ Room voiceRoom }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatal(rec.Body.String())
		}
		return out.Room
	}
	room := call(a, "acct-b@x.test", true)
	first := dial("voice/ws?code="+room.Code, a)
	defer first.CloseNow()
	if !strings.Contains(read(first), "welcome") || read(live) != "call:"+room.Code {
		t.Fatal("ring missing")
	}
	active := call(b, "acct-a@x.test", false)
	if active.Code != room.Code || len(active.Members) != 1 || active.Title != "dm" {
		t.Fatal(active)
	}
	second := dial("voice/ws?code="+active.Code, b)
	defer second.CloseNow()
	if !strings.Contains(read(second), "welcome") || !strings.Contains(read(first), "join") {
		t.Fatal("answer missing")
	}
	second.Close(websocket.StatusNormalClosure, "")
	if !strings.Contains(read(first), "leave") {
		t.Fatal("hang up missing")
	}
	if _, err := s.DB.SetCommunityPresence(ctx, "acct-b@x.test", "dnd", false, store.PresenceOptions{}); err != nil {
		t.Fatal(err)
	}
	if s.allowRing(ctx, "acct-b@x.test", room.Code) {
		t.Fatal("DND")
	}
}
