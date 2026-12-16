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
	if err != nil || a.ID != ws.AccountID || a.Status != "active" || a.Handle == "" {
		return sso.Profile{}, false
	}
	handle, err := s.FluxerHandle(ctx, a.ID)
	if err != nil || handle == "" || handle != a.Handle {
		return sso.Profile{}, false
	}
	return sso.Profile{ID: a.ID, Handle: handle}, true
}

func (s *Server) handleOIDC(w http.ResponseWriter, r *http.Request) {
	s.authorizeCommunity(s.OIDC, w, r)
}

func (s *Server) authorizeCommunity(provider *sso.Provider, w http.ResponseWriter, r *http.Request) {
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
	provider.Authorize(w, r, sid, csrf, a)
}
