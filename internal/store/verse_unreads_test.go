package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestMemoryVerseUnreadsLifecycle(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()

	if err := m.RecordVersePost(ctx, "100", "author-1", "post-1"); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordVersePost(ctx, "100", "author-2", "post-2"); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordVersePost(ctx, "200", "author-1", "post-3"); err != nil {
		t.Fatal(err)
	}

	// Author 1 does not see their own post-1 or post-3 as unread, only post-2 in 100.
	rows1, err := m.VerseUnreadByAuthor(ctx, "author-1", []string{"100", "200"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows1) != 1 || rows1[0] != (VerseAuthorCount{CommunityID: "100", AuthorID: "author-2", Count: 1}) {
		t.Fatalf("author-1 unread = %+v", rows1)
	}

	// Viewer sees unreads grouped per (community, author).
	rowsV, err := m.VerseUnreadByAuthor(ctx, "viewer-1", []string{"100", "200"})
	if err != nil {
		t.Fatal(err)
	}
	wantV := []VerseAuthorCount{
		{CommunityID: "100", AuthorID: "author-1", Count: 1},
		{CommunityID: "100", AuthorID: "author-2", Count: 1},
		{CommunityID: "200", AuthorID: "author-1", Count: 1},
	}
	for _, w := range wantV {
		if !slices.Contains(rowsV, w) {
			t.Fatalf("viewer-1 missing %+v in %+v", w, rowsV)
		}
	}

	// Delete post-2 clears author-2's event.
	if err := m.DeleteVersePost(ctx, "post-2"); err != nil {
		t.Fatal(err)
	}
	rowsAfterDel, _ := m.VerseUnreadByAuthor(ctx, "viewer-1", []string{"100", "200"})
	if len(rowsAfterDel) != 2 {
		t.Fatalf("after DeleteVersePost = %+v", rowsAfterDel)
	}

	// MarkVerseRead clears 100 only.
	if err := m.MarkVerseRead(ctx, "viewer-1", "100"); err != nil {
		t.Fatal(err)
	}
	rowsAfterOne, _ := m.VerseUnreadByAuthor(ctx, "viewer-1", []string{"100", "200"})
	if len(rowsAfterOne) != 1 || rowsAfterOne[0].CommunityID != "200" {
		t.Fatalf("after MarkVerseRead(100) = %+v", rowsAfterOne)
	}

	// MarkAllVerseRead clears remaining communities.
	if err := m.MarkAllVerseRead(ctx, "viewer-1"); err != nil {
		t.Fatal(err)
	}
	rowsAfterAll, _ := m.VerseUnreadByAuthor(ctx, "viewer-1", []string{"100", "200"})
	if len(rowsAfterAll) != 0 {
		t.Fatalf("after MarkAllVerseRead = %+v", rowsAfterAll)
	}

	// RecordVersePostAt is idempotent and respects the timestamp backfill guard.
	if err := m.MarkVerseRead(ctx, "viewer-2", "300"); err != nil {
		t.Fatal(err)
	}
	oldAt := time.Now().UTC().Add(-10 * time.Minute)
	newAt := time.Now().UTC().Add(10 * time.Second)
	ok1, err := m.RecordVersePostAt(ctx, "300", "pakka", "old-backfill", oldAt)
	if err != nil || !ok1 {
		t.Fatalf("RecordVersePostAt(old) = (%v, %v), want (true, nil)", ok1, err)
	}
	okDup, err := m.RecordVersePostAt(ctx, "300", "pakka", "old-backfill", oldAt)
	if err != nil || okDup {
		t.Fatalf("RecordVersePostAt(dup) = (%v, %v), want (false, nil)", okDup, err)
	}
	if rows, _ := m.VerseUnreadByAuthor(ctx, "viewer-2", []string{"300"}); len(rows) != 0 {
		t.Fatalf("backfilled old post should not appear unread after MarkVerseRead: %+v", rows)
	}
	if okNew, err := m.RecordVersePostAt(ctx, "300", "pakka", "new-post", newAt); err != nil || !okNew {
		t.Fatalf("RecordVersePostAt(new) = (%v, %v), want (true, nil)", okNew, err)
	}
	rowsNew, _ := m.VerseUnreadByAuthor(ctx, "viewer-2", []string{"300"})
	if len(rowsNew) != 1 || rowsNew[0] != (VerseAuthorCount{CommunityID: "300", AuthorID: "pakka", Count: 1}) {
		t.Fatalf("newer post unread = %+v, want pakka count=1", rowsNew)
	}
}

func TestPGVerseUnreadsLifecycle(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	const c1, c2 = "comm-unread-1", "comm-unread-2"
	const a1, a2, v1 = "vu-a1", "vu-a2", "vu-viewer"
	defer func() {
		_, _ = db.pool.Exec(context.Background(), `DELETE FROM community_verse_events WHERE community_id IN ($1,$2)`, c1, c2)
		_, _ = db.pool.Exec(context.Background(), `DELETE FROM community_verse_reads WHERE account_id IN ($1,$2,$3)`, a1, a2, v1)
	}()

	if err := db.RecordVersePost(ctx, c1, a1, "pg-p1"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordVersePost(ctx, c1, a2, "pg-p2"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordVersePost(ctx, c2, a1, "pg-p3"); err != nil {
		t.Fatal(err)
	}
	got, err := db.VerseUnreadByAuthor(ctx, v1, []string{c1, c2})
	if err != nil || len(got) != 3 {
		t.Fatalf("PG VerseUnreadByAuthor = %+v, %v", got, err)
	}
	if err := db.DeleteVersePost(ctx, "pg-p2"); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkVerseRead(ctx, v1, c1); err != nil {
		t.Fatal(err)
	}
	got2, err := db.VerseUnreadByAuthor(ctx, v1, []string{c1, c2})
	if err != nil || len(got2) != 1 || got2[0].CommunityID != c2 {
		t.Fatalf("PG after MarkVerseRead = %+v, %v", got2, err)
	}
	if err := db.MarkAllVerseRead(ctx, v1); err != nil {
		t.Fatal(err)
	}
	got3, err := db.VerseUnreadByAuthor(ctx, v1, []string{c1, c2})
	if err != nil || len(got3) != 0 {
		t.Fatalf("PG after MarkAllVerseRead = %+v, %v", got3, err)
	}
}
