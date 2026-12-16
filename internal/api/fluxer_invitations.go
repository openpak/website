package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/sso"
)

// An invitation can disappear when a console fetches it. Never select by row
// number alone, or put the core ID or the inviter's display name into chat.
func inviteKey(owner string, in core.PendingInvitation) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q", []string{owner, in.ID, in.FromAccount, in.TitleID, in.Namespace, in.ExpiresAt.UTC().Format(time.RFC3339Nano)})))
	return fmt.Sprintf("%x", sum[:16])
}

func (s *Server) invitationLabel(ctx context.Context, owner string, in core.PendingInvitation, catalogue map[string]string) string {
	name, _ := pages.FriendGame(ctx, catalogue, in.Namespace, in.TitleID)
	title, network := profileGame(name, in.Namespace)
	if title == "" {
		title = "Game invitation"
	}
	if network != "" {
		title += " · " + network
	}
	peer := in.FromAccount
	if peer != "" && peer != owner && s.Social != nil && s.Identity != nil && s.Chat.CommunityEligible(ctx, peer) && s.Social.CanMessage(ctx, owner, peer) == nil {
		if account, err := s.Identity.GetAccount(ctx, peer); err == nil && account.ID == peer && account.Status == "active" && account.Handle != "" {
			title += " · from @" + rankText(account.Handle, 30)
		}
	}
	return fmt.Sprintf("`%s`\nExpires <t:%d:R>", title, in.ExpiresAt.Unix())
}

func (s *Server) fluxerInvitations(ctx context.Context, owner string, args []string) (sso.AccountMenuReply, bool) {
	type reply = sso.AccountMenuReply
	allowed := func() bool {
		return os.Getenv("FLUXER_GAME_INVITES") == "1" && ctx.Err() == nil && owner != "" && s.Invites != nil && s.Chat != nil && s.Chat.CommunityEligible != nil && s.Chat.CommunityEligible(ctx, owner)
	}
	if !allowed() {
		return reply{}, false
	}
	finish := func(m reply) (reply, bool) {
		if !allowed() {
			return reply{}, false
		}
		m.Section = "invites"
		return m, true
	}
	const size = 5
	page := 1
	switch {
	case len(args) == 0:
	case len(args) == 1:
		n, err := strconv.ParseUint(args[0], 10, 16)
		if err != nil || n < 1 || strconv.FormatUint(n, 10) != args[0] {
			return reply{}, false
		}
		page = int(n)
	case len(args) == 2 && args[0] == "review" && len(args[1]) == 32:
	case len(args) == 3 && args[0] == "decline" && len(args[1]) == 32 && len(args[2]) == 24:
		if !s.invitationReviews.consume(owner, args[1], "decline", args[2]) {
			return finish(reply{Value: "Confirmation expired. Refresh your invitations."})
		}
	default:
		return reply{}, false
	}
	rows, err := s.Invites.ListPending(ctx, owner)
	if err != nil {
		return finish(reply{Value: "Could not load invitations. Check your console or refresh."})
	}
	var pending []core.PendingInvitation
	for _, in := range rows {
		if in.ID != "" && in.ExpiresAt.After(time.Now()) {
			pending = append(pending, in)
		}
	}
	if len(args) > 1 {
		for _, in := range pending {
			if inviteKey(owner, in) != args[1] {
				continue
			}
			if args[0] == "review" {
				label := s.invitationLabel(ctx, owner, in, pages.TitleCatalogue(ctx, s.DB))
				code := s.invitationReviews.issue(owner, args[1], "decline")
				if code == "" {
					return finish(reply{Value: "Could not start confirmation. Refresh your invitations."})
				}
				return finish(reply{Value: "**Decline this game invitation?**\n" + label, DeclineChallenge: code})
			}
			if !allowed() || !in.ExpiresAt.After(time.Now()) {
				return reply{}, false
			}
			declined, err := s.Invites.Decline(ctx, owner, in.ID)
			if err != nil {
				return finish(reply{Value: "Could not confirm the decline. Check your console or refresh."})
			}
			if declined {
				return finish(reply{Value: "Invitation declined."})
			}
			break
		}
		return finish(reply{Value: "This invitation is no longer pending."})
	}
	sort.SliceStable(pending, func(i, j int) bool {
		a, b := pending[i], pending[j]
		if a.ExpiresAt.Equal(b.ExpiresAt) {
			return a.ID < b.ID
		}
		return a.ExpiresAt.Before(b.ExpiresAt)
	})
	pagesCount := max(1, (len(pending)+size-1)/size)
	if page > pagesCount {
		page = pagesCount
	}
	m := reply{Page: page, Pages: pagesCount}
	var text strings.Builder
	fmt.Fprintf(&text, "**Game invitations · %d**\n", len(pending))
	if len(pending) == 0 {
		text.WriteString("No pending invitations.")
	} else {
		text.WriteString("Accept on your console. Choose a number to review a decline.\n")
		catalogue := pages.TitleCatalogue(ctx, s.DB)
		start := (page - 1) * size
		for i := start; i < min(start+size, len(pending)); i++ {
			in := pending[i]
			fmt.Fprintf(&text, "\n%d. %s\n", i-start+1, s.invitationLabel(ctx, owner, in, catalogue))
			m.Invitations = append(m.Invitations, inviteKey(owner, in))
		}
		fmt.Fprintf(&text, "\nPage %d of %d", page, pagesCount)
	}
	m.Value = text.String()
	return finish(m)
}
