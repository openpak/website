package api

// OpenPak Recomp & Native-Port API (/api/recomp/v1/*) and admin registration
// routes (PRD prds/recomp-integration-prd.md).
//
// Registered third-party recomp projects authenticate players via OAuth 2.0 +
// PKCE on /oauth/authorize and /oauth/token, then call these endpoints to fetch
// server addresses, TLS SPKI pins, Switch BAAS id_tokens, friends, presence,
// BCAT data, and service health.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/recomp"
	"github.com/openpak/website/internal/store"
)

func (s *Server) registerRecomp(mux *http.ServeMux) {
	// Public discovery & health (no bearer required).
	mux.HandleFunc("GET /api/recomp/v1/endpoints", s.handleRecompEndpoints)
	mux.HandleFunc("GET /api/recomp/v1/tls-pins", s.handleRecompTLSPins)
	mux.HandleFunc("GET /api/recomp/v1/status", s.handleRecompStatus)
	mux.HandleFunc("GET /api/recomp/v1/clients", s.handleRecompClientsPublic)
	mux.HandleFunc("GET /api/recomp/v1/bcat/{title}", s.handleRecompBCATManifest)
	mux.HandleFunc("GET /api/recomp/v1/bcat/{title}/{path...}", s.handleRecompBCATFile)

	// Authenticated recomp client routes (OAuth 2.0 PKCE bearer from registered client_id).
	mux.HandleFunc("GET /api/recomp/v1/me", s.recompAuth("identity", s.handleRecompMe))
	mux.HandleFunc("POST /api/recomp/v1/switch/id-token", s.recompAuth("game:switch", s.handleRecompSwitchIDToken))
	mux.HandleFunc("GET /api/recomp/v1/friends", s.recompAuth("friends", s.handleRecompFriends))
	mux.HandleFunc("POST /api/recomp/v1/friends/request", s.recompAuth("friends", s.handleRecompFriendRequest))
	mux.HandleFunc("POST /api/recomp/v1/friends/accept", s.recompAuth("friends", s.handleRecompFriendAccept))
	mux.HandleFunc("POST /api/recomp/v1/friends/decline", s.recompAuth("friends", s.handleRecompFriendDecline))
	mux.HandleFunc("POST /api/recomp/v1/friends/remove", s.recompAuth("friends", s.handleRecompFriendRemove))
	mux.HandleFunc("POST /api/recomp/v1/presence", s.recompAuth("presence", s.handleRecompPresence))

	// Admin client registration & title linking (WEBSITE_CATALOG_KEY or admin session + CSRF).
	mux.HandleFunc("GET /api/recomp/v1/admin/clients", s.catalogWriter(s.handleAdminListRecompClients))
	mux.HandleFunc("POST /api/recomp/v1/admin/clients", s.catalogWriter(s.handleAdminUpsertRecompClient))
	mux.HandleFunc("PATCH /api/recomp/v1/admin/clients/{id}/status", s.catalogWriter(s.handleAdminSetRecompStatus))
	mux.HandleFunc("POST /api/recomp/v1/admin/titles", s.catalogWriter(s.handleAdminUpsertTitleRecomp))
	mux.HandleFunc("DELETE /api/recomp/v1/admin/titles/{request_id}/{client_id}", s.catalogWriter(s.handleAdminDeleteTitleRecomp))
}

func (s *Server) recompAuth(requiredScope string, next func(http.ResponseWriter, *http.Request, store.RecompOAuthToken, store.RecompClient, core.Account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s.Recomp == nil {
			writeError(w, http.StatusServiceUnavailable, "recomp API not configured")
			return
		}
		raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if raw == "" || raw == r.Header.Get("Authorization") {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		tok, client, err := s.Recomp.Authenticate(r.Context(), raw, requiredScope)
		if err != nil {
			switch {
			case errors.Is(err, recomp.ErrInsufficientScope):
				writeError(w, http.StatusForbidden, "insufficient_scope")
			case errors.Is(err, recomp.ErrClientSuspended):
				writeError(w, http.StatusForbidden, "client_suspended")
			default:
				writeError(w, http.StatusUnauthorized, "invalid or expired token")
			}
			return
		}
		if s.PerToken != nil && !s.PerToken.Allow("recomp:"+tok.ID) {
			writeError(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		me, err := s.Core.Whoami(r.Context(), tok.CoreSessionID)
		if err != nil || me.ID != tok.AccountID {
			_ = s.DB.RevokeRecompOAuthTokenFamily(r.Context(), tok.Family)
			writeError(w, http.StatusUnauthorized, "session expired")
			return
		}
		if me.Status != "active" {
			_ = s.DB.RevokeRecompOAuthTokenFamily(r.Context(), tok.Family)
			writeError(w, http.StatusForbidden, "account suspended")
			return
		}
		if !me.EmailVerified {
			writeError(w, http.StatusForbidden, "verify your email to play online")
			return
		}
		next(w, r, tok, client, me)
	}
}

func resolveRecompOS(r *http.Request, bodyOS string, client store.RecompClient) (string, bool) {
	raw := strings.TrimSpace(bodyOS)
	if raw != "" {
		o := recomp.ParseOS(raw)
		if o == "" {
			return "", false
		}
		if len(client.OSes) > 0 && !slices.Contains(client.OSes, o) {
			return "", false
		}
		return o, true
	}
	hdr := recomp.ParseClientHeaderOS(r.Header.Get("X-OpenPak-Client"))
	if hdr != "" && len(client.OSes) > 0 && !slices.Contains(client.OSes, hdr) {
		return "", false
	}
	return hdr, true
}

// GET /api/recomp/v1/endpoints — canonical server & NAT-check targets for DNS redirection.
func (s *Server) handleRecompEndpoints(w http.ResponseWriter, r *http.Request) {
	serverHost := strings.TrimSpace(os.Getenv("RECOMP_SWITCH_SERVER"))
	if serverHost == "" {
		serverHost = "switch.openpak.org"
	}
	natHost := strings.TrimSpace(os.Getenv("RECOMP_SWITCH_NAT"))
	if natHost == "" {
		// Canonical secondary nn-nncs host from netprofile/platforms.yml (distinct IP from switch.openpak.org).
		natHost = "145.241.228.207"
	}
	resp := map[string]any{
		"switch": map[string]any{
			"server":    serverHost,
			"nat":       natHost,
			"server_v6": strings.TrimSpace(os.Getenv("RECOMP_SWITCH_SERVER_V6")),
			"nat_v6":    strings.TrimSpace(os.Getenv("RECOMP_SWITCH_NAT_V6")),
			"domains":   []string{"nintendo.net", "nintendo.com", "nintendowifi.net", "nintendo.co.jp"},
		},
		"oauth": map[string]any{
			"authorize": "/oauth/authorize",
			"token":     "/oauth/token",
			"revoke":    "/oauth/revoke",
		},
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/recomp/v1/tls-pins — SPKI SHA-256 base64 pins for game-server certificates.
func (s *Server) handleRecompTLSPins(w http.ResponseWriter, r *http.Request) {
	seen := map[string]bool{}
	pins := []string{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		pins = append(pins, p)
	}
	for _, raw := range strings.Split(os.Getenv("RECOMP_TLS_PINS"), ",") {
		add(raw)
	}
	if s.Adapter != nil {
		if adapterPins, err := s.Adapter.TLSPins(r.Context()); err == nil {
			for _, p := range adapterPins {
				add(p)
			}
		}
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, map[string]any{
		"pins":       pins,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	})
}

// GET /api/recomp/v1/status — service status for in-game Online status screens.
func (s *Server) handleRecompStatus(w http.ResponseWriter, r *http.Request) {
	overall := "operational"
	services := []map[string]any{}
	if s.Invites != nil {
		_, _, total, err := s.Invites.PlayerCounts(r.Context())
		if err != nil {
			overall = "degraded"
			services = append(services, map[string]any{"name": "Account & Presence", "state": "degraded"})
		} else {
			services = append(services, map[string]any{"name": "Account & Presence", "state": "operational", "players_online": total})
		}
	}
	if s.Adapter != nil {
		services = append(services, map[string]any{"name": "Switch Online Services", "state": "operational"})
	}
	if s.BCAT != nil {
		services = append(services, map[string]any{"name": "Event Delivery (BCAT)", "state": "operational"})
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	writeJSON(w, http.StatusOK, map[string]any{
		"overall":  overall,
		"services": services,
	})
}

// GET /api/recomp/v1/clients — public list of active registered recomp clients.
func (s *Server) handleRecompClientsPublic(w http.ResponseWriter, r *http.Request) {
	all, err := s.DB.ListRecompClients(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list recomp clients")
		return
	}
	out := make([]map[string]any, 0, len(all))
	for _, c := range all {
		if c.Status != "active" {
			continue
		}
		out = append(out, map[string]any{
			"client_id":    c.ClientID,
			"slug":         c.Slug,
			"display_name": c.DisplayName,
			"compat_label": c.CompatLabel(),
			"repo_url":     c.RepoURL,
			"oses":         c.OSes,
		})
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{"clients": out})
}

// GET /api/recomp/v1/me — OpenPak account + linked Switch identity (auto-provisions on first sight).
func (s *Server) handleRecompMe(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, client store.RecompClient, me core.Account) {
	resp := map[string]any{
		"account_id":     me.ID,
		"handle":         me.Handle,
		"display_name":   me.DisplayName,
		"email_verified": me.EmailVerified,
		"client":         client.Slug,
		"client_name":    client.DisplayName,
	}
	if s.Adapter != nil {
		sw, err := s.Adapter.Emulator(r.Context(), me.ID)
		if err != nil {
			s.log.Error("recomp me: switch adapter", "err", err)
			writeError(w, http.StatusBadGateway, "switch identity unavailable")
			return
		}
		resp["pid"] = sw["pid"]
		resp["baas_id"] = sw["baas_user_id"]
		resp["friend_code"] = sw["friend_code"]
		resp["username"] = sw["username"]
		resp["country"] = sw["country"]
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/recomp/v1/switch/id-token — mints a 1-hour Switch BAAS id_token for game servers.
func (s *Server) handleRecompSwitchIDToken(w http.ResponseWriter, r *http.Request, tok store.RecompOAuthToken, client store.RecompClient, me core.Account) {
	if s.Adapter == nil {
		writeError(w, http.StatusServiceUnavailable, "switch adapter not configured")
		return
	}
	if s.Auth != nil && !s.Auth.Allow("recomp-idtok:"+me.ID) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var in struct {
		TitleID string `json:"title_id"`
		OS      string `json:"os"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
	}
	osName, ok := resolveRecompOS(r, in.OS, client)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid or unsupported os for this client")
		return
	}
	res, err := s.Adapter.RecompIDToken(r.Context(), me.ID, strings.TrimSpace(in.TitleID), client.Slug, osName)
	if err != nil {
		s.log.Error("recomp switch id-token", "client", client.Slug, "err", err)
		writeError(w, http.StatusBadGateway, "could not mint game token")
		return
	}
	res["client"] = client.Slug
	res["os"] = osName
	res["token_id"] = tok.ID
	writeJSON(w, http.StatusOK, res)
}

// GET /api/recomp/v1/friends — Switch friend list + pending incoming/outgoing requests.
func (s *Server) handleRecompFriends(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, _ store.RecompClient, me core.Account) {
	if s.Adapter == nil {
		writeError(w, http.StatusServiceUnavailable, "switch adapter not configured")
		return
	}
	sw, err := s.Adapter.Emulator(r.Context(), me.ID)
	if err != nil {
		s.log.Error("recomp friends: switch adapter", "err", err)
		writeError(w, http.StatusBadGateway, "friends unavailable")
		return
	}
	incoming := sw["requests"]
	if incoming == nil {
		incoming = []any{}
	}
	friends := sw["friends"]
	if friends == nil {
		friends = []any{}
	}
	outgoing := []map[string]any{}
	if s.Social != nil {
		if outReqs, err := s.Social.ListOutgoing(r.Context(), me.ID); err == nil {
			for _, req := range outReqs {
				outgoing = append(outgoing, map[string]any{
					"account_id":   req.AccountID,
					"display_name": req.DisplayName,
					"handle":       req.Handle,
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"friends":  friends,
		"incoming": incoming,
		"outgoing": outgoing,
	})
}

func (s *Server) handleRecompFriendAction(w http.ResponseWriter, r *http.Request, me core.Account, action string) {
	if s.Adapter == nil {
		writeError(w, http.StatusServiceUnavailable, "switch adapter not configured")
		return
	}
	var in struct {
		PID        uint64 `json:"pid"`
		FriendCode string `json:"friend_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.PID == 0 && strings.TrimSpace(in.FriendCode) == "" {
		writeError(w, http.StatusBadRequest, "pid or friend_code required")
		return
	}
	// Resolve friend_code -> pid for accept/decline/remove via Switch emulator endpoint when pid omitted.
	pid := in.PID
	if pid == 0 && action != "request" && in.FriendCode != "" {
		if sw, err := s.Adapter.Emulator(r.Context(), me.ID); err == nil {
			code := strings.ToUpper(strings.TrimSpace(in.FriendCode))
			for _, listKey := range []string{"friends", "requests"} {
				if arr, ok := sw[listKey].([]any); ok {
					for _, raw := range arr {
						if m, ok := raw.(map[string]any); ok {
							if strings.EqualFold(strField(m, "friend_code"), code) {
								if f, ok := m["pid"].(float64); ok && f > 0 {
									pid = uint64(f)
									break
								}
							}
						}
					}
				}
				if pid != 0 {
					break
				}
			}
		}
	}
	adapterAction := action
	if action == "remove" {
		adapterAction = "decline"
	}
	if err := s.Adapter.EmulatorFriend(r.Context(), me.ID, adapterAction, pid, strings.TrimSpace(in.FriendCode)); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func strField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func (s *Server) handleRecompFriendRequest(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, _ store.RecompClient, me core.Account) {
	s.handleRecompFriendAction(w, r, me, "request")
}
func (s *Server) handleRecompFriendAccept(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, _ store.RecompClient, me core.Account) {
	s.handleRecompFriendAction(w, r, me, "accept")
}
func (s *Server) handleRecompFriendDecline(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, _ store.RecompClient, me core.Account) {
	s.handleRecompFriendAction(w, r, me, "decline")
}
func (s *Server) handleRecompFriendRemove(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, _ store.RecompClient, me core.Account) {
	s.handleRecompFriendAction(w, r, me, "remove")
}

// POST /api/recomp/v1/presence — publishes recomp presence with server-bound client slug and OS.
func (s *Server) handleRecompPresence(w http.ResponseWriter, r *http.Request, _ store.RecompOAuthToken, client store.RecompClient, me core.Account) {
	if s.Adapter == nil {
		writeError(w, http.StatusServiceUnavailable, "switch adapter not configured")
		return
	}
	var in struct {
		Namespace string `json:"namespace"`
		TitleID   string `json:"title_id"`
		State     string `json:"state"` // online | online_play | playing | offline
		Status    *int   `json:"status"` // optional numeric compat: 0 offline, 1 online, 2 online_play
		OS        string `json:"os"`
		AppDetail string `json:"app_detail"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ns := strings.ToLower(strings.TrimSpace(in.Namespace))
	if ns == "" {
		ns = "switch"
	}
	if ns != "switch" {
		writeError(w, http.StatusBadRequest, "only switch namespace is supported currently")
		return
	}
	osName, ok := resolveRecompOS(r, in.OS, client)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid or unsupported os for this client")
		return
	}
	state := strings.ToLower(strings.TrimSpace(in.State))
	if state == "" && in.Status != nil {
		switch *in.Status {
		case 0:
			state = "offline"
		case 1:
			state = "online"
		case 2:
			state = "online_play"
		}
	}
	var baasState string
	switch state {
	case "offline":
		baasState = "OFFLINE"
	case "online":
		if strings.TrimSpace(in.TitleID) != "" {
			baasState = "PLAYING"
		} else {
			baasState = "ONLINE"
		}
	case "online_play", "playing":
		baasState = "PLAYING"
	default:
		writeError(w, http.StatusBadRequest, "state must be online, online_play, playing, or offline")
		return
	}
	if err := s.Adapter.RecompPresence(r.Context(), me.ID, client.Slug, osName, baasState, strings.TrimSpace(in.TitleID), strings.TrimSpace(in.AppDetail)); err != nil {
		s.log.Error("recomp presence", "client", client.Slug, "err", err)
		writeError(w, http.StatusBadGateway, "presence update failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"client": client.Slug,
		"label":  client.DisplayName,
		"os":     osName,
	})
}

func (s *Server) proxyRecompBCAT(w http.ResponseWriter, r *http.Request, targetPath string) {
	if s.BCAT == nil {
		writeError(w, http.StatusServiceUnavailable, "BCAT delivery is not configured")
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL = &url.URL{
		Path:     targetPath,
		RawQuery: r.URL.RawQuery,
	}
	s.BCAT.ServeHTTP(w, r2)
}

func (s *Server) handleRecompBCATManifest(w http.ResponseWriter, r *http.Request) {
	title := strings.ToLower(strings.TrimSpace(r.PathValue("title")))
	s.proxyRecompBCAT(w, r, "/api/emulator/v1/bcat/titles/"+title)
}

func (s *Server) handleRecompBCATFile(w http.ResponseWriter, r *http.Request) {
	title := strings.ToLower(strings.TrimSpace(r.PathValue("title")))
	path := strings.TrimPrefix(r.PathValue("path"), "/")
	s.proxyRecompBCAT(w, r, "/api/emulator/v1/bcat/titles/"+title+"/files/"+path)
}

// --- Admin client registration & title linking ---

func (s *Server) handleAdminListRecompClients(w http.ResponseWriter, r *http.Request, _ string) {
	clients, err := s.DB.ListRecompClients(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list clients")
		return
	}
	links, err := s.DB.ListTitleRecomps(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list title links")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": clients, "title_links": links})
}

func (s *Server) handleAdminUpsertRecompClient(w http.ResponseWriter, r *http.Request, actor string) {
	var in struct {
		ClientID        string   `json:"client_id"`
		Slug            string   `json:"slug"`
		DisplayName     string   `json:"display_name"`
		RepoURL         string   `json:"repo_url"`
		RedirectSchemes []string `json:"redirect_schemes"`
		AllowedScopes   []string `json:"allowed_scopes"`
		OSes            []string `json:"oses"`
		Status          string   `json:"status"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	saved, err := s.DB.UpsertRecompClient(r.Context(), store.RecompClient{
		ClientID:        in.ClientID,
		Slug:            in.Slug,
		DisplayName:     in.DisplayName,
		RepoURL:         in.RepoURL,
		RedirectSchemes: in.RedirectSchemes,
		AllowedScopes:   in.AllowedScopes,
		OSes:            in.OSes,
		Status:          in.Status,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not save recomp client")
		return
	}
	_ = s.DB.AddAudit(r.Context(), actor, "recomp.client.upsert", saved.ClientID+" ("+saved.DisplayName+")")
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleAdminSetRecompStatus(w http.ResponseWriter, r *http.Request, actor string) {
	id := strings.TrimSpace(r.PathValue("id"))
	var in struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.DB.SetRecompClientStatus(r.Context(), id, in.Status); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not update status")
		return
	}
	_ = s.DB.AddAudit(r.Context(), actor, "recomp.client.status", id+"="+in.Status)
	writeJSON(w, http.StatusOK, map[string]any{"client_id": id, "status": in.Status})
}

func (s *Server) handleAdminUpsertTitleRecomp(w http.ResponseWriter, r *http.Request, actor string) {
	var in struct {
		RequestID     int64  `json:"request_id"`
		ClientID      string `json:"client_id"`
		TargetVersion string `json:"target_version"`
		Notes         string `json:"notes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.DB.UpsertTitleRecomp(r.Context(), store.TitleRecomp{
		RequestID:     in.RequestID,
		ClientID:      in.ClientID,
		TargetVersion: in.TargetVersion,
		Notes:         in.Notes,
	}); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "title or recomp client not found")
			return
		}
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not link recomp to title")
		return
	}
	_ = s.DB.AddAudit(r.Context(), actor, "recomp.title.link", strconv.FormatInt(in.RequestID, 10)+":"+in.ClientID)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteTitleRecomp(w http.ResponseWriter, r *http.Request, actor string) {
	reqID, err := strconv.ParseInt(r.PathValue("request_id"), 10, 64)
	if err != nil || reqID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid request_id")
		return
	}
	clientID := strings.TrimSpace(r.PathValue("client_id"))
	if err := s.DB.DeleteTitleRecomp(r.Context(), reqID, clientID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not unlink recomp")
		return
	}
	_ = s.DB.AddAudit(r.Context(), actor, "recomp.title.unlink", strconv.FormatInt(reqID, 10)+":"+clientID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
