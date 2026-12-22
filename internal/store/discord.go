package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrDiscordTaken means the Discord account is already linked to another
// OpenPak account. One Discord account is one OpenPak account.
var ErrDiscordTaken = errors.New("store: discord account already linked")

// DiscordLink ties an OpenPak account to the Discord user who proved they
// own it by signing in with Discord (OAuth2, identify). The name is only
// for display; the id is the identity.
type DiscordLink struct {
	AccountID        string
	DiscordID        string
	Username         string
	LinkedAt         time.Time
	Platforms, Games []string
}

// DiscordStore is the Discord link table. At most one link per account and
// one account per Discord id.
type DiscordStore interface {
	ListDiscordLinks(context.Context) ([]DiscordLink, error)
	SetDiscordRoles(ctx context.Context, accountID, discordID string, platforms, games []string) error
	// LinkDiscord stores the link, replacing the account's earlier one. It
	// returns ErrDiscordTaken when another account holds the Discord id.
	LinkDiscord(ctx context.Context, l DiscordLink) error
	// UnlinkDiscord removes the account's link and returns it; ErrNotFound if none.
	UnlinkDiscord(ctx context.Context, accountID string) (DiscordLink, error)
	DiscordLinkByAccount(ctx context.Context, accountID string) (DiscordLink, error)
	DiscordLinkByDiscordID(ctx context.Context, discordID string) (DiscordLink, error)
}

func (s *PG) LinkDiscord(ctx context.Context, l DiscordLink) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO discord_links(account_id, discord_id, username) VALUES($1,$2,$3)
		ON CONFLICT (account_id) DO UPDATE SET discord_id=EXCLUDED.discord_id, username=EXCLUDED.username,
			linked_at=CASE WHEN discord_links.discord_id=EXCLUDED.discord_id THEN discord_links.linked_at ELSE now() END,
			platforms=CASE WHEN discord_links.discord_id=EXCLUDED.discord_id THEN discord_links.platforms ELSE '{}' END,
			games=CASE WHEN discord_links.discord_id=EXCLUDED.discord_id THEN discord_links.games ELSE '{}' END`,
		l.AccountID, l.DiscordID, l.Username)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrDiscordTaken
	}
	return err
}

func (s *PG) UnlinkDiscord(ctx context.Context, accountID string) (DiscordLink, error) {
	var l DiscordLink
	err := s.pool.QueryRow(ctx, `DELETE FROM discord_links WHERE account_id=$1 RETURNING account_id, discord_id, username, linked_at`, accountID).
		Scan(&l.AccountID, &l.DiscordID, &l.Username, &l.LinkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

func (s *PG) DiscordLinkByAccount(ctx context.Context, accountID string) (DiscordLink, error) {
	return s.oneDiscord(ctx, `account_id`, accountID)
}

func (s *PG) DiscordLinkByDiscordID(ctx context.Context, discordID string) (DiscordLink, error) {
	return s.oneDiscord(ctx, `discord_id`, discordID)
}

func (s *PG) oneDiscord(ctx context.Context, col, val string) (DiscordLink, error) {
	var l DiscordLink
	err := s.pool.QueryRow(ctx, `SELECT account_id, discord_id, username, linked_at, platforms, games FROM discord_links WHERE `+col+`=$1`, val).
		Scan(&l.AccountID, &l.DiscordID, &l.Username, &l.LinkedAt, &l.Platforms, &l.Games)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

func (m *Memory) LinkDiscord(_ context.Context, l DiscordLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for acct, e := range m.discord {
		if e.DiscordID == l.DiscordID && acct != l.AccountID {
			return ErrDiscordTaken
		}
	}
	if m.discord == nil {
		m.discord = map[string]DiscordLink{}
	}
	l.LinkedAt = time.Now()
	l.Platforms, l.Games = nil, nil
	if prior, ok := m.discord[l.AccountID]; ok && prior.DiscordID == l.DiscordID {
		l.LinkedAt, l.Platforms, l.Games = prior.LinkedAt, prior.Platforms, prior.Games
	}
	m.discord[l.AccountID] = l
	return nil
}

func (m *Memory) UnlinkDiscord(_ context.Context, accountID string) (DiscordLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.discord[accountID]
	if !ok {
		return l, ErrNotFound
	}
	delete(m.discord, accountID)
	return cloneDiscordLink(l), nil
}

func (m *Memory) DiscordLinkByAccount(_ context.Context, accountID string) (DiscordLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.discord[accountID]; ok {
		return cloneDiscordLink(l), nil
	}
	return DiscordLink{}, ErrNotFound
}

func (m *Memory) DiscordLinkByDiscordID(_ context.Context, discordID string) (DiscordLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.discord {
		if l.DiscordID == discordID {
			return cloneDiscordLink(l), nil
		}
	}
	return DiscordLink{}, ErrNotFound
}

func init() {
	migrations["0043_discord_interests"] = `
	ALTER TABLE discord_links ADD COLUMN IF NOT EXISTS platforms text[] NOT NULL DEFAULT '{}';
	ALTER TABLE discord_links ADD COLUMN IF NOT EXISTS games text[] NOT NULL DEFAULT '{}';
	ALTER TABLE discord_reports ADD COLUMN IF NOT EXISTS subject_id text NOT NULL DEFAULT '';`
}

func cloneDiscordLink(l DiscordLink) DiscordLink {
	l.Platforms, l.Games = slices.Clone(l.Platforms), slices.Clone(l.Games)
	return l
}

// The account and current Discord ID must both match. An old settings tab
// cannot transfer consent to a different Discord user after a relink.
func (s *PG) SetDiscordRoles(ctx context.Context, accountID, discordID string, platforms, games []string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE discord_links SET platforms=COALESCE($3::text[],'{}'),games=COALESCE($4::text[],'{}') WHERE account_id=$1 AND discord_id=$2`, accountID, discordID, platforms, games)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (m *Memory) SetDiscordRoles(_ context.Context, accountID, discordID string, platforms, games []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.discord[accountID]
	if !ok || l.DiscordID != discordID {
		return ErrNotFound
	}
	l.Platforms, l.Games = slices.Clone(platforms), slices.Clone(games)
	m.discord[accountID] = l
	return nil
}

func (s *PG) ListDiscordLinks(ctx context.Context) ([]DiscordLink, error) {
	rows, err := s.pool.Query(ctx, `SELECT account_id,discord_id,username,linked_at,platforms,games FROM discord_links ORDER BY discord_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DiscordLink])
}

func (m *Memory) ListDiscordLinks(_ context.Context) ([]DiscordLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	links := make([]DiscordLink, 0, len(m.discord))
	for _, l := range m.discord {
		links = append(links, cloneDiscordLink(l))
	}
	return links, nil
}
