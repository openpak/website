package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

// Deliberately separate from the staff and linked player responses. Never
// request restricted counts or forward room data to the publisher.
type boardGame struct {
	Title                    string
	Rooms, Players, Capacity int
}
type lobbyBoard struct {
	Total, Responding int
	Games             []boardGame
}

func handleLobbyBoard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !internalAuthorized(w, r) {
		return
	}
	var urls map[string]string
	key := os.Getenv("NX_INTERNAL_KEY")
	if key == "" || json.Unmarshal([]byte(os.Getenv("COMMUNITY_LOBBY_URLS")), &urls) != nil || len(urls) == 0 {
		writeError(w, 503, "game directory unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 11*time.Second)
	defer cancel()
	board := lobbyBoard{Total: len(urls), Games: []boardGame{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 10)
	for slug, base := range urls {
		title := lobbyTitles[slug]
		if title == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			rows, ok := readLobbyRooms(ctx, slug, base, key, false, false)
			if !ok {
				return
			}
			game := boardGame{Title: title}
			for _, room := range rows {
				if room.Private || room.HasPassword || room.Password != "" || room.Code != "" || room.Policy != 0 || (room.Open != nil && !*room.Open) || len(room.Players) == 0 {
					continue
				}
				if len(room.Players) > room.Capacity || room.Capacity > 65535 {
					return
				}
				game.Rooms++
				game.Players += len(room.Players)
				game.Capacity += room.Capacity
			}
			mu.Lock()
			defer mu.Unlock()
			board.Responding++
			if game.Rooms > 0 {
				board.Games = append(board.Games, game)
			}
		}()
	}
	wg.Wait()
	sort.Slice(board.Games, func(i, j int) bool { return board.Games[i].Title < board.Games[j].Title })
	writeJSON(w, 200, board)
}
