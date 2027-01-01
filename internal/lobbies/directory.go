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

// fetchPublic never requests private counts, player proofs or staff data.
func fetchPublic(ctx context.Context, slug, base, key string) ([]Room, bool) {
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
	var games map[string][]Room
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&games) != nil || games[slug] == nil {
		return nil, false
	}
	return games[slug], true
}
