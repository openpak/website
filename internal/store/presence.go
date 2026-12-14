package store

import (
	"context"
	"github.com/jackc/pgx/v5"
	"time"
)

func init() {
	migrations["0029_community_presence"] = `CREATE TABLE IF NOT EXISTS community_presence(
 account_id text PRIMARY KEY, mode text NOT NULL CHECK(mode IN ('online','away','dnd','invisible')),
 idle boolean NOT NULL, expires timestamptz NOT NULL)`
}

type CommunityPresence struct {
	Mode    string    `json:"mode"`
	Idle    bool      `json:"-"`
	Expires time.Time `json:"-"`
}

func (p CommunityPresence) Status() string {
	if p.Mode == "invisible" {
		return p.Mode
	}
	if time.Now().After(p.Expires) {
		return ""
	}
	if p.Mode == "online" && p.Idle {
		return "away"
	}
	return p.Mode
}

// A heartbeat never changes the selected mode. Invisible remains in effect
// between sessions so console activity cannot accidentally reveal a player.
func (s *PG) SetCommunityPresence(ctx context.Context, id, mode string, idle bool) (CommunityPresence, error) {
	var p CommunityPresence
	err := s.pool.QueryRow(ctx, `INSERT INTO community_presence(account_id,mode,idle,expires)
 VALUES($1,coalesce(nullif($2::text,''),'online'),$3,now()+interval '90 seconds')
 ON CONFLICT (account_id) DO UPDATE SET mode=coalesce(nullif($2,''),community_presence.mode),
 idle=excluded.idle,expires=excluded.expires RETURNING mode,idle,expires`, id, mode, idle).Scan(&p.Mode, &p.Idle, &p.Expires)
	return p, err
}
func (s *PG) CommunityStatuses(ctx context.Context, ids []string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id,mode,idle,expires FROM community_presence WHERE account_id=ANY($1) AND (mode='invisible' OR expires>now())`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var id string
	var p CommunityPresence
	_, err = pgx.ForEachRow(rows, []any{&id, &p.Mode, &p.Idle, &p.Expires}, func() error { out[id] = p.Status(); return nil })
	return out, err
}
func (m *Memory) SetCommunityPresence(_ context.Context, id, mode string, idle bool) (CommunityPresence, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.presence == nil {
		m.presence = map[string]CommunityPresence{}
	}
	if mode == "" {
		mode = m.presence[id].Mode
		if mode == "" {
			mode = "online"
		}
	}
	p := CommunityPresence{mode, idle, time.Now().Add(90 * time.Second)}
	m.presence[id] = p
	return p, nil
}
func (m *Memory) CommunityStatuses(_ context.Context, ids []string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for _, id := range ids {
		if status := m.presence[id].Status(); status != "" {
			out[id] = status
		}
	}
	return out, nil
}
