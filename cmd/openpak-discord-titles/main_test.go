package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBuildTitleEmbed(t *testing.T) {
	title := Title{
		ID:          6,
		Name:        "Animal Crossing: New Horizons",
		Console:     "Switch",
		Category:    "NEX title",
		Status:      "live",
		Notes:       "Online islands and Dream Addresses.",
		ArtURL:      "/titles/icon/01006F8002326000",
		TitleIDs:    []string{"01006F8002326000"},
		Playability: map[string]string{"Ryujinx": "playable", "Harbor": "ingame"},
	}
	e, sig1 := buildTitleEmbed(title, "https://openpak.org")
	if e.Color != colorLive {
		t.Errorf("color = %#x, want %#x", e.Color, colorLive)
	}
	if e.Image == nil || e.Image.URL != "https://openpak.org/titles/icon/01006F8002326000" {
		t.Errorf("image = %+v", e.Image)
	}
	if e.URL != "https://openpak.org/titles" {
		t.Errorf("url = %q", e.URL)
	}
	var playVal string
	for _, f := range e.Fields {
		if f.Name == "Playability" {
			playVal = f.Value
		}
	}
	if playVal != "Harbor: ingame" {
		t.Errorf("playability = %q, want %q", playVal, "Harbor: ingame")
	}
	if strings.Contains(playVal, "Ryujinx") || strings.Contains(playVal, "unknown") {
		t.Errorf("unseeded or retired playability leaked: %q", playVal)
	}
	if e.Description != "" {
		t.Errorf("embed description should be empty for minimal posts, got %q", e.Description)
	}
	// When no Switch/Harbor playability is seeded, omit Playability field completely.
	unseeded := title
	unseeded.Playability = map[string]string{"Ryujinx": "playable"}
	eu, _ := buildTitleEmbed(unseeded, "https://openpak.org")
	for _, f := range eu.Fields {
		if f.Name == "Playability" {
			t.Errorf("unexpected Playability field when unseeded: %+v", f)
		}
	}
	// Deterministic signature regardless of map iteration order.
	_, sig2 := buildTitleEmbed(title, "https://openpak.org")
	if sig1 != sig2 {
		t.Fatalf("non-deterministic signature: %s != %s", sig1, sig2)
	}
	title.Status = "beta"
	_, sigBeta := buildTitleEmbed(title, "https://openpak.org")
	if sig1 == sigBeta {
		t.Fatalf("signature did not change on status change")
	}
}

func TestForumSyncLifecycle(t *testing.T) {
	var mu sync.Mutex
	catalog := []Title{
		{ID: 1, Name: "Mario Kart 8 Deluxe", Console: "Switch", Status: "live", ArtURL: "/titles/icon/mk8d", Notes: "Online racing."},
		{ID: 2, Name: "ARMS", Console: "Switch", Status: "beta", Notes: "Party match."},
		{ID: 3, Name: "Planned Game", Console: "Switch", Status: "planned"},
		{ID: 4, Name: "Requestable Game", Console: "Switch", Status: "requestable"},
		{ID: 5, Name: "Unconfigured Console Game", Console: "PS3", Status: "live"},
	}

	titlesSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"titles": catalog})
	}))
	defer titlesSrv.Close()

	var (
		posts        []discordCreatePayload
		patchCalls   []string
		rateLimitOne = true
		nextPatch404 = false
		seq          = 0
	)
	discordSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPost:
			if rateLimitOne {
				rateLimitOne = false
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"retry_after":1}`))
				return
			}
			var p discordCreatePayload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if r.URL.Query().Get("wait") != "true" {
				http.Error(w, "missing wait=true", http.StatusBadRequest)
				return
			}
			posts = append(posts, p)
			seq++
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":"msg-%d","channel_id":"thread-%d"}`, seq, seq)
		case http.MethodPatch:
			patchCalls = append(patchCalls, r.URL.Path+"?"+r.URL.RawQuery)
			if nextPatch404 {
				nextPatch404 = false
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var p discordEditPayload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil || len(p.Embeds) != 1 {
				http.Error(w, "bad patch payload", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"ok"}`))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	defer discordSrv.Close()

	statePath := filepath.Join(t.TempDir(), "state.json")
	cfg := Config{
		TitlesURL:  titlesSrv.URL,
		SiteURL:    "https://openpak.org",
		Statuses:   []string{"live", "beta", "alpha"},
		WebhookURL: discordSrv.URL + "/api/webhooks/111/secret-tok",
		StatusTags: map[string]string{"live": "tag-live", "beta": "tag-beta"},
		Consoles: map[string]ConsoleConfig{
			"Switch": {TagID: "tag-switch"},
		},
	}

	st, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	s := &syncer{
		cfg:        cfg,
		statePath:  statePath,
		state:      st,
		client:     discordSrv.Client(),
		createPace: 0,
		now:        func() time.Time { return time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC) },
		sleep:      func(context.Context, time.Duration) error { return nil },
	}

	// 1. Initial sync creates only live/beta titles (skipping planned, requestable, unconfigured PS3),
	//    and transparently retries the simulated 429.
	stats, err := s.syncOnce(context.Background())
	if err != nil {
		t.Fatalf("sync 1: %v", err)
	}
	if stats.Created != 2 || stats.Skipped != 3 || stats.Errors != 0 {
		t.Fatalf("sync 1 stats = %+v, want created=2 skipped=3 errors=0", stats)
	}
	if len(posts) != 2 {
		t.Fatalf("posts = %d, want 2", len(posts))
	}
	if posts[0].ThreadName != "Mario Kart 8 Deluxe" || strings.Join(posts[0].AppliedTags, ",") != "tag-switch,tag-live" {
		t.Errorf("post 0 = %+v", posts[0])
	}
	if posts[1].ThreadName != "ARMS" || strings.Join(posts[1].AppliedTags, ",") != "tag-switch,tag-beta" {
		t.Errorf("post 1 = %+v", posts[1])
	}

	// 2. Re-running with state loaded from disk does 0 Discord writes.
	reloaded, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	s.state = reloaded
	stats, err = s.syncOnce(context.Background())
	if err != nil {
		t.Fatalf("sync 2: %v", err)
	}
	if stats.Unchanged != 2 || stats.Created != 0 || stats.Updated != 0 {
		t.Fatalf("sync 2 stats = %+v, want unchanged=2", stats)
	}

	// 3. Updating a title's status triggers a PATCH with thread_id.
	mu.Lock()
	catalog[1].Status = "live"
	mu.Unlock()
	stats, err = s.syncOnce(context.Background())
	if err != nil {
		t.Fatalf("sync 3: %v", err)
	}
	if stats.Updated != 1 || stats.Unchanged != 1 {
		t.Fatalf("sync 3 stats = %+v, want updated=1 unchanged=1", stats)
	}
	if len(patchCalls) != 1 || !strings.Contains(patchCalls[0], "/messages/msg-2?thread_id=thread-2") {
		t.Fatalf("patchCalls = %v", patchCalls)
	}

	// 4. If a post was deleted in Discord (404 on PATCH), it gets recreated.
	mu.Lock()
	catalog[0].Status = "beta"
	nextPatch404 = true
	mu.Unlock()
	stats, err = s.syncOnce(context.Background())
	if err != nil {
		t.Fatalf("sync 4: %v", err)
	}
	if stats.Created != 1 || stats.Errors != 0 {
		t.Fatalf("sync 4 stats = %+v, want created=1 after 404 recovery", stats)
	}
	if s.state.Posts["1"].ThreadID != "thread-3" {
		t.Errorf("recreated thread id = %q, want thread-3", s.state.Posts["1"].ThreadID)
	}
}

func TestRedactWebhook(t *testing.T) {
	secret := "very-secret-forum-token"
	wh := "https://discord.com/api/webhooks/999/" + secret
	got := redactWebhook(errors.New(`Post "`+wh+`?wait=true": timeout`), wh)
	if strings.Contains(got, secret) {
		t.Fatalf("secret leaked: %q", got)
	}
}
