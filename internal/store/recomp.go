package store

// Recomp & native-port client registry, per-title recomp links, and durable
// OAuth 2.0 PKCE token storage (PRD prds/recomp-integration-prd.md).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// RecompClient is one registered static recompilation / native-port project
// authorised to use OpenPak's OAuth 2.0 PKCE + /api/recomp/v1/* endpoints.
type RecompClient struct {
	ClientID        string
	Slug            string // canonical "recomp-<slug>" reported to core sessions & presence
	DisplayName     string // player-facing project name, e.g. "Project Horizons"
	RepoURL         string
	RedirectSchemes []string // optional custom schemes (e.g. "horizons"); RFC 8252 loopback is always allowed
	AllowedScopes   []string // subset of identity, friends, presence, game:switch, bcat
	OSes            []string // subset of windows, macos, linux, android, ios
	Status          string   // "active" or "suspended"
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// CompatLabel returns the /titles compatibility row label: "<DisplayName> (Recomp)".
func (c RecompClient) CompatLabel() string {
	name := strings.TrimSpace(c.DisplayName)
	if name == "" {
		return "Recomp"
	}
	if strings.HasSuffix(strings.ToLower(name), "(recomp)") {
		return name
	}
	return name + " (Recomp)"
}

// TitleRecomp links a registered recomp project to a catalogued title request.
type TitleRecomp struct {
	RequestID     int64
	ClientID      string
	TargetVersion string
	Notes         string
	CreatedAt     time.Time
}

// RecompOAuthToken is a durable, hashed OAuth 2.0 access+refresh token pair
// issued to a registered recomp client on behalf of an OpenPak account.
type RecompOAuthToken struct {
	ID               string
	Family           string
	ClientID         string
	AccountID        string
	CoreSessionID    string
	Scopes           []string
	AccessHash       string
	RefreshHash      string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
	RotatedAt        *time.Time
	RevokedAt        *time.Time
	CreatedAt        time.Time
	LastUsedAt       time.Time
}

var (
	recompAllowedScopes = []string{"identity", "friends", "presence", "game:switch", "bcat"}
	recompAllowedOSes   = []string{"windows", "macos", "linux", "android", "ios"}
)

func ValidRecompSlug(slug string) bool {
	if !strings.HasPrefix(slug, "recomp-") || len(slug) <= len("recomp-") || len(slug) > 32 {
		return false
	}
	for _, c := range slug {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func normalizeRecompClient(c RecompClient) (RecompClient, error) {
	c.ClientID = strings.ToLower(strings.TrimSpace(c.ClientID))
	c.Slug = strings.ToLower(strings.TrimSpace(c.Slug))
	if c.Slug == "" {
		c.Slug = c.ClientID
	}
	if c.ClientID == "" {
		c.ClientID = c.Slug
	}
	if !ValidRecompSlug(c.ClientID) || !ValidRecompSlug(c.Slug) {
		return RecompClient{}, fmt.Errorf("%w: client_id and slug must match recomp-<slug> (<=32 chars, [a-z0-9_-])", ErrInvalid)
	}
	c.DisplayName = strings.TrimSpace(c.DisplayName)
	if c.DisplayName == "" || len(c.DisplayName) > 64 {
		return RecompClient{}, fmt.Errorf("%w: display_name required (<=64 chars)", ErrInvalid)
	}
	c.RepoURL = strings.TrimSpace(c.RepoURL)
	if c.RepoURL != "" && !strings.HasPrefix(c.RepoURL, "https://") {
		return RecompClient{}, fmt.Errorf("%w: repo_url must start with https://", ErrInvalid)
	}
	if c.Status == "" {
		c.Status = "active"
	}
	if c.Status != "active" && c.Status != "suspended" {
		return RecompClient{}, fmt.Errorf("%w: status must be active or suspended", ErrInvalid)
	}
	if len(c.AllowedScopes) == 0 {
		c.AllowedScopes = slices.Clone(recompAllowedScopes)
	} else {
		clean := []string{}
		for _, s := range c.AllowedScopes {
			s = strings.ToLower(strings.TrimSpace(s))
			if s == "" {
				continue
			}
			if !slices.Contains(recompAllowedScopes, s) {
				return RecompClient{}, fmt.Errorf("%w: unknown scope %q", ErrInvalid, s)
			}
			if !slices.Contains(clean, s) {
				clean = append(clean, s)
			}
		}
		c.AllowedScopes = clean
	}
	if len(c.OSes) == 0 {
		c.OSes = slices.Clone(recompAllowedOSes)
	} else {
		clean := []string{}
		for _, o := range c.OSes {
			o = strings.ToLower(strings.TrimSpace(o))
			if o == "" {
				continue
			}
			if !slices.Contains(recompAllowedOSes, o) {
				return RecompClient{}, fmt.Errorf("%w: unknown os %q", ErrInvalid, o)
			}
			if !slices.Contains(clean, o) {
				clean = append(clean, o)
			}
		}
		c.OSes = clean
	}
	schemes := []string{}
	for _, sc := range c.RedirectSchemes {
		sc = strings.ToLower(strings.TrimSpace(sc))
		if sc == "" {
			continue
		}
		for _, ch := range sc {
			if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '+' || ch == '-' || ch == '.') {
				return RecompClient{}, fmt.Errorf("%w: invalid redirect scheme %q", ErrInvalid, sc)
			}
		}
		if sc == "http" || sc == "https" || sc == "javascript" || sc == "data" {
			return RecompClient{}, fmt.Errorf("%w: redirect scheme %q is not allowed", ErrInvalid, sc)
		}
		if !slices.Contains(schemes, sc) {
			schemes = append(schemes, sc)
		}
	}
	c.RedirectSchemes = schemes
	return c, nil
}

// RecompStore persists registered recomp clients, per-title links, and OAuth tokens.
type RecompStore interface {
	UpsertRecompClient(ctx context.Context, c RecompClient) (RecompClient, error)
	GetRecompClient(ctx context.Context, clientID string) (RecompClient, error)
	ListRecompClients(ctx context.Context) ([]RecompClient, error)
	SetRecompClientStatus(ctx context.Context, clientID, status string) error

	UpsertTitleRecomp(ctx context.Context, tr TitleRecomp) error
	DeleteTitleRecomp(ctx context.Context, requestID int64, clientID string) error
	ListTitleRecomps(ctx context.Context) ([]TitleRecomp, error)

	CreateRecompOAuthToken(ctx context.Context, tok RecompOAuthToken) error
	GetRecompOAuthTokenByAccessHash(ctx context.Context, hash string) (RecompOAuthToken, error)
	GetRecompOAuthTokenByRefreshHash(ctx context.Context, hash string) (RecompOAuthToken, error)
	RotateRecompOAuthToken(ctx context.Context, oldID string, next RecompOAuthToken) (reused bool, err error)
	RevokeRecompOAuthTokenFamily(ctx context.Context, family string) error
	RevokeRecompOAuthTokensForAccount(ctx context.Context, accountID string) error
	TouchRecompOAuthToken(ctx context.Context, id string) error
}

func init() {
	migrations["0045_recomp_clients"] = `
CREATE TABLE IF NOT EXISTS recomp_clients (
	client_id text PRIMARY KEY,
	slug text NOT NULL UNIQUE,
	display_name text NOT NULL,
	repo_url text NOT NULL DEFAULT '',
	redirect_schemes text[] NOT NULL DEFAULT '{}',
	allowed_scopes text[] NOT NULL DEFAULT '{identity,friends,presence,game:switch,bcat}',
	oses text[] NOT NULL DEFAULT '{windows,macos,linux,android,ios}',
	status text NOT NULL DEFAULT 'active',
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS title_recomps (
	request_id bigint NOT NULL REFERENCES requests(id) ON DELETE CASCADE,
	client_id text NOT NULL REFERENCES recomp_clients(client_id) ON DELETE CASCADE,
	target_version text NOT NULL DEFAULT '',
	notes text NOT NULL DEFAULT '',
	created_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (request_id, client_id)
);
CREATE TABLE IF NOT EXISTS recomp_oauth_tokens (
	id text PRIMARY KEY,
	family text NOT NULL,
	client_id text NOT NULL REFERENCES recomp_clients(client_id) ON DELETE CASCADE,
	account_id text NOT NULL,
	core_session_id text NOT NULL,
	scopes text[] NOT NULL DEFAULT '{}',
	access_hash text NOT NULL UNIQUE,
	refresh_hash text NOT NULL UNIQUE,
	access_expires_at timestamptz NOT NULL,
	refresh_expires_at timestamptz NOT NULL,
	rotated_at timestamptz,
	revoked_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	last_used_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_recomp_oauth_tokens_account ON recomp_oauth_tokens(account_id);
CREATE INDEX IF NOT EXISTS idx_recomp_oauth_tokens_family ON recomp_oauth_tokens(family);
`
}

// --- PG implementation ---

func (s *PG) UpsertRecompClient(ctx context.Context, c RecompClient) (RecompClient, error) {
	c, err := normalizeRecompClient(c)
	if err != nil {
		return RecompClient{}, err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO recomp_clients (client_id, slug, display_name, repo_url, redirect_schemes, allowed_scopes, oses, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (client_id) DO UPDATE SET
			slug=EXCLUDED.slug,
			display_name=EXCLUDED.display_name,
			repo_url=EXCLUDED.repo_url,
			redirect_schemes=EXCLUDED.redirect_schemes,
			allowed_scopes=EXCLUDED.allowed_scopes,
			oses=EXCLUDED.oses,
			status=EXCLUDED.status,
			updated_at=now()
		RETURNING created_at, updated_at`,
		c.ClientID, c.Slug, c.DisplayName, c.RepoURL, c.RedirectSchemes, c.AllowedScopes, c.OSes, c.Status,
	).Scan(&c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return RecompClient{}, fmt.Errorf("%w: slug already in use", ErrInvalid)
		}
		return RecompClient{}, err
	}
	return c, nil
}

func (s *PG) GetRecompClient(ctx context.Context, clientID string) (RecompClient, error) {
	var c RecompClient
	err := s.pool.QueryRow(ctx, `
		SELECT client_id, slug, display_name, repo_url, redirect_schemes, allowed_scopes, oses, status, created_at, updated_at
		FROM recomp_clients WHERE client_id=$1`, strings.ToLower(strings.TrimSpace(clientID)),
	).Scan(&c.ClientID, &c.Slug, &c.DisplayName, &c.RepoURL, &c.RedirectSchemes, &c.AllowedScopes, &c.OSes, &c.Status, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecompClient{}, ErrNotFound
	}
	return c, err
}

func (s *PG) ListRecompClients(ctx context.Context) ([]RecompClient, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT client_id, slug, display_name, repo_url, redirect_schemes, allowed_scopes, oses, status, created_at, updated_at
		FROM recomp_clients ORDER BY display_name, client_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecompClient
	for rows.Next() {
		var c RecompClient
		if err := rows.Scan(&c.ClientID, &c.Slug, &c.DisplayName, &c.RepoURL, &c.RedirectSchemes, &c.AllowedScopes, &c.OSes, &c.Status, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PG) SetRecompClientStatus(ctx context.Context, clientID, status string) error {
	if status != "active" && status != "suspended" {
		return fmt.Errorf("%w: status must be active or suspended", ErrInvalid)
	}
	tag, err := s.pool.Exec(ctx, `UPDATE recomp_clients SET status=$2, updated_at=now() WHERE client_id=$1`, strings.ToLower(strings.TrimSpace(clientID)), status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PG) UpsertTitleRecomp(ctx context.Context, tr TitleRecomp) error {
	tr.ClientID = strings.ToLower(strings.TrimSpace(tr.ClientID))
	if tr.RequestID <= 0 || tr.ClientID == "" {
		return fmt.Errorf("%w: request_id and client_id required", ErrInvalid)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO title_recomps (request_id, client_id, target_version, notes)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (request_id, client_id) DO UPDATE SET target_version=EXCLUDED.target_version, notes=EXCLUDED.notes`,
		tr.RequestID, tr.ClientID, strings.TrimSpace(tr.TargetVersion), strings.TrimSpace(tr.Notes))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrNotFound
	}
	return err
}

func (s *PG) DeleteTitleRecomp(ctx context.Context, requestID int64, clientID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM title_recomps WHERE request_id=$1 AND client_id=$2`, requestID, strings.ToLower(strings.TrimSpace(clientID)))
	return err
}

func (s *PG) ListTitleRecomps(ctx context.Context) ([]TitleRecomp, error) {
	rows, err := s.pool.Query(ctx, `SELECT request_id, client_id, target_version, notes, created_at FROM title_recomps ORDER BY request_id, client_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TitleRecomp
	for rows.Next() {
		var tr TitleRecomp
		if err := rows.Scan(&tr.RequestID, &tr.ClientID, &tr.TargetVersion, &tr.Notes, &tr.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, rows.Err()
}

func (s *PG) CreateRecompOAuthToken(ctx context.Context, tok RecompOAuthToken) error {
	if tok.Scopes == nil {
		tok.Scopes = []string{}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO recomp_oauth_tokens (id, family, client_id, account_id, core_session_id, scopes, access_hash, refresh_hash, access_expires_at, refresh_expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		tok.ID, tok.Family, tok.ClientID, tok.AccountID, tok.CoreSessionID, tok.Scopes, tok.AccessHash, tok.RefreshHash, tok.AccessExpiresAt, tok.RefreshExpiresAt)
	return err
}

func scanRecompToken(row pgx.Row) (RecompOAuthToken, error) {
	var t RecompOAuthToken
	err := row.Scan(&t.ID, &t.Family, &t.ClientID, &t.AccountID, &t.CoreSessionID, &t.Scopes,
		&t.AccessHash, &t.RefreshHash, &t.AccessExpiresAt, &t.RefreshExpiresAt,
		&t.RotatedAt, &t.RevokedAt, &t.CreatedAt, &t.LastUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecompOAuthToken{}, ErrNotFound
	}
	return t, err
}

func (s *PG) GetRecompOAuthTokenByAccessHash(ctx context.Context, hash string) (RecompOAuthToken, error) {
	return scanRecompToken(s.pool.QueryRow(ctx, `
		SELECT id, family, client_id, account_id, core_session_id, scopes, access_hash, refresh_hash,
		       access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at
		FROM recomp_oauth_tokens WHERE access_hash=$1`, hash))
}

func (s *PG) GetRecompOAuthTokenByRefreshHash(ctx context.Context, hash string) (RecompOAuthToken, error) {
	return scanRecompToken(s.pool.QueryRow(ctx, `
		SELECT id, family, client_id, account_id, core_session_id, scopes, access_hash, refresh_hash,
		       access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at
		FROM recomp_oauth_tokens WHERE refresh_hash=$1`, hash))
}

func (s *PG) RotateRecompOAuthToken(ctx context.Context, oldID string, next RecompOAuthToken) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var family string
	var rotatedAt, revokedAt *time.Time
	err = tx.QueryRow(ctx, `SELECT family, rotated_at, revoked_at FROM recomp_oauth_tokens WHERE id=$1 FOR UPDATE`, oldID).Scan(&family, &rotatedAt, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if rotatedAt != nil || revokedAt != nil {
		// Refresh token replay detected: revoke the entire family.
		if _, err := tx.Exec(ctx, `UPDATE recomp_oauth_tokens SET revoked_at=COALESCE(revoked_at, now()) WHERE family=$1`, family); err != nil {
			return false, err
		}
		return true, tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE recomp_oauth_tokens SET rotated_at=now() WHERE id=$1`, oldID); err != nil {
		return false, err
	}
	if next.Scopes == nil {
		next.Scopes = []string{}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO recomp_oauth_tokens (id, family, client_id, account_id, core_session_id, scopes, access_hash, refresh_hash, access_expires_at, refresh_expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		next.ID, family, next.ClientID, next.AccountID, next.CoreSessionID, next.Scopes, next.AccessHash, next.RefreshHash, next.AccessExpiresAt, next.RefreshExpiresAt); err != nil {
		return false, err
	}
	return false, tx.Commit(ctx)
}

func (s *PG) RevokeRecompOAuthTokenFamily(ctx context.Context, family string) error {
	_, err := s.pool.Exec(ctx, `UPDATE recomp_oauth_tokens SET revoked_at=COALESCE(revoked_at, now()) WHERE family=$1`, family)
	return err
}

func (s *PG) RevokeRecompOAuthTokensForAccount(ctx context.Context, accountID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE recomp_oauth_tokens SET revoked_at=COALESCE(revoked_at, now()) WHERE account_id=$1`, accountID)
	return err
}

func (s *PG) TouchRecompOAuthToken(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE recomp_oauth_tokens SET last_used_at=now() WHERE id=$1`, id)
	return err
}

// --- Memory implementation ---

func (m *Memory) UpsertRecompClient(_ context.Context, c RecompClient) (RecompClient, error) {
	c, err := normalizeRecompClient(c)
	if err != nil {
		return RecompClient{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recompClients == nil {
		m.recompClients = map[string]RecompClient{}
	}
	for id, existing := range m.recompClients {
		if id != c.ClientID && existing.Slug == c.Slug {
			return RecompClient{}, fmt.Errorf("%w: slug already in use", ErrInvalid)
		}
	}
	now := time.Now().UTC()
	if prev, ok := m.recompClients[c.ClientID]; ok {
		c.CreatedAt = prev.CreatedAt
	} else {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	m.recompClients[c.ClientID] = cloneRecompClient(c)
	return cloneRecompClient(c), nil
}

func cloneRecompClient(c RecompClient) RecompClient {
	c.RedirectSchemes = slices.Clone(c.RedirectSchemes)
	c.AllowedScopes = slices.Clone(c.AllowedScopes)
	c.OSes = slices.Clone(c.OSes)
	return c
}

func (m *Memory) GetRecompClient(_ context.Context, clientID string) (RecompClient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.recompClients[strings.ToLower(strings.TrimSpace(clientID))]
	if !ok {
		return RecompClient{}, ErrNotFound
	}
	return cloneRecompClient(c), nil
}

func (m *Memory) ListRecompClients(_ context.Context) ([]RecompClient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]RecompClient, 0, len(m.recompClients))
	for _, c := range m.recompClients {
		out = append(out, cloneRecompClient(c))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DisplayName != out[j].DisplayName {
			return out[i].DisplayName < out[j].DisplayName
		}
		return out[i].ClientID < out[j].ClientID
	})
	return out, nil
}

func (m *Memory) SetRecompClientStatus(_ context.Context, clientID, status string) error {
	if status != "active" && status != "suspended" {
		return fmt.Errorf("%w: status must be active or suspended", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := strings.ToLower(strings.TrimSpace(clientID))
	c, ok := m.recompClients[key]
	if !ok {
		return ErrNotFound
	}
	c.Status = status
	c.UpdatedAt = time.Now().UTC()
	m.recompClients[key] = c
	return nil
}

func (m *Memory) UpsertTitleRecomp(_ context.Context, tr TitleRecomp) error {
	tr.ClientID = strings.ToLower(strings.TrimSpace(tr.ClientID))
	if tr.RequestID <= 0 || tr.ClientID == "" {
		return fmt.Errorf("%w: request_id and client_id required", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	foundReq := false
	for _, r := range m.requests {
		if r.ID == tr.RequestID {
			foundReq = true
			break
		}
	}
	if !foundReq {
		return ErrNotFound
	}
	if _, ok := m.recompClients[tr.ClientID]; !ok {
		return ErrNotFound
	}
	tr.TargetVersion = strings.TrimSpace(tr.TargetVersion)
	tr.Notes = strings.TrimSpace(tr.Notes)
	if tr.CreatedAt.IsZero() {
		tr.CreatedAt = time.Now().UTC()
	}
	for i := range m.titleRecomps {
		if m.titleRecomps[i].RequestID == tr.RequestID && m.titleRecomps[i].ClientID == tr.ClientID {
			m.titleRecomps[i].TargetVersion = tr.TargetVersion
			m.titleRecomps[i].Notes = tr.Notes
			return nil
		}
	}
	m.titleRecomps = append(m.titleRecomps, tr)
	return nil
}

func (m *Memory) DeleteTitleRecomp(_ context.Context, requestID int64, clientID string) error {
	clientID = strings.ToLower(strings.TrimSpace(clientID))
	m.mu.Lock()
	defer m.mu.Unlock()
	m.titleRecomps = slices.DeleteFunc(m.titleRecomps, func(tr TitleRecomp) bool {
		return tr.RequestID == requestID && tr.ClientID == clientID
	})
	return nil
}

func (m *Memory) ListTitleRecomps(_ context.Context) ([]TitleRecomp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := slices.Clone(m.titleRecomps)
	sort.Slice(out, func(i, j int) bool {
		if out[i].RequestID != out[j].RequestID {
			return out[i].RequestID < out[j].RequestID
		}
		return out[i].ClientID < out[j].ClientID
	})
	return out, nil
}

func cloneRecompToken(t RecompOAuthToken) RecompOAuthToken {
	t.Scopes = slices.Clone(t.Scopes)
	if t.RotatedAt != nil {
		cp := *t.RotatedAt
		t.RotatedAt = &cp
	}
	if t.RevokedAt != nil {
		cp := *t.RevokedAt
		t.RevokedAt = &cp
	}
	return t
}

func (m *Memory) CreateRecompOAuthToken(_ context.Context, tok RecompOAuthToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recompTokens == nil {
		m.recompTokens = map[string]RecompOAuthToken{}
	}
	now := time.Now().UTC()
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = now
	}
	if tok.LastUsedAt.IsZero() {
		tok.LastUsedAt = now
	}
	m.recompTokens[tok.ID] = cloneRecompToken(tok)
	return nil
}

func (m *Memory) GetRecompOAuthTokenByAccessHash(_ context.Context, hash string) (RecompOAuthToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.recompTokens {
		if t.AccessHash == hash {
			return cloneRecompToken(t), nil
		}
	}
	return RecompOAuthToken{}, ErrNotFound
}

func (m *Memory) GetRecompOAuthTokenByRefreshHash(_ context.Context, hash string) (RecompOAuthToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.recompTokens {
		if t.RefreshHash == hash {
			return cloneRecompToken(t), nil
		}
	}
	return RecompOAuthToken{}, ErrNotFound
}

func (m *Memory) RotateRecompOAuthToken(_ context.Context, oldID string, next RecompOAuthToken) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.recompTokens[oldID]
	if !ok {
		return false, ErrNotFound
	}
	now := time.Now().UTC()
	if old.RotatedAt != nil || old.RevokedAt != nil {
		for id, t := range m.recompTokens {
			if t.Family == old.Family && t.RevokedAt == nil {
				cp := now
				t.RevokedAt = &cp
				m.recompTokens[id] = t
			}
		}
		return true, nil
	}
	cp := now
	old.RotatedAt = &cp
	m.recompTokens[oldID] = old
	next.Family = old.Family
	if next.CreatedAt.IsZero() {
		next.CreatedAt = now
	}
	if next.LastUsedAt.IsZero() {
		next.LastUsedAt = now
	}
	m.recompTokens[next.ID] = cloneRecompToken(next)
	return false, nil
}

func (m *Memory) RevokeRecompOAuthTokenFamily(_ context.Context, family string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for id, t := range m.recompTokens {
		if t.Family == family && t.RevokedAt == nil {
			cp := now
			t.RevokedAt = &cp
			m.recompTokens[id] = t
		}
	}
	return nil
}

func (m *Memory) RevokeRecompOAuthTokensForAccount(_ context.Context, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for id, t := range m.recompTokens {
		if t.AccountID == accountID && t.RevokedAt == nil {
			cp := now
			t.RevokedAt = &cp
			m.recompTokens[id] = t
		}
	}
	return nil
}

func (m *Memory) TouchRecompOAuthToken(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.recompTokens[id]; ok {
		t.LastUsedAt = time.Now().UTC()
		m.recompTokens[id] = t
	}
	return nil
}
