package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

type lobbyRoomMember struct {
	AccountID string `json:"account_id"`
	Handle    string `json:"handle,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	IsHost    bool   `json:"is_host,omitempty"`
}

type lobbyActivePlayer struct {
	AccountID string `json:"account_id"`
	Handle    string `json:"handle,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Namespace string `json:"namespace"`
	TitleID   string `json:"title_id,omitempty"`
	Title     string `json:"title,omitempty"`
	Client    string `json:"client,omitempty"`
	OS        string `json:"os,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
	Idle      bool   `json:"idle,omitempty"`
	SinceUnix int64  `json:"since_unix,omitempty"`
}

type lobbyRoom struct {
	Private     bool              `json:"private,omitempty"`
	Capacity    int               `json:"capacity"`
	Players     []string          `json:"players"`
	GID         uint32            `json:"gid,omitempty"`
	Host        string            `json:"host,omitempty"`
	Open        *bool             `json:"open,omitempty"`
	Code        string            `json:"code,omitempty"`
	HasPassword bool              `json:"has_password,omitempty"`
	Password    string            `json:"password,omitempty"`
	GameMode    uint32            `json:"game_mode,omitempty"`
	Policy      uint32            `json:"policy,omitempty"`
	Description string            `json:"description,omitempty"`
	Members     []lobbyRoomMember `json:"members,omitempty"`
}

type lobbyGame struct {
	Title     string      `json:"title"`
	Available bool        `json:"available"`
	Rooms     []lobbyRoom `json:"rooms"`
}

func pilotCounts(account string) bool {
	return os.Getenv("COMMUNITY_OPEN_ENROLLMENT") != "1" && account != "" && os.Getenv("COMMUNITY_PILOT_COUNTS") == "1" && strings.TrimSpace(os.Getenv("COMMUNITY_ACCOUNT_IDS")) == account
}

// Only called after Community eligibility is checked. Open enrollment alone
// never enables restricted counts, even when a pilot flag was left in place.
func restrictedCounts(account string) bool {
	return account != "" && (os.Getenv("COMMUNITY_RESTRICTED_COUNTS") == "1" || pilotCounts(account))
}

func readLobbyRooms(ctx context.Context, slug, base, key string, counts, staff bool) ([]lobbyRoom, bool) {
	if key == "" || base == "" {
		return nil, false
	}
	return readDirectoryRooms(ctx, slug, base, key, counts, staff, "")
}
func readDirectoryRooms(ctx context.Context, slug, base, key string, counts, staff bool, challenge string) ([]lobbyRoom, bool) {
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/internal/community/lobbies", nil)
	if e != nil {
		return nil, false
	}
	req.Header.Set("X-Internal-Key", key)
	if staff {
		req.Header.Set("X-Community-Scope", "staff-inspect")
	} else if counts {
		req.Header.Set("X-Community-Scope", "pilot-counts")
		if challenge != "" {
			req.Header.Set("X-Room-Challenge", challenge)
		}
	}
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

func fetchGame(ctx context.Context, slug, base, key string, counts bool, inspect ...bool) ([]lobbyRoom, bool) {
	staff := len(inspect) == 1 && inspect[0]
	rows, ok := readLobbyRooms(ctx, slug, base, key, counts, staff)
	if !ok || staff {
		return rows, ok
	}
	rooms := rows[:0]
	for _, room := range rows {
		if room.Private {
			if !counts || len(room.Players) == 0 || len(room.Players) > room.Capacity {
				continue
			}
			// Rebuild the anonymous record even if an upstream sends identities.
			room = lobbyRoom{Private: true, Capacity: room.Capacity, Players: make([]string, len(room.Players))}
		} else {
			// Allow only public fields even if a feed returns inspection data.
			room = lobbyRoom{Capacity: room.Capacity, Players: room.Players}
		}
		rooms = append(rooms, room)
	}
	return rooms, true
}

func (s *Server) handleLobbies(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, 403, "Community unavailable")
		return
	}
	role := ""
	// Linked plugin grants permit lobby discovery only, even for staff accounts.
	if !strings.HasPrefix(tok.ID, "community-") {
		role = strings.ToLower(strings.TrimSpace(s.Chat.CommunityRole(ctx, tok.AccountID)))
	}
	staff := role == "admin" || role == "developer" || role == "moderator"
	counts := restrictedCounts(tok.AccountID)
	games := []lobbyGame{}
	var urls map[string]string
	if json.Unmarshal([]byte(os.Getenv("COMMUNITY_LOBBY_URLS")), &urls) != nil {
		writeError(w, 503, "game directory unavailable")
		return
	}
	slugs := make([]string, 0, len(urls))
	for slug, base := range urls {
		if slug != "" && base != "" {
			slugs = append(slugs, slug)
		}
	}
	sort.Strings(slugs)
	var wg sync.WaitGroup
	matched := make([]lobbyGame, len(slugs))
	slots := make(chan struct{}, 10)
	var (
		activeWG       sync.WaitGroup
		activeSessions []core.ActiveSession
		activeErr      error
	)
	if staff && s.ActiveSessions != nil {
		activeWG.Add(1)
		go func() {
			defer activeWG.Done()
			activeSessions, activeErr = s.ActiveSessions(ctx)
		}()
	}
	for i, slug := range slugs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			title := lobbyTitles[slug]
			if title == "" {
				title = strings.ReplaceAll(slug, "-", " ")
			}
			rooms, ok := fetchGame(ctx, slug, urls[slug], os.Getenv("NX_INTERNAL_KEY"), counts, staff)
			matched[i] = lobbyGame{title, ok, rooms}
		}()
	}
	if staff {
		activeWG.Wait()
		wg.Wait()
		profiles := make(map[string]lobbyRoomMember)
		avatars := make(map[string]string)
		cachedAvatar := func(id string) string {
			if member, ok := profiles[id]; ok {
				return member.AvatarURL
			}
			if url, ok := avatars[id]; ok {
				return url
			}
			url := s.avatarURL(ctx, id)
			avatars[id] = url
			return url
		}
		profile := func(id string) lobbyRoomMember {
			if member, ok := profiles[id]; ok {
				return member
			}
			member := lobbyRoomMember{AccountID: id}
			if id == "" || strings.HasPrefix(id, "pid:") || s.Identity == nil {
				return member
			}
			if account, err := s.Identity.GetAccount(ctx, id); err == nil {
				member.Handle = account.Handle
				member.AvatarURL = cachedAvatar(id)
			}
			profiles[id] = member
			return member
		}
		for _, game := range matched {
			if game.Title == "" {
				continue
			}
			for i := range game.Rooms {
				room := &game.Rooms[i]
				room.Members = make([]lobbyRoomMember, len(room.Players))
				for j, id := range room.Players {
					member := profile(id)
					member.IsHost = id != "" && id == room.Host
					room.Members[j] = member
				}
			}
			games = append(games, game)
		}
		resp := map[string]any{"games": games, "staff_view": true}
		if s.ActiveSessions != nil {
			if activeErr != nil {
				if s.log != nil {
					s.log.Warn("lobbies: active sessions unavailable", "err", activeErr)
				}
			} else {
				resp["active_players"] = s.buildActivePlayers(ctx, activeSessions, profile, cachedAvatar)
			}
		}
		writeJSON(w, 200, resp)
		return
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
				allowed[id] = statuses[id].CanShowGame()
			}
		}
	}
	wg.Wait()
	for _, game := range matched {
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
	writeJSON(w, 200, map[string]any{"games": games})
}

func (s *Server) buildActivePlayers(
	ctx context.Context,
	sessions []core.ActiveSession,
	profile func(string) lobbyRoomMember,
	cachedAvatar func(string) string,
) []lobbyActivePlayer {
	hasTitled := make(map[string]bool)
	hasAnyTitle := false
	for _, sess := range sessions {
		tid := strings.TrimSpace(sess.TitleID)
		if tid == "" || sess.AccountID == "" {
			continue
		}
		ns := strings.ToLower(strings.TrimSpace(sess.Namespace))
		hasTitled[sess.AccountID+"\x00"+ns] = true
		hasAnyTitle = true
	}

	var catalogue map[string]string
	titleCache := make(map[string]string)
	if hasAnyTitle && s.DB != nil {
		catalogue = pages.TitleCatalogue(ctx, s.DB)
	}

	seen := make(map[string]bool, len(sessions))
	out := make([]lobbyActivePlayer, 0, len(sessions))
	for _, sess := range sessions {
		if sess.AccountID == "" {
			continue
		}
		ns := strings.ToLower(strings.TrimSpace(sess.Namespace))
		tid := strings.TrimSpace(sess.TitleID)
		acctKey := sess.AccountID + "\x00" + ns
		if tid == "" && hasTitled[acctKey] {
			continue
		}
		dedupKey := acctKey + "\x00" + strings.ToUpper(tid)
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true

		handle := sess.Handle
		var avatar string
		if handle == "" {
			member := profile(sess.AccountID)
			handle = member.Handle
			avatar = member.AvatarURL
		} else {
			avatar = cachedAvatar(sess.AccountID)
		}

		title := ""
		if tid != "" {
			cacheKey := ns + ":" + strings.ToUpper(tid)
			if cached, ok := titleCache[cacheKey]; ok {
				title = cached
			} else {
				if name, _ := pages.FriendGame(ctx, catalogue, ns, tid); name != "" {
					title = name
				} else {
					title = tid
				}
				titleCache[cacheKey] = title
			}
		}

		out = append(out, lobbyActivePlayer{
			AccountID: sess.AccountID,
			Handle:    handle,
			AvatarURL: avatar,
			Namespace: ns,
			TitleID:   tid,
			Title:     title,
			Client:    sess.Client,
			OS:        sess.OS,
			NodeID:    sess.NodeID,
			Idle:      sess.Idle,
			SinceUnix: sess.SinceUnix,
		})
	}
	return out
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
