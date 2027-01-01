package pages

import (
	"context"
	"net/http"

	"github.com/openpak/website/internal/sso"
)

// Recheck the website session and current Community policy on each exchange.
func (s *Server) oidcProfile(ctx context.Context, sid string) (sso.Profile, bool) {
	ws, err := s.DB.GetWebSession(ctx, sid)
	if err != nil || s.CommunityMember == nil || !s.CommunityMember(ws.AccountID) {
		return sso.Profile{}, false
	}
	a, err := s.Core.Whoami(ctx, sid)
	if err != nil || a.ID != ws.AccountID || a.Status != "active" || a.Handle == "" || !s.PakkaEligible(ctx, a.ID) {
		return sso.Profile{}, false
	}
	return sso.Profile{ID: a.ID, Handle: a.Handle}, true
}

func (s *Server) handleOIDC(w http.ResponseWriter, r *http.Request) {
	var a sso.Profile
	var sid, csrf string
	if v := s.viewerOf(w, r); v != nil {
		sid = v.CoreSessionID
		csrf = s.Sessions.CSRFToken(sid)
		a, _ = s.oidcProfile(r.Context(), sid)
		if r.Method == http.MethodPost && s.AuthLimit != nil && !s.AuthLimit.Allow("oidc:"+v.AccountID) {
			http.Error(w, "Too many requests", 429)
			return
		}
	}
	s.OIDC.Authorize(w, r, sid, csrf, a)
}

// FluxerBridge uses the same session and eligibility checks as web sign-in.
func (s *Server) FluxerBridge(home sso.HomeDirectory) *sso.NativeBridge {
	return (&sso.NativeBridge{SwitchLinks: s.Links, Provider: s.OIDC, Home: home, Eligible: s.FluxerHandle, SwitchProfile: s.Adapter.CommunityProfile, SwitchEligibility: s.fluxerEligibility, SwitchTheme: func(ctx context.Context, accountID string) any {
		if t := s.ConsoleEquippedThemeTokens(ctx, accountID); t != nil {
			return t
		}
		return nil
	}, RecentPictures: s.recentCommunityPictures, SetPicture: s.setCommunityPicture, PresetPNG: communityPreset}).WithExchange(s.oidcProfile)
}
