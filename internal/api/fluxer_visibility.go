package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/sso"
)

const visibilityHelp = "Send `!visibility nobody`, `!visibility friends` or `!visibility community`. Your online status stays the same."

func (s *Server) FluxerVisibility(ctx context.Context, id, action string) (string, bool) {
	return s.fluxerVisibility(ctx, id, action, nil)
}

// Preview and apply are private reaction operations. They cannot be invoked
// by the standalone DM parser. Challenges never appear in the rendered menu.
func (s *Server) FluxerVisibilityMenu(ctx context.Context, id, action string) (sso.VisibilityReply, bool) {
	var reply sso.VisibilityReply
	value, ok := s.fluxerVisibility(ctx, id, action, &reply)
	reply.Value = value
	return reply, ok
}
func (s *Server) fluxerVisibility(ctx context.Context, id, action string, menu *sso.VisibilityReply) (string, bool) {
	if id == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, id) {
		return "", false
	}
	states, err := s.DB.CommunityStatuses(ctx, []string{id})
	if err != nil {
		return "Game visibility unavailable.", true
	}
	current := states[id].Audience
	if current == "" {
		current = "friends"
	}
	rank := map[string]int{"nobody": 1, "friends": 2, "community": 3}
	if rank[current] == 0 {
		return "Game visibility unavailable.", true
	}
	args := strings.Fields(action)
	if menu != nil {
		menu.Card = states[id].FluxerCard
		if len(args) >= 3 && (args[0] == "card-review" || args[0] == "card-save") {
			target := args[2]
			enable := target == "on"
			if args[1] != current || current == "nobody" || (!enable && target != "off") || menu.Card == enable {
				return "Game sharing changed. Open the menu again.", true
			}
			if args[0] == "card-review" && len(args) == 3 {
				code := s.visibility.issue(id, current, "card-"+target)
				if code == "" {
					return "Try again shortly.", true
				}
				menu.Audience, menu.Target, menu.Challenge = current, target, code
				return "Review Fluxer game card", true
			}
			if args[0] != "card-save" || len(args) != 4 || !s.visibility.consume(id, current, "card-"+target, args[3]) {
				return "Confirmation expired. Open Game sharing again.", true
			}
			if ok, err := s.DB.ChangeFluxerCard(ctx, id, current, enable); err != nil || !ok {
				return "Check Game sharing again.", true
			}
			menu.Audience, menu.Saved, menu.Card = current, true, enable
			return "Saved", true
		}
	}
	if menu != nil && len(args) >= 3 && (args[0] == "preview" || args[0] == "apply") {
		from, next := args[1], args[2]
		if rank[from] == 0 || rank[next] == 0 || next == from {
			return "", false
		}
		if args[0] == "preview" && len(args) == 3 {
			if current != from {
				return "Game sharing changed. Open the menu again.", true
			}
			code := s.visibility.issue(id, current, next)
			if code == "" {
				return "Could not prepare the change. Try again shortly.", true
			}
			menu.Audience, menu.Target, menu.Challenge = current, next, code
			return "Review game sharing", true
		}
		if args[0] != "apply" || len(args) != 4 {
			return "", false
		}
		if !s.visibility.consume(id, current, next, args[3]) || current != from {
			return "Confirmation expired or preference changed. Open Game sharing again.", true
		}
		if ok, err := s.DB.ChangeGameAudience(ctx, id, current, next); err != nil || !ok {
			return "Could not verify the change. Check Game sharing.", true
		}
		menu.Audience, menu.Saved = next, true
		if next == "nobody" {
			menu.Card = false
		}
		return "Saved", true
	}
	if len(args) == 0 || args[0] != "!visibility" {
		return "", false
	}
	show := func(a string) string {
		text := "**OpenPak game sharing** · `" + a + "`\n"
		switch a {
		case "nobody":
			text += "Your live title and Fluxer game section are hidden."
		case "friends":
			text += "Eligible friends can see your current game."
		case "community":
			text += "Eligible Community members can see your current game in the OpenPak roster."
		}
		return text + "\nFluxer game details remain friends-only when shared. App play history is separate.\n" + visibilityHelp
	}
	if len(args) == 1 {
		if menu != nil {
			menu.Audience = current
		}
		return show(current), true
	}
	next := args[1]
	if rank[next] == 0 || len(args) != 2 && len(args) != 4 {
		return visibilityHelp, true
	}
	if len(args) == 4 {
		if args[2] != "confirm" || !s.visibility.consume(id, current, next, args[3]) {
			return "Confirmation expired or preference changed. Check `!visibility`.", true
		}
	} else {
		s.visibility.clear(id)
		if current == next {
			return show(current), true
		}
		if rank[next] > rank[current] {
			audience := "eligible OpenPak friends"
			if next == "community" {
				audience = "eligible Community members, including non-friends in the OpenPak roster"
			}
			code := s.visibility.issue(id, current, next)
			if code == "" {
				return "Could not create confirmation. Try again shortly.", true
			}
			return fmt.Sprintf("Share your current game with %s? Eligible friends may also see recent games on Fluxer.\nSend `!visibility %s confirm %s` within five minutes to apply this change.", audience, next, code), true
		}
	}
	if ok, err := s.DB.ChangeGameAudience(ctx, id, current, next); err != nil || !ok {
		return "Could not verify the change. Check `!visibility`.", true
	}
	return "Saved · " + show(next), true
}

type visibilityPrompt struct {
	from, to, code string
	expires        time.Time
}
type visibilityPrompts struct {
	sync.Mutex
	items map[string]visibilityPrompt
}

func (v *visibilityPrompts) clear(id string) {
	v.Lock()
	defer v.Unlock()
	delete(v.items, id)
}
func (v *visibilityPrompts) issue(id, from, to string) string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	code := hex.EncodeToString(raw[:])
	v.Lock()
	defer v.Unlock()
	if v.items == nil {
		v.items = map[string]visibilityPrompt{}
	}
	now := time.Now()
	for k, p := range v.items {
		if !p.expires.After(now) {
			delete(v.items, k)
		}
	}
	if len(v.items) >= 2048 {
		return ""
	}
	v.items[id] = visibilityPrompt{from, to, code, now.Add(5 * time.Minute)}
	return code
}
func (v *visibilityPrompts) consume(id, from, to, code string) bool {
	v.Lock()
	defer v.Unlock()
	p, ok := v.items[id]
	if !ok || p.code != code {
		return false
	}
	delete(v.items, id)
	return p.from == from && p.to == to && time.Now().Before(p.expires)
}
