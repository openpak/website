package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/rewards"
)

func TestFluxerRewards(t *testing.T) {
	s, _, _ := newTestAPI(t)
	ctx := t.Context()
	var revoked, redirected atomic.Bool
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return !revoked.Load() }}
	const key = "synthetic-summary-key-for-unit-tests"
	trap := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Store(true) }))
	defer trap.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/internal/v1/companion/summary" || r.Header.Get("X-Summary-Key") != key || r.Header.Get("Authorization")+r.Header.Get("X-Internal-Key")+r.Header.Get("X-Admin-Key") != "" {
			t.Error("wrong credentials or URL")
			w.WriteHeader(401)
			return
		}
		id := r.Header.Get("X-OpenPak-Account")
		switch id {
		case "mismatch":
			id = "someone-else"
		case "redirect":
			http.Redirect(w, r, trap.URL, 307)
			return
		case "revoke":
			revoked.Store(true)
		case "private-subject":
		default:
			t.Error("untrusted actor")
		}
		ms := make([]rewards.Mission, 9)
		for i := range ms {
			ms[i] = rewards.Mission{Title: "Trial @game", Target: 4, Progress: 1, Period: "private-period", Description: "private-text"}
		}
		ms[8] = rewards.Mission{Title: "First", Claimable: true, Period: "2026-W51", RewardPoints: 5}
		json.NewEncoder(w).Encode(rewards.Summary{AccountID: id, Balance: 150, Lifetime: 200, PlayPoints: 2, PlayCap: 10, Missions: ms})
	}))
	defer server.Close()
	s.Rewards = rewards.New(server.URL, "internal", "admin")
	if msg, _ := s.FluxerAccount(ctx, "private-subject", "!account"); strings.Contains(msg, "!account rewards") {
		t.Fatal(msg)
	}
	s.Rewards.SummaryKey = key
	overview, ok := s.FluxerAccountMenu(ctx, "private-subject", "!account rewards")
	if !ok || overview.Page != 1 || overview.Pages != 2 || overview.Section != "rewards" || len(overview.Missions) > 0 || strings.Contains(overview.Value, "!account") {
		t.Fatal(overview)
	}
	for cmd, expected := range map[string]string{"!account": "!account rewards", "!account rewards": "150 points", "!account rewards 2": "Page 2 of 2", "!account rewards 3": "No such page", "!account rewards someone": "My OpenPak account"} {
		got, ok := s.FluxerAccount(ctx, "private-subject", cmd)
		if !ok || !strings.Contains(got, expected) || strings.Contains(got, "private") || strings.Contains(got, "@") {
			t.Fatal(got)
		}
		if cmd == "!account rewards" && (!strings.Contains(got, "Ready to claim · 5 points · 2026-W51") || !strings.Contains(got, "25%") || strings.Index(got, "First") > strings.Index(got, "Trial")) {
			t.Fatal(got)
		}
	}
	for _, id := range []string{"redirect", "mismatch"} {
		if got, _ := s.FluxerAccount(ctx, id, "!account rewards"); !strings.Contains(got, "unavailable") || redirected.Load() {
			t.Fatal(got)
		}
	}
	if got, ok := s.FluxerAccount(ctx, "revoke", "!account rewards"); ok || got != "" {
		t.Fatal(got)
	}
}

func TestFluxerConfirmMission(t *testing.T) {
	s, _, _ := newTestAPI(t)
	ctx := t.Context()
	var revoked atomic.Bool
	var writes atomic.Int32
	const summaryKey = "synthetic-summary-key-for-unit-tests"
	const claimKey = "synthetic-key-for-companion-claims"
	const code = "0123456789abcdef0123456789abcdef"
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return !revoked.Load() }}
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-OpenPak-Account")
		switch r.URL.Path {
		case "/internal/v1/companion/summary":
			if r.Header.Get("X-Claim-Key") != "" || r.Header.Get("X-Summary-Key") != summaryKey {
				t.Error("wrong summary credential")
			}
			json.NewEncoder(w).Encode(rewards.Summary{AccountID: id, Missions: []rewards.Mission{{Title: "Welcome", RewardPoints: 3, Claimable: true, IncludesItem: true, ClaimCode: code}, {Title: "Locked", Locked: true, Claimable: true, ClaimCode: code}}})
		case "/internal/v1/companion/claim":
			writes.Add(1)
			var body map[string]string
			if r.Method != "POST" || r.Header.Get("X-Claim-Key") != claimKey || r.Header.Get("X-Summary-Key") != "" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["code"] != code {
				t.Error("claim request")
			}
			if id == "other" {
				id = "owner"
			}
			if id == "revoked" {
				revoked.Store(true)
			}
			json.NewEncoder(w).Encode(rewards.ClaimReceipt{AccountID: id, Points: 3, Balance: 30, ItemGranted: true})
		default:
			t.Error("unexpected request")
		}
	}))
	defer service.Close()
	s.Rewards = rewards.New(service.URL, "", "")
	s.Rewards.SummaryKey = summaryKey
	cmd := "!account claim " + code
	for _, key := range []string{"", summaryKey, "short"} {
		s.Rewards.ClaimKey = key
		if msg, _ := s.FluxerAccount(ctx, "owner", "!account rewards"); strings.Contains(msg, code) {
			t.Fatal(msg)
		}
		s.FluxerAccount(ctx, "owner", cmd)
	}
	s.Rewards.ClaimKey = claimKey
	overview, ok := s.FluxerAccountMenu(ctx, "owner", "!account rewards")
	if !ok || len(overview.Missions) != 1 || overview.Missions[0].Code != code || !overview.Missions[0].Item || !strings.Contains(overview.Missions[0].Label, "Welcome") || strings.Contains(overview.Value, code) || strings.Contains(overview.Value, "!account") || !strings.Contains(overview.Value, "1 ready to claim") {
		t.Fatal(overview)
	}
	for _, bad := range []string{cmd, "!account rewards other", "!account rewards 1 other"} {
		if _, ok := s.FluxerAccountMenu(ctx, "owner", bad); ok {
			t.Fatal("menu accepted invalid command")
		}
	}
	msg, _ := s.FluxerAccount(ctx, "owner", "!account rewards")
	if strings.Count(msg, cmd) != 1 || !strings.Contains(msg, "OpenVerse") {
		t.Fatal(msg)
	}
	for _, bad := range []string{"!account claim", "!account claim other", cmd + " other"} {
		s.FluxerAccount(ctx, "owner", bad)
	}
	if writes.Load() != 0 {
		t.Fatal(writes.Load())
	}
	if msg, _ := s.FluxerAccount(ctx, "owner", cmd); !strings.Contains(msg, "Balance · 30 points") || !strings.Contains(msg, "inventory") {
		t.Fatal(msg)
	}
	if msg, _ := s.FluxerAccount(ctx, "other", cmd); !strings.Contains(msg, "Could not verify") {
		t.Fatal(msg)
	}
	if msg, ok := s.FluxerAccount(ctx, "revoked", cmd); ok || msg != "" {
		t.Fatal(msg)
	}
}
