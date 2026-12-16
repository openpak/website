package lobbies

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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
	return FetchFriends(ctx, slug, base, key, counts, nil)
}

// FetchFriends only matches request-specific proofs against the caller's
// sharing friends. Never pass through unrecognized values from a private room.
func FetchFriends(ctx context.Context, slug, base, key string, counts bool, allowed map[string]bool) ([]Room, bool) {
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
	matches := map[string]string{}
	if counts && len(allowed) > 0 {
		challenge := make([]byte, 32)
		rand.Read(challenge)
		req.Header.Set("X-Room-Challenge", hex.EncodeToString(challenge))
		for id, ok := range allowed {
			if !ok || id == "" {
				continue
			}
			mac := hmac.New(sha256.New, []byte(key))
			mac.Write([]byte("room-friend-v1"))
			mac.Write(challenge)
			mac.Write([]byte(id))
			matches[hex.EncodeToString(mac.Sum(nil))] = id
		}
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
			slots := make([]string, len(room.Players))
			for i, proof := range room.Players {
				slots[i] = matches[proof]
			}
			room = Room{Private: true, Capacity: room.Capacity, Players: slots}
		}
		rooms = append(rooms, room)
	}
	return rooms, true
}
