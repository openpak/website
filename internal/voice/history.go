package voice

import "time"

// CallResult describes the owner's perspective only. Time counts while
// another participant was present, including across rejoins.
type CallResult struct {
	Owner, Outcome string
	Started        time.Time
	Seconds        int
}

type callHistory struct {
	started, last time.Time
	caller        string
	states        map[string]string
	active        map[string]bool
	elapsed       map[string]time.Duration
	save          func([]CallResult)
}

func newCallHistory(caller string, members []string, save func([]CallResult)) *callHistory {
	now := time.Now()
	h := &callHistory{started: now, last: now, caller: caller, states: map[string]string{}, active: map[string]bool{}, elapsed: map[string]time.Duration{}, save: save}
	for _, a := range members {
		h.states[a] = "missed"
	}
	h.states[caller] = "unanswered"
	return h
}

func (h *callHistory) advance() {
	now := time.Now()
	if len(h.active) > 1 {
		for a := range h.active {
			h.elapsed[a] += now.Sub(h.last)
		}
	}
	h.last = now
}
func (h *callHistory) join(a string) {
	h.advance()
	h.active[a] = true
	if a != h.caller {
		h.states[a] = "incoming"
		h.states[h.caller] = "outgoing"
	}
}
func (h *callHistory) leave(a string) {
	h.advance()
	delete(h.active, a)
}
func (h *callHistory) finish() {
	if h.save == nil {
		return
	}
	rows := make([]CallResult, 0, len(h.states))
	for a, outcome := range h.states {
		rows = append(rows, CallResult{a, outcome, h.started.UTC(), int(h.elapsed[a] / time.Second)})
	}
	h.save(rows)
}
