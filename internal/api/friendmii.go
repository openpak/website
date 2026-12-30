package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/store"
)

// Partner S2S and mobile routes for the FriendMii bidirectional integration
// (PRD prds/friendmii-integration-prd.md).
//
// Partner S2S (authenticated with FriendMii HMAC-SHA256 headers; not in mobile OpenAPI):
//
//	PUT    /api/partner/v1/link
//	GET    /api/partner/v1/links/{sub}/profile
//	PATCH  /api/partner/v1/links/{sub}
//	DELETE /api/partner/v1/links/{sub}
//
// Mobile API (documented in openapi/openapi.yaml):
//
//	GET    /api/v1/me/friendmii
//	DELETE /api/v1/me/friendmii
func (s *Server) registerFriendMii(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/friendmii", s.auth(s.handleMyFriendMii))
	mux.HandleFunc("DELETE /api/v1/me/friendmii", s.auth(s.handleUnlinkMyFriendMii))
	if s.FriendMii == nil {
		return
	}
	mux.HandleFunc("PUT /api/partner/v1/link", s.handlePartnerFriendMiiLink)
	mux.HandleFunc("GET /api/partner/v1/links/{sub}/profile", s.handlePartnerFriendMiiProfile)
	mux.HandleFunc("PATCH /api/partner/v1/links/{sub}", s.handlePartnerFriendMiiPatch)
	mux.HandleFunc("DELETE /api/partner/v1/links/{sub}", s.handlePartnerFriendMiiDelete)
}

func (s *Server) handleMyFriendMii(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	out := map[string]any{"configured": s.FriendMii != nil, "linked": false}
	if l, err := s.DB.FriendMiiLinkByAccount(r.Context(), tok.AccountID); err == nil {
		out["linked"] = true
		out["username"] = l.Username
		if !l.LinkedAt.IsZero() {
			out["linked_at"] = l.LinkedAt.UTC().Format(time.RFC3339)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUnlinkMyFriendMii(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	l, removed, err := s.FriendMii.RevokeAccount(r.Context(), s.DB, tok.AccountID, friendmiilink.ReasonUserUnlinked)
	if err != nil {
		s.log.Error("api: friendmii unlink", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if removed {
		_ = s.DB.AddAudit(r.Context(), tok.AccountID, "friendmii.unlink", "partner_sub="+l.PartnerSub+" (app)")
	}
	w.WriteHeader(http.StatusNoContent)
}

type partnerProfileResponse struct {
	Sub          string            `json:"sub"`
	Handle       string            `json:"handle"`
	DisplayName  string            `json:"display_name"`
	AvatarURL    string            `json:"avatar_url,omitempty"`
	Codes        map[string]string `json:"codes"`
	AddFriendURL string            `json:"add_friend_url"`
	UpdatedAt    string            `json:"updated_at"`
}

func (s *Server) verifyFriendMiiS2S(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if s.FriendMii == nil {
		http.NotFound(w, r)
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8192+1))
	if err != nil || len(raw) > 8192 {
		writeError(w, http.StatusBadRequest, "request body too large")
		return nil, false
	}
	if err := s.FriendMii.VerifyS2S(r, raw); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid partner signature")
		return nil, false
	}
	return raw, true
}

func (s *Server) friendmiiAccountEligible(ctx context.Context, acct core.Account) bool {
	if acct.ID == "" || acct.Status != "active" || acct.Handle == "" {
		return false
	}
	if !accounts.IsAdult(acct.Birthday, time.Now()) {
		return false
	}
	return !s.Supervision.SupervisedOrUnknown(ctx, acct.ID)
}

func (s *Server) buildFriendMiiProfile(ctx context.Context, link store.FriendMiiLink, acct core.Account) partnerProfileResponse {
	codes := map[string]string{}
	for _, c := range accounts.FriendCodes(ctx, s.Identity, s.Links, s.Adapter, acct.ID, "") {
		switch c.Kind {
		case accounts.CodeSwitch, accounts.Code3DS, accounts.CodeWiiU:
			if c.Code != "" {
				codes[c.Kind] = c.Code
			}
		}
	}
	issuer := s.FriendMii.Issuer()
	displayName := acct.DisplayName
	if displayName == "" {
		displayName = acct.Handle
	}
	updatedAt := link.UpdatedAt
	var avatarURL string
	if link.ShareAvatar {
		avatarURL = issuer + "/media/avatars/" + acct.ID + "/512"
		if rec, err := s.DB.GetMedia(ctx, acct.ID, "avatar"); err == nil && !rec.UpdatedAt.IsZero() {
			avatarURL += "?v=" + strconv.FormatInt(rec.UpdatedAt.UnixNano(), 10)
			if rec.UpdatedAt.After(updatedAt) {
				updatedAt = rec.UpdatedAt
			}
		}
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	return partnerProfileResponse{
		Sub:          link.PairwiseSub,
		Handle:       acct.Handle,
		DisplayName:  displayName,
		AvatarURL:    avatarURL,
		Codes:        codes,
		AddFriendURL: issuer + "/account/friends?add=" + url.QueryEscape(acct.Handle),
		UpdatedAt:    updatedAt.UTC().Format(time.RFC3339),
	}
}

func (s *Server) handlePartnerFriendMiiLink(w http.ResponseWriter, r *http.Request) {
	raw, ok := s.verifyFriendMiiS2S(w, r)
	if !ok {
		return
	}
	bearer, hasBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !hasBearer || strings.TrimSpace(bearer) == "" {
		writeError(w, http.StatusUnauthorized, "missing access token")
		return
	}
	var req struct {
		PartnerSub string `json:"partner_sub"`
		Username   string `json:"username"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !friendmiilink.ValidPartnerSub(req.PartnerSub) {
		writeError(w, http.StatusBadRequest, "invalid partner_sub")
		return
	}
	username, validName := friendmiilink.SanitizeUsername(req.Username)
	if !validName {
		writeError(w, http.StatusBadRequest, "invalid username")
		return
	}

	grant, valid := s.FriendMii.RedeemAccessToken(strings.TrimSpace(bearer))
	if !valid {
		writeError(w, http.StatusUnauthorized, "invalid or expired access token")
		return
	}
	ctx := r.Context()
	acct, err := s.Identity.GetAccount(ctx, grant.AccountID)
	if errors.Is(err, core.ErrNotFound) {
		writeError(w, http.StatusForbidden, "account is not eligible")
		return
	}
	if err != nil {
		s.log.Error("friendmii link: account", "err", err)
		writeError(w, http.StatusBadGateway, "account service unavailable")
		return
	}
	if !s.friendmiiAccountEligible(ctx, acct) {
		writeError(w, http.StatusForbidden, "account is not eligible")
		return
	}

	link := store.FriendMiiLink{
		AccountID:   grant.AccountID,
		PairwiseSub: grant.PairwiseSub,
		PartnerSub:  req.PartnerSub,
		Username:    username,
		ShareAvatar: grant.ShareAvatar,
	}
	switch err := s.DB.LinkFriendMii(ctx, link); {
	case errors.Is(err, store.ErrFriendMiiPartnerTaken):
		_ = s.DB.AddAudit(ctx, grant.AccountID, "friendmii.link.refused", "partner_sub="+req.PartnerSub+" already linked to another account")
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":   "already_linked",
			"owner":   "partner",
			"message": "This FriendMii account is already linked to another OpenPak account.",
		})
		return
	case errors.Is(err, store.ErrFriendMiiAccountTaken):
		_ = s.DB.AddAudit(ctx, grant.AccountID, "friendmii.link.refused", "account already linked to another friendmii account")
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":   "already_linked",
			"owner":   "openpak",
			"message": "This OpenPak account is already linked to another FriendMii account.",
		})
		return
	case err != nil:
		s.log.Error("friendmii link: store", "err", err)
		writeError(w, http.StatusInternalServerError, "could not store link")
		return
	}

	_ = s.DB.AddAudit(ctx, grant.AccountID, "friendmii.link", "partner_sub="+req.PartnerSub)
	stored, err := s.DB.FriendMiiLinkByAccount(ctx, grant.AccountID)
	if err == nil {
		link = stored
	}
	writePartnerProfile(w, r, s.buildFriendMiiProfile(ctx, link, acct), false)
}

func (s *Server) handlePartnerFriendMiiProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.verifyFriendMiiS2S(w, r); !ok {
		return
	}
	sub := strings.TrimSpace(r.PathValue("sub"))
	if sub == "" {
		writeError(w, http.StatusBadRequest, "missing sub")
		return
	}
	ctx := r.Context()
	link, err := s.DB.FriendMiiLinkBySub(ctx, sub)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusGone, "link revoked or not found")
		return
	}
	if err != nil {
		s.log.Error("friendmii profile: store", "err", err)
		writeError(w, http.StatusBadGateway, "link store unavailable")
		return
	}
	acct, err := s.Identity.GetAccount(ctx, link.AccountID)
	if errors.Is(err, core.ErrNotFound) {
		writeError(w, http.StatusGone, "account not active")
		return
	}
	if err != nil {
		s.log.Error("friendmii profile: account", "err", err)
		writeError(w, http.StatusBadGateway, "account service unavailable")
		return
	}
	if !s.friendmiiAccountEligible(ctx, acct) {
		writeError(w, http.StatusGone, "account not eligible")
		return
	}
	writePartnerProfile(w, r, s.buildFriendMiiProfile(ctx, link, acct), true)
}

func writePartnerProfile(w http.ResponseWriter, r *http.Request, profile partnerProfileResponse, allow304 bool) {
	// Hash stable content fields (excluding updated_at) so ETag only changes when profile data changes.
	hashable := profile
	hashable.UpdatedAt = ""
	rawHashable, _ := json.Marshal(hashable)
	sum := sha256.Sum256(rawHashable)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	if allow304 && etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func etagMatches(header, etag string) bool {
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(part)
		tag = strings.TrimPrefix(tag, "W/")
		if tag == "*" || tag == etag {
			return true
		}
	}
	return false
}

func (s *Server) handlePartnerFriendMiiPatch(w http.ResponseWriter, r *http.Request) {
	raw, ok := s.verifyFriendMiiS2S(w, r)
	if !ok {
		return
	}
	sub := strings.TrimSpace(r.PathValue("sub"))
	if sub == "" {
		writeError(w, http.StatusBadRequest, "missing sub")
		return
	}
	var req struct {
		PartnerSub string `json:"partner_sub"`
		Username   string `json:"username"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !friendmiilink.ValidPartnerSub(req.PartnerSub) {
		writeError(w, http.StatusBadRequest, "invalid partner_sub")
		return
	}
	username, validName := friendmiilink.SanitizeUsername(req.Username)
	if !validName {
		writeError(w, http.StatusBadRequest, "invalid username")
		return
	}
	switch err := s.DB.UpdateFriendMiiUsername(r.Context(), sub, req.PartnerSub, username); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "link not found")
	case errors.Is(err, store.ErrFriendMiiMismatch):
		writeError(w, http.StatusConflict, "partner_sub mismatch")
	default:
		s.log.Error("friendmii patch: store", "err", err)
		writeError(w, http.StatusInternalServerError, "could not update link")
	}
}

func (s *Server) handlePartnerFriendMiiDelete(w http.ResponseWriter, r *http.Request) {
	raw, ok := s.verifyFriendMiiS2S(w, r)
	if !ok {
		return
	}
	sub := strings.TrimSpace(r.PathValue("sub"))
	if sub == "" {
		writeError(w, http.StatusBadRequest, "missing sub")
		return
	}
	var req struct {
		PartnerSub string `json:"partner_sub"`
		Reason     string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !friendmiilink.ValidPartnerSub(req.PartnerSub) {
		writeError(w, http.StatusBadRequest, "invalid partner_sub")
		return
	}
	switch req.Reason {
	case friendmiilink.ReasonUserUnlinked, friendmiilink.ReasonAccountBanned, friendmiilink.ReasonAccountDeleted:
	default:
		writeError(w, http.StatusBadRequest, "invalid reason")
		return
	}
	l, err := s.DB.UnlinkFriendMiiBySub(r.Context(), sub, req.PartnerSub)
	switch {
	case err == nil:
		_ = s.DB.AddAudit(r.Context(), l.AccountID, "friendmii.unlink", "partner_sub="+l.PartnerSub+" reason="+req.Reason+" (partner)")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound):
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrFriendMiiMismatch):
		writeError(w, http.StatusConflict, "partner_sub mismatch")
	default:
		s.log.Error("friendmii delete: store", "err", err)
		writeError(w, http.StatusInternalServerError, "could not remove link")
	}
}

// revokeFriendMiiOnEvents listens for account_banned and account_deleted events
// from the account core and revokes any linked FriendMii account with a signed webhook.
func (s *Server) revokeFriendMiiOnEvents(ctx context.Context, page []core.Event) {
	if s.FriendMii == nil || s.DB == nil {
		return
	}
	for _, ev := range page {
		var reason string
		switch ev.Type {
		case "account_banned":
			reason = friendmiilink.ReasonAccountBanned
		case "account_deleted":
			reason = friendmiilink.ReasonAccountDeleted
		default:
			continue
		}
		if ev.AccountID == "" {
			continue
		}
		l, removed, err := s.FriendMii.RevokeAccount(ctx, s.DB, ev.AccountID, reason)
		if err != nil {
			if s.log != nil {
				s.log.Warn("friendmii: event revoke failed", "account", ev.AccountID, "reason", reason, "err", err)
			}
			continue
		}
		if removed {
			_ = s.DB.AddAudit(ctx, ev.AccountID, "friendmii.unlink", "partner_sub="+l.PartnerSub+" reason="+reason)
		}
	}
}
