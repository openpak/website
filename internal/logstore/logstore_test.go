package logstore

import (
	"strings"
	"testing"
	"time"
)

func TestQuerySQL(t *testing.T) {
	q := Query{Service: "a", Day: time.Date(2026, 11, 3, 15, 0, 0, 0, time.UTC), MinLevel: Warn, Text: "50%_x", BeforeID: 9}
	w, args := q.sql()
	if !strings.Contains(w, "msg ILIKE $5") || !strings.Contains(w, "id < $6") || len(args) != 6 {
		t.Fatalf("%s %v", w, args)
	}
	if args[4] != `%50\%\_x%` {
		t.Errorf("like not escaped: %v", args[4])
	}
	if !args[1].(time.Time).Equal(time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("day not truncated")
	}
}

func TestFormatLine(t *testing.T) {
	l := Line{TS: time.Date(2026, 11, 3, 1, 2, 3, 4e6, time.UTC), Level: Error, Msg: "boom"}
	if got := FormatLine(l); got != "2026-11-03T01:02:03.004Z ERROR boom" {
		t.Errorf("%q", got)
	}
}

func TestRecentCommit(t *testing.T) {
	var s Store
	if s.RecentCommit(time.Minute) {
		t.Fatal("cold store")
	}
	s.recordCommitted(time.Now().Add(time.Hour))
	s.recordCommitted(time.Now().Add(-time.Hour))
	if s.RecentCommit(time.Minute) {
		t.Fatal("future or stale batch treated as recent")
	}
	s.recordCommitted(time.Now().Add(-time.Second))
	s.recordCommitted(time.Now().Add(-time.Hour))
	if !s.RecentCommit(time.Minute) {
		t.Fatal("replay regressed watermark")
	}
}

func TestLineSource(t *testing.T) {
	for in, want := range map[string]string{
		"openpak-website":          "",
		"statusbox/openpak-status": "statusbox",
		"statusbox/a/b":            "statusbox",
		"/leading":                 "",
	} {
		if got := lineSource(in); got != want {
			t.Errorf("lineSource(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRecentCommitSource(t *testing.T) {
	var s Store
	now := time.Now()
	s.recordCommittedSources(map[string]time.Time{
		"statusbox": now.Add(-time.Second),
	})
	if s.RecentCommitSource("", time.Minute) {
		t.Fatal("statusbox commit must not mask missing primary logs")
	}
	if !s.RecentCommitSource("statusbox", time.Minute) || !s.RecentCommitSource("statusbox/", time.Minute) {
		t.Fatal("expected statusbox source to be fresh")
	}
	// Future or stale primary commit must not mark primary fresh.
	s.recordCommittedSources(map[string]time.Time{
		"": now.Add(time.Hour),
	})
	if s.RecentCommitSource("", time.Minute) {
		t.Fatal("future primary commit treated as recent")
	}
	s.recordCommittedSources(map[string]time.Time{
		"": now.Add(-time.Second),
	})
	if !s.RecentCommitSource("", time.Minute) {
		t.Fatal("expected primary source to be fresh")
	}
	// Older replay must not regress the per-source watermark.
	s.recordCommittedSources(map[string]time.Time{
		"": now.Add(-time.Hour),
	})
	if !s.RecentCommitSource("", time.Minute) {
		t.Fatal("replay regressed primary watermark")
	}
}

func TestPartitionsToDropForCap(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	parts := []partitionSize{
		{name: "log_lines_20261223", day: d(23), bytes: 4 << 30},
		{name: "log_lines_20261220", day: d(20), bytes: 2 << 30},
		{name: "log_lines_20261222", day: d(22), bytes: 4 << 30},
		{name: "log_lines_20261221", day: d(21), bytes: 3 << 30},
	}
	// Total 13 GiB, cap 9 GiB, minKeepDay = Dec 22 (never drop Dec 22 or Dec 23).
	// Should drop Dec 20 (2G -> 11G) and Dec 21 (3G -> 8G <= 9G).
	got := partitionsToDropForCap(parts, 13<<30, 9<<30, d(22))
	if len(got) != 2 || got[0] != "log_lines_20261220" || got[1] != "log_lines_20261221" {
		t.Fatalf("got %v, want [log_lines_20261220 log_lines_20261221]", got)
	}
	// Even if cap is tiny (1 GiB), Dec 22 and Dec 23 must never be dropped.
	got = partitionsToDropForCap(parts, 13<<30, 1<<30, d(22))
	if len(got) != 2 || got[0] != "log_lines_20261220" || got[1] != "log_lines_20261221" {
		t.Fatalf("protected partitions dropped: %v", got)
	}
}
