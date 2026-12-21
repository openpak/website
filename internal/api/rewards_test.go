package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/ratelimit"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/rewards/rewardstest"
	"github.com/openpak/website/internal/store"
)

func TestRewardsAPI(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")

	if rec := do(t, s, http.MethodGet, "/api/v1/me/rewards", tok, nil); rec.Code != http.StatusServiceUnavailable ||
		!strings.Contains(rec.Body.String(), "rewards_unavailable") {
		t.Fatalf("off: %d %s", rec.Code, rec.Body.String())
	}
	st := rewardstest.NewState()
	st.Balance, st.Lifetime, st.PlayPoints = 120, 130, 3
	st.Progress["daily-play-30"] = 900
	st.Progress["first-online"] = 120
	st.Owned["badge-founder"] = true
	st.Equipped["badge"] = "badge-founder"
	st.Ledger = append(st.Ledger, rewardstest.LedgerLine(2, "earn", "mission", "daily-play-30:2026-11-02", time.Hour))
	cli := rewardstest.New(t, st)
	s.Rewards, s.Pages = cli, &pages.Server{Rewards: cli}

	if rec := do(t, s, http.MethodGet, "/api/v1/me/rewards", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no bearer: %d", rec.Code)
	}
	rec := do(t, s, http.MethodGet, "/api/v1/me/rewards", tok, nil)
	var v pages.RewardsView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != 200 {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	if v.Balance != 120 || v.TodayPoints != 3 || v.TodayCap != 8 || v.Ready != 1 || len(v.ReadyTiles) != 1 || len(v.Ledger) != 1 {
		t.Fatalf("header: %+v", v)
	}
	if v.ReadyTiles[0].MissionID == "" || !strings.HasPrefix(v.ReadyTiles[0].Img, "/") || v.ReadyTiles[0].ClaimText == "" {
		t.Fatalf("tile: %+v", v.ReadyTiles[0])
	}
	if v.Badge == nil || v.Badge.ID != "badge-founder" {
		t.Fatalf("badge: %+v", v.Badge)
	}
	var sawPack, sawSlot bool
	for _, g := range v.Shop {
		for _, it := range g.Items {
			if it.Owned || it.Price == nil {
				t.Errorf("shop lists %+v", it)
			}
			if it.Kind == "profile_icon" && it.PackSlug != "" && it.Pack != "" {
				sawPack = true
			}
			if it.Kind == "game_cosmetic" && it.Slot != "" {
				sawSlot = true
			}
		}
	}
	if !sawPack || !sawSlot {
		t.Errorf("expected pack and slot metadata on /api/v1/me/rewards shop items (sawPack=%v sawSlot=%v)", sawPack, sawSlot)
	}

	// Claim, buy, equip and settings go through the account's own session.
	rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/claim", tok, map[string]string{"mission": v.ReadyTiles[0].MissionID, "period": v.ReadyTiles[0].Period})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"points"`) {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/equip", tok, map[string]string{"slot": ""}); rec.Code != http.StatusBadRequest {
		t.Fatalf("equip without slot: %d", rec.Code)
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/equip", tok, map[string]string{"slot": "badge", "item": "badge-founder"}); rec.Code != 200 {
		t.Fatalf("equip: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/settings", tok, map[string]bool{"showcase": true, "paused": false}); rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, s, http.MethodGet, "/api/v1/me/rewards/theme", tok, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"theme":null`) {
		t.Fatalf("theme: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/redeem", tok, map[string]string{"item": "no-such-item"}); rec.Code == 200 {
		t.Fatalf("redeem of nothing: %d", rec.Code)
	}
	// HKIA claim-code API: 503 when unconfigured, 200 with batch/single support when wired.
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/claim-code", tok, map[string]any{"all": true}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("claim-code unconfigured: %d %s", rec.Code, rec.Body.String())
	}
	p60 := 60
	st.Extra = append(st.Extra,
		rewardstest.Item{ID: "hkia-bed", Kind: "game_cosmetic", Name: "Bed", Price: &p60, Platforms: []string{"switch"}, GameID: "hello-kitty-island-adventure", GameRef: "770131189", GameSlot: "furniture", Rarity: "rare"},
		rewardstest.Item{ID: "hkia-wings", Kind: "game_cosmetic", Name: "Wings", Price: &p60, Platforms: []string{"switch"}, GameID: "hello-kitty-island-adventure", GameRef: "1136544279", GameSlot: "outfit", Rarity: "rare"},
	)
	st.Owned["hkia-bed"] = true
	st.Owned["hkia-wings"] = true
	cli2 := rewardstest.New(t, st)
	s.Rewards, s.Pages.Rewards = cli2, cli2
	var gotIDs []int
	s.Pages.HKIAClaimCode = func(_ context.Context, ids []int) (string, error) {
		gotIDs = append([]int(nil), ids...)
		return "S1BATCH1", nil
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/claim-code", tok, map[string]any{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("claim-code empty: %d", rec.Code)
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/claim-code", tok, map[string]any{"all": true}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"S1BATCH1"`) || !strings.Contains(rec.Body.String(), `"count":2`) {
		t.Fatalf("claim-code batch: %d %s", rec.Code, rec.Body.String())
	}
	if len(gotIDs) != 2 || gotIDs[0] != 770131189 || gotIDs[1] != 1136544279 {
		t.Fatalf("claim-code ids=%v", gotIDs)
	}
}

func TestDiscordAPI(t *testing.T) {
	s, _, db := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	rec := do(t, s, http.MethodGet, "/api/v1/me/discord", tok, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"configured":false`) || !strings.Contains(rec.Body.String(), `"linked":false`) {
		t.Fatalf("unconfigured: %d %s", rec.Code, rec.Body.String())
	}
	var who struct{ AccountID string }
	rec = do(t, s, http.MethodGet, "/api/v1/me", tok, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &who)
	if err := db.LinkDiscord(context.Background(), store.DiscordLink{AccountID: "acct-a@x.test", DiscordID: "123456789012345", Username: "pak"}); err != nil {
		t.Fatal(err)
	}
	rec = do(t, s, http.MethodGet, "/api/v1/me/discord", tok, nil)
	if !strings.Contains(rec.Body.String(), `"username":"pak"`) {
		t.Fatalf("linked: %s", rec.Body.String())
	}
	if rec = do(t, s, http.MethodDelete, "/api/v1/me/discord", tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("unlink: %d", rec.Code)
	}
	if rec = do(t, s, http.MethodGet, "/api/v1/me/discord", tok, nil); !strings.Contains(rec.Body.String(), `"linked":false`) {
		t.Fatalf("after unlink: %s", rec.Body.String())
	}
}

type opFed struct{ core.Federation }

func (opFed) NodeRequirements(context.Context) (core.NodeRequirements, error) {
	return core.NodeRequirements{NodeCores: 8, NodeRAMGB: 16, NodeDiskGB: 160, ServerCores: 2, ServerRAMGB: 4, ServerBandwidthMbps: 100, Roles: []string{"relay", "game"}}, nil
}
func (opFed) ListLocations(context.Context) ([]core.NodeLocation, error) {
	return []core.NodeLocation{{Code: "br-sp", Country: "BR", City: "Sao Paulo", Accepting: true}, {Code: "ru-msk", Country: "RU", Accepting: true}}, nil
}

func TestOperatorAPI(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	if rec := do(t, s, http.MethodGet, "/api/v1/me/operator", tok, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("off: %d", rec.Code)
	}
	s.Federation, s.Operators = opFed{}, &store.MemoryOperators{}
	rec := do(t, s, http.MethodGet, "/api/v1/me/operator", tok, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"br-sp"`) || !strings.Contains(rec.Body.String(), `"node_cores":8`) {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	good := map[string]any{"location": "br-sp", "city": "Sao Paulo", "provider": "Hetzner", "email": "op@x.test", "terms": true,
		"servers": []map[string]any{{"cores": 8, "ram_gb": 16, "disk_gb": 200, "disk_ssd": true, "bandwidth_mbps": 500, "roles": []string{"relay"}}}}
	bad := map[string]any{"location": "br-sp", "city": "x", "provider": "y", "email": "nope", "terms": false}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/operator", tok, bad); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"errors"`) {
		t.Fatalf("bad: %d %s", rec.Code, rec.Body.String())
	}
	ru := map[string]any{"location": "ru-msk"}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/operator", tok, ru); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("excluded: %d", rec.Code)
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/operator", tok, good); rec.Code != http.StatusCreated {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/operator", tok, good); rec.Code != http.StatusConflict {
		t.Fatalf("second: %d", rec.Code)
	}
	rec = do(t, s, http.MethodGet, "/api/v1/me/operator", tok, nil)
	if !strings.Contains(rec.Body.String(), `"in_review":true`) || !strings.Contains(rec.Body.String(), `"status":"pending"`) {
		t.Fatalf("after: %s", rec.Body.String())
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/operator/waitlist", tok, map[string]string{"country": "PT", "email": "op@x.test"}); rec.Code != http.StatusCreated {
		t.Fatalf("waitlist: %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/operator/waitlist", tok, map[string]string{"country": "CN", "email": "op@x.test"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("waitlist CN: %d", rec.Code)
	}
}

func TestMeListsNNLinksAndMarksCurrentSession(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.nnLinks = map[string]map[string]string{"wiiu": {"acct-a@x.test": "wiiu-subject"}, "3ds": {"acct-a@x.test": "ds-subject"}}
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	rec := do(t, s, http.MethodGet, "/api/v1/me", tok, nil)
	if !strings.Contains(rec.Body.String(), `"namespace":"wiiu"`) || !strings.Contains(rec.Body.String(), `"namespace":"3ds"`) {
		t.Fatalf("me: %s", rec.Body.String())
	}
	if rec = do(t, s, http.MethodDelete, "/api/v1/me/links/wiiu", tok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("wiiu unlink: %d", rec.Code)
	}
	rec = do(t, s, http.MethodGet, "/api/v1/me/sessions", tok, nil)
	if !strings.Contains(rec.Body.String(), `"current":true`) {
		t.Fatalf("sessions: %s", rec.Body.String())
	}
}

func TestRequestsCarryVerseURLForServedTitles(t *testing.T) {
	q := store.Request{Kind: "title", Name: "Mario Kart Wii", Status: "beta"}
	if m := requestJSON(q); !strings.HasPrefix(m["verse_url"].(string), "https://verse.openpak.org/communities/") {
		t.Fatalf("%v", m)
	}
	q.Status = "planned"
	if _, ok := requestJSON(q)["verse_url"]; ok {
		t.Fatal("unserved title has a community")
	}
}

// Every place an account appears carries its picture, as /me does: fixtures once had avatar_url the live API lacked.
func TestAccountsCarryAvatarURL(t *testing.T) {
	s, fc, db := newTestAPI(t)
	st, err := media.NewMemStorage(), error(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Media = media.New(st)
	fc.friends["acct-a@x.test"] = []string{"acct-f"}
	fc.incoming = []core.Friend{{AccountID: "acct-in", DisplayName: "In"}}
	fc.outgoing = []core.Friend{{AccountID: "acct-out", DisplayName: "Out"}}
	fc.blocks = append(fc.blocks, [2]string{"acct-a@x.test", "acct-bl"})
	fc.invitations = []core.PendingInvitation{{ID: "i1", FromAccount: "acct-inv", FromName: "Inv", ExpiresAt: time.Now().Add(time.Hour)}}
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	_ = db
	for path, want := range map[string]string{
		"/api/v1/me/friends":          "/media/avatars/acct-f/256",
		"/api/v1/me/friends/requests": "/media/avatars/acct-in/256",
		"/api/v1/me/blocked":          "/media/avatars/acct-bl/256",
		"/api/v1/me/invitations":      "/media/avatars/acct-inv/256",
	} {
		if body := do(t, s, http.MethodGet, path, tok, nil).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s lacks %s: %s", path, want, body)
		}
	}
	if body := do(t, s, http.MethodGet, "/api/v1/me/friends/requests", tok, nil).Body.String(); !strings.Contains(body, "/media/avatars/acct-out/256") {
		t.Errorf("outgoing lacks avatar_url: %s", body)
	}
}

func TestEveryTitleCarriesArtURL(t *testing.T) {
	sw := store.Request{Kind: "title", Name: "Splatoon 3", Console: "Switch", TitleID: "0100C2500FC20000", Status: "live"}
	if m := requestJSON(sw); m["art_url"] != "/titles/icon/0100C2500FC20000" {
		t.Fatalf("switch icon: %v", m["art_url"])
	}
	other := store.Request{Kind: "title", Name: "A Game With No Tile", Console: "Wii", Status: "live"}
	if v, ok := requestJSON(other)["art_url"]; !ok || v != "" {
		t.Fatalf("a title with no art still carries art_url (empty): %v %v", v, ok)
	}
	if _, ok := requestJSON(store.Request{Kind: "feature", Name: "Chat"})["art_url"]; ok {
		t.Fatal("features have no art")
	}
}

func TestRewardsThrottle(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me" {
			_, _ = w.Write([]byte("{}"))
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/claim") && r.URL.Path != "/v1/me/missions" {
			t.Errorf("unexpected follow-up call %s", r.URL.Path)
		}
		w.Header().Set("Retry-After", "17")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	cli := rewards.New(upstream.URL, "internal", "admin")
	s.Rewards, s.Pages = cli, &pages.Server{Rewards: cli}
	for _, rec := range []*httptest.ResponseRecorder{
		do(t, s, http.MethodPost, "/api/v1/me/rewards/claim", tok, map[string]string{"mission": "test", "period": "once"}),
		do(t, s, http.MethodGet, "/api/v1/me/rewards", tok, nil),
	} {
		if rec.Code != 429 || rec.Header().Get("Retry-After") != "17" || !strings.Contains(rec.Body.String(), "rate_limited") {
			t.Fatalf("got %d %v %s", rec.Code, rec.Header(), rec.Body.String())
		}
	}
}

func TestProfileIconAvatars(t *testing.T) {
	s, _, db := newTestAPI(t)
	s.MediaLimit = ratelimit.New(100, time.Hour)
	stMedia := media.NewMemStorage()
	s.Media = media.New(stMedia)
	tok := mintFor(t, s, "a@x.test", "password-A-1")

	var pngBuf bytes.Buffer
	if err := pngEncode(&pngBuf); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	st := rewardstest.NewState()
	st.Owned["icon-tabby"] = true
	st.Owned["badge-founder"] = true
	st.Equipped["profile_icon"] = "icon-tabby"
	st.ThemeAssets = map[string]string{"icon-tabby": string(pngBytes)}
	cli := rewardstest.New(t, st)
	s.Rewards, s.Pages = cli, &pages.Server{Rewards: cli, Media: s.Media, DB: db}

	// GET /api/v1/avatars returns presets (?v=3, kind=preset) and owned profile_icon items only.
	rec := do(t, s, http.MethodGet, "/api/v1/avatars", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("avatars: %d %s", rec.Code, rec.Body.String())
	}
	var choices struct {
		Avatars []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			URL      string `json:"url"`
			Kind     string `json:"kind"`
			Equipped *bool  `json:"equipped"`
		} `json:"avatars"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &choices); err != nil {
		t.Fatal(err)
	}
	var sawAurora, sawTabby bool
	for _, a := range choices.Avatars {
		switch a.ID {
		case "aurora":
			sawAurora = true
			if a.Name != "Aurora" || a.URL != "/media/avatars/preset/aurora.png?v=3" || a.Kind != "preset" || a.Equipped != nil {
				t.Fatalf("unexpected preset entry: %+v", a)
			}
		case "icon-tabby":
			sawTabby = true
			if a.Name != "Tabby" || a.URL != "/account/rewards/preview/icon-tabby" || a.Kind != "profile_icon" || a.Equipped == nil || !*a.Equipped {
				t.Fatalf("unexpected icon entry: %+v", a)
			}
		case "icon-ember-fox", "badge-founder":
			t.Fatalf("unexpected non-owned or non-icon entry in choices: %+v", a)
		}
	}
	if !sawAurora || !sawTabby {
		t.Fatalf("missing expected entries (aurora=%v tabby=%v): %+v", sawAurora, sawTabby, choices.Avatars)
	}

	// Unowned or non-profile_icon items are rejected with 403.
	for _, body := range []map[string]string{
		{"reward_item": "icon-ember-fox"},
		{"preset": "icon-ember-fox"},
		{"reward_item": "badge-founder"},
	} {
		rec = do(t, s, http.MethodPost, "/api/v1/me/avatar", tok, body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "you do not own this profile icon") {
			t.Fatalf("unowned %v: got %d %s", body, rec.Code, rec.Body.String())
		}
	}

	// Unknown non-icon preset still answers 400.
	if rec = do(t, s, http.MethodPost, "/api/v1/me/avatar", tok, map[string]string{"preset": "not-a-preset"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown preset: got %d %s", rec.Code, rec.Body.String())
	}

	// Applying an owned profile_icon via reward_item stores the avatar, stamps DB, and equips it.
	st.Equipped["profile_icon"] = ""
	if rec = do(t, s, http.MethodPost, "/api/v1/me/avatar", tok, map[string]string{"reward_item": "icon-tabby"}); rec.Code != http.StatusOK {
		t.Fatalf("choose reward_item: %d %s", rec.Code, rec.Body.String())
	}
	if st.Equipped["profile_icon"] != "icon-tabby" {
		t.Fatalf("profile_icon not equipped: %q", st.Equipped["profile_icon"])
	}
	raw, err := s.Media.Avatar(context.Background(), "acct-a@x.test", media.SizeSmall)
	if err != nil {
		t.Fatalf("stored avatar missing: %v", err)
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("stored avatar invalid image: %v", err)
	}
	if _, err := db.GetMedia(context.Background(), "acct-a@x.test", "avatar"); err != nil {
		t.Fatalf("media row not stamped: %v", err)
	}

	// Legacy {"preset": "icon-..."} also works for an owned icon, including Preview fallback.
	st.Owned["icon-ember-fox"] = true
	previewSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/me/inventory":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"id":"icon-ember-fox","kind":"profile_icon","name":"Ember Fox"}]}`))
		case "/internal/v1/adapter/items/icon-ember-fox/asset":
			http.NotFound(w, r)
		case "/v1/items/icon-ember-fox/preview":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/v1/me/equipped/profile_icon":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected rewards call %s %s", r.Method, r.URL.Path)
		}
	}))
	defer previewSrv.Close()
	previewCli := rewards.New(previewSrv.URL, "int", "adm")
	s.Rewards, s.Pages = previewCli, &pages.Server{Rewards: previewCli, Media: s.Media, DB: db}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/avatar", tok, map[string]string{"preset": "icon-ember-fox"}); rec.Code != http.StatusOK {
		t.Fatalf("choose preset icon fallback: %d %s", rec.Code, rec.Body.String())
	}

	// Equipping a profile_icon through /api/v1/me/rewards/equip also updates the live OpenPak avatar.
	s.Rewards, s.Pages = cli, &pages.Server{Rewards: cli, Media: s.Media, DB: db}
	before := time.Now().Add(-time.Hour).UTC()
	if err := db.UpsertMedia(context.Background(), store.MediaRecord{AccountID: "acct-a@x.test", Kind: "avatar", UpdatedAt: before}); err != nil {
		t.Fatal(err)
	}
	if rec = do(t, s, http.MethodPost, "/api/v1/me/rewards/equip", tok, map[string]string{"slot": "profile_icon", "item": "icon-tabby"}); rec.Code != http.StatusOK {
		t.Fatalf("rewards equip profile_icon: %d %s", rec.Code, rec.Body.String())
	}
	gotMeta, err := db.GetMedia(context.Background(), "acct-a@x.test", "avatar")
	if err != nil || !gotMeta.UpdatedAt.After(before) {
		t.Fatalf("rewards equip did not stamp avatar: meta=%+v err=%v", gotMeta, err)
	}

	// Unreachable rewards still serves presets on GET /api/v1/avatars and answers 503 when Rewards is nil on choose.
	st.Down = true
	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer downSrv.Close()
	s.Rewards = rewards.New(downSrv.URL, "int", "adm")
	rec = do(t, s, http.MethodGet, "/api/v1/avatars", tok, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "aurora.png?v=3") {
		t.Fatalf("avatars with down rewards: %d %s", rec.Code, rec.Body.String())
	}
	s.Rewards = nil
	if rec = do(t, s, http.MethodPost, "/api/v1/me/avatar", tok, map[string]string{"reward_item": "icon-tabby"}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no rewards on choose: got %d %s", rec.Code, rec.Body.String())
	}
}

func TestRewardsCatalogFailure(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me/catalog" {
			_, _ = w.Write([]byte(`{"items":[`))
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer upstream.Close()
	cli := rewards.New(upstream.URL, "", "")
	s.Rewards, s.Pages = cli, &pages.Server{Rewards: cli}
	rec := do(t, s, http.MethodGet, "/api/v1/me/rewards", tok, nil)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "rewards_unavailable") {
		t.Fatalf("broken catalogue returned %d %s", rec.Code, rec.Body.String())
	}
}
