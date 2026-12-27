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
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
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

func TestStaffLogsRewardsActivitiesAndDetails(t *testing.T) {
	s, fc, db := newTestAPI(t)
	fc.accounts["b@x.test"] = "password-B-1"
	fc.verified["b@x.test"] = true
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	_ = mintFor(t, s, "b@x.test", "password-B-1")
	now := time.Now().UTC().Truncate(time.Second)

	// Fake rewards admin server serving global ledger & flags.
	rewardsDown := false
	rewardsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rewardsDown {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Header.Get("X-Admin-Key") != "adm-key" || r.Header.Get("X-Admin-Actor") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/admin/ledger":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entries": []map[string]any{
					{
						"id": 91, "account_id": "acct-b@x.test", "delta": -150,
						"kind": "spend", "source": "redeem", "ref": "icon-tabby",
						"ref_label": "Tabby Icon", "balance": 350, "frozen": false,
						"created_at": now.Add(-1 * time.Minute),
					},
					{
						"id": 90, "account_id": "acct-b@x.test", "delta": 25,
						"kind": "earn", "source": "mission", "ref": "first-online:once",
						"ref_label": "First Online Match", "balance": 500, "frozen": false,
						"created_at": now.Add(-2 * time.Minute),
					},
					{
						"id": 89, "account_id": "acct-b@x.test", "delta": 50,
						"kind": "adjust", "source": "admin", "ref": "weekend prize",
						"actor": "acct-a@x.test", "balance": 475, "frozen": false,
						"created_at": now.Add(-3 * time.Minute),
					},
				},
			})
		case "/internal/v1/admin/flags":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"flags": []map[string]any{
					{
						"id": 7, "account_id": "acct-b@x.test", "reason": "play-cap-streak",
						"detail": `{"days":5}`, "raised_at": now.Add(-4 * time.Minute),
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer rewardsSrv.Close()
	s.Rewards = &rewards.Client{BaseURL: rewardsSrv.URL, AdminKey: "adm-key", HTTP: rewardsSrv.Client()}

	// Seed small diagnostic activity, crash report, ticket, and moderation audit.
	_ = db.RecordStaffActivity(t.Context(), store.StaffActivityEvent{
		Kind:      "rewards",
		Action:    "rewards.redeem.failed",
		AccountID: "acct-b@x.test",
		ActorID:   "acct-b@x.test",
		Summary:   "@user failed to redeem theme-harbor (not_enough_points)",
		Detail:    map[string]string{"item": "theme-harbor", "code": "not_enough_points", "http_status": "402"},
		CreatedAt: now.Add(-30 * time.Second),
	})
	_ = db.RecordStaffActivity(t.Context(), store.StaffActivityEvent{
		Kind:      "account",
		Action:    "account.link.wfc.failed",
		AccountID: "acct-b@x.test",
		ActorID:   "acct-b@x.test",
		Summary:   "@user failed to link Wii/DS console (unknown_or_expired_code)",
		Detail:    map[string]string{"namespace": "wfc", "reason": "unknown_or_expired_code"},
		CreatedAt: now.Add(-45 * time.Second),
	})
	_, _ = db.CreateCrash(t.Context(), store.CrashReport{
		Source:    "harbor",
		Version:   "0.9.1",
		OS:        "linux",
		TitleID:   "0100152000022000",
		ErrorCode: "E-404",
		Message:   "Vulkan device lost",
		AccountID: "acct-b@x.test",
		Signature: "sig-harbor-404",
	})
	_, _ = db.CreateTicket(t.Context(), store.Ticket{
		AccountID: "acct-b@x.test",
		Subject:   "Points missing after match",
		Category:  "switch",
		Status:    store.TicketOpen,
	}, store.TicketMessage{AuthorID: "acct-b@x.test", Body: "help"})
	_ = db.AddAudit(t.Context(), "acct-a@x.test", "community.warn", `account=acct-b@x.test reason="off topic"`)

	scopes := `"admin","moderation","services"`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"activity_scopes":[` + scopes + `],"activity":[{"action":"remove","channel":"help","actor":"acct-a@x.test","subject":"acct-b@x.test","post":42,"at":"` + now.Add(-5*time.Minute).Format(time.RFC3339) + `"}]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	s.StaffLogs = &testStaffLogs{}

	fetch := func() (events []activityRow, unavailable []string) {
		t.Helper()
		rec := do(t, s, "POST", "/api/v1/me/community/staff/logs", tok, map[string]any{})
		if rec.Code != 200 {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var out struct {
			Events      []activityRow `json:"events"`
			Unavailable []string      `json:"unavailable"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Events, out.Unavailable
	}

	// 1. Verified admin sees rewards earned/spent/adjusted/flags, small activities, crash with account, ticket, and moderation details.
	s.AdminIDs = []string{"acct-a@x.test"}
	events, unavail := fetch()
	if len(unavail) != 0 {
		t.Fatalf("unexpected unavailable: %v", unavail)
	}
	var sawSpend, sawEarn, sawAdjust, sawFlag, sawRedeemFail, sawWfcFail, sawCrash, sawTicket, sawMod bool
	for _, ev := range events {
		if ev.Details == nil {
			t.Fatalf("every event must include structured details: %+v", ev)
		}
		switch ev.Details.Action {
		case "rewards.spend.redeem":
			sawSpend = true
			if ev.Kind != "rewards" || ev.Details.Delta == nil || *ev.Details.Delta != -150 || ev.Details.AccountID != "acct-b@x.test" || !strings.Contains(ev.Message, "Tabby Icon") {
				t.Fatalf("unexpected spend event: %+v details=%+v", ev, ev.Details)
			}
		case "rewards.earn.mission":
			sawEarn = true
			if ev.Kind != "rewards" || ev.Details.Delta == nil || *ev.Details.Delta != 25 || !strings.Contains(ev.Message, "First Online Match") {
				t.Fatalf("unexpected earn event: %+v details=%+v", ev, ev.Details)
			}
		case "rewards.adjust.admin":
			sawAdjust = true
			if ev.Kind != "rewards" || ev.Details.Delta == nil || *ev.Details.Delta != 50 {
				t.Fatalf("unexpected adjust event: %+v details=%+v", ev, ev.Details)
			}
		case "rewards.flag.play-cap-streak":
			sawFlag = true
			if ev.Kind != "rewards" || ev.Details.AccountID != "acct-b@x.test" {
				t.Fatalf("unexpected flag event: %+v details=%+v", ev, ev.Details)
			}
		case "rewards.redeem.failed":
			sawRedeemFail = true
			if ev.Kind != "rewards" || ev.Details.Hint == "" || len(ev.Details.Fields) == 0 {
				t.Fatalf("unexpected redeem fail event: %+v details=%+v", ev, ev.Details)
			}
		case "account.link.wfc.failed":
			sawWfcFail = true
			if ev.Kind != "account" || ev.Details.AccountID != "acct-b@x.test" {
				t.Fatalf("unexpected wfc fail event: %+v details=%+v", ev, ev.Details)
			}
		case "crash.reported":
			sawCrash = true
			if ev.Kind != "error" || ev.Details.AccountID != "acct-b@x.test" {
				t.Fatalf("unexpected admin crash event: %+v details=%+v", ev, ev.Details)
			}
		case "ticket.open":
			sawTicket = true
			if ev.Kind != "account" || !strings.Contains(ev.Message, "Points missing after match") {
				t.Fatalf("unexpected ticket event: %+v details=%+v", ev, ev.Details)
			}
		case "moderation.remove":
			sawMod = true
			if ev.Details.AccountID != "acct-b@x.test" {
				t.Fatalf("unexpected moderation event details: %+v", ev.Details)
			}
		}
	}
	if !sawSpend || !sawEarn || !sawAdjust || !sawFlag || !sawRedeemFail || !sawWfcFail || !sawCrash || !sawTicket || !sawMod {
		t.Fatalf("missing expected events: spend=%v earn=%v adjust=%v flag=%v redeemFail=%v wfcFail=%v crash=%v ticket=%v mod=%v",
			sawSpend, sawEarn, sawAdjust, sawFlag, sawRedeemFail, sawWfcFail, sawCrash, sawTicket, sawMod)
	}

	// 2. Services-only developer sees anonymized crash (NO account_id!) and NEVER sees rewards or account activities.
	scopes = `"services"`
	s.AdminIDs = nil
	events, _ = fetch()
	for _, ev := range events {
		if ev.Kind == "rewards" || ev.Kind == "account" {
			t.Fatalf("developer saw restricted event: %+v", ev)
		}
		if ev.Details != nil && ev.Details.AccountID != "" {
			t.Fatalf("developer saw account_id leak on event: %+v details=%+v", ev, ev.Details)
		}
	}

	// 3. When rewards upstream fails for admin, "Rewards activity" is reported in unavailable and other events still load.
	scopes = `"admin","services"`
	s.AdminIDs = []string{"acct-a@x.test"}
	rewardsDown = true
	events, unavail = fetch()
	if len(events) == 0 || !strings.Contains(strings.Join(unavail, ","), "Rewards activity") {
		t.Fatalf("expected Rewards activity in unavailable while keeping other events: events=%d unavail=%v", len(events), unavail)
	}
}

func TestPrivatePakkaActivity(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	var scope, denied string
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/staff/activity" {
			if r.Header.Get("Authorization") != "Bearer key" {
				t.Error("missing auth")
			}
			var rows []map[string]any
			for _, v := range []string{"logs", "alerts", "moderation", "other"} {
				rows = append(rows, map[string]any{"stream": v, "at": time.Now(), "message": "private-" + v})
			}
			json.NewEncoder(w).Encode(rows)
			return
		}
		var channels []map[string]any
		for _, v := range []string{"logs", "alerts", "moderation", "other"} {
			channels = append(channels, map[string]any{"name": v, "private": true, "history": v != denied, "manage": true})
		}
		json.NewEncoder(w).Encode(map[string]any{"activity_scopes": []string{scope}, "channels": channels})
	}))
	defer peer.Close()
	s.Chat = &chat.Client{BaseURL: peer.URL, HTTP: peer.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	s.Support = &support.Service{Bridge: support.NewPakkaBridge(peer.URL, "key", nil)}
	for _, test := range []struct {
		scope, denied string
		count         int
	}{{"services", "", 0}, {"moderation", "logs", 0}, {"moderation", "alerts", 2}, {"moderation", "", 3}} {
		scope, denied = test.scope, test.denied
		rec := do(t, s, "POST", "/api/v1/me/community/staff/logs", tok, map[string]any{})
		body := rec.Body.String()
		if rec.Code != 200 || strings.Count(body, "private-") != test.count || denied != "" && strings.Contains(body, "private-"+denied) {
			t.Fatalf("%+v %s", test, body)
		}
	}
}

func TestFluxerReports(t *testing.T) {
	s, fc, _, _, tok, _, _ := setupStaffProfileHarness(t)
	s.StaffPilot = true
	s.Chat = nil
	calls := 0
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/staff/reports" || r.Header.Get("Authorization") != "Bearer key" {
			t.Error("wrong route or auth")
		}
		json.NewEncoder(w).Encode([]map[string]any{
			{"id": "fluxer-9", "stream": "moderation", "at": time.Now(), "message": "pending receipt"},
			{"id": "fluxer-10", "stream": "logs", "at": time.Now(), "message": "unrelated"},
			{"id": "other", "stream": "moderation", "at": time.Now(), "message": "unrelated"},
		})
	}))
	defer peer.Close()
	s.Support = &support.Service{Bridge: support.NewPakkaBridge(peer.URL, "key", nil)}
	check := func(code int) {
		rec := do(t, s, "POST", "/api/v1/me/community/staff/reports", tok, map[string]any{"account": "spoof"})
		if rec.Code != code || rec.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(rec.Body.String(), "unrelated") || strings.Contains(rec.Body.String(), "pending receipt") != (code == 200) {
			t.Fatalf("unexpected result %d", rec.Code)
		}
	}
	check(403)
	s.FluxerReviewer = func(ctx context.Context, id string) bool { return id == "acct-mod@x.test" }
	check(403)
	credentials := tokenRequest{Email: "mod@x.test", Password: "password-Mod-1"}
	login := func(target string, body any, code int) map[string]any {
		rec := do(t, s, "POST", "/api/v1/staff/token"+target, "", body)
		if rec.Code != code {
			t.Fatalf("login %s got %d", target, rec.Code)
		}
		var data map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &data)
		return data
	}
	login("", credentials, 403)
	fc.twoFactor[credentials.Email] = true
	challenge := login("", credentials, 202)
	tok = login("/2fa", map[string]any{"challenge": challenge["challenge"], "code": fakeTOTP}, 201)["token"].(string)
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	if s.optionalAccount(req) != "" || s.crashAccount(req) != "" {
		t.Fatal("reviewer bearer exposed account outside the staff workspace")
	}
	session := do(t, s, "GET", "/api/v1/staff/session", tok, nil)
	if session.Code != 200 || !strings.Contains(session.Body.String(), `"role":"reviewer"`) || !strings.Contains(session.Body.String(), `"can_review_community":true`) || strings.Contains(session.Body.String(), `"can_moderate":true`) {
		t.Fatal("expected scoped reviewer")
	}
	for _, path := range []string{"staff/reports", "staff/suggestions", "me"} {
		if do(t, s, "GET", "/api/v1/"+path, tok, nil).Code != 403 {
			t.Errorf("unexpected access to %s", path)
		}
	}
	s.FluxerReviewer = func(ctx context.Context, id string) bool { calls++; return id == "acct-mod@x.test" && calls != 2 }
	check(403)
	if calls != 2 {
		t.Fatal("missing review recheck")
	}
	check(200)
	peer.Close()
	check(503)
}
