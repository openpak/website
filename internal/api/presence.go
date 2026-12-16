package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/lobbies"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

func (s *Server) handlePresence(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), tok.AccountID) {
		writeError(w, 403, "Community unavailable")
		return
	}
	var input struct {
		Mode         string
		Idle, Roster bool
		Audience     string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || !slices.Contains([]string{"", "friends", "community", "nobody"}, input.Audience) || !slices.Contains([]string{"", "online", "away", "dnd", "invisible"}, input.Mode) {
		writeError(w, 400, "unknown status")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	role := s.Chat.CommunityRole(ctx, tok.AccountID)
	p, e := s.DB.SetCommunityPresence(r.Context(), tok.AccountID, input.Mode, input.Idle, store.PresenceOptions{Role: role, Audience: input.Audience})
	if e != nil {
		writeError(w, 503, "status unavailable")
		return
	}
	out := map[string]any{"mode": p.Mode, "status": p.Status(), "audience": p.Audience}
	if input.Roster {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		out["members"] = s.communityMembers(ctx, tok.AccountID)
	}
	writeJSON(w, 200, out)
}

func (s *Server) communityMembers(ctx context.Context, viewer string) []map[string]string {
	ids, err := s.DB.ActiveCommunity(ctx)
	if err != nil {
		return nil
	}
	states, err := s.DB.CommunityStatuses(ctx, ids)
	if err != nil {
		return nil
	}
	members := []map[string]string{}
	var playing []string
	for _, id := range ids {
		p := states[id]
		status := p.Status()
		if status == "" || status == "invisible" || !s.Chat.CommunityEligible(ctx, id) {
			continue
		}
		friend := viewer == id
		if !friend {
			rel, e := s.Social.Relationship(ctx, viewer, id)
			if e != nil || rel == core.RelBlockedByOther || rel == core.RelBlockedBySelf {
				continue
			}
			friend = rel == core.RelFriends
		}
		acct, e := s.Identity.GetAccount(ctx, id)
		if e != nil || acct.Status != "active" || acct.ID != id || acct.Handle == "" {
			continue
		}
		row := map[string]string{"account_id": id, "handle": acct.Handle, "avatar_url": s.avatarURL(ctx, id), "role": p.Role, "status": status}
		members = append(members, row)
		if p.CanShowGame() && (friend || p.Audience == "community") {
			playing = append(playing, id)
		}
	}
	if len(playing) > 0 {
		if games, e := s.Invites.Presence(ctx, playing); e == nil && len(games) > 0 {
			visible := map[string]core.Presence{}
			for _, id := range playing {
				visible[id] = games[id]
			}
			activity := lobbies.Activity(ctx, visible)
			titles := pages.TitleCatalogue(ctx, s.DB)
			for _, m := range members {
				if g, ok := games[m["account_id"]]; ok && slices.Contains(playing, m["account_id"]) {
					if name, _ := pages.FriendGame(ctx, titles, g.Namespace, g.TitleID); name != "" {
						m["game"] = name
						m["game_activity"] = activity[m["account_id"]]
					}
				}
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return members
}
