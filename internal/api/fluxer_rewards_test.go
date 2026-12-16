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
