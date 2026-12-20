package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/store"
)

type fakeStaffMod struct {
	mu       sync.Mutex
	fc       *fakeCore
	accounts []core.ModeratedAccount
	bans     map[string]string
}

func (f *fakeStaffMod) SearchAccounts(_ context.Context, q string, _ int) ([]core.ModeratedAccount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []core.ModeratedAccount
	for _, a := range f.accounts {
		if q == "" || strings.EqualFold(a.ID, q) || strings.Contains(strings.ToLower(a.Email), strings.ToLower(q)) {
			if r, ok := f.bans[a.ID]; ok {
				a.BanReason = r
				a.Status = "banned"
			}
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeStaffMod) SetBanned(_ context.Context, id string, banned bool, reason, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fc != nil {
		if f.fc.status == nil {
			f.fc.status = map[string]string{}
		}
		if banned {
			f.fc.status[id] = "banned"
		} else {
			f.fc.status[id] = "active"
		}
	}
	if banned {
		f.bans[id] = reason
	} else {
		delete(f.bans, id)
	}
	return nil
}

func (f *fakeStaffMod) ListReports(_ context.Context, _ string, _ int) ([]core.Report, error) {
	return nil, nil
}

func (f *fakeStaffMod) ResolveReport(_ context.Context, _, _, _ string) error { return nil }

func setupStaffProfileHarness(t *testing.T) (*Server, *fakeCore, *store.Memory, *fakeStaffMod, string, string, string) {
	t.Helper()
	s, fc, db := newTestAPI(t)

	adminID := "acct-admin@x.test"
	modID := "acct-mod@x.test"
	memberID := "acct-member@x.test"

	fc.accounts["admin@x.test"] = "password-Admin-1"
	fc.accounts["mod@x.test"] = "password-Mod-1"
	fc.accounts["member@x.test"] = "password-Mem-1"
	fc.verified["admin@x.test"] = true
	fc.verified["mod@x.test"] = true
	fc.verified["member@x.test"] = true
	fc.profile = [3]string{"ES", "1999-04-02", "Regular Player"}
	fc.links[memberID] = "1111222233334444"
	fc.presence = map[string]core.Presence{
		memberID: {Namespace: "switch", TitleID: "0100E65002BB8000", Client: "harbor", Since: time.Now()},
	}

	c := companion.New(db)
	c.History = apiHistory{}
	c.Catalogue = func(context.Context) map[string]string {
		return map[string]string{"0100E65002BB8000": "Mario Kart 8 Deluxe"}
	}
	s.Companion = c

	fm := &fakeStaffMod{
		fc: fc,
		accounts: []core.ModeratedAccount{
			{
				ID:            memberID,
				Email:         "member@x.test",
				DisplayName:   "Regular Player",
				Status:        "active",
				EmailVerified: false,
				CreatedAt:     time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC),
			},
			{
				ID:          modID,
				Email:       "mod@x.test",
				DisplayName: "Moderator",
				Status:      "active",
			},
		},
		bans: map[string]string{},
	}
	s.Moderation = fm
	s.AdminIDs = []string{adminID}

	var mu sync.Mutex
	rolesByID := map[string][]string{
		adminID:  {"admin"},
		modID:    {"moderator"},
		memberID: {},
	}
	restrictedByID := map[string]bool{}
	warningsByID := map[string][]chat.ModerationAction{}

	chatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/internal/accounts/") && strings.HasSuffix(p, "/community"):
			acct := strings.TrimSuffix(strings.TrimPrefix(p, "/internal/accounts/"), "/community")
			_ = json.NewEncoder(w).Encode(map[string]any{"Roles": rolesByID[acct]})
		case strings.HasPrefix(p, "/internal/community/members/") && strings.HasSuffix(p, "/moderate"):
			target := strings.TrimSuffix(strings.TrimPrefix(p, "/internal/community/members/"), "/moderate")
			var in struct {
				Actor  string `json:"actor"`
				Action string `json:"action"`
				Hours  int    `json:"hours"`
				Reason string `json:"reason"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Action == "restrict" {
				restrictedByID[target] = true
			} else if in.Action == "restore" {
				restrictedByID[target] = false
			}
			warningsByID[target] = append([]chat.ModerationAction{{
				At: time.Now().UTC(), Action: in.Action, Hours: in.Hours, Reason: in.Reason, Actor: in.Actor,
			}}, warningsByID[target]...)
			_ = json.NewEncoder(w).Encode(chat.MemberModerationInfo{
				AccountID:     target,
				Enrolled:      true,
				Roles:         rolesByID[target],
				Restricted:    restrictedByID[target],
				WarningsCount: len(warningsByID[target]),
				RecentActions: warningsByID[target],
			})
		case strings.HasPrefix(p, "/internal/community/members/"):
			target := strings.TrimPrefix(p, "/internal/community/members/")
			_ = json.NewEncoder(w).Encode(chat.MemberModerationInfo{
				AccountID:     target,
				Enrolled:      true,
				Roles:         rolesByID[target],
				Restricted:    restrictedByID[target],
				WarningsCount: len(warningsByID[target]),
				RecentActions: warningsByID[target],
			})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(chatSrv.Close)

	rewSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"account":  map[string]any{"account_id": memberID, "balance": 120, "frozen": false},
			"equipped": map[string]string{"badge": "badge-founder"},
			"redemptions": []map[string]any{
				{"item_id": "badge-founder", "state": "granted"},
				{"item_id": "icon-crown", "state": "granted"},
			},
		})
	}))
	t.Cleanup(rewSrv.Close)

	s.Chat = &chat.Client{
		BaseURL:           chatSrv.URL,
		Key:               "k",
		HTTP:              chatSrv.Client(),
		CommunityEligible: func(context.Context, string) bool { return true },
	}
	s.Rewards = rewards.New(rewSrv.URL, "ik", "ak")

	adminTok := mintFor(t, s, "admin@x.test", "password-Admin-1")
	modTok := mintFor(t, s, "mod@x.test", "password-Mod-1")
	memberTok := mintFor(t, s, "member@x.test", "password-Mem-1")
	fc.verified["member@x.test"] = false
	fc.twoFactor["member@x.test"] = true
	return s, fc, db, fm, adminTok, modTok, memberTok
}

func TestStaffPlayerInspectionAndModeration(t *testing.T) {
	s, fc, db, _, adminTok, modTok, memberTok := setupStaffProfileHarness(t)
	memberID := "acct-member@x.test"
	modID := "acct-mod@x.test"
	adminID := "acct-admin@x.test"

	// Make target member invisible to test that staff inspection still reveals activity and presence.
	_, _ = s.DB.SetCommunityPresence(context.Background(), memberID, "invisible", false, store.PresenceOptions{Audience: "nobody"})

	// 1. Regular member opening non-friend player card receives NO staff object and gets 403 on moderate.
	memCardRec := do(t, s, http.MethodGet, "/api/v1/me/community/players/"+memberID, memberTok, nil)
	if memCardRec.Code != http.StatusOK || strings.Contains(memCardRec.Body.String(), `"staff"`) {
		t.Fatalf("regular member should not see staff view: %d %s", memCardRec.Code, memCardRec.Body.String())
	}
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+modID+"/moderate", memberTok, map[string]any{"action": "warn", "reason": "x"}); r.Code != http.StatusForbidden {
		t.Fatalf("regular member moderate = %d, want 403", r.Code)
	}

	// 2. Plugin token (`community-*`) never gets staff inspection even for admin account.
	_ = db.CreateAPIToken(context.Background(), "community-plugin-1", s.Sessions.HashToken("plugin-tok-1"), adminID, fc.sessions["admin@x.test"], time.Now().Add(time.Hour))
	fc.sessions["plugin-sess"] = "admin@x.test"
	// Re-bind community-plugin-1 to live session key:
	_ = db.RevokeAPIToken(context.Background(), "community-plugin-1")
	adminSess := ""
	for sid, em := range fc.sessions {
		if em == "admin@x.test" {
			adminSess = sid
			break
		}
	}
	_ = db.CreateAPIToken(context.Background(), "community-plugin-1", s.Sessions.HashToken("plugin-tok-1"), adminID, adminSess, time.Now().Add(time.Hour))
	if r := do(t, s, http.MethodGet, "/api/v1/me/community/players/"+memberID, "plugin-tok-1", nil); r.Code != http.StatusOK || strings.Contains(r.Body.String(), `"staff"`) {
		t.Fatalf("plugin token must not receive staff view: %d %s", r.Code, r.Body.String())
	}

	// 3. Moderator receives full non-friend and friend inspection (email, recent games, rewards, linked switch, harbor presence).
	modCardRec := do(t, s, http.MethodGet, "/api/v1/me/community/players/"+memberID, modTok, nil)
	body := modCardRec.Body.String()
	for _, want := range []string{
		`"viewer_role":"moderator"`,
		`"email":"member@x.test"`,
		`"two_factor_enabled":true`,
		`"Mario Kart 8 Deluxe"`,
		`"namespace":"switch"`,
		`"console":"Harbor"`,
		`"balance":120`,
		`"badge_count":1`,
		`"can_warn":true`,
		`"can_ban":true`,
		`"can_manage_roles":false`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("mod card missing %s in %s", want, body)
		}
	}
	fc.friends[modID] = []string{memberID}
	fc.friends[adminID] = []string{memberID}
	if r := do(t, s, http.MethodGet, "/api/v1/me/friends/"+memberID+"/profile", modTok, nil); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"staff"`) || !strings.Contains(r.Body.String(), `"email":"member@x.test"`) {
		t.Fatalf("mod friend profile missing staff view: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, http.MethodGet, "/api/v1/me/friends/"+memberID+"/profile", "plugin-tok-1", nil); r.Code != http.StatusOK || strings.Contains(r.Body.String(), `"staff"`) {
		t.Fatalf("plugin token friend profile must not receive staff view: %d %s", r.Code, r.Body.String())
	}

	// 4. Moderator cannot moderate admin or another moderator, nor ban without reason.
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+adminID+"/moderate", modTok, map[string]any{"action": "warn", "reason": "nope"}); r.Code != http.StatusForbidden {
		t.Fatalf("mod on admin = %d, want 403", r.Code)
	}
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+memberID+"/moderate", modTok, map[string]any{"action": "ban", "reason": "  "}); r.Code != http.StatusBadRequest {
		t.Fatalf("blank ban reason = %d, want 400", r.Code)
	}

	// 5. Moderator warns & restricts regular member; admin can moderate a moderator and ban/unban regular member.
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+memberID+"/moderate", modTok, map[string]any{"action": "warn", "reason": "Watch language"}); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"warnings_count":1`) {
		t.Fatalf("warn failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+memberID+"/moderate", modTok, map[string]any{"action": "restrict", "hours": 24, "reason": "Spamming"}); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"can_restore_chat":true`) {
		t.Fatalf("restrict failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+modID+"/moderate", adminTok, map[string]any{"action": "warn", "reason": "Escalated"}); r.Code != http.StatusOK {
		t.Fatalf("admin on mod failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+adminID+"/moderate", adminTok, map[string]any{"action": "ban", "reason": "self"}); r.Code != http.StatusForbidden {
		t.Fatalf("admin on self = %d, want 403", r.Code)
	}

	banRec := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+memberID+"/moderate", adminTok, map[string]any{"action": "ban", "reason": "Severe abuse"})
	if banRec.Code != http.StatusOK || !strings.Contains(banRec.Body.String(), `"action":"ban"`) || !strings.Contains(banRec.Body.String(), `"status":"banned"`) || !strings.Contains(banRec.Body.String(), `"can_unban":true`) {
		t.Fatalf("ban failed: %d %s", banRec.Code, banRec.Body.String())
	}
	if b, err := db.GetBan(context.Background(), memberID); err != nil || !b.Banned || b.Reason != "Severe abuse" {
		t.Fatalf("ban not recorded in DB: %+v err=%v", b, err)
	}
	// Member's bearer token was revoked on ban.
	if r := do(t, s, http.MethodGet, "/api/v1/me", memberTok, nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("banned member token still active: %d", r.Code)
	}
	if unbanRec := do(t, s, http.MethodPost, "/api/v1/me/community/players/"+memberID+"/moderate", adminTok, map[string]any{"action": "unban", "reason": "Appeal accepted"}); unbanRec.Code != http.StatusOK || !strings.Contains(unbanRec.Body.String(), `"status":"active"`) || !strings.Contains(unbanRec.Body.String(), `"can_ban":true`) {
		t.Fatalf("unban failed: %d %s", unbanRec.Code, unbanRec.Body.String())
	}
}
