package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

type fakeDirIdentity struct {
	core.Identity
	rows []core.DirectoryAccount
}

func (f fakeDirIdentity) ListDirectory(_ context.Context, after string, limit int) ([]core.DirectoryAccount, string, error) {
	start := 0
	if after != "" {
		for i, r := range f.rows {
			if r.ID == after {
				start = i + 1
				break
			}
		}
	}
	if start >= len(f.rows) {
		return nil, "", nil
	}
	end := start + limit
	next := ""
	if end < len(f.rows) {
		next = f.rows[end-1].ID
	} else {
		end = len(f.rows)
	}
	return f.rows[start:end], next, nil
}

type fakeViolationsMod struct {
	*fakeStaffMod
	reports  []core.Report
	resolved map[string]string
}

func (f *fakeViolationsMod) ListReports(_ context.Context, status string, _ int) ([]core.Report, error) {
	var out []core.Report
	for _, r := range f.reports {
		if status != "" && r.Status != status {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeViolationsMod) ResolveReport(_ context.Context, id, resolution, actor string) error {
	for i := range f.reports {
		if f.reports[i].ID == id {
			if f.reports[i].Status == "resolved" {
				return core.ErrConflict
			}
			f.reports[i].Status = "resolved"
			f.reports[i].Resolution = resolution
			f.reports[i].ResolvedBy = actor
			f.reports[i].ResolvedAt = time.Now().UTC()
			if f.resolved == nil {
				f.resolved = map[string]string{}
			}
			f.resolved[id] = resolution
			return nil
		}
	}
	return core.ErrNotFound
}

func TestStaffPlayersAndViolations(t *testing.T) {
	s, fc, _, _, normalTok, _, _ := setupStaffProfileHarness(t)
	s.StaffPilot = true
	fc.twoFactor["admin@x.test"] = true

	// Attach directory listing and violation reports.
	s.Identity = fakeDirIdentity{
		Identity: s.Identity,
		rows: []core.DirectoryAccount{
			{ID: "acct-1", Handle: "mira_nx", DisplayName: "Mira", Country: "US"},
			{ID: "acct-2", Handle: "kai_wiiu", DisplayName: "Kai", Country: "JP"},
			{ID: "acct-3", Handle: "ren_ps3", DisplayName: "Ren", Country: "GB"},
		},
	}
	_ = s.DB.RecordBan(context.Background(), store.Ban{
		AccountID: "acct-banned",
		Banned:    true,
		Reason:    "Repeated profanity",
		Actor:     "admin-1",
	})
	mod := &fakeViolationsMod{
		fakeStaffMod: s.Moderation.(*fakeStaffMod),
		reports: []core.Report{
			{
				ID:           "rep-prof-1",
				ReporterID:   "acct-1",
				ReporterName: "Mira",
				SubjectID:    "acct-2",
				SubjectName:  "Kai",
				Kind:         "profanity",
				Detail:       "Offensive language in public lobby chat",
				Status:       "open",
				CreatedAt:    time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC),
			},
			{
				ID:           "rep-old-2",
				ReporterID:   "acct-3",
				ReporterName: "Ren",
				SubjectID:    "acct-2",
				SubjectName:  "Kai",
				Kind:         "harassment",
				Detail:       "Spam invites",
				Status:       "resolved",
				Resolution:   "Warned player",
				ResolvedBy:   "admin-1",
				CreatedAt:    time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
			},
		},
	}
	s.Moderation = mod

	rec := do(t, s, "POST", "/api/v1/staff/token/2fa", "", map[string]string{"challenge": "ch-admin@x.test", "code": fakeTOTP})
	var staff struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &staff)

	// Non-staff rejected.
	if r := do(t, s, "POST", "/api/v1/staff/players", normalTok, map[string]any{}); r.Code != 403 {
		t.Fatalf("normal token players: got %d want 403", r.Code)
	}
	if r := do(t, s, "POST", "/api/v1/staff/violations", normalTok, map[string]any{"action": "list"}); r.Code != 403 {
		t.Fatalf("normal token violations: got %d want 403", r.Code)
	}

	// List all accounts with pagination and banned merge.
	r := do(t, s, "POST", "/api/v1/staff/players", staff.Token, map[string]any{"limit": 2})
	if r.Code != 200 {
		t.Fatalf("list players: got %d %s", r.Code, r.Body.String())
	}
	var playersResp struct {
		Accounts  []staffPlayerRow `json:"accounts"`
		NextAfter string           `json:"next_after"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &playersResp); err != nil {
		t.Fatalf("decode players: %v", err)
	}
	if playersResp.NextAfter != "acct-2" {
		t.Fatalf("expected next_after=acct-2, got %q", playersResp.NextAfter)
	}
	if len(playersResp.Accounts) != 3 { // acct-1, acct-2 + merged acct-banned on page 1
		t.Fatalf("expected 3 accounts (2 active + 1 banned), got %d: %+v", len(playersResp.Accounts), playersResp.Accounts)
	}

	// Search by @handle works via directory fallback.
	sr := do(t, s, "POST", "/api/v1/staff/players", staff.Token, map[string]any{"q": "@ren_ps3"})
	if sr.Code != 200 || !strings.Contains(sr.Body.String(), `"acct-3"`) {
		t.Fatalf("search @ren_ps3: got %d %s", sr.Code, sr.Body.String())
	}

	// List open violations.
	vr := do(t, s, "POST", "/api/v1/staff/violations", staff.Token, map[string]any{"action": "list", "status": "open"})
	if vr.Code != 200 || !strings.Contains(vr.Body.String(), "rep-prof-1") || strings.Contains(vr.Body.String(), "rep-old-2") {
		t.Fatalf("list open violations: got %d %s", vr.Code, vr.Body.String())
	}

	// Resolve requires reason.
	if br := do(t, s, "POST", "/api/v1/staff/violations", staff.Token, map[string]any{"action": "resolve", "id": "rep-prof-1"}); br.Code != 400 {
		t.Fatalf("resolve without reason: got %d want 400", br.Code)
	}

	// Resolve succeeds and conflicts on duplicate.
	rr := do(t, s, "POST", "/api/v1/staff/violations", staff.Token, map[string]any{"action": "resolve", "id": "rep-prof-1", "resolution": "Warned for profanity"})
	if rr.Code != 200 {
		t.Fatalf("resolve violation: got %d %s", rr.Code, rr.Body.String())
	}
	if cr := do(t, s, "POST", "/api/v1/staff/violations", staff.Token, map[string]any{"action": "resolve", "id": "rep-prof-1", "resolution": "Again"}); cr.Code != 409 {
		t.Fatalf("duplicate resolve: got %d want 409", cr.Code)
	}
}
