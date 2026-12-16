package pages

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
)

func TestFluxerGameReport(t *testing.T) {
	s, _, db := newTestServer(t)
	s.Chat = chat.New("http://unused", "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return id == "player" }
	ctx := t.Context()
	g, err := db.CreateRequest(ctx, store.Request{Kind: "title", Console: "Switch", Status: "live", Name: "Winter Kart"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	game := fmt.Sprint(g.ID)
	test := func(cmd, needle string) {
		t.Helper()
		v, ok := s.FluxerGameReport(ctx, "player", cmd)
		if !ok || !strings.Contains(v, needle) || strings.Contains(v, "@") {
			t.Fatal(cmd, v)
		}
	}
	if _, ok := s.FluxerGameReport(ctx, "excluded", "!games"); ok {
		t.Fatal("policy")
	}
	test("!games kart switch", "!game "+game)
	test("!games unknown", "No games")
	test("!game "+game, "harbor-linux")
	vote := "!result " + game + " "
	test(vote+"ps3 worked", "No change")
	test(vote+"switch failed extra", "Search with")
	test(vote+"switch worked", "👍 1")
	test(vote+"switch worked", "👍 1")
	test(vote+"switch failed", "👍 0  ·  👎 1")
	test(vote+"harbor-linux worked", "👍 1")
	counts, err := db.ListCompat(ctx)
	if err != nil || len(counts) != 2 {
		t.Fatal(counts, err)
	}
	if err = db.ReportCompat(ctx, g.ID, "player", "Switch", "hardware", true); err != nil {
		t.Fatal(err)
	}
	test("!game "+game, "`switch`  ·  👍 1  ·  👎 0")
}
