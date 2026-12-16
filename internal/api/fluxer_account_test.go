package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/core"
)

type hubSource struct{}

func (hubSource) PlayHistory(_ context.Context, id, network string, _ int) ([]core.PlayEntry, error) {
	if id != "owner" {
		return nil, errors.New("private account")
	}
	if network != "switch" {
		return nil, nil
	}
	return []core.PlayEntry{{Namespace: network, TitleID: "PRIVATE", Total: 85 * time.Minute, Sessions: 2}, {Namespace: network, TitleID: "UNKNOWN"}}, nil
}
func (hubSource) Trophies(_ context.Context, id string) ([]companion.TrophyGame, error) {
	if id != "owner" {
		return nil, nil
	}
	games := make([]companion.TrophyGame, 9)
	for i := range games {
		games[i] = companion.TrophyGame{CommunicationID: "NPWR00002_00", Trophies: []companion.Trophy{{Grade: "G"}}}
	}
	games[8].CommunicationID = "PRIVATE"
	return games, nil
}
func TestFluxerAccount(t *testing.T) {
	s, _, db := newTestAPI(t)
	ctx := t.Context()
	eligible := true
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return eligible }}
	s.Companion = companion.New(db)
	s.Companion.History = hubSource{}
	s.Companion.TrophySource = hubSource{}
	s.Companion.PSN = func(context.Context, string) string { return "PRIVATE" }
	s.Companion.Catalogue = func(context.Context) map[string]string { return map[string]string{"PRIVATE": "Trial @Kart *one*"} }
	check := func(command string, want ...string) {
		t.Helper()
		got, ok := s.FluxerAccount(ctx, "owner", command)
		if !ok || strings.Contains(got, "PRIVATE") || strings.Contains(got, "UNKNOWN") || strings.Contains(got, "@") || len(got) > 2000 {
			t.Fatal(got)
		}
		for _, part := range want {
			if !strings.Contains(got, part) {
				t.Fatal(command, got, part)
			}
		}
	}
	check("!account", "friends", "!visibility")
	check("!account play", "Trial Kart one", "1h 25m", "Unknown game", "2 sessions")
	check("!account trophies", "9 earned", "810 points", "Next", "NPWR00002_00")
	check("!account trophies 2", "Page 2 of 2", "Previous", "PS3 game")
	check("!account trophies 3", "No such page")
	for _, bad := range []string{"!account play 0", "!account play 65536", "!account play -1", "!account trophies other", "!account play 1 owner"} {
		check(bad, "My OpenPak account")
	}
	if got, _ := s.FluxerAccount(ctx, "other", "!account play"); !strings.Contains(got, "unavailable") {
		t.Fatal(got)
	}
	s.Companion.PSN = func(context.Context, string) string { eligible = false; return "PRIVATE" }
	if got, ok := s.FluxerAccount(ctx, "owner", "!account trophies"); ok || got != "" {
		t.Fatal(got)
	}
	if got, ok := s.FluxerAccount(ctx, "owner", "!account"); ok || got != "" {
		t.Fatal(got)
	}
}
