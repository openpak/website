package store

import (
	"context"
	"errors"
	"testing"
)

func TestPGSuggestions(t *testing.T) {
	s := testPG(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, "truncate suggestion_tasks,suggestion_digest,discord_suggestions"); err != nil {
		t.Fatal(err)
	}
	a := Suggestion{ID: "100", Title: "Game library", Status: "New", Votes: 8}
	b := Suggestion{ID: "200", Title: "Another library", Status: "New", Votes: 3}
	for _, i := range []Suggestion{a, b} {
		if err := s.SyncIdea(ctx, "g", i); err != nil {
			t.Fatal(err)
		}
	}
	list := func(p bool) []Suggestion {
		rows, e := s.Ideas(ctx, "g", p)
		if e != nil {
			t.Fatal(e)
		}
		return rows
	}
	if len(list(true)) != 0 || list(false)[0].Weekly != 8 {
		t.Fatal("digest")
	}
	decide := func(i Suggestion, ok bool) {
		err := s.DecideIdea(ctx, "g", "staff", i)
		if ok && err != nil || !ok && !errors.Is(err, ErrStaffConflict) {
			t.Fatalf("decision %v %v", i, err)
		}
	}
	b.Status = "Duplicate"
	b.Target = a.ID
	decide(b, true)
	a.Status = "Duplicate"
	a.Target = b.ID
	decide(a, false)
	a.Target = ""
	a.Status = "promote"
	decide(a, false)
	a.Status = "Planned"
	decide(a, true)
	decide(a, false)
	a.Status = "promote"
	a.Revision = 1
	decide(a, true)
	a.Status = "New"
	a.Votes = 12
	if err := s.SyncIdea(ctx, "g", a); err != nil {
		t.Fatal(err)
	}
	rows := list(true)
	if len(rows) != 2 || rows[0].Task == 0 || rows[0].Status != "In Progress" || rows[0].Weekly != 8 || rows[0].Votes != 12 {
		t.Fatalf("%+v", rows)
	}
	a.Delivered = 2
	if err := s.SyncIdea(ctx, "g", a); err != nil || len(list(true)) != 1 {
		t.Fatal("ack", err)
	}
}
