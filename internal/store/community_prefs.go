package store

import (
	"context"
	"errors"
	"regexp"
	"slices"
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

func normalizeChannelPlatforms(platforms []string) []string {
	out := make([]string, 0, min(len(platforms), maxSubscribedPlatforms))
	seen := make(map[string]bool, len(platforms))
	for _, raw := range platforms {
		slug := strings.ToLower(strings.TrimSpace(raw))
		switch slug {
		case "wiiu":
			slug = "wii-u"
		case "xbox360", "x360":
			slug = "xbox-360"
		}
		if !validPlatformSlug.MatchString(slug) || seen[slug] {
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
