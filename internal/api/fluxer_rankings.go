package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/sso"
)

// Resolve choices against the current catalogue. A reordered list must never
// redirect an old reaction to a different course or game.
func rankChoice(key string) string {
	h := sha256.Sum256([]byte(key))
	return fmt.Sprintf("%x", h[:12])
}

func rankText(value string, max int) string {
	return strings.NewReplacer("@", "＠", "<", "‹", ">", "›").Replace(versePlain(value, max))
}

func (s *Server) fluxerRankings(ctx context.Context, id string, args []string) (sso.AccountMenuReply, bool) {
	var none sso.AccountMenuReply
	allowed := func() bool {
		return ctx.Err() == nil && id != "" && s.Chat != nil && s.Chat.CommunityEligible != nil && s.Chat.CommunityEligible(ctx, id)
	}
	if len(args) > 3 || s.Companion == nil || !allowed() {
		return none, false
	}
	page := 1
	if len(args) > 0 {
		n, err := strconv.ParseUint(args[0], 10, 16)
		if err != nil || n < 1 || strconv.FormatUint(n, 10) != args[0] {
			return none, false
		}
		page = int(n)
		args = args[1:]
	}
	const size = 8
	start := (page - 1) * size
	out := sso.AccountMenuReply{Section: "rankings", Page: page}
	var text strings.Builder
	finish := func(total int) (sso.AccountMenuReply, bool) {
		out.Pages = max(1, (total+size-1)/size)
		if page > out.Pages || out.Pages > 65535 || !allowed() {
			return none, false
		}
		out.Value = strings.TrimSpace(text.String()) + fmt.Sprintf("\n\nPage %d of %d", page, out.Pages)
		return out, true
	}
	games, err := s.Companion.Ranked(ctx)
	if err != nil {
		return none, false
	}
	filtered := len(args) == 2 && args[0] == "find"
	if filtered {
		if len(args[1]) > 160 || strings.TrimSpace(args[1]) == "" {
			return none, false
		}
		terms := strings.Fields(strings.ToLower(args[1]))
		var matches []companion.Title
	gamesLoop:
		for _, g := range games {
			label := strings.ToLower(g.Name + " " + g.Console)
			for _, term := range terms {
				if !strings.Contains(label, term) {
					continue gamesLoop
				}
			}
			matches = append(matches, g)
		}
		games = matches
	}
	if len(args) == 0 || filtered {
		text.WriteString("**Rankings · Choose a game**\n")
		if len(games) == 0 && filtered {
			text.WriteString("No matching games. Try a shorter search.")
		} else if len(games) == 0 {
			text.WriteString("No ranked games yet.")
		}
		for i := start; i < min(start+size, len(games)); i++ {
			g := games[i]
			fmt.Fprintf(&text, "\n%d. `%s · %s`", i-start+1, rankText(g.Console, 18), rankText(g.Name, 54))
			out.RankChoices = append(out.RankChoices, rankChoice(g.Slug))
		}
		return finish(len(games))
	}
	for _, g := range games {
		if rankChoice(g.Slug) != args[0] {
			continue
		}
		boards, err := s.Companion.BoardsOf(ctx, g)
		if err != nil {
			return none, false
		}
		fmt.Fprintf(&text, "**Rankings** · `%s · %s`\n", rankText(g.Console, 18), rankText(g.Name, 54))
		key := func(b companion.Board) string { return rankChoice(g.Slug + "\x00" + b.ID) }
		if len(args) == 1 {
			if len(boards) == 0 {
				text.WriteString("No boards yet.")
			}
			for i := start; i < min(start+size, len(boards)); i++ {
				b := boards[i]
				fmt.Fprintf(&text, "\n%d. `%s`", i-start+1, rankText(b.Label, 60))
				if b.NoScores {
					text.WriteString(" · No scores")
				}
				out.RankChoices = append(out.RankChoices, key(b))
			}
			return finish(len(boards))
		}
		for _, b := range boards {
			if key(b) != args[1] || b.ID == "" {
				continue
			}
			r, err := s.Companion.Ranking(ctx, g, b.ID, companion.RankQuery{AccountID: id, Offset: start, Limit: size})
			if err != nil || r.Offset != start {
				return none, false
			}
			fmt.Fprintf(&text, "`%s`\n", rankText(b.Label, 60))
			if len(r.Entries) == 0 {
				text.WriteString("\nNo scores yet.")
			}
			me := false
			for _, e := range r.Entries[:min(size, len(r.Entries))] {
				fmt.Fprintf(&text, "\n**#%d**  `%s`", e.Rank, rankScore(e))
				if e.Me {
					me = true
					text.WriteString("  ·  You")
				}
			}
			if !me {
				for _, e := range r.Around {
					if e.Me && e.Rank > 0 {
						fmt.Fprintf(&text, "\n\n**Your rank · #%d**  `%s`", e.Rank, rankScore(e))
						break
					}
				}
			}
			return finish(max(r.Total, start+len(r.Entries)))
		}
	}
	return none, false
}

func rankScore(e companion.Entry) string {
	if strings.TrimSpace(e.Display) == "" {
		return strconv.FormatInt(e.Value, 10)
	}
	return rankText(e.Display, 36)
}
