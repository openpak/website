package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func init() {
	migrations["0039_verse_channel_unreads"] = `CREATE TABLE IF NOT EXISTS community_verse_events (
	id bigserial PRIMARY KEY,
	community_id text NOT NULL,
	author_id text NOT NULL,
	post_id text NOT NULL UNIQUE,
	created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS community_verse_events_comm_id_idx
	ON community_verse_events (community_id, id DESC);
CREATE TABLE IF NOT EXISTS community_verse_reads (
	account_id text NOT NULL,
	community_id text NOT NULL,
	last_event_id bigint NOT NULL DEFAULT 0,
	updated_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (account_id, community_id)
)`
}

// VerseAuthorCount holds unread OpenVerse post/reply counts per (community, author)
// so callers can exclude blocked authors cleanly.
type VerseAuthorCount struct {
	CommunityID string
	AuthorID    string
	Count       int
}

func (s *PG) RecordVersePost(ctx context.Context, communityID, authorID, postID string) error {
	_, err := s.RecordVersePostAt(ctx, communityID, authorID, postID, time.Now().UTC())
	return err
}

func (s *PG) RecordVersePostAt(ctx context.Context, communityID, authorID, postID string, createdAt time.Time) (bool, error) {
	if communityID == "" || authorID == "" || postID == "" {
		return false, nil
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var eventID int64
	err = tx.QueryRow(ctx, `INSERT INTO community_verse_events(community_id, author_id, post_id, created_at)
 VALUES($1, $2, $3, $4)
 ON CONFLICT (post_id) DO NOTHING
 RETURNING id`, communityID, authorID, postID, createdAt).Scan(&eventID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if authorID != "pakka" && !strings.HasPrefix(authorID, "openverse:") {
		if _, err = tx.Exec(ctx, `INSERT INTO community_verse_reads(account_id, community_id, last_event_id, updated_at)
 VALUES($1, $2, $3, $4)
 ON CONFLICT (account_id, community_id) DO UPDATE
 SET last_event_id = GREATEST(community_verse_reads.last_event_id, EXCLUDED.last_event_id),
     updated_at = GREATEST(community_verse_reads.updated_at, EXCLUDED.updated_at)`, authorID, communityID, eventID, createdAt); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (s *PG) DeleteVersePost(ctx context.Context, postID string) error {
	if postID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM community_verse_events WHERE post_id = $1`, postID)
	return err
}

func (s *PG) MarkVerseRead(ctx context.Context, accountID, communityID string) error {
	if accountID == "" || communityID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO community_verse_reads(account_id, community_id, last_event_id, updated_at)
 VALUES($1, $2, coalesce((SELECT max(id) FROM community_verse_events WHERE community_id = $2), 0), now())
 ON CONFLICT (account_id, community_id) DO UPDATE
 SET last_event_id = GREATEST(community_verse_reads.last_event_id, EXCLUDED.last_event_id),
     updated_at = now()`, accountID, communityID)
	return err
}

func (s *PG) MarkAllVerseRead(ctx context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO community_verse_reads(account_id, community_id, last_event_id, updated_at)
 SELECT $1, community_id, max(id), now()
 FROM community_verse_events
 GROUP BY community_id
 ON CONFLICT (account_id, community_id) DO UPDATE
 SET last_event_id = GREATEST(community_verse_reads.last_event_id, EXCLUDED.last_event_id),
     updated_at = now()`, accountID)
	return err
}

func (s *PG) VerseUnreadByAuthor(ctx context.Context, accountID string, communityIDs []string) ([]VerseAuthorCount, error) {
	if accountID == "" || len(communityIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT e.community_id, e.author_id, count(*)::int
 FROM community_verse_events e
 LEFT JOIN community_verse_reads r ON r.account_id = $1 AND r.community_id = e.community_id
 WHERE e.community_id = ANY($2)
   AND e.author_id <> $1
   AND e.id > coalesce(r.last_event_id, 0)
   AND (r.updated_at IS NULL OR e.created_at > r.updated_at)
 GROUP BY e.community_id, e.author_id`, accountID, communityIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[VerseAuthorCount])
}

type verseEvent struct {
	id          int64
	communityID string
	authorID    string
	postID      string
	createdAt   time.Time
}

func (m *Memory) RecordVersePost(ctx context.Context, communityID, authorID, postID string) error {
	_, err := m.RecordVersePostAt(ctx, communityID, authorID, postID, time.Now().UTC())
	return err
}

func (m *Memory) RecordVersePostAt(_ context.Context, communityID, authorID, postID string, createdAt time.Time) (bool, error) {
	if communityID == "" || authorID == "" || postID == "" {
		return false, nil
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.verseReads == nil {
		m.verseReads = map[[2]string]int64{}
	}
	if m.verseReadAt == nil {
		m.verseReadAt = map[[2]string]time.Time{}
	}
	for _, ev := range m.verseEvents {
		if ev.postID == postID {
			return false, nil
		}
	}
	m.nextVerseEvID++
	eventID := m.nextVerseEvID
	m.verseEvents = append(m.verseEvents, verseEvent{
		id:          eventID,
		communityID: communityID,
		authorID:    authorID,
		postID:      postID,
		createdAt:   createdAt,
	})
	if authorID != "pakka" && !strings.HasPrefix(authorID, "openverse:") {
		key := [2]string{authorID, communityID}
		if eventID > m.verseReads[key] {
			m.verseReads[key] = eventID
		}
		if createdAt.After(m.verseReadAt[key]) {
			m.verseReadAt[key] = createdAt
		}
	}
	return true, nil
}

func (m *Memory) DeleteVersePost(_ context.Context, postID string) error {
	if postID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verseEvents = slices.DeleteFunc(m.verseEvents, func(ev verseEvent) bool {
		return ev.postID == postID
	})
	return nil
}

func (m *Memory) MarkVerseRead(_ context.Context, accountID, communityID string) error {
	if accountID == "" || communityID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.verseReads == nil {
		m.verseReads = map[[2]string]int64{}
	}
	if m.verseReadAt == nil {
		m.verseReadAt = map[[2]string]time.Time{}
	}
	now := time.Now().UTC()
	var maxID int64
	for _, ev := range m.verseEvents {
		if ev.communityID == communityID && ev.id > maxID {
			maxID = ev.id
		}
	}
	key := [2]string{accountID, communityID}
	if cur, exists := m.verseReads[key]; !exists || maxID > cur {
		m.verseReads[key] = maxID
	}
	if now.After(m.verseReadAt[key]) {
		m.verseReadAt[key] = now
	}
	return nil
}

func (m *Memory) MarkAllVerseRead(_ context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.verseReads == nil {
		m.verseReads = map[[2]string]int64{}
	}
	if m.verseReadAt == nil {
		m.verseReadAt = map[[2]string]time.Time{}
	}
	now := time.Now().UTC()
	maxByComm := map[string]int64{}
	for _, ev := range m.verseEvents {
		if ev.id > maxByComm[ev.communityID] {
			maxByComm[ev.communityID] = ev.id
		}
	}
	for comm, maxID := range maxByComm {
		key := [2]string{accountID, comm}
		if maxID > m.verseReads[key] {
			m.verseReads[key] = maxID
		}
		if now.After(m.verseReadAt[key]) {
			m.verseReadAt[key] = now
		}
	}
	return nil
}

func (m *Memory) VerseUnreadByAuthor(_ context.Context, accountID string, communityIDs []string) ([]VerseAuthorCount, error) {
	if accountID == "" || len(communityIDs) == 0 {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	wanted := make(map[string]bool, len(communityIDs))
	for _, cid := range communityIDs {
		if cid != "" {
			wanted[cid] = true
		}
	}
	type pair struct{ comm, author string }
	counts := map[pair]int{}
	for _, ev := range m.verseEvents {
		if !wanted[ev.communityID] || ev.authorID == accountID {
			continue
		}
		key := [2]string{accountID, ev.communityID}
		cursor := m.verseReads[key]
		readAt := m.verseReadAt[key]
		if ev.id > cursor && (readAt.IsZero() || ev.createdAt.After(readAt)) {
			counts[pair{ev.communityID, ev.authorID}]++
		}
	}
	out := make([]VerseAuthorCount, 0, len(counts))
	for k, cnt := range counts {
		out = append(out, VerseAuthorCount{CommunityID: k.comm, AuthorID: k.author, Count: cnt})
	}
	return out, nil
}

// VerseCommunityParticipants returns distinct account IDs that have read or posted in communityID.
func (s *PG) VerseCommunityParticipants(ctx context.Context, communityID string) ([]string, error) {
	if communityID == "" {
		return []string{}, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT account_id FROM (
		SELECT account_id FROM community_verse_reads WHERE community_id = $1
		UNION
		SELECT author_id AS account_id FROM community_verse_events WHERE community_id = $1
	) p ORDER BY account_id`, communityID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (m *Memory) VerseCommunityParticipants(_ context.Context, communityID string) ([]string, error) {
	if communityID == "" {
		return []string{}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	for k := range m.verseReads {
		if k[1] == communityID && k[0] != "" {
			seen[k[0]] = true
		}
	}
	for _, ev := range m.verseEvents {
		if ev.communityID == communityID && ev.authorID != "" {
			seen[ev.authorID] = true
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}
