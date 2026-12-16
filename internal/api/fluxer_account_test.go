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
	"github.com/openpak/website/internal/store"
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
	for _, bad := range []string{"!account claim token", "!account play 1 owner", "!account play 00", "!account trophies -1", "!account rewards", "!account trophies 65536"} {
		if _, ok := s.FluxerAccountMenu(ctx, "owner", bad); ok {
			t.Fatal(bad)
		}
	}
	menu, ok := s.FluxerAccountMenu(ctx, "owner", "!account trophies 2")
	if !ok || menu.Section != "trophies" || menu.Page != 2 || menu.Pages != 2 || strings.Contains(menu.Value, "!account") || strings.Contains(menu.Value, "PRIVATE") {
		t.Fatal(menu)
	}
	play, ok := s.FluxerAccountMenu(ctx, "owner", "!account play")
	if !ok || play.Section != "play" || play.Page != 1 || len(play.Games) > 0 || strings.Contains(play.Value, "PRIVATE") {
		t.Fatal(play)
	}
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

func TestHistoryGames(t *testing.T) {
	titles := []store.Request{
		{ID: 1, Kind: "title", Console: "Switch", Status: "live", Name: "Kart", TitleID: "AB", TitleIDs: []string{"AB", "cd", "ef"}},
		{ID: 2, Kind: "title", Console: "Wii U", Status: "beta", Name: "Kart", TitleID: "AB"},
		{ID: 3, Kind: "title", Console: "Switch", Status: "live", Name: "Kart 2", TitleID: "EF"},
		{ID: 5, Kind: "title", Console: "PlayStation 3", Status: "live", Name: "Trial", TitleID: "NPWR00001_00"},
		{ID: 4, Kind: "title", Console: "Switch", Status: "planned", Name: "Kart 3", TitleID: "XY"},
	}
	games := historyGames(titles)
	if games[historyKey{"np", "NPWR00001_00"}] != "5" {
		t.Fatal(games)
	}
	if games[historyKey{"switch", "AB"}] != "1" || games[historyKey{"switch", "CD"}] != "1" || games[historyKey{"wiiu", "AB"}] != "2" || games[historyKey{"switch", "EF"}] != "" || games[historyKey{"switch", "XY"}] != "" {
		t.Fatal(games)
	}
}
