package store

import (
	"strconv"
	"testing"
)

func TestPGMentions(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	if _, err := db.pool.Exec(ctx, "TRUNCATE verse_mentions"); err != nil {
		t.Fatal(err)
	}
	for i := range 13 {
		for _, id := range []string{"a", "b", "a"} {
			if err := db.AddMention(ctx, Mention{Owner: id, Post: strconv.Itoa(i), Author: "writer", Channel: "english", Community: "123", Root: "1"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.ReadMentions(ctx, "a", []string{"12"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		rows, err := db.Mentions(ctx, id, 0, true, false)
		if err != nil || len(rows) != 11 || rows[0].Post != map[string]string{"a": "11", "b": "12"}[id] {
			t.Fatal(rows, err)
		}
		rows, err = db.Mentions(ctx, id, 10, false, false)
		if err != nil || len(rows) != 3 || rows[0].Post != "2" {
			t.Fatal(rows, err)
		}
	}
	if _, err := db.pool.Exec(ctx, "UPDATE verse_mentions SET created=now()-interval '31 days' WHERE post='0'"); err != nil {
		t.Fatal(err)
	}
	if err := db.PurgeMentions(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.EraseAccount(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.pool.QueryRow(ctx, "SELECT count(*) FROM verse_mentions").Scan(&count); err != nil || count != 12 {
		t.Fatal(count, err)
	}
	if err := db.EraseAccount(ctx, "writer"); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.Mentions(ctx, "b", 0, false, false); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
func TestPGPrivateMentions(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	for _, src := range []string{"dm", "group"} {
		if err := db.AddMention(ctx, Mention{Owner: "p", Author: "writer", Post: src + ":9", Root: "9", Source: src}); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := db.Mentions(ctx, "p", 0, false, false); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if rows, err := db.Mentions(ctx, "p", 0, false, true); err != nil || len(rows) != 2 || rows[0].Source != "group" {
		t.Fatal(rows, err)
	}
	if err := db.EraseAccount(ctx, "writer"); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.Mentions(ctx, "p", 0, false, true); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
