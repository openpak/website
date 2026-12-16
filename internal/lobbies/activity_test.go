package lobbies

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

func TestActivityRequiresMatchingPublicMembership(t *testing.T) {
	t.Setenv("NX_INTERNAL_KEY", "key")
	t.Setenv("COMMUNITY_LOBBY_URLS", `{"mario-kart-8-deluxe":"directory"}`)
	var calls atomic.Int32
	fetch := func(ctx context.Context, slug, base, key string, counts bool) ([]Room, bool) {
		calls.Add(1)
		if _, ok := ctx.Deadline(); !ok || counts || key != "key" || slug != "mario-kart-8-deluxe" || base != "directory" {
			t.Error("unexpected directory request")
		}
		return []Room{
			{Capacity: 12, Players: []string{"joined", "wrong", ""}},
			{Private: true, Capacity: 2, Players: []string{"private"}},
			{Capacity: 2, Players: []string{"bad", "other", "third"}},
		}, true
	}
	games := map[string]core.Presence{"idle": {}}
	for _, id := range []string{"joined", "menu", "private", "bad"} {
		games[id] = core.Presence{Namespace: "switch", TitleID: "0100152000022000"}
	}
	games["wrong"] = core.Presence{Namespace: "switch", TitleID: "01009b500007c000"}
	got := activity(t.Context(), games, fetch)
	want := map[string]string{"joined": "lobby", "menu": "connected", "private": "connected", "bad": "connected", "wrong": "connected"}
	if !reflect.DeepEqual(got, want) || calls.Load() != 1 {
		t.Fatal(got, calls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	t.Setenv("COMMUNITY_LOBBY_URLS", `{"mario-kart-8-deluxe":"http://localhost"}`)
	statuses := map[string]store.CommunityPresence{"private": {Audience: "nobody"}}
	got = FriendActivity(ctx, []string{"private", "joined"}, games, statuses, nil)
	if !reflect.DeepEqual(got, map[string]string{"joined": "connected"}) {
		t.Fatal(got)
	}
}
