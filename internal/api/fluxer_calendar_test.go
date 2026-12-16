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
