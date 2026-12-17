package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTitleFeaturesLifecycleAndValidation(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()

	game, err := m.CreateRequest(ctx, Request{
		Kind:    "title",
		Name:    "Mario Kart 8 Deluxe",
		Console: "Switch",
		Status:  "live",
		TitleID: "0100152000022000",
	}, "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	feat, err := m.CreateRequest(ctx, Request{
		Kind:    "feature",
		Name:    "Cloud Saves",
		Console: "Switch",
		Status:  "working",
	}, "admin-1")
	if err != nil {
		t.Fatal(err)
	}

	// Normalization trims labels, drops empties, deduplicates case-insensitively, and preserves order.
	err = m.ReplaceTitleFeatures(ctx, game.ID, []TitleFeature{
		{Label: "  Online Play  ", Supported: true},
		{Label: "", Supported: true},
		{Label: "online play", Supported: false},
		{Label: "Matchmaking", Supported: true},
		{Label: "Leaderboards", Supported: false},
	}, "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	all, err := m.ListTitleFeatures(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := all[game.ID]
	if len(got) != 3 {
		t.Fatalf("got %d features, want 3: %+v", len(got), got)
	}
	if got[0].Label != "Online Play" || !got[0].Supported || got[1].Label != "Matchmaking" || !got[1].Supported || got[2].Label != "Leaderboards" || got[2].Supported {
		t.Fatalf("unexpected features: %+v", got)
	}
	done, total, pct := SummarizeFeatures(got)
	if done != 2 || total != 3 || pct != 67 {
		t.Fatalf("SummarizeFeatures = (%d, %d, %d), want (2, 3, 67)", done, total, pct)
	}

	// Unchanged write should be a no-op (no extra change entry).
	before := len(m.RequestChanges(game.ID))
	if err := m.ReplaceTitleFeatures(ctx, game.ID, []TitleFeature{
		{Label: "Online Play", Supported: true},
		{Label: "Matchmaking", Supported: true},
		{Label: "Leaderboards", Supported: false},
	}, "admin-1"); err != nil {
		t.Fatal(err)
	}
	if after := len(m.RequestChanges(game.ID)); after != before {
		t.Fatalf("unchanged replace logged change: %d -> %d", before, after)
	}

	// Validation errors and target checks.
	if err := m.ReplaceTitleFeatures(ctx, 99999, nil, "admin-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing request: got %v, want ErrNotFound", err)
	}
	if err := m.ReplaceTitleFeatures(ctx, feat.ID, []TitleFeature{{Label: "X"}}, "admin-1"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("feature kind: got %v, want ErrInvalid", err)
	}
	if err := m.ReplaceTitleFeatures(ctx, game.ID, []TitleFeature{{Label: strings.Repeat("a", 121)}}, "admin-1"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("long label: got %v, want ErrInvalid", err)
	}
	tooMany := make([]TitleFeature, 51)
	for i := range tooMany {
		tooMany[i] = TitleFeature{Label: "F" + string(rune('A'+i/26)) + string(rune('a'+i%26))}
	}
	if err := m.ReplaceTitleFeatures(ctx, game.ID, tooMany, "admin-1"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too many features: got %v, want ErrInvalid", err)
	}

	// Deleting the title cleans up stored features.
	if err := m.DeleteRequest(ctx, game.ID, "admin-1"); err != nil {
		t.Fatal(err)
	}
	all, _ = m.ListTitleFeatures(ctx)
	if len(all[game.ID]) != 0 {
		t.Fatalf("features remained after delete: %+v", all[game.ID])
	}
}
