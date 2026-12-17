package store

import (
	"context"
	"slices"
	"time"
)

func init() {
	migrations["0033_private_mentions"] = `ALTER TABLE verse_mentions ADD COLUMN source text NOT NULL DEFAULT '' CHECK (source IN ('','dm','group'));`

	migrations["0032_verse_mentions"] = `
 CREATE TABLE verse_mentions (
 seq bigserial PRIMARY KEY, owner text NOT NULL,author text NOT NULL,
 community text NOT NULL,channel text NOT NULL,game bigint NOT NULL,
 root text NOT NULL,post text NOT NULL,seen boolean NOT NULL DEFAULT false,
 created timestamptz NOT NULL DEFAULT now(), UNIQUE(owner,post)
 );
 CREATE INDEX mention_owner ON verse_mentions(owner,seq DESC);
 CREATE INDEX mention_author ON verse_mentions(author);
 CREATE INDEX mention_expiry ON verse_mentions(created);`
}

// No text, media or handle snapshots. A reference is never proof of access.
type Mention struct {
	Owner, Author, Community, Channel, Root, Post, Source string
	Game                                                  int64
	Seen                                                  bool
	Created                                               time.Time
}

const MentionPage = 10

func (s *PG) AddMention(ctx context.Context, r Mention) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO verse_mentions(owner,author,community,channel,game,root,post,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(owner,post) DO NOTHING`, r.Owner, r.Author, r.Community, r.Channel, r.Game, r.Root, r.Post, r.Source)
	return err
}
func (s *PG) Mentions(ctx context.Context, id string, offset int, unread, private bool) ([]Mention, error) {
	rows, err := s.pool.Query(ctx, `SELECT author,community,channel,game,root,post,seen,created,source FROM verse_mentions WHERE owner=$1 AND created>now()-interval '720 hours' AND (NOT $2 OR NOT seen) AND ($5 OR source='') ORDER BY seq DESC OFFSET $3 LIMIT $4`, id, unread, offset, MentionPage+1, private)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Mention
	for rows.Next() {
		r := Mention{Owner: id}
		if err := rows.Scan(&r.Author, &r.Community, &r.Channel, &r.Game, &r.Root, &r.Post, &r.Seen, &r.Created, &r.Source); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *PG) ReadMentions(ctx context.Context, id string, posts []string) error {
	_, err := s.pool.Exec(ctx, "UPDATE verse_mentions SET seen=true WHERE owner=$1 AND post=ANY($2)", id, posts)
	return err
}
func (s *PG) PurgeMentions(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM verse_mentions WHERE created<=now()-interval '720 hours'")
	return err
}
func (m *Memory) AddMention(_ context.Context, r Mention) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.mentions {
		if r.Owner == v.Owner && r.Post == v.Post {
			return nil
		}
	}
	r.Created = time.Now().UTC()
	m.mentions = append(m.mentions, r)
	return nil
}
func (m *Memory) Mentions(_ context.Context, id string, offset int, unread, private bool) ([]Mention, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Mention
	for i := len(m.mentions) - 1; i >= 0 && len(out) <= MentionPage; i-- {
		r := m.mentions[i]
		if (!private && r.Source != "") || r.Owner != id || unread && r.Seen || time.Since(r.Created) >= 720*time.Hour {
			continue
		}
		if offset > 0 {
			offset--
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
func (m *Memory) ReadMentions(_ context.Context, id string, posts []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.mentions {
		if r.Owner == id && slices.Contains(posts, r.Post) {
			m.mentions[i].Seen = true
		}
	}
	return nil
}
