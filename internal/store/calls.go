package store

import (
	"context"
	"slices"
	"time"
)

func init() {
	migrations["0031_private_call_history"] = `
 CREATE TABLE private_call_history (
  owner text NOT NULL,
  target text NOT NULL,
  is_group boolean NOT NULL,
  outcome text NOT NULL CHECK(outcome IN ('outgoing','unanswered','incoming','missed','declined')),
  started_at timestamptz NOT NULL,
  seconds integer NOT NULL CHECK(seconds>=0)
 );
 CREATE INDEX private_call_owner ON private_call_history(owner,started_at DESC);
 CREATE INDEX private_call_expiry ON private_call_history(started_at);
 CREATE INDEX private_call_peer ON private_call_history(target) WHERE NOT is_group;`
}

// One private, independently clearable view. No room ID, names or media.
type CallRecord struct {
	Owner   string    `json:"-"`
	Target  string    `json:"target"`
	Group   bool      `json:"group"`
	Outcome string    `json:"outcome"`
	Started time.Time `json:"started"`
	Seconds int       `json:"seconds"`
}

func (s *PG) RecordCalls(ctx context.Context, rows []CallRecord) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, r := range rows {
		if _, err = tx.Exec(ctx, `INSERT INTO private_call_history(owner,target,is_group,outcome,started_at,seconds) VALUES($1,$2,$3,$4,$5,$6)`, r.Owner, r.Target, r.Group, r.Outcome, r.Started, r.Seconds); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PG) RecentCalls(ctx context.Context, owner string) ([]CallRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT target,is_group,outcome,started_at,seconds FROM private_call_history WHERE owner=$1 AND started_at>now()-interval '720 hours' ORDER BY started_at DESC LIMIT 50`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CallRecord
	for rows.Next() {
		r := CallRecord{Owner: owner}
		if err := rows.Scan(&r.Target, &r.Group, &r.Outcome, &r.Started, &r.Seconds); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *PG) ClearCalls(ctx context.Context, owner string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM private_call_history WHERE owner=$1`, owner)
	return err
}
func (s *PG) PurgeCalls(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM private_call_history WHERE started_at<=now()-interval '720 hours'`)
	return err
}
func (m *Memory) RecordCalls(_ context.Context, rows []CallRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, rows...)
	return nil
}
func (m *Memory) RecentCalls(_ context.Context, owner string) ([]CallRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []CallRecord
	for _, r := range m.calls {
		if r.Owner == owner && time.Since(r.Started) < 720*time.Hour {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b CallRecord) int { return b.Started.Compare(a.Started) })
	return out[:min(len(out), 50)], nil
}
func (m *Memory) ClearCalls(_ context.Context, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = slices.DeleteFunc(m.calls, func(r CallRecord) bool { return r.Owner == owner })
	return nil
}
