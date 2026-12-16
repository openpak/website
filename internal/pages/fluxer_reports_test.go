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

func TestFluxerReportMenu(t *testing.T) {
	s, _, db := newTestServer(t)
	s.Chat = chat.New("http://unused", "test")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return id == "player" }
	ctx := t.Context()
	for i := range 10 {
		if _, err := db.CreateRequest(ctx, store.Request{Kind: "title", Console: "Switch", Status: "live", Name: fmt.Sprintf("Kart %d", i)}, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := s.FluxerReportMenu(ctx, "excluded", "!games"); ok {
		t.Fatal("unlinked player")
	}
	page, ok := s.FluxerReportMenu(ctx, "player", "!games kart")
	if !ok || len(page.Choices) != 8 || page.Next != "!games #2 kart" {
		t.Fatal(page)
	}
	more, ok := s.FluxerReportMenu(ctx, "player", page.Next)
	if !ok || len(more.Choices) != 2 || more.Next != "" {
		t.Fatal(more)
	}
	for _, item := range append(page.Choices, more.Choices...) {
		if item.Setup != "" || item.Game == "" || !strings.Contains(item.Title, "Switch") {
			t.Fatal(item)
		}
	}
	id := page.Choices[0].Game
	grid, ok := s.FluxerReportMenu(ctx, "player", "!game "+id)
	if !ok || len(grid.Choices) != 6 || grid.Choices[0].Setup != "switch" || grid.Choices[3].Setup != "harbor-linux" || grid.Choices[3].Device != "Harbor · Linux" {
		t.Fatal(grid)
	}
	counts, err := db.ListCompat(ctx)
	if err != nil || len(counts) != 0 {
		t.Fatal("browsing wrote a report")
	}
	for _, verdict := range []string{"worked", "failed"} {
		out, ok := s.FluxerReportMenu(ctx, "player", "!result "+id+" harbor-linux "+verdict)
		if !ok || !strings.Contains(out.Value, "Saved") || len(out.Choices) != 0 || !strings.Contains(out.Receipt, "Saved · Harbor · Linux") || strings.Contains(out.Receipt, "!result") {
			t.Fatal(out)
		}
	}
	grid, _ = s.FluxerReportMenu(ctx, "player", "!game "+id)
	if grid.Choices[3].Worked != 0 || grid.Choices[3].Failed != 1 || grid.Choices[0].Failed != 0 {
		t.Fatal(grid)
	}
}
