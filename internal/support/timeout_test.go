package support

import (
	"context"
	"os"
	"testing"

	"github.com/openpak/website/internal/store"
)

func TestWaitingClosure(t *testing.T) {
	dsn := os.Getenv("WEBSITE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires scratch Postgres")
	}
	ctx := context.Background()
	db, err := store.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := &Service{DB: db}
	var due int64
	for _, kind := range []string{"due", "recent", "player", "staff", "discord", "takedown", "closed"} {
		var id int64
		err = db.Pool().QueryRow(ctx, `INSERT INTO tickets(account_id,subject,category,status,discord_user_id)
 VALUES ('player','Help',CASE WHEN $1='takedown' THEN 'takedown' ELSE 'other' END,
 CASE WHEN $1='staff' THEN 'open' WHEN $1='closed' THEN 'closed' ELSE 'waiting' END,
 CASE WHEN $1='discord' THEN 'discord' ELSE '' END) RETURNING id`, kind).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Pool().Exec(ctx, "DELETE FROM tickets WHERE id=$1", id)
		if kind == "due" {
			due = id
		}
		_, err = db.Pool().Exec(ctx, `INSERT INTO ticket_messages(ticket_id,author_id,staff,internal,body,created_at)
 VALUES ($1,'agent',true,false,'question',now()-interval '48 hours'),
 ($1,'other',$2<>'player',$2 NOT IN ('player','recent'),'follow up',now())`, id, kind)
		if err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		ids []int64
		err error
	}
	done := make(chan result, 2)
	for range 2 {
		go func() { ids, e := db.CloseWaitingTickets(ctx, waitingClosure); done <- result{ids, e} }()
	}
	a, b := <-done, <-done
	ids := append(a.ids, b.ids...)
	if a.err != nil || b.err != nil || len(ids) != 1 || ids[0] != due {
		t.Fatalf("closures %v errors %v %v", ids, a.err, b.err)
	}
	ticket, msgs, err := svc.Own(ctx, due, "player")
	if err != nil || ticket.Status != "closed" || len(msgs) != 2 || msgs[1].AuthorID != "pakka:timeout" || msgs[1].Body != waitingClosure || !msgs[1].Staff {
		t.Fatal(ticket, msgs, err)
	}
	if _, err = svc.Reply(ctx, due, "player", "still need help", nil); err != nil {
		t.Fatal(err)
	}
	if ids, err = db.CloseWaitingTickets(ctx, waitingClosure); err != nil || len(ids) > 0 {
		t.Fatal(ids, err)
	}
	ticket, err = db.GetTicket(ctx, due)
	if err != nil || ticket.Status != "open" {
		t.Fatal(ticket, err)
	}
}
