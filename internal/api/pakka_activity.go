package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

func pakkaActivity(ctx context.Context, bridge *support.PakkaBridge, allowed map[string]bool) ([]activityRow, bool) {
	return activityFeed(ctx, bridge, allowed, false)
}

func activityFeed(ctx context.Context, bridge *support.PakkaBridge, allowed map[string]bool, reports bool) ([]activityRow, bool) {
	if bridge == nil || (!reports && !allowed["logs"]) || bridge.Key == "" {
		return nil, false
	}
	path := "/v1/staff/activity"
	if reports {
		path = "/v1/staff/reports"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bridge.BaseURL+path, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Authorization", "Bearer "+bridge.Key)
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false
	}
	var events []struct {
		At                  time.Time
		ID, Stream, Message string
	}
	if json.NewDecoder(io.LimitReader(res.Body, 3<<20)).Decode(&events) != nil {
		return nil, false
	}
	var rows []activityRow
	for _, e := range events {
		if strings.HasPrefix(e.ID, "fluxer-") != reports || reports && e.Stream != "moderation" {
			continue
		}
		if !allowed[e.Stream] || e.At.IsZero() || e.Message == "" {
			continue
		}
		var kind, label string
		switch e.Stream {
		case "logs":
			kind, label = "service", "Logs"
		case "alerts":
			kind, label = "error", "Alerts"
		case "moderation":
			kind, label = "moderation", "Moderation"
		default:
			continue
		}
		rows = append(rows, activityRow{At: e.At, Kind: kind, Message: "[Pakka · " + label + "] " + e.Message, Details: &activityDetails{Category: kind, Action: label, Source: "Pakka"}})
	}
	return rows, true
}

// Keep report access independent of legacy staff scopes and account logs.
func (s *Server) handleFluxerReports(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	if role == "" || s.FluxerReviewer == nil || (role != "reviewer" && !s.FluxerReviewer(ctx, tok.AccountID)) {
		writeError(w, 403, "review access required")
		return
	}
	var bridge *support.PakkaBridge
	if s.Support != nil {
		bridge, _ = s.Support.Bridge.(*support.PakkaBridge)
	}
	rows, ok := activityFeed(ctx, bridge, map[string]bool{"moderation": true}, true)
	if !ok {
		writeError(w, 503, "report queue unavailable")
		return
	}
	if !s.FluxerReviewer(ctx, tok.AccountID) {
		writeError(w, 403, "review access required")
		return
	}
	if rows == nil {
		rows = []activityRow{}
	}
	writeJSON(w, 200, map[string]any{"events": rows})
}
