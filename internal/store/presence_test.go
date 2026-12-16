package store

import (
	"slices"
	"testing"
)

func TestPGPresence(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	const id = "presence-user"
	if _, err := db.SetCommunityPresence(ctx, id, "online", true, PresenceOptions{Role: "admin", Audience: "nobody"}); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := db.CommunityStatuses(ctx, []string{id})
		if err != nil || got[id].Status() != want {
			t.Fatal(want, got, err)
		}
	}
	check("away")
	ids, err := db.ActiveCommunity(ctx)
	if err != nil || !slices.Contains(ids, id) {
		t.Fatal(ids, err)
	}
	p, err := db.SetCommunityPresence(ctx, id, "", false, PresenceOptions{Role: "member"})
	if err != nil || p.CanShowGame() || p.Role != "member" || p.Audience != "nobody" {
		t.Fatal(p, err)
	}
	db.pool.Exec(ctx, "UPDATE community_presence SET expires=now()-interval '1 minute' WHERE account_id=$1", id)
	check("")
	if _, err := db.SetCommunityPresence(ctx, id, "invisible", false, PresenceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetCommunityPresence(ctx, id, "", true, PresenceOptions{}); err != nil {
		t.Fatal(err)
	}
	db.pool.Exec(ctx, "UPDATE community_presence SET expires=now()-interval '1 minute' WHERE account_id=$1", id)
	check("invisible")
	if err := db.EraseAccount(ctx, id); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestPGPresenceAudience(t *testing.T) { checkAudience(t, testPG(t)) }
func TestMemoryAudience(t *testing.T)     { checkAudience(t, NewMemory()) }
func checkAudience(t *testing.T, db Store) {
	ctx := t.Context()
	const id = "audience-user"
	change := func(from, to string, want bool) {
		t.Helper()
		if ok, err := db.ChangeGameAudience(ctx, id, from, to); err != nil || ok != want {
			t.Fatal(from, to, ok, err)
		}
	}
	read := func() CommunityPresence {
		p, err := db.CommunityStatuses(ctx, []string{id})
		if err != nil {
			t.Fatal(err)
		}
		return p[id]
	}
	change("nobody", "community", false)
	change("friends", "bogus", false)
	change("friends", "nobody", true)
	change("friends", "community", false)
	if p := read(); p.Status() != "" || p.Audience != "nobody" {
		t.Fatal(p)
	}
	if _, err := db.SetCommunityPresence(ctx, id, "dnd", true, PresenceOptions{Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	before := read()
	if before.Audience != "nobody" {
		t.Fatal(before)
	}
	change("nobody", "friends", true)
	before.Audience = "friends"
	if after := read(); after != before {
		t.Fatal(before, after)
	}
}

func TestPGPresenceCard(t *testing.T) { checkCard(t, testPG(t)) }
func TestMemoryCard(t *testing.T)     { checkCard(t, NewMemory()) }
func checkCard(t *testing.T, db Store) {
	ctx := t.Context()
	const id = "card-user"
	t.Cleanup(func() { db.EraseAccount(ctx, id) })
	change := func(a string, on, want bool) {
		t.Helper()
		if ok, err := db.ChangeFluxerCard(ctx, id, a, on); err != nil || ok != want {
			t.Fatal(a, on, ok, err)
		}
	}
	read := func() CommunityPresence {
		rows, err := db.CommunityStatuses(ctx, []string{id})
		if err != nil {
			t.Fatal(err)
		}
		return rows[id]
	}
	change("community", true, false)
	change("friends", true, true)
	change("friends", true, false)
	if p := read(); !p.FluxerCard || p.Status() != "" {
		t.Fatal(p)
	}
	if p, err := db.SetCommunityPresence(ctx, id, "dnd", true, PresenceOptions{Role: "admin"}); err != nil || !p.FluxerCard || p.CanShowGame() {
		t.Fatal(p, err)
	}
	before := read()
	change("friends", false, true)
	after := read()
	before.FluxerCard = false
	if before != after {
		t.Fatal(before, after)
	}
	change("friends", true, true)
	if ok, err := db.ChangeGameAudience(ctx, id, "friends", "nobody"); err != nil || !ok || read().FluxerCard {
		t.Fatal(err)
	}
	change("nobody", true, false)
	if ok, err := db.ChangeGameAudience(ctx, id, "nobody", "community"); err != nil || !ok || read().FluxerCard {
		t.Fatal(err)
	}
	change("community", true, true)
	if _, err := db.SetCommunityPresence(ctx, id, "online", false, PresenceOptions{Audience: "nobody"}); err != nil || read().FluxerCard {
		t.Fatal(err)
	}
}
