package api

import (
	"context"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/store"
)

type rankedFixture struct{ revoke func() }

func (rankedFixture) Boards(context.Context) ([]companion.Board, error) {
	return []companion.Board{{ID: "lap", Label: "Time trial"}, {ID: "new", Label: "New", NoScores: true}}, nil
}
func (f rankedFixture) Ranking(_ context.Context, b string, q companion.RankQuery) (companion.Ranking, error) {
	if b != "lap" || q.AccountID != "owner" || q.Limit != 8 {
		return companion.Ranking{}, companion.ErrNotFound
	}
	f.revoke()
	me := companion.Entry{Rank: 9, Me: true, Display: "1:23.456", Name: "PRIVATE", AccountID: "PRIVATE"}
	if q.Offset == 8 {
		return companion.Ranking{Entries: []companion.Entry{me}, Total: 9, Offset: 8}, nil
	}
	return companion.Ranking{Entries: []companion.Entry{{Name: "PRIVATE", AccountID: "PRIVATE", Value: 9}}, Around: []companion.Entry{me}, Total: 9}, nil
}

func TestFluxerRankings(t *testing.T) {
	s, _, db := newTestAPI(t)
	ctx := t.Context()
	eligible, revoke := true, false
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return eligible }}
	if err := db.SeedRequests(ctx, []store.Request{{Kind: "title", Name: "Mario Kart Wii", Console: "Wii", Status: "beta"}}); err != nil {
		t.Fatal(err)
	}
	s.Companion = companion.New(db)
	s.Companion.Register(companion.Source{Names: []string{"Mario Kart Wii"}, Rankings: rankedFixture{func() { eligible = !revoke }}})
	const prefix = "!account rankings "
	game, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1")
	if !ok || !strings.Contains(game.Value, "Wii · Mario Kart Wii") || len(game.RankChoices) != 1 {
		t.Fatal(game)
	}
	g := game.RankChoices[0]
	for query, want := range map[string]int{"kart Wii": 1, "Xbox": 0, "wii MARIO": 1} {
		r, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1 find "+query)
		if !ok || len(r.RankChoices) != want {
			t.Fatal(query, r)
		}
	}
	boards, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1 "+g)
	if !ok || len(boards.RankChoices) != 2 || !strings.Contains(boards.Value, "New` · No scores") {
		t.Fatal(boards)
	}
	path := " " + g + " " + boards.RankChoices[0]
	for p, want := range map[string]string{"1": "Your rank · #9", "2": "·  You"} {
		res, ok := s.FluxerAccountMenu(ctx, "owner", prefix+p+path)
		if !ok || res.Pages != 2 || strings.Contains(res.Value, "PRIVATE") || !strings.Contains(res.Value, want) || !strings.Contains(res.Value, "1:23.456") {
			t.Fatal(res)
		}
	}
	for _, args := range []string{"0", "-1", "01", "65536", "2", "1 bogus", "1 " + g + " nope", "1" + path + " extra", "3" + path} {
		if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+args); ok {
			t.Fatal(args)
		}
	}
	revoke = true
	if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1"+path); ok {
		t.Fatal("sent after revocation")
	}
	if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1"); ok {
		t.Fatal("unapproved access")
	}
}
