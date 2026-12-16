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
