package lobbies

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

// Match immutable Switch IDs, never a translated or user-edited display name.
var switchGames = map[string]string{
	"0100152000022000": "mario-kart-8-deluxe",
	"01009B500007C000": "arms",
	"0100F8F0000A2000": "splatoon-2",
	"01006A800016E000": "super-smash-bros-ultimate",
	"0100C9C00E25C800": "mario-golf-super-rush",
	"0100BDE00862A000": "mario-tennis-aces",
	"01006FE013472000": "mario-party-superstars",
	"010019401051C000": "mario-strikers-battle-league",
	"010047700D540000": "clubhouse-games-51",
	"01006F8002326000": "animal-crossing-new-horizons",
	"0100DCA0064A6000": "luigis-mansion-3",
	"0100A8E016236000": "kirbys-dream-buffet",
	"010028600EBDA000": "super-mario-3d-world-bowsers-fury",
	"01009B90006DC000": "super-mario-maker-2",
	"0100EC9010258000": "streets-of-rage-4",
	"0100D71004694000": "minecraft",
	"010090100E334000": "dont-starve-together",
	"0100AAA00ACBE800": "risk-of-rain",
	"0100D1801A0F4000": "risk-of-rain-returns",
}

// Activity takes only accounts whose game is already visible to this reader.
// A missing public roster is no evidence about private rooms or gameplay.
func Activity(ctx context.Context, visible map[string]core.Presence) map[string]string {
	return activity(ctx, visible, FetchGame)
}

func activity(ctx context.Context, visible map[string]core.Presence, fetch func(context.Context, string, string, string, bool) ([]Room, bool)) map[string]string {
	result := make(map[string]string)
	groups := map[string]map[string]bool{}
	for id, p := range visible {
		if id == "" || p.TitleID == "" {
			continue
		}
		result[id] = "connected"
		slug := switchGames[strings.ToUpper(p.TitleID)]
		if p.Namespace != "switch" || slug == "" {
			continue
		}
		if groups[slug] == nil {
			groups[slug] = map[string]bool{}
		}
		groups[slug][id] = true
	}
	var urls map[string]string
	key := os.Getenv("NX_INTERNAL_KEY")
	if len(groups) == 0 || key == "" || json.Unmarshal([]byte(os.Getenv("COMMUNITY_LOBBY_URLS")), &urls) != nil {
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	for slug, ids := range groups {
		if urls[slug] == "" {
			continue
		}
		wg.Go(func() {
			rooms, ok := fetch(ctx, slug, urls[slug], key, false)
			if !ok {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, room := range rooms {
				if room.Private || room.Capacity < 2 || len(room.Players) > room.Capacity || room.Capacity > 65535 {
					continue
				}
				for _, id := range room.Players {
					if ids[id] {
						result[id] = "lobby"
					}
				}
			}
		})
	}
	wg.Wait()
	return result
}

// FriendActivity applies the same audience filter as the friends page and API.
func FriendActivity(ctx context.Context, ids []string, games map[string]core.Presence, statuses map[string]store.CommunityPresence, statusErr error) map[string]string {
	if statusErr != nil {
		return nil
	}
	visible := map[string]core.Presence{}
	for _, id := range ids {
		if statuses[id].CanShowGame() {
			visible[id] = games[id]
		}
	}
	return Activity(ctx, visible)
}
