package admin

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/store"
)

type evidenceRow struct {
	Title, Device, Result  string
	Minutes, Works, Broken int
}
type activityRow struct {
	Name, Recent, Previous string
}
type reliabilityView struct {
	Health [2]check
	base
	Query                                string
	TitlesOK, RoomsOK, LogsOK, CrashesOK bool
	Reached, Verified, Problems, Shared  int
	Titles                               []evidenceRow
	Rooms                                []rewards.SharedRoomCount
	Network, Saves                       []activityRow
	Crashes                              []store.CrashTrend
}

func outcome(total, issues int, save bool) string {
	if total == 0 {
		return "—"
	}
	n := issues
	if save {
		n = total - issues
	}
	return fmt.Sprintf("%d/%d (%.1f%%)", n, total, 100*float64(n)/float64(total))
}

func (s *Server) handleReliability(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	v := reliabilityView{base: s.page(r, ws, "Reliability"), Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { v.Health[0] = probe(ctx, "Core", s.CoreHTTP) })
	wg.Go(func() {
		var h healthChecker
		if s.Saves != nil {
			h = s.Saves
		}
		v.Health[1] = probe(ctx, "Saves", h)
	})
	wg.Go(func() {
		pt, ok := s.Core.(core.Playtime)
		if !ok {
			return
		}
		plays, err := pt.Playtime(ctx)
		if err != nil {
			return
		}
		reqs, err := s.DB.ListRequests(ctx, "title", "")
		if err != nil {
			return
		}
		reports, err := s.DB.ListCompat(ctx)
		if err != nil {
			return
		}
		v.TitlesOK = true
		for _, t := range pages.ReliabilityTitles(reqs, reports, plays) {
			reached, verified, problem := false, false, false
			for _, c := range t.Compat {
				if c.Evidence() == "untested" {
					continue
				}
				reached = reached || c.Played > 0
				verified = verified || c.Verified
				problem = problem || c.Broken > 0
				if !strings.Contains(strings.ToLower(t.Name+" "+c.Device()), strings.ToLower(v.Query)) {
					continue
				}
				label := map[string]string{"verified": "Verified online", "connected": "Connected briefly", "ok": "Reported working", "warn": "Mixed results", "bad": "Reported broken"}[c.Evidence()]
				v.Titles = append(v.Titles, evidenceRow{t.Name, c.Device(), label, c.Minutes(), c.Works, c.Broken})
			}
			if reached {
				v.Reached++
			}
			if verified {
				v.Verified++
			}
			if problem {
				v.Problems++
			}
		}
	})
	wg.Go(func() {
		rooms, err := s.Rewards.SharedRooms(ctx, ws.AccountID)
		if err != nil {
			return
		}
		v.RoomsOK = true
		v.Rooms = rooms
		for _, room := range rooms {
			v.Shared += room.Recent
		}
	})
	wg.Go(func() {
		trends, err := s.DB.CrashTrends(ctx)
		if err == nil {
			v.CrashesOK = true
			v.Crashes = trends
		}
	})
	wg.Go(func() {
		provider, ok := s.Logs.(interface {
			Reliability(context.Context) ([]logstore.Signal, error)
		})
		if !ok {
			return
		}
		signals, err := provider.Reliability(ctx)
		if err != nil {
			return
		}
		v.LogsOK = true
		for _, x := range signals {
			save := x.Name == "Upload" || x.Name == "Download"
			row := activityRow{x.Name, outcome(x.Recent, x.RecentIssues, save), outcome(x.Previous, x.PreviousIssues, save)}
			if strings.HasPrefix(x.Name, "Join · ") {
				row.Recent = fmt.Sprint(x.Recent)
				row.Previous = fmt.Sprint(x.Previous)
			}
			if save {
				v.Saves = append(v.Saves, row)
			} else {
				v.Network = append(v.Network, row)
			}
		}
	})
	wg.Wait()
	s.render(w, http.StatusOK, "admin_reliability.html", v)
}
