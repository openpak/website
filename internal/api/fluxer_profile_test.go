package api

import (
	"context"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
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
