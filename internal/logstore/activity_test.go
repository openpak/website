package logstore

import (
	"fmt"
	"testing"
	"time"
)

func TestErrorSummary(t *testing.T) {
	var s Store
	now := time.Now()
	s.rememberErrors([]Line{{TS: now, Service: "test", Level: Error, Msg: "private"}, {TS: now, Service: "test", Level: Error}, {TS: now, Service: "test", Level: 0}})
	events := s.RecentErrors()
	if len(events) != 1 || events[0].Count != 2 || events[0].Service != "test" {
		t.Fatal(events)
	}
}

func TestAnomalyParsingAndEnvelopes(t *testing.T) {
	cases := []struct {
		name    string
		service string
		msg     string
		wantSev AnomalySeverity
		wantAud AnomalyAudience
	}{
		{
			name:    "raw",
			service: "openpak-photon",
			msg:     "[ANOMALY] code=photon_presence_bad_request sev=warn audience=dev",
			wantSev: SeverityWarn,
			wantAud: AudienceDev,
		},
		{
			name:    "go std log",
			service: "openpak-splatoon-3",
			msg:     "2026/12/15 09:30:01 [ANOMALY] code=splat3_ugc_commit_rejected sev=warn audience=dev",
			wantSev: SeverityWarn,
			wantAud: AudienceDev,
		},
		{
			name:    "go default slog with level",
			service: "openpak-account",
			msg:     "2026/12/15 09:30:01 WARN [ANOMALY] code=account_heartbeat_not_found_spike sev=warn audience=admin",
			wantSev: SeverityWarn,
			wantAud: AudienceAdmin,
		},
		{
			name:    "go slog text",
			service: "openpak-account",
			msg:     `time=2026-12-15T09:30:01.123Z level=WARN msg="[ANOMALY] code=account_heartbeat_not_found_spike sev=warn audience=admin"`,
			wantSev: SeverityWarn,
			wantAud: AudienceAdmin,
		},
		{
			name:    "csharp photon log",
			service: "openpak-photon",
			msg:     "05:50:33.061 [WRN] [Account] [t6] [ANOMALY] code=photon_bridge_reset sev=warn audience=dev",
			wantSev: SeverityWarn,
			wantAud: AudienceDev,
		},
		{
			name:    "rfc3339 with level",
			service: "openpak-monster-hunter-generations-ultimate",
			msg:     "2026-12-15T09:30:01.000Z ERROR [ANOMALY] code=mhgu_health_bridge_refused sev=error audience=dev",
			wantSev: SeverityError,
			wantAud: AudienceDev,
		},
		{
			name:    "bare level prefix",
			service: "openpak-monster-hunter-generations-ultimate",
			msg:     "ERROR [ANOMALY] sev=error audience=dev code=mhgu_health_bridge_refused",
			wantSev: SeverityError,
			wantAud: AudienceDev,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseAnomaly(tc.service, tc.msg)
			if !ok {
				t.Fatalf("ParseAnomaly(%q, %q) = false, want true", tc.service, tc.msg)
			}
			if got.Severity != tc.wantSev || got.Audience != tc.wantAud || got.Service != tc.service {
				t.Fatalf("got %+v, want sev=%s aud=%s svc=%s", got, tc.wantSev, tc.wantAud, tc.service)
			}
		})
	}
}

func TestAnomalyRejectsMalformedAndExcludesFromErrors(t *testing.T) {
	bad := []struct {
		name    string
		service string
		msg     string
	}{
		{"unknown code", "openpak-photon", "[ANOMALY] code=made_up sev=error audience=dev"},
		{"mismatched service", "openpak-photon", "[ANOMALY] code=splat3_ugc_commit_rejected sev=error audience=dev"},
		{"disallowed severity", "openpak-monster-hunter-generations-ultimate", "[ANOMALY] code=mhgu_health_bridge_refused sev=warn audience=dev"},
		{"extra field", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request sev=error audience=dev room=ABC123"},
		{"extra trailing text", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request sev=error audience=dev hello"},
		{"duplicate field", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request code=photon_bridge_reset sev=error audience=dev"},
		{"duplicate field replacing audience", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request code=photon_presence_bad_request sev=error"},
		{"missing field", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request sev=error"},
		{"unknown key", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request sev=error scope=dev"},
		{"invalid audience", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request sev=error audience=mod"},
		{"invalid sev", "openpak-photon", "[ANOMALY] code=photon_presence_bad_request sev=info audience=dev"},
		{"slog with extra attr", "openpak-account", `time=2026-12-15T09:30:01Z level=ERROR msg="[ANOMALY] code=account_heartbeat_not_found_spike sev=error audience=admin" account=secret`},
		{"bare marker only", "openpak-account", "2026/12/15 09:30:01 ERROR [ANOMALY]"},
		{"unknown prefix before marker", "openpak-photon", "[custom-prefix] [ANOMALY] code=photon_presence_bad_request sev=error audience=dev"},
	}

	var s Store
	base := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)
	for i, tc := range bad {
		if _, ok := ParseAnomaly(tc.service, tc.msg); ok {
			t.Errorf("%s: ParseAnomaly unexpectedly accepted %q", tc.name, tc.msg)
		}
		if tc.name == "unknown prefix before marker" {
			// Unknown envelope is treated as normal non-anomaly text (rejected by ParseAnomaly).
			continue
		}
		s.rememberErrors([]Line{{TS: base.Add(time.Duration(i) * time.Millisecond), Service: tc.service, Level: Error, Msg: tc.msg}})
	}

	if got := s.RecentAnomalies(true); len(got) != 0 {
		t.Fatalf("expected 0 anomalies for malformed lines, got %+v", got)
	}
	if got := s.RecentErrors(); len(got) != 0 {
		t.Fatalf("expected malformed [ANOMALY] lines excluded from generic errors, got %+v", got)
	}
}

func TestAnomalyAdminDowngradePrevented(t *testing.T) {
	var s Store
	ts := time.Date(2026, 12, 15, 9, 31, 0, 0, time.UTC)
	s.rememberErrors([]Line{
		{
			TS:      ts,
			Service: "openpak-account",
			Level:   Warn,
			// Attempt to downgrade an admin-minimum code to dev:
			Msg: "2026/12/15 09:31:00 WARN [ANOMALY] code=account_heartbeat_not_found_spike sev=warn audience=dev",
		},
		{
			TS:      ts.Add(time.Second),
			Service: "openpak-photon",
			Level:   Warn,
			// Escalating a dev-minimum code to admin stays admin-only:
			Msg: "09:31:01.000 [WRN] [Account] [t6] [ANOMALY] code=photon_presence_bad_request sev=warn audience=admin",
		},
	})

	if devOnly := s.RecentAnomalies(false); len(devOnly) != 0 {
		t.Fatalf("dev caller must not see downgraded or escalated admin anomalies, got %+v", devOnly)
	}
	withAdmin := s.RecentAnomalies(true)
	if len(withAdmin) != 2 {
		t.Fatalf("admin caller expected 2 anomalies, got %+v", withAdmin)
	}
	for _, a := range withAdmin {
		if a.Audience != AudienceAdmin {
			t.Errorf("expected effective audience admin, got %+v", a)
		}
	}
	if errs := s.RecentErrors(); len(errs) != 0 {
		t.Fatalf("expected 0 generic errors, got %+v", errs)
	}
}

func TestAnomalyWarnSurvivesAndErrorDoesNotDoubleCount(t *testing.T) {
	var s Store
	ts := time.Date(2026, 12, 15, 9, 32, 0, 0, time.UTC)
	s.rememberErrors([]Line{
		{TS: ts, Service: "openpak-photon", Level: Info, Msg: "[ANOMALY] code=photon_presence_bad_request sev=warn audience=dev"},
		{TS: ts.Add(time.Second), Service: "openpak-monster-hunter-generations-ultimate", Level: Error, Msg: "2026/12/15 09:32:01 [ANOMALY] code=mhgu_health_bridge_refused sev=error audience=dev"},
		{TS: ts.Add(2 * time.Second), Service: "openpak-photon", Level: Error, Msg: "normal generic error line"},
	})

	anoms := s.RecentAnomalies(false)
	if len(anoms) != 2 {
		t.Fatalf("expected 2 anomalies (warn + error), got %+v", anoms)
	}
	errs := s.RecentErrors()
	if len(errs) != 1 || errs[0].Service != "openpak-photon" || errs[0].Count != 1 {
		t.Fatalf("expected only normal generic error in RecentErrors, got %+v", errs)
	}
}

func TestAnomalyAggregationMinuteBoundariesAndReplay(t *testing.T) {
	var s Store
	t1 := time.Date(2026, 12, 15, 9, 59, 10, 0, time.UTC)
	t2 := time.Date(2026, 12, 15, 9, 59, 59, 999000000, time.UTC)
	// Same UTC minute expressed in a non-UTC timezone:
	plus2 := time.FixedZone("UTC+2", 2*3600)
	t3 := time.Date(2026, 12, 15, 11, 59, 45, 0, plus2)
	// Next UTC minute boundary:
	t4 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	msg := "09:59:10.000 [WRN] [Account] [t6] [ANOMALY] code=photon_presence_bad_request sev=warn audience=dev"
	batch1 := []Line{
		{TS: t1, Service: "openpak-photon", Level: Warn, Msg: msg},
		{TS: t2, Service: "openpak-photon", Level: Warn, Msg: msg},
		{TS: t3, Service: "openpak-photon", Level: Warn, Msg: msg},
		{TS: t4, Service: "openpak-photon", Level: Warn, Msg: msg},
	}
	s.rememberErrors(batch1)
	// Replay exact same batch: counts must NOT increase.
	s.rememberErrors(batch1)

	got := s.RecentAnomalies(false)
	if len(got) != 2 {
		t.Fatalf("expected 2 UTC-minute buckets, got %+v", got)
	}
	if got[0].Count != 3 || !got[0].At.Equal(t2) {
		t.Fatalf("bucket 0: want count=3 at=%v, got %+v", t2, got[0])
	}
	if got[1].Count != 1 || !got[1].At.Equal(t4) {
		t.Fatalf("bucket 1: want count=1 at=%v, got %+v", t4, got[1])
	}
}

func TestAnomalyAudienceBoundsIsolated(t *testing.T) {
	var s Store
	base := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	s.rememberErrors([]Line{{
		TS:      base,
		Service: "openpak-account",
		Level:   Warn,
		Msg:     "[ANOMALY] code=account_heartbeat_not_found_spike sev=warn audience=admin",
	}})
	// Flood 150 distinct minutes of dev anomalies.
	var devLines []Line
	for i := 1; i <= 150; i++ {
		devLines = append(devLines, Line{
			TS:      base.Add(time.Duration(i) * time.Minute),
			Service: "openpak-photon",
			Level:   Warn,
			Msg:     "[ANOMALY] code=photon_presence_bad_request sev=warn audience=dev",
		})
	}
	s.rememberErrors(devLines)

	devOnly := s.RecentAnomalies(false)
	if len(devOnly) != maxAnomalyBucketsPerAudience {
		t.Fatalf("dev anomalies len = %d, want %d", len(devOnly), maxAnomalyBucketsPerAudience)
	}
	withAdmin := s.RecentAnomalies(true)
	if len(withAdmin) != maxAnomalyBucketsPerAudience+1 {
		t.Fatalf("admin+dev anomalies len = %d, want %d (admin bucket evicted!)", len(withAdmin), maxAnomalyBucketsPerAudience+1)
	}
	foundAdmin := false
	for _, a := range withAdmin {
		if a.Code == "account_heartbeat_not_found_spike" && a.Audience == AudienceAdmin {
			foundAdmin = true
		}
	}
	if !foundAdmin {
		t.Fatalf("admin anomaly was evicted by dev flood: %s", fmt.Sprintf("%+v", withAdmin[len(withAdmin)-1]))
	}
}
