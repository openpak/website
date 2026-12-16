package api

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/openpak/website/internal/sso"
)

const accountHelp = "**My OpenPak account**\n`!account play` · Game time and sessions\n`!account trophies` · PS3 trophies and points\n`!visibility` · Check or change game sharing\nThese replies stay in your DM history. Never send passwords or verification codes."

var trophyCode = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}(_[0-9]{2})?$`)

// FluxerAccount only reads the authenticated subject. The chat transcript
// must not contain login identifiers, console links or raw presence IDs.
func (s *Server) FluxerAccount(ctx context.Context, id, command string) (string, bool) {
	return s.fluxerAccount(ctx, id, command, nil)
}

func (s *Server) FluxerAccountMenu(ctx context.Context, id, command string) (sso.AccountMenuReply, bool) {
	var m sso.AccountMenuReply
	parts := strings.Split(command, " ")
	if len(parts) < 2 || len(parts) > 3 || parts[0] != "!account" || parts[1] != "play" && parts[1] != "trophies" {
		return m, false
	}
	if len(parts) == 3 {
		n, err := strconv.ParseUint(parts[2], 10, 16)
		if err != nil || n < 1 || strconv.FormatUint(n, 10) != parts[2] {
			return m, false
		}
	}
	value, ok := s.fluxerAccount(ctx, id, command, &m)
	if !ok {
		return sso.AccountMenuReply{}, false
	}
	m.Value = value
	return m, true
}

func (s *Server) fluxerAccount(ctx context.Context, id, command string, menu *sso.AccountMenuReply) (string, bool) {
	allowed := func() bool {
		return ctx.Err() == nil && id != "" && s.Chat != nil && s.Chat.CommunityEligible != nil && s.Chat.CommunityEligible(ctx, id)
	}
	if !allowed() {
		return "", false
	}
	args := strings.Split(command, " ")
	if args[0] != "!account" {
		return "", false
	}
	if len(args) == 1 {
		states, err := s.DB.CommunityStatuses(ctx, []string{id})
		if err != nil {
			return accountHelp, true
		}
		audience := states[id].Audience
		switch audience {
		case "":
			audience = "friends"
		case "friends", "community", "nobody":
		default:
			return accountHelp, true
		}
		if !allowed() {
			return "", false
		}
		return accountHelp + "\n\nGame sharing · **" + audience + "**", true
	}
	if len(args) > 3 || args[1] != "play" && args[1] != "trophies" {
		return accountHelp, true
	}
	page := 1
	if len(args) == 3 {
		n, err := strconv.ParseUint(args[2], 10, 16)
		if err != nil || n == 0 {
			return accountHelp, true
		}
		page = int(n)
	}
	const size = 8
	start := (page - 1) * size
	const unavailable = "This account view is unavailable. Try again later."
	if s.Companion == nil {
		return unavailable, true
	}
	var header string
	var rows []string
	var total int
	switch args[1] {
	case "play":
		activity, err := s.Companion.Activity(ctx, id)
		if err != nil {
			return unavailable, true
		}
		total = len(activity.Titles)
		var games map[historyKey]string
		if menu != nil && start < total {
			if titles, err := s.DB.ListRequests(ctx, "title", ""); err == nil {
				games = historyGames(titles)
			}
		}
		header = fmt.Sprintf("**My play history** · %s · %d sessions\nRecent titles from responding networks, newest first.", accountTime(activity.TotalSeconds), activity.Sessions)
		for i := start; i < min(start+size, total); i++ {
			g := activity.Titles[i]
			title, network := profileGame(g.Title, g.Network)
			if title == "" || strings.EqualFold(title, g.TitleID) {
				title = "Unknown game"
			}
			if network == "" {
				network = "Other"
			}
			prefix := ""
			if menu != nil {
				if game := games[historyKey{g.Network, strings.ToUpper(g.TitleID)}]; game != "" {
					menu.Games = append(menu.Games, game)
					prefix = fmt.Sprintf("%d️⃣  ", len(menu.Games))
				}
			}
			date := ""
			if !g.Last.IsZero() {
				date = " · " + g.Last.UTC().Format("2 Jan 2006")
			}
			rows = append(rows, prefix+fmt.Sprintf("**%s** · %s\n%s · %d sessions%s", title, network, accountTime(g.Seconds), g.Sessions, date))
		}
	case "trophies":
		card, err := s.Companion.Trophies(ctx, id)
		if err != nil {
			return unavailable, true
		}
		if !allowed() {
			return "", false
		}
		if !card.Linked {
			return "No PS3 trophy profile linked.", true
		}
		stats := map[string]int64{}
		for _, stat := range card.Stats {
			stats[stat.Key] = stat.N
		}
		header = fmt.Sprintf("**My PS3 trophies** · %d earned · %d points\nPlatinum %d · Gold %d · Silver %d · Bronze %d", stats["trophies.total"], stats["trophies.points"], stats["trophies.platinum"], stats["trophies.gold"], stats["trophies.silver"], stats["trophies.bronze"])
		total = len(card.Rows)
		for i := start; i < min(start+size, total); i++ {
			g := card.Rows[i]
			title := g.Title
			if !trophyCode.MatchString(title) {
				title = "PS3 game"
			}
			date := ""
			if g.Sub != "0001-01-01" {
				date = " · " + g.Sub
			}
			rows = append(rows, fmt.Sprintf("`%s` · %s earned%s", title, g.Value, date))
		}
	}
	if !allowed() {
		return "", false
	}
	if total == 0 {
		return header + "\nNothing recorded yet.", true
	}
	if start >= total {
		return "No such page. Send `!account " + args[1] + "` for the first page.", true
	}
	pages := (total + size - 1) / size
	footer := fmt.Sprintf("Page %d of %d · UTC", page, pages)
	if menu != nil {
		menu.Section, menu.Page, menu.Pages = args[1], page, pages
		return header + "\n\n" + strings.Join(rows, "\n") + "\n\n" + footer, true
	}
	if page > 1 {
		footer += fmt.Sprintf(" · Previous `!account %s %d`", args[1], page-1)
	}
	if page < pages {
		footer += fmt.Sprintf(" · Next `!account %s %d`", args[1], page+1)
	}
	return header + "\n\n" + strings.Join(rows, "\n") + "\n\n" + footer, true
}
func accountTime(seconds int64) string {
	mins := max(seconds, 0) / 60
	return fmt.Sprintf("%dh %02dm", mins/60, mins%60)
}
