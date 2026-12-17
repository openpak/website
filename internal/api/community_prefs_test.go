package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
)

func TestCommunityChannelPrefsAPI(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true

	aDev1 := mintFor(t, s, "a@x.test", "password-A-1")
	aDev2 := mintFor(t, s, "a@x.test", "password-A-1")
	tokB := mintFor(t, s, "b@x.test", "password-B-1")

	const path = "/api/v1/me/community/channels"

	// Unauthenticated requests are rejected.
	if rec := do(t, s, http.MethodGet, path, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET = %d, want 401", rec.Code)
	}
	if rec := do(t, s, http.MethodPut, path, "", map[string]any{"games": []int{1}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated PUT = %d, want 401", rec.Code)
	}

	// Initial GET returns saved: false and non-nil empty arrays.
	rec := do(t, s, http.MethodGet, path, aDev1, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("initial GET = %d: %s", rec.Code, rec.Body.String())
	}
	var initial store.CommunityChannelPrefs
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	if initial.Stored || initial.Games == nil || initial.Platforms == nil || len(initial.Games) != 0 || len(initial.Platforms) != 0 {
		t.Fatalf("unexpected initial GET body: %s", rec.Body.String())
	}

	// Start a live socket on device 2 of account A to confirm live invalidations.
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/me/live"
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		Subprotocols: []string{"openpak-live", "bearer." + aDev2},
	})
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	defer ws.CloseNow()
	if _, msg, err := ws.Read(ctx); err != nil || string(msg) != "ready" {
		t.Fatalf("want ready frame, got %q %v", msg, err)
	}

	// Malformed JSON returns 400.
	badReq := httptest.NewRequest(http.MethodPut, path, strings.NewReader("{bad"))
	badReq.Header.Set("Authorization", "Bearer "+aDev1)
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("malformed PUT = %d, want 400", badRec.Code)
	}

	// PUT normalizes aliases, deduplicates, returns canonical state, and pushes live frame.
	rec = do(t, s, http.MethodPut, path, aDev1, map[string]any{
		"games":     []int64{29, 42, 29, -3},
		"platforms": []string{"WiiU", "switch", "xbox360", "wii-u"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d: %s", rec.Code, rec.Body.String())
	}
	var saved store.CommunityChannelPrefs
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.Stored || !slices.Equal(saved.Games, []int64{29, 42}) ||
		!slices.Equal(saved.Platforms, []string{"wii-u", "switch", "xbox-360"}) {
		t.Fatalf("unexpected PUT response: %+v", saved)
	}

	if _, msg, err := ws.Read(ctx); err != nil || string(msg) != "channel-prefs" {
		t.Fatalf("want live channel-prefs frame on second device, got %q %v", msg, err)
	}

	// Device 2 of account A reads the same channels; account B stays isolated.
	rec2 := do(t, s, http.MethodGet, path, aDev2, nil)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET device 2 = %d: %s", rec2.Code, rec2.Body.String())
	}
	var onDev2 store.CommunityChannelPrefs
	if err := json.Unmarshal(rec2.Body.Bytes(), &onDev2); err != nil {
		t.Fatal(err)
	}
	if !onDev2.Stored || !slices.Equal(onDev2.Games, []int64{29, 42}) ||
		!slices.Equal(onDev2.Platforms, []string{"wii-u", "switch", "xbox-360"}) {
		t.Fatalf("device 2 mismatch: %+v", onDev2)
	}

	recB := do(t, s, http.MethodGet, path, tokB, nil)
	var prefsB store.CommunityChannelPrefs
	if err := json.Unmarshal(recB.Body.Bytes(), &prefsB); err != nil {
		t.Fatal(err)
	}
	if prefsB.Stored || len(prefsB.Games) != 0 || len(prefsB.Platforms) != 0 {
		t.Fatalf("account B leaked account A channels: %+v", prefsB)
	}

	// Account B clearing its own prefs leaves A untouched and marks B saved: true.
	recB = do(t, s, http.MethodPut, path, tokB, map[string]any{"games": []int{}, "platforms": []string{}})
	if recB.Code != http.StatusOK {
		t.Fatalf("PUT B clear = %d: %s", recB.Code, recB.Body.String())
	}
	if err := json.Unmarshal(recB.Body.Bytes(), &prefsB); err != nil {
		t.Fatal(err)
	}
	if !prefsB.Stored || len(prefsB.Games) != 0 || len(prefsB.Platforms) != 0 {
		t.Fatalf("expected B cleared with saved=true, got %+v", prefsB)
	}

	recCheckA := do(t, s, http.MethodGet, path, aDev1, nil)
	var stillA store.CommunityChannelPrefs
	_ = json.Unmarshal(recCheckA.Body.Bytes(), &stillA)
	if !stillA.Stored || !slices.Equal(stillA.Games, []int64{29, 42}) {
		t.Fatalf("account A modified by account B: %+v", stillA)
	}
}

func TestCommunityChannelSubscribersAPI(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	fc.accounts["c@x.test"], fc.verified["c@x.test"] = "password-C-1", true

	tokA := mintFor(t, s, "a@x.test", "password-A-1")
	tokB := mintFor(t, s, "b@x.test", "password-B-1")
	tokC := mintFor(t, s, "c@x.test", "password-C-1")

	const subPath = "/api/v1/me/community/channels/subscribers"

	// Unauthenticated and ineligible callers are rejected.
	if rec := do(t, s, http.MethodGet, subPath+"?platform=switch", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d, want 401", rec.Code)
	}
	if rec := do(t, s, http.MethodGet, subPath+"?platform=switch", tokA, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("ineligible = %d, want 403", rec.Code)
	}

	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return true }}

	// Bad / ambiguous query params return 400.
	for _, bad := range []string{subPath, subPath + "?game=42&platform=switch", subPath + "?game=abc", subPath + "?game=0", subPath + "?platform=bad!slug"} {
		if rec := do(t, s, http.MethodGet, bad, tokA, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400", bad, rec.Code)
		}
	}

	// Seed subscriptions across A, B, and C.
	_ = do(t, s, http.MethodPut, "/api/v1/me/community/channels", tokA, map[string]any{"games": []int{42}, "platforms": []string{"switch", "wiiu"}})
	_ = do(t, s, http.MethodPut, "/api/v1/me/community/channels", tokB, map[string]any{"games": []int{42, 55}, "platforms": []string{"wiiu"}})
	_ = do(t, s, http.MethodPut, "/api/v1/me/community/channels", tokC, map[string]any{"games": []int{42}, "platforms": []string{"ps3", "wii-u"}})

	parse := func(rec *httptest.ResponseRecorder) []string {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var out struct {
			AccountIDs []string `json:"account_ids"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.AccountIDs
	}

	// Block C when viewer is A so A must not see C in subscribers.
	s.Social = &scaledSocial{Social: fc, blockedSelf: map[string]bool{"acct-c@x.test": true}}
	gameSubs := parse(do(t, s, http.MethodGet, subPath+"?game=42", tokA, nil))
	if !slices.Equal(gameSubs, []string{"acct-a@x.test", "acct-b@x.test"}) {
		t.Fatalf("game=42 subs for A = %v, want [acct-a@x.test acct-b@x.test]", gameSubs)
	}

	// Restore normal social graph for viewer B.
	s.Social = fc
	wiiuSubs := parse(do(t, s, http.MethodGet, subPath+"?platform=wiiu", tokB, nil))
	if !slices.Equal(wiiuSubs, []string{"acct-a@x.test", "acct-b@x.test", "acct-c@x.test"}) {
		t.Fatalf("platform=wiiu subs for B = %v", wiiuSubs)
	}

	ps3Subs := parse(do(t, s, http.MethodGet, subPath+"?platform=ps3", tokB, nil))
	if !slices.Equal(ps3Subs, []string{"acct-c@x.test"}) {
		t.Fatalf("platform=ps3 subs = %v", ps3Subs)
	}

	// Non-nil empty array when nobody has subscribed.
	emptyRec := do(t, s, http.MethodGet, subPath+"?game=777", tokA, nil)
	if !strings.Contains(emptyRec.Body.String(), `"account_ids":[]`) {
		t.Fatalf("expected non-nil empty array, got %s", emptyRec.Body.String())
	}
}
