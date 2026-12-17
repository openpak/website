package store

import (
	"context"
	"github.com/jackc/pgx/v5"
	"time"
)

func init() {
	migrations["0038_game_visibility_default_community"] = `ALTER TABLE community_presence ALTER COLUMN audience SET DEFAULT 'community';
UPDATE community_presence SET audience = 'community' WHERE audience = 'friends'`
	migrations["0030_game_visibility"] = `ALTER TABLE community_presence ADD COLUMN IF NOT EXISTS audience text NOT NULL DEFAULT 'friends', ADD COLUMN IF NOT EXISTS member_role text NOT NULL DEFAULT 'member'`
	migrations["0029_community_presence"] = `CREATE TABLE IF NOT EXISTS community_presence(
 account_id text PRIMARY KEY, mode text NOT NULL CHECK(mode IN ('online','away','dnd','invisible')),
 idle boolean NOT NULL, expires timestamptz NOT NULL)`
}

type CommunityPresence struct {
	Role, Audience string    `json:"-"`
	Mode           string    `json:"mode"`
	Idle           bool      `json:"-"`
	Expires        time.Time `json:"-"`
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

type PresenceOptions struct{ Role, Audience string }

// EffectiveAudience returns the configured game presence audience, defaulting
// unset accounts to "community" so rich game presence is visible unless opted out.
func (p CommunityPresence) EffectiveAudience() string {
	switch p.Audience {
	case "friends", "community", "nobody":
		return p.Audience
	default:
		return "community"
	}
}

func (p CommunityPresence) CanShowGame() bool {
	return p.Audience != "nobody" && p.Mode != "invisible"
}

// A heartbeat never changes the selected mode. Invisible remains in effect
// between sessions so console activity cannot accidentally reveal a player.
func (s *PG) SetCommunityPresence(ctx context.Context, id, mode string, idle bool, opt PresenceOptions) (CommunityPresence, error) {
	var p CommunityPresence
	err := s.pool.QueryRow(ctx, `INSERT INTO community_presence(account_id,mode,idle,expires,member_role,audience)
 VALUES($1,coalesce(nullif($2::text,''),'online'),$3,now()+interval '90 seconds',$4,coalesce(nullif($5::text,''),'community'))
 ON CONFLICT (account_id) DO UPDATE SET mode=coalesce(nullif($2,''),community_presence.mode),
 member_role=excluded.member_role,audience=coalesce(nullif($5,''),community_presence.audience),idle=excluded.idle,expires=excluded.expires RETURNING mode,idle,expires,member_role,audience`, id, mode, idle, opt.Role, opt.Audience).Scan(&p.Mode, &p.Idle, &p.Expires, &p.Role, &p.Audience)
	return p, err
}

func (s *PG) SetCommunityAudience(ctx context.Context, id, audience string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO community_presence(account_id,mode,idle,expires,member_role,audience)
 VALUES($1,'online',false,to_timestamp(0),'member',$2)
 ON CONFLICT (account_id) DO UPDATE SET audience=excluded.audience`, id, audience)
	return err
}

func (s *PG) CommunityStatuses(ctx context.Context, ids []string) (map[string]CommunityPresence, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id,mode,idle,expires,member_role,audience FROM community_presence WHERE account_id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]CommunityPresence{}
	var id string
	var p CommunityPresence
	_, err = pgx.ForEachRow(rows, []any{&id, &p.Mode, &p.Idle, &p.Expires, &p.Role, &p.Audience}, func() error { out[id] = p; return nil })
	return out, err
}
func (m *Memory) SetCommunityPresence(_ context.Context, id, mode string, idle bool, opt PresenceOptions) (CommunityPresence, error) {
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
	if opt.Audience == "" {
		opt.Audience = m.presence[id].Audience
		if opt.Audience == "" {
			opt.Audience = "community"
		}
	}
	p := CommunityPresence{opt.Role, opt.Audience, mode, idle, time.Now().Add(90 * time.Second)}
	m.presence[id] = p
	return p, nil
}

func (m *Memory) SetCommunityAudience(_ context.Context, id, audience string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.presence == nil {
		m.presence = map[string]CommunityPresence{}
	}
	p, ok := m.presence[id]
	if !ok {
		p = CommunityPresence{Role: "member", Mode: "online"}
	}
	p.Audience = audience
	m.presence[id] = p
	return nil
}
func (m *Memory) CommunityStatuses(_ context.Context, ids []string) (map[string]CommunityPresence, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]CommunityPresence{}
	for _, id := range ids {
		out[id] = m.presence[id]
	}
	return out, nil
}
func (s *PG) ActiveCommunity(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id FROM community_presence WHERE expires>now() AND mode!='invisible' ORDER BY expires DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *PG) CommunityRoster(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id FROM community_presence ORDER BY (expires>now() AND mode!='invisible') DESC, expires DESC LIMIT 2000`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (m *Memory) ActiveCommunity(_ context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id, p := range m.presence {
		if st := p.Status(); st != "" && st != "invisible" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
func (m *Memory) CommunityRoster(_ context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id := range m.presence {
		ids = append(ids, id)
	}
	return ids, nil
}
