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
func TestMemoryMentionTargets(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	if err := m.AddMentions(ctx, []Mention{
		{Owner: "u1", Author: "staff", Source: "channel", Channel: "staff", Root: "10", Post: "channel:10", Target: "@everyone"},
		{Owner: "u2", Author: "pakka", Source: "announcement", Channel: "updates", Root: "cup", Post: "announcement:cup:1", Target: "@mk8d"},
		{Owner: "u1", Author: "writer", Source: "dm", Root: "5", Post: "dm:5"},
	}); err != nil {
		t.Fatal(err)
	}
	pubU1, err := m.Mentions(ctx, "u1", 0, false, false)
	if err != nil || len(pubU1) != 1 || pubU1[0].Source != "channel" || pubU1[0].Target != "@everyone" {
		t.Fatalf("public u1 mentions: %+v %v", pubU1, err)
	}
	allU1, err := m.Mentions(ctx, "u1", 0, false, true)
	if err != nil || len(allU1) != 2 {
		t.Fatalf("private+public u1 mentions: %+v %v", allU1, err)
	}
	pubU2, err := m.Mentions(ctx, "u2", 0, false, false)
	if err != nil || len(pubU2) != 1 || pubU2[0].Source != "announcement" || pubU2[0].Target != "@mk8d" {
		t.Fatalf("public u2 mentions: %+v %v", pubU2, err)
	}
	if _, err := m.SetCommunityChannelPrefs(ctx, "u1", []int64{4}, []string{"switch"}); err != nil {
		t.Fatal(err)
	}
	accts, err := m.AllChannelPrefAccounts(ctx)
	if err != nil || len(accts) != 1 || accts[0] != "u1" {
		t.Fatalf("AllChannelPrefAccounts: %+v %v", accts, err)
	}
	if err := m.MarkVerseRead(ctx, "u1", "comm-en"); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordVersePost(ctx, "comm-en", "u2", "post-1"); err != nil {
		t.Fatal(err)
	}
	parts, err := m.VerseCommunityParticipants(ctx, "comm-en")
	if err != nil || len(parts) != 2 || parts[0] != "u1" || parts[1] != "u2" {
		t.Fatalf("VerseCommunityParticipants: %+v %v", parts, err)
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
