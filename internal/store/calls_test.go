package store

import (
	"testing"
	"time"
)

func TestPGCallHistory(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	if _, err := db.pool.Exec(ctx, "TRUNCATE private_call_history"); err != nil {
		t.Fatal(err)
	}
	rows := []CallRecord{
		{Owner: "a", Target: "b", Started: time.Now(), Outcome: "incoming", Seconds: 8},
		{Owner: "b", Target: "a", Started: time.Now(), Outcome: "outgoing", Seconds: 8},
		{Owner: "b", Target: "group", Group: true, Started: time.Now(), Outcome: "missed"},
		{Owner: "b", Target: "c", Started: time.Now().Add(-721 * time.Hour), Outcome: "declined"},
	}
	if err := db.RecordCalls(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if got, err := db.RecentCalls(ctx, "b"); err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if err := db.PurgeCalls(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.pool.QueryRow(ctx, "SELECT count(*) FROM private_call_history").Scan(&count); err != nil || count != 3 {
		t.Fatal(count, err)
	}
	if err := db.EraseAccount(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.RecentCalls(ctx, "b"); err != nil || len(got) != 1 || !got[0].Group {
		t.Fatal(got, err)
	}
	if err := db.ClearCalls(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.RecentCalls(ctx, "b"); err != nil || len(got) > 0 {
		t.Fatal(got, err)
	}
}
