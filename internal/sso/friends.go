package sso

import (
	"context"
	"errors"
	"sync"

	"github.com/openpak/website/internal/core"
)

// FriendBridge is for a trusted server adapter. Subjects must come from the
// authenticated Fluxer session and verified OpenPak SSO links, never handles.
// This trial deliberately forgets consent on restart.
type FriendBridge struct {
	Social   core.Social
	Eligible func(context.Context, string) bool
	mu       sync.RWMutex
	accounts map[string]string
	subjects map[string]string
}

func (b *FriendBridge) bind(subject, id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.accounts == nil {
		b.accounts = map[string]string{}
		b.subjects = map[string]string{}
	}
	b.accounts[subject] = id
	b.subjects[id] = subject
}

func (b *FriendBridge) account(ctx context.Context, subject string) string {
	b.mu.RLock()
	id := b.accounts[subject]
	b.mu.RUnlock()
	if id == "" || !b.Eligible(ctx, id) {
		return ""
	}
	return id
}

var errUnavailable = errors.New("relationship unavailable")

// Apply never treats a second request as consent. Only the recipient's
// explicit accept action can change an incoming request to friends.
func (b *FriendBridge) Apply(ctx context.Context, actor, peer, action string) error {
	a, p := b.account(ctx, actor), b.account(ctx, peer)
	if a == "" || p == "" || a == p {
		return errUnavailable
	}
	state, err := b.Social.Relationship(ctx, a, p)
	if err != nil {
		return errUnavailable
	}
	switch action {
	case "request":
		if state == core.RelPendingOutgoing {
			return nil
		}
		if state == core.RelNone {
			return b.Social.RequestFriend(ctx, a, p)
		}
	case "accept":
		if state == core.RelPendingIncoming {
			return b.Social.AcceptFriend(ctx, a, p)
		}
	case "decline", "cancel":
		if action == "decline" && state == core.RelPendingIncoming || action == "cancel" && state == core.RelPendingOutgoing {
			return b.Social.DeclineFriend(ctx, a, p)
		}
	case "remove":
		if state == core.RelFriends {
			return b.Social.RemoveFriend(ctx, a, p)
		}
	}
	return errUnavailable
}

// Snapshot returns opaque linked peers only. Re-read each pair before
// projection to avoid mixing old pending lists with a later acceptance.
func (b *FriendBridge) Snapshot(ctx context.Context, actor string) (map[string]string, error) {
	a := b.account(ctx, actor)
	if a == "" {
		return nil, errUnavailable
	}
	ids := map[string]bool{}
	for _, list := range []func(context.Context, string) ([]core.Friend, error){b.Social.ListFriends, b.Social.ListIncoming, b.Social.ListOutgoing} {
		rows, err := list(ctx, a)
		if err != nil {
			return nil, errUnavailable
		}
		for _, row := range rows {
			ids[row.AccountID] = true
		}
	}
	result := map[string]string{}
	for p := range ids {
		b.mu.RLock()
		sub := b.subjects[p]
		b.mu.RUnlock()
		if sub == "" || p == a || !b.Eligible(ctx, p) {
			continue
		}
		state, err := b.Social.Relationship(ctx, a, p)
		if err != nil {
			return nil, errUnavailable
		}
		switch state {
		case core.RelFriends:
			result[sub] = "friend"
		case core.RelPendingIncoming:
			result[sub] = "incoming"
		case core.RelPendingOutgoing:
			result[sub] = "outgoing"
		}
	}
	return result, nil
}
