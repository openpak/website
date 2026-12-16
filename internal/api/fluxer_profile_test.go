package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

func TestFluxerFriendHistory(t *testing.T) {
	s, fc, db := newTestAPI(t)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	ctx := t.Context()
	s.Companion = companion.New(db)
	s.Companion.History = apiHistory{}
	s.Companion.Catalogue = func(context.Context) map[string]string {
		return map[string]string{"0100E65002BB8000": "Race\n@everyone <123>"}
	}
	eligible := true
	s.Chat = &chat.Client{CommunityEligible: func(_ context.Context, id string) bool { return eligible || id != "peer" }}
	const viewer = "acct-a@x.test"
	read := func(want bool) {
		t.Helper()
		got, ok := s.FluxerProfile(ctx, viewer, "peer")
		if ok != want || (!ok && got != "") || ok && (!strings.Contains(got, "Switch · 1h 00m") || strings.ContainsAny(got, "@<>") || strings.Contains(got, "0100E65002BB8000")) {
			t.Fatal(got, ok)
		}
	}
	read(false)
	fc.friends[viewer] = []string{"peer"}
	read(false)
	enableCard(t, s)
	read(true)
	for _, m := range []string{"away", "dnd", "invisible", "online"} {
		if _, err := db.SetCommunityPresence(ctx, "peer", m, false, store.PresenceOptions{}); err != nil {
			t.Fatal(err)
		}
		read(m == "online")
	}
	db.SetCommunityPresence(ctx, "peer", "online", false, store.PresenceOptions{Audience: "nobody"})
	read(false)
	db.SetCommunityPresence(ctx, "peer", "online", false, store.PresenceOptions{Audience: "friends"})
	eligible = false
	read(false)
	eligible = true
	fc.blocks = append(fc.blocks, [2]string{"peer", viewer})
	read(false)
}

func TestFluxerVisibility(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	ctx := t.Context()
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	eligible := true
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return eligible }}
	s.Invites = fc
	const viewer = "acct-a@x.test"
	fc.friends[viewer] = []string{"peer"}
	fc.presence = map[string]core.Presence{"peer": {Namespace: "switch", TitleID: "0100E65002BB8000"}}
	read := func(want bool) {
		t.Helper()
		got, ok := s.FluxerProfile(ctx, viewer, "peer")
		if ok != want || ok && got != "Connected · Stardew Valley · Switch" {
			t.Fatal(got, ok)
		}
	}
	t.Setenv("FLUXER_LIVE_GAMES", "")
	read(false)
	t.Setenv("FLUXER_LIVE_GAMES", "1")
	read(false)
	enableCard(t, s)
	read(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"mario-kart-8-deluxe":[{"capacity":12,"players":["peer","stranger"]}]}`))
	}))
	defer server.Close()
	t.Setenv("NX_INTERNAL_KEY", "key")
	t.Setenv("COMMUNITY_LOBBY_URLS", `{"mario-kart-8-deluxe":"`+server.URL+`"}`)
	fc.presence["peer"] = core.Presence{Namespace: "switch", TitleID: "0100152000022000"}
	if got, ok := s.FluxerProfile(ctx, viewer, "peer"); !ok || got != "In lobby · Mario Kart 8 Deluxe · Switch" {
		t.Fatal(got, ok)
	}
	fc.presence["peer"] = core.Presence{Namespace: "switch", TitleID: "0100E65002BB8000"}
	send := func(cmd string) string {
		t.Helper()
		got, ok := s.FluxerVisibility(ctx, "peer", cmd)
		if !ok {
			t.Fatal(cmd)
		}
		return got
	}
	send("!visibility nobody")
	read(false)
	prompt := func() string {
		cmd := regexp.MustCompile("!visibility friends confirm [a-f0-9]{24}").FindString(send("!visibility friends"))
		if cmd == "" {
			t.Fatal("missing confirmation")
		}
		return cmd
	}
	cmd := prompt()
	s.FluxerVisibility(ctx, viewer, cmd)
	send(strings.Replace(cmd, "friends", "community", 1))
	send(cmd)
	read(false)
	cmd = prompt()
	read(false)
	send(cmd)
	read(false)
	enableCard(t, s)
	read(true)
	send("!visibility nobody")
	send(cmd)
	read(false)
	cmd = prompt()
	eligible = false
	if _, ok := s.FluxerVisibility(ctx, "peer", cmd); ok {
		t.Fatal("revoked")
	}
	eligible = true
	read(false)
}

func TestFluxerSharingMenu(t *testing.T) {
	s, _, _ := newTestAPI(t)
	ctx := t.Context()
	eligible := true
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return eligible }}
	audience := func(want string) {
		t.Helper()
		r, ok := s.FluxerVisibilityMenu(ctx, "peer", "!visibility")
		if !ok || r.Audience != want || r.Saved || r.Challenge != "" {
			t.Fatal("unexpected audience", r.Audience)
		}
	}
	preview := func(from, to string) string {
		t.Helper()
		r, ok := s.FluxerVisibilityMenu(ctx, "peer", "preview "+from+" "+to)
		if !ok || r.Saved || r.Audience != from || r.Target != to || len(r.Challenge) != 24 || strings.Contains(r.Value, r.Challenge) {
			t.Fatal("invalid review")
		}
		audience(from)
		return "apply " + from + " " + to + " " + r.Challenge
	}
	apply := func(id, cmd string, want bool) {
		t.Helper()
		r, ok := s.FluxerVisibilityMenu(ctx, id, cmd)
		if r.Saved != want || ok != eligible || r.Challenge != "" {
			t.Fatal("unexpected result", id, r.Saved, ok)
		}
	}
	audience("friends")
	old := preview("friends", "community")
	cmd := preview("friends", "nobody")
	apply("peer", old, false)
	apply("other", cmd, false)
	apply("peer", cmd, true)
	audience("nobody")
	apply("peer", cmd, false)
	cmd = preview("nobody", "community")
	eligible = false
	apply("peer", cmd, false)
	eligible = true
	audience("nobody")
	apply("peer", cmd, true)
	audience("community")
	cmd = preview("community", "friends")
	s.FluxerVisibility(ctx, "peer", "!visibility nobody")
	apply("peer", cmd, false)
	audience("nobody")
	if r, ok := s.FluxerVisibilityMenu(ctx, "peer", "preview community friends"); !ok || r.Challenge != "" {
		t.Fatal("stale audience")
	}
	cmd = preview("nobody", "friends")
	apply("peer", strings.Replace(cmd, "friends", "community", 1), false)
	apply("peer", cmd, false)
	audience("nobody")
}

func enableCard(t *testing.T, s *Server) {
	t.Helper()
	ctx := t.Context()
	r, ok := s.FluxerVisibilityMenu(ctx, "peer", "card-review friends on")
	if !ok || r.Card || r.Saved || len(r.Challenge) != 24 {
		t.Fatal("failed review")
	}
	cmd := "card-save friends on " + r.Challenge
	if x, _ := s.FluxerVisibilityMenu(ctx, "other", cmd); x.Saved {
		t.Fatal("wrong actor")
	}
	if x, _ := s.FluxerVisibilityMenu(ctx, "peer", cmd); !x.Saved || !x.Card {
		t.Fatal("not saved")
	}
	if x, _ := s.FluxerVisibilityMenu(ctx, "peer", cmd); x.Saved {
		t.Fatal("replay")
	}
}
