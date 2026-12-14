package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

// Only the website resolves the requested catalogue row and signed-in account.
// Neither credentials nor caller-supplied community IDs reach OpenVerse.
func (s *Server) handleCommunityVerse(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	base, key := os.Getenv("COMMUNITY_VERSE_URL"), os.Getenv("COMMUNITY_VERSE_KEY")
	ctx := r.Context()
	if base == "" || key == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, 403, "unavailable")
		return
	}
	var input struct {
		Game               int64
		Action, Post, Body string
		Spoiler            bool
		Page               int
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF || input.Game < 1 {
		writeError(w, 400, "invalid request")
		return
	}
	titles, err := s.DB.ListRequests(ctx, "title", "")
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	var id string
	for _, t := range titles {
		if t.ID == input.Game {
			id, _ = strings.CutPrefix(pages.VerseURL(t), "https://verse.openpak.org/communities/")
			break
		}
	}
	if id == "" {
		writeError(w, 404, "unknown game")
		return
	}
	acct, err := s.Identity.GetAccount(ctx, tok.AccountID)
	if err != nil {
		writeError(w, 403, "unavailable")
		return
	}
	var pid *int64
	if adapter := nnAdapter(); adapter != nil {
		if info, e := adapter.Console(ctx, "wiiu", tok.AccountID); e == nil {
			if f, ok := info["pid"].(float64); ok && f > 0 {
				v := int64(f)
				pid = &v
			}
		}
	}
	body, _ := json.Marshal(map[string]any{"account": tok.AccountID, "name": acct.DisplayName, "pid": pid, "community": id, "action": input.Action, "post": input.Post, "body": input.Body, "spoiler": input.Spoiler, "page": input.Page})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/internal/community/verse", bytes.NewReader(body))
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Community-Key", key)
	if input.Action == "profile" {
		req.Header.Set("X-Community-Projection", "handle")
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		switch res.StatusCode {
		case 400, 403, 404, 429:
			writeError(w, res.StatusCode, "OpenVerse request declined")
		default:
			writeError(w, 503, "OpenVerse unavailable")
		}
		return
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || !json.Valid(data) {
		writeError(w, 503, "unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if input.Action == "profile" {
		var v struct{ Account string }
		if json.Unmarshal(data, &v) != nil || v.Account == "" {
			writeError(w, 404, "unavailable")
			return
		}
		r.SetPathValue("peer", v.Account)
		s.handlePlayerCard(w, r, tok)
		return
	}
	w.Write(data)
}
