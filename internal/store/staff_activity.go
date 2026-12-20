package store

import (
	"context"
	"encoding/json"
	"maps"
	"time"
)

// StaffActivityEvent records a small diagnostic or user/rewards activity event
// for the Community app's Staff -> Activity logs feed. Never store secrets,
// passwords, tokens, email addresses, or raw IP addresses here.
type StaffActivityEvent struct {
	ID        int64
	CreatedAt time.Time
	Kind      string            // "rewards", "account", "service", "moderation", "error"
	Action    string            // machine-readable action code, e.g. "rewards.redeem.failed"
	AccountID string            // subject account UUID, if any
	ActorID   string            // acting account UUID, if any
	Summary   string            // concise 1-line summary (without PII/secrets)
	Detail    map[string]string // structured diagnostic key/value pairs for detail dialog
}

// StaffActivityStore persists small operational/user activities for staff diagnostics.
type StaffActivityStore interface {
	RecordStaffActivity(ctx context.Context, ev StaffActivityEvent) error
	ListStaffActivity(ctx context.Context, limit int) ([]StaffActivityEvent, error)
}

func init() {
	migrations["0041_staff_activity"] = `CREATE TABLE IF NOT EXISTS staff_activity (
		id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
		created_at timestamptz NOT NULL DEFAULT now(),
		kind text NOT NULL,
		action text NOT NULL,
		account_id text NOT NULL DEFAULT '',
		actor_id text NOT NULL DEFAULT '',
		summary text NOT NULL,
		detail jsonb NOT NULL DEFAULT '{}'::jsonb
	);
	CREATE INDEX IF NOT EXISTS staff_activity_created_idx ON staff_activity(id DESC);
	CREATE INDEX IF NOT EXISTS staff_activity_account_idx ON staff_activity(account_id) WHERE account_id <> '';`
}

func (s *PG) RecordStaffActivity(ctx context.Context, ev StaffActivityEvent) error {
	if ev.Kind == "" || ev.Action == "" || ev.Summary == "" {
		return nil
	}
	raw := []byte("{}")
	if len(ev.Detail) > 0 {
		if b, err := json.Marshal(ev.Detail); err == nil {
			raw = b
		}
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO staff_activity(kind, action, account_id, actor_id, summary, detail)
		VALUES($1,$2,$3,$4,$5,$6::jsonb)`,
		ev.Kind, ev.Action, ev.AccountID, ev.ActorID, ev.Summary, string(raw))
	return err
}

func (s *PG) ListStaffActivity(ctx context.Context, limit int) ([]StaffActivityEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id, created_at, kind, action, account_id, actor_id, summary, detail
		FROM staff_activity ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StaffActivityEvent{}
	for rows.Next() {
		var ev StaffActivityEvent
		var raw []byte
		if err := rows.Scan(&ev.ID, &ev.CreatedAt, &ev.Kind, &ev.Action, &ev.AccountID, &ev.ActorID, &ev.Summary, &raw); err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &ev.Detail)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (m *Memory) RecordStaffActivity(_ context.Context, ev StaffActivityEvent) error {
	if ev.Kind == "" || ev.Action == "" || ev.Summary == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.staffActivitySeq++
	ev.ID = m.staffActivitySeq
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	if len(ev.Detail) > 0 {
		ev.Detail = maps.Clone(ev.Detail)
	}
	m.staffActivity = append(m.staffActivity, ev)
	if len(m.staffActivity) > 500 {
		m.staffActivity = m.staffActivity[len(m.staffActivity)-500:]
	}
	return nil
}

func (m *Memory) ListStaffActivity(_ context.Context, limit int) ([]StaffActivityEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]StaffActivityEvent, 0, min(limit, len(m.staffActivity)))
	for i := len(m.staffActivity) - 1; i >= 0 && len(out) < limit; i-- {
		ev := m.staffActivity[i]
		if len(ev.Detail) > 0 {
			ev.Detail = maps.Clone(ev.Detail)
		}
		out = append(out, ev)
	}
	return out, nil
}
