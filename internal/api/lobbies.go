package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/lobbies"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

type lobbyGame struct {
	Title     string         `json:"title"`
	Available bool           `json:"available"`
	Rooms     []lobbies.Room `json:"rooms"`
}

func pilotCounts(account string) bool {
	return os.Getenv("COMMUNITY_OPEN_ENROLLMENT") != "1" && account != "" && os.Getenv("COMMUNITY_PILOT_COUNTS") == "1" && strings.TrimSpace(os.Getenv("COMMUNITY_ACCOUNT_IDS")) == account
}

// Only called after Community eligibility is checked. Open enrollment alone
// never enables restricted counts, even when a pilot flag was left in place.
func restrictedCounts(account string) bool {
	return account != "" && (os.Getenv("COMMUNITY_RESTRICTED_COUNTS") == "1" || pilotCounts(account))
}

func (s *Server) handleLobbies(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	s.writeLobbies(w, r, tok, false)
}
func (s *Server) writeLobbies(w http.ResponseWriter, r *http.Request, tok store.APIToken, matchFriends bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, 403, "Community unavailable")
		return
	}
	counts := restrictedCounts(tok.AccountID)
	games := []lobbyGame{}
	friends, e := s.Social.ListFriends(ctx, tok.AccountID)
	allowed := map[string]bool{}
	if e == nil {
		ids := make([]string, 0, len(friends))
		for _, f := range friends {
			ids = append(ids, f.AccountID)
		}
		statuses, e := s.DB.CommunityStatuses(ctx, ids)
		if e == nil {
			for _, id := range ids {
				allowed[id] = statuses[id].CanShowGame()
			}
		}
	}
	var visible map[string]bool
	if matchFriends {
		visible = allowed
	}
	batch := startFriendBatch(ctx, counts, visible)
	if batch == nil {
		batch = &lobbyBatch{}
	}
	batch.wg.Wait()
	for _, game := range batch.games {
		if game.Title == "" {
			continue
		}
		for _, room := range game.Rooms {
			if room.Private {
				continue
			}
			for j, id := range room.Players {
				// Keep anonymous slots for all other players. No console identifiers or names.
				if id == tok.AccountID {
					room.Players[j] = "self"
				} else if !allowed[id] {
					room.Players[j] = ""
				}
			}
		}
		games = append(games, game)
	}
	out := map[string]any{"games": games}
	if s.Invites != nil {
		if counts, networks, total, err := s.Invites.PlayerCounts(ctx); err == nil {
			out["networks"] = networks
			out["online"] = total
			if names := pages.TitleCatalogue(ctx, s.DB); names != nil {
				out["playing"] = playingTitles(counts, names)
			}
		}
	}
	writeJSON(w, 200, out)
}

var lobbyTitles = map[string]string{
	"rivals-of-aether": "Rivals of Aether", "astroneer": "ASTRONEER", "speedrunners": "SpeedRunners", "gang-beasts": "Gang Beasts", "tmnt-shredders-revenge": "TMNT: Shredder’s Revenge", "pac-man-99": "PAC-MAN 99", "tetris-99": "Tetris 99", "lethal-league-blaze": "Lethal League Blaze", "nidhogg-2": "Nidhogg 2",
	"animal-crossing-new-horizons":      "Animal Crossing: New Horizons",
	"arms":                              "ARMS",
	"castle-crashers-remastered":        "Castle Crashers Remastered",
	"clubhouse-games-51":                "Clubhouse Games: 51 Worldwide Classics",
	"dont-starve-together":              "Don't Starve Together",
	"duck-game":                         "Duck Game",
	"full-metal-furies":                 "Full Metal Furies",
	"heroes-of-hammerwatch":             "Heroes of Hammerwatch",
	"kirbys-dream-buffet":               "Kirby's Dream Buffet",
	"luigis-mansion-3":                  "Luigi's Mansion 3",
	"mario-golf-super-rush":             "Mario Golf: Super Rush",
	"mario-kart-8-deluxe":               "Mario Kart 8 Deluxe",
	"mario-party-superstars":            "Mario Party Superstars",
	"mario-strikers-battle-league":      "Mario Strikers: Battle League",
	"mario-tennis-aces":                 "Mario Tennis Aces",
	"minecraft":                         "Minecraft: Nintendo Switch Edition",
	"monopoly":                          "Monopoly for Nintendo Switch",
	"nobody-saves-the-world":            "Nobody Saves the World",
	"pico-park":                         "Pico Park",
	"risk-of-rain":                      "Risk of Rain",
	"risk-of-rain-2":                    "Risk of Rain 2",
	"risk-of-rain-returns":              "Risk of Rain Returns",
	"splatoon-2":                        "Splatoon 2",
	"streets-of-rage-4":                 "Streets of Rage 4",
	"super-mario-3d-world-bowsers-fury": "Super Mario 3D World + Bowser's Fury",
	"super-mario-bros-35":               "Super Mario Bros. 35",
	"super-mario-maker-2":               "Super Mario Maker 2",
	"super-mario-odyssey":               "Super Mario Odyssey",
	"super-smash-bros-ultimate":         "Super Smash Bros. Ultimate",
}

type lobbyBatch struct {
	wg    sync.WaitGroup
	games []lobbyGame
}

func startLobbyBatch(ctx context.Context, counts bool) *lobbyBatch {
	return startFriendBatch(ctx, counts, nil)
}
func startFriendBatch(ctx context.Context, counts bool, visible map[string]bool) *lobbyBatch {
	var urls map[string]string
	if json.Unmarshal([]byte(os.Getenv("COMMUNITY_LOBBY_URLS")), &urls) != nil {
		return nil
	}
	slugs := make([]string, 0, len(urls))
	for slug, base := range urls {
		if slug != "" && base != "" {
			slugs = append(slugs, slug)
		}
	}
	sort.Strings(slugs)
	batch := &lobbyBatch{games: make([]lobbyGame, len(slugs))}

	slots := make(chan struct{}, 10)
	for i, slug := range slugs {
		batch.wg.Add(1)
		go func() {
			defer batch.wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			title := lobbyTitles[slug]
			if title == "" {
				title = strings.ReplaceAll(slug, "-", " ")
			}
			rooms, ok := lobbies.FetchFriends(ctx, slug, urls[slug], os.Getenv("NX_INTERNAL_KEY"), counts, visible)
			batch.games[i] = lobbyGame{title, ok, rooms}
		}()
	}
	return batch
}

// Pakka only needs aggregate counts. Never request private records or
// serialize the room lists, even on deployments with pilot counts enabled.
func (s *Server) handleLobbyBoard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !internalAuthorized(w, r) {
		return
	}
	batch := startLobbyBatch(r.Context(), false)
	if batch == nil || len(batch.games) == 0 {
		writeError(w, 503, "game directory unavailable")
		return
	}
	batch.wg.Wait()
	type row struct {
		Title                    string
		Rooms, Players, Capacity int
	}
	result := struct {
		Total, Responding int
		Games             []row
	}{Total: len(batch.games), Games: []row{}}
	for _, game := range batch.games {
		if !game.Available {
			continue
		}
		result.Responding++
		entry := row{Title: game.Title}
		for _, room := range game.Rooms {
			n := len(room.Players)
			if room.Private || n == 0 || n > room.Capacity || room.Capacity > 65535 {
				continue
			}
			entry.Rooms++
			entry.Players += n
			entry.Capacity += room.Capacity
		}
		if entry.Rooms > 0 {
			result.Games = append(result.Games, entry)
		}
	}
	writeJSON(w, 200, result)
}

// Network totals include people outside rooms. Never add room occupancy to them.
type playingTitle struct {
	Network string `json:"network"`
	Title   string `json:"title"`
	Console string `json:"console"`
	Players int    `json:"players"`
}

func playingTitles(counts []core.TitlePlayers, names map[string]string) []playingTitle {
	out := []playingTitle{}
	indexes := map[[2]string]int{}
	for _, c := range counts {
		name := pages.CatalogueTitleName(names, c.TitleID)
		if name == "" || c.Players <= 0 {
			continue
		}
		system := map[string]string{"switch": "Switch", "wiiu": "Wii U", "3ds": "3DS", "wii": "Wii", "ds": "DS", "ps3": "PS3", "ps4": "PS4", "ps5": "PS5", "xbox": "Xbox", "xbox360": "Xbox 360"}[c.Namespace]
		k := [2]string{name, c.Namespace}
		if i, ok := indexes[k]; ok {
			out[i].Players += c.Players
			continue
		}
		indexes[k] = len(out)
		out = append(out, playingTitle{c.Namespace, name, system, c.Players})
	}
	return out
}
