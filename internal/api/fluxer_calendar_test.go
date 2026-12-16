package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
)

func TestFluxerCalendar(t *testing.T) {
	s, _, _ := newTestAPI(t)
	var saved, muted, live, private, missing atomic.Bool
	var writes atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd communityCommand
		if json.NewDecoder(r.Body).Decode(&cmd) != nil || r.Header.Get("X-Internal-Key") != "test" || r.URL.Path != "/internal/accounts/north/community" {
			t.Error("wrong principal")
		}
		if cmd.Action != "list" {
			if cmd.Event != "special/searchtest" || cmd.Action != "remind" && cmd.Action != "forget" {
				t.Error("wrong command")
			}
			saved.Store(cmd.Action == "remind")
			writes.Add(1)
		}
		now := time.Now()
		e := calendarEntry{ID: "special/searchtest", Channel: "splatoon", Title: "Splatfest", Game: "Splatoon 3", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), Remind: saved.Load()}
		if live.Load() {
			e.Start = now.Add(-time.Minute)
		}
		events := []calendarEntry{e}
		if missing.Load() {
			events = nil
		}
		json.NewEncoder(w).Encode(map[string]any{"events": events, "channels": []any{map[string]any{"name": "splatoon", "history": true, "private": private.Load(), "muted": muted.Load()}}})
	}))
	defer mock.Close()
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return id == "north" }
	const code = "1ccb91c44047"
	if _, ok := s.FluxerCalendar(t.Context(), "south", "!remind "+code); ok {
		t.Fatal("unlinked reader")
	}
	if out, _ := s.FluxerCalendar(t.Context(), "north", "!events"); !strings.Contains(out.Value, "!remind "+code) {
		t.Fatal(out)
	}
	check := func(command, state string) {
		t.Helper()
		out, ok := s.FluxerCalendar(t.Context(), "north", command)
		if !ok || out.State != state || state != "" && out.Token != code || strings.Contains(out.Value, "special/") {
			t.Fatal(command, out)
		}
	}
	check("!remind special/searchtest", "")
	private.Store(true)
	check("!remind "+code, "")
	private.Store(false)
	check("!remind "+code, "pending")
	check("check "+code, "pending")
	if out, _ := s.FluxerCalendar(t.Context(), "north", "!reminders"); !strings.Contains(out.Value, "!forget "+code) {
		t.Fatal(out)
	}
	check("!forget "+code, "remove")
	check("check "+code, "remove")
	check("!remind "+code, "pending")
	live.Store(true)
	check("check "+code, "due")
	muted.Store(true)
	check("check "+code, "remove")
	missing.Store(true)
	check("check "+code, "")
	if writes.Load() != 3 {
		t.Fatal(writes.Load())
	}
}

func TestPrivateCalendarActions(t *testing.T) {
	var snap communitySnapshot
	if err := json.Unmarshal([]byte(`{"channels":[{"name":"visible","history":true},{"name":"private","history":true,"private":true}]}`), &snap); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, id := range []string{"private", "live", "one", "two", "three", "four"} {
		e := calendarEntry{ID: id, Game: "Test", Title: id, Channel: "visible", Start: now.Add(time.Hour * time.Duration(i-1)), End: now.Add(time.Hour * 9), Remind: true}
		if i == 0 {
			e.Channel = "private"
		}
		snap.Events = append(snap.Events, e)
	}
	list := snap.schedule(false, 1, now)
	if len(list.Choices) != 4 || list.Choices["1️⃣"] != "" || list.Choices["2️⃣"] != "!remind "+snap.Events[2].token() || list.Choices["➡️"] != "!events 2" || strings.Contains(list.Menu, snap.Events[0].token()) || !strings.Contains(list.Menu, "Live now") {
		t.Fatal(list)
	}
	next := snap.schedule(false, 2, now)
	if len(next.Choices) != 1 || next.Choices["1️⃣"] != "!remind "+snap.Events[5].token() {
		t.Fatal(next)
	}
	saved := snap.schedule(true, 1, now)
	if saved.Choices["1️⃣"] != "!forget "+snap.Events[1].token() || saved.Choices["➡️"] != "!reminders 2" || !strings.Contains(saved.Menu, "cancel") {
		t.Fatal(saved)
	}
}
