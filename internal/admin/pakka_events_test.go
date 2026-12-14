package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAdminPakkaEvents(t *testing.T) {
	s, mux, fp, db := pakkaAdmin(t)
	if rec := get(mux, "/admin/pakka/events"); rec.Code != http.StatusNotFound {
		t.Fatalf("no pakka events: %d", rec.Code)
	}

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cancelled := ""
	proposeCount := 0
	rewardProposeCount := 0

	outer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Admin-Key") != "pk-admin" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch {
		case r.URL.Path == "/v1/events/status" && r.Method == http.MethodGet:
			_ = enc.Encode(pakkaEventsSnapshot{
				CheckedAt:       at,
				CanGrantRewards: true,
				Kinds: map[string]pakkaEventKindStatus{
					"s3_big_run":      {Kind: "s3_big_run", Label: "Splatoon 3 Big Run", Configured: true, Reachable: true, CanPublish: true, CanRewards: true, Current: &pakkaEventSummary{Kind: "s3_big_run", ID: "br-1", Title: "Wahoo Big Run", Phase: "live"}, Events: []pakkaEventSummary{{Kind: "s3_big_run", ID: "br-1", Title: "Wahoo Big Run", Phase: "live"}}},
					"s3_eggstra_work": {Kind: "s3_eggstra_work", Label: "Splatoon 3 Eggstra Work", Configured: true, Reachable: true, CanPublish: true, CanRewards: true},
					"s3_challenge":    {Kind: "s3_challenge", Label: "Splatoon 3 Challenge", Configured: true, Reachable: true, CanPublish: true, CanRewards: true},
					"mk8_cup":         {Kind: "mk8_cup", Label: "Mario Kart 8 Weekend Cup", Configured: true, Reachable: true, CanPublish: true, CanRewards: true},
					"mk8d_cup":        {Kind: "mk8d_cup", Label: "Mario Kart 8 Deluxe Weekend Cup", Configured: true, Reachable: true, CanPublish: true, CanRewards: true, Current: &pakkaEventSummary{Kind: "mk8d_cup", ID: "9001", Title: "MK8D Winter Cup", Phase: "live", Participants: 12}, Events: []pakkaEventSummary{{Kind: "mk8d_cup", ID: "9001", Title: "MK8D Winter Cup", Phase: "live"}}},
					"arms_party_crash": {Kind: "arms_party_crash", Label: "ARMS Party Crash", Configured: true, Reachable: true, CanPublish: true, CanRewards: true},
					"sv_tera_raid":    {Kind: "sv_tera_raid", Label: "Pokémon SV Tera Raid", Configured: true, Reachable: true, CanPublish: true, CanRewards: false},
					"t99_maximus_cup": {Kind: "t99_maximus_cup", Label: "Tetris 99 Maximus Cup", Configured: true, Reachable: true, CanPublish: true, CanRewards: true},
				},
			})
		case r.URL.Path == "/v1/events/dry-run" && r.Method == http.MethodPost:
			var plan pakkaEventPlan
			_ = json.NewDecoder(r.Body).Decode(&plan)
			_ = enc.Encode(pakkaEventDryRun{OK: true, Kind: plan.Kind, ID: plan.ID, Title: plan.Title, Summary: "validated " + plan.Kind})
		case r.URL.Path == "/v1/events/propose" && r.Method == http.MethodPost:
			proposeCount++
			var plan pakkaEventPlan
			_ = json.NewDecoder(r.Body).Decode(&plan)
			draftID := "evdraft01"
			fp.mu.Lock()
			fp.drafts[draftID] = &pakkaDraft{
				ID: draftID,
				Action: pakkaAction{
					Tool:      "events.publish",
					Category:  "tournament",
					LiveEvent: &plan,
				},
				Preview:   "Event " + plan.Kind + " " + plan.ID,
				CreatedBy: "staff:admin",
				CreatedAt: at,
				Status:    "pending",
			}
			fp.order = append(fp.order, draftID)
			fp.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = enc.Encode(pakkaEventProposeResp{Mode: "queued", DraftID: draftID})
		case r.URL.Path == "/v1/events/reward/preview" && r.Method == http.MethodPost:
			var plan pakkaEventRewardPlan
			_ = json.NewDecoder(r.Body).Decode(&plan)
			_ = enc.Encode(pakkaEventRewardPreview{OK: true, Kind: plan.Kind, EventID: plan.EventID, ItemID: plan.ItemID, RewardKind: plan.RewardKind, Reason: plan.Reason, MinMatches: plan.MinMatches, EligibleCount: 3, TotalParticipants: 4, CanGrant: true, Plan: plan})
		case r.URL.Path == "/v1/events/reward/propose" && r.Method == http.MethodPost:
			rewardProposeCount++
			var plan pakkaEventRewardPlan
			_ = json.NewDecoder(r.Body).Decode(&plan)
			draftID := "evreward01"
			fp.mu.Lock()
			fp.drafts[draftID] = &pakkaDraft{
				ID: draftID,
				Action: pakkaAction{
					Tool:            "events.reward",
					Category:        "tournament",
					LiveEventReward: &plan,
				},
				Preview:   "grant " + plan.ItemID + " for " + plan.Kind + " " + plan.EventID,
				CreatedBy: "staff:admin",
				CreatedAt: at,
				Status:    "pending",
			}
			fp.order = append(fp.order, draftID)
			fp.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = enc.Encode(pakkaEventRewardProposeResp{Mode: "queued", DraftID: draftID})
		case strings.HasPrefix(r.URL.Path, "/v1/events/") && r.Method == http.MethodDelete:
			cancelled = strings.TrimPrefix(r.URL.Path, "/v1/events/")
			_ = enc.Encode(map[string]any{"cancelled": true})
		default:
			fp.ServeHTTP(w, r)
		}
	}))
	defer outer.Close()
	s.Pakka = NewPakkaAPI(outer.URL, "pk-admin")

	// Queue page links to /admin/pakka/events.
	if body := get(mux, "/admin/pakka").Body.String(); !strings.Contains(body, `href="/admin/pakka/events"`) {
		t.Error("/admin/pakka lacks Live events link")
	}

	// Status view renders all 8 kinds and cancel action.
	rec := get(mux, "/admin/pakka/events")
	body := rec.Body.String()
	for _, want := range []string{
		"Splatoon 3 Big Run", "Wahoo Big Run",
		"Mario Kart 8 Deluxe Weekend Cup", "MK8D Winter Cup",
		"ARMS Party Crash", "Pokémon SV Tera Raid", "Tetris 99 Maximus Cup",
		"/admin/pakka/events/mk8d_cup/9001/cancel",
	} {
		if rec.Code != 200 || !strings.Contains(body, want) {
			t.Errorf("events page lacks %q (%d)", want, rec.Code)
		}
	}

	// Missing CSRF rejected.
	if rec := pakkaPost(mux, "/admin/pakka/events/propose", url.Values{"kind": {"mk8d_cup"}}); rec.Code != http.StatusForbidden {
		t.Errorf("missing csrf: %d", rec.Code)
	}

	// Dry-run validates without queuing.
	rec = pakkaPost(mux, "/admin/pakka/events/propose", url.Values{
		"csrf": {"tok-sess-admin"}, "mode": {"dry-run"},
		"kind": {"mk8d_cup"}, "id": {"9002"}, "title": {"Spring Cup"},
		"payload": {`{"name":"Spring Cup"}`},
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Dry-run passed") || proposeCount != 0 {
		t.Fatalf("dry-run: code=%d propose=%d body=%s", rec.Code, proposeCount, rec.Body.String())
	}

	// Propose queues events.publish draft, renders non-editable detail view, approves cleanly.
	rec = pakkaPost(mux, "/admin/pakka/events/propose", url.Values{
		"csrf": {"tok-sess-admin"}, "mode": {"propose"},
		"kind": {"mk8d_cup"}, "id": {"9002"}, "title": {"Spring Cup"},
		"payload": {`{"name":"Spring Cup"}`},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/evdraft01" || proposeCount != 1 {
		t.Fatalf("propose: code=%d loc=%q propose=%d", rec.Code, rec.Header().Get("Location"), proposeCount)
	}
	draftBody := get(mux, "/admin/pakka/evdraft01").Body.String()
	for _, want := range []string{"Live event publish", "mk8d_cup", "Spring Cup", "cannot be edited in place"} {
		if !strings.Contains(draftBody, want) {
			t.Errorf("event draft lacks %q", want)
		}
	}
	if strings.Contains(draftBody, "<textarea id=\"body\"") {
		t.Error("events.publish draft unexpectedly shows editable textarea")
	}

	// Reward preview + propose.
	rec = pakkaPost(mux, "/admin/pakka/events/reward", url.Values{
		"csrf": {"tok-sess-admin"}, "mode": {"preview"},
		"kind": {"mk8d_cup"}, "event_id": {"9001"}, "item_id": {"badge-mk8d"}, "reason": {"MK8D cup"},
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "3 eligible") || rewardProposeCount != 0 {
		t.Fatalf("reward preview: code=%d count=%d body=%s", rec.Code, rewardProposeCount, rec.Body.String())
	}
	rec = pakkaPost(mux, "/admin/pakka/events/reward", url.Values{
		"csrf": {"tok-sess-admin"}, "mode": {"propose"},
		"kind": {"mk8d_cup"}, "event_id": {"9001"}, "item_id": {"badge-mk8d"}, "reason": {"MK8D cup"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/evreward01" || rewardProposeCount != 1 {
		t.Fatalf("reward propose: code=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	rDraftBody := get(mux, "/admin/pakka/evreward01").Body.String()
	for _, want := range []string{"Live event reward grant", "badge-mk8d", "MK8D cup", "cannot be edited in place"} {
		if !strings.Contains(rDraftBody, want) {
			t.Errorf("reward draft lacks %q", want)
		}
	}

	// Cancel writes audit and redirects with flash.
	rec = pakkaPost(mux, "/admin/pakka/events/mk8d_cup/9001/cancel", url.Values{"csrf": {"tok-sess-admin"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/pakka/events?m=event_cancelled" || cancelled != "mk8d_cup/9001" {
		t.Fatalf("cancel: code=%d loc=%q cancelled=%q", rec.Code, rec.Header().Get("Location"), cancelled)
	}
	if body := get(mux, "/admin/pakka/events?m=event_cancelled").Body.String(); !strings.Contains(body, "Scheduled live event cancelled.") {
		t.Error("missing cancelled flash")
	}

	audits, err := db.ListAudit(t.Context(), 20)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, a := range audits {
		actions = append(actions, a.Action)
	}
	joined := strings.Join(actions, ",")
	for _, want := range []string{"pakka.events.propose", "pakka.events.reward.propose", "pakka.events.cancel"} {
		if !strings.Contains(joined, want) {
			t.Errorf("audit missing %s: %v", want, actions)
		}
	}
}
