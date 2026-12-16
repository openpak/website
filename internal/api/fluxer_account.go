package api

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/openpak/website/internal/sso"
)

const accountHelp = "**My OpenPak account**\n`!account play` · Game time and sessions\n`!account trophies` · PS3 trophies and points\n`!visibility` · Check or change game sharing\nThese replies stay in your DM history. Never send passwords or verification codes."

var missionPeriod = regexp.MustCompile(`^[0-9]{4}-(W[0-9]{2}|[0-9]{2}-[0-9]{2})$`)
var trophyCode = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}(_[0-9]{2})?$`)

// FluxerAccount only acts for the authenticated subject. The chat transcript
// must not contain login identifiers, console links or raw presence IDs.
func (s *Server) FluxerAccount(ctx context.Context, id, command string) (string, bool) {
	return s.fluxerAccount(ctx, id, command, nil)
}

func (s *Server) FluxerAccountMenu(ctx context.Context, id, command string) (sso.AccountMenuReply, bool) {
	var m sso.AccountMenuReply
	parts := strings.SplitN(command, " ", 5)
	if len(parts) >= 2 && parts[0] == "!account" && parts[1] == "saves" {
		return s.fluxerSaves(ctx, id, parts[2:])
	}
	if len(parts) >= 2 && parts[0] == "!account" && parts[1] == "invites" {
		return s.fluxerInvitations(ctx, id, parts[2:])
	}
	if len(parts) >= 2 && parts[0] == "!account" && parts[1] == "rankings" {
		return s.fluxerRankings(ctx, id, parts[2:])
	}
	if len(parts) < 2 || len(parts) > 3 || parts[0] != "!account" || parts[1] != "play" && parts[1] != "trophies" && !(parts[1] == "rewards" && s.Rewards.HasSummary()) {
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
	help := accountHelp
	if s.Rewards.HasSummary() {
		help = strings.Replace(help, "`!visibility`", "`!account rewards` · Points and missions\n`!visibility`", 1)
	}
	args := strings.Split(command, " ")
	if args[0] != "!account" {
		return "", false
	}
	if len(args) == 1 {
		states, err := s.DB.CommunityStatuses(ctx, []string{id})
		if err != nil {
			return help, true
		}
		audience := states[id].Audience
		switch audience {
		case "":
			audience = "friends"
		case "friends", "community", "nobody":
		default:
			return help, true
		}
		if !allowed() {
			return "", false
		}
		return help + "\n\nGame sharing · **" + audience + "**", true
	}
	if args[1] == "claim" {
		if len(args) != 3 || !s.Rewards.CanConfirm(args[2]) {
			return "Use the exact claim command from `!account rewards`.", true
		}
		if !allowed() {
			return "", false
		}
		receipt, err := s.Rewards.ConfirmMission(ctx, id, args[2])
		if !allowed() {
			return "", false
		}
		if err != nil {
			return "Could not verify this claim. Check `!account rewards` for current progress and balance.", true
		}
		item := ""
		if receipt.ItemGranted {
			item = " · Item added to your inventory"
		}
		return fmt.Sprintf("**Mission claimed** · +%d points%s\nBalance · %d points", receipt.Points, item, receipt.Balance), true
	}
	if len(args) > 3 || args[1] != "play" && args[1] != "trophies" && args[1] != "rewards" {
		return help, true
	}
	page := 1
	if len(args) == 3 {
		n, err := strconv.ParseUint(args[2], 10, 16)
		if err != nil || n == 0 {
			return help, true
		}
		page = int(n)
	}
	const size = 8
	start := (page - 1) * size
	const unavailable = "This account view is unavailable. Try again later."
	if s.Companion == nil && args[1] != "rewards" {
		return unavailable, true
	}
	var header string
	var rows []string
	var total int
	switch args[1] {
	case "rewards":
		summary, err := s.Rewards.ReadSummary(ctx, id)
		if err != nil {
			return unavailable, true
		}
		total = len(summary.Missions)
		ready := 0
		for _, m := range summary.Missions {
			if m.Claimable && !m.Locked && !m.Claimed {
				ready++
			}
		}
		sort.SliceStable(summary.Missions, func(i, j int) bool {
			a, b := summary.Missions[i], summary.Missions[j]
			if a.Claimable != b.Claimable {
				return a.Claimable
			}
			if a.Claimed != b.Claimed {
				return !a.Claimed
			}
			return !a.Locked && b.Locked
		})
		header = fmt.Sprintf("**My rewards** · %d points · %d earned all time\nPlay points today %d/%d · %d ready to claim", summary.Balance, summary.Lifetime, summary.PlayPoints, summary.PlayCap, ready)
		hasClaims := false
		hasItems := false
		for i := start; i < min(start+size, total); i++ {
			m := summary.Missions[i]
			title, _ := profileGame(m.Title, "")
			if title == "" {
				title = "Mission"
			}
			state := "In progress"
			switch {
			case m.Claimed:
				state = "Claimed"
			case m.Locked:
				state = "Locked"
			case m.Claimable:
				state = "Ready to claim"
			case m.Target > 0:
				state = fmt.Sprintf("%d%%", int(100*float64(min(max(m.Progress, 0), m.Target))/float64(m.Target)))
			}
			if m.RewardPoints > 0 {
				state += fmt.Sprintf(" · %d points", m.RewardPoints)
			}
			if missionPeriod.MatchString(m.Period) {
				state += " · " + m.Period
			}
			prefix := ""
			if m.Claimable && !m.Claimed && !m.Locked && s.Rewards.CanConfirm(m.ClaimCode) {
				hasClaims = true
				if m.IncludesItem {
					hasItems = true
					state += " · Item"
				}
				if menu != nil {
					menu.Missions = append(menu.Missions, sso.MissionChoice{Code: m.ClaimCode, Label: title + " · " + state, Item: m.IncludesItem})
					prefix = fmt.Sprintf("%d️⃣  ", len(menu.Missions))
				} else {
					state += "\n`!account claim " + m.ClaimCode + "`"
				}
			}
			rows = append(rows, prefix+"**"+title+"** · "+state)
		}
		if hasClaims && menu == nil {
			header += "\nTo confirm, send the command below the mission within five minutes."
			if hasItems {
				header += " Badge activity follows your OpenVerse sharing setting."
			}
		}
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
