package api

import (
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
	"testing"
)

func TestNetworkFriendChanges(t *testing.T) {
	var h liveHub
	devices := []*liveClient{}
	for _, account := range []string{"sender", "sender", "recipient", "other"} {
		devices = append(devices, h.add(store.APIToken{AccountID: account, ID: account}))
	}
	for _, kind := range []string{"friend_requested", "friend_accepted", "friend_removed", "friend_changed"} {
		change := core.Event{Type: kind, AccountID: "recipient", SubjectID: "sender"}
		h.friendChanges([]core.Event{change, change, {Type: "invitation", AccountID: "other"}})
		for _, c := range devices[:3] {
			if len(c.pending) != 1 || <-c.pending != (liveEvent{kind: "friends"}) {
				t.Fatalf("%s incorrect hint for %s", kind, c.account)
			}
		}
		if len(devices[3].pending) != 0 {
			t.Fatal("unrelated device notified")
		}
	}
}
