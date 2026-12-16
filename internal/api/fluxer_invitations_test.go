package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
)

type inviteInbox struct {
	core.InvitationsView
	rows      []core.PendingInvitation
	writes    []string
	afterRead func()
}

func (i *inviteInbox) ListPending(_ context.Context, id string) ([]core.PendingInvitation, error) {
	if i.afterRead != nil {
		i.afterRead()
	}
	if id != "owner" {
		return nil, nil
	}
	return i.rows, nil
}
func (i *inviteInbox) Decline(_ context.Context, id, key string) (bool, error) {
	i.writes = append(i.writes, id+" "+key)
	return true, nil
}

type inviterIdentity struct{ core.Identity }

func (inviterIdentity) GetAccount(_ context.Context, peer string) (core.Account, error) {
	return core.Account{ID: peer, Status: "active", Handle: "player"}, nil
}

func TestFluxerInvitations(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	ctx := t.Context()
	eligible := true
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return eligible }}
	s.Identity = inviterIdentity{}
	fc.friends = map[string][]string{"owner": {"sender"}}
	inbox := &inviteInbox{}
	s.Invites = inbox
	for i := 6; i >= 0; i-- {
		inbox.rows = append(inbox.rows, core.PendingInvitation{ID: fmt.Sprintf("secret%d", i), FromName: "Private Name", TitleID: "PRIVATE", Namespace: "switch", FromAccount: "sender", ExpiresAt: time.Now().Add(time.Duration(i) * time.Hour)})
	}
	const prefix = "!account invites "
	t.Setenv("FLUXER_GAME_INVITES", "0")
	if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1"); ok {
		t.Fatal("disabled")
	}
	t.Setenv("FLUXER_GAME_INVITES", "1")
	list, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1")
	if !ok || list.Pages != 2 || len(list.Invitations) != 5 || !strings.Contains(list.Value, "<t:") || !strings.Contains(list.Value, "@player") {
		t.Fatal(list)
	}
	for _, private := range []string{"secret", "sender", "Private Name", "PRIVATE", "owner"} {
		if strings.Contains(list.Value, private) {
			t.Fatal(list.Value)
		}
	}
	fc.blocks = append(fc.blocks, [2]string{"sender", "owner"})
	page, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"2")
	if !ok || len(page.Invitations) != 1 || strings.Contains(page.Value, "@player") {
		t.Fatal(page)
	}
	key := list.Invitations[0]
	review := func() string {
		r, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"review "+key)
		if !ok || len(r.DeclineChallenge) != 24 || strings.Contains(r.Value, key) {
			t.Fatal(r)
		}
		return prefix + "decline " + key + " " + r.DeclineChallenge
	}
	first := review()
	if _, ok := s.FluxerAccountMenu(ctx, "other", first); !ok {
		t.Fatal("no expired notice")
	}
	s.FluxerAccount(ctx, "owner", first)
	s.FluxerAccountMenu(ctx, "owner", strings.Replace(first, key, list.Invitations[1], 1))
	s.FluxerAccountMenu(ctx, "owner", first)
	revoked := review()
	inbox.afterRead = func() { eligible = false }
	s.FluxerAccountMenu(ctx, "owner", revoked)
	eligible = true
	inbox.afterRead = nil
	changed := review()
	row := inbox.rows[5]
	inbox.rows[5].ExpiresAt = time.Now().Add(-time.Minute)
	s.FluxerAccountMenu(ctx, "owner", changed)
	if len(inbox.writes) != 0 {
		t.Fatal(inbox.writes)
	}
	inbox.rows[5] = row
	confirm := review()
	inbox.rows[0], inbox.rows[5] = inbox.rows[5], inbox.rows[0]
	result, ok := s.FluxerAccountMenu(ctx, "owner", confirm)
	if !ok || result.Value != "Invitation declined." {
		t.Fatal(result)
	}
	s.FluxerAccountMenu(ctx, "owner", confirm)
	if len(inbox.writes) != 1 || inbox.writes[0] != "owner secret1" {
		t.Fatal(inbox.writes)
	}
}
