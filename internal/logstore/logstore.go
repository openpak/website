// Package logstore is the Postgres side of the service logs: the host
// collector (cmd/openpak-logd) ships every service's output here, one
// partition per UTC day, and /admin/logs reads it back. Partitions older than
// Keep days are dropped whole, which is the retention. The same lines are also
// kept as day files on the host (docs/logs.md).
package logstore

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Keep is the default number of UTC days kept in the Postgres logs database.
// Longer history (90 days) lives in gzipped per-service day files on the host.
const Keep = 14

// DefaultMaxBytes is the default hard storage ceiling (5 GiB) for the logs
// database. When exceeded, Maintain drops the oldest partitions (never today
// or yesterday) until back under budget.
const DefaultMaxBytes int64 = 5 << 30

// Options configures retention and size bounds for a Store.
type Options struct {
	// KeepDays is how many days of partitions to keep. Zero defaults to Keep (14).
	KeepDays int
	// MaxBytes is the hard ceiling on pg_database_size(current_database()).
	// Zero defaults to DefaultMaxBytes (5 GiB); negative disables the cap.
	MaxBytes int64
	// Log receives warnings when the byte cap drops partitions early. Optional.
	Log *slog.Logger
}

// Levels, as stored.
const (
	Debug = iota
	Info
	Warn
	Error
)

var LevelNames = [...]string{"DEBUG", "INFO", "WARN", "ERROR"}

const schema = `
CREATE TABLE IF NOT EXISTS log_lines (
  id      bigint GENERATED ALWAYS AS IDENTITY,
  ts      timestamptz NOT NULL,
  service text        NOT NULL,
  level   smallint    NOT NULL,
  msg     text        NOT NULL
) PARTITION BY RANGE (ts);
CREATE INDEX IF NOT EXISTS log_lines_service_id ON log_lines (service, id);
`

// Line is one log line.
type Line struct {
	ID      int64     `json:"id"`
	TS      time.Time `json:"ts"`
	Service string    `json:"service"`
	Level   int       `json:"level"`
	Msg     string    `json:"msg"`
}

// LevelName is the line's level as text.
func (l Line) LevelName() string { return LevelNames[min(max(l.Level, 0), Error)] }

// Store is the logs database. A small pool: the viewer and the ingest share
// three connections.
type Store struct {
	signalMu sync.Mutex
	signals  []Signal
	expires  time.Time
	pool           *pgxpool.Pool
	keepDays       int
	maxBytes       int64
	log            *slog.Logger
	mu             sync.Mutex
	parts          map[string]bool
	latest         time.Time
	latestBySource map[string]time.Time
	errors         []ServiceError
	devAnomalies   []ServiceAnomaly
	adminAnomalies []ServiceAnomaly
	seenLines      map[seenLineKey]int
	seenOrder      []seenLineKey
}

type seenLineKey struct {
	service string
	tsNano  int64
	msg     string
}

const maxSeenReplayKeys = 4096

// Open connects using the default retention (Keep days, DefaultMaxBytes cap).
func Open(ctx context.Context, url string) (*Store, error) {
	return OpenWithOptions(ctx, url, Options{})
}

// OpenWithOptions connects, creates the table and partitions, and runs retention.
func OpenWithOptions(ctx context.Context, url string, opts Options) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 3
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	keepDays := opts.KeepDays
	if keepDays <= 0 {
		keepDays = Keep
	}
	maxBytes := opts.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	} else if maxBytes < 0 {
		maxBytes = 0
	}
	s := &Store{pool: pool, keepDays: keepDays, maxBytes: maxBytes, log: opts.Log, parts: map[string]bool{}}
	if _, err := pool.Exec(ctx, schema); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.Maintain(ctx, time.Now()); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// KeepDays returns the configured partition retention window in days.
func (s *Store) KeepDays() int {
	if s == nil || s.keepDays <= 0 {
		return Keep
	}
	return s.keepDays
}

func (s *Store) Close() { s.pool.Close() }

func day(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

func partName(d time.Time) string { return "log_lines_" + d.Format("20060102") }

func (s *Store) ensure(ctx context.Context, d time.Time) error {
	d = day(d)
	n := partName(d)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.parts[n] {
		return nil
	}
	_, err := s.pool.Exec(ctx, fmt.Sprintf(
		"CREATE TABLE IF NOT EXISTS %s PARTITION OF log_lines FOR VALUES FROM ('%s') TO ('%s')",
		n, d.Format("2006-01-02"), d.Add(24*time.Hour).Format("2006-01-02")))
	if err == nil {
		s.parts[n] = true
	}
	return err
}

var partRe = regexp.MustCompile(`^log_lines_(\d{8})$`)

// Maintain makes today's and the next two days' partitions and drops those
// older than Keep days. Run at start and every few hours.
func (s *Store) Maintain(ctx context.Context, now time.Time) error {
	for i := range 3 {
		if err := s.ensure(ctx, now.AddDate(0, 0, i)); err != nil {
			return err
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT c.relname FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent
		WHERE p.relname = 'log_lines'`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	before := day(now).AddDate(0, 0, -s.KeepDays())
	for _, n := range names {
		m := partRe.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		d, err := time.Parse("20060102", m[1])
		if err != nil || !d.Before(before) {
			continue
		}
		if _, err := s.pool.Exec(ctx, "DROP TABLE "+pgx.Identifier{n}.Sanitize()); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.parts, n)
		s.mu.Unlock()
	}
	if s.maxBytes > 0 {
		if err := s.enforceSizeCap(ctx, now); err != nil {
			return err
		}
	}
	return nil
}

type partitionSize struct {
	name  string
	day   time.Time
	bytes int64
}

func (s *Store) enforceSizeCap(ctx context.Context, now time.Time) error {
	var dbBytes int64
	if err := s.pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&dbBytes); err != nil {
		return err
	}
	if dbBytes <= s.maxBytes {
		return nil
	}
	rows, err := s.pool.Query(ctx, `SELECT c.relname, pg_total_relation_size(c.oid)
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		WHERE p.relname = 'log_lines'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var parts []partitionSize
	for rows.Next() {
		var name string
		var sz int64
		if err := rows.Scan(&name, &sz); err != nil {
			return err
		}
		m := partRe.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		d, err := time.Parse("20060102", m[1])
		if err != nil {
			continue
		}
		parts = append(parts, partitionSize{name: name, day: d, bytes: sz})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Never drop today or yesterday so active triage always has 24-48h.
	minKeepDay := day(now).AddDate(0, 0, -1)
	toDrop := partitionsToDropForCap(parts, dbBytes, s.maxBytes, minKeepDay)
	for _, n := range toDrop {
		if _, err := s.pool.Exec(ctx, "DROP TABLE "+pgx.Identifier{n}.Sanitize()); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.parts, n)
		s.mu.Unlock()
		if s.log != nil {
			s.log.Warn("logs size cap dropped partition early", "partition", n, "db_bytes", dbBytes, "max_bytes", s.maxBytes)
		}
	}
	return nil
}

// partitionsToDropForCap picks the oldest partitions strictly older than minKeepDay
// to drop until dbBytes is at or below maxBytes.
func partitionsToDropForCap(parts []partitionSize, dbBytes, maxBytes int64, minKeepDay time.Time) []string {
	if maxBytes <= 0 || dbBytes <= maxBytes {
		return nil
	}
	sorted := append([]partitionSize(nil), parts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].day.Before(sorted[j].day) })
	var drop []string
	remaining := dbBytes
	for _, p := range sorted {
		if remaining <= maxBytes {
			break
		}
		if !p.day.Before(minKeepDay) {
			continue
		}
		drop = append(drop, p.name)
		remaining -= p.bytes
	}
	return drop
}

// Ingest stores a batch. Partitions for the lines' days are made first.
func (s *Store) Ingest(ctx context.Context, lines []Line) error {
	for _, l := range lines {
		if err := s.ensure(ctx, l.TS); err != nil {
			return err
		}
	}
	var latest time.Time
	bySource := make(map[string]time.Time, 2)
	rows := make([][]any, len(lines))
	for i, l := range lines {
		if l.TS.After(latest) {
			latest = l.TS
		}
		src := lineSource(l.Service)
		if l.TS.After(bySource[src]) {
			bySource[src] = l.TS
		}
		rows[i] = []any{l.TS, l.Service, int16(l.Level), l.Msg}
	}
	_, err := s.pool.CopyFrom(ctx, pgx.Identifier{"log_lines"}, []string{"ts", "service", "level", "msg"}, pgx.CopyFromRows(rows))
	if err == nil {
		s.recordCommitted(latest)
		s.recordCommittedSources(bySource)
		s.rememberErrors(lines)
	}
	return err
}

// Query selects lines of one service on one UTC day, newest first.
type Query struct {
	Service  string
	Day      time.Time
	MinLevel int    // lines at this level or above
	Text     string // case-insensitive substring of the message
	BeforeID int64  // older than this id (paging); 0 = from the newest
	AfterID  int64  // newer than this id (tail); 0 = unset
	Limit    int
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (q Query) sql() (string, []any) {
	d := day(q.Day)
	args := []any{q.Service, d, d.Add(24 * time.Hour), q.MinLevel}
	w := "service = $1 AND ts >= $2 AND ts < $3 AND level >= $4"
	if q.Text != "" {
		args = append(args, "%"+escapeLike(q.Text)+"%")
		w += fmt.Sprintf(" AND msg ILIKE $%d", len(args))
	}
	if q.BeforeID > 0 {
		args = append(args, q.BeforeID)
		w += fmt.Sprintf(" AND id < $%d", len(args))
	}
	if q.AfterID > 0 {
		args = append(args, q.AfterID)
		w += fmt.Sprintf(" AND id > $%d", len(args))
	}
	return w, args
}

// Lines runs the query. Limit is capped at 2000.
func (s *Store) Lines(ctx context.Context, q Query) ([]Line, error) {
	w, args := q.sql()
	n := min(max(q.Limit, 1), 2000)
	rows, err := s.pool.Query(ctx,
		"SELECT id, ts, service, level, msg FROM log_lines WHERE "+w+fmt.Sprintf(" ORDER BY id DESC LIMIT %d", n), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Line, error) {
		var l Line
		var lv int16
		err := r.Scan(&l.ID, &l.TS, &l.Service, &lv, &l.Msg)
		l.Level = int(lv)
		return l, err
	})
}

// Download streams one service-day, oldest first, one line each in the
// same format as the host's day file; fn gets each formatted line.
func (s *Store) Download(ctx context.Context, service string, d time.Time, fn func(string) error) error {
	d = day(d)
	rows, err := s.pool.Query(ctx,
		"SELECT ts, level, msg FROM log_lines WHERE service = $1 AND ts >= $2 AND ts < $3 ORDER BY id",
		service, d, d.Add(24*time.Hour))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ts time.Time
		var lv int16
		var msg string
		if err := rows.Scan(&ts, &lv, &msg); err != nil {
			return err
		}
		if err := fn(FormatLine(Line{TS: ts, Level: int(lv), Msg: msg})); err != nil {
			return err
		}
	}
	return rows.Err()
}

// FormatLine is the day-file line format.
func FormatLine(l Line) string {
	return l.TS.UTC().Format("2006-01-02T15:04:05.000Z") + " " + l.LevelName() + " " + l.Msg
}

// ServiceCount is a service's line and error count for a day.
type ServiceCount struct {
	Service       string
	Lines, Errors int
}

// Services lists the services that logged on the day.
func (s *Store) Services(ctx context.Context, d time.Time) ([]ServiceCount, error) {
	d = day(d)
	rows, err := s.pool.Query(ctx,
		`SELECT service, count(*), count(*) FILTER (WHERE level >= 3) FROM log_lines
		 WHERE ts >= $1 AND ts < $2 GROUP BY service ORDER BY service`, d, d.Add(24*time.Hour))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ServiceCount, error) {
		var c ServiceCount
		err := r.Scan(&c.Service, &c.Lines, &c.Errors)
		return c, err
	})
}

// lineSource returns the source prefix before the first '/' (e.g. "statusbox"),
// or "" for unprefixed (primary host) services.
func lineSource(service string) string {
	if i := strings.IndexByte(service, '/'); i > 0 {
		return service[:i]
	}
	return ""
}

func normalizeSource(source string) string {
	return strings.TrimSuffix(strings.TrimSpace(source), "/")
}

// Only successful COPY calls advance the local freshness watermark. Replays
// of older batches and clock skew must not mask a stalled collector.
func (s *Store) recordCommitted(ts time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ts.After(s.latest) && !ts.After(time.Now()) {
		s.latest = ts
	}
}

func (s *Store) recordCommittedSources(bySource map[string]time.Time) {
	if len(bySource) == 0 {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latestBySource == nil {
		s.latestBySource = make(map[string]time.Time, len(bySource))
	}
	for src, ts := range bySource {
		if ts.After(s.latestBySource[src]) && !ts.After(now) {
			s.latestBySource[src] = ts
		}
	}
}

// RecentCommit reports the latest successful local batch. A cold or stale
// process must still query the database in case another replica is ingesting.
func (s *Store) RecentCommit(maxAge time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	age := time.Since(s.latest)
	return !s.latest.IsZero() && age >= 0 && age <= maxAge
}

// RecentCommitSource reports whether a recent local batch was committed for the
// named source prefix ("" for unprefixed primary services, "statusbox" for
// "statusbox/*" services).
func (s *Store) RecentCommitSource(source string, maxAge time.Duration) bool {
	source = normalizeSource(source)
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := s.latestBySource[source]
	age := time.Since(ts)
	return !ts.IsZero() && age >= 0 && age <= maxAge
}

// Newest is the timestamp of the newest stored line from the last day; zero when there is none.
func (s *Store) Newest(ctx context.Context) (time.Time, error) {
	var ts *time.Time
	err := s.pool.QueryRow(ctx, "SELECT max(ts) FROM log_lines WHERE ts > now() - interval '1 day' AND ts <= now()").Scan(&ts)
	if err != nil || ts == nil {
		return time.Time{}, err
	}
	return *ts, nil
}

// NewestSource is the timestamp of the newest stored line from the last day for
// the named source prefix ("" for unprefixed primary services, e.g. "statusbox"
// for "statusbox/*" services); zero when there is none.
func (s *Store) NewestSource(ctx context.Context, source string) (time.Time, error) {
	source = normalizeSource(source)
	var ts *time.Time
	var err error
	if source == "" {
		err = s.pool.QueryRow(ctx,
			"SELECT max(ts) FROM log_lines WHERE ts > now() - interval '1 day' AND ts <= now() AND position('/' in service) = 0").Scan(&ts)
	} else {
		err = s.pool.QueryRow(ctx,
			"SELECT max(ts) FROM log_lines WHERE ts > now() - interval '1 day' AND ts <= now() AND service LIKE $1",
			escapeLike(source)+"/%").Scan(&ts)
	}
	if err != nil || ts == nil {
		return time.Time{}, err
	}
	return *ts, nil
}

// Keep a bounded summary of committed errors. Never copy free text into Community.
type ServiceError struct {
	Service string
	At      time.Time
	Count   int
}

func (s *Store) rememberErrors(lines []Line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batchCounts := make(map[seenLineKey]int, len(lines))
	for _, l := range lines {
		ts := l.TS.UTC()
		key := seenLineKey{service: l.Service, tsNano: ts.UnixNano(), msg: l.Msg}
		batchCounts[key]++
		if batchCounts[key] <= s.seenLines[key] {
			continue
		}
		if isAnomalyMarker(l.Msg) {
			if anom, ok := ParseAnomaly(l.Service, l.Msg); ok {
				s.addAnomalyLocked(anom, ts)
			}
			continue
		}
		if l.Level < Error {
			continue
		}
		s.addErrorLocked(l.Service, ts)
	}
	for key, n := range batchCounts {
		if n > s.seenLines[key] {
			s.recordSeenLocked(key, n)
		}
	}
}

func (s *Store) recordSeenLocked(key seenLineKey, count int) {
	if s.seenLines == nil {
		s.seenLines = make(map[seenLineKey]int)
	}
	if _, exists := s.seenLines[key]; !exists {
		if len(s.seenOrder) >= maxSeenReplayKeys {
			evict := s.seenOrder[0]
			s.seenOrder = s.seenOrder[1:]
			delete(s.seenLines, evict)
		}
		s.seenOrder = append(s.seenOrder, key)
	}
	s.seenLines[key] = count
}

func (s *Store) addErrorLocked(service string, ts time.Time) {
	minute := ts.UTC().Truncate(time.Minute)
	i := len(s.errors) - 1
	for ; i >= 0; i-- {
		e := &s.errors[i]
		if e.Service == service && e.At.UTC().Truncate(time.Minute).Equal(minute) {
			e.Count++
			if ts.After(e.At) {
				e.At = ts
			}
			return
		}
	}
	s.errors = append(s.errors, ServiceError{Service: service, At: ts, Count: 1})
	if len(s.errors) > 100 {
		s.errors = s.errors[1:]
	}
}

func (s *Store) addAnomalyLocked(anom ServiceAnomaly, ts time.Time) {
	dst := &s.devAnomalies
	if anom.Audience == AudienceAdmin {
		dst = &s.adminAnomalies
	}
	minute := ts.UTC().Truncate(time.Minute)
	for i := len(*dst) - 1; i >= 0; i-- {
		b := &(*dst)[i]
		if b.Service == anom.Service && b.Code == anom.Code && b.Severity == anom.Severity && b.Audience == anom.Audience &&
			b.At.UTC().Truncate(time.Minute).Equal(minute) {
			b.Count++
			if ts.After(b.At) {
				b.At = ts
			}
			return
		}
	}
	anom.At = ts
	anom.Count = 1
	*dst = append(*dst, anom)
	if len(*dst) > maxAnomalyBucketsPerAudience {
		*dst = (*dst)[1:]
	}
}

func (s *Store) RecentErrors() []ServiceError {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ServiceError(nil), s.errors...)
}

func (s *Store) RecentAnomalies(includeAdmin bool) []ServiceAnomaly {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.devAnomalies)
	if includeAdmin {
		n += len(s.adminAnomalies)
	}
	out := make([]ServiceAnomaly, 0, n)
	out = append(out, s.devAnomalies...)
	if includeAdmin {
		out = append(out, s.adminAnomalies...)
	}
	return out
}
