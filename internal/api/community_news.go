package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/openpak/website/internal/store"
)

var archiveImage = regexp.MustCompile(`^[0-9]{15,22}\.(jpg|png)$`)

// A read-only archive of previously published announcements. No Discord
// credentials or expiring attachment URLs are distributed to clients.
func (s *Server) handleCommunityNews(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), tok.AccountID) {
		writeError(w, 403, "unavailable")
		return
	}
	dir := os.Getenv("COMMUNITY_NEWS_DIR")
	if dir == "" {
		writeJSON(w, 200, map[string]any{"items": []any{}})
		return
	}
	file := "news.json"
	if image := r.URL.Query().Get("image"); image != "" {
		if !archiveImage.MatchString(image) {
			http.NotFound(w, r)
			return
		}
		file = image
	}
	http.ServeFile(w, r, filepath.Join(dir, file))
}
