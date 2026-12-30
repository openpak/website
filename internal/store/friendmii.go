package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrFriendMiiPartnerTaken means the FriendMii partner_sub is already linked to another OpenPak account.
	ErrFriendMiiPartnerTaken = errors.New("store: friendmii account already linked")
	// ErrFriendMiiAccountTaken means the OpenPak account is already linked to a different FriendMii partner_sub.
	ErrFriendMiiAccountTaken = errors.New("store: openpak account already linked to another friendmii account")
	// ErrFriendMiiMismatch means the presented partner_sub does not match the linked FriendMii account.
	ErrFriendMiiMismatch = errors.New("store: friendmii partner_sub mismatch")
)

// FriendMiiLink ties one OpenPak account to one FriendMii account using mutual
// pairwise identifiers. Neither side stores the other's internal database ID.
type FriendMiiLink struct {
	AccountID   string
	PairwiseSub string
	PartnerSub  string
	Username    string
	ShareAvatar bool
	LinkedAt    time.Time
	UpdatedAt   time.Time
}

// PartnerWebhook is a durable outbound webhook delivery waiting in the outbox.
type PartnerWebhook struct {
	ID            int64
	EventID       string
	Partner       string
	EventType     string
	Payload       []byte
	Attempts      int
	NextAttemptAt time.Time
	LastError     string
	CreatedAt     time.Time
}

// FriendMiiStore persists 1:1 FriendMii links and partner webhook deliveries.
type FriendMiiStore interface {
	// LinkFriendMii creates or idempotently refreshes the link for the same
	// (account_id, partner_sub) pair. It returns ErrFriendMiiPartnerTaken if
	// partner_sub belongs to another OpenPak account, or ErrFriendMiiAccountTaken
	// if account_id is already linked to a different partner_sub.
	LinkFriendMii(ctx context.Context, l FriendMiiLink) error
	UpdateFriendMiiUsername(ctx context.Context, pairwiseSub, partnerSub, username string) error
	UnlinkFriendMiiByAccount(ctx context.Context, accountID string) (FriendMiiLink, error)
	UnlinkFriendMiiBySub(ctx context.Context, pairwiseSub, partnerSub string) (FriendMiiLink, error)
	FriendMiiLinkByAccount(ctx context.Context, accountID string) (FriendMiiLink, error)
	FriendMiiLinkBySub(ctx context.Context, pairwiseSub string) (FriendMiiLink, error)

	EnqueuePartnerWebhook(ctx context.Context, w PartnerWebhook) error
	DuePartnerWebhooks(ctx context.Context, partner string, now time.Time, limit int) ([]PartnerWebhook, error)
	DeletePartnerWebhook(ctx context.Context, id int64) error
	RetryPartnerWebhook(ctx context.Context, id int64, attempts int, nextAttemptAt time.Time, lastErr string) error
}

func init() {
	migrations["0045_friendmii_links"] = `
CREATE TABLE IF NOT EXISTS friendmii_links (
	account_id   text PRIMARY KEY,
	pairwise_sub text NOT NULL UNIQUE,
	partner_sub  text NOT NULL UNIQUE,
	username     text NOT NULL,
	share_avatar boolean NOT NULL DEFAULT false,
	linked_at    timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS partner_webhook_outbox (
	id              bigserial PRIMARY KEY,
	event_id        text NOT NULL UNIQUE,
	partner         text NOT NULL,
	event_type      text NOT NULL,
	payload         jsonb NOT NULL,
	attempts        int NOT NULL DEFAULT 0,
	next_attempt_at timestamptz NOT NULL DEFAULT now(),
	last_error      text NOT NULL DEFAULT '',
	created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS partner_webhook_outbox_due_idx
	ON partner_webhook_outbox (partner, next_attempt_at, id);`
}

func (s *PG) LinkFriendMii(ctx context.Context, l FriendMiiLink) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var existingPartner string
	err = tx.QueryRow(ctx, `SELECT partner_sub FROM friendmii_links WHERE account_id=$1 FOR UPDATE`, l.AccountID).Scan(&existingPartner)
	switch {
	case err == nil:
		if existingPartner != l.PartnerSub {
			return ErrFriendMiiAccountTaken
		}
		if _, err := tx.Exec(ctx,
			`UPDATE friendmii_links SET pairwise_sub=$2, username=$3, share_avatar=$4, updated_at=now() WHERE account_id=$1`,
			l.AccountID, l.PairwiseSub, l.Username, l.ShareAvatar); err != nil {
			return err
		}
		return tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO friendmii_links(account_id, pairwise_sub, partner_sub, username, share_avatar)
		 VALUES($1, $2, $3, $4, $5)`,
		l.AccountID, l.PairwiseSub, l.PartnerSub, l.Username, l.ShareAvatar)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		if pgErr.ConstraintName == "friendmii_links_pkey" || pgErr.ConstraintName == "friendmii_links_pairwise_sub_key" {
			return ErrFriendMiiAccountTaken
		}
		return ErrFriendMiiPartnerTaken
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PG) UpdateFriendMiiUsername(ctx context.Context, pairwiseSub, partnerSub, username string) error {
	var storedPartner string
	err := s.pool.QueryRow(ctx, `SELECT partner_sub FROM friendmii_links WHERE pairwise_sub=$1`, pairwiseSub).Scan(&storedPartner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if storedPartner != partnerSub {
		return ErrFriendMiiMismatch
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE friendmii_links SET username=$3, updated_at=now() WHERE pairwise_sub=$1 AND partner_sub=$2`,
		pairwiseSub, partnerSub, username)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PG) UnlinkFriendMiiByAccount(ctx context.Context, accountID string) (FriendMiiLink, error) {
	var l FriendMiiLink
	err := s.pool.QueryRow(ctx,
		`DELETE FROM friendmii_links WHERE account_id=$1
		 RETURNING account_id, pairwise_sub, partner_sub, username, share_avatar, linked_at, updated_at`,
		accountID).Scan(&l.AccountID, &l.PairwiseSub, &l.PartnerSub, &l.Username, &l.ShareAvatar, &l.LinkedAt, &l.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

func (s *PG) UnlinkFriendMiiBySub(ctx context.Context, pairwiseSub, partnerSub string) (FriendMiiLink, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return FriendMiiLink{}, err
	}
	defer tx.Rollback(ctx)
	var l FriendMiiLink
	err = tx.QueryRow(ctx,
		`SELECT account_id, pairwise_sub, partner_sub, username, share_avatar, linked_at, updated_at
		 FROM friendmii_links WHERE pairwise_sub=$1 FOR UPDATE`, pairwiseSub).
		Scan(&l.AccountID, &l.PairwiseSub, &l.PartnerSub, &l.Username, &l.ShareAvatar, &l.LinkedAt, &l.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return FriendMiiLink{}, ErrNotFound
	}
	if err != nil {
		return FriendMiiLink{}, err
	}
	if l.PartnerSub != partnerSub {
		return FriendMiiLink{}, ErrFriendMiiMismatch
	}
	if _, err := tx.Exec(ctx, `DELETE FROM friendmii_links WHERE account_id=$1`, l.AccountID); err != nil {
		return FriendMiiLink{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return FriendMiiLink{}, err
	}
	return l, nil
}

func (s *PG) FriendMiiLinkByAccount(ctx context.Context, accountID string) (FriendMiiLink, error) {
	return s.oneFriendMii(ctx, `account_id`, accountID)
}

func (s *PG) FriendMiiLinkBySub(ctx context.Context, pairwiseSub string) (FriendMiiLink, error) {
	return s.oneFriendMii(ctx, `pairwise_sub`, pairwiseSub)
}

func (s *PG) oneFriendMii(ctx context.Context, col, val string) (FriendMiiLink, error) {
	var l FriendMiiLink
	err := s.pool.QueryRow(ctx,
		`SELECT account_id, pairwise_sub, partner_sub, username, share_avatar, linked_at, updated_at
		 FROM friendmii_links WHERE `+col+`=$1`, val).
		Scan(&l.AccountID, &l.PairwiseSub, &l.PartnerSub, &l.Username, &l.ShareAvatar, &l.LinkedAt, &l.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

func (s *PG) EnqueuePartnerWebhook(ctx context.Context, w PartnerWebhook) error {
	nextAt := w.NextAttemptAt
	if nextAt.IsZero() {
		nextAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO partner_webhook_outbox(event_id, partner, event_type, payload, next_attempt_at)
		 VALUES($1, $2, $3, $4::jsonb, $5) ON CONFLICT (event_id) DO NOTHING`,
		w.EventID, w.Partner, w.EventType, string(w.Payload), nextAt)
	return err
}

func (s *PG) DuePartnerWebhooks(ctx context.Context, partner string, now time.Time, limit int) ([]PartnerWebhook, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, event_id, partner, event_type, payload, attempts, next_attempt_at, last_error, created_at
		 FROM partner_webhook_outbox
		 WHERE partner=$1 AND next_attempt_at <= $2
		 ORDER BY next_attempt_at, id LIMIT $3`, partner, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PartnerWebhook
	for rows.Next() {
		var w PartnerWebhook
		if err := rows.Scan(&w.ID, &w.EventID, &w.Partner, &w.EventType, &w.Payload, &w.Attempts, &w.NextAttemptAt, &w.LastError, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *PG) DeletePartnerWebhook(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM partner_webhook_outbox WHERE id=$1`, id)
	return err
}

func (s *PG) RetryPartnerWebhook(ctx context.Context, id int64, attempts int, nextAttemptAt time.Time, lastErr string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE partner_webhook_outbox SET attempts=$2, next_attempt_at=$3, last_error=$4 WHERE id=$1`,
		id, attempts, nextAttemptAt, lastErr)
	return err
}

// Memory implementation for tests.

func (m *Memory) LinkFriendMii(_ context.Context, l FriendMiiLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.friendmii == nil {
		m.friendmii = map[string]FriendMiiLink{}
	}
	if prior, ok := m.friendmii[l.AccountID]; ok {
		if prior.PartnerSub != l.PartnerSub {
			return ErrFriendMiiAccountTaken
		}
		now := time.Now().UTC()
		l.LinkedAt = prior.LinkedAt
		l.UpdatedAt = now
		m.friendmii[l.AccountID] = l
		return nil
	}
	for acct, e := range m.friendmii {
		if acct != l.AccountID && e.PartnerSub == l.PartnerSub {
			return ErrFriendMiiPartnerTaken
		}
	}
	now := time.Now().UTC()
	l.LinkedAt = now
	l.UpdatedAt = now
	m.friendmii[l.AccountID] = l
	return nil
}

func (m *Memory) UpdateFriendMiiUsername(_ context.Context, pairwiseSub, partnerSub, username string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for acct, l := range m.friendmii {
		if l.PairwiseSub == pairwiseSub {
			if l.PartnerSub != partnerSub {
				return ErrFriendMiiMismatch
			}
			l.Username = username
			l.UpdatedAt = time.Now().UTC()
			m.friendmii[acct] = l
			return nil
		}
	}
	return ErrNotFound
}

func (m *Memory) UnlinkFriendMiiByAccount(_ context.Context, accountID string) (FriendMiiLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.friendmii[accountID]
	if !ok {
		return FriendMiiLink{}, ErrNotFound
	}
	delete(m.friendmii, accountID)
	return l, nil
}

func (m *Memory) UnlinkFriendMiiBySub(_ context.Context, pairwiseSub, partnerSub string) (FriendMiiLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for acct, l := range m.friendmii {
		if l.PairwiseSub == pairwiseSub {
			if l.PartnerSub != partnerSub {
				return FriendMiiLink{}, ErrFriendMiiMismatch
			}
			delete(m.friendmii, acct)
			return l, nil
		}
	}
	return FriendMiiLink{}, ErrNotFound
}

func (m *Memory) FriendMiiLinkByAccount(_ context.Context, accountID string) (FriendMiiLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.friendmii[accountID]; ok {
		return l, nil
	}
	return FriendMiiLink{}, ErrNotFound
}

func (m *Memory) FriendMiiLinkBySub(_ context.Context, pairwiseSub string) (FriendMiiLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.friendmii {
		if l.PairwiseSub == pairwiseSub {
			return l, nil
		}
	}
	return FriendMiiLink{}, ErrNotFound
}

func (m *Memory) EnqueuePartnerWebhook(_ context.Context, w PartnerWebhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.partnerWebhooks {
		if existing.EventID == w.EventID {
			return nil
		}
	}
	m.partnerWebhookSeq++
	w.ID = m.partnerWebhookSeq
	now := time.Now().UTC()
	if w.CreatedAt.IsZero() {
		w.CreatedAt = now
	}
	if w.NextAttemptAt.IsZero() {
		w.NextAttemptAt = now
	}
	w.Payload = slices.Clone(w.Payload)
	m.partnerWebhooks = append(m.partnerWebhooks, w)
	return nil
}

func (m *Memory) DuePartnerWebhooks(_ context.Context, partner string, now time.Time, limit int) ([]PartnerWebhook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 20
	}
	var out []PartnerWebhook
	for _, w := range m.partnerWebhooks {
		if w.Partner == partner && !w.NextAttemptAt.After(now) {
			cp := w
			cp.Payload = slices.Clone(w.Payload)
			out = append(out, cp)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *Memory) DeletePartnerWebhook(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.partnerWebhooks = slices.DeleteFunc(m.partnerWebhooks, func(w PartnerWebhook) bool { return w.ID == id })
	return nil
}

func (m *Memory) RetryPartnerWebhook(_ context.Context, id int64, attempts int, nextAttemptAt time.Time, lastErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.partnerWebhooks {
		if m.partnerWebhooks[i].ID == id {
			m.partnerWebhooks[i].Attempts = attempts
			m.partnerWebhooks[i].NextAttemptAt = nextAttemptAt
			m.partnerWebhooks[i].LastError = lastErr
			return nil
		}
	}
	return nil
}
