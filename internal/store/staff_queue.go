package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// StaffQueue is optional on installations without persistent case storage.
type StaffQueue interface {
	SubmitDiscordReport(context.Context, DiscordReport, string) (int64, error)
	DiscordReportStatus(context.Context, string, string, int64) (string, error)
	DiscordReportByID(context.Context, string, int64) (DiscordReport, error)
	DiscordReports(context.Context, string) ([]DiscordReport, error)
	TicketAssignments(context.Context) ([]Assignment, error)
	UpdateStaffCase(context.Context, string, int64, string, string, string, bool) (any, error)
	StaffAcknowledgements(context.Context) ([]Acknowledgement, error)
	Acknowledge(context.Context, string, string) (Acknowledgement, error)
}

var ErrStaffConflict = errors.New("staff case changed or action not permitted")

type Assignment struct {
	ID        int64     `json:"id"`
	Status    string    `json:"status"`
	Assignee  string    `json:"assignee"`
	UpdatedAt time.Time `json:"updated_at"`
}

type DiscordReport struct {
	Assignment
	GuildID    string    `json:"guild_id"`
	ChannelID  string    `json:"channel_id"`
	MessageID  string    `json:"message_id"`
	ReporterID string    `json:"reporter_id"`
	SubjectID  string    `json:"subject_id,omitempty"`
	Reason     string    `json:"reason"`
	CreatedAt  time.Time `json:"created_at"`
}

type Acknowledgement struct {
	Key       string    `json:"key"`
	Actor     string    `json:"actor"`
	CreatedAt time.Time `json:"created_at"`
}

func init() {
	migrations["0042_staff_queue"] = `
 CREATE TABLE IF NOT EXISTS discord_reports (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  guild_id text NOT NULL, channel_id text NOT NULL, message_id text NOT NULL,
  reporter_id text NOT NULL, reason text NOT NULL, request_key text NOT NULL,
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','assigned','escalated','closed')),
  assignee text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(guild_id, request_key)
 );
 CREATE INDEX IF NOT EXISTS discord_reports_recent ON discord_reports(guild_id, updated_at DESC);
 ALTER TABLE tickets ADD COLUMN IF NOT EXISTS staff_escalated boolean NOT NULL DEFAULT false;
 CREATE TABLE IF NOT EXISTS staff_acknowledgements (
  incident text PRIMARY KEY, actor text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
 );`
}

func (s *PG) SubmitDiscordReport(ctx context.Context, r DiscordReport, key string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO discord_reports(guild_id,channel_id,message_id,reporter_id,reason,request_key,subject_id)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(guild_id,request_key) DO UPDATE SET request_key=excluded.request_key
 WHERE (discord_reports.channel_id,discord_reports.message_id,discord_reports.reporter_id,discord_reports.reason,discord_reports.subject_id)
 = (excluded.channel_id,excluded.message_id,excluded.reporter_id,excluded.reason,excluded.subject_id) RETURNING id`, r.GuildID, r.ChannelID, r.MessageID, r.ReporterID, r.Reason, key, r.SubjectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrStaffConflict
	}
	return id, err
}

// Only disclose the reporter's own progress. Do not select private evidence
// or the assignee, even for an authenticated bridge request.
func (s *PG) DiscordReportStatus(ctx context.Context, guild, reporter string, id int64) (string, error) {
	var status string
	err := s.pool.QueryRow(ctx, `SELECT CASE status WHEN 'open' THEN 'received' WHEN 'closed' THEN 'closed' ELSE 'reviewing' END
 FROM discord_reports WHERE guild_id=$1 AND reporter_id=$2 AND id=$3`, guild, reporter, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

const reportFields = `id,status,assignee,updated_at,guild_id,channel_id,message_id,reporter_id,reason,created_at,subject_id`

func scanReport(row pgx.Row) (DiscordReport, error) {
	var r DiscordReport
	err := row.Scan(&r.ID, &r.Status, &r.Assignee, &r.UpdatedAt, &r.GuildID, &r.ChannelID, &r.MessageID, &r.ReporterID, &r.Reason, &r.CreatedAt, &r.SubjectID)
	return r, err
}

func (s *PG) DiscordReports(ctx context.Context, guild string) ([]DiscordReport, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+reportFields+` FROM discord_reports WHERE guild_id=$1 ORDER BY status='closed',updated_at DESC,id DESC LIMIT 500`, guild)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (DiscordReport, error) { return scanReport(row) })
}

// Ticket status (open/waiting/closed) belongs to Support. Staff assignment
// is a separate projection so escalation never silently changes player state.
const assignmentFields = `id,CASE WHEN staff_escalated THEN 'escalated' WHEN assignee='' THEN 'open' ELSE 'assigned' END,assignee,updated_at`

func (s *PG) TicketAssignments(ctx context.Context) ([]Assignment, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+assignmentFields+` FROM tickets WHERE status<>'closed' AND (assignee<>'' OR staff_escalated) ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Assignment])
}

func nextAssignment(a Assignment, action, actor string, admin bool) (Assignment, error) {
	if a.Status == "closed" && action != "reopen" || a.Assignee != "" && a.Assignee != actor && (!admin || action == "assign") {
		return a, ErrStaffConflict
	}
	switch action {
	case "assign":
		a.Assignee = actor
		a.Status = "assigned"
	case "release":
		a.Assignee = ""
		a.Status = "open"
	case "escalate":
		a.Assignee = ""
		a.Status = "escalated"
	case "close":
		a.Status = "closed"
	case "reopen":
		if a.Status != "closed" {
			return a, ErrStaffConflict
		}
		a.Assignee = ""
		a.Status = "open"
	default:
		return a, ErrStaffConflict
	}
	return a, nil
}

func (s *PG) UpdateStaffCase(ctx context.Context, guild string, id int64, actor, action, reason string, admin bool) (any, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var a Assignment
	kind := "ticket"
	if guild != "" {
		kind = "discord_report"
		err = tx.QueryRow(ctx, `SELECT id,status,assignee,updated_at FROM discord_reports WHERE guild_id=$1 AND id=$2 FOR UPDATE`, guild, id).Scan(&a.ID, &a.Status, &a.Assignee, &a.UpdatedAt)
	} else {
		err = tx.QueryRow(ctx, `SELECT `+assignmentFields+` FROM tickets WHERE id=$1 AND status<>'closed' FOR UPDATE`, id).Scan(&a.ID, &a.Status, &a.Assignee, &a.UpdatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	next, err := nextAssignment(a, action, actor, admin)
	if err != nil {
		return nil, err
	}
	var out any
	if guild != "" {
		out, err = scanReport(tx.QueryRow(ctx, `UPDATE discord_reports SET status=$2,assignee=$3,updated_at=now() WHERE id=$1 RETURNING `+reportFields, id, next.Status, next.Assignee))
	} else {
		err = tx.QueryRow(ctx, `UPDATE tickets SET assignee=$2,staff_escalated=$3,updated_at=now() WHERE id=$1 RETURNING updated_at`, id, next.Assignee, next.Status == "escalated").Scan(&next.UpdatedAt)
		out = next
	}
	if err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("id=%d from=%s owner=%q to=%s owner=%q reason=%q", id, a.Status, a.Assignee, next.Status, next.Assignee, reason)
	if _, err = tx.Exec(ctx, `INSERT INTO admin_audit(actor_id,action,detail) VALUES($1,$2,$3)`, actor, kind+"."+action, detail); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

func (s *PG) StaffAcknowledgements(ctx context.Context) ([]Acknowledgement, error) {
	rows, err := s.pool.Query(ctx, `SELECT incident,actor,created_at FROM staff_acknowledgements ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Acknowledgement])
}

func (s *PG) Acknowledge(ctx context.Context, key, actor string) (Acknowledgement, error) {
	var a Acknowledgement
	err := s.pool.QueryRow(ctx, `INSERT INTO staff_acknowledgements(incident,actor) VALUES($1,$2)
 ON CONFLICT(incident) DO UPDATE SET incident=excluded.incident RETURNING incident,actor,created_at`, key, actor).Scan(&a.Key, &a.Actor, &a.CreatedAt)
	return a, err
}

func (s *PG) DiscordReportByID(ctx context.Context, guild string, id int64) (DiscordReport, error) {
	r, err := scanReport(s.pool.QueryRow(ctx, `SELECT `+reportFields+` FROM discord_reports WHERE guild_id=$1 AND id=$2`, guild, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}
