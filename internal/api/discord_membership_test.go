package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

type unavailableDiscordIdentity struct{ core.Identity }

func (unavailableDiscordIdentity) GetAccount(context.Context, string) (core.Account, error) {
	return core.Account{}, errors.New("offline")
}

func TestDiscordMembership(t *testing.T) {
	s, fc, db, _, _, _, normal := setupStaffProfileHarness(t)
	s.DiscordBridgeKey = strings.Repeat("x", 36)
	s.DiscordGuildID = "111111"
	const id = "222222"
	const account = "acct-member@x.test"
	ctx := t.Context()
	post := func(path, key, guild string, code int) string {
		t.Helper()
		rec := do(t, s, "POST", "/internal/discord/"+path, key, map[string]string{"guild_id": guild, "discord_id": id})
		if rec.Code != code {
			t.Fatalf("%s got %d want %d", path, rec.Code, code)
		}
		return strings.TrimSpace(rec.Body.String())
	}
	key, guild := s.DiscordBridgeKey, s.DiscordGuildID
	post("membership", normal, guild, 401)
	post("memberships", key, "333333", 403)
	post("membership", key, "333333", 403)
	const none = `{"linked":false,"platforms":[],"games":[]}`
	if post("membership", key, guild, 200) != none {
		t.Fatal("unlinked state")
	}
	if err := db.LinkDiscord(ctx, store.DiscordLink{AccountID: account, DiscordID: id}); err != nil {
		t.Fatal(err)
	}
	if post("membership", key, guild, 200) != `{"linked":true,"platforms":[],"games":[]}` {
		t.Fatal("roles inferred")
	}
	if err := db.SetDiscordRoles(ctx, account, id, []string{"Switch", "admin"}, []string{"Mario Kart DS", "developer"}); err != nil {
		t.Fatal(err)
	}
	if post("membership", key, guild, 200) != `{"linked":true,"platforms":["Switch"],"games":["Mario Kart DS"]}` {
		t.Fatal("unexpected interests")
	}
	if post("memberships", key, guild, 200) != `{"members":[{"discord_id":"222222","linked":true,"platforms":["Switch"],"games":["Mario Kart DS"]}]}` {
		t.Fatal("unexpected snapshot")
	}
	fc.status = map[string]string{account: "banned"}
	if post("membership", key, guild, 200) != none || post("memberships", key, guild, 200) != `{"members":[]}` {
		t.Fatal("inactive link")
	}
	fc.status[account] = "active"
	identity := s.Identity
	s.Identity = unavailableDiscordIdentity{identity}
	post("memberships", key, guild, 503)
	post("membership", key, guild, 503)
	s.Identity = identity
	if rec := do(t, s, "DELETE", "/api/v1/me/discord", normal, nil); rec.Code != 204 {
		t.Fatal("unlink", rec.Code)
	}
	if _, err := db.DiscordLinkByAccount(ctx, account); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("account still linked")
	}
	if post("memberships", key, guild, 200) != `{"members":[]}` {
		t.Fatal("stale snapshot")
	}
}

func (d *caseDB) DiscordReportByID(_ context.Context, guild string, id int64) (store.DiscordReport, error) {
	if guild != d.report.GuildID || id != d.report.ID {
		return store.DiscordReport{}, store.ErrNotFound
	}
	return d.report, nil
}

func TestDiscordReportSubject(t *testing.T) {
	s, fc, mem, _, normal, _, _ := setupStaffProfileHarness(t)
	db := &caseDB{Memory: mem}
	s.DB = db
	s.StaffPilot = true
	s.DiscordGuildID = "111111"
	s.DiscordBridgeKey = strings.Repeat("x", 36)
	const subject = "333333"
	const account = "acct-member@x.test"
	ctx := t.Context()
	if err := db.LinkDiscord(ctx, store.DiscordLink{AccountID: account, DiscordID: subject}); err != nil {
		t.Fatal(err)
	}
	in := map[string]string{"guild_id": s.DiscordGuildID, "channel_id": "222222", "message_id": "444444", "reporter_id": "555555", "subject_id": subject, "reason": "spam", "idempotency_key": "ref-2"}
	if rec := do(t, s, "POST", "/internal/discord/reports", s.DiscordBridgeKey, in); rec.Code != 200 || db.report.SubjectID != subject {
		t.Fatal("intake", rec.Code)
	}
	db.report.ID = 24
	db.report.CreatedAt = time.Now()
	fc.twoFactor["admin@x.test"] = true
	rec := do(t, s, "POST", "/api/v1/staff/token/2fa", "", map[string]string{"challenge": "ch-admin@x.test", "code": fakeTOTP})
	var staff struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &staff); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/staff/reports/24"
	if rec := do(t, s, "GET", path, normal, nil); rec.Code != 403 {
		t.Fatal("regular bearer", rec.Code)
	}
	detail := func() string {
		rec := do(t, s, "GET", path, staff.Token, nil)
		if rec.Code != 200 {
			t.Fatal(rec.Code)
		}
		return rec.Body.String()
	}
	got := detail()
	if !strings.Contains(got, `"history":[]`) || !strings.Contains(got, `"account_id":"acct-member@x.test"`) {
		t.Fatal("linked history", got)
	}
	if audit, err := db.ListAudit(ctx, 1); err != nil || len(audit) != 1 || audit[0].Action != "discord_report.inspect" {
		t.Fatal("sensitive read not audited")
	}
	if _, err := db.UnlinkDiscord(ctx, account); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(detail(), `"subject":`) {
		t.Fatal("stale link")
	}
	if err := db.LinkDiscord(ctx, store.DiscordLink{AccountID: "acct-admin@x.test", DiscordID: subject}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(detail(), `"subject":`) {
		t.Fatal("later link attached to earlier incident")
	}
}
