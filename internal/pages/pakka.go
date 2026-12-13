package pages

import (
	"context"
	"strings"
	"time"

	"github.com/openpak/website/internal/pakkachat"
)

// PakkaMinAge is the minimum account age for using Pakka.
const PakkaMinAge = 18

// PakkaEligible says whether accountID may use Pakka: an active account whose
// recorded birthday makes it an adult and that no parent supervises. A missing or unreadable birthday, a
// failed lookup, and anything else uncertain all answer no. There is no
// parental override.
func (s *Server) PakkaEligible(ctx context.Context, accountID string) bool {
	if s.Identity == nil || accountID == "" {
		return false
	}
	acct, err := s.Identity.GetAccount(ctx, accountID)
	if err != nil || acct.Status != "active" {
		return false
	}
	if !AdultBirthday(acct.Birthday, time.Now()) {
		return false
	}
	// Supervised accounts never get Pakka, with no parental override; a core that cannot
	// answer counts as supervised.
	return !s.Supervision.SupervisedOrUnknown(ctx, accountID)
}

// AdultBirthday reports whether a YYYY-MM-DD birthday is 18 or more years before now.
func AdultBirthday(birthday string, now time.Time) bool {
	b, err := time.Parse("2006-01-02", strings.TrimSpace(birthday))
	if err != nil || b.After(now) {
		return false
	}
	return !b.AddDate(PakkaMinAge, 0, 0).After(now)
}

type pakkaTools struct{ s *Server }

// PakkaTools is the data Pakka may read for a signed-in person.
func (s *Server) PakkaTools() pakkachat.Tools { return pakkaTools{s} }

func (t pakkaTools) Eligible(ctx context.Context, p pakkachat.Principal) bool {
	return t.s.PakkaEligible(ctx, p.AccountID)
}

// Consoles names the platforms linked to the account; no identifiers.
func (t pakkaTools) Consoles(ctx context.Context, p pakkachat.Principal) (any, error) {
	names := []string{}
	for _, l := range []struct{ ns, name string }{{"switch", "Switch"}, {"wiiu", "Wii U"}, {"3ds", "3DS"}, {"wfc", "Wii / DS"}} {
		if _, err := t.s.Links.ActiveLinkByAccount(ctx, l.ns, p.AccountID); err == nil {
			names = append(names, l.name)
		}
	}
	return map[string]any{"linked_consoles": names, "count": len(names)}, nil
}

// Friends is a count only: no names, no codes.
func (t pakkaTools) Friends(ctx context.Context, p pakkachat.Principal) (any, error) {
	fs, err := t.s.Social.ListFriends(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"friends": len(fs)}, nil
}

// Rewards is the balance and mission progress of the session's own account.
func (t pakkaTools) Rewards(ctx context.Context, p pakkachat.Principal) (any, error) {
	if t.s.Rewards == nil {
		return map[string]any{"available": false}, nil
	}
	me, err := t.s.Rewards.Me(ctx, p.CoreSessionID)
	if err != nil {
		return nil, err
	}
	type row struct {
		Title    string `json:"title"`
		Progress int64  `json:"progress"`
		Target   int64  `json:"target"`
		Claimed  bool   `json:"claimed"`
		Claim    bool   `json:"ready_to_claim"`
	}
	rows := []row{}
	if ms, err := t.s.Rewards.Missions(ctx, p.CoreSessionID); err == nil {
		for _, m := range ms {
			if len(rows) == 12 {
				break
			}
			rows = append(rows, row{m.Title, m.Progress, m.Target, m.Claimed, m.Claimable && !m.Claimed && !m.Locked})
		}
	}
	return map[string]any{"balance": me.Account.Balance, "lifetime_earned": me.Account.LifetimeEarned,
		"frozen": me.Account.Frozen, "paused": me.Account.Paused, "missions": rows}, nil
}

// Status is what the public status page says about OpenPak's own services.
func (t pakkaTools) Status(ctx context.Context) (any, error) {
	up := func(err error) string {
		if err == nil {
			return "up"
		}
		return "down"
	}
	out := map[string]any{"accounts": up(t.s.Core.Healthy(ctx)), "database": up(t.s.DB.Ping(ctx))}
	if t.s.Media != nil {
		out["storage"] = up(t.s.Media.Healthy(ctx))
	}
	down := []string{}
	checked := 0
	for _, g := range CheckGameServers(ctx, TitleCatalogue(ctx, t.s.DB)) {
		if g.Checkable {
			checked++
			if !g.Up {
				down = append(down, g.Name)
			}
		}
	}
	out["game_servers_checked"] = checked
	out["game_servers_down"] = down
	out["status_page"] = "https://openpak.org/status"
	return out, nil
}
