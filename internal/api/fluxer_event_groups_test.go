package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
)

func TestFluxerEventGroups(t *testing.T) {
	s, _, _ := newTestAPI(t)
	now := time.Now().UTC()
	event := calendarEntry{ID: "special/searchtest", Channel: "splatoon", Title: "Splatfest", Game: "Splatoon 3", Start: now.Add(-time.Hour), End: now.Add(time.Hour)}
	var mode atomic.Int32
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd communityCommand
		if json.NewDecoder(r.Body).Decode(&cmd) != nil || r.Header.Get("X-Internal-Key") != "test" {
			t.Error("wrong request")
		}
		if cmd.Action == "send" {
			if r.URL.Path != "/internal/accounts/north/community" || cmd.Event != event.ID || cmd.Channel != event.Channel || cmd.Capacity != 4 || cmd.Body != "Splatoon 3 · Splatfest · Casual" || len(cmd.Nonce) != 32 {
				t.Error(cmd)
			}
			writes.Add(1)
			fmt.Fprint(w, "{}")
			return
		}
		if cmd.Action != "lobbies" {
			t.Error(cmd)
		}
		e := event
		m := mode.Load()
		switch m {
		case 1:
			e.End = now.Add(2 * time.Hour)
		case 2:
			e.Start = now.Add(10 * time.Minute)
		case 3:
			e.End = now.Add(-time.Minute)
		case 4:
			e.Title = "Changed"
		case 5:
			e.ID = "other"
		}
		ch := map[string]any{"name": "splatoon", "history": m != 6, "private": m == 7, "write": m != 8}
		rooms := []any{map[string]any{"id": 91, "event": "other", "body": "other group", "channel": e.Channel, "capacity": 4, "expires": event.End}}
		for i := 1; i <= 5; i++ {
			rooms = append(rooms, map[string]any{"id": i, "event": event.ID, "channel": e.Channel, "capacity": 4, "body": "Friendly", "expires": event.End})
		}
		json.NewEncoder(w).Encode(map[string]any{"channels": []any{ch}, "events": []calendarEntry{e}, "lobbies": rooms})
	}))
	defer server.Close()
	s.Chat = chat.New(server.URL, "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return id == "north" || id == "south" }
	run := func(command string) string { out, _ := s.FluxerLobby(t.Context(), "north", command); return out }
	const prefix = "!lobby event 1ccb91c44047"
	if out := run("!lobby events"); !strings.Contains(out, prefix) || strings.Contains(out, "special/") {
		t.Fatal(out)
	}
	if out := run(prefix); strings.Contains(out, "other group") || !strings.Contains(out, prefix+" page 2") || strings.Contains(out, "join 5") {
		t.Fatal(out)
	}
	if out := run(prefix + " page 2"); !strings.Contains(out, "join 5") || strings.Contains(out, "join 1") {
		t.Fatal(out)
	}
	preview := func() string {
		draft := run(prefix + " 4 Casual")
		code := regexp.MustCompile("!lobby confirm [a-f0-9]{32}").FindString(draft)
		if code == "" || !strings.Contains(draft, "ending by") {
			t.Fatal(draft)
		}
		return code
	}
	for m := int32(1); m <= 8; m++ {
		code := preview()
		mode.Store(m)
		run(code)
		if m != 1 && m != 4 && strings.Contains(run(prefix+" 4 Casual"), "confirm") {
			t.Fatalf("invalid preview for %d", m)
		}
		mode.Store(0)
		run(code)
	}
	if writes.Load() != 0 {
		t.Fatal("stale draft published")
	}
	code := preview()
	s.FluxerLobby(t.Context(), "south", code)
	run(code)
	run(code)
	if writes.Load() != 1 {
		t.Fatal("publication count", writes.Load())
	}
}
