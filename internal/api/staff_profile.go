package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

func (s *Server) staffModRole(ctx context.Context, tok store.APIToken) (isAdmin, isMod bool) {
	if strings.HasPrefix(tok.ID, "community-") {
		return false, false
	}
	if slices.Contains(s.AdminIDs, tok.AccountID) {
		isAdmin = true
	}
	if s.Chat != nil {
		role := strings.ToLower(strings.TrimSpace(s.Chat.CommunityRole(ctx, tok.AccountID)))
		switch role {
		case "admin":
			isAdmin = true
		case "moderator":
			isMod = true
		}
	}
	return isAdmin, isMod
}

func relationshipLabel(rel core.Relationship) string {
	switch rel {
	case core.RelFriends:
		return "friends"
	case core.RelPendingIncoming:
		return "incoming"
	case core.RelPendingOutgoing:
		return "outgoing"
	case core.RelBlockedBySelf, core.RelBlockedByOther:
		return "blocked"
	default:
		return "none"
	}
}

func highestCommunityRole(roles []string, fallback string) string {
	for _, r := range []string{"admin", "developer", "moderator"} {
		if slices.Contains(roles, r) {
			return r
		}
	}
	if fb := strings.ToLower(strings.TrimSpace(fallback)); fb != "" {
		return fb
	}
	return "member"
}

func (s *Server) buildStaffPlayerCard(ctx context.Context, viewerTok store.APIToken, peer string, isAdmin, isMod bool) (map[string]any, int, string) {
	if s.Identity == nil {
		return nil, http.StatusServiceUnavailable, "unavailable"
	}
	acct, err := s.Identity.GetAccount(ctx, peer)
	if err != nil || acct.ID == "" {
		return nil, http.StatusNotFound, "unavailable"
	}

	relState := "self"
	if peer != viewerTok.AccountID && s.Social != nil {
		if rel, e := s.Social.Relationship(ctx, viewerTok.AccountID, peer); e == nil {
			relState = relationshipLabel(rel)
		} else {
			relState = "none"
		}
	}

	type recentGame struct {
		Game    string `json:"game"`
		Network string `json:"network"`
		Minutes int64  `json:"minutes"`
	}
	recent := []recentGame{}
	var totalSeconds int64
	if s.Companion != nil {
		if activity, err := s.Companion.Activity(ctx, peer); err == nil {
			for _, t := range activity.Titles {
				totalSeconds += t.Seconds
				if t.Title == "" || len(recent) >= 8 {
					continue
				}
				recent = append(recent, recentGame{Game: t.Title, Network: t.Network, Minutes: t.Seconds / 60})
			}
		}
	}

	email := acct.Email
	displayName := acct.DisplayName
	var createdAt string
	var banReason string
	if s.Moderation != nil {
		query := peer
		if accts, err := s.Moderation.SearchAccounts(ctx, query, 10); err == nil {
			for _, a := range accts {
				if strings.EqualFold(a.ID, peer) {
					if email == "" {
						email = a.Email
					}
					if displayName == "" {
						displayName = a.DisplayName
					}
					if !a.CreatedAt.IsZero() {
						createdAt = a.CreatedAt.UTC().Format(time.RFC3339)
					}
					if banReason == "" {
						banReason = a.BanReason
					}
					break
				}
			}
		}
	}
	if s.DB != nil && banReason == "" {
		if b, err := s.DB.GetBan(ctx, peer); err == nil && b.Banned {
			banReason = b.Reason
		}
	}

	// Live presence for staff ignores invisible and game-hiding flags so
	// moderators and admins can see real session state during investigation.
	var presenceState store.CommunityPresence
	if s.DB != nil {
		if statuses, err := s.DB.CommunityStatuses(ctx, []string{peer}); err == nil {
			presenceState = statuses[peer]
		}
	}
	presenceOut := map[string]any{
		"mode":     presenceState.Mode,
		"status":   presenceState.Status(),
		"audience": presenceState.EffectiveAudience(),
		"online":   presenceState.Status() == "online" || presenceState.Status() == "away" || presenceState.Status() == "dnd",
	}
	var activeSess *core.ActiveSession
	if s.ActiveSessions != nil {
		if rows, err := s.ActiveSessions(ctx); err == nil {
			for i := range rows {
				if strings.EqualFold(rows[i].AccountID, peer) {
					activeSess = &rows[i]
					break
				}
			}
		}
	}
	var invPres *core.Presence
	if activeSess == nil && s.Invites != nil {
		if pm, err := s.Invites.Presence(ctx, []string{peer}); err == nil {
			if gp, ok := pm[peer]; ok {
				invPres = &gp
			}
		}
	}
	var titles map[string]string
	if s.DB != nil && ((activeSess != nil && activeSess.TitleID != "") || (invPres != nil && invPres.TitleID != "")) {
		titles = pages.TitleCatalogue(ctx, s.DB)
	}
	if activeSess != nil {
		presenceOut["online"] = true
		if presenceOut["status"] == "" {
			presenceOut["status"] = "online"
		}
		presenceOut["platform"] = activeSess.Namespace
		presenceOut["client"] = activeSess.Client
		if lbl := core.ClientLabel(activeSess.Namespace, activeSess.Client); lbl != "" {
			presenceOut["console"] = lbl
		}
		if activeSess.TitleID != "" {
			if name, _ := pages.FriendGame(ctx, titles, activeSess.Namespace, activeSess.TitleID); name != "" {
				presenceOut["game"] = name
			} else {
				presenceOut["game"] = activeSess.TitleID
			}
		}
		if activeSess.SinceUnix > 0 {
			presenceOut["since"] = time.Unix(activeSess.SinceUnix, 0).UTC().Format(time.RFC3339)
		}
	} else if invPres != nil {
		presenceOut["online"] = true
		if presenceOut["status"] == "" {
			presenceOut["status"] = "online"
		}
		presenceOut["platform"] = invPres.Namespace
		presenceOut["client"] = invPres.Client
		if lbl := invPres.Label(); lbl != "" {
			presenceOut["console"] = lbl
		}
		if invPres.TitleID != "" {
			if name, _ := pages.FriendGame(ctx, titles, invPres.Namespace, invPres.TitleID); name != "" {
				presenceOut["game"] = name
			} else {
				presenceOut["game"] = invPres.TitleID
			}
		}
		if !invPres.Since.IsZero() {
			presenceOut["since"] = invPres.Since.UTC().Format(time.RFC3339)
		}
	}

	linked := []map[string]string{}
	if s.Links != nil {
		for _, ns := range []string{"switch", "wiiu", "3ds", "np", "ps4", "ps5", "xbox", "xbl"} {
			if link, err := s.Links.ActiveLinkByAccount(ctx, ns, peer); err == nil {
				row := map[string]string{"namespace": ns, "link_id": link.LinkID}
				if link.PublicCode != "" {
					row["public_code"] = link.PublicCode
				}
				linked = append(linked, row)
			}
		}
	}
	if s.WFC != nil {
		if consoles, err := s.WFC.Consoles(ctx, peer); err == nil {
			for _, c := range consoles {
				linked = append(linked, map[string]string{"namespace": "wfc", "link_id": c.LinkID, "unit": c.Unit})
			}
		}
	}

	modInfo := chat.MemberModerationInfo{
		AccountID:     peer,
		Roles:         []string{},
		RecentActions: []chat.ModerationAction{},
	}
	fallbackRole := ""
	if s.Chat != nil {
		if info, ok := s.Chat.MemberModeration(ctx, peer); ok {
			modInfo = info
		} else {
			fallbackRole = s.Chat.CommunityRole(ctx, peer)
		}
	}
	targetRole := highestCommunityRole(modInfo.Roles, fallbackRole)

	var rewardsOut map[string]any
	if s.Rewards != nil {
		if sum, err := s.Rewards.AdminAccount(ctx, viewerTok.AccountID, peer); err == nil {
			rewardsOut = map[string]any{
				"balance":           sum.Balance,
				"frozen":            sum.Frozen,
				"badge_count":       sum.BadgeCount,
				"redemptions_count": sum.RedemptionsCount,
			}
			if badge := sum.Equipped["badge"]; badge != "" {
				rewardsOut["equipped_badge"] = badge
			}
		}
	}

	isSelf := strings.EqualFold(peer, viewerTok.AccountID)
	targetIsAdmin := targetRole == "admin" || slices.Contains(modInfo.Roles, "admin") || slices.Contains(s.AdminIDs, peer)
	targetIsMod := targetRole == "moderator" || slices.Contains(modInfo.Roles, "moderator")
	canAct := !isSelf && !targetIsAdmin && (isAdmin || !targetIsMod)

	viewerRole := "moderator"
	if isAdmin {
		viewerRole = "admin"
	}

	staffData := map[string]any{
		"viewer_role":            viewerRole,
		"display_name":           displayName,
		"email":                  email,
		"bio":                    acct.Bio,
		"motto":                  acct.Motto,
		"country":                acct.Country,
		"birthday":               acct.Birthday,
		"status":                 acct.Status,
		"email_verified":         acct.EmailVerified,
		"two_factor_enabled":     acct.TwoFactorEnabled,
		"created_at":             createdAt,
		"ban_reason":             banReason,
		"role":                   targetRole,
		"roles":                  modInfo.Roles,
		"total_playtime_minutes": totalSeconds / 60,
		"presence":               presenceOut,
		"linked_platforms":       linked,
		"community":              modInfo,
		"permissions": map[string]bool{
			"can_warn":         canAct,
			"can_restrict":     canAct,
			"can_restore_chat": canAct && modInfo.Restricted,
			"can_ban":          canAct && acct.Status != "banned",
			"can_unban":        canAct && acct.Status == "banned",
			"can_manage_roles": isAdmin && !isSelf && !targetIsAdmin,
		},
	}
	if !acct.EraseAfter.IsZero() {
		staffData["erase_after"] = acct.EraseAfter.UTC().Format(time.RFC3339)
	}
	if rewardsOut != nil {
		staffData["rewards"] = rewardsOut
	}

	var avatarURL any = nil
	if s.Media != nil {
		avatarURL = s.avatarURL(ctx, peer)
	}
	out := map[string]any{
		"account_id":   peer,
		"handle":       acct.Handle,
		"relationship": relState,
		"avatar_url":   avatarURL,
		"recent":       recent,
		"staff":        staffData,
	}
	return out, http.StatusOK, ""
}

func (s *Server) handleStaffPlayerCard(w http.ResponseWriter, r *http.Request, tok store.APIToken, peer string, isAdmin, isMod bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	out, code, errMsg := s.buildStaffPlayerCard(r.Context(), tok, peer, isAdmin, isMod)
	if code != http.StatusOK {
		writeError(w, code, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStaffModeratePlayer(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, peer := r.Context(), strings.TrimSpace(r.PathValue("peer"))
	if peer == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, http.StatusForbidden, "unavailable")
		return
	}
	isAdmin, isMod := s.staffModRole(ctx, tok)
	if !isAdmin && !isMod {
		writeError(w, http.StatusForbidden, "staff access required")
		return
	}

	var req struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
		Hours  int    `json:"hours"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		writeError(w, http.StatusBadRequest, "invalid moderation request")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	reason := strings.TrimSpace(req.Reason)
	if !slices.Contains([]string{"warn", "restrict", "restore", "ban", "unban"}, action) {
		writeError(w, http.StatusBadRequest, "unsupported moderation action")
		return
	}
	if strings.EqualFold(peer, tok.AccountID) {
		writeError(w, http.StatusForbidden, "cannot moderate your own account")
		return
	}

	targetModInfo, _ := s.Chat.MemberModeration(ctx, peer)
	targetRole := highestCommunityRole(targetModInfo.Roles, s.Chat.CommunityRole(ctx, peer))
	targetIsAdmin := targetRole == "admin" || slices.Contains(targetModInfo.Roles, "admin") || slices.Contains(s.AdminIDs, peer)
	targetIsMod := targetRole == "moderator" || slices.Contains(targetModInfo.Roles, "moderator")
	if targetIsAdmin || (targetIsMod && !isAdmin) {
		writeError(w, http.StatusForbidden, "insufficient permissions for target member")
		return
	}

	switch action {
	case "warn", "restrict", "restore":
		if _, status, msg, err := s.Chat.ModerateMember(ctx, tok.AccountID, peer, action, req.Hours, reason); err != nil {
			if status < 400 {
				status = http.StatusBadGateway
			}
			writeError(w, status, msg)
			return
		}
		if s.DB != nil {
			_ = s.DB.AddAudit(ctx, tok.AccountID, "community."+action, fmt.Sprintf("account=%s hours=%d reason=%q", peer, req.Hours, reason))
		}
	case "ban", "unban":
		if reason == "" {
			writeError(w, http.StatusBadRequest, "reason is required")
			return
		}
		if s.Moderation == nil {
			writeError(w, http.StatusServiceUnavailable, "moderation service is unavailable")
			return
		}
		banned := action == "ban"
		err := s.Moderation.SetBanned(ctx, peer, banned, reason, tok.AccountID)
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeError(w, http.StatusNotFound, "account not found")
			return
		case err != nil:
			if s.log != nil {
				s.log.Error("api staff moderate: set banned", "account", peer, "err", err)
			}
			writeError(w, http.StatusBadGateway, "account service refused change")
			return
		}
		if s.DB != nil {
			_ = s.DB.RecordBan(ctx, store.Ban{AccountID: peer, Banned: banned, Reason: reason, Actor: tok.AccountID})
			if banned {
				_ = s.DB.DeleteWebSessionsForAccount(ctx, peer)
				_ = s.DB.RevokeAPITokensForAccount(ctx, peer)
			}
			_ = s.DB.AddAudit(ctx, tok.AccountID, "account."+action, fmt.Sprintf("account=%s reason=%q", peer, reason))
		}
	}

	out, code, errMsg := s.buildStaffPlayerCard(ctx, tok, peer, isAdmin, isMod)
	if code != http.StatusOK {
		writeError(w, code, errMsg)
		return
	}
	out["ok"] = true
	out["action"] = action
	writeJSON(w, http.StatusOK, out)
}
