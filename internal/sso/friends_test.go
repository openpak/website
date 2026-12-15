package sso

import (
	"context"
	"testing"

	"github.com/openpak/website/internal/core"
)

type trialPair struct {
	core.Social
	state core.Relationship
}

func (p *trialPair) Relationship(_ context.Context, a, _ string) (core.Relationship, error) {
	if a == "receiver" && p.state == core.RelPendingOutgoing {
		return core.RelPendingIncoming, nil
	}
	return p.state, nil
}
func (p *trialPair) RequestFriend(_ context.Context, _, _ string) error {
	p.state = core.RelPendingOutgoing
	return nil
}
func (p *trialPair) AcceptFriend(_ context.Context, _, _ string) error {
	p.state = core.RelFriends
	return nil
}
func (p *trialPair) DeclineFriend(_ context.Context, _, _ string) error {
	p.state = core.RelNone
	return nil
}
func (p *trialPair) RemoveFriend(_ context.Context, _, _ string) error {
	p.state = core.RelNone
	return nil
}
func (p *trialPair) ListFriends(context.Context, string) ([]core.Friend, error) {
	return []core.Friend{{AccountID: "unlinked"}}, nil
}
func (p *trialPair) ListIncoming(_ context.Context, id string) ([]core.Friend, error) {
	if id == "receiver" {
		return []core.Friend{{AccountID: "sender"}}, nil
	}
	return nil, nil
}
func (p *trialPair) ListOutgoing(_ context.Context, id string) ([]core.Friend, error) {
	if id == "sender" {
		return []core.Friend{{AccountID: "receiver"}}, nil
	}
	return nil, nil
}

func TestTrialNetworkRequests(t *testing.T) {
	ctx := context.Background()
	pair := &trialPair{}
	eligible := true
	b := FriendBridge{Social: pair, Eligible: func(context.Context, string) bool { return eligible }}
	b.bind("one", "sender")
	if b.Apply(ctx, "one", "two", "request") == nil {
		t.Fatal("unlinked peer")
	}
	b.bind("two", "receiver")
	check := func(actor, peer, want string) {
		t.Helper()
		got, err := b.Snapshot(ctx, actor)
		if err != nil || got[peer] != want || len(got) > 1 {
			t.Fatalf("wanted %s, got %v %v", want, got, err)
		}
	}
	for _, action := range []string{"cancel", "decline", "accept"} {
		if err := b.Apply(ctx, "one", "two", "request"); err != nil {
			t.Fatal(err)
		}
		check("one", "two", "outgoing")
		check("two", "one", "incoming")
		if b.Apply(ctx, "one", "two", "accept") == nil || b.Apply(ctx, "two", "one", "request") == nil {
			t.Fatal("implicit acceptance")
		}
		actor, peer := "two", "one"
		if action == "cancel" {
			actor, peer = peer, actor
		}
		if err := b.Apply(ctx, actor, peer, action); err != nil {
			t.Fatal(err)
		}
		if action == "accept" {
			check("one", "two", "friend")
			check("two", "one", "friend")
			if b.Apply(ctx, "one", "two", "cancel") == nil {
				t.Fatal("stale cancellation")
			}
			if err := b.Apply(ctx, "two", "one", "remove"); err != nil {
				t.Fatal(err)
			}
		}
		check("one", "two", "")
		check("two", "one", "")
	}
	pair.state = core.RelBlockedByOther
	check("one", "two", "")
	if b.Apply(ctx, "one", "two", "request") == nil {
		t.Fatal("blocked")
	}
	eligible = false
	if _, err := b.Snapshot(ctx, "one"); err == nil {
		t.Fatal("lost access")
	}
}
