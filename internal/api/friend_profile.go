package api

import (
	"github.com/openpak/website/internal/store"
	"net/http"
)

// Resolve on each tap. A cached friend list, shared channel, open DM or
// matching display name grants no access to the private account projection.
func (s *Server) handleFriendProfile(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, viewer, peer := r.Context(), tok.AccountID, r.PathValue("peer")
	allowed := func() bool { return peer != "" && peer != viewer && s.Social.CanMessage(ctx, viewer, peer) == nil }
	if !allowed() {
		writeError(w, 404, "unavailable")
		return
	}
	acct, err := s.Identity.GetAccount(ctx, peer)
	if err != nil || acct.Status != "active" {
		writeError(w, 404, "unavailable")
		return
	}
	type recentGame struct {
		Game    string `json:"game"`
		Network string `json:"network"`
		Minutes int64  `json:"minutes"`
	}
	out := map[string]any{"handle": acct.Handle, "avatar_url": s.avatarURL(ctx, peer)}
	statuses, statusErr := s.DB.CommunityStatuses(ctx, []string{peer})
	if statusErr == nil && statuses[peer] != "invisible" && s.Chat != nil && s.Chat.CommunityEligible != nil && s.Companion != nil && s.Chat.CommunityEligible(ctx, viewer) && s.Chat.CommunityEligible(ctx, peer) {
		if activity, err := s.Companion.Activity(ctx, peer); err == nil {
			titles := []recentGame{}
			for _, t := range activity.Titles {
				if t.Title == "" {
					continue
				}
				titles = append(titles, recentGame{t.Title, t.Network, t.Seconds / 60})
				if len(titles) == 5 {
					break
				}
			}
			out["recent"] = titles
		}
	}
	if !allowed() {
		writeError(w, 404, "unavailable")
		return
	}
	writeJSON(w, 200, out)
}
