package pages

import (
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

func TestTitlesRecompCompatRowsAndAutoVerify(t *testing.T) {
	acnh := store.Request{
		ID:      6,
		Kind:    "title",
		Name:    "Animal Crossing: New Horizons",
		Console: "Switch",
		Status:  "live",
		TitleID: "01006F8002326000",
	}
	mk8 := store.Request{
		ID:      4,
		Kind:    "title",
		Name:    "Mario Kart 8 Deluxe",
		Console: "Switch",
		Status:  "live",
		TitleID: "0100152000022000",
	}
	recomps := []store.RecompClient{{
		ClientID:    "recomp-horizons",
		Slug:        "recomp-horizons",
		DisplayName: "Project Horizons",
		RepoURL:     "https://github.com/ProjectHorizons/Horizons",
		OSes:        []string{"windows", "macos", "linux", "android"},
		Status:      "active",
	}}
	links := []store.TitleRecomp{{
		RequestID:     6,
		ClientID:      "recomp-horizons",
		TargetVersion: "3.0.3",
	}}
	plays := []core.PlayTally{{
		Namespace: "switch",
		TitleID:   "01006f8002326000",
		Client:    "recomp-horizons",
		OS:        "android",
		Total:     45 * time.Minute,
		Longest:   25 * time.Minute,
	}}

	rows := titleRowsWithRecomps([]store.Request{acnh, mk8}, nil, plays, nil, nil, recomps, links)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}

	// ACNH keeps all 5 existing Switch clients (Switch, Harbor, Ryujinx-OpenPak, LemoNX, Eden Harbor)
	// plus Project Horizons (Recomp), with Android auto-verified from playtime.
	acnhClients := rows[0].Clients()
	if len(acnhClients) != 6 {
		t.Fatalf("ACNH clients = %d (%+v), want 6", len(acnhClients), acnhClients)
	}
	rc := acnhClients[len(acnhClients)-1]
	if rc.Client != "Project Horizons (Recomp)" || rc.Icon != "/static/clients/recomp.svg" {
		t.Fatalf("recomp row = %+v", rc)
	}
	var verifiedAndroid bool
	for _, cell := range rc.Cells {
		if cell.OS == "Android" && cell.Verified && cell.Played == 45*time.Minute {
			verifiedAndroid = true
		}
	}
	if !verifiedAndroid {
		t.Fatalf("expected Android cell verified on Project Horizons (Recomp): %+v", rc.Cells)
	}
	if len(rows[0].Recomps) != 1 || rows[0].Recomps[0].TargetVersion != "3.0.3" {
		t.Fatalf("ACNH linked recomps = %+v", rows[0].Recomps)
	}

	// MK8D has no linked recomp or recomp playtime, so it keeps the exact existing 5 Switch clients untouched.
	mk8Clients := rows[1].Clients()
	if len(mk8Clients) != 5 || mk8Clients[0].Client != "Switch" || mk8Clients[1].Client != "Harbor" {
		t.Fatalf("MK8D clients changed unexpectedly: %+v", mk8Clients)
	}
}
