package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CloseWaitingTickets locks eligible threads just like AddTicketMessage. A
// reply in flight either wins the lock or reopens the ticket after commit.
func (s *PG) CloseWaitingTickets(ctx context.Context, body string) ([]int64, error) {
	if err := ValidateTicketBody(body); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	const due = `t.status='waiting' AND t.discord_user_id='' AND t.category <> 'takedown'
 AND (SELECT m.staff AND m.created_at <= now() - interval '48 hours'
 FROM ticket_messages m WHERE m.ticket_id=t.id AND NOT m.internal ORDER BY m.id DESC LIMIT 1)`
	rows, err := tx.Query(ctx, `SELECT t.id FROM tickets t WHERE `+due+`
 ORDER BY t.id LIMIT 50 FOR UPDATE OF t SKIP LOCKED`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	// A concurrent staff reply can leave status unchanged. Read the latest
	// public message again with a fresh snapshot after taking the locks.
	rows, err = tx.Query(ctx, `WITH closed AS (
 UPDATE tickets t SET status='closed',updated_at=now()
 WHERE t.id=ANY($1) AND `+due+` RETURNING t.id)
 INSERT INTO ticket_messages(ticket_id,author_id,staff,body)
 SELECT id,'pakka:timeout',true,$2 FROM closed RETURNING ticket_id`, ids, body)
	if err != nil {
		return nil, err
	}
	closed, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return closed, nil
}
