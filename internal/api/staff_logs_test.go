package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/store"
)

type testStaffLogs struct {
	errors    []logstore.ServiceError
	anomalies []logstore.ServiceAnomaly
}

func (t *testStaffLogs) RecentErrors() []logstore.ServiceError {
	return append([]logstore.ServiceError(nil), t.errors...)
}

func (t *testStaffLogs) RecentAnomalies(includeAdmin bool) []logstore.ServiceAnomaly {
	var out []logstore.ServiceAnomaly
	for _, a := range t.anomalies {
		if a.Audience == logstore.AudienceAdmin && !includeAdmin {
			continue
		}
		out = append(out, a)
	}
	return out
}

func TestStaffLogs(t *testing.T) {
	s, _, db := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	s.StaffLogs = &testStaffLogs{
		errors: []logstore.ServiceError{{Service: "test-service", At: time.Now(), Count: 3}},
	}
	db.AddAudit(t.Context(), "actor", "service.restart", "prod/server-a")
	db.AddAudit(t.Context(), "actor", "service.stop.failed", "prod/server-b: secret reason")
	scopes := ""
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"activity_scopes":[` + scopes + `],"activity":[{"action":"remove","channel":"help"}]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	check := func(code int, services, mods bool) {
		rec := do(t, s, "POST", "/api/v1/me/community/staff/logs", tok, map[string]any{"role": "admin"})
		text := rec.Body.String()
		if rec.Code != code || strings.Contains(text, "secret") || strings.Contains(text, "reported 3 errors") != services || strings.Contains(text, "restarted manually") != services || strings.Contains(text, "#help") != mods || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%d %s", rec.Code, text)
		}
	}
	check(403, false, false)
	scopes = `"services"`
	check(200, true, false)
	scopes = `"moderation"`
	check(200, false, true)
	scopes = `"admin","moderation"`
	check(200, false, true)
	s.AdminIDs = []string{"acct-a@x.test"}
	check(200, true, true)
	s.Chat.CommunityEligible = func(context.Context, string) bool { return false }
	check(403, false, false)
}

func TestStaffLogsAnomalies(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	now := time.Date(2026, 12, 15, 9, 40, 0, 0, time.UTC)

	logs := &testStaffLogs{
		anomalies: []logstore.ServiceAnomaly{
			{
				Service:        "openpak-photon",
				Code:           "photon_presence_bad_request",
				DisplayService: "Photon",
				Label:          "Room presence rejected (HTTP 400)",
				Severity:       logstore.SeverityWarn,
				Audience:       logstore.AudienceDev,
				At:             now.Add(10 * time.Second),
				Count:          4,
			},
			{
				Service:        "openpak-monster-hunter-generations-ultimate",
				Code:           "mhgu_health_bridge_refused",
				DisplayService: "MHGU",
				Label:          "Health bridge listener failed",
				Severity:       logstore.SeverityError,
				Audience:       logstore.AudienceDev,
				At:             now.Add(20 * time.Second),
				Count:          1,
			},
			{
				Service:        "openpak-account",
				Code:           "account_heartbeat_not_found_spike",
				DisplayService: "Account",
				Label:          "Session heartbeat NotFound spike",
				Severity:       logstore.SeverityWarn,
				Audience:       logstore.AudienceAdmin,
				At:             now.Add(30 * time.Second),
				Count:          2,
			},
		},
	}
	s.StaffLogs = logs

	scopes := ""
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"activity_scopes":[` + scopes + `],"activity":[{"action":"remove","channel":"help"}]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}

	fetch := func(wantCode int) []activityRow {
		t.Helper()
		rec := do(t, s, "POST", "/api/v1/me/community/staff/logs", tok, map[string]any{})
		if rec.Code != wantCode {
			t.Fatalf("status=%d want=%d body=%s", rec.Code, wantCode, rec.Body.String())
		}
		if wantCode != 200 {
			return nil
		}
		var out struct {
			Events      []activityRow `json:"events"`
			Unavailable []string      `json:"unavailable"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Events
	}

	// 1. Moderation only: sees neither dev nor admin anomalies.
	scopes = `"moderation"`
	rows := fetch(200)
	if len(rows) != 1 || rows[0].Kind != "moderation" {
		t.Fatalf("moderation only saw unexpected rows: %+v", rows)
	}

	// 2. services scope (dev): sees dev anomalies with exact formatting, never admin anomalies.
	scopes = `"services"`
	rows = fetch(200)
	if len(rows) != 2 {
		t.Fatalf("services scope expected 2 rows, got %+v", rows)
	}
	if rows[0].Kind != "error" || rows[0].Message != "Error · MHGU · Health bridge listener failed · 1 occurrence" {
		t.Fatalf("unexpected row[0]: %+v", rows[0])
	}
	if rows[1].Kind != "service" || rows[1].Message != "Warning · Photon · Room presence rejected (HTTP 400) · 4 occurrences" {
		t.Fatalf("unexpected row[1]: %+v", rows[1])
	}

	// 3. admin scope WITHOUT s.AdminIDs membership: MUST NOT see admin OR dev anomalies.
	scopes = `"admin","moderation"`
	s.AdminIDs = nil
	rows = fetch(200)
	if len(rows) != 1 || rows[0].Kind != "moderation" {
		t.Fatalf("unverified admin scope saw anomalies: %+v", rows)
	}

	// 4. Verified admin (BOTH admin scope AND s.AdminIDs): sees dev + admin anomalies.
	scopes = `"admin"`
	s.AdminIDs = []string{"acct-a@x.test"}
	rows = fetch(200)
	if len(rows) != 3 {
		t.Fatalf("verified admin expected 3 rows, got %+v", rows)
	}
	if rows[0].Kind != "service" || rows[0].Message != "Warning · Account · Session heartbeat NotFound spike · 2 occurrences" {
		t.Fatalf("unexpected admin row[0]: %+v", rows[0])
	}

	// 5. Permission loss: removing from AdminIDs immediately revokes admin-only anomaly visibility.
	scopes = `"admin","services"`
	s.AdminIDs = nil
	rows = fetch(200)
	if len(rows) != 2 {
		t.Fatalf("after AdminIDs removal expected 2 dev rows, got %+v", rows)
	}
	for _, r := range rows {
		if strings.Contains(r.Message, "Session heartbeat") {
			t.Fatalf("admin anomaly leaked after permission loss: %+v", r)
		}
	}

	// 6. Permissions applied BEFORE 200-row limit: 205 newer admin rows must not crowd out an older dev row.
	var flooded []logstore.ServiceAnomaly
	flooded = append(flooded, logstore.ServiceAnomaly{
		Service:        "openpak-photon",
		Code:           "photon_bridge_reset",
		DisplayService: "Photon",
		Label:          "Health bridge connection reset",
		Severity:       logstore.SeverityWarn,
		Audience:       logstore.AudienceDev,
		At:             now,
		Count:          1,
	})
	for i := 1; i <= 205; i++ {
		flooded = append(flooded, logstore.ServiceAnomaly{
			Service:        "openpak-account",
			Code:           "account_heartbeat_not_found_spike",
			DisplayService: "Account",
			Label:          "Session heartbeat NotFound spike",
			Severity:       logstore.SeverityWarn,
			Audience:       logstore.AudienceAdmin,
			At:             now.Add(time.Duration(i) * time.Minute),
			Count:          1,
		})
	}
	logs.anomalies = flooded
	scopes = `"services"`
	rows = fetch(200)
	if len(rows) != 1 || rows[0].Message != "Warning · Photon · Health bridge connection reset · 1 occurrence" {
		t.Fatalf("newer admin anomalies crowded out dev anomaly before limit: %+v", rows)
	}
	// Make sure s.StaffLogs=nil does not leak "Server errors" in unavailable to moderation-only callers.
	s.StaffLogs = nil
	scopes = `"moderation"`
	rec := do(t, s, "POST", "/api/v1/me/community/staff/logs", tok, map[string]any{})
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "Server errors") {
		t.Fatalf("moderation-only caller saw Server errors unavailable: %d %s", rec.Code, rec.Body.String())
	}

	// Revoking Community eligibility must deny access completely.
	s.StaffLogs = logs
	scopes = `"admin","services"`
	s.AdminIDs = []string{"acct-a@x.test"}
	s.Chat.CommunityEligible = func(context.Context, string) bool { return false }
	fetch(403)
	_ = store.APIToken{}
}

func TestFluxerActivityViews(t *testing.T) {
	s, _, db := newTestAPI(t)
	db.AddAudit(t.Context(), "secret-actor", "service.restart", "prod/server-a: secret-reason")
	s.StaffLogs = &testStaffLogs{anomalies: []logstore.ServiceAnomaly{
		{DisplayService: "Account", Label: "Private alert", Severity: logstore.SeverityWarn, Audience: logstore.AudienceAdmin, At: time.Now(), Count: 1},
	}}
	scopes := ""
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"activity_scopes":[` + scopes + `],"activity":[{"action":"remove","channel":"help","at":"2026-12-15T12:15:00Z"},{"action":"secret","channel":"hidden","at":"2026-12-15T12:15:00Z"}]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	check := func(view string, allowed, services, mods, admin bool) {
		t.Helper()
		v, ok := s.FluxerActivity(t.Context(), "viewer", view)
		if ok != allowed || strings.Contains(v, "server-a") != services || strings.Contains(v, "#help") != mods || strings.Contains(v, "Private alert") != admin || strings.Contains(v, "secret") || strings.Contains(v, "hidden") || len(v) > 2000 {
			t.Fatalf("%s %v %q", view, ok, v)
		}
	}
	scopes = `"services"`
	check("logs", true, true, false, false)
	check("moderation", false, false, false, false)
	check("admin-log", false, false, false, false)
	scopes = `"moderation"`
	check("logs", false, false, false, false)
	check("moderation", true, false, true, false)
	scopes = `"admin","moderation"`
	check("admin-log", false, false, false, false)
	s.AdminIDs = []string{"viewer"}
	check("admin-log", true, true, true, true)
	check("logs", true, true, false, false)
	check("moderation", true, false, true, false)
	check("", false, false, false, false)
	check("other", false, false, false, false)
	scopes = ""
	check("admin-log", false, false, false, false)
}

func TestFluxerRoles(t *testing.T) {
	var denied bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/internal/community/staff-roles" || r.Header.Get("X-Internal-Key") != "synthetic" {
			t.Error("wrong role request")
		}
		if denied {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(`{"a":["developer","admin","admin"],"b":["owner","admin","moderator"],"supervised":["admin","developer"],"excluded":["moderator"]}`))
	}))
	defer upstream.Close()
	s := &Server{AdminIDs: []string{"a", "supervised"}, Chat: &chat.Client{CommunityBackend: chat.New(upstream.URL, "synthetic"), CommunityEligible: func(_ context.Context, id string) bool { return id == "a" || id == "b" }}}
	roles, err := s.FluxerRoles(t.Context())
	if err != nil || len(roles) != 2 || strings.Join(roles["a"], ",") != "developer,admin" || strings.Join(roles["b"], ",") != "moderator" {
		t.Fatalf("%v %v", roles, err)
	}
	denied = true
	if _, err := s.FluxerRoles(t.Context()); err == nil {
		t.Fatal("upstream outage ignored")
	}
}
