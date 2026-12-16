package api

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/saves"
	"github.com/openpak/website/internal/sso"
)

// Use account-scoped opaque choices so the menu can follow a game across
// uploads without transmitting title IDs or provider-specific folder names.
func backupKey(owner string, g saves.Save) string {
	return rankChoice(fmt.Sprintf("backup:%q", []string{owner, g.Platform, g.TitleID}))
}

func (s *Server) backupLabel(ctx context.Context, g saves.Save) string {
	console := map[string]string{"switch": "Switch", "ps3": "PS3", "np": "PS3", "wii": "Wii", "ds": "DS", "wiiu": "Wii U", "3ds": "3DS", "ps4": "PS4", "ps5": "PS5", "xbox": "Xbox", "x360": "Xbox 360"}[strings.ToLower(g.Platform)]
	if console == "" {
		console = "Console"
	}
	title := ""
	if s.SaveTitle != nil && g.TitleID != "" {
		name, _ := s.SaveTitle(ctx, g.Platform, g.TitleID)
		if !strings.Contains(strings.ToLower(g.TitleID), strings.ToLower(name)) {
			title, _ = profileGame(name, g.Platform)
		}
	}
	if title == "" {
		title = "Unidentified game"
	}
	return title + " · " + console
}

func backupBytes(n int64) string {
	for _, u := range []struct {
		unit  string
		scale int64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}} {
		if n >= u.scale {
			return fmt.Sprintf("%.1f %s", float64(n)/float64(u.scale), u.unit)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func backupTime(v saves.Version) string {
	when := v.CreatedAt
	if v.SavedAt != nil && v.SavedAt.Unix() > 0 {
		when = *v.SavedAt
	}
	if when.Unix() <= 0 {
		return "Date unavailable"
	}
	return when.UTC().Format("2 Jan 2006 15:04 UTC")
}

func (s *Server) fluxerSaves(ctx context.Context, id string, args []string) (sso.AccountMenuReply, bool) {
	type reply = sso.AccountMenuReply
	eligible := func() bool {
		return os.Getenv("FLUXER_SAVE_BROWSER") == "1" && ctx.Err() == nil && id != "" && s.Chat != nil && s.Chat.CommunityEligible != nil && s.Chat.CommunityEligible(ctx, id)
	}
	if len(args) < 1 || len(args) > 2 || !eligible() {
		return reply{}, false
	}
	n, err := strconv.ParseUint(args[0], 10, 16)
	if err != nil || n < 1 || strconv.FormatUint(n, 10) != args[0] || len(args) == 2 && len(args[1]) != 24 {
		return reply{}, false
	}
	out := reply{Section: "saves", Page: int(n)}
	finish := func(body string) (reply, bool) {
		if !eligible() {
			return reply{}, false
		}
		out.Value = body
		return out, true
	}
	request, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	list, usage, err := s.Saves.List(request, id)
	if err != nil {
		return finish("Cloud saves are unavailable. Try refreshing later.")
	}
	games := list[:0]
	for _, g := range list {
		if len(g.Versions) > 0 {
			games = append(games, g)
		}
	}
	// The service orders versions by descending version number, including
	// restores whose original save time may predate the current upload.
	sort.SliceStable(games, func(i, j int) bool {
		a, b := games[i], games[j]
		if a.Versions[0].CreatedAt.Equal(b.Versions[0].CreatedAt) {
			return backupKey(id, a) < backupKey(id, b)
		}
		return a.Versions[0].CreatedAt.After(b.Versions[0].CreatedAt)
	})
	const size = 6
	window := func(total int) (int, int) {
		out.Pages = max(1, (total+size-1)/size)
		out.Page = min(out.Page, out.Pages)
		start := (out.Page - 1) * size
		return start, min(start+size, total)
	}
	var buf strings.Builder
	if len(args) == 1 {
		fmt.Fprintf(&buf, "**Cloud saves · %d games**\nOpenPak storage · %s", len(games), backupBytes(usage.AllowanceUsed))
		if usage.Allowance > 0 {
			fmt.Fprintf(&buf, " of %s", backupBytes(usage.Allowance))
		}
		fmt.Fprintf(&buf, "\nAll backups · %s\n", backupBytes(usage.Total))
		if len(games) == 0 {
			buf.WriteString("\nNo cloud backups yet.")
		}
		start, end := window(len(games))
		for i, g := range games[start:end] {
			v := g.Versions[0]
			fmt.Fprintf(&buf, "\n%d. `%s`\nv%d · %s", i+1, s.backupLabel(request, g), v.Number, backupTime(v))
			for _, v := range g.Versions {
				if v.Conflict {
					buf.WriteString(" · Conflict")
					break
				}
			}
			buf.WriteString("\n")
			out.Backups = append(out.Backups, backupKey(id, g))
		}
	} else {
		var game *saves.Save
		for i := range games {
			if backupKey(id, games[i]) == args[1] {
				game = &games[i]
				break
			}
		}
		if game == nil {
			return finish("This backup is no longer available. Return to your games.")
		}
		fmt.Fprintf(&buf, "**Backup versions**\n`%s`\n", s.backupLabel(request, *game))
		start, end := window(len(game.Versions))
		for i, v := range game.Versions[start:end] {
			fmt.Fprintf(&buf, "\n**v%d** · %s", v.Number, backupBytes(v.Size))
			if start+i == 0 {
				buf.WriteString(" · Current")
			}
			if v.Pinned {
				buf.WriteString(" · Pinned")
			}
			if v.Conflict {
				buf.WriteString(" · Conflict")
			}
			fmt.Fprintf(&buf, "\n%s\n", backupTime(v))
		}
	}
	if out.Pages > 1 {
		fmt.Fprintf(&buf, "\nPage %d of %d", out.Page, out.Pages)
	}
	return finish(strings.TrimSpace(buf.String()))
}
