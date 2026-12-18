package store

import (
	"context"
	"slices"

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
	if communityID == "" || authorID == "" || postID == "" {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var eventID int64
	err = tx.QueryRow(ctx, `INSERT INTO community_verse_events(community_id, author_id, post_id)
 VALUES($1, $2, $3)
 ON CONFLICT (post_id) DO UPDATE SET post_id = EXCLUDED.post_id
 RETURNING id`, communityID, authorID, postID).Scan(&eventID)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO community_verse_reads(account_id, community_id, last_event_id, updated_at)
 VALUES($1, $2, $3, now())
 ON CONFLICT (account_id, community_id) DO UPDATE
 SET last_event_id = GREATEST(community_verse_reads.last_event_id, EXCLUDED.last_event_id),
     updated_at = now()`, authorID, communityID, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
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
}

func (m *Memory) RecordVersePost(_ context.Context, communityID, authorID, postID string) error {
	if communityID == "" || authorID == "" || postID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.verseReads == nil {
		m.verseReads = map[[2]string]int64{}
	}
	var eventID int64
	for _, ev := range m.verseEvents {
		if ev.postID == postID {
			eventID = ev.id
			break
		}
	}
	if eventID == 0 {
		m.nextVerseEvID++
		eventID = m.nextVerseEvID
		m.verseEvents = append(m.verseEvents, verseEvent{
			id:          eventID,
			communityID: communityID,
			authorID:    authorID,
			postID:      postID,
		})
	}
	key := [2]string{authorID, communityID}
	if eventID > m.verseReads[key] {
		m.verseReads[key] = eventID
	}
	return nil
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
		cursor := m.verseReads[[2]string{accountID, ev.communityID}]
		if ev.id > cursor {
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
