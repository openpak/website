package store

import (
	"context"
	"os"
	"testing"
)

func TestGuideOutcomes(t *testing.T) {
	dsn := os.Getenv("WEBSITE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires scratch PG")
	}
	ctx := context.Background()
	db, err := New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var id int64
	err = db.pool.QueryRow(ctx, `insert into tickets(account_id,subject,category,created_at) values ('guide-test','Help','switch',now()-interval '10 days') returning id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	defer db.pool.Exec(ctx, "delete from tickets where id=$1", id)
	_, err = db.pool.Exec(ctx, `insert into ticket_messages(ticket_id,author_id,staff,body,created_at) values ($1,'pakka:auto',true,'/videos/en/test-guide.mp4',now()-interval '9 days'),($1,'guide-test',false,'stuck',now()-interval '8 days')`, id)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.GuideOutcomes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Guide == "test-guide" && row.Answers == 1 && row.Reopens == 1 && row.Repeat == 0 {
			return
		}
	}
	t.Fatal(rows)
}
