package lobbies

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type Room struct {
	Private  bool     `json:"private,omitempty"`
	Capacity int      `json:"capacity"`
	Players  []string `json:"players"`
}

func FetchGame(ctx context.Context, slug, base, key string, counts bool) ([]Room, bool) {
	if key == "" || base == "" {
		return nil, false
	}
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/internal/community/lobbies", nil)
	if e != nil {
		return nil, false
	}
	req.Header.Set("X-Internal-Key", key)
	if counts {
		req.Header.Set("X-Community-Scope", "pilot-counts")
	}
	client := http.Client{Timeout: 2500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, false
	}
	defer res.Body.Close()
	var games map[string][]Room
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&games) != nil || games[slug] == nil {
		return nil, false
	}
	rooms := games[slug][:0]
	for _, room := range games[slug] {
		if room.Private {
			if !counts || len(room.Players) == 0 || len(room.Players) > room.Capacity {
				continue
			}
			// Rebuild the anonymous record even if an upstream sends identities.
			room = Room{Private: true, Capacity: room.Capacity, Players: make([]string, len(room.Players))}
		}
		rooms = append(rooms, room)
	}
	return rooms, true
}
