package pages

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/i18n"
)

// FriendMii bidirectional account linking (PRD prds/friendmii-integration-prd.md):
//
//	GET  /oauth/jwks                RS256 public keys for verifying partner ID tokens
//	GET  /oauth/authorize           FriendMii OAuth 2.0 consent page
//	POST /oauth/authorize           Approves consent and redirects with single-use code
//	POST /oauth/token               Server-to-server code exchange (PKCE S256)
//	POST /account/link/friendmii    CSRF-checked; redirects to FriendMii start handoff
//	POST /account/link/friendmii/revoke  CSRF-checked; unlinks and enqueues link.revoked webhook

type friendmiiRow struct {
	Configured bool
	Linked     bool
	Username   string
	Msg        string
	MsgOK      bool
}

func (s *Server) registerFriendMii(mux *http.ServeMux) {
	mux.HandleFunc("POST /account/link/friendmii", s.handleFriendMiiStart)
	mux.HandleFunc("POST /account/link/friendmii/revoke", s.handleFriendMiiRevoke)
	if s.FriendMii != nil {
		mux.HandleFunc("GET /oauth/jwks", s.FriendMii.ServeJWKS)
	}
	if s.FriendMii != nil || s.Recomp != nil {
		mux.HandleFunc("GET /oauth/authorize", s.handleOAuthAuthorize)
		mux.HandleFunc("POST /oauth/authorize", s.handleOAuthAuthorize)
		mux.HandleFunc("POST /oauth/token", s.handleOAuthToken)
	}
	if s.Recomp != nil {
		mux.HandleFunc("POST /oauth/revoke", s.handleOAuthRevoke)
	}
}

func (s *Server) friendmiiView(r *http.Request, accountID, lang string) friendmiiRow {
	row := friendmiiRow{Configured: s.FriendMii != nil}
	if l, err := s.DB.FriendMiiLinkByAccount(r.Context(), accountID); err == nil {
		row.Linked, row.Username = true, l.Username
	}
	if r.URL.Query().Get("linked") == "friendmii" {
		row.Msg, row.MsgOK = i18n.T(lang, "friendmii.ok"), true
		return row
	}
	switch r.URL.Query().Get("fm") {
	case "linked":
		row.Msg, row.MsgOK = i18n.T(lang, "friendmii.ok"), true
	case "unlinked":
		row.Msg, row.MsgOK = i18n.T(lang, "friendmii.removed"), true
	case "failed":
		row.Msg = i18n.T(lang, "friendmii.failed")
	}
	return row
}

// friendmiiProfile re-checks the OpenPak web session and external social eligibility
// (active, verified email, handle set, adult and unsupervised).
func (s *Server) friendmiiProfile(ctx context.Context, sid string) (friendmiilink.Profile, bool) {
	ws, err := s.DB.GetWebSession(ctx, sid)
	if err != nil {
		return friendmiilink.Profile{}, false
	}
	me, err := s.Core.Whoami(ctx, sid)
	if err != nil || me.ID != ws.AccountID || me.Status != "active" || !me.EmailVerified || me.Handle == "" {
		return friendmiilink.Profile{}, false
	}
	if !s.PakkaEligible(ctx, me.ID) {
		return friendmiilink.Profile{}, false
	}
	return friendmiilink.Profile{ID: me.ID, Handle: me.Handle}, true
}

func (s *Server) handleFriendMiiAuthorize(w http.ResponseWriter, r *http.Request) {
	if s.FriendMii == nil {
		http.NotFound(w, r)
		return
	}
	var prof friendmiilink.Profile
	var sid, csrf string
	if v := s.viewerOf(w, r); v != nil {
		sid = v.CoreSessionID
		csrf = s.Sessions.CSRFToken(sid)
		prof, _ = s.friendmiiProfile(r.Context(), sid)
		if r.Method == http.MethodPost && s.AuthLimit != nil && !s.AuthLimit.Allow("friendmii-oauth:"+v.AccountID) {
			http.Error(w, "Too many requests", http.StatusTooManyRequests)
			return
		}
	}
	s.FriendMii.Authorize(w, r, sid, csrf, prof)
}

func (s *Server) handleFriendMiiToken(w http.ResponseWriter, r *http.Request) {
	if s.FriendMii == nil {
		http.NotFound(w, r)
		return
	}
	if s.AuthLimit != nil && !s.AuthLimit.Allow("friendmii-token:"+clientKey(r)) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate_limited"}`))
		return
	}
	s.FriendMii.ServeToken(w, r, s.friendmiiProfile)
}

func friendmiiBack(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, "/account?fm="+url.QueryEscape(code)+"#friendmii", http.StatusSeeOther)
}

func (s *Server) handleFriendMiiStart(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if s.FriendMii == nil {
		http.Error(w, "FriendMii linking is not available", http.StatusServiceUnavailable)
		return
	}
	if _, eligible := s.friendmiiProfile(r.Context(), v.CoreSessionID); !eligible {
		http.Error(w, "An eligible OpenPak account with a handle is required.", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.FriendMii.StartLinkURL(), http.StatusSeeOther)
}

func (s *Server) handleFriendMiiRevoke(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	l, removed, err := s.FriendMii.RevokeAccount(r.Context(), s.DB, v.AccountID, friendmiilink.ReasonUserUnlinked)
	if err != nil {
		s.log.Error("friendmii unlink", "err", err)
		friendmiiBack(w, r, "failed")
		return
	}
	if removed {
		_ = s.DB.AddAudit(r.Context(), v.AccountID, "friendmii.unlink",
			"partner_sub="+l.PartnerSub+" after "+time.Since(l.LinkedAt).Round(time.Second).String())
	}
	friendmiiBack(w, r, "unlinked")
}
