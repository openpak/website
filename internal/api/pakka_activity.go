package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/openpak/website/internal/support"
)

func pakkaActivity(ctx context.Context, bridge *support.PakkaBridge, allowed map[string]bool) ([]activityRow, bool) {
	if !allowed["logs"] || bridge.Key == "" {
		return nil, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bridge.BaseURL+"/v1/staff/activity", nil)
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
		At              time.Time
		Stream, Message string
	}
	if json.NewDecoder(io.LimitReader(res.Body, 3<<20)).Decode(&events) != nil {
		return nil, false
	}
	var rows []activityRow
	for _, e := range events {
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
