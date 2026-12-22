package store

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"slices"
)

func init() {
	migrations["0044_discord_suggestions"] = `
 CREATE TABLE IF NOT EXISTS discord_suggestions (
 guild text NOT NULL, id text NOT NULL, title text NOT NULL, votes integer NOT NULL,
 status text NOT NULL DEFAULT 'New', target text NOT NULL DEFAULT '', revision bigint NOT NULL DEFAULT 0,
 delivered bigint NOT NULL DEFAULT 0, PRIMARY KEY(guild,id));
 CREATE TABLE IF NOT EXISTS suggestion_tasks (
 task bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,guild text NOT NULL,id text NOT NULL,
 owner text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(guild,id), FOREIGN KEY(guild,id) REFERENCES discord_suggestions(guild,id));
 CREATE TABLE IF NOT EXISTS suggestion_digest (
 guild text NOT NULL, week date NOT NULL, id text NOT NULL, votes integer NOT NULL,
 PRIMARY KEY(guild,week,id));`
}

type Suggestion struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Votes     int    `json:"votes"`
	Status    string `json:"status"`
	Target    string `json:"target"`
	Revision  int64  `json:"revision"`
	Delivered int64  `json:"delivered"`
	Task      int64  `json:"task"`
	Owner     string `json:"owner"`
	Weekly    int    `json:"weekly"`
	Week      string `json:"week"`
}
type Suggestions interface {
	Ideas(context.Context, string, bool) ([]Suggestion, error)
	SyncIdea(context.Context, string, Suggestion) error
	DecideIdea(context.Context, string, string, Suggestion) error
}

func ValidIdeaStatus(status string) bool {
	return slices.Contains([]string{"New", "Under Review", "Planned", "In Progress", "Completed", "Declined", "Duplicate"}, status)
}

const weekStart = "date_trunc('week',now() at time zone 'UTC')::date"

func (s *PG) Ideas(ctx context.Context, guild string, pending bool) ([]Suggestion, error) {
	// Freeze the five most popular open ideas once per week, after the first complete import.
	if pending {
		_, err := s.pool.Exec(ctx, `INSERT INTO suggestion_digest SELECT guild,`+weekStart+`,id,votes FROM discord_suggestions
 WHERE guild=$1 AND status NOT IN ('Completed','Duplicate','Declined') AND NOT EXISTS
 (SELECT 1 FROM suggestion_digest WHERE guild=$1 AND week=`+weekStart+`)
 ORDER BY votes DESC,id LIMIT 5 ON CONFLICT DO NOTHING`, guild)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT a.id,title,a.votes,status,target,revision,delivered,coalesce(task,0),coalesce(owner,''),coalesce(d.votes,-1),coalesce(d.week::text,'')
 FROM discord_suggestions a LEFT JOIN suggestion_tasks USING(guild,id)
 LEFT JOIN suggestion_digest d ON d.guild=a.guild AND d.id=a.id AND d.week=`+weekStart+`
 WHERE a.guild=$1 AND (NOT $2 OR delivered<revision) ORDER BY a.votes DESC,a.id`, guild, pending)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Suggestion])
}
func (s *PG) SyncIdea(ctx context.Context, guild string, a Suggestion) error {
	if a.Delivered > 0 {
		_, err := s.pool.Exec(ctx, "UPDATE discord_suggestions SET delivered=$3 WHERE guild=$1 AND id=$2 AND revision=$3", guild, a.ID, a.Delivered)
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO discord_suggestions(guild,id,title,votes,status) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(guild,id) DO UPDATE SET title=excluded.title,votes=excluded.votes
 WHERE (discord_suggestions.title,discord_suggestions.votes) IS DISTINCT FROM (excluded.title,excluded.votes)`, guild, a.ID, a.Title, a.Votes, a.Status)
	return err
}
func (s *PG) DecideIdea(ctx context.Context, guild, actor string, a Suggestion) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize merges to prevent cycles even with concurrent reviews.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "ideas:"+guild); err != nil {
		return err
	}
	var old string
	var task, children bool
	err = tx.QueryRow(ctx, `SELECT status,EXISTS(SELECT 1 FROM suggestion_tasks WHERE guild=$1 AND id=$2),EXISTS(SELECT 1 FROM discord_suggestions WHERE guild=$1 AND target=$2)
 FROM discord_suggestions WHERE guild=$1 AND id=$2 AND revision=$3 FOR UPDATE`, guild, a.ID, a.Revision).Scan(&old, &task, &children)
	if err == pgx.ErrNoRows {
		return ErrStaffConflict
	}
	if err != nil {
		return err
	}
	action := "status"
	if a.Status == "promote" {
		if task || (old != "Planned" && old != "In Progress") {
			return ErrStaffConflict
		}
		if _, err = tx.Exec(ctx, "INSERT INTO suggestion_tasks(guild,id,owner) VALUES($1,$2,$3)", guild, a.ID, actor); err != nil {
			return err
		}
		action = "promote"
		a.Status = "In Progress"
	} else if a.Status == "Duplicate" {
		if task || children || a.Target == a.ID {
			return ErrStaffConflict
		}
		var ok bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM discord_suggestions WHERE guild=$1 AND id=$2 AND status<>'Duplicate')", guild, a.Target).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrStaffConflict
		}
	} else if !ValidIdeaStatus(a.Status) || a.Target != "" || a.Status == old {
		return ErrStaffConflict
	}
	_, err = tx.Exec(ctx, `UPDATE discord_suggestions SET status=$3,target=$4,revision=revision+1 WHERE guild=$1 AND id=$2`, guild, a.ID, a.Status, a.Target)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO admin_audit(actor_id,action,detail) VALUES($1,$2,$3)", actor, "suggestion."+action, fmt.Sprintf("id=%s from=%s to=%s target=%s", a.ID, old, a.Status, a.Target)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
