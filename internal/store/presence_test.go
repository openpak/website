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
