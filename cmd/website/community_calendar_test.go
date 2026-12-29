package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"
)

func TestCommunityCalendarSubscription(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	dir := fstest.MapFS{}
	handler := communityCalendar(dir, func() time.Time { return now })
	get := func(q string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("GET", "/calendar.ics"+q, nil))
		if w.Code != status || status == 503 && (w.Header().Get("Retry-After") != "300" || w.Header().Get("Cache-Control") != "no-store") || status == 200 && !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") {
			t.Fatal(w.Code, w.Header())
		}
		return w.Body.String()
	}
	get("", 503)
	for _, query := range []string{"?reminder=1", "?game=", "?game=%FF", "?game=bad%0Aname", "?game=%xy", "?game=A&game=B", "?game=Kart&other=x", "?reminder=15&reminder=15", "?game=" + strings.Repeat("x", 257)} {
		get(query, 400)
	}
	const header = `{"checked":"2026-12-29T12:00:00Z","complete":true,"events":[`
	event := `{"id":"cup/5","game":"Kart","title":"Race, A;B\\C\r\nATTENDEE:👋` + strings.Repeat("🎮", 35) + `","detail":"private","start":"2026-12-29T14:00:00+01:00","end":"2026-12-29T15:00:00Z"}`
	set := func(s string) { dir["calendar.json"] = &fstest.MapFile{Data: []byte(s)} }
	set(header + event + "]}")
	other := strings.NewReplacer("cup/5", "cup/6", "Kart", "Race + Rally · Wii U").Replace(event)
	set(header + event + "," + other + "]}")
	filtered := get("?game=Race+%2B+Rally+%C2%B7+Wii+U&reminder=15", 200)
	if strings.Count(filtered, "BEGIN:VEVENT") != 1 || !strings.Contains(filtered, "UID:cup/6@") || strings.Count(filtered, "BEGIN:VALARM") != 1 {
		t.Fatal(filtered)
	}
	if strings.Contains(get("?game=Kart", 200), "VALARM") || strings.Contains(get("?game=Race", 200), "VEVENT") || strings.Count(get("", 200), "BEGIN:VEVENT") != 2 {
		t.Fatal("unexpected subscription scope")
	}
	set(header + event + "]}")
	plain := get("", 200)
	for _, s := range []string{"private", "VALARM", "\r\nATTENDEE:"} {
		if strings.Contains(plain, s) {
			t.Fatal(plain)
		}
	}
	for _, line := range strings.Split(plain, "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Fatal(line)
		}
	}
	const uid = "UID:cup/5@community.openpak.org"
	for _, s := range []string{uid, "DTSTART:20261229T130000Z", `SUMMARY:Race\, A\;B\\C  ATTENDEE:👋` + strings.Repeat("🎮", 35)} {
		if !strings.Contains(strings.ReplaceAll(plain, "\r\n ", ""), s) {
			t.Fatal(plain)
		}
	}
	if !strings.Contains(get("?reminder=15", 200), "TRIGGER:-PT15M") {
		t.Fatal("missing alarm")
	}
	set(header + strings.Replace(event, "14:00", "13:10", 1) + "]}")
	moved := get("?reminder=15&game=Kart", 200)
	if !strings.Contains(moved, uid) || !strings.Contains(moved, "DTSTART:20261229T121000Z") || strings.Contains(moved, "VALARM") {
		t.Fatal(moved)
	}
	set(header + "]}")
	if strings.Contains(get("", 200), "VEVENT") || strings.Contains(get("?game=Kart", 200), "VEVENT") {
		t.Fatal("cancelled event retained")
	}
	for _, bad := range []string{header, header + event + "," + event + "]}", header + "{}]}", strings.Replace(header, "true", "false", 1) + "]}", strings.Replace(header, "12:00", "11:44", 1) + "]}", strings.Replace(header, "12:00", "12:02", 1) + "]}", strings.Replace(header, `"complete":true,`, "", 1) + "]}", strings.TrimSuffix(header, "[") + "null}"} {
		set(bad)
		get("", 503)
		get("?game=Other", 503)
	}
}
