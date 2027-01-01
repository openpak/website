package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	pb "github.com/openpak/website/internal/parentalpb"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/supervision"
	"google.golang.org/grpc"
)

func TestStaffPilot(t *testing.T) {
	s, fc, db, _, old, _, _ := setupStaffProfileHarness(t)
	const path = "/api/v1/staff/"
	check := func(method, target, token string, body any, code int) map[string]any {
		t.Helper()
		rec := do(t, s, method, path+target, token, body)
		if rec.Code != code {
			t.Fatalf("%s: got %d want %d", target, rec.Code, code)
		}
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	check("GET", "session", old, nil, 404)
	s.StaffPilot = true
	check("GET", "session", old, nil, 403)
	check("GET", "suggestions", old, nil, 403)
	check("POST", "suggestions", old, nil, 403)
	credentials := tokenRequest{Email: "mod@x.test", Password: "password-Mod-1"}
	check("POST", "token", "", credentials, 403)
	fc.twoFactor[credentials.Email] = true
	challenge := check("POST", "token", "", credentials, 202)
	check("POST", "token/2fa", "", map[string]string{"challenge": "ch-member@x.test", "code": fakeTOTP}, 403)
	staff := check("POST", "token/2fa", "", map[string]any{"challenge": challenge["challenge"], "code": fakeTOTP}, 201)
	token := staff["token"].(string)
	row, err := db.APITokenByHash(context.Background(), s.Sessions.HashToken(token))
	if err != nil || time.Until(row.ExpiresAt) <= 29*24*time.Hour || time.Until(row.ExpiresAt) > StaffTokenTTL+time.Minute {
		t.Fatalf("unexpected session lifetime: %v", time.Until(row.ExpiresAt))
	}
	session := check("GET", "session", token, nil, 200)
	if session["role"] != "moderator" || session["can_moderate"] != true || session["can_manage_tickets"] != false {
		t.Fatal(session)
	}
	check("POST", "presence", old, map[string]any{}, 403)
	check("POST", "presence", token, map[string]any{}, 200)
	check("POST", "alerts", token, map[string]any{"start": 1440}, 400)
	check("POST", "alerts", token, map[string]any{}, 503)
	s.staffDesk.devices = make(map[string]*deskDevice)
	check("POST", "alerts", token, map[string]any{"token": "test", "tickets": true, "reports": true}, 200)
	if p := s.staffDesk.devices[s.Sessions.HashToken(token)]; p == nil || p.Tickets || !p.Reports {
		t.Fatal("alert permissions")
	}
	check("POST", "alerts", token, map[string]any{}, 200)
	if len(s.staffDesk.devices) != 0 {
		t.Fatal("subscription survived opt out")
	}
	check("GET", "history/peer", old, nil, 403)
	decision := map[string]any{"action": "reverse", "post": 1, "channel": "help"}
	if rec := do(t, s, "POST", "/api/v1/me/community", token, decision); rec.Code != 400 {
		t.Fatal("missing reason", rec.Code)
	}
	decision["reason"] = "case resolved"
	if rec := do(t, s, "POST", "/api/v1/me/community", token, decision); rec.Code != 200 {
		t.Fatal("decision", rec.Code)
	}
	audit, err := db.ListAudit(context.Background(), 2)
	if err != nil || len(audit) != 2 || audit[0].Action != "community.reverse.result" || !strings.Contains(audit[1].Detail, "case resolved") {
		t.Fatal("missing decision audit")
	}
	for _, endpoint := range []string{"/api/v1/me/live", "/api/v1/me/voice/ws"} {
		if rec := do(t, s, "GET", endpoint, token, nil); rec.Code != 403 {
			t.Fatalf("staff subscription %s returned %d", endpoint, rec.Code)
		}
	}
	s.StaffPilot = false
	if rec := do(t, s, "GET", "/api/v1/me", token, nil); rec.Code != 403 {
		t.Fatalf("rollback returned %d", rec.Code)
	}
	s.StaffPilot = true
	fc.twoFactor[credentials.Email] = false
	check("GET", "session", token, nil, 403)
	fc.twoFactor[credentials.Email] = true
	s.Chat.CommunityEligible = func(context.Context, string) bool { return false }
	if rec := do(t, s, "GET", "/api/v1/me", token, nil); rec.Code != 403 {
		t.Fatalf("revoked role returned %d", rec.Code)
	}
	if rec := do(t, s, "DELETE", "/api/v1/token", token, nil); rec.Code != 200 {
		t.Fatalf("logout returned %d", rec.Code)
	}
}

type caseDB struct {
	*store.Memory
	store.StaffQueue
	report store.DiscordReport
}

func (d *caseDB) SubmitDiscordReport(_ context.Context, r store.DiscordReport, _ string) (int64, error) {
	d.report = r
	return 24, nil
}
func (d *caseDB) DiscordReports(_ context.Context, guild string) ([]store.DiscordReport, error) {
	return []store.DiscordReport{d.report}, nil
}

type bridgeParental struct{ pb.UnimplementedParentalServer }

func (bridgeParental) GetProfile(context.Context, *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
	return &pb.GetProfileResponse{}, nil
}

func (d *caseDB) DiscordReportStatus(_ context.Context, guild, reporter string, id int64) (string, error) {
	if guild != d.report.GuildID || reporter != d.report.ReporterID || id != 24 {
		return "", store.ErrNotFound
	}
	return "received", nil
}

func TestDiscordStaffBridge(t *testing.T) {
	s, fc, mem, _, normal, _, _ := setupStaffProfileHarness(t)
	db := &caseDB{Memory: mem}
	s.DB = db
	s.StaffPilot = true
	s.DiscordGuildID = "123456789012345678"
	s.DiscordBridgeKey = strings.Repeat("x", 36)
	const discord = "222222222222222222"
	in := map[string]string{"guild_id": s.DiscordGuildID, "channel_id": discord, "message_id": discord, "reporter_id": discord, "reason": "Repeated spam", "idempotency_key": "ref-1"}
	const path = "/internal/discord/reports"
	if rec := do(t, s, "POST", path, normal, in); rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	if rec := do(t, s, "POST", path, s.DiscordBridgeKey, in); rec.Code != 200 || db.report.Reason != in["reason"] {
		t.Fatal(rec.Code)
	}
	status := map[string]any{"guild_id": s.DiscordGuildID, "id": 24, "reporter_id": discord}
	const progress = "/internal/discord/report-status"
	if rec := do(t, s, "POST", progress, s.DiscordBridgeKey, status); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"id":24,"status":"received"}` {
		t.Fatal("unexpected progress reply", rec.Code)
	}
	status["reporter_id"] = "55555"
	if rec := do(t, s, "POST", progress, s.DiscordBridgeKey, status); rec.Code != 404 {
		t.Fatal("foreign report", rec.Code)
	}
	in["guild_id"] = "other"
	if rec := do(t, s, "POST", path, s.DiscordBridgeKey, in); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
	fc.twoFactor["admin@x.test"] = true
	rec := do(t, s, "POST", "/api/v1/staff/token/2fa", "", map[string]string{"challenge": "ch-admin@x.test", "code": fakeTOTP})
	var staff struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &staff)
	if rec := do(t, s, "GET", "/api/v1/staff/reports", staff.Token, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Repeated spam") {
		t.Fatal(rec.Code)
	}
	if rec := do(t, s, "POST", "/api/v1/staff/reports/1", staff.Token, map[string]string{"action": "close"}); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
	if rec := do(t, s, "GET", "/api/v1/staff/reports", normal, nil); rec.Code != 403 {
		t.Fatal(rec.Code)
	}
	body := map[string]string{"discord_id": discord}
	lookup := func(name string) int {
		return do(t, s, http.MethodPost, "/internal/discord/"+name, s.DiscordBridgeKey, body).Code
	}
	if lookup("profile") != 404 {
		t.Fatal("unlinked account")
	}
	if err := db.LinkDiscord(context.Background(), store.DiscordLink{AccountID: "acct-admin@x.test", DiscordID: discord}); err != nil {
		t.Fatal(err)
	}
	if lookup("profile") != 404 {
		t.Fatal("missing parental controls")
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterParentalServer(server, bridgeParental{})
	go server.Serve(lis)
	defer server.Stop()
	s.Supervision, err = supervision.New(lis.Addr().String(), "", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if lookup("profile") != 200 || lookup("rewards") != 404 {
		t.Fatal("unexpected linked lookup")
	}
	s.StaffPilot = false
	profile := do(t, s, "POST", "/internal/discord/profile", s.DiscordBridgeKey, body)
	var private map[string]any
	if err := json.Unmarshal(profile.Body.Bytes(), &private); err != nil || len(private) != 4 || private["games_played"] != float64(1) || private["play_minutes"] != float64(60) {
		t.Fatal("recent stats failed", profile.Code)
	}
	for _, ticket := range []store.Ticket{{AccountID: "acct-admin@x.test"}, {AccountID: "someone-else", DiscordUserID: discord}} {
		ticket.Subject = "Private subject"
		ticket.Category = "account"
		if _, err := db.CreateTicket(t.Context(), ticket, store.TicketMessage{Body: "Private body"}); err != nil {
			t.Fatal(err)
		}
	}
	support := do(t, s, "POST", "/internal/discord/support", s.DiscordBridgeKey, body)
	var out struct {
		Tickets []map[string]any `json:"open_tickets"`
	}
	if err := json.Unmarshal(support.Body.Bytes(), &out); err != nil || len(out.Tickets) != 1 || len(out.Tickets[0]) != 3 || out.Tickets[0]["status"] != "open" || out.Tickets[0]["id"] == nil || out.Tickets[0]["updated_at"] == nil {
		t.Fatal("private support summary", support.Code)
	}
	s.DiscordRewardsActor = "operator"
	if lookup("rewards") != 200 {
		t.Fatal("rewards unavailable")
	}
	fc.profile[1] = ""
	if lookup("profile") != 404 || lookup("rewards") != 404 || lookup("support") != 404 {
		t.Fatal("unverified age")
	}
}

func (d *caseDB) Ideas(context.Context, string, bool) ([]store.Suggestion, error) {
	return []store.Suggestion{}, nil
}
func (d *caseDB) SyncIdea(context.Context, string, store.Suggestion) error           { return nil }
func (d *caseDB) DecideIdea(context.Context, string, string, store.Suggestion) error { return nil }

func TestSuggestionsBridge(t *testing.T) {
	s, _, mem, _, normal, _, _ := setupStaffProfileHarness(t)
	s.DB = &caseDB{Memory: mem}
	s.StaffPilot = true
	s.DiscordGuildID = "123456789012345678"
	s.DiscordBridgeKey = strings.Repeat("x", 36)
	const path = "/internal/discord/suggestions"
	input := map[string]any{"guild": s.DiscordGuildID, "id": "222222222222222222", "title": "A better leaderboard", "votes": 5, "status": "New"}
	for _, tc := range []struct {
		key  string
		code int
	}{{normal, 401}, {s.DiscordBridgeKey, 200}} {
		if rec := do(t, s, "POST", path, tc.key, input); rec.Code != tc.code {
			t.Fatal(rec.Code)
		}
	}
	input["guild"] = "999999999999999999"
	if rec := do(t, s, "POST", path, s.DiscordBridgeKey, input); rec.Code != 403 {
		t.Fatal(rec.Code)
	}
}

func TestStaffQuiet(t *testing.T) {
	p := deskDevice{Start: 1320, End: 420, Offset: 60}
	for h, want := range map[int]bool{22: false, 23: true, 0: true, 7: true, 8: false} {
		if p.quiet(time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC)) != want {
			t.Fatal(h)
		}
	}
}

func TestStaffTokenLifetimeAndInactivity(t *testing.T) {
	s, fc, db, _, _, _, _ := setupStaffProfileHarness(t)
	s.StaffPilot = true
	credentials := tokenRequest{Email: "mod@x.test", Password: "password-Mod-1"}
	fc.twoFactor[credentials.Email] = true

	mint := func() (string, string) {
		t.Helper()
		chRec := do(t, s, "POST", "/api/v1/staff/token", "", credentials)
		if chRec.Code != 202 {
			t.Fatalf("challenge: got %d", chRec.Code)
		}
		var ch map[string]any
		_ = json.Unmarshal(chRec.Body.Bytes(), &ch)
		rec := do(t, s, "POST", "/api/v1/staff/token/2fa", "", map[string]any{
			"challenge": ch["challenge"],
			"code":      fakeTOTP,
		})
		if rec.Code != 201 {
			t.Fatalf("2fa: got %d", rec.Code)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		tok := out["token"].(string)
		return tok, s.Sessions.HashToken(tok)
	}

	// Active token older than 7 days stays valid while last_seen_at is within 7 days.
	tok, hash := mint()
	now := time.Now()
	db.SetAPITokenTimes(hash, now.Add(-10*24*time.Hour), now.Add(-6*24*time.Hour), now.Add(20*24*time.Hour))
	if rec := do(t, s, "GET", "/api/v1/staff/session", tok, nil); rec.Code != 200 {
		t.Fatalf("active token within 7d idle window: got %d want 200", rec.Code)
	}
	refreshed, err := db.APITokenByHash(context.Background(), hash)
	if err != nil || time.Since(refreshed.LastSeenAt) > time.Minute {
		t.Fatalf("expected TouchAPIToken to refresh last_seen_at, got %v (err=%v)", refreshed.LastSeenAt, err)
	}

	// Idle for 7+ days triggers 401 and revokes the token even before the 30-day max.
	db.SetAPITokenTimes(hash, now.Add(-10*24*time.Hour), now.Add(-StaffTokenIdleTTL-time.Minute), now.Add(20*24*time.Hour))
	if rec := do(t, s, "GET", "/api/v1/staff/session", tok, nil); rec.Code != 401 {
		t.Fatalf("idle token past 7d: got %d want 401", rec.Code)
	}
	if _, err := db.APITokenByHash(context.Background(), hash); err == nil {
		t.Fatal("expected idle staff token to be revoked")
	}

	// Background push poller drops idle staff subscriptions without touching last_seen_at.
	pushTok, pushHash := mint()
	s.staffDesk.devices = make(map[string]*deskDevice)
	if rec := do(t, s, "POST", "/api/v1/staff/alerts", pushTok, map[string]any{"token": "fcm-1", "reports": true}); rec.Code != 200 {
		t.Fatalf("alerts register: got %d", rec.Code)
	}
	db.SetAPITokenTimes(pushHash, now.Add(-8*24*time.Hour), now.Add(-StaffTokenIdleTTL-time.Minute), now.Add(22*24*time.Hour))
	s.checkDesk(context.Background(), s.staffDesk.devices[pushHash], nil)
	if len(s.staffDesk.devices) != 0 {
		t.Fatal("expected idle staff push subscription to be removed")
	}

	// Absolute 30-day max lifetime forces re-auth even if recently active.
	expTok, expHash := mint()
	db.SetAPITokenTimes(expHash, now.Add(-31*24*time.Hour), now.Add(-time.Hour), now.Add(-time.Minute))
	if rec := do(t, s, "GET", "/api/v1/staff/session", expTok, nil); rec.Code != 401 {
		t.Fatalf("expired token past 30d: got %d want 401", rec.Code)
	}
}
