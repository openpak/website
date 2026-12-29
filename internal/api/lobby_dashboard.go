package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
)

// Only the game service snapshot is shared. Recompute relationships,
// presence and eligibility on every read. Never request inspection data.
type dashboardCache struct {
	sync.Mutex
	snapshot *roomSnapshot
}
type roomSnapshot struct {
	checked   time.Time
	challenge []byte
	counts    bool
	games     []lobbyGame
}
type dashboardRoom struct {
	Title    string   `json:"title"`
	Private  bool     `json:"private"`
	Players  int      `json:"players"`
	Capacity int      `json:"capacity"`
	Friends  []string `json:"friends"`
}

func (s *Server) roomSnapshot(ctx context.Context, key string, counts bool) (*roomSnapshot, error) {
	cache := &s.lobbyCache
	cache.Lock()
	defer cache.Unlock()
	if v := cache.snapshot; v != nil && v.counts == counts && time.Since(v.checked) < 10*time.Second {
		return v, nil
	}
	var urls map[string]string
	if key == "" || json.Unmarshal([]byte(os.Getenv("COMMUNITY_LOBBY_URLS")), &urls) != nil || len(urls) == 0 {
		return nil, errors.New("directory unavailable")
	}
	snap := &roomSnapshot{challenge: make([]byte, 32), counts: counts}
	if _, err := rand.Read(snap.challenge); err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 10)
	var mu sync.Mutex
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
			rooms, ok := readDirectoryRooms(ctx, slug, base, key, counts, false, hex.EncodeToString(snap.challenge))
			mu.Lock()
			defer mu.Unlock()
			snap.games = append(snap.games, lobbyGame{Title: title, Available: ok, Rooms: rooms})
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Slice(snap.games, func(i, j int) bool { return snap.games[i].Title < snap.games[j].Title })
	snap.checked = time.Now().UTC()
	cache.snapshot = snap
	return snap, nil
}

func roomProof(key string, challenge []byte, id string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("room-friend-v1"))
	mac.Write(challenge)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

// LobbyDashboard is served exclusively over the authenticated Community bridge.
// Friend subjects are resolved to visible names before leaving the API server.
func (s *Server) LobbyDashboard(ctx context.Context, actor string, subject func(string) string) (any, error) {
	key := os.Getenv("NX_INTERNAL_KEY")
	snap, err := s.roomSnapshot(ctx, key, restrictedCounts(actor))
	if err != nil {
		return nil, err
	}
	var online *int
	if sessions, ok := s.activeConsoleSessions(ctx); ok {
		n := len(sessions)
		online = &n
	}
	public, private := map[string]string{}, map[string]string{}
	if list, e := s.Social.ListFriends(ctx, actor); e == nil {
		ids := make([]string, 0, len(list))
		for _, f := range list {
			if f.AccountID != "" && f.AccountID != actor {
				ids = append(ids, f.AccountID)
			}
		}
		if statuses, e := s.DB.CommunityStatuses(ctx, ids); e == nil {
			for _, id := range ids {
				if !statuses[id].CanShowGame() {
					continue
				}
				public[id] = id
				if snap.counts {
					private[roomProof(key, snap.challenge, id)] = id
				}
			}
		}
	}
	resolved := map[string]string{}
	rooms := []dashboardRoom{}
	responding := 0
	for _, game := range snap.games {
		if !game.Available {
			continue
		}
		responding++
		for _, r := range game.Rooms {
			n := len(r.Players)
			if n == 0 || n > r.Capacity {
				continue
			}
			restricted := r.Private || r.HasPassword || r.Password != "" || r.Code != "" || r.Policy != 0 || (r.Open != nil && !*r.Open)
			lookup := public
			if restricted {
				if !snap.counts {
					continue
				}
				lookup = private
			}
			out := dashboardRoom{game.Title, restricted, n, r.Capacity, []string{}}
			for _, slot := range r.Players {
				id := lookup[slot]
				if id == "" {
					continue
				}
				if _, ok := resolved[id]; !ok {
					resolved[id] = ""
					if rel, e := s.Social.Relationship(ctx, actor, id); e == nil && rel == core.RelFriends {
						resolved[id] = subject(id)
					}
				}
				if sub := resolved[id]; sub != "" {
					out.Friends = append(out.Friends, sub)
				}
			}
			rooms = append(rooms, out)
		}
	}
	return map[string]any{"online": online, "rooms": rooms, "responding": responding, "total": len(snap.games), "checked": snap.checked}, ctx.Err()
}
