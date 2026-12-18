package store

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	maxSubscribedGames     = 200
	maxSubscribedPlatforms = 32
)

var validPlatformSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

func init() {
	migrations["0036_community_channel_prefs"] = `CREATE TABLE IF NOT EXISTS community_channel_prefs (
		account_id text PRIMARY KEY,
		games bigint[] NOT NULL DEFAULT '{}',
		platforms text[] NOT NULL DEFAULT '{}',
		updated_at timestamptz NOT NULL DEFAULT now()
	)`
	migrations["0037_community_channel_prefs_gin"] = `CREATE INDEX IF NOT EXISTS community_channel_prefs_games_idx ON community_channel_prefs USING GIN (games);
	CREATE INDEX IF NOT EXISTS community_channel_prefs_platforms_idx ON community_channel_prefs USING GIN (platforms)`
}

// CommunityChannelPrefs holds one account's subscribed sidebar game and console
// channels so Desktop, Mobile, and Web stay synchronized.
type CommunityChannelPrefs struct {
	Games     []int64   `json:"games"`
	Platforms []string  `json:"platforms"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
	Stored    bool      `json:"saved"`
}

func normalizeChannelGames(games []int64) []int64 {
	out := make([]int64, 0, min(len(games), maxSubscribedGames))
	seen := make(map[int64]bool, len(games))
	for _, id := range games {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= maxSubscribedGames {
			break
		}
	}
	return out
}

// NormalizePlatformSlug canonicalizes a console channel slug (aliasing wiiu/xbox360/x360).
func NormalizePlatformSlug(raw string) (string, bool) {
	slug := strings.ToLower(strings.TrimSpace(raw))
	switch slug {
	case "wiiu":
		slug = "wii-u"
	case "xbox360", "x360":
		slug = "xbox-360"
	}
	if !validPlatformSlug.MatchString(slug) {
		return "", false
	}
	return slug, true
}

func normalizeChannelPlatforms(platforms []string) []string {
	out := make([]string, 0, min(len(platforms), maxSubscribedPlatforms))
	seen := make(map[string]bool, len(platforms))
	for _, raw := range platforms {
		slug, ok := NormalizePlatformSlug(raw)
		if !ok || seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, slug)
		if len(out) >= maxSubscribedPlatforms {
			break
		}
	}
	return out
}

func cloneChannelPrefs(p CommunityChannelPrefs) CommunityChannelPrefs {
	games := slices.Clone(p.Games)
	if games == nil {
		games = []int64{}
	}
	platforms := slices.Clone(p.Platforms)
	if platforms == nil {
		platforms = []string{}
	}
	return CommunityChannelPrefs{
		Games:     games,
		Platforms: platforms,
		UpdatedAt: p.UpdatedAt,
		Stored:    p.Stored,
	}
}

func (s *PG) GetCommunityChannelPrefs(ctx context.Context, accountID string) (CommunityChannelPrefs, error) {
	var p CommunityChannelPrefs
	err := s.pool.QueryRow(
		ctx,
		`SELECT games, platforms, updated_at FROM community_channel_prefs WHERE account_id = $1`,
		accountID,
	).Scan(&p.Games, &p.Platforms, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CommunityChannelPrefs{Games: []int64{}, Platforms: []string{}, Stored: false}, nil
	}
	if err != nil {
		return CommunityChannelPrefs{}, err
	}
	p.Stored = true
	return cloneChannelPrefs(p), nil
}

func (s *PG) SetCommunityChannelPrefs(ctx context.Context, accountID string, games []int64, platforms []string) (CommunityChannelPrefs, error) {
	cleanGames := normalizeChannelGames(games)
	cleanPlatforms := normalizeChannelPlatforms(platforms)
	var updatedAt time.Time
	err := s.pool.QueryRow(
		ctx,
		`INSERT INTO community_channel_prefs(account_id, games, platforms, updated_at)
		 VALUES($1, $2, $3, now())
		 ON CONFLICT (account_id) DO UPDATE SET
		     games = excluded.games,
		     platforms = excluded.platforms,
		     updated_at = now()
		 RETURNING updated_at`,
		accountID, cleanGames, cleanPlatforms,
	).Scan(&updatedAt)
	if err != nil {
		return CommunityChannelPrefs{}, err
	}
	return CommunityChannelPrefs{
		Games:     cleanGames,
		Platforms: cleanPlatforms,
		UpdatedAt: updatedAt,
		Stored:    true,
	}, nil
}

func (m *Memory) GetCommunityChannelPrefs(_ context.Context, accountID string) (CommunityChannelPrefs, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.channelPrefs[accountID]
	if !ok {
		return CommunityChannelPrefs{Games: []int64{}, Platforms: []string{}, Stored: false}, nil
	}
	p.Stored = true
	return cloneChannelPrefs(p), nil
}

func (m *Memory) SetCommunityChannelPrefs(_ context.Context, accountID string, games []int64, platforms []string) (CommunityChannelPrefs, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.channelPrefs == nil {
		m.channelPrefs = map[string]CommunityChannelPrefs{}
	}
	p := CommunityChannelPrefs{
		Games:     normalizeChannelGames(games),
		Platforms: normalizeChannelPlatforms(platforms),
		UpdatedAt: time.Now().UTC(),
		Stored:    true,
	}
	m.channelPrefs[accountID] = cloneChannelPrefs(p)
	return cloneChannelPrefs(p), nil
}

func (s *PG) GameChannelSubscribers(ctx context.Context, gameID int64) ([]string, error) {
	if gameID <= 0 {
		return []string{}, nil
	}
	rows, err := s.pool.Query(
		ctx,
		`SELECT account_id FROM community_channel_prefs WHERE games @> ARRAY[$1::bigint] ORDER BY account_id`,
		gameID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *PG) PlatformChannelSubscribers(ctx context.Context, platform string) ([]string, error) {
	slug, ok := NormalizePlatformSlug(platform)
	if !ok {
		return []string{}, nil
	}
	rows, err := s.pool.Query(
		ctx,
		`SELECT account_id FROM community_channel_prefs WHERE platforms @> ARRAY[$1::text] ORDER BY account_id`,
		slug,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (m *Memory) GameChannelSubscribers(_ context.Context, gameID int64) ([]string, error) {
	if gameID <= 0 {
		return []string{}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for acct, p := range m.channelPrefs {
		if slices.Contains(p.Games, gameID) {
			out = append(out, acct)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *Memory) PlatformChannelSubscribers(_ context.Context, platform string) ([]string, error) {
	slug, ok := NormalizePlatformSlug(platform)
	if !ok {
		return []string{}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for acct, p := range m.channelPrefs {
		if slices.Contains(p.Platforms, slug) {
			out = append(out, acct)
		}
	}
	sort.Strings(out)
	return out, nil
}

// AllChannelPrefAccounts returns every account ID that has stored sidebar channel preferences.
func (s *PG) AllChannelPrefAccounts(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id FROM community_channel_prefs ORDER BY account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (m *Memory) AllChannelPrefAccounts(_ context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.channelPrefs))
	for acct := range m.channelPrefs {
		if acct != "" {
			out = append(out, acct)
		}
	}
	sort.Strings(out)
	return out, nil
}
