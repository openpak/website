package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/sso"
)

type calendarEntry struct {
	ID, Channel, Game, Title string
	Start, End               time.Time
	Remind                   bool
}

// Same stable public marker as the Pakka Calendar forum footer.
func (e calendarEntry) token() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(e.ID)))[:12] }
func (e calendarEntry) label() string { return versePlain(e.Game+" · "+e.Title, 90) }
func (s communitySnapshot) event(token string, now time.Time) (calendarEntry, bool, bool) {
	var match calendarEntry
	for _, e := range s.Events {
		if e.ID == "" || e.token() != token || e.Start.IsZero() || !e.End.After(e.Start) || !e.End.After(now) {
			continue
		}
		if match.ID != "" {
			return calendarEntry{}, false, false
		}
		match = e
	}
	if match.ID != "" {
		for _, c := range s.Channels {
			if c.Name == match.Channel && c.History && !c.Private {
				return match, c.Muted, true
			}
		}
	}
	return calendarEntry{}, false, false
}

const calendarHelp = "Send `!events` for the schedule or `!reminders` for saved events. Use `!remind CODE` or `!forget CODE` with the event code."

func (s communitySnapshot) schedule(saved bool, page int, now time.Time) sso.CalendarReply {
	sort.SliceStable(s.Events, func(i, j int) bool { return s.Events[i].Start.Before(s.Events[j].Start) })
	var out strings.Builder
	cmd := "!events"
	if saved {
		cmd = "!reminders"
		out.WriteString("**Saved in Community** · Use `!remind CODE` to enable a Pakka DM.\n")
	} else {
		out.WriteString("**Calendar** · Times shown locally\n")
	}
	var menu strings.Builder
	choices := map[string]string{}
	if saved {
		menu.WriteString("**Saved events** · Tap a number to cancel its reminder across OpenPak.")
	} else {
		menu.WriteString("**Calendar** · Tap a number to get a private reminder at the start.")
	}
	menu.WriteString("\nUse the latest list within 5 minutes. Removing a reaction has no effect.\n")
	count := 0
	for _, entry := range s.Events {
		e, muted, ok := s.event(entry.token(), now)
		if !ok || saved && !e.Remind {
			continue
		}
		count++
		if count <= (page-1)*4 {
			continue
		}
		if count > page*4 {
			next := fmt.Sprintf("%s %d", cmd, page+1)
			fmt.Fprintf(&out, "\nNext · `%s`", next)
			fmt.Fprintf(&menu, "\n➡️ Next · `%s`", next)
			choices["➡️"] = next
			break
		}
		button := "`!remind " + e.token() + "`"
		if e.Remind {
			button = "Saved · `!forget " + e.token() + "`"
		}
		if muted {
			button += " · Muted"
		}
		number := "•"
		action := "!remind " + e.token()
		if saved {
			action = "!forget " + e.token()
		}
		if saved || now.Before(e.Start) {
			number = []string{"1️⃣", "2️⃣", "3️⃣", "4️⃣"}[(count-1)%4]
			choices[number] = action
		}
		note := ""
		if muted {
			note = " · Muted"
		}
		if !saved && !now.Before(e.Start) {
			note += " · Live now"
			action = ""
		}
		if action != "" {
			note += " · `" + action + "`"
		}
		fmt.Fprintf(&menu, "\n%s `%s`\n<t:%d:f> – <t:%d:f>%s\n", number, e.label(), e.Start.Unix(), e.End.Unix(), note)
		fmt.Fprintf(&out, "\n`%s`\n<t:%d:f> – <t:%d:f> · %s\n", e.label(), e.Start.Unix(), e.End.Unix(), button)
	}
	if count <= (page-1)*4 {
		out.WriteString("No visible events on this page.")
	}
	result := sso.CalendarReply{Value: out.String()}
	if len(choices) > 0 {
		result.Menu = menu.String()
		result.Choices = choices
	}
	return result
}

// FluxerCalendar reads the current member's schedule. "check" is private
// to the delivery worker and can never create a reminder.
func (s *Server) FluxerCalendar(ctx context.Context, id, action string) (sso.CalendarReply, bool) {
	type reply = sso.CalendarReply
	if id == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, id) {
		return reply{}, false
	}
	args := strings.Fields(action)
	if len(args) == 0 || len(args) > 2 {
		return reply{Value: calendarHelp}, true
	}
	// The ordinary app list also initializes first-time members when enabled.
	snap, ok := s.communityCall(ctx, id, communityCommand{Action: "list"})
	if !ok {
		return reply{Value: "Calendar unavailable. Please try again."}, true
	}
	now := time.Now()
	op := args[0]
	if op == "!events" || op == "!reminders" {
		page := 1
		if len(args) == 2 {
			page, _ = strconv.Atoi(args[1])
		}
		if page < 1 || page > 10000 {
			return reply{Value: calendarHelp}, true
		}
		return snap.schedule(op == "!reminders", page, now), true
	}
	if len(args) != 2 || (op != "check" && op != "!remind" && op != "!forget") {
		return reply{Value: calendarHelp}, true
	}
	token := args[1]
	e, muted, ok := snap.event(token, now)
	if !ok {
		return reply{Value: "Event unavailable. Refresh with `!events`."}, true
	}
	if op != "check" {
		snap, ok = s.communityCall(ctx, id, communityCommand{Action: op[1:], Event: e.ID})
		if !ok {
			return reply{Value: "Could not verify the change. Check `!reminders`."}, true
		}
		e, muted, ok = snap.event(token, time.Now())
		if !ok || e.Remind != (op == "!remind") {
			return reply{Value: "Check the latest schedule with `!reminders`."}, true
		}
	}
	result := reply{Token: token, Start: e.Start.Unix(), End: e.End.Unix()}
	switch {
	case !e.Remind:
		result.State = "remove"
		result.Value = "Reminder removed."
	case op == "check" && !now.Before(e.Start):
		if muted {
			result.State = "remove"
			break
		}
		result.State = "due"
		result.Value = fmt.Sprintf("**Live now** · `%s`\nEnds <t:%d:f> · Check #calendar for event details.", e.label(), result.End)
	case !now.Before(e.Start):
		result.State = "remove"
		result.Value = "Already live · `" + e.label() + "`. Saved in Community."
	default:
		result.State = "pending"
		result.Value = fmt.Sprintf("Saved · `%s` · <t:%d:f>\nPakka will DM you at the start unless muted. Cancel with `!forget %s`.", e.label(), result.Start, token)
		if muted {
			result.Value += "\nCurrently muted in Community."
		}
	}
	return result, true
}
