package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/store"
)

type lobbyRoom struct {
	Capacity int      `json:"capacity"`
	Players  []string `json:"players"`
}
type lobbyGame struct {
	Title     string      `json:"title"`
	Available bool        `json:"available"`
	Rooms     []lobbyRoom `json:"rooms"`
}

func fetchGame(ctx context.Context, slug, base, key string) ([]lobbyRoom, bool) {
	if key == "" || base == "" {
		return nil, false
	}
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/internal/community/lobbies", nil)
	if e != nil {
		return nil, false
	}
	req.Header.Set("X-Internal-Key", key)
	client := http.Client{Timeout: 2500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, false
	}
	defer res.Body.Close()
	var games map[string][]lobbyRoom
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&games) != nil || games[slug] == nil {
		return nil, false
	}
	return games[slug], true
}

func (s *Server) handleLobbies(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, 403, "Community unavailable")
		return
	}
	games := []lobbyGame{}
	var urls map[string]string
	if json.Unmarshal([]byte(os.Getenv("COMMUNITY_LOBBY_URLS")), &urls) != nil {
		writeError(w, 503, "game directory unavailable")
		return
	}
	titles := map[string]string{"mario-kart-8-deluxe": "Mario Kart 8 Deluxe", "arms": "ARMS", "splatoon-2": "Splatoon 2"}
	var wg sync.WaitGroup
	matched := make([]lobbyGame, 3)
	for i, slug := range []string{"mario-kart-8-deluxe", "splatoon-2", "arms"} {
		if urls[slug] == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			rooms, ok := fetchGame(ctx, slug, urls[slug], os.Getenv("NX_INTERNAL_KEY"))
			matched[i] = lobbyGame{titles[slug], ok, rooms}
		}()
	}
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
				allowed[id] = statuses[id] != "invisible"
			}
		}
	}
	wg.Wait()
	for _, game := range matched {
		if game.Title == "" {
			continue
		}
		for _, room := range game.Rooms {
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
	writeJSON(w, 200, map[string]any{"games": games})
}
