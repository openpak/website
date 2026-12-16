package api

import (
	"strconv"
	"strings"

	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

type historyKey struct{ network, title string }

// Match every regional ID within the console network. A collision, even
// between a served and an unserved title, must not route to the wrong game.
func historyGames(titles []store.Request) map[historyKey]string {
	networks := map[string]string{
		"Switch": "switch", "Wii U": "wiiu", "3DS": "3ds", "Wii": "wfc", "DS": "wfc",
		"Xbox": "xbox", "Xbox 360": "x360",
		"PS3": "np", "PS4": "np", "PS5": "np",
		"PlayStation 3": "np", "PlayStation 4": "np", "PlayStation 5": "np",
	}
	games := make(map[historyKey]string)
	for _, t := range titles {
		ns := networks[t.Console]
		if ns == "" || t.ID < 1 || t.Kind != "title" {
			continue
		}
		id := strconv.FormatInt(t.ID, 10)
		served := pages.VerseURL(t) != ""
		for _, raw := range append([]string{t.TitleID}, t.TitleIDs...) {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			key := historyKey{ns, strings.ToUpper(raw)}
			if old, ok := games[key]; !served || (ok && old != id) {
				games[key] = ""
			} else {
				games[key] = id
			}
		}
	}
	return games
}
