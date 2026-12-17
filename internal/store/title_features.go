package store

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// TitleFeature is one tracked online/library capability for a game title (for example
// "Online Play", "Matchmaking", or "Country Flags"), paired with whether OpenPak currently
// supports it.
type TitleFeature struct {
	RequestID int64     `json:"-"`
	Label     string    `json:"label"`
	Supported bool      `json:"supported"`
	Sort      int       `json:"sort,omitempty"`
	UpdatedAt time.Time `json:"-"`
}

// TitleFeatureStore is the per-title feature checklist ledger.
type TitleFeatureStore interface {
	ListTitleFeatures(ctx context.Context) (map[int64][]TitleFeature, error)
	ReplaceTitleFeatures(ctx context.Context, requestID int64, features []TitleFeature, actor string) error
}

func init() {
	migrations["0034_title_features"] = `CREATE TABLE IF NOT EXISTS title_features (
		id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
		request_id bigint NOT NULL REFERENCES requests(id) ON DELETE CASCADE,
		label text NOT NULL,
		supported boolean NOT NULL DEFAULT false,
		sort int NOT NULL DEFAULT 0,
		updated_at timestamptz NOT NULL DEFAULT now(),
		UNIQUE (request_id, label)
	);
	CREATE INDEX IF NOT EXISTS title_features_request_idx ON title_features(request_id, sort, id);`
}

// NormalizeTitleFeatures validates and deduplicates a per-title feature checklist: blank
// labels are skipped, labels longer than 120 characters or lists over 50 items are refused,
// duplicate labels (case-insensitive) keep their first entry, and Sort is assigned cleanly.
func NormalizeTitleFeatures(in []TitleFeature) ([]TitleFeature, error) {
	if len(in) > 50 {
		return nil, fmt.Errorf("%w: at most 50 features per title", ErrInvalid)
	}
	out := make([]TitleFeature, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, f := range in {
		label := strings.TrimSpace(f.Label)
		if label == "" {
			continue
		}
		if utf8.RuneCountInString(label) > 120 {
			return nil, fmt.Errorf("%w: feature label must be at most 120 characters", ErrInvalid)
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, TitleFeature{
			Label:     label,
			Supported: f.Supported,
			Sort:      len(out),
		})
	}
	return out, nil
}

// SummarizeFeatures returns (supportedCount, totalCount, percentage 0-100).
func SummarizeFeatures(feats []TitleFeature) (done, total, progress int) {
	total = len(feats)
	if total == 0 {
		return 0, 0, 0
	}
	for _, f := range feats {
		if f.Supported {
			done++
		}
	}
	progress = int(math.Round(100 * float64(done) / float64(total)))
	return done, total, progress
}

func formatFeaturesForAudit(feats []TitleFeature) string {
	if len(feats) == 0 {
		return ""
	}
	lines := make([]string, len(feats))
	for i, f := range feats {
		mark := "[ ]"
		if f.Supported {
			mark = "[x]"
		}
		lines[i] = mark + " " + f.Label
	}
	return strings.Join(lines, "\n")
}

// ListTitleFeatures returns every title's feature checklist in one query, keyed by request ID.
func (s *PG) ListTitleFeatures(ctx context.Context) (map[int64][]TitleFeature, error) {
	rows, err := s.pool.Query(ctx, `SELECT request_id, label, supported, sort, updated_at
		FROM title_features ORDER BY request_id, sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]TitleFeature{}
	for rows.Next() {
		var f TitleFeature
		if err := rows.Scan(&f.RequestID, &f.Label, &f.Supported, &f.Sort, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out[f.RequestID] = append(out[f.RequestID], f)
	}
	return out, rows.Err()
}

// ReplaceTitleFeatures replaces one title's tracked feature checklist inside a transaction,
// records the diff in request_changes, and bumps requests.last_updated when anything changed.
func (s *PG) ReplaceTitleFeatures(ctx context.Context, requestID int64, features []TitleFeature, actor string) error {
	clean, err := NormalizeTitleFeatures(features)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var kind string
	err = tx.QueryRow(ctx, `SELECT kind FROM requests WHERE id=$1 FOR UPDATE`, requestID).Scan(&kind)
	if err == pgx.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind != "title" {
		return fmt.Errorf("%w: only titles support feature checklists", ErrInvalid)
	}
	rows, err := tx.Query(ctx, `SELECT label, supported, sort FROM title_features WHERE request_id=$1 ORDER BY sort, id`, requestID)
	if err != nil {
		return err
	}
	var existing []TitleFeature
	for rows.Next() {
		var f TitleFeature
		if err := rows.Scan(&f.Label, &f.Supported, &f.Sort); err != nil {
			rows.Close()
			return err
		}
		existing = append(existing, f)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if slices.EqualFunc(existing, clean, func(a, b TitleFeature) bool {
		return a.Label == b.Label && a.Supported == b.Supported && a.Sort == b.Sort
	}) {
		return nil
	}

	if _, err := tx.Exec(ctx, `DELETE FROM title_features WHERE request_id=$1`, requestID); err != nil {
		return err
	}
	for _, f := range clean {
		if _, err := tx.Exec(ctx, `INSERT INTO title_features(request_id, label, supported, sort) VALUES($1,$2,$3,$4)`,
			requestID, f.Label, f.Supported, f.Sort); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE requests SET last_updated=now() WHERE id=$1`, requestID); err != nil {
		return err
	}
	ch := map[string]FieldChange{
		"features": {Old: formatFeaturesForAudit(existing), New: formatFeaturesForAudit(clean)},
	}
	if err := logChange(ctx, tx, requestID, actor, "update", ch); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
