package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	for _, c := range []struct{ in, notWant string }{
		{"login ok password=hunter2 user=a", "hunter2"},
		{`body {"token":"abc.def"}`, "abc.def"},
		{"Authorization: Bearer abcdefghijkl1234", "abcdefghijkl1234"},
		{"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sig_nature-1 end", "eyJhbGci"},
		{"cookie=session=abcd1234 x", "abcd1234"},
		{"-----BEGIN PRIVATE KEY----- MIIE", "MIIE"},
		{"internal_key=zzz999", "zzz999"},
	} {
		if got := redact(c.in); strings.Contains(got, c.notWant) {
			t.Errorf("redact(%q) = %q still holds %q", c.in, got, c.notWant)
		}
	}
	if got := redact("GET /v1/x -> 200 12ms"); got != "GET /v1/x -> 200 12ms" {
		t.Errorf("plain line changed: %q", got)
	}
}

func TestClassify(t *testing.T) {
	for in, want := range map[string]int{
		"2026/11/03 listening on :20000": levelInfo,
		"level=ERROR msg=boom":           levelError,
		"panic: nil pointer":             levelError,
		"level=warn msg=slow":            levelWarn,
		"dial tcp: connection refused":   levelWarn,
		"[nx-baas] TLS hello sni=x":      levelInfo,
		`{"level":"error","msg":"x"}`:                                                            levelError,
		"GET /a -> 500 3ms":                                                                      levelInfo,
		"2026/12/15 09:30:01 [ANOMALY] code=mhgu_health_bridge_refused sev=error audience=dev":   levelError,
		"05:50:33.061 [WRN] [Account] [t6] [ANOMALY] code=photon_presence_bad_request sev=warn audience=dev": levelWarn,
		"2026/12/15 09:30:01 [ANOMALY] code=splat3_ugc_commit_rejected sev=warn audience=dev":    levelWarn,
		"05:50:33.061 [WRN] [Account] [t6] Room presence publish failed: HTTP 400":               levelWarn,
		"05:50:33.061 [DBG] [MasterServer] [t6] ping":                                            levelDebug,
		"Flow 5753 (TCP connection (spliced)): ERROR on epoll_ctl()":                             levelDebug,
	} {
		if got := classify(in); got != want {
			t.Errorf("classify(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseJournal(t *testing.T) {
	line := `{"__CURSOR":"c1","__REALTIME_TIMESTAMP":"1793739280900755","_SYSTEMD_USER_UNIT":"openpak-account.service","MESSAGE":"hello\tworld token=abc123"}`
	e, cur, ok := parseJournal([]byte(line))
	if !ok || cur != "c1" || e.Service != "openpak-account" || strings.Contains(e.Msg, "abc123") {
		t.Fatalf("got %+v %q %v", e, cur, ok)
	}
	if e.TS.Format("2006-01-02") != "2026-11-03" {
		t.Errorf("day %v", e.TS)
	}
	hash := `{"__CURSOR":"c2","_SYSTEMD_USER_UNIT":"7fe5165c4a791a305ad9e999077d81d2b7f5bb01c998c3112e7a1b2c3d4e5f60.service","MESSAGE":"x"}`
	if _, cur, ok := parseJournal([]byte(hash)); ok || cur != "c2" {
		t.Errorf("hash unit kept")
	}
	evil := `{"__CURSOR":"c3","_SYSTEMD_USER_UNIT":"../../etc.service","MESSAGE":"x"}`
	if e, _, _ := parseJournal([]byte(evil)); strings.Contains(e.Service, "/") {
		t.Errorf("path in service %q", e.Service)
	}
	for _, scope := range []string{"init.scope", "podman-995322.scope", "run-p2788-i712.scope"} {
		raw := `{"__CURSOR":"c4","_SYSTEMD_USER_UNIT":"` + scope + `","MESSAGE":"x"}`
		if _, cur, ok := parseJournal([]byte(raw)); ok || cur != "c4" {
			t.Errorf("scope unit %q should be skipped while preserving cursor (ok=%v cur=%q)", scope, ok, cur)
		}
	}
}

func TestStallTimeoutConfig(t *testing.T) {
	if got := parseDurationAllowZero("", 10*time.Minute); got != 10*time.Minute {
		t.Errorf("empty = %v", got)
	}
	if got := parseDurationAllowZero("0", 10*time.Minute); got != 0 {
		t.Errorf("0 = %v", got)
	}
	if got := parseDurationAllowZero("0s", 10*time.Minute); got != 0 {
		t.Errorf("0s = %v", got)
	}
	if got := parseDurationAllowZero("5m", 10*time.Minute); got != 5*time.Minute {
		t.Errorf("5m = %v", got)
	}
	if got := parseDurationAllowZero("-1m", 10*time.Minute); got != 10*time.Minute {
		t.Errorf("negative = %v", got)
	}
	if !usesUserJournalFlag([]string{"--user"}) {
		t.Error("expected --user detected")
	}
	if usesUserJournalFlag([]string{"_UID=1001"}) {
		t.Error("unexpected --user detection for _UID=1001")
	}
}

func TestAppendAndPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	mk := func(day time.Time) entry { return entry{TS: day, Service: "svc", Level: levelInfo, Msg: "m"} }
	days := []int{0, 1, 3, 100}
	var es []entry
	for _, d := range days {
		es = append(es, mk(now.AddDate(0, 0, -d)))
	}
	if err := appendFiles(dir, es); err != nil {
		t.Fatal(err)
	}
	if err := prune(t.Context(), config{Dir: dir, KeepDays: 90, GzipAfter: 2}, now); err != nil {
		t.Fatal(err)
	}
	has := func(n string) bool { _, err := os.Stat(filepath.Join(dir, "svc", n)); return err == nil }
	if !has("2026-11-03.log") || !has("2026-11-02.log") || !has("2026-10-31.log.gz") || has("2026-10-31.log") {
		t.Errorf("unexpected layout")
	}
	if has("2025-07-25.log") || has("2025-07-25.log.gz") {
		t.Errorf("old file kept")
	}
}

func TestDBRateLimiterProtectsWarnAndAnomaly(t *testing.T) {
	lim := &dbRateLimiter{
		rate:            1,
		burst:           2,
		summaryInterval: 60 * time.Second,
		services:        make(map[string]*svcBucket),
	}
	t0 := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	batch := []entry{
		{TS: t0, Service: "openpak-nx-baas", Level: levelInfo, Msg: "info 1"},
		{TS: t0, Service: "openpak-nx-baas", Level: levelInfo, Msg: "info 2"},
		{TS: t0, Service: "openpak-nx-baas", Level: levelInfo, Msg: "info 3 dropped"},
		{TS: t0, Service: "openpak-nx-baas", Level: levelWarn, Msg: "warn kept"},
		{TS: t0, Service: "openpak-nx-baas", Level: levelInfo, Msg: "[ANOMALY] code=test sev=warn audience=dev"},
	}
	got := lim.filter(batch, t0)
	if len(got) != 4 {
		t.Fatalf("got %d lines, want 4 (2 info + 1 warn + 1 anomaly)", len(got))
	}
	// 61 seconds later, next batch emits the dropped-line summary WARN.
	got2 := lim.filter([]entry{{TS: t0.Add(61 * time.Second), Service: "openpak-nx-baas", Level: levelInfo, Msg: "info ok"}}, t0.Add(61*time.Second))
	foundSummary := false
	for _, e := range got2 {
		if e.Level == levelWarn && strings.Contains(e.Msg, "rate-limited 1 info/debug lines") {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Fatalf("expected rate-limit summary warning, got %+v", got2)
	}
}

func TestAppendFilesCapped(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	cap := &fileCapTracker{maxBytes: 100}
	batch := []entry{
		{TS: now, Service: "svc", Level: levelInfo, Msg: strings.Repeat("a", 80)},
		{TS: now, Service: "svc", Level: levelInfo, Msg: "suppressed info"},
		{TS: now, Service: "svc", Level: levelError, Msg: "error still written"},
	}
	if err := appendFilesCapped(dir, batch, cap); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "svc", "2026-12-23.log"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	if strings.Contains(out, "suppressed info") {
		t.Fatalf("expected info line past cap to be suppressed: %q", out)
	}
	if !strings.Contains(out, "daily file cap") || !strings.Contains(out, "error still written") {
		t.Fatalf("expected cap marker and error line: %q", out)
	}
}
