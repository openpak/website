package pages

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/rewards/rewardstest"
)

func TestRewardsPage(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	rec := login(t, s, "a@x.test", "password-A-1")
	w := authedRequest(s, rec, http.MethodGet, "/account/rewards", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "not available") {
		t.Fatalf("no backend: %d", w.Code)
	}

	st := rewardstest.NewState()
	st.Balance, st.Lifetime, st.PlayPoints = 120, 130, 3
	st.Progress["daily-play-30"] = 900
	st.Progress["first-online"] = 120 // done, claimable
	st.Owned["badge-founder"] = true
	st.Equipped["badge"] = "badge-founder"
	st.Ledger = append(st.Ledger, rewardstest.LedgerLine(2, "earn", "mission", "daily-play-30:2026-11-02", time.Hour), rewardstest.LedgerLine(-100, "spend", "redeem", "badge-launch-season", 2*time.Hour))
	s.Rewards = rewardstest.New(t, st)

	get := func(path string) string {
		w := authedRequest(s, rec, http.MethodGet, path, nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	has := func(path string, want ...string) {
		t.Helper()
		body := get(path)
		for _, x := range want {
			if !strings.Contains(body, x) {
				t.Errorf("%s lacks %q", path, x)
			}
		}
	}
	lacks := func(path string, not ...string) {
		t.Helper()
		body := get(path)
		for _, x := range not {
			if strings.Contains(body, x) {
				t.Errorf("%s has %q", path, x)
			}
		}
	}

	// Missions is the default tab: the balance, today's cap, the claimable mission with its button, the
	// one in progress with its numbers, and the history with names rather than ids.
	has("/account/rewards", ">120<", "3 of 8", "Rewards ready to claim: 1", "Claim 3 points", "Play for 30 minutes", "15 min / 30 min",
		"Recent points", "Mission", "<b>Play for 30 minutes</b>", `class="lcard"`, "/static/rewards/act-daily-play.png", "/account/rewards/preview/badge-first-link", `aria-current="page"`, "rewards.js")
	lacks("/account/rewards", "rewards.tab", "rewards.m.", "rewards.claim", "daily-play-30:") // no raw keys, no raw ids
	lacks("/account/rewards", "cardrows")                                                     // no list rows for missions or the points history: everything is a card

	// Every /account page is inside the account shell, with its own entry current.
	for path, entry := range map[string]string{"/account/rewards": "/account/rewards", "/account/activity": "/account/activity", "/account/trophies": "/account/trophies",
		"/account/parental": "/account/parental", "/account/saves": "/account/saves", "/account/chat": "/account/chat", "/account": "/account"} {
		body := get(path)
		if !strings.Contains(body, `class="acct-main"`) || !strings.Contains(body, `<a href="`+entry+`" aria-current="page">`) && !strings.Contains(body, `<a href="`+entry+`" aria-current="page"`) {
			t.Errorf("%s is not inside the account shell with %s current", path, entry)
		}
	}

	// The shop lands on visual category cards (Profile & App + each game as its own category), then drills down into subcategories and confirm dialogs.
	has("/account/rewards?tab=shop", `class="rwcats"`, `class="rwcat"`, `kind=badge`, `kind=profile_icon`, `kind=theme`, `game=dst`, `game=stumble-guys`, "Don&#39;t Starve Together", "Stumble Guys")
	lacks("/account/rewards?tab=shop", `>Game items<`, `id="r-badge-launch-season"`)
	has("/account/rewards?tab=shop&kind=badge", `class="gtiles under"`, `href="#r-badge-launch-season"`, `id="r-badge-launch-season"`, "100 pts",
		"Redeem for 100 points", `name="key"`)
	has("/account/rewards?tab=shop&kind=theme", `class="rwcats"`, "OpenPak Palettes", "Console Eras")
	has("/account/rewards?tab=shop&kind=theme&sub=palettes", `class="gtiles under wide"`, "Harbor", "You need 280 more points.")
	lacks("/account/rewards?tab=shop&kind=theme&sub=palettes", "Launch Season")
	lacks("/account/rewards?tab=shop&kind=badge", `id="r-badge-founder"`) // granted-only items are not for sale

	// The collection: the Founder seal apart, the rest grouped.
	has("/account/rewards?tab=collection", "Founder", "Equipped", `name="slot" value="badge"`, "Unequip")
	has("/account/rewards?tab=settings", `name="showcase"`, `name="paused"`)
	has("/account/rewards?tab=nonsense", "Ready to claim") // an unknown tab is the first one

	// Messages come back typed, and name only what the service listed.
	has("/account/rewards?tab=shop&m=nopoints", `notice bad`, `role="alert"`, "enough points")
	has("/account/rewards?tab=missions&m=claimed&n=3", `notice ok`, "Claimed 3 points.")
	has("/account/rewards?tab=collection&m=equipped&i=badge-founder", "Founder is equipped.")
	lacks("/account/rewards?tab=collection&m=redeemed&i=<script>", "<script>alert")

	if !strings.HasPrefix(st.Bearer, "Bearer ") || len(st.Bearer) < 10 {
		t.Errorf("the service was not given the session: %q", st.Bearer)
	}

	// Actions go back to the tab they belong to, with a message.
	loc := func(path string, form url.Values) string {
		t.Helper()
		w := authedRequest(s, rec, http.MethodPost, path, &form)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Header().Get("Location")
	}
	if l := loc("/account/rewards/redeem", url.Values{"item": {"theme-harbor"}}); l != "/account/rewards?m=nopoints&tab=shop" {
		t.Errorf("too dear: %q", l)
	}
	if l := loc("/account/rewards/redeem", url.Values{"item": {"badge-launch-season"}}); l != "/account/rewards?i=badge-launch-season&m=redeemed&tab=collection" {
		t.Errorf("redeem: %q", l)
	}
	if l := loc("/account/rewards/redeem", url.Values{"item": {"badge-launch-season"}}); l != "/account/rewards?m=owned&tab=shop" {
		t.Errorf("owned: %q", l)
	}
	if l := loc("/account/rewards/claim", url.Values{"mission": {"first-online"}, "period": {"once"}}); l != "/account/rewards?m=claimed&n=3&tab=missions" {
		t.Errorf("claim: %q", l)
	}
	if l := loc("/account/rewards/equip", url.Values{"slot": {"badge"}, "item": {""}}); l != "/account/rewards?i=&m=unequipped&tab=collection" {
		t.Errorf("unequip: %q", l)
	}
	if l := loc("/account/rewards/settings", url.Values{"showcase": {"1"}}); l != "/account/rewards?m=saved&tab=settings" || !st.Pub || st.Paused {
		t.Errorf("settings: %q %v %v", l, st.Pub, st.Paused)
	}
	st.Frozen = true
	if l := loc("/account/rewards/redeem", url.Values{"item": {"icon-tabby"}}); l != "/account/rewards?m=frozen&tab=shop" {
		t.Errorf("frozen: %q", l)
	}

	// A service that does not answer is a page that says so and offers another try, not an error page.
	st.Down = true
	has("/account/rewards?tab=shop", "not available right now", "Try again", `href="/account/rewards?tab=shop"`)
}

// A badge ladder is one tile in Missions (the next tier) and one in My items (the highest earned), never both
// in the same place and never listed twice; the shop holds only what is not owned.
func TestRewardsBadgeTiles(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	rec := login(t, s, "a@x.test", "password-A-1")
	st := rewardstest.NewState()
	st.Balance = 500
	st.Counts["kart_sessions"], st.Counts["turf_sessions"] = 26, 10
	for _, id := range []string{"kart-races-1", "kart-races-10", "kart-races-25", "splatoon-matches-1"} {
		st.Claimed[id] = true
	}
	for _, m := range rewardstest.Missions {
		if strings.HasPrefix(m.ID, "friends-played-") {
			st.Claimed[m.ID] = true // a finished ladder
		}
	}
	st.Counts["friends_played_with"] = 250
	for _, id := range []string{"badge-kart-1", "badge-kart-10", "badge-kart-25", "badge-turf-1", "icon-tabby"} {
		st.Owned[id] = true
	}
	st.Equipped["badge"] = "badge-kart-25"
	s.Rewards = rewardstest.New(t, st)
	get := func(path string) string { return authedRequest(s, rec, http.MethodGet, path, nil).Body.String() }

	m := get("/account/rewards?tab=missions")
	for _, want := range []string{"In progress", `href="#l-kart"`, "Kart Sessions · Silver", "26 / 50", `id="l-kart"`, "Get 15 points &#43; badge", `href="#l-turf"`, "Claim 5 points", "Turf Sessions · Copper"} {
		if !strings.Contains(m, want) {
			t.Errorf("missions lacks %q", want)
		}
	}
	if i := strings.Index(m, `id="done-h"`); i < 0 || !strings.Contains(m[i:], `href="#l-friends"`) || strings.Contains(m[:i], `href="#l-friends"`) || strings.Contains(m, ">Equip<") {
		t.Error("a finished ladder is not under Completed, or an equip button is in Missions")
	}
	if strings.Contains(m, "cardrows") {
		t.Error("a mission or history row in Missions")
	}

	my := get("/account/rewards?tab=collection")
	for _, want := range []string{`href="#l-kart"`, "Kart Sessions · Bronze", "26 / 50", "Equipped", `href="#l-friends"`, "Completed", "Friends Played With · Diamond", "Max", "Equipped now"} {
		if !strings.Contains(my, want) {
			t.Errorf("my items lacks %q", want)
		}
	}
	if strings.Contains(my, "/account/rewards/claim") {
		t.Error("a claim button in My items")
	}
	for _, dup := range []string{`aria-label="Equip: 10 Kart Sessions"`, `aria-label="Equip: 25 Kart Sessions"`, `aria-label="Equip: 1 Turf Sessions"`} {
		if strings.Contains(my, dup) {
			t.Errorf("a ladder badge is listed twice: %s", dup)
		}
	}
	if n := strings.Count(my, `href="#l-kart"`); n != 1 {
		t.Errorf("the Kart ladder is %d tiles", n)
	}

	shop := get("/account/rewards?tab=shop&kind=profile_icon&sub=all")
	if strings.Contains(shop, `id="r-icon-tabby"`) || !strings.Contains(shop, `id="r-icon-ember-fox"`) || strings.Contains(shop, "Owned") {
		t.Error("the shop lists something owned, or lacks something for sale")
	}

	// Equip puts in the slot the highest tier earned.
	form := url.Values{"slot": {"badge"}, "item": {"badge-kart-25"}}
	if w := authedRequest(s, rec, http.MethodPost, "/account/rewards/equip", &form); w.Code != http.StatusSeeOther {
		t.Errorf("equip: %d", w.Code)
	}

	// Equipping a profile_icon also updates the live OpenPak avatar and stamps the media row.
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	st.ThemeAssets = map[string]string{"icon-tabby": pngBuf.String()}
	iconForm := url.Values{"slot": {"profile_icon"}, "item": {"icon-tabby"}}
	if w := authedRequest(s, rec, http.MethodPost, "/account/rewards/equip", &iconForm); w.Code != http.StatusSeeOther {
		t.Fatalf("equip profile_icon: %d", w.Code)
	}
	if _, err := s.Media.Avatar(context.Background(), "acct-a@x.test", media.SizeSmall); err != nil {
		t.Fatalf("profile_icon avatar not stored: %v", err)
	}
	if got, err := s.DB.GetMedia(context.Background(), "acct-a@x.test", "avatar"); err != nil || got.UpdatedAt.IsZero() {
		t.Fatalf("profile_icon media row not stamped: %+v err=%v", got, err)
	}
}

func TestTargetTextGroupsThousands(t *testing.T) {
	for lang, want := range map[string]string{"en": "1,000", "de": "1.000"} {
		if got := targetText(lang, rewards.Mission{Metric: "titles_played", Target: 1000}); got != want {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
	if got := targetText("en", rewards.Mission{Metric: "lifetime_play_seconds", Target: 2500 * 3600}); !strings.Contains(got, "2,500") {
		t.Errorf("hours: %q", got)
	}
}

// Game cosmetics are items of their own kind: listed in the shop and the collection under the game's name, with no
// art of ours (the placeholder tile), and bought like any other item.
func TestRewardsGameCosmetics(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	rec := login(t, s, "a@x.test", "password-A-1")
	st := rewardstest.NewState()
	st.Balance, st.Lifetime = 120, 120
	st.Owned["dst-skin-wilson-formal"] = true
	s.Rewards = rewardstest.New(t, st)
	get := func(path string) string {
		t.Helper()
		w := authedRequest(s, rec, http.MethodGet, path, nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	gamesRoot := get("/account/rewards?tab=shop&kind=game_cosmetic")
	for _, want := range []string{`class="rwcats"`, `game=dst`, `game=stumble-guys`, "Don&#39;t Starve Together", "Stumble Guys"} {
		if !strings.Contains(gamesRoot, want) {
			t.Errorf("game categories lacks %q", want)
		}
	}
	dstShop := get("/account/rewards?tab=shop&kind=game_cosmetic&sub=dst")
	sgShop := get("/account/rewards?tab=shop&kind=game_cosmetic&sub=stumble-guys")
	for _, want := range []string{"Festive Willow", "Don&#39;t Starve Together, Switch", "Game item", `src="/titles/icon/010090100E334000"`, `<span class="badge">Don&#39;t Starve Together</span> <span class="hint">Switch</span>`, `<h3 class="rwgroup"><img class="gicon" src="/titles/icon/010090100E334000" alt="" width="32" height="32">Don&#39;t Starve Together `} {
		if !strings.Contains(dstShop, want) {
			t.Errorf("dst shop lacks %q", want)
		}
	}
	for _, want := range []string{"Blue Runner", "Stumble Guys, Switch", "Game item", `src="/titles/icon/0100A9E01AE9A000"`, `<span class="badge">Stumble Guys</span> <span class="hint">Switch</span>`, `<h3 class="rwgroup"><img class="gicon" src="/titles/icon/0100A9E01AE9A000" alt="" width="32" height="32">Stumble Guys `} {
		if !strings.Contains(sgShop, want) {
			t.Errorf("stumble guys shop lacks %q", want)
		}
	}
	shop := dstShop + sgShop
	if strings.Contains(shop, "<b>Festive Willow</b>") {
		t.Error("the item's name is drawn inside the tile art as well as in its caption")
	}
	if !strings.Contains(shop, "themes and game items") {
		t.Error("the intro does not mention game items")
	}
	if strings.Contains(shop, "Formal Wilson") {
		t.Error("an owned item is still for sale")
	}
	if strings.Contains(shop, "rewards.k") {
		t.Error("raw translation key")
	}
	// A game the site has no art for falls back to the placeholder, named by the game.
	iv := s.itemOf("en", rewards.Me{}, rewards.Item{ID: "x", Kind: "game_cosmetic", Name: "Thing", Game: &rewards.GameInfo{GameID: "some-new-game"}})
	if iv.Art != "" || iv.GameName != "some new game" {
		t.Errorf("fallback: art %q name %q", iv.Art, iv.GameName)
	}
	if got := itemJSON(s.itemOf("en", rewards.Me{}, rewards.Item{ID: "x", Kind: "game_cosmetic", Name: "T", Game: &rewards.GameInfo{GameID: "dst"}})).Img; got != "/titles/icon/010090100E334000" {
		t.Errorf("app image: %q", got)
	}
	for gid, want := range map[string]struct{ name, img string }{
		"fall-guys":           {"Fall Guys", "/titles/icon/0100C3C015738000"},
		"among-us":            {"Among Us", "/titles/icon/0100B0C013912000"},
		"crash-team-racing":   {"Crash Team Racing Nitro-Fueled", "/titles/icon/0100F9F00C696000"},
		"super-animal-royale": {"Super Animal Royale", "/titles/icon/0100DB3011E8C000"},
		"splatoon-2":          {"Splatoon 2", "/titles/icon/0100F8F0000A2000"},
		"splatoon-3":          {"Splatoon 3", "/titles/icon/0100C2500FC20000"},
	} {
		iv := s.itemOf("en", rewards.Me{}, rewards.Item{ID: "x", Kind: "game_cosmetic", Name: "T", Game: &rewards.GameInfo{GameID: gid}})
		if iv.GameName != want.name {
			t.Errorf("%s name = %q, want %q", gid, iv.GameName, want.name)
		}
		if got := itemJSON(iv).Img; got != want.img {
			t.Errorf("%s app image = %q, want %q", gid, got, want.img)
		}
	}
	mine := get("/account/rewards?tab=collection")
	if !strings.Contains(mine, "Formal Wilson") || !strings.Contains(mine, `<img class="gicon" src="/titles/icon/010090100E334000" alt="" width="32" height="32">Don&#39;t Starve Together`) {
		t.Error("collection lacks the owned game item")
	}
	if strings.Contains(mine, `name="slot" value="game_cosmetic"`) {
		t.Error("a game item has an Equip button: it is equipped in the game")
	}
	if !strings.Contains(mine, `<span class="badge">Don&#39;t Starve Together</span> <span class="hint">Switch</span>`) {
		t.Error("collection does not say which game the item is for")
	}
}

func TestRewardsPreviewETag(t *testing.T) {
	s, _, _ := newTestServer(t)
	st := rewardstest.NewState()
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	st.ThemeAssets = map[string]string{"badge-founder": pngBuf.String()}
	s.Rewards = rewardstest.New(t, st)
	mux := s.Handler()

	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/account/rewards/preview/badge-founder", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first preview status: %d", rec1.Code)
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag header on preview response")
	}
	if got := rec1.Header().Get("Cache-Control"); got != "public, max-age=60, must-revalidate" {
		t.Fatalf("Cache-Control: got %q, want %q", got, "public, max-age=60, must-revalidate")
	}
	if rec1.Body.Len() == 0 {
		t.Fatal("empty preview body")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/account/rewards/preview/badge-founder", nil)
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("conditional match status: got %d, want 304", rec2.Code)
	}
	if rec2.Body.Len() != 0 {
		t.Fatalf("304 response unexpectedly had %d body bytes", rec2.Body.Len())
	}

	req3 := httptest.NewRequest(http.MethodGet, "/account/rewards/preview/badge-founder", nil)
	req3.Header.Set("If-None-Match", `"stale-etag"`)
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || rec3.Body.Len() != rec1.Body.Len() {
		t.Fatalf("mismatched If-None-Match: status=%d len=%d want len=%d", rec3.Code, rec3.Body.Len(), rec1.Body.Len())
	}
}

func TestRewardsShopDrilldown(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	rec := login(t, s, "a@x.test", "password-A-1")

	st := rewardstest.NewState()
	st.Balance, st.Lifetime = 200, 200
	p150 := 150
	p450 := 450
	p80 := 80
	// Seed >16 profile_icon items across multiple packs so profile_icon drills into pack cards.
	for i := 1; i <= 10; i++ {
		st.Extra = append(st.Extra, rewardstest.Item{
			ID: "icon-extra-snack-" + string(rune('a'+i-1)), Kind: "profile_icon",
			Name: "Snack Icon " + string(rune('A'+i-1)), Description: "Treat. Part of the Snacks pack.",
			Price: &p150, Platforms: []string{"web", "app"},
		})
	}
	for i := 1; i <= 10; i++ {
		st.Extra = append(st.Extra, rewardstest.Item{
			ID: "icon-extra-switch-" + string(rune('a'+i-1)), Kind: "profile_icon",
			Name: "Switch Icon " + string(rune('A'+i-1)), Description: "Split color. Part of the Switch Era: Party Pack.",
			Price: &p450, Platforms: []string{"web", "app"},
		})
	}
	// Seed >24 DST items and another Stumble Guys slot to test game pagination + slot filtering.
	for i := 1; i <= 28; i++ {
		name := fmt.Sprintf("Starter Pack %d", 2000+i)
		if i%2 == 0 {
			name = fmt.Sprintf("Complete Victorian Chest %d", i)
		}
		st.Extra = append(st.Extra, rewardstest.Item{
			ID: "dst-extra-" + string(rune('a'+(i-1)/26)) + string(rune('a'+(i-1)%26)), Kind: "game_cosmetic",
			Name: name, Price: &p80,
			Platforms: []string{"switch"}, GameID: "dst", GameSlot: "pack", Rarity: "rare",
		})
	}
	st.Owned["dst-skin-wilson-formal"] = true
	st.Owned["dst-skin-willow-festive"] = true
	st.Extra = append(st.Extra,
		rewardstest.Item{ID: "sg-emote-cheer", Kind: "game_cosmetic", Name: "Cheer Emote", Price: &p80, Platforms: []string{"switch"}, GameID: "stumble-guys", GameSlot: "emote", Rarity: "common"},
		rewardstest.Item{ID: "theme-era-switch", Kind: "theme", Name: "Switch Era", Description: "Red and blue.", Price: &p450, Platforms: []string{"web", "app"}},
		rewardstest.Item{ID: "theme-kart", Kind: "theme", Name: "Kart", Description: "Amber racing.", Price: &p450, Platforms: []string{"web", "app"}},
		rewardstest.Item{ID: "theme-game-island", Kind: "theme", Name: "Island Breeze", Description: "Tropical seafoam.", Price: &p450, Platforms: []string{"web", "app"}},
		rewardstest.Item{ID: "theme-mood-synthwave", Kind: "theme", Name: "Synthwave", Description: "Midnight plum.", Price: &p450, Platforms: []string{"web", "app"}},
	)
	s.Rewards = rewardstest.New(t, st)
	get := func(path string) string {
		t.Helper()
		w := authedRequest(s, rec, http.MethodGet, path, nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}

	root := get("/account/rewards?tab=shop")
	if strings.Contains(root, "<dialog ") {
		t.Fatal("shop root unexpectedly emitted item dialogs")
	}
	for _, want := range []string{`class="rwcats"`, "Profile &amp; App", "Games", "Badges", "Profile icons", "Themes", "Don&#39;t Starve Together", "Stumble Guys", "game=dst", "game=stumble-guys"} {
		if !strings.Contains(root, want) {
			t.Errorf("shop root lacks %q", want)
		}
	}
	if strings.Contains(root, ">Game items<") {
		t.Fatal("shop root unexpectedly merged games under Game items")
	}

	iconPacks := get("/account/rewards?tab=shop&kind=profile_icon")
	if strings.Contains(iconPacks, "<dialog ") {
		t.Fatal("profile_icon packs screen unexpectedly emitted item dialogs")
	}
	for _, want := range []string{`class="rwcats"`, "Classics", "Snacks Pack", "Switch Era: Party Pack", `sub=all`, "View all", "/static/rewards/subcats/profile-icon-classics.webp", "/static/rewards/subcats/profile-icon-snacks-pack.webp", "/static/rewards/subcats/profile-icon-switch-era-party-pack.webp"} {
		if !strings.Contains(iconPacks, want) {
			t.Errorf("profile_icon packs lacks %q", want)
		}
	}

	snacks := get("/account/rewards?tab=shop&kind=profile_icon&sub=snacks-pack")
	if !strings.Contains(snacks, "Snack Icon A") || strings.Contains(snacks, "Switch Icon A") || !strings.Contains(snacks, `class="rwcrumbs"`) {
		t.Errorf("snacks pack filter failed")
	}

	allIconsP2 := get("/account/rewards?tab=shop&kind=profile_icon&sub=all&page=2")
	if !strings.Contains(allIconsP2, `class="rwpager"`) || !strings.Contains(allIconsP2, "Page 2 of ") {
		t.Errorf("all icons pagination failed")
	}

	themeSubs := get("/account/rewards?tab=shop&kind=theme")
	for _, want := range []string{`class="rwcats"`, "OpenPak Palettes", "Game Palettes", "Console Eras", "Mood &amp; Atmosphere", `sub=all`, "View all", "/static/rewards/subcats/theme-palettes.webp", "/static/rewards/subcats/theme-game-palettes.webp", "/static/rewards/subcats/theme-console-eras.webp", "/static/rewards/subcats/theme-moods.webp"} {
		if !strings.Contains(themeSubs, want) {
			t.Errorf("theme subcategories lacks %q", want)
		}
	}
	iPal := strings.Index(themeSubs, "OpenPak Palettes")
	iGame := strings.Index(themeSubs, "Game Palettes")
	iEra := strings.Index(themeSubs, "Console Eras")
	iMood := strings.Index(themeSubs, "Mood &amp; Atmosphere")
	if !(iPal >= 0 && iPal < iGame && iGame < iEra && iEra < iMood) {
		t.Errorf("theme collections out of order: pal=%d game=%d era=%d mood=%d", iPal, iGame, iEra, iMood)
	}
	eraThemes := get("/account/rewards?tab=shop&kind=theme&sub=console-eras")
	if !strings.Contains(eraThemes, "Switch Era") || strings.Contains(eraThemes, "Harbor") || !strings.Contains(eraThemes, "OpenPak Palettes") {
		t.Errorf("theme console-eras filter failed")
	}
	gameThemes := get("/account/rewards?tab=shop&kind=theme&sub=game-palettes")
	if !strings.Contains(gameThemes, "Kart") || !strings.Contains(gameThemes, "Island Breeze") || strings.Contains(gameThemes, "Harbor") || strings.Contains(gameThemes, "Synthwave") {
		t.Errorf("theme game-palettes filter failed")
	}
	moodThemes := get("/account/rewards?tab=shop&kind=theme&sub=moods")
	if !strings.Contains(moodThemes, "Synthwave") || strings.Contains(moodThemes, "Harbor") || strings.Contains(moodThemes, "Island Breeze") {
		t.Errorf("theme moods filter failed")
	}

	dstSubs := get("/account/rewards?tab=shop&kind=game_cosmetic&game=dst")
	for _, want := range []string{`class="rwcats"`, "Starter Packs", "Victorian", `sub=all`, "View all"} {
		if !strings.Contains(dstSubs, want) {
			t.Errorf("dst subcategories lacks %q", want)
		}
	}
	dstVictorian := get("/account/rewards?tab=shop&kind=game_cosmetic&game=dst&sub=victorian")
	if !strings.Contains(dstVictorian, "Complete Victorian Chest 2") || strings.Contains(dstVictorian, "Starter Pack 2001") {
		t.Errorf("dst victorian subcategory filter failed")
	}

	dstPage2 := get("/account/rewards?tab=shop&kind=game_cosmetic&game=dst&sub=all&page=2")
	if !strings.Contains(dstPage2, `class="rwpager"`) || !strings.Contains(dstPage2, "Page 2 of 2") {
		t.Errorf("dst pagination failed")
	}
	dstLegacyPage2 := get("/account/rewards?tab=shop&kind=game_cosmetic&sub=dst&page=2")
	if !strings.Contains(dstLegacyPage2, `class="rwpager"`) || !strings.Contains(dstLegacyPage2, "Page 2 of 2") {
		t.Errorf("legacy dst pagination failed")
	}

	sgSubs := get("/account/rewards?tab=shop&kind=game_cosmetic&game=stumble-guys")
	for _, want := range []string{`class="rwcats"`, "Emotes", "Skins", `sub=all`, "View all", "/static/rewards/subcats/game-stumble-guys-emote.webp", "/static/rewards/subcats/game-stumble-guys-skin.webp"} {
		if !strings.Contains(sgSubs, want) {
			t.Errorf("stumble guys subcategories lacks %q", want)
		}
	}
	sgEmotes := get("/account/rewards?tab=shop&kind=game_cosmetic&game=stumble-guys&sub=emote")
	if !strings.Contains(sgEmotes, "Cheer Emote") || strings.Contains(sgEmotes, "Blue Runner") {
		t.Errorf("stumble-guys emote subcategory failed")
	}
	sgLegacyEmotes := get("/account/rewards?tab=shop&kind=game_cosmetic&sub=stumble-guys&slot=emote")
	if !strings.Contains(sgLegacyEmotes, "Cheer Emote") || strings.Contains(sgLegacyEmotes, "Blue Runner") {
		t.Errorf("legacy stumble-guys slot filter failed")
	}

	search := get("/account/rewards?tab=shop&q=Cheer+Emote")
	if !strings.Contains(search, "Cheer Emote") || strings.Contains(search, "Switch Era") {
		t.Errorf("global shop search failed")
	}

	affordSnacks := get("/account/rewards?tab=shop&kind=profile_icon&sub=snacks-pack&affordable=1")
	if !strings.Contains(affordSnacks, "Snack Icon A") {
		t.Errorf("affordable filter inside snacks pack failed")
	}
	affordSwitch := get("/account/rewards?tab=shop&kind=profile_icon&sub=switch-era-party-pack&affordable=1")
	if strings.Contains(affordSwitch, "Switch Icon A") || !strings.Contains(affordSwitch, "Candy") {
		t.Errorf("affordable filter failed to exclude pricey items while keeping 150pt ones")
	}

	empty := get("/account/rewards?tab=shop&q=no-match-xyz-999")
	if !strings.Contains(empty, "No items match your filter.") {
		t.Errorf("empty filter notice missing")
	}
}

func TestShopSubcatArt(t *testing.T) {
	cases := []struct {
		kind, game, sub, wantSlug string
	}{
		{"profile_icon", "", "classics", "profile-icon-classics"},
		{"profile_icon", "", "3ds-era-illusion-pack", "profile-icon-3ds-era-illusion-pack"},
		{"theme", "", "game-palettes", "theme-game-palettes"},
		{"badge", "", "limited", "badge-limited"},
		{"game_cosmetic", "among-us", "hat", "game-among-us-hat"},
		{"game_cosmetic", "astroneer", "photo_filter", "game-astroneer-photo-filter"},
		{"game_cosmetic", "dst", "victorian", "game-dst-victorian"},
		{"game_cosmetic", "crash-team-racing", "body", "game-crash-team-racing-body"},
		{"game_cosmetic", "crash-team-racing", "character", "game-crash-team-racing-character"},
		{"game_cosmetic", "crash-team-racing", "decal", "game-crash-team-racing-decal"},
		{"game_cosmetic", "crash-team-racing", "paint", "game-crash-team-racing-paint"},
		{"game_cosmetic", "crash-team-racing", "skin", "game-crash-team-racing-skin"},
		{"game_cosmetic", "crash-team-racing", "sticker", "game-crash-team-racing-sticker"},
		{"game_cosmetic", "crash-team-racing", "wheel", "game-crash-team-racing-wheel"},
		{"game_cosmetic", "dst", "hallowed-nights", "game-dst-hallowed-nights"},
		{"game_cosmetic", "fall-guys", "upper", "game-fall-guys-upper"},
		{"game_cosmetic", "minecraft", "persona_capes", "game-minecraft-persona-capes"},
		{"game_cosmetic", "minecraft", "world_template", "game-minecraft-world-template"},
		{"game_cosmetic", "super-animal-royale", "death_explosion", "game-super-animal-royale-death-explosion"},
		{"game_cosmetic", "super-animal-royale", "glasses", "game-super-animal-royale-glasses"},
		{"game_cosmetic", "super-animal-royale", "gravestone", "game-super-animal-royale-gravestone"},
		{"game_cosmetic", "super-animal-royale", "pet", "game-super-animal-royale-pet"},
		{"game_cosmetic", "hello-kitty-island-adventure", "furniture", "game-hello-kitty-island-adventure-furniture"},
	}
	for _, tc := range cases {
		if got := shopSubcatArtSlug(tc.kind, tc.game, tc.sub); got != tc.wantSlug {
			t.Errorf("shopSubcatArtSlug(%q,%q,%q) = %q, want %q", tc.kind, tc.game, tc.sub, got, tc.wantSlug)
		}
		if got := shopSubcatArtURL(tc.kind, tc.game, tc.sub); got != "/static/rewards/subcats/"+tc.wantSlug+".webp" {
			t.Errorf("shopSubcatArtURL(%q,%q,%q) = %q, want /static/rewards/subcats/%s.webp", tc.kind, tc.game, tc.sub, got, tc.wantSlug)
		}
	}
	if m := shopSubcatArtMap(); len(m) < 120 {
		t.Fatalf("expected >=120 bundled shop banners (107 subcats + 13 games), got %d", len(m))
	}
	for _, gid := range []string{
		"among-us", "astroneer", "crash-team-racing", "dst", "fall-guys", "hello-kitty-island-adventure",
		"minecraft", "minecraft-dungeons", "minecraft-dungeons-2",
		"splatoon-2", "splatoon-3", "stumble-guys", "super-animal-royale",
	} {
		want := "/static/rewards/subcats/game-" + gid + ".webp"
		if got := shopGameBannerURL(gid); got != want {
			t.Errorf("shopGameBannerURL(%q) = %q, want %q", gid, got, want)
		}
	}
	// Subcategory without a custom banner falls back to item preview mosaics rather than repeating game cover art.
	card := buildShopCard("en", "starter-packs", "Starter Packs", "", "/account/rewards?tab=shop", []itemView{
		{Item: rewards.Item{ID: "dst-starter-1", HasPreview: true}, Art: "/titles/010090100E334000/icon.jpg"},
		{Item: rewards.Item{ID: "dst-starter-2", HasPreview: true}, Art: "/titles/010090100E334000/icon.jpg"},
	}, false, false, "")
	if len(card.Previews) != 2 || card.Previews[0] != "/account/rewards/preview/dst-starter-1" || card.Previews[1] != "/account/rewards/preview/dst-starter-2" {
		t.Fatalf("fallback subcategory previews = %v, want per-item previews", card.Previews)
	}
}

func TestShopTitleArtwork(t *testing.T) {
	title := itemView{Item: rewards.Item{ID: "title-early", Kind: "title"}}
	if got := itemJSON(title).Img; got != "" {
		t.Errorf("title without a preview advertised %q", got)
	}
	title.HasPreview = true
	if got := itemJSON(title).Img; got != "/account/rewards/preview/title-early" {
		t.Errorf("title preview = %q", got)
	}
}

func TestCTRShopCover(t *testing.T) {
	const icon = "/titles/icon/0100F9F00C696000"
	group := []kindGroup{{Kind: "game_cosmetic", Game: "crash-team-racing", GameArt: icon}}
	if got := groupsJSON(group, true)[0].Img; got != "/static/rewards/subcats/game-crash-team-racing.webp" {
		t.Errorf("CTR shop cover = %q", got)
	}
	if got := groupsJSON(group, false)[0].Img; got != icon {
		t.Errorf("CTR collection icon = %q", got)
	}
}
