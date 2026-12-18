package api

import (
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
	"net/http"
)

// Resolve on each tap. A cached friend list, shared channel, open DM or
// matching display name grants no access to the private account projection.
func (s *Server) handleFriendProfile(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, viewer, peer := r.Context(), tok.AccountID, r.PathValue("peer")
	if isAdmin, isMod := s.staffModRole(ctx, tok); (isAdmin || isMod) && peer != "" {
		s.handleStaffPlayerCard(w, r, tok, peer, isAdmin, isMod)
		return
	}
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
	out := map[string]any{"relationship": "friends", "account_id": peer, "handle": acct.Handle, "avatar_url": s.avatarURL(ctx, peer)}
	statuses, statusErr := s.DB.CommunityStatuses(ctx, []string{peer})
	if statusErr == nil && statuses[peer].Status() != "invisible" && s.Chat != nil && s.Chat.CommunityEligible != nil && s.Companion != nil && s.Chat.CommunityEligible(ctx, viewer) && s.Chat.CommunityEligible(ctx, peer) {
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

// A public handle is a friend-request address. Gameplay and messaging still
// require the independent, current friend check in handleFriendProfile.
func (s *Server) handlePlayerCard(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, peer := r.Context(), r.PathValue("peer")
	if peer == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, 403, "unavailable")
		return
	}
	if isAdmin, isMod := s.staffModRole(ctx, tok); isAdmin || isMod {
		s.handleStaffPlayerCard(w, r, tok, peer, isAdmin, isMod)
		return
	}
	state := "self"
	if peer != tok.AccountID {
		rel, e := s.Social.Relationship(ctx, tok.AccountID, peer)
		if e != nil {
			writeError(w, 503, "unavailable")
			return
		}
		switch rel {
		case core.RelFriends:
			s.handleFriendProfile(w, r, tok)
			return
		case core.RelNone:
			state = "none"
		case core.RelPendingIncoming:
			state = "incoming"
		case core.RelPendingOutgoing:
			state = "outgoing"
		default:
			writeError(w, 404, "unavailable")
			return
		}
	}
	account, e := s.Identity.GetAccount(ctx, peer)
	if e != nil || account.Status != "active" || account.ID != peer {
		writeError(w, 404, "unavailable")
		return
	}
	out := map[string]any{"handle": account.Handle, "relationship": state, "avatar_url": s.avatarURL(ctx, peer)}
	if state == "incoming" || state == "outgoing" {
		out["account_id"] = peer
	}
	writeJSON(w, 200, out)
}
