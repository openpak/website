package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openpak/website/internal/store"
)

// fakePakka is just enough of Pakka's publisher admin API to drive the page.
type fakePakka struct {
	mu           sync.Mutex
	killed       bool
	drafts       map[string]*pakkaDraft
	order        []string
	calls        []string
	approver     string
	edit         pakkaEdit
	reason       string
	down         bool
	lastPlan     *pakkaSplatfestPlan
	cancelledS3  string
	proposeCount int
}

func newFakePakka() *fakePakka {
	at := time.Date(2026, 11, 4, 9, 30, 0, 0, time.UTC)
	f := &fakePakka{drafts: map[string]*pakkaDraft{}, order: []string{"a1b2c3d4", "e5f6a7b8", "99887766"}}
	post := pakkaAction{Tool: "openverse.post", Category: "highlights", Body: "Best of OpenVerse\nA <b>great</b> week for Splatoon drawings."}
	post.Community.Name = "Announcements"
	f.drafts["a1b2c3d4"] = &pakkaDraft{ID: "a1b2c3d4", Action: post, Preview: "post to Announcements: Best of OpenVerse A great week", CreatedBy: "model", CreatedAt: at, Status: "pending"}
	news := pakkaAction{Tool: "news.publish", Category: "news", Title: "Maintenance window", Body: "Servers restart on Friday."}
	f.drafts["e5f6a7b8"] = &pakkaDraft{ID: "e5f6a7b8", Action: news, Preview: `News "Maintenance window"`, CreatedBy: "model", CreatedAt: at.Add(time.Hour), Status: "pending"}
	tmpl := pakkaAction{Tool: "openverse.post", Category: "splatfest", Template: "result"}
	f.drafts["99887766"] = &pakkaDraft{ID: "99887766", Action: tmpl, Preview: "Team Pizza won the Pizza vs Pasta Splatfest!", CreatedBy: "system:events", CreatedAt: at.Add(2 * time.Hour), Status: "pending"}
	return f
}

func (f *fakePakka) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, `{"error":"down"}`, http.StatusBadGateway)
		return
	}
	if r.Header.Get("X-Admin-Key") != "pk-admin" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	f.approver = r.Header.Get("X-Approver")
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	enc := json.NewEncoder(w)
	switch {
	case r.URL.Path == "/v1/publisher/advice" && r.Method == "POST":
		_ = enc.Encode(map[string]string{"text": "<script>draft</script>"})
	case r.URL.Path == "/v1/publisher/status":
		_ = enc.Encode(pakkaStatus{StaffAdvice: true, Usage: map[string]modelUsage{"Chat": {Calls: 2, Escalations: 1}}, Killed: f.killed, Configured: true, CategoriesOn: []string{"highlights", "news", "splatfest"},
			AutoCategory: []string{"news_mirror", "splatfest"}, Queue: map[string]int{"pending": 3}})
	case r.URL.Path == "/v1/publisher/drafts" && r.Method == http.MethodGet:
		var out []*pakkaDraft
		for _, id := range f.order {
			if d := f.drafts[id]; d.Status == "pending" || r.URL.Query().Get("status") == "all" {
				out = append(out, d)
			}
		}
		_ = enc.Encode(map[string]any{"drafts": out})
	case r.URL.Path == "/v1/publisher/kill":
		f.killed = true
		_ = enc.Encode(map[string]bool{"killed": true})
	case r.URL.Path == "/v1/splatfest/status" && r.Method == http.MethodGet:
		at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
		end := at.Add(24 * time.Hour)
		_ = enc.Encode(pakkaSplatfestSnapshot{
			CheckedAt:       at,
			CanGrantRewards: true,
			Games: map[string]pakkaSplatfestGame{
				"s1": {
					Game: "s1", Label: "Splatoon 1 (Wii U)", Configured: true, Reachable: true, CanPublish: true,
					PublishNote: "Builds BOSS optdat2 BYAML via Rotationator.",
					Current: &pakkaSplatfestFest{
						Game: "s1", ID: "2001", Phase: "live", Start: &at, End: &end,
						Teams: []pakkaSplatfestTeam{
							{Index: 0, Name: "Cats", Participants: 12, Matches: 20, Wins: 11, WinPercent: 55.0},
							{Index: 1, Name: "Dogs", Participants: 10, Matches: 20, Wins: 9, WinPercent: 45.0},
						},
					},
				},
				"s2": {
					Game: "s2", Label: "Splatoon 2 (Switch)", Configured: true, Reachable: true, CanPublish: false,
					PublishNote: "Read-only monitoring until a native fesdata/ BCAT pack generator exists.",
				},
				"s3": {
					Game: "s3", Label: "Splatoon 3 (Switch)", Configured: true, Reachable: true, CanPublish: true,
					PublishNote: "Upserts/cancels fests in NPLN Postgres (GetFestDecryptionKey and GetFestResult remain console-research gaps).",
					Fests: []pakkaSplatfestFest{
						{Game: "s3", ID: "JUEA-00201", Title: "Winter Solstice", Phase: "scheduled", Start: &at, End: &end},
					},
				},
			},
		})
	case r.URL.Path == "/v1/splatfest/dry-run" && r.Method == http.MethodPost:
		var plan pakkaSplatfestPlan
		if err := json.NewDecoder(r.Body).Decode(&plan); err != nil {
			http.Error(w, `{"error":"bad json"}`, http.StatusBadRequest)
			return
		}
		f.lastPlan = &plan
		_ = enc.Encode(pakkaSplatfestDryRun{
			OK: true, Game: plan.Game, ID: plan.ID,
			Message: "Dry-run succeeded without writing BOSS or NPLN",
			Bytes:   4096, SHA256: "deadbeef1234", Plan: plan,
		})
	case r.URL.Path == "/v1/splatfest/propose" && r.Method == http.MethodPost:
		var plan pakkaSplatfestPlan
		if err := json.NewDecoder(r.Body).Decode(&plan); err != nil {
			http.Error(w, `{"error":"bad json"}`, http.StatusBadRequest)
			return
		}
		f.lastPlan = &plan
		f.proposeCount++
		id := "sf112233"
		at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
		f.drafts[id] = &pakkaDraft{
			ID: id,
			Action: pakkaAction{
				Tool:      "splatfest.publish",
				Category:  "splatfest",
				Splatfest: &plan,
			},
			Preview:   "Splatfest " + plan.Game + " " + plan.ID + ": " + strings.Join(plan.Teams, " vs "),
			CreatedBy: "staff:" + f.approver,
			CreatedAt: at,
			Status:    "pending",
		}
		f.order = append(f.order, id)
		w.WriteHeader(http.StatusAccepted)
		_ = enc.Encode(pakkaSplatfestProposeResp{
			Mode:    "queued",
			DraftID: id,
			DryRun: pakkaSplatfestDryRun{
				OK: true, Game: plan.Game, ID: plan.ID,
				Message: "Validated dry-run before queueing",
				Bytes:   4096, SHA256: "deadbeef1234", Plan: plan,
			},
		})
	case r.URL.Path == "/v1/splatfest/reward/preview" && r.Method == http.MethodPost:
		var plan pakkaSplatfestRewardPlan
		if err := json.NewDecoder(r.Body).Decode(&plan); err != nil {
			http.Error(w, `{"error":"bad json"}`, http.StatusBadRequest)
			return
		}
		_ = enc.Encode(pakkaSplatfestRewardPreview{
			OK: true, Game: plan.Game, FestID: plan.FestID, FestTitle: "Cats vs Dogs",
			ItemID: plan.ItemID, Kind: plan.Kind, Reason: plan.Reason,
			MinMatches: plan.MinMatches, WinnerOnly: plan.WinnerOnly, Team: plan.Team,
			WinningTeam: "Cats", TotalParticipants: 12, EligibleCount: 10, UnlinkedCount: 2,
			CanGrant: true, Plan: plan,
		})
	case r.URL.Path == "/v1/splatfest/reward/propose" && r.Method == http.MethodPost:
		var plan pakkaSplatfestRewardPlan
		if err := json.NewDecoder(r.Body).Decode(&plan); err != nil {
			http.Error(w, `{"error":"bad json"}`, http.StatusBadRequest)
			return
		}
		f.proposeCount++
		id := "rw112233"
		at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
		f.drafts[id] = &pakkaDraft{
			ID: id,
			Action: pakkaAction{
				Tool:            "splatfest.reward",
				Category:        "splatfest",
				SplatfestReward: &plan,
			},
			Preview:   "grant " + plan.Kind + " reward " + plan.ItemID + " for " + plan.Game + " Splatfest " + plan.FestID,
			CreatedBy: "staff:" + f.approver,
			CreatedAt: at,
			Status:    "pending",
		}
		f.order = append(f.order, id)
		w.WriteHeader(http.StatusAccepted)
		_ = enc.Encode(pakkaSplatfestRewardProposeResp{
			Mode: "queued", DraftID: id,
			Preview: pakkaSplatfestRewardPreview{
				OK: true, Game: plan.Game, FestID: plan.FestID, ItemID: plan.ItemID,
				Kind: plan.Kind, Reason: plan.Reason, MinMatches: plan.MinMatches,
				TotalParticipants: 12, EligibleCount: 10, CanGrant: true, Plan: plan,
			},
		})
	case strings.HasPrefix(r.URL.Path, "/v1/splatfest/s3/") && r.Method == http.MethodDelete:
		f.cancelledS3 = strings.TrimPrefix(r.URL.Path, "/v1/splatfest/s3/")
		_ = enc.Encode(map[string]any{"deleted": true, "id": f.cancelledS3})
	case strings.HasPrefix(r.URL.Path, "/v1/publisher/drafts/"):
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/publisher/drafts/"), "/")
		d := f.drafts[parts[0]]
		if d == nil {
			http.Error(w, `{"error":"no such draft"}`, http.StatusNotFound)
			return
		}
		switch {
		case len(parts) == 1:
			_ = enc.Encode(map[string]any{"draft": d, "history": []pakkaAudit{
				{Time: d.CreatedAt, Actor: d.CreatedBy, Event: "queued", DraftID: d.ID, Detail: d.Preview}}})
		case parts[1] == "approve":
			if f.killed {
				http.Error(w, `{"error":"publishing is switched off (kill switch)"}`, http.StatusServiceUnavailable)
				return
			}
			f.edit = pakkaEdit{}
			_ = json.NewDecoder(r.Body).Decode(&f.edit)
			if f.edit.Body != "" {
				orig := d.Action
				d.Original, d.Action.Body, d.EditedBy = &orig, f.edit.Body, f.approver
			}
			d.Status, d.Reviewer = "published", f.approver
			_ = enc.Encode(d)
		case parts[1] == "reject":
			var req struct{ Reason string }
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.reason = req.Reason
			d.Status, d.Reviewer, d.RejectReason = "rejected", f.approver, req.Reason
			_ = enc.Encode(d)
		}
	default:
		http.NotFound(w, r)
	}
}

func pakkaAdmin(t *testing.T) (*Server, *http.ServeMux, *fakePakka, *store.Memory) {
	t.Helper()
	s, db, _ := newAdmin(t)
	_ = db.PutWebSession(context.Background(), store.WebSession{CoreSessionID: "sess-admin", AccountID: "acct-admin"})
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	return s, mux, newFakePakka(), db
}

func pakkaPost(mux *http.ServeMux, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestAdminPakkaQueue(t *testing.T) {
	s, mux, fp, db := pakkaAdmin(t)

	// Without Pakka configured the section is not in the nav and the page is not there.
	if rec := get(mux, "/admin/pakka"); rec.Code != http.StatusNotFound {
		t.Fatalf("no pakka: %d", rec.Code)
	}
	if strings.Contains(get(mux, "/admin/users").Body.String(), "/admin/pakka") {
		t.Error("the nav shows a section with no backend")
	}

	srv := httptest.NewServer(fp)
	defer srv.Close()
	s.Pakka = NewPakkaAPI(srv.URL, "pk-admin")

	rec := get(mux, "/admin/pakka")
	body := rec.Body.String()
	for _, want := range []string{"settings-nav", `href="/admin/pakka"`, "Maintenance window", "Best of OpenVerse", "Announcements", "Waiting (3)", "Switch publishing off"} {
		if rec.Code != 200 || !strings.Contains(body, want) {
			t.Errorf("queue lacks %q (%d)", want, rec.Code)
		}
	}
	if strings.Contains(body, "<b>great</b>") {
		t.Error("model text was not escaped")
	}

	// Edit then approve: the page sends only what changed, under the staff member's name.
	rec = get(mux, "/admin/pakka/a1b2c3d4")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="body"`) || !strings.Contains(rec.Body.String(), "Reject") {
		t.Fatalf("review page: %d", rec.Code)
	}
	if rec := pakkaPost(mux, "/admin/pakka/a1b2c3d4/approve", url.Values{"body": {"Best of OpenVerse\nA calm week."}}); rec.Code != http.StatusForbidden {
		t.Errorf("no csrf: %d", rec.Code)
	}
	rec = pakkaPost(mux, "/admin/pakka/a1b2c3d4/approve", url.Values{"csrf": {"tok-sess-admin"}, "body": {"Best of OpenVerse\nA calm week."}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/a1b2c3d4?m=approved" {
		t.Fatalf("approve: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if fp.edit.Body != "Best of OpenVerse\nA calm week." || fp.approver != "Root" {
		t.Errorf("edit=%+v approver=%q", fp.edit, fp.approver)
	}

	// Approving as written sends no edit.
	fp.edit = pakkaEdit{}
	rec = pakkaPost(mux, "/admin/pakka/e5f6a7b8/approve", url.Values{"csrf": {"tok-sess-admin"}, "title": {"Maintenance window"}, "body": {"Servers restart on Friday."}})
	if rec.Code != http.StatusSeeOther || fp.edit != (pakkaEdit{}) {
		t.Errorf("unchanged approve: %d edit=%+v", rec.Code, fp.edit)
	}

	// A templated post cannot be edited through the form either.
	fp.edit = pakkaEdit{}
	pakkaPost(mux, "/admin/pakka/99887766/approve", url.Values{"csrf": {"tok-sess-admin"}, "body": {"smuggled"}})
	if fp.edit.Body != "" {
		t.Error("a templated draft was edited")
	}

	// Both decisions are in the website's own audit log.
	audit, _ := db.ListAudit(context.Background(), 20)
	var kinds []string
	for _, a := range audit {
		kinds = append(kinds, a.Action)
	}
	if !strings.Contains(strings.Join(kinds, " "), "pakka.approve") {
		t.Errorf("audit lacks the approval: %v", kinds)
	}
}

func TestAdminPakkaRejectKillAndFailure(t *testing.T) {
	s, mux, fp, _ := pakkaAdmin(t)
	srv := httptest.NewServer(fp)
	defer srv.Close()
	s.Pakka = NewPakkaAPI(srv.URL, "pk-admin")

	// A rejection needs a reason.
	if rec := pakkaPost(mux, "/admin/pakka/a1b2c3d4/reject", url.Values{"csrf": {"tok-sess-admin"}, "reason": {"  "}}); rec.Code != http.StatusBadRequest {
		t.Errorf("empty reason: %d", rec.Code)
	}
	rec := pakkaPost(mux, "/admin/pakka/a1b2c3d4/reject", url.Values{"csrf": {"tok-sess-admin"}, "reason": {"Not accurate"}})
	if rec.Code != http.StatusSeeOther || fp.reason != "Not accurate" {
		t.Fatalf("reject: %d %q", rec.Code, fp.reason)
	}
	if body := get(mux, "/admin/pakka/a1b2c3d4?m=rejected").Body.String(); !strings.Contains(body, "Not accurate") || !strings.Contains(body, "Rejected. Nothing was published.") {
		t.Error("the rejection and its reason are not shown")
	}

	// The kill switch needs the confirmation box; once on, the page says so and approvals are refused with Pakka's words.
	if rec := pakkaPost(mux, "/admin/pakka/kill", url.Values{"csrf": {"tok-sess-admin"}}); rec.Code != http.StatusBadRequest || fp.killed {
		t.Errorf("kill without confirmation: %d", rec.Code)
	}
	if rec := pakkaPost(mux, "/admin/pakka/kill", url.Values{"csrf": {"tok-sess-admin"}, "confirm": {"1"}}); rec.Code != http.StatusSeeOther || !fp.killed {
		t.Fatalf("kill: %d", rec.Code)
	}
	if body := get(mux, "/admin/pakka").Body.String(); !strings.Contains(body, "Publishing is switched off") || strings.Contains(body, "Switch publishing off") {
		t.Error("the page does not show the switch as on")
	}
	rec = pakkaPost(mux, "/admin/pakka/e5f6a7b8/approve", url.Values{"csrf": {"tok-sess-admin"}})
	if rec.Code == http.StatusSeeOther || !strings.Contains(rec.Body.String(), "kill switch") {
		t.Errorf("approve while killed: %d %s", rec.Code, rec.Body)
	}

	// Pakka down says so inside the shell; an unknown draft is a 404.
	if rec := get(mux, "/admin/pakka/nope"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown draft: %d", rec.Code)
	}
	fp.down = true
	rec = get(mux, "/admin/pakka")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Pakka did not answer") {
		t.Errorf("down: %d", rec.Code)
	}
}

func TestAdminPakkaSplatfest(t *testing.T) {
	s, mux, fp, db := pakkaAdmin(t)
	if rec := get(mux, "/admin/pakka/splatfest"); rec.Code != http.StatusNotFound {
		t.Fatalf("no pakka splatfest: %d", rec.Code)
	}
	srv := httptest.NewServer(fp)
	defer srv.Close()
	s.Pakka = NewPakkaAPI(srv.URL, "pk-admin")

	// Queue page links to /admin/pakka/splatfest.
	if body := get(mux, "/admin/pakka").Body.String(); !strings.Contains(body, `href="/admin/pakka/splatfest"`) {
		t.Error("/admin/pakka lacks Splatfests link")
	}

	// Status view renders S1, S2 (read-only note), and S3 (scheduled fest + cancel form).
	rec := get(mux, "/admin/pakka/splatfest")
	body := rec.Body.String()
	for _, want := range []string{
		"Splatoon 1 (Wii U)", "Cats", "Dogs",
		"Splatoon 2 (Switch)", "Read-only monitoring until a native fesdata/ BCAT pack generator exists.",
		"Splatoon 3 (Switch)", "JUEA-00201", "/admin/pakka/splatfest/s3/JUEA-00201/cancel",
	} {
		if rec.Code != 200 || !strings.Contains(body, want) {
			t.Errorf("splatfest page lacks %q (%d)", want, rec.Code)
		}
	}

	// Missing CSRF is rejected.
	if rec := pakkaPost(mux, "/admin/pakka/splatfest/propose", url.Values{"game": {"s1"}}); rec.Code != http.StatusForbidden {
		t.Errorf("missing csrf: %d", rec.Code)
	}

	// Dry-run validates without queueing or redirecting.
	rec = pakkaPost(mux, "/admin/pakka/splatfest/propose", url.Values{
		"csrf":     {"tok-sess-admin"},
		"game":     {"s1"},
		"mode":     {"dry-run"},
		"id":       {"2101"},
		"team_a":   {"Coffee"},
		"team_b":   {"Tea"},
		"stage_1":  {"0"},
		"stage_2":  {"1"},
		"stage_3":  {"2"},
		"announce": {"2026-12-20T00:00"},
		"start":    {"2026-12-21T00:00"},
		"end":      {"2026-12-22T00:00"},
		"result":   {"2026-12-22T01:00"},
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Dry-run passed") || !strings.Contains(rec.Body.String(), "deadbeef1234") || fp.proposeCount != 0 {
		t.Fatalf("dry-run failed: code=%d proposed=%d body=%s", rec.Code, fp.proposeCount, rec.Body.String())
	}

	// Proposing queues a splatfest.publish draft, writes audit, and redirects to draft review.
	rec = pakkaPost(mux, "/admin/pakka/splatfest/propose", url.Values{
		"csrf":               {"tok-sess-admin"},
		"game":               {"s3"},
		"mode":               {"propose"},
		"id":                 {"JUEA-00202"},
		"title":              {"Winter Jam"},
		"team_1":             {"Snow"},
		"team_2":             {"Rain"},
		"team_3":             {"Sun"},
		"game_data":          {"v1"},
		"game_data_revision": {"2"},
		"regions":            {"us,eu,jp"},
		"announce":           {"2026-12-23T00:00:00Z"},
		"start":              {"2026-12-24T00:00:00Z"},
		"mid":                {"2026-12-24T12:00:00Z"},
		"end":                {"2026-12-25T00:00:00Z"},
		"close":              {"2026-12-25T02:00:00Z"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/sf112233" || fp.proposeCount != 1 {
		t.Fatalf("propose: code=%d loc=%q proposed=%d", rec.Code, rec.Header().Get("Location"), fp.proposeCount)
	}

	// Draft page renders structured Splatfest fields without an editable textarea.
	draftBody := get(mux, "/admin/pakka/sf112233").Body.String()
	for _, want := range []string{"Splatfest publish", "Splatoon 3 JUEA-00202", "Winter Jam", "Snow", "Rain", "Sun", "JUEA-00202", "cannot be edited in place"} {
		if !strings.Contains(draftBody, want) {
			t.Errorf("draft page lacks %q", want)
		}
	}
	if strings.Contains(draftBody, `name="body"`) {
		t.Error("splatfest draft unexpectedly shows editable body textarea")
	}

	// Approving the splatfest draft sends an empty edit payload.
	fp.edit = pakkaEdit{Body: "stale"}
	rec = pakkaPost(mux, "/admin/pakka/sf112233/approve", url.Values{"csrf": {"tok-sess-admin"}, "body": {"smuggled"}})
	if rec.Code != http.StatusSeeOther || fp.edit != (pakkaEdit{}) {
		t.Fatalf("approve splatfest: code=%d edit=%+v", rec.Code, fp.edit)
	}

	// Cancelling S3 fest requires CSRF, deletes via Pakka, writes audit, and flashes cleanly.
	if rec := pakkaPost(mux, "/admin/pakka/splatfest/s3/JUEA-00201/cancel", url.Values{}); rec.Code != http.StatusForbidden {
		t.Errorf("cancel without csrf: %d", rec.Code)
	}
	rec = pakkaPost(mux, "/admin/pakka/splatfest/s3/JUEA-00201/cancel", url.Values{"csrf": {"tok-sess-admin"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/splatfest?m=cancelled" || fp.cancelledS3 != "JUEA-00201" {
		t.Fatalf("cancel s3: code=%d loc=%q cancelled=%q", rec.Code, rec.Header().Get("Location"), fp.cancelledS3)
	}
	if body := get(mux, "/admin/pakka/splatfest?m=cancelled").Body.String(); !strings.Contains(body, "Scheduled Splatoon 3 Splatfest cancelled.") {
		t.Error("cancelled flash not shown")
	}

	audit, _ := db.ListAudit(context.Background(), 20)
	var kinds []string
	for _, a := range audit {
		kinds = append(kinds, a.Action)
	}
	joined := strings.Join(kinds, " ")
	if !strings.Contains(joined, "pakka.splatfest.propose") || !strings.Contains(joined, "pakka.splatfest.cancel") {
		t.Errorf("audit missing splatfest actions: %v", kinds)
	}

	// S2 dry-run form parses teams, hex colors, and special_stage.
	rec = pakkaPost(mux, "/admin/pakka/splatfest/propose", url.Values{
		"csrf":          {"tok-sess-admin"},
		"game":          {"s2"},
		"mode":          {"dry-run"},
		"id":            {"15"},
		"team_a":        {"Ketchup"},
		"team_b":        {"Mayo"},
		"color_a":       {"#ff0000"},
		"color_b":       {"#ffffff"},
		"special_stage": {"2"},
		"announce":      {"2026-12-20T00:00:00Z"},
		"start":         {"2026-12-21T00:00:00Z"},
		"end":           {"2026-12-22T00:00:00Z"},
		"result":        {"2026-12-22T01:00:00Z"},
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Dry-run passed") || fp.lastPlan == nil || fp.lastPlan.Game != "s2" || len(fp.lastPlan.Colors) != 2 || fp.lastPlan.SpecialStage == nil || *fp.lastPlan.SpecialStage != 2 {
		t.Fatalf("s2 dry-run: code=%d plan=%+v", rec.Code, fp.lastPlan)
	}

	// Rewards preview renders eligible counts without proposing.
	beforePropose := fp.proposeCount
	rec = pakkaPost(mux, "/admin/pakka/splatfest/reward", url.Values{
		"csrf":        {"tok-sess-admin"},
		"mode":        {"preview"},
		"game":        {"s1"},
		"fest_id":     {"2001"},
		"item_id":     {"badge-event-first-splatfest"},
		"kind":        {"event"},
		"min_matches": {"2"},
		"winner_only": {"1"},
		"reason":      {"Splatfest #2001 winners"},
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "10 eligible out of 12 linked participant(s)") || fp.proposeCount != beforePropose {
		t.Fatalf("reward preview: code=%d proposed=%d body=%s", rec.Code, fp.proposeCount, rec.Body.String())
	}

	// Rewards propose queues splatfest.reward draft, writes audit, and renders non-editable review page.
	rec = pakkaPost(mux, "/admin/pakka/splatfest/reward", url.Values{
		"csrf":        {"tok-sess-admin"},
		"mode":        {"propose"},
		"game":        {"s1"},
		"fest_id":     {"2001"},
		"item_id":     {"badge-event-first-splatfest"},
		"kind":        {"event"},
		"min_matches": {"1"},
		"reason":      {"Splatfest #2001 badge"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/rw112233" || fp.proposeCount != beforePropose+1 {
		t.Fatalf("reward propose: code=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	rwBody := get(mux, "/admin/pakka/rw112233").Body.String()
	for _, want := range []string{"Splatfest reward grant", "badge-event-first-splatfest", "Splatfest #2001 badge", "cannot be edited in place"} {
		if !strings.Contains(rwBody, want) {
			t.Errorf("reward draft page lacks %q", want)
		}
	}
	if strings.Contains(rwBody, "<textarea id=\"body\"") {
		t.Error("reward draft unexpectedly shows editable body textarea")
	}
	audit2, _ := db.ListAudit(context.Background(), 20)
	foundRewardAudit := false
	for _, a := range audit2 {
		if a.Action == "pakka.splatfest.reward.propose" {
			foundRewardAudit = true
		}
	}
	if !foundRewardAudit {
		t.Error("audit missing pakka.splatfest.reward.propose")
	}
}

func TestCommunityDraft(t *testing.T) {
	s, mux, _, _ := pakkaAdmin(t)
	calls := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var a pakkaAction
		if r.URL.Path != "/v1/publisher/drafts" || r.Header.Get("X-Approver") != "web:acct-admin" || json.NewDecoder(r.Body).Decode(&a) != nil || a.Tool != "community.publish" || a.Bulletin != "cup" || a.Revision != 1 {
			t.Error("wrong proposal")
		}
		w.Write([]byte(`{"draft_id":"draft-id"}`))
	}))
	defer backend.Close()
	s.Pakka = NewPakkaAPI(backend.URL, "pk-admin")
	f := url.Values{"title": {"Weekend"}, "body": {"Sunday"}, "bulletin": {"cup"}, "revision": {"1"}}
	if w := pakkaPost(mux, "/admin/pakka/community", f); w.Code != 403 {
		t.Fatal("missing csrf accepted")
	}
	f.Set("csrf", "tok-sess-admin")
	if w := pakkaPost(mux, "/admin/pakka/community", f); w.Code != 303 || w.Header().Get("Location") != "/admin/pakka/draft-id" || calls != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestPrivateAdvice(t *testing.T) {
	s, mux, fp, _ := pakkaAdmin(t)
	srv := httptest.NewServer(fp)
	defer srv.Close()
	s.Pakka = NewPakkaAPI(srv.URL, "pk-admin")
	v := url.Values{"csrf": {"tok-sess-admin"}, "text": {"facts"}, "kind": {"investigation"}}
	if rec := pakkaPost(mux, "/admin/pakka/advice", v); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
	v.Set("confirm", "1")
	rec := pakkaPost(mux, "/admin/pakka/advice", v)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "&lt;script&gt;draft") || !strings.Contains(rec.Body.String(), "50.0% of calls") {
		t.Fatalf("private response %d", rec.Code)
	}
}

func TestCommunityReviewShowsSubmittedAudience(t *testing.T) {
	s, mux, _, _ := pakkaAdmin(t)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/publisher/drafts/abcd1234" || r.Method != "GET" {
			t.Error("unexpected request")
		}
		w.Write([]byte(`{"draft":{"id":"abcd1234","status":"pending","action":{"tool":"community.publish","category":"announcement","bulletin":"cup","revision":1,"title":"Weekend","body":"Sunday"},"preview":"channels/42 · roles [Switch] <script>invalid()</script>"}}`))
	}))
	defer backend.Close()
	s.Pakka = NewPakkaAPI(backend.URL, "pk-admin")
	page := get(mux, "/admin/pakka/abcd1234").Body.String()
	i := strings.Index(page, "channels/42 · roles [Switch] &lt;script&gt;")
	if i < 0 || i >= strings.Index(page, `name="body"`) || strings.Contains(page, "<script>invalid()") {
		t.Fatal("missing or unsafe preview before editor")
	}
}
