package store

import "testing"

func TestPGPresence(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	const id = "presence-user"
	if _, err := db.SetCommunityPresence(ctx, id, "online", true); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := db.CommunityStatuses(ctx, []string{id})
		if err != nil || got[id] != want {
			t.Fatal(want, got, err)
		}
	}
	check("away")
	db.pool.Exec(ctx, "UPDATE community_presence SET expires=now()-interval '1 minute' WHERE account_id=$1", id)
	check("")
	if _, err := db.SetCommunityPresence(ctx, id, "invisible", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetCommunityPresence(ctx, id, "", true); err != nil {
		t.Fatal(err)
	}
	db.pool.Exec(ctx, "UPDATE community_presence SET expires=now()-interval '1 minute' WHERE account_id=$1", id)
	check("invisible")
	if err := db.EraseAccount(ctx, id); err != nil {
		t.Fatal(err)
	}
	check("")
}
