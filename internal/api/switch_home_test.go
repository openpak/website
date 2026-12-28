package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

func TestSwitchHomeSnapshot(t *testing.T) {
	s, fc, db := newTestAPI(t)
	s.StatusCacheTTL = 30 * time.Second

	if err := db.SeedRequests(context.Background(), []store.Request{
		{Kind: "title", Name: "Mario Kart 8 Deluxe", Console: "switch", Status: "live", TitleID: "0100152000022000"},
		{Kind: "title", Name: "Super Mario Maker 2", Console: "switch", Status: "beta", TitleID: "01009B90006DC000"},
		{Kind: "title", Name: "Planned Game", Console: "switch", Status: "planned", TitleID: "0100111122220000"},
	}); err != nil {
		t.Fatal(err)
	}

	fc.players = []core.TitlePlayers{
		{Namespace: "switch", TitleID: "0100152000022000", Players: 7},
		{Namespace: "wiiu", TitleID: "000500001010ec00", Players: 3},
	}
	fc.networkPlayers = map[string]int{"switch": 7, "wiiu": 3}
	fc.totalPlayers = 10

	s.SwitchHomeEvents = func(context.Context) ([]SwitchHomeEvent, error) {
		return []SwitchHomeEvent{
			{ID: "cup-1", TitleID: "0100152000022000", Title: "Mario Kart 8 Deluxe Weekend Cup"},
		}, nil
	}
	s.SwitchHomeShopVersions = func(context.Context) ([]SwitchShopVersion, error) {
		return []SwitchShopVersion{
			{TitleID: "01FE000000000000", Version: "v0.7.1"},
		}, nil
	}
	s.SwitchHomeTitleVersions = func(context.Context) (map[string]uint32, error) {
		return map[string]uint32{
			"0100152000022000": 1376256, // MK8D latest
			"0100726014352000": 983040,  // Diablo II latest
			"0100f2c0115b6000": 196608,  // TOTK latest (single-player retail title)
		}, nil
	}

	rec := do(t, s, http.MethodGet, "/api/v1/switch/home", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=30" {
		t.Fatalf("Cache-Control=%q", cc)
	}

	var out struct {
		PlayersOnline int                  `json:"players_online"`
		Titles        []switchHomeTitleRow `json:"titles"`
		Events        []SwitchHomeEvent    `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.PlayersOnline != 7 {
		t.Fatalf("players_online=%d, want 7", out.PlayersOnline)
	}
	if len(out.Events) != 1 || out.Events[0].ID != "cup-1" || out.Events[0].TitleID != "0100152000022000" {
		t.Fatalf("events=%+v", out.Events)
	}
	if len(out.Titles) != 3 {
		t.Fatalf("titles=%+v, want 3", out.Titles)
	}
	if out.Titles[0].TitleID != "0100152000022000" || out.Titles[0].Players != 7 || !out.Titles[0].Event || !out.Titles[0].Supported || out.Titles[0].PatchVer != 1376256 {
		t.Fatalf("titles[0]=%+v", out.Titles[0])
	}
	if out.Titles[1].TitleID != "01fe000000000000" || out.Titles[1].Version != "0.7.1" {
		t.Fatalf("titles[1]=%+v", out.Titles[1])
	}
	if out.Titles[2].TitleID != "01009b90006dc000" || !out.Titles[2].Supported || out.Titles[2].Players != 0 {
		t.Fatalf("titles[2]=%+v", out.Titles[2])
	}

	// POST with installed versions: flags outdated retail games (including non-OpenPak titles)
	// and ignores up-to-date ones.
	postRec := do(t, s, http.MethodPost, "/api/v1/switch/home", "", map[string]any{
		"installed": map[string]uint32{
			"0100152000022000": 1376256, // up to date
			"0100726014352000": 655360,  // outdated Diablo II
			"0100f2c0115b6000": 65536,   // outdated single-player game
		},
	})
	if postRec.Code != http.StatusOK {
		t.Fatalf("post status=%d body=%s", postRec.Code, postRec.Body.String())
	}
	var postOut struct {
		Titles []switchHomeTitleRow `json:"titles"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &postOut); err != nil {
		t.Fatalf("post decode: %v", err)
	}
	byID := map[string]switchHomeTitleRow{}
	for _, r := range postOut.Titles {
		byID[r.TitleID] = r
	}
	if byID["0100152000022000"].Update {
		t.Fatalf("MK8D is up to date, should not be flagged update")
	}
	if !byID["0100726014352000"].Update {
		t.Fatalf("Diablo II is outdated, expected update=true: %+v", byID["0100726014352000"])
	}
	if !byID["0100f2c0115b6000"].Update {
		t.Fatalf("TOTK is outdated, expected update=true: %+v", byID["0100f2c0115b6000"])
	}
}
