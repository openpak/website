package support

// Cross-account ticket isolation: B can neither read nor append to A's
// ticket, and the refusal is indistinguishable from "no such ticket".

import (
	"context"
	"os"
	"testing"

	"github.com/openpak/website/internal/store"
)

func TestTicketCrossAccountIsolation(t *testing.T) {
	dsn := os.Getenv("WEBSITE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("WEBSITE_TEST_DATABASE_URL not set; Postgres tests skipped")
	}
	db, err := store.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	svc := &Service{DB: db}
	ctx := context.Background()

	opened, err := svc.Open(ctx, store.Ticket{AccountID: "acct-a", Subject: "help", Category: "other"}, "mine", nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, _, err := svc.Own(ctx, opened.ID, "acct-a"); err != nil {
		t.Fatalf("owner cannot read own ticket: %v", err)
	}
	if _, _, err := svc.Own(ctx, opened.ID, "acct-b"); err == nil {
		t.Fatal("another account read the ticket")
	}
	if _, err := svc.Reply(ctx, opened.ID, "acct-b", "hijack", nil); err == nil {
		t.Fatal("another account appended to the ticket")
	}
	if _, err := svc.Reply(ctx, opened.ID, "acct-a", "thanks", nil); err != nil {
		t.Fatalf("owner cannot reply: %v", err)
	}
	if _, _, err := svc.Own(ctx, -opened.ID, "acct-a"); err == nil {
		t.Fatal("missing ticket did not fail")
	}
}

func TestResolveOpeningConcurrent(t *testing.T) {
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
	ticket, err := svc.Open(ctx, store.Ticket{AccountID: "player", Subject: "Update", Category: "switch"}, "How do I update?", nil)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := db.TicketMessages(ctx, ticket.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() { _, e := svc.ResolveOpening(ctx, ticket.ID, msgs[0].ID, "See the guide."); done <- e }()
	}
	a, b := <-done, <-done
	if (a == nil) == (b == nil) {
		t.Fatalf("expected one successful close: %v %v", a, b)
	}
	if _, err := svc.Reply(ctx, ticket.ID, "player", "still stuck", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveOpening(ctx, ticket.ID, msgs[0].ID, "duplicate"); err == nil {
		t.Fatal("closed followup")
	}
	got, err := db.GetTicket(ctx, ticket.ID)
	if err != nil || got.Status != "open" || got.Messages != 3 {
		t.Fatal(got, err)
	}
}
