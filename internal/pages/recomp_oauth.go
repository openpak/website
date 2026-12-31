package pages

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/openpak/website/internal/recomp"
)

func (s *Server) recompProfile(ctx context.Context, sid string) (recomp.Profile, bool) {
	ws, err := s.DB.GetWebSession(ctx, sid)
	if err != nil {
		return recomp.Profile{}, false
	}
	me, err := s.Core.Whoami(ctx, sid)
	if err != nil || me.ID != ws.AccountID || me.Status != "active" || !me.EmailVerified || me.Handle == "" {
		return recomp.Profile{}, false
	}
	return recomp.Profile{
		ID:            me.ID,
		Handle:        me.Handle,
		DisplayName:   me.DisplayName,
		EmailVerified: me.EmailVerified,
	}, true
}

func (s *Server) isFriendMiiClient(clientID string) bool {
	if s.FriendMii == nil || clientID == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(clientID), s.FriendMii.ClientID())
}

func (s *Server) handleOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	if s.isFriendMiiClient(clientID) {
		s.handleFriendMiiAuthorize(w, r)
		return
	}
	if s.Recomp == nil {
		if s.FriendMii != nil {
			s.handleFriendMiiAuthorize(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}
	var prof recomp.Profile
	var sid, csrf string
	if v := s.viewerOf(w, r); v != nil {
		sid = v.CoreSessionID
		csrf = s.Sessions.CSRFToken(sid)
		prof, _ = s.recompProfile(r.Context(), sid)
		if r.Method == http.MethodPost && s.AuthLimit != nil && !s.AuthLimit.Allow("recomp-oauth:"+v.AccountID) {
			http.Error(w, "Too many requests", http.StatusTooManyRequests)
			return
		}
	}
	s.Recomp.Authorize(w, r, sid, csrf, prof)
}

func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	if s.AuthLimit != nil && !s.AuthLimit.Allow("oauth-token:"+clientKey(r)) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate_limited"}`))
		return
	}
	if u, _, ok := r.BasicAuth(); ok {
		if dec, err := url.QueryUnescape(u); err == nil && s.isFriendMiiClient(dec) {
			s.FriendMii.ServeToken(w, r, s.friendmiiProfile)
			return
		}
		if s.isFriendMiiClient(u) {
			s.FriendMii.ServeToken(w, r, s.friendmiiProfile)
			return
		}
	}
	if err := r.ParseForm(); err == nil {
		if s.isFriendMiiClient(r.PostFormValue("client_id")) {
			s.FriendMii.ServeToken(w, r, s.friendmiiProfile)
			return
		}
	}
	if s.Recomp != nil {
		s.Recomp.ServeToken(w, r, s.recompProfile)
		return
	}
	if s.FriendMii != nil {
		s.FriendMii.ServeToken(w, r, s.friendmiiProfile)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	if s.Recomp == nil {
		http.NotFound(w, r)
		return
	}
	if s.AuthLimit != nil && !s.AuthLimit.Allow("oauth-revoke:"+clientKey(r)) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate_limited"}`))
		return
	}
	s.Recomp.ServeRevoke(w, r)
}
