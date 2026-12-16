package api

import (
	"context"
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
		if ok != want || ok && got != "Playing now · Stardew Valley · Switch" {
			t.Fatal(got, ok)
		}
	}
	t.Setenv("FLUXER_LIVE_GAMES", "")
	read(false)
	t.Setenv("FLUXER_LIVE_GAMES", "1")
	read(true)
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
