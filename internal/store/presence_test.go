package store

import (
	"context"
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
	if err := db.SetCommunityAudience(ctx, id, "friends"); err != nil {
		t.Fatal(err)
	}
	if st, err := db.CommunityStatuses(ctx, []string{id}); err != nil || st[id].Audience != "friends" || st[id].Status() != "" {
		t.Fatalf("SetCommunityAudience friends on offline account: %+v %v", st, err)
	}
	if err := db.EraseAccount(ctx, id); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestPresenceAudienceAndIdleRules(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()

	// Unset account defaults EffectiveAudience to community and allows CanShowGame.
	statuses, err := m.CommunityStatuses(ctx, []string{"unset-user"})
	if err != nil {
		t.Fatal(err)
	}
	if got := statuses["unset-user"].EffectiveAudience(); got != "community" {
		t.Fatalf("unset EffectiveAudience = %q, want community", got)
	}
	if !statuses["unset-user"].CanShowGame() {
		t.Fatal("unset CanShowGame = false, want true")
	}

	// Default SetCommunityPresence sets Audience = community and permits idle/away/dnd.
	p, err := m.SetCommunityPresence(ctx, "acct-1", "online", true, PresenceOptions{Role: "member"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Audience != "community" || p.EffectiveAudience() != "community" || !p.CanShowGame() {
		t.Fatalf("default idle presence = %+v, want community + CanShowGame", p)
	}
	for _, mode := range []string{"away", "dnd"} {
		p, err = m.SetCommunityPresence(ctx, "acct-1", mode, false, PresenceOptions{Role: "member"})
		if err != nil {
			t.Fatal(err)
		}
		if !p.CanShowGame() {
			t.Fatalf("mode=%s CanShowGame = false, want true", mode)
		}
	}

	// Invisible and nobody suppress CanShowGame.
	p, err = m.SetCommunityPresence(ctx, "acct-1", "invisible", false, PresenceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if p.CanShowGame() {
		t.Fatal("invisible CanShowGame = true, want false")
	}
	if err := m.SetCommunityAudience(ctx, "acct-console", "nobody"); err != nil {
		t.Fatal(err)
	}
	st2, err := m.CommunityStatuses(ctx, []string{"acct-console"})
	if err != nil {
		t.Fatal(err)
	}
	got := st2["acct-console"]
	if got.EffectiveAudience() != "nobody" || got.CanShowGame() || got.Status() != "" {
		t.Fatalf("console-only SetCommunityAudience(nobody) = %+v (Status=%q)", got, got.Status())
	}
	if err := m.SetCommunityAudience(ctx, "acct-console", "friends"); err != nil {
		t.Fatal(err)
	}
	st3, _ := m.CommunityStatuses(ctx, []string{"acct-console"})
	if st3["acct-console"].EffectiveAudience() != "friends" || !st3["acct-console"].CanShowGame() {
		t.Fatalf("updated friends audience = %+v", st3["acct-console"])
	}
}
