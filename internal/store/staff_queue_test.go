package store

import (
	"context"
	"errors"
	"testing"
)

func TestStaffQueueTransitions(t *testing.T) {
	a := Assignment{ID: 1, Status: "assigned", Assignee: "first"}
	for _, action := range []string{"release", "assign", "close", "escalate", "invalid"} {
		if _, err := nextAssignment(a, action, "second", false); !errors.Is(err, ErrStaffConflict) {
			t.Fatalf("allowed %s", action)
		}
	}
	closed, err := nextAssignment(a, "close", "first", false)
	if err != nil || closed.Status != "closed" {
		t.Fatal(closed, err)
	}
	if _, err := nextAssignment(closed, "assign", "first", true); err == nil {
		t.Fatal("assigned closed case")
	}
	if open, err := nextAssignment(closed, "reopen", "first", false); err != nil || open.Status != "open" || open.Assignee != "" {
		t.Fatal(open, err)
	}
}

func TestPGStaffQueue(t *testing.T) {
	s := testPG(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, "TRUNCATE discord_reports, staff_acknowledgements"); err != nil {
		t.Fatal(err)
	}
	r := DiscordReport{GuildID: "10000", ChannelID: "20000", ReporterID: "30000", MessageID: "40000", Reason: "abuse", SubjectID: "50000"}
	id, err := s.SubmitDiscordReport(ctx, r, "first")
	if err != nil {
		t.Fatal(err)
	}
	if status, err := s.DiscordReportStatus(ctx, r.GuildID, r.ReporterID, id); err != nil || status != "received" {
		t.Fatal(status, err)
	}
	for _, attempt := range [][2]string{{"99999", r.ReporterID}, {r.GuildID, "99999"}} {
		if _, err := s.DiscordReportStatus(ctx, attempt[0], attempt[1], id); !errors.Is(err, ErrNotFound) {
			t.Fatal("foreign report status", err)
		}
	}
	again, err := s.SubmitDiscordReport(ctx, r, "first")
	if err != nil || again != id {
		t.Fatal(again, err)
	}
	detail, err := s.DiscordReportByID(ctx, r.GuildID, id)
	if err != nil || detail.SubjectID != r.SubjectID {
		t.Fatal(detail, err)
	}
	if _, err = s.DiscordReportByID(ctx, "99999", id); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	r.SubjectID = "66666"
	if _, err = s.SubmitDiscordReport(ctx, r, "first"); !errors.Is(err, ErrStaffConflict) {
		t.Fatal(err)
	}
	r.SubjectID = detail.SubjectID
	r.Reason = "different"
	if _, err = s.SubmitDiscordReport(ctx, r, "first"); !errors.Is(err, ErrStaffConflict) {
		t.Fatal(err)
	}
	if _, err = s.UpdateStaffCase(ctx, "99999", id, "agent1", "assign", "", false); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, actor := range []string{"first", "second"} {
		go func(actor string) {
			_, err := s.UpdateStaffCase(ctx, r.GuildID, id, actor, "assign", "", false)
			results <- err
		}(actor)
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), ErrStaffConflict) {
		t.Fatal(a, b)
	}
	reports, err := s.DiscordReports(ctx, r.GuildID)
	if err != nil || len(reports) != 1 || reports[0].Status != "assigned" || reports[0].Reason != "abuse" {
		t.Fatal(reports, err)
	}
	if status, err := s.DiscordReportStatus(ctx, r.GuildID, r.ReporterID, id); err != nil || status != "reviewing" {
		t.Fatal(status, err)
	}
	if _, err = s.UpdateStaffCase(ctx, r.GuildID, id, reports[0].Assignee, "close", "resolved", false); err != nil {
		t.Fatal(err)
	}
	if status, err := s.DiscordReportStatus(ctx, r.GuildID, r.ReporterID, id); err != nil || status != "closed" {
		t.Fatal(status, err)
	}
	tk, err := s.CreateTicket(ctx, Ticket{AccountID: "player", Subject: "Access", Category: "account"}, TicketMessage{Body: "help"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateStaffCase(ctx, "", tk.ID, "first", "escalate", "request review", false); err != nil {
		t.Fatal(err)
	}
	rows, err := s.TicketAssignments(ctx)
	if err != nil || len(rows) == 0 || rows[0].ID != tk.ID || rows[0].Status != "escalated" {
		t.Fatal(rows, err)
	}
	after, err := s.GetTicket(ctx, tk.ID)
	if err != nil || after.Status != tk.Status {
		t.Fatal(after, err)
	}
	audit, err := s.ListAudit(ctx, 1)
	if err != nil || len(audit) != 1 || audit[0].Action != "ticket.escalate" {
		t.Fatal(audit, err)
	}
	for _, actor := range []string{"first", "second"} {
		ack, err := s.Acknowledge(ctx, "service-a", actor)
		if err != nil || ack.Actor != "first" {
			t.Fatal(ack, err)
		}
	}
	events, err := s.StaffAcknowledgements(ctx)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
}
