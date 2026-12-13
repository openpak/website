package admin

import (
	"cmp"
	"slices"
	"strings"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

type investigation struct {
	Name, State, Detail      string
	Closed, Online, Failures int
	priority                 int
}

func failureKind(kind string) bool {
	return kind == "Invalid signature" || kind == "Rejected connection" || kind == "CreateUser unavailable"
}

// Only a direct server rejection confirms a failed operation. Session totals
// and service-wide observations cannot be tied to the same person.
func triage(reqs []store.Request, activity []core.TitleActivity, signals []logstore.Signal) []investigation {
	byID := map[string]core.TitleActivity{}
	for _, a := range activity {
		id := pages.EvidenceID(a.TitleID)
		t := byID[id]
		t.Closed += a.Closed
		t.Online += a.Online
		t.ActiveOnline += a.ActiveOnline
		byID[id] = t
	}
	byGame := map[string][]logstore.Signal{}
	for _, x := range signals {
		_, game, ok := strings.Cut(x.Name, " · ")
		if ok && x.Recent > 0 {
			switch game {
			case "stardew":
				game = "stardew-valley"
			case "wonder":
				game = "super-mario-bros-wonder"
			}
			byGame[game] = append(byGame[game], x)
		}
	}
	var out []investigation
	for _, req := range reqs {
		if req.Console != "Switch" {
			continue
		}
		item := investigation{Name: req.Name}
		seen := map[string]bool{}
		active := 0
		for _, id := range append([]string{req.TitleID}, req.TitleIDs...) {
			id = pages.EvidenceID(id)
			if seen[id] || id == "" {
				continue
			}
			seen[id] = true
			a := byID[id]
			item.Closed += a.Closed
			item.Online += a.Online
			active += a.ActiveOnline
		}
		var causes []string
		transport := false
		for _, x := range byGame[pages.SwitchGameKey(req.Name)] {
			kind, _, _ := strings.Cut(x.Name, " · ")
			if failureKind(kind) {
				item.Failures += x.Recent
				causes = append(causes, kind)
			}
			if kind == "Join" || kind == "Close" {
				transport = true
			}
		}
		switch {
		case item.Failures > 0:
			item.State = "Confirmed request failure"
			item.Detail = strings.Join(causes, ", ")
			item.priority = 4
		case item.Closed == 0 || item.Online+active > 0:
			continue
		case transport:
			item.State = "Check telemetry"
			item.Detail = "Transport activity without measured online time"
			item.priority = 3
		case item.Closed >= 3:
			item.State = "Suspected failure"
			item.Detail = "Repeated sessions without measured online time"
			item.priority = 2
		default:
			item.State = "Inconclusive"
			item.Detail = "Too few sessions to infer a failure"
			item.priority = 1
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b investigation) int {
		return cmp.Or(cmp.Compare(b.priority, a.priority), cmp.Compare(b.Failures, a.Failures), cmp.Compare(b.Closed, a.Closed), strings.Compare(a.Name, b.Name))
	})
	return out
}
