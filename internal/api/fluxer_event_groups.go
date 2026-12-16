package api

import (
	"fmt"
	"github.com/openpak/website/internal/sso"
	"sort"
	"strconv"
	"strings"
	"time"
)

func sameSchedule(a, b calendarEntry) bool {
	return a.ID == b.ID && a.Game == b.Game && a.Title == b.Title && a.Channel == b.Channel && a.Start.Equal(b.Start) && a.End.Equal(b.End)
}

func (snap communitySnapshot) canPlan(e calendarEntry) bool {
	now := time.Now()
	if e.ID == "" || e.Channel == "" || now.Before(e.Start) || !now.Before(e.End) {
		return false
	}
	for _, ch := range snap.Channels {
		if ch.Name == e.Channel {
			return ch.History && !ch.Private && ch.Write
		}
	}
	return false
}

// Only offer groups for the live, visible event. Chat owns expiry, access,
// block filtering, capacity and the final check at the time of publication.
func (s *Server) eventGroups(id string, args []string, snap communitySnapshot, menu *sso.LobbyReply) string {
	const help = "Use `!lobby events` to find live events, then `!lobby event CODE` to find players."
	now := time.Now()
	if args[1] == "events" {
		page := 1
		if len(args) == 3 {
			page, _ = strconv.Atoi(args[2])
		}
		if len(args) > 3 || page < 1 || page > 10000 {
			return help
		}
		sort.SliceStable(snap.Events, func(i, j int) bool { return snap.Events[i].End.Before(snap.Events[j].End) })
		menu.Heading = "Live events"
		var out strings.Builder
		out.WriteString("**Live events** · Find players\n")
		shown := 0
		for _, entry := range snap.Events {
			if entry.Start.After(now) {
				continue
			}
			e, _, ok := snap.event(entry.token(), now)
			if !ok {
				continue
			}
			shown++
			if shown <= 5*(page-1) {
				continue
			}
			if shown > 5*page {
				menu.Next = fmt.Sprintf("!lobby events %d", page+1)
				fmt.Fprintf(&out, "Next · `!lobby events %d`", page+1)
				break
			}
			menu.Groups = append(menu.Groups, sso.GroupChoice{Label: e.label(), Action: "!lobby event " + e.token(), Detail: fmt.Sprintf("Ends <t:%d:R>", e.End.Unix())})
			fmt.Fprintf(&out, "\n`%s` · Ends <t:%d:R>\n`!lobby event %s`\n", e.label(), e.End.Unix(), e.token())
		}
		if shown <= 5*(page-1) {
			out.WriteString("No live events on this page.")
		}
		return out.String()
	}
	if len(args) < 3 {
		return help
	}
	e, _, visible := snap.event(args[2], now)
	if !visible || now.Before(e.Start) {
		return "Event unavailable or not live. Check `!lobby events`."
	}
	if len(args) == 3 || args[3] == "page" {
		page := 1
		if len(args) > 3 {
			if len(args) != 5 {
				return help
			}
			page, _ = strconv.Atoi(args[4])
			if page < 1 || page > 25 {
				return help
			}
		}
		return snap.list(page, e, menu)
	}
	if !snap.canPlan(e) {
		return "You cannot host a group for this event."
	}
	return s.previewGroup(id, args, menu, lobbyDraft{event: e, title: e.label(), cmd: communityCommand{Action: "send", Channel: e.Channel, Event: e.ID}})
}
