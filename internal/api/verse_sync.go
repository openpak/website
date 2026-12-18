package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// StartVerseSync polls OpenVerse's recent-posts endpoint so posts published
// from Pakka, consoles, or the OpenVerse website immediately populate unread
// counters and trigger live WebSocket channel refreshes.
func (s *Server) StartVerseSync(ctx context.Context, interval time.Duration) {
	if s == nil || s.DB == nil {
		return
	}
	if strings.TrimSpace(os.Getenv("COMMUNITY_VERSE_URL")) == "" || strings.TrimSpace(os.Getenv("COMMUNITY_VERSE_KEY")) == "" {
		return
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	s.syncRecentVersePosts(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncRecentVersePosts(ctx)
		}
	}
}

func (s *Server) syncRecentVersePosts(ctx context.Context) int {
	if s == nil || s.DB == nil {
		return 0
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("COMMUNITY_VERSE_URL")), "/")
	key := strings.TrimSpace(os.Getenv("COMMUNITY_VERSE_KEY"))
	if base == "" || key == "" {
		return 0
	}
	q := url.Values{"limit": {"200"}}
	if len(s.AdminIDs) > 0 && strings.TrimSpace(s.AdminIDs[0]) != "" {
		q.Set("viewer", strings.TrimSpace(s.AdminIDs[0]))
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, base+"/internal/community/recent-posts?"+q.Encode(), nil)
	if err != nil {
		return 0
	}
	req.Header.Set("X-Community-Key", key)
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		if s.log != nil {
			s.log.Warn("verse sync: request failed", "err", err)
		}
		return 0
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if s.log != nil {
			s.log.Warn("verse sync: non-200 response", "status", res.StatusCode)
		}
		return 0
	}
	var payload struct {
		Items []struct {
			ID        string       `json:"id"`
			Community string       `json:"community"`
			Parent    string       `json:"parent"`
			Created   time.Time    `json:"created"`
			Binding   verseBinding `json:"binding"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&payload); err != nil {
		if s.log != nil {
			s.log.Warn("verse sync: decode failed", "err", err)
		}
		return 0
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	items := payload.Items[:0]
	for _, item := range payload.Items {
		if item.ID == "" || item.Community == "" || item.Created.IsZero() || !item.Created.After(cutoff) {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].Created.Equal(items[j].Created) {
			return items[i].Created.Before(items[j].Created)
		}
		return items[i].ID < items[j].ID
	})
	inserted := 0
	changedComms := map[string]bool{}
	for _, item := range items {
		authorID := ""
		if item.Binding.Service == "pakka" {
			authorID = "pakka"
		} else if s.Links != nil || item.Binding.Account != "" {
			authorID = s.versePeer(callCtx, item.Binding)
		}
		if authorID == "" {
			authorID = "openverse:" + item.ID
		}
		ok, err := s.DB.RecordVersePostAt(callCtx, item.Community, authorID, item.ID, item.Created.UTC())
		if err != nil {
			if s.log != nil {
				s.log.Warn("verse sync: record post failed", "community", item.Community, "post", item.ID, "err", err)
			}
			continue
		}
		if ok {
			inserted++
			changedComms[item.Community] = true
		}
	}
	for cid := range changedComms {
		s.live.notifyChannelActivity("", "verse", cid)
	}
	return inserted
}
