package pages

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/openpak/website/internal/sso"
)

const gameHelp = "**Online play reports**\nSearch with `!games mario kart` or browse with `!games`. Open a result with `!game 42` to see devices and voting instructions. Only live and beta games are listed. Reports are player experiences, separate from verification."

func reportLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(" -+.:’'()", r) {
			return r
		}
		return ' '
	}, s)
	label := []rune(strings.Join(strings.Fields(s), " "))
	return string(label[:min(70, len(label))])
}

func (o resultOption) setup() string {
	device := o.Client
	if o.OS != hardware {
		device += "-" + o.OS
	}
	return strings.ToLower(strings.Join(strings.Fields(reportLabel(device)), "-"))
}

// FluxerGameReport runs only for a linked subject on the private bridge.
// Use the app's account policy, exact title/device grid and replacement key.
func (s *Server) FluxerGameReport(ctx context.Context, id, command string) (string, bool) {
	return s.fluxerReport(ctx, id, command, nil)
}

// FluxerReportMenu produces controls in the same pass as the matching
// plaintext response. Never replay a vote to render a menu.
func (s *Server) FluxerReportMenu(ctx context.Context, id, command string) (sso.ReportReply, bool) {
	var reply sso.ReportReply
	value, ok := s.fluxerReport(ctx, id, command, &reply)
	reply.Value = value
	return reply, ok
}
func (s *Server) fluxerReport(ctx context.Context, id, command string, menu *sso.ReportReply) (string, bool) {
	if id == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, id) {
		return "", false
	}
	args := strings.Fields(command)
	if len(args) == 0 || len(command) > 240 {
		return gameHelp, true
	}
	titles, err := s.DB.ListRequests(ctx, "title", "")
	if err != nil {
		return "", false
	}
	if args[0] == "!games" {
		page := 1
		if len(args) > 1 && strings.HasPrefix(args[1], "#") {
			page, err = strconv.Atoi(args[1][1:])
			if err != nil || page < 1 || page > len(titles)+1 {
				return gameHelp, true
			}
			args = append(args[:1], args[2:]...)
		}
		var lines []string
		start := (page - 1) * 8
		for _, t := range titles {
			if VerseURL(t) == "" || t.Console == "" {
				continue
			}
			label := reportLabel(t.Name) + " · " + reportLabel(t.Console)
			match := true
			for _, term := range args[1:] {
				if !strings.Contains(strings.ToLower(label), strings.ToLower(term)) {
					match = false
					break
				}
			}
			if match {
				if menu != nil && len(lines) >= start && len(lines) < start+8 {
					menu.Choices = append(menu.Choices, sso.ReportChoice{Game: strconv.FormatInt(t.ID, 10), Title: label})
				}
				lines = append(lines, fmt.Sprintf("`!game %d`  %s", t.ID, label))
			}
		}

		if start >= len(lines) {
			return "No games on this page. Try a shorter title or console name.\n" + gameHelp, true
		}
		end := min(len(lines), start+8)
		out := fmt.Sprintf("**Online play reports** · %d–%d of %d\n%s\nSend the command next to a game to see results and vote.", start+1, end, len(lines), strings.Join(lines[start:end], "\n"))
		if end < len(lines) {
			next := strings.TrimSpace(fmt.Sprintf("!games #%d %s", page+1, reportLabel(strings.Join(args[1:], " "))))
			out += "\nNext page · `" + next + "`"
			if menu != nil {
				menu.Next = next
			}
		}
		return out, true
	}
	vote := args[0] == "!result"
	if !(vote && len(args) == 4 && (args[3] == "worked" || args[3] == "failed") || args[0] == "!game" && len(args) == 2) {
		return gameHelp, true
	}
	game, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || game <= 0 {
		return gameHelp, true
	}
	var rows []resultOption
	for i, t := range titles {
		if t.ID == game {
			rows = resultOptions(titles[i : i+1])
			break
		}
	}
	if len(rows) == 0 {
		return "Game unavailable. Search again with `!games`.", true
	}
	var out strings.Builder
	fmt.Fprintf(&out, "**%s · %s**\n", reportLabel(rows[0].Name), reportLabel(rows[0].Console))
	var saved bool
	if vote {
		var selected []resultOption
		for _, r := range rows {
			if r.setup() != "" && r.setup() == args[2] {
				selected = append(selected, r)
			}
		}
		if len(selected) != 1 {
			out.WriteString("Unknown device. No change saved.\n")
		} else {
			o := selected[0]
			if s.DB.ReportCompat(ctx, game, id, o.Client, o.OS, args[3] == "worked") != nil {
				return "", false
			}
			saved = true
			fmt.Fprintf(&out, "Saved · %s · %s\n", o.setup(), args[3])
		}
	}
	counts, err := s.DB.ListCompat(ctx)
	if err != nil {
		return out.String() + "Counts temporarily unavailable.", true
	}
	fillResults(rows, counts)
	for _, r := range rows {
		if menu != nil && (!vote || saved && r.setup() == args[2]) {
			device := reportLabel(r.Client)
			if r.OS != hardware {
				device += " · " + reportLabel(r.OS)
			}
			if saved {
				verdict := "👎 Failed"
				if args[3] == "worked" {
					verdict = "👍 Worked"
				}
				menu.Receipt = fmt.Sprintf("**%s · %s**\nSaved · %s · %s\nPlayer reports · 👍 %d   👎 %d\nChange your vote with `!game %d`.", reportLabel(r.Name), reportLabel(r.Console), device, verdict, r.Works, r.Broken, game)
			} else {
				menu.Choices = append(menu.Choices, sso.ReportChoice{Game: strconv.FormatInt(game, 10), Title: reportLabel(r.Name) + " · " + reportLabel(r.Console), Setup: r.setup(), Device: device, Worked: r.Works, Failed: r.Broken})
			}

		}
		fmt.Fprintf(&out, "`%s`  ·  👍 %d  ·  👎 %d\n", r.setup(), r.Works, r.Broken)
	}
	fmt.Fprintf(&out, "\nSend `!result %d %s worked` or replace `worked` with `failed`. Use the device you tested. A new report replaces your previous result for that setup. These are player reports.", game, rows[0].setup())
	return out.String(), true
}
