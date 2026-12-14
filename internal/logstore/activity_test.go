package logstore

import (
	"testing"
	"time"
)

func TestErrorSummary(t *testing.T) {
	var s Store
	now := time.Now()
	s.rememberErrors([]Line{{TS: now, Service: "test", Level: Error, Msg: "private"}, {TS: now, Service: "test", Level: Error}, {TS: now, Service: "test", Level: 0}})
	events := s.RecentErrors()
	if len(events) != 1 || events[0].Count != 2 || events[0].Service != "test" {
		t.Fatal(events)
	}
}
