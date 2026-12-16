package store

import (
	"context"
	"github.com/jackc/pgx/v5"
	"time"
)

func init() {
	migrations["0034_fluxer_game_card"] = `ALTER TABLE community_presence ADD COLUMN IF NOT EXISTS fluxer_card boolean NOT NULL DEFAULT false`
	migrations["0030_game_visibility"] = `ALTER TABLE community_presence ADD COLUMN IF NOT EXISTS audience text NOT NULL DEFAULT 'friends', ADD COLUMN IF NOT EXISTS member_role text NOT NULL DEFAULT 'member'`
	migrations["0029_community_presence"] = `CREATE TABLE IF NOT EXISTS community_presence(
 account_id text PRIMARY KEY, mode text NOT NULL CHECK(mode IN ('online','away','dnd','invisible')),
 idle boolean NOT NULL, expires timestamptz NOT NULL)`
}

type CommunityPresence struct {
	FluxerCard     bool      `json:"-"`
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

func (p CommunityPresence) CanShowGame() bool {
	return p.Audience != "nobody" && (p.Mode == "" || (p.Mode == "online" && !p.Idle))
}

// A heartbeat never changes the selected mode. Invisible remains in effect
// between sessions so console activity cannot accidentally reveal a player.
func (s *PG) SetCommunityPresence(ctx context.Context, id, mode string, idle bool, opt PresenceOptions) (CommunityPresence, error) {
	var p CommunityPresence
	err := s.pool.QueryRow(ctx, `INSERT INTO community_presence(account_id,mode,idle,expires,member_role,audience)
 VALUES($1,coalesce(nullif($2::text,''),'online'),$3,now()+interval '90 seconds',$4,coalesce(nullif($5::text,''),'friends'))
 ON CONFLICT (account_id) DO UPDATE SET mode=coalesce(nullif($2,''),community_presence.mode),
 member_role=excluded.member_role,fluxer_card=community_presence.fluxer_card AND excluded.audience <> 'nobody',
 audience=coalesce(nullif($5,''),community_presence.audience),idle=excluded.idle,expires=excluded.expires RETURNING mode,idle,expires,member_role,audience,fluxer_card`, id, mode, idle, opt.Role, opt.Audience).Scan(&p.Mode, &p.Idle, &p.Expires, &p.Role, &p.Audience, &p.FluxerCard)
	return p, err
}
func (s *PG) CommunityStatuses(ctx context.Context, ids []string) (map[string]CommunityPresence, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id,mode,idle,expires,member_role,audience,fluxer_card FROM community_presence WHERE account_id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]CommunityPresence{}
	var id string
	var p CommunityPresence
	_, err = pgx.ForEachRow(rows, []any{&id, &p.Mode, &p.Idle, &p.Expires, &p.Role, &p.Audience, &p.FluxerCard}, func() error { out[id] = p; return nil })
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
			opt.Audience = "friends"
		}
	}
	p := CommunityPresence{m.presence[id].FluxerCard && opt.Audience != "nobody", opt.Role, opt.Audience, mode, idle, time.Now().Add(90 * time.Second)}
	m.presence[id] = p
	return p, nil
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

// ChangeGameAudience never renews a presence lease or replaces status, idle
// or role. Compare the audience so an old confirmation cannot undo a later
// privacy change. A player without a presence row has the friends default.
func (s *PG) ChangeGameAudience(ctx context.Context, id, from, to string) (bool, error) {
	if id == "" || !validAudience(from) || !validAudience(to) {
		return false, nil
	}
	if from != "friends" {
		result, err := s.pool.Exec(ctx, "UPDATE community_presence SET audience=$3,fluxer_card=fluxer_card AND $3 <> 'nobody' WHERE account_id=$1 AND audience=$2", id, from, to)
		return result.RowsAffected() == 1, err
	}
	result, err := s.pool.Exec(ctx, `INSERT INTO community_presence(account_id,mode,idle,expires,audience)
 VALUES($1,'online',false,now()-interval '1 second',$2)
 ON CONFLICT(account_id) DO UPDATE SET audience=excluded.audience,fluxer_card=community_presence.fluxer_card AND excluded.audience <> 'nobody' WHERE community_presence.audience='friends'`, id, to)
	return result.RowsAffected() == 1, err
}
func validAudience(a string) bool { return a == "nobody" || a == "friends" || a == "community" }
func (m *Memory) ChangeGameAudience(_ context.Context, id, from, to string) (bool, error) {
	if id == "" || !validAudience(from) || !validAudience(to) {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.presence[id]
	if !ok {
		p = CommunityPresence{Mode: "online", Role: "member", Audience: "friends"}
	}
	if p.Audience != from {
		return false, nil
	}
	if m.presence == nil {
		m.presence = map[string]CommunityPresence{}
	}
	p.Audience = to
	if to == "nobody" {
		p.FluxerCard = false
	}
	m.presence[id] = p
	return true, nil
}

// ChangeFluxerCard never extends the presence lease. Only the reviewed
// audience and prior card state may be changed.
func (s *PG) ChangeFluxerCard(ctx context.Context, id, audience string, enable bool) (bool, error) {
	if id == "" || !validAudience(audience) || audience == "nobody" {
		return false, nil
	}
	if audience == "friends" && enable {
		result, err := s.pool.Exec(ctx, `INSERT INTO community_presence(account_id,mode,idle,expires,fluxer_card)
 VALUES($1,'online',false,now()-interval '1 second',true)
 ON CONFLICT(account_id) DO UPDATE SET fluxer_card=true WHERE community_presence.audience='friends' AND NOT community_presence.fluxer_card`, id)
		return result.RowsAffected() == 1, err
	}
	result, err := s.pool.Exec(ctx, `UPDATE community_presence SET fluxer_card=$3 WHERE account_id=$1 AND audience=$2 AND fluxer_card<>$3`, id, audience, enable)
	return result.RowsAffected() == 1, err
}
func (m *Memory) ChangeFluxerCard(_ context.Context, id, audience string, enable bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.presence[id]
	if !ok {
		p = CommunityPresence{Mode: "online", Role: "member", Audience: "friends"}
	}
	if id == "" || !validAudience(audience) || audience == "nobody" || p.Audience != audience || p.FluxerCard == enable {
		return false, nil
	}
	if m.presence == nil {
		m.presence = map[string]CommunityPresence{}
	}
	p.FluxerCard = enable
	m.presence[id] = p
	return true, nil
}
