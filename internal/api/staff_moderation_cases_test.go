package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

func TestStaffModerationCasesProxy(t *testing.T) {
	s, fc, _, _, normalTok, _, _ := setupStaffProfileHarness(t)
	s.StaffPilot = true
	fc.twoFactor["admin@x.test"] = true

	var gotAuth, gotAction, gotActor, gotReason, gotDuration string
	pakkaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/staff/moderation/cases":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cases": []map[string]any{
					{
						"id":               "mod-caef0c02",
						"status":           "banned",
						"created_at":       time.Date(2027, 1, 2, 5, 5, 26, 0, time.UTC),
						"source":           "discord",
						"guild_id":         "1563490410607677582",
						"room_id":          "1581410308088664074",
						"room_name":        "español",
						"author_id":        "1092328460707442718",
						"author_name":      "brohao",
						"excerpt":          "Desde la app de bacán shop",
						"severity":         "high",
						"category":         "piracy",
						"reason":           "Directed user to piracy shop",
						"suggested_action": "ban",
						"confirmed":        true,
						"strike":           true,
						"deleted":          true,
					},
				},
				"counts": map[string]int{"open": 0, "banned": 1, "total": 1},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/staff/moderation/cases/mod-caef0c02/action":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotAction = body["action"]
			gotActor = body["actor"]
			gotReason = body["reason"]
			gotDuration = body["duration"]
			_ = json.NewEncoder(w).Encode(map[string]any{
				"case": map[string]any{
					"id":              "mod-caef0c02",
					"status":          "reversed",
					"source":          "discord",
					"room_id":         "1581410308088664074",
					"author_id":       "1092328460707442718",
					"author_name":     "brohao",
					"resolved_by":     gotActor,
					"resolution_note": "Auto-ban reversed and user unbanned.",
				},
				"message": "Auto-ban reversed and user unbanned.",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer pakkaSrv.Close()

	s.Support = &support.Service{
		Bridge: &support.PakkaBridge{BaseURL: pakkaSrv.URL, Key: "bridge-secret"},
	}

	// Link Discord ID to an account to verify enrichment.
	if ds, ok := s.DB.(store.DiscordStore); ok {
		_ = ds.LinkDiscord(context.Background(), store.DiscordLink{
			AccountID: "acct-1",
			DiscordID: "1092328460707442718",
		})
	}

	rec := do(t, s, "POST", "/api/v1/staff/token/2fa", "", map[string]string{"challenge": "ch-admin@x.test", "code": fakeTOTP})
	var staff struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &staff)

	// Non-staff denied
	if r := do(t, s, "POST", "/api/v1/staff/moderation", normalTok, map[string]any{"action": "list"}); r.Code != 403 {
		t.Fatalf("normal token: got %d want 403", r.Code)
	}

	// List succeeds with enrichment
	r := do(t, s, "POST", "/api/v1/staff/moderation", staff.Token, map[string]any{"action": "list", "status": "all"})
	if r.Code != 200 {
		t.Fatalf("list: got %d %s", r.Code, r.Body.String())
	}
	if gotAuth != "Bearer bridge-secret" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	var listResp struct {
		Cases  []pakkaModCase `json:"cases"`
		Counts pakkaModCounts `json:"counts"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Cases) != 1 || listResp.Cases[0].ID != "mod-caef0c02" || listResp.Cases[0].LinkedAccountID != "acct-1" {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// Action: reverse/unban
	r = do(t, s, "POST", "/api/v1/staff/moderation", staff.Token, map[string]any{
		"action": "reverse",
		"id":     "mod-caef0c02",
		"reason": "First offence appeal approved",
	})
	if r.Code != 200 {
		t.Fatalf("reverse: got %d %s", r.Code, r.Body.String())
	}
	if gotAction != "reverse" || gotReason != "First offence appeal approved" || gotActor == "" || gotDuration != "" {
		t.Fatalf("unexpected action call: action=%q actor=%q reason=%q dur=%q", gotAction, gotActor, gotReason, gotDuration)
	}

	// Missing reason on dismiss rejected
	if r := do(t, s, "POST", "/api/v1/staff/moderation", staff.Token, map[string]any{"action": "dismiss", "id": "mod-caef0c02"}); r.Code != 400 {
		t.Fatalf("dismiss without reason: got %d want 400", r.Code)
	}
}
