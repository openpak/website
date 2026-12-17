package voice

import (
	"testing"
	"time"
)

func TestCallHistory(t *testing.T) {
	results := map[string]CallResult{}
	h := newCallHistory("a", []string{"a", "b", "c", "d"}, func(rows []CallResult) {
		for _, row := range rows {
			results[row.Owner] = row
		}
	})
	h.join("a")
	h.last = h.last.Add(-time.Hour)
	h.join("b")
	h.last = h.last.Add(-12 * time.Second)
	h.leave("b")
	h.states["d"] = "declined"
	h.leave("a")
	h.finish()
	if len(results) != 4 || results["a"].Outcome != "outgoing" || results["b"].Outcome != "incoming" || results["a"].Seconds != 12 || results["b"].Seconds != 12 || results["c"].Outcome != "missed" || results["c"].Seconds != 0 || results["d"].Outcome != "declined" {
		t.Fatal(results)
	}
}
