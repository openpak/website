package main

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func communityCalendar(dir fs.FS, clock func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		options, err := url.ParseQuery(r.URL.RawQuery)
		game := options.Get("game")
		invalid := err != nil || len(r.URL.RawQuery) > 1024
		for key, values := range options {
			switch key {
			case "game":
				invalid = invalid || len(values) != 1 || strings.TrimSpace(game) == "" || len(game) > 256 || !utf8.ValidString(game) || strings.IndexFunc(game, unicode.IsControl) >= 0
			case "reminder":
				invalid = invalid || len(values) != 1 || values[0] != "15"
			default:
				invalid = true
			}
		}
		if invalid {
			http.Error(w, "Invalid calendar option", 400)
			return
		}
		data := calendarSubscription(dir, clock(), options.Has("reminder"), game)
		if data == "" {
			w.Header().Set("Retry-After", "300")
			http.Error(w, "Calendar temporarily unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Disposition", "inline; filename=\"openpak-community.ics\"")
		w.Header().Set("Cache-Control", "public, no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		io.WriteString(w, data)
	}
}

// A subscriber can interpret missing entries as cancellations. Only return
// an empty schedule when the publisher explicitly confirms a complete read.
func calendarSubscription(dir fs.FS, now time.Time, reminder bool, game string) string {
	f, err := dir.Open("calendar.json")
	if err != nil {
		return ""
	}
	defer f.Close()
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(f, limit))
	var schedule struct {
		Checked  time.Time
		Complete bool
		Events   []struct {
			ID, Game, Title string
			Start, End      time.Time
		}
	}
	if err != nil || len(raw) >= limit || !utf8.Valid(raw) || json.Unmarshal(raw, &schedule) != nil || !schedule.Complete || schedule.Events == nil || now.Sub(schedule.Checked) > 15*time.Minute || schedule.Checked.After(now.Add(time.Minute)) {
		return ""
	}
	var b strings.Builder
	line := func(s string) {
		// RFC 5545 counts bytes including the continuation space.
		width := 0
		for _, c := range s {
			if width+utf8.RuneLen(c) > 75 {
				b.WriteString("\r\n ")
				width = 1
			}
			n, _ := b.WriteRune(c)
			width += n
		}
		b.WriteString("\r\n")
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//OpenPak//Community//EN")
	line("X-WR-CALNAME:OpenPak Community")
	const layout = "20060102T150405Z"
	seen := map[string]bool{}
	for _, e := range schedule.Events {
		if strings.TrimSpace(e.ID) == "" || strings.IndexFunc(e.ID, unicode.IsControl) >= 0 || seen[e.ID] || strings.TrimSpace(e.Title) == "" || strings.TrimSpace(e.Game) == "" || e.Start.IsZero() || !e.End.After(e.Start) {
			return ""
		}
		seen[e.ID] = true
		if !e.End.After(now) || (game != "" && game != e.Game) {
			continue
		}
		line("BEGIN:VEVENT")
		line("UID:" + calendarEscape(e.ID) + "@community.openpak.org")
		line("DTSTAMP:" + schedule.Checked.UTC().Format(layout))
		line("DTSTART:" + e.Start.UTC().Format(layout))
		line("DTEND:" + e.End.UTC().Format(layout))
		line("SUMMARY:" + calendarEscape(e.Title))
		line("DESCRIPTION:OpenPak Community · " + calendarEscape(e.Game))
		if reminder && e.Start.After(now.Add(15*time.Minute)) {
			line("BEGIN:VALARM")
			line("ACTION:DISPLAY")
			line("TRIGGER:-PT15M")
			line("DESCRIPTION:" + calendarEscape(e.Title))
			line("END:VALARM")
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.String()
}

var calendarEscapes = strings.NewReplacer("\\", "\\\\", ",", "\\,", ";", "\\;")

func calendarEscape(s string) string {
	return calendarEscapes.Replace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s))
}
