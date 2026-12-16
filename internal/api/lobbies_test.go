package api

import (
	"github.com/openpak/website/internal/core"
	"testing"
)

func TestPlayingTitles(t *testing.T) {
	got := playingTitles([]core.TitlePlayers{
		{TitleID: "abc", Namespace: "switch", Players: 2}, {TitleID: "ABC", Namespace: "switch", Players: 3}, {TitleID: "abc", Namespace: "wiiu", Players: 1}, {TitleID: "secret", Players: 3}}, map[string]string{"ABC": "Example"})
	if len(got) != 2 || got[0].Players != 5 || got[1].Console != "Wii U" {
		t.Fatal(got)
	}
}
