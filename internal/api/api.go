// Package api serves the versioned mobile API under /api/v1 (WEB-08).
// Bearer tokens are minted from a core web session: the client performs a
// password login, the website establishes the core session through the
// core's HTTP route and stores a hashed bearer bound to it. Every bearer
// request re-validates the bound core session, so bans, logouts and
// password resets end mobile access within the core's revocation window.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/achievements"
	"github.com/openpak/website/internal/adapter"
	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/clientip"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/lobbies"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/netprofile"
	"github.com/openpak/website/internal/news"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/pakkachat"
	"github.com/openpak/website/internal/pctl"
	"github.com/openpak/website/internal/push"
	"github.com/openpak/website/internal/ratelimit"
	"github.com/openpak/website/internal/recomp"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/saves"
	"github.com/openpak/website/internal/session"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/supervision"
	"github.com/openpak/website/internal/support"
	"github.com/openpak/website/internal/turnstile"
	"github.com/openpak/website/internal/voice"
	"github.com/openpak/website/internal/wfc"
)

const (
	// TokenTTL is the mobile bearer lifetime; it can never outlive its bound
	// core web session.
	TokenTTL = 30 * 24 * time.Hour
	// StaffTokenTTL is the maximum lifetime of a dedicated Staff bearer before
	// full two-step re-authentication is required (matching the bound core
	// session); revocation, role changes, bans, or explicit sign-out still end
	// access immediately.
	StaffTokenTTL = 30 * 24 * time.Hour
	// StaffTokenIdleTTL is the maximum period of inactivity for a dedicated
	// Staff bearer before full two-step re-authentication is required.
	StaffTokenIdleTTL = 7 * 24 * time.Hour
)

func staffTokenIdle(tok store.APIToken, now time.Time) bool {
	if !strings.HasPrefix(tok.ID, "staff-") {
		return false
	}
	last := tok.LastSeenAt
	if last.IsZero() {
		last = tok.CreatedAt
	}
	return !last.IsZero() && now.Sub(last) >= StaffTokenIdleTTL
}

// Server hosts the /api/v1 routes.
type Server struct {
	Delivery                                              *push.Delivery
	StaffPilot                                            bool
	staffDesk                                             staffDesk
	lobbyCache                                            dashboardCache
	DiscordBridgeKey, DiscordGuildID, DiscordRewardsActor string

	live     liveHub
	callPush chan callAlert
	Core     core.HTTP
	Identity core.Identity
	Social   core.Social
	Links    core.Links
	// Moderation finds an account by exact email for "add friend by email".
	Moderation core.Moderation
	Invites    core.InvitationsView
	// Federation is set by main; nil answers 503 on the region routes.
	Federation core.Federation
	Media      *media.Service
	// Profiles generates the network profile (PRD prds/network-profile-service-prd.md)
	// from the live Traefik routing. Set by main when NETPROFILE_TRAEFIK_FILE
	// is configured; nil answers 503 on /api/v1/network/*.
	Profiles *netprofile.Service
	// ClientUpdates relays console-tool releases from GitHub (the PS3 patcher's self-update); nil answers 503.
	ClientUpdates *ClientUpdates
	// Ceiling serves the signed redirect ceiling file; nil answers 503.
	Ceiling *netprofile.CeilingStore
	// Adapter answers the console-shaped questions the core cannot: the friend
	// code is minted by the Switch adapter and lives only there.
	Adapter   *adapter.Client
	NNAdapter *adapter.Client // the Wii U/3DS adapter (nn-account), nil when not configured
	Saves     *saves.Client
	// Parental relays the app's parental-controls calls to nx-baas, which owns
	// the device records because the console asks it for them; nil answers 503.
	Parental *pctl.Client
	// SaveTitle names a save's game and says whether /titles/icon/{id} draws it; the pages
	// package owns the lookup. Nil lists bare title ids.
	SaveTitle         func(ctx context.Context, platform, id string) (name string, icon bool)
	Chat              *chat.Client
	FluxerReviewer    func(context.Context, string) bool
	FluxerHandle      func(context.Context, string) (string, error)
	CommunitySubject  func(string) string
	CommunityDMSocket string
	staffChat         staffChatHub
	// Voice is the voice-chat hub (rooms and signaling); Gatherings finds the
	// game room of an account, nil when no title server is configured.
	Voice      *voice.Hub
	Gatherings *voice.Gatherings
	WFC        *wfc.Client // Wii/DS pairing (wfc-api); nil answers 503 on /me/links/wfc
	// Crashes stores crash-report files; nil keeps reports without them.
	Crashes    *attachments.Store
	CrashLimit *ratelimit.Limiter // per client, public crash reports
	PairLimit  *ratelimit.Limiter // per account, Wii/DS pairing codes tried
	// Pakka is the assistant; nil answers 503 on /pakka.
	Pakka *pakkachat.Bridge
	// Support is the help-ticket service; nil answers 503 on /me/tickets.
	Support *support.Service
	// Companion serves the per-title rankings and stats and the play history; nil answers 503.
	Companion    *companion.Service
	Achievements *achievements.Client
	// News is the public news feed; nil answers an empty list on /news.
	News *news.Feed
	// BCAT relays public emulator delivery to the dataset service; nil returns 503.
	BCAT       http.Handler
	MediaLimit *ratelimit.Limiter
	DB         store.Store
	Sessions   *session.Manager
	AdminIDs   []string // WEBSITE_ADMIN_ACCOUNT_IDS: may write the catalog with a session
	StaffLogs  staffLogSource
	Auth       *ratelimit.Limiter // per IP, token minting
	PerToken   *ratelimit.Limiter // per token, API calls
	// MailLimit caps verification and reset mails per address; main shares the
	// site's limiter so both surfaces spend one budget.
	MailLimit *ratelimit.Limiter
	// MinAge is the youngest age that may register (WEBSITE_MIN_AGE); 0 is off.
	MinAge int
	// Turnstile guards /register and /password/forgot as it guards the
	// website's forms; nil (not configured) lets them through as before.
	Turnstile *turnstile.Verifier
	log       *slog.Logger
	// Supervision answers whether an account is supervised (parental controls core); nil = not configured.
	Supervision *supervision.Client
	// Pages and Rewards serve /me/rewards: the web page's own builder and the service client; nil answers 503.
	Pages   *pages.Server
	Rewards *rewards.Client
	// Operators keeps region-node applications (/me/operator); Discord and FriendMii are nil when unconfigured.
	Operators store.OperatorStore
	Discord   *discordlink.Client
	FriendMii *friendmiilink.Service
	Recomp    *recomp.Service
	// PakkaNotice reports Pakka data-use notice acceptance for the Discord lookup; nil = unknown.
	PakkaNotice PakkaNotice
	// ActiveSessions lists live console/emulator sessions for staff lobby inspection; nil = unavailable.
	ActiveSessions func(context.Context) ([]core.ActiveSession, error)
	// ActiveSessionsCacheTTL caches live console/emulator sessions for roster presence. Zero disables caching.
	ActiveSessionsCacheTTL time.Duration
	activeSessMu           sync.Mutex
	activeSessAt           time.Time
	activeSessRows         []core.ActiveSession
	// RosterCacheTTL caches the resolved offline-capable Community roster directory. Zero disables caching.
	RosterCacheTTL time.Duration
	rosterMu       sync.Mutex
	rosterAt       time.Time
	rosterEntries  []rosterEntry
	rosterWait     chan struct{}
	rosterGen      uint64
	rosterRelMu    sync.Mutex
	rosterRels     map[string]cachedViewerRels
	// StatusCacheTTL caches the serialized JSON response of GET /api/v1/status. Zero disables caching.
	StatusCacheTTL      time.Duration
	statusMu            sync.Mutex
	statusRefreshMu     sync.Mutex
	statusAt            time.Time
	statusBody          []byte
	switchHomeMu        sync.Mutex
	switchHomeRefreshMu sync.Mutex
	switchHomeAt        time.Time
	switchHomeBody      []byte
	switchHomeSnap      *switchHomeSnapshot

	// Optional data feeds for /api/v1/switch/home (nil = omitted cleanly).
	SwitchHomeEvents        func(context.Context) ([]SwitchHomeEvent, error)
	SwitchHomeShopVersions  func(context.Context) ([]SwitchShopVersion, error)
	SwitchHomeTitleVersions func(context.Context) (map[string]uint32, error)
}

// New builds the API server.
func New(c core.HTTP, id core.Identity, soc core.Social, lnk core.Links, inv core.InvitationsView, db store.Store, sess *session.Manager, md *media.Service, log *slog.Logger) *Server {
	hub, gatherings := newVoice()
	return &Server{
		Voice: hub, Gatherings: gatherings,
		Core: c, Identity: id, Social: soc, Links: lnk, Invites: inv, DB: db, Sessions: sess,
		Media:      md,
		Adapter:    adapter.New(os.Getenv("ADAPTER_INTERNAL_URL"), os.Getenv("NX_INTERNAL_KEY")),
		NNAdapter:  nnAdapter(),
		WFC:        wfc.New(os.Getenv("WFC_API_URL"), os.Getenv("WFC_API_SECRET")),
		Auth:       ratelimit.New(10, time.Minute),
		PerToken:   ratelimit.New(120, time.Minute),
		MediaLimit: ratelimit.New(5, time.Hour),
		CrashLimit: ratelimit.New(20, 10*time.Minute),
		PairLimit:  ratelimit.New(10, 10*time.Minute),
		MailLimit:  accounts.NewMailLimit(),
		log:        log,
	}
}

// RegisterRoutes mounts the API under the given path prefix.
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	s.registerCommunityLink(mux)
	s.registerStaffPilot(mux)
	h := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("POST /api/v1"+pattern, h) }
	g := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("GET /api/v1"+pattern, h) }
	d := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("DELETE /api/v1"+pattern, h) }

	h("/token", s.handleMintToken)              // POST /api/v1/token
	h("/token/2fa", s.handleMintToken2FA)       // POST /api/v1/token/2fa
	h("/token/restore", s.handleRestoreToken)   // POST /api/v1/token/restore
	d("/token", s.auth(s.handleRevokeToken))    // DELETE /api/v1/token
	g("/me", s.auth(s.handleMe))                // GET /api/v1/me
	d("/me", s.auth(s.handleDeleteAccount))     // DELETE /api/v1/me {"password"}
	g("/me/sessions", s.auth(s.handleSessions)) // GET /api/v1/me/sessions
	d("/me/sessions/{id}", s.auth(s.handleRevokeSession))
	h("/me/community/presence", s.auth(s.handlePresence))
	g("/me/community/channels", s.auth(s.handleGetCommunityChannels))
	mux.HandleFunc("PUT /api/v1/me/community/channels", s.auth(s.handlePutCommunityChannels))
	g("/me/community/channels/subscribers", s.auth(s.handleGetCommunityChannelSubscribers))
	h("/me/community/lobbies", s.auth(s.handleLobbies))
	g("/me/friends", s.auth(s.handleFriends)) // GET /api/v1/me/friends
	g("/me/friends/{peer}/profile", s.auth(s.handleFriendProfile))
	g("/me/community/players/{peer}", s.auth(s.handlePlayerCard))
	h("/me/community/players/{peer}/moderate", s.auth(s.handleStaffModeratePlayer))
	s.registerSaves(mux)
	s.registerChat(mux)
	s.registerVoice(mux)
	s.registerParental(mux)
	s.registerCompanion(mux)
	s.registerEmulator(mux)
	s.registerBCAT(mux)
	g("/me/friends/requests", s.auth(s.handleRequests))
	h("/me/friends/requests", s.auth(s.handleSendRequest)) // POST: add by friend code
	h("/me/friends/requests/accept", s.auth(s.handleAccept))
	h("/me/friends/requests/decline", s.auth(s.handleDecline))
	h("/me/friends/remove", s.auth(s.handleRemove))
	h("/me/friends/block", s.auth(s.handleBlock))
	h("/me/friends/unblock", s.auth(s.handleUnblock))
	g("/me/preferences", s.auth(s.handleGetPreferences))
	mux.HandleFunc("PATCH /api/v1/me/preferences", s.auth(s.handleUpdatePreferences))
	mux.HandleFunc("PUT /api/v1/me/preferences", s.auth(s.handleUpdatePreferences))
	g("/me/invitations", s.auth(s.handleInvitations))
	h("/me/invitations/decline", s.auth(s.handleDeclineInvitation))
	g("/push/key", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]string{"publicKey": s.Delivery.PublicKey()})
	})
	h("/me/push", s.auth(s.handleRegisterPush))
	d("/me/push", s.auth(s.handleForgetPush))
	h("/me/profile", s.auth(s.handleUpdateProfile))
	h("/me/password", s.auth(s.handleChangePassword))
	h("/me/links/wfc", s.auth(s.handleLinkWFC))
	g("/me/links/wfc", s.auth(s.handleListWFC))
	d("/me/links/{namespace}", s.auth(s.handleUnlink))
	// Public: signing up and asking for a reset mail are what someone without
	// an account, or without its password, does.
	g("/auth/config", s.handleAuthConfig)
	h("/register", s.handleRegister)
	g("/handle/check", s.handleCheck)
	h("/password/forgot", s.handleForgotPassword)
	h("/password/reset", s.handleResetPassword)
	g("/avatars", s.auth(s.handleAvatarChoices))
	// Requests + votes: the same scoreboard the website shows, for the app's
	// Titles tab. GET is public (a bearer only personalises `voted`); voting
	// needs one.
	g("/requests", s.handleListRequests)
	// Public: the title catalogue as the website's /titles page lists it.
	g("/titles", s.handleTitles)
	h("/requests/{id}/vote", s.auth(s.handleVoteRequest))
	s.registerCatalog(mux)
	// Public: no bearer. A status endpoint that needed an account could not
	// be read by the thing most likely to want it — someone whose sign-in is
	// the part that is broken. Registered through the same helper as
	// everything else so the contract test sees it; a route added straight on
	// the mux would slip past that check unnoticed.
	g("/status", s.handleStatus)
	g("/switch/home", s.handleSwitchHome)
	h("/switch/home", s.handleSwitchHomePost)
	// The network profile: what OpenPak is and what a client should send it,
	// generated from the live Traefik routing. One conditional GET per launch,
	// the same conditional GET the console itself already does for BCAT.
	s.registerNetwork(mux)
	s.registerClientUpdates(mux)
	// The v2 bundle distribution (/api/v2/network/*) is not here: it is its
	// own service, cmd/openpak-registry, so the website never holds the
	// registry's signing key. See docs/registry.md.
	// Public: the region nodes a room may be served from. The status page, the
	// app, and the matchmaking servers all read this one list.
	g("/regions", s.handleRegions)
	// A node's doors, each with its own key as the bearer. The core's gRPC
	// stays internal. The node key only joins servers; a server key
	// announces once a minute and runs its daily bandwidth self-test.
	h("/federation/join", s.handleJoin)
	h("/federation/announce", s.handleAnnounce)
	g("/federation/selftest", s.handleSelfTestDown)
	h("/federation/selftest", s.handleSelfTestUp)

	s.registerInternal(mux)
	s.registerBans(mux)
	s.registerDiscord(mux)
	s.registerFriendMii(mux)
	s.registerRecomp(mux)
	s.registerTickets(mux)
	h("/me/community/staff/logs", s.auth(s.handleStaffLogs))
	h("/me/community/staff/reports", s.auth(s.handleFluxerReports))
	s.registerInternalTickets(mux)
	mux.HandleFunc("GET /internal/community/lobby-board", handleLobbyBoard)
	s.registerRewards(mux)
	s.registerOperator(mux)
	s.registerPakka(mux)
	s.registerCrashes(mux)
	h("/me/avatar", s.auth(s.handleChooseAvatar))
	s.registerSecurity(mux)
}

// writeJSON mirrors the core's response conventions.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers {"error": English message, "code": stable id}. Clients
// translate the code; the message is for logs and curl.
func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg, "code": errorCode(code, msg)})
}

// errorCodes names the messages a person can meet; everything else gets its
// status's code. A message changed here changes its code, so keep them paired.
var errorCodes = map[string]string{
	"handle_taken":                "handle_taken",
	"handle_invalid":              "handle_invalid",
	"handle_reserved":             "handle_reserved",
	"handle_profane":              "handle_profane",
	"rate limited":                "rate_limited",
	"too many changes; slow down": "rate_limited",
	"too many wrong codes; try again in 15 minutes": "two_factor_locked",
	"invalid credentials":                           "invalid_credentials",
	"wrong password":                                "wrong_password",
	"invalid code":                                  "wrong_code",
	"wrong code":                                    "wrong_code",
	"invalid code, or the challenge has expired; sign in again": "challenge_expired",
	"invalid or expired token":                                  "session_expired",
	"bearer token required":                                     "session_expired",
	"this account is suspended":                                 "account_suspended",
	"registrations are closed":                                  "registrations_closed",
	"the account service did not answer":                        "service_unavailable",
	"the account service is not answering; try again":           "service_unavailable",
	"cloud saves are not available on this deployment":          "saves_unavailable",
	"saves service error":                                       "saves_unavailable",
	"chat is not available on this deployment":                  "chat_unavailable",
	"chat service error":                                        "chat_unavailable",
	"no voice room has that code":                               "voice_room_unknown",
	"the voice room is full":                                    "voice_room_full",
	"avatars are not configured":                                "avatars_unavailable",
	"Wii/DS linking is not available":                           "wfc_unavailable",
	"could not reach the Wii/DS server":                         "wfc_unavailable",
	"that code is unknown or has expired; connect on the console again for a new one":              "wfc_code_unknown",
	"that console is linked to another account, or this account has the most consoles it may link": "console_taken",
	"the link could not be made; connect on the console again for a new code":                      "wfc_link_failed",
	"several consoles are linked; name one with link_id":                                           "wfc_choose_console",
	"no such console on this account":                                                              "wfc_not_found",
	"no account for that friend code":                                                              "friend_code_unknown",
	"cannot befriend yourself":                                                                     "friend_self",
	"request exists or relationship conflicts":                                                     "friend_conflict",
	"no pending request":                                                  "no_pending_request",
	"you can only message friends":                                        "chat_not_friends",
	"you cannot message this account":                                     "chat_blocked",
	"this request is not votable":                                         "not_votable",
	"upload a PNG or JPEG up to 4 MiB":                                    "avatar_invalid",
	"upload a PNG or JPEG up to 4 MiB in the avatar field":                "avatar_invalid",
	"not an image we can store":                                           "avatar_invalid",
	"unknown avatar":                                                      "avatar_invalid",
	"the reset link is invalid or has expired":                            "link_expired",
	"the confirmation link is invalid or has expired":                     "link_expired",
	"no such version":                                                     "not_found",
	"help tickets are not available on this deployment":                   "tickets_unavailable",
	"the attachment is larger than 10 MB":                                 "attachment_too_large",
	"the attachment is larger than 20 MB":                                 "attachment_too_large",
	"attachments are not available on this deployment":                    "attachments_unavailable",
	"session not found":                                                   "not_found",
	"the PIN must be four digits":                                         "invalid_pin",
	"the human check did not pass; try again":                             "turnstile_failed",
	"the human check is not answering; try again":                         "turnstile_unavailable",
	"a console name is at most 32 characters, with no control characters": "invalid_name",
}

var statusCodes = map[int]string{
	http.StatusBadRequest: "bad_request", http.StatusUnauthorized: "unauthorized",
	http.StatusForbidden: "forbidden", http.StatusNotFound: "not_found",
	http.StatusConflict: "conflict", http.StatusLengthRequired: "bad_request",
	http.StatusTooManyRequests: "rate_limited", http.StatusBadGateway: "service_unavailable",
	http.StatusServiceUnavailable: "service_unavailable", http.StatusRequestEntityTooLarge: "too_large",
}

func errorCode(status int, msg string) string {
	if c, ok := errorCodes[msg]; ok {
		return c
	}
	if c, ok := statusCodes[status]; ok {
		return c
	}
	return "internal"
}

type tokenRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// handleMintToken: POST /api/v1/token {email,password} → {token,expires_at}.
func (s *Server) handleMintToken(w http.ResponseWriter, r *http.Request) {
	if !s.Auth.Allow(clientKey(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var req tokenRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	// Establish the core web session through the public HTTP contract. A 2FA
	// account answers with a challenge instead, which POST /token/2fa redeems.
	coreSession, err := s.Core.Login(r.Context(), req.Email, req.Password)
	s.afterLogin(w, r, coreSession, err)
}

// handleRestoreToken: POST /api/v1/token/restore {email,password} reopens a
// closed account within its grace period and then answers exactly like
// POST /token (a 2FA account still gets its challenge).
func (s *Server) handleRestoreToken(w http.ResponseWriter, r *http.Request) {
	if !s.Auth.Allow(clientKey(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var req tokenRequest
	if !decodeSmall(w, r, &req) {
		return
	}
	coreSession, err := s.Core.RestoreLogin(r.Context(), req.Email, req.Password)
	s.afterLogin(w, r, coreSession, err)
}

// afterLogin answers POST /token and /token/restore. A closed account whose
// password was right gets 409 account_deletion_pending with its erasure date,
// so the app can offer the restore.
func (s *Server) afterLogin(w http.ResponseWriter, r *http.Request, coreSession string, err error) {
	var challenge *core.LoginChallenge
	var pending *core.DeletionPending
	switch {
	case errors.As(err, &challenge):
		writeJSON(w, http.StatusAccepted, map[string]any{
			"two_factor_required": true, "challenge": challenge.Challenge,
		})
	case errors.As(err, &pending):
		out := map[string]any{"error": "this account is closed; restore it with POST /api/v1/token/restore",
			"code": "account_deletion_pending", "deletion_pending": true}
		detail := map[string]string{"reason": "deletion_pending"}
		if !pending.EraseAfter.IsZero() {
			out["erase_after"] = pending.EraseAfter.UTC().Format(time.RFC3339)
			detail["erase_after"] = pending.EraseAfter.UTC().Format(time.RFC3339)
		}
		s.recordActivity(r.Context(), "account", "account.login.deletion_pending", "", "",
			"App sign-in blocked: account pending deletion", detail)
		writeJSON(w, http.StatusConflict, out)
	case errors.Is(err, core.ErrErasureStarted):
		s.recordActivity(r.Context(), "account", "account.login.failed", "", "",
			"App sign-in blocked: account erasure started",
			map[string]string{"reason": "erasure_started"})
		writeJSON(w, http.StatusGone, map[string]any{"error": "the grace period is over; this account is being erased", "code": "account_erasure_started"})
	case err != nil:
		s.recordActivity(r.Context(), "account", "account.login.failed", "", "",
			"Failed app sign-in attempt (invalid credentials)",
			map[string]string{"reason": "invalid_credentials"})
		writeError(w, http.StatusUnauthorized, "invalid credentials")
	default:
		s.mintBearer(w, r, coreSession)
	}
}

// handleMintToken2FA: POST /api/v1/token/2fa {challenge, code | recovery_code}
// finishes a sign-in that POST /token answered with a challenge.
func (s *Server) handleMintToken2FA(w http.ResponseWriter, r *http.Request) {
	if !s.Auth.Allow(clientKey(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var req struct {
		Challenge    string `json:"challenge"`
		Code         string `json:"code"`
		RecoveryCode string `json:"recovery_code"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	if req.Challenge == "" || (req.Code == "" && req.RecoveryCode == "") {
		writeError(w, http.StatusBadRequest, "challenge and a code or recovery_code are required")
		return
	}
	coreSession, err := s.Core.Login2FA(r.Context(), req.Challenge, strings.TrimSpace(req.Code), strings.TrimSpace(req.RecoveryCode))
	switch {
	case err == nil:
		s.mintBearer(w, r, coreSession)
	case errors.Is(err, core.ErrInvalidCode):
		s.recordActivity(r.Context(), "account", "account.login.failed", "", "",
			"Failed app 2FA verification (invalid or expired code)",
			map[string]string{"reason": "invalid_2fa_code"})
		writeError(w, http.StatusUnauthorized, "invalid code, or the challenge has expired; sign in again")
	case errors.Is(err, core.ErrTwoFactorLocked):
		s.recordActivity(r.Context(), "account", "account.login.2fa_locked", "", "",
			"App 2FA verification locked out after too many failed attempts",
			map[string]string{"reason": "2fa_locked", "retry_after_seconds": "900"})
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, "too many wrong codes; try again in 15 minutes")
	default:
		s.log.Error("mint token: 2fa", "err", err)
		s.recordActivity(r.Context(), "error", "account.login.failed", "", "",
			"App 2FA verification failed (account service unreachable)",
			map[string]string{"reason": "upstream_unavailable"})
		writeError(w, http.StatusBadGateway, "the account service did not answer")
	}
}

// mintBearer binds a new bearer to a fresh core session. Whoami (CR-4) names
// the account; the password is never checked a second time.
func (s *Server) mintBearer(w http.ResponseWriter, r *http.Request, coreSession string) {
	acct, err := s.Core.Whoami(r.Context(), coreSession)
	if err != nil {
		_ = s.Core.Logout(context.Background(), coreSession)
		s.log.Error("mint token: whoami", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if acct.Status == "banned" {
		_ = s.Core.Logout(context.Background(), coreSession)
		s.recordActivity(r.Context(), "account", "account.login.banned", acct.ID, acct.ID,
			"@user sign-in blocked (account suspended)",
			map[string]string{"status": acct.Status})
		writeError(w, http.StatusForbidden, "this account is suspended")
		return
	}
	raw, err := session.NewBearer()
	if err != nil {
		_ = s.Core.Logout(context.Background(), coreSession)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	id := newID()
	expires := time.Now().Add(TokenTTL)
	if r.Pattern == "POST /api/v1/staff/token" || r.Pattern == "POST /api/v1/staff/token/2fa" {
		role := s.staffRole(r.Context(), acct)
		if role == "" && s.reviewerEligible(r.Context(), acct) {
			role = "reviewer"
		}
		if r.Pattern != "POST /api/v1/staff/token/2fa" || role == "" {
			_ = s.Core.Logout(context.Background(), coreSession)
			writeError(w, 403, "active staff membership and two-step sign-in required")
			return
		}
		if role == "reviewer" {
			id = "review-" + id
		}
		id = "staff-" + id
		expires = time.Now().Add(StaffTokenTTL)
		w.Header().Set("Cache-Control", "no-store")
	}
	if err := s.DB.CreateAPIToken(r.Context(), id, s.Sessions.HashToken(raw), acct.ID, coreSession, expires); err != nil {
		_ = s.Core.Logout(context.Background(), coreSession)
		s.log.Error("create api token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      raw,
		"token_type": "Bearer",
		"expires_at": expires.UTC().Format(time.RFC3339),
	})
}

// auth validates the bearer and its bound core session.
func (s *Server) auth(next func(http.ResponseWriter, *http.Request, store.APIToken)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := session.BearerFromRequest(r)
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "bearer token required")
			return
		}
		if !s.PerToken.Allow(raw[:min(8, len(raw))]) {
			writeError(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		tok, err := s.DB.APITokenByHash(r.Context(), s.Sessions.HashToken(raw))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		if r.Pattern != "DELETE /api/v1/token" && staffTokenIdle(tok, time.Now()) {
			_ = s.DB.RevokeAPIToken(r.Context(), tok.ID)
			_ = s.Core.Logout(r.Context(), tok.CoreSessionID)
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		// Re-validate the bound core session: revocation (logout, ban,
		// password reset) ends the bearer immediately.
		//
		// Only the core actually saying "that session is gone" may revoke.
		// A transport error or a 5xx means the core could not answer, and
		// revoking on that signs a phone out permanently for a restart it
		// never saw — which is exactly what happened on 2026-09-08.
		if _, err := s.Core.ListSessions(r.Context(), tok.CoreSessionID); err != nil {
			if !errors.Is(err, core.ErrSessionInvalid) {
				s.log.Error("api: core unreachable while validating a bearer", "err", err)
				writeError(w, http.StatusServiceUnavailable, "the account service is not answering; try again")
				return
			}
			_ = s.DB.RevokeAPIToken(r.Context(), tok.ID)
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		if strings.HasPrefix(tok.ID, "staff-") && r.Pattern != "DELETE /api/v1/token" {
			// The Staff pilot uses discrete requests so a role change takes
			// effect before the next operation, including after rollback.
			if !s.StaffPilot || r.Pattern == "GET /api/v1/me/live" || r.Pattern == "GET /api/v1/me/voice/ws" {
				writeError(w, 403, "staff session unavailable")
				return
			}
			acct, err := s.Identity.GetAccount(r.Context(), tok.AccountID)
			if err != nil {
				writeError(w, 503, "account verification unavailable")
				return
			}
			var role string
			if strings.HasPrefix(tok.ID, "staff-review-") {
				if (r.Pattern == "GET /api/v1/staff/session" || r.Pattern == "POST /api/v1/me/community/staff/reports") && s.reviewerEligible(r.Context(), acct) {
					role = "reviewer"
				}
			} else {
				role = s.staffRole(r.Context(), acct)
			}
			if role == "" || acct.ID != tok.AccountID {
				writeError(w, 403, "staff session unavailable")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), staffRoleKey{}, role))
			w.Header().Set("Cache-Control", "private, no-store")
		}
		_ = s.DB.TouchAPIToken(r.Context(), tok.ID)
		next(w, r, tok)
	}
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if err := s.DB.RevokeAPIToken(r.Context(), tok.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Ending mobile access ends the core session too.
	_ = s.Core.Logout(r.Context(), tok.CoreSessionID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "token revoked"})
}

// handleMe: GET /api/v1/me → account + friend code projection.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	acct, err := s.Identity.GetAccount(r.Context(), tok.AccountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	resp := map[string]any{
		"account_id":   tok.AccountID,
		"display_name": acct.DisplayName,
		"bio":          acct.Bio, "motto": acct.Motto,
		"country":  acct.Country,
		"birthday": acct.Birthday,
		// So the app can offer "resend the link" and show whether 2FA is on.
		"email_verified":     acct.EmailVerified,
		"two_factor_enabled": acct.TwoFactorEnabled,
		// The Identity contract does not carry the address; the session's whoami does.
		// Empty rather than an error if that call fails: the rest of /me still stands.
		"email": "",
		// Null when the account has never chosen one, so a client shows its own
		// fallback rather than a broken image. Relative to the site.
		"avatar_url": nil,
	}
	email := ""
	if me, err := s.Core.Whoami(r.Context(), tok.CoreSessionID); err == nil {
		email = me.Email
		resp["email"] = email
	}
	if s.Media != nil {
		// Always set: every account has a picture, its own or the preset its
		// id picks, and the URL serves both. Versioned from the media row the
		// avatar writes stamp, so clients do not keep showing the old picture
		// from cache after a change.
		resp["avatar_url"] = s.avatarURL(r.Context(), tok.AccountID)
	}
	// Linked consoles, every family the account reaches. Wii and DS consoles
	// (several may be linked) come from wfc-api, which owns those links; the
	// console id is never projected (a bearer value on the DS).
	platforms := []map[string]string{}
	if link, err := s.Links.ActiveLinkByAccount(r.Context(), "switch", tok.AccountID); err == nil {
		platforms = append(platforms, map[string]string{"namespace": "switch", "link_id": link.LinkID})
	}
	if s.WFC != nil {
		if consoles, err := s.WFC.Consoles(r.Context(), tok.AccountID); err == nil {
			for _, c := range consoles {
				platforms = append(platforms, map[string]string{"namespace": "wfc", "link_id": c.LinkID, "unit": c.Unit})
			}
		}
	}
	// Wii U and 3DS console accounts are listed as the website lists them but cannot be revoked here
	// (they are nn-account's own accounts).
	for _, ns := range []string{"wiiu", "3ds"} {
		if link, err := s.Links.ActiveLinkByAccount(r.Context(), ns, tok.AccountID); err == nil {
			platforms = append(platforms, map[string]string{"namespace": ns, "link_id": link.LinkID})
		}
	}
	// Every code the account can be added by, as the website's profile lists
	// them; handle is the first of them, kept as its own field for
	// clients that only want that one.
	codes := accounts.FriendCodes(r.Context(), s.Identity, s.Links, s.Adapter, tok.AccountID, email)
	if codes == nil {
		codes = []accounts.Code{}
	}
	resp["friend_codes"] = codes
	for _, c := range codes {
		switch c.Kind {
		case accounts.CodeHandle:
			resp["handle"] = c.Code
		case accounts.CodeSwitch:
			// The code the adapter published on the Switch link, else the
			// adapter's own answer; never the link's hex subject.
			resp["friend_code"] = c.Code
		}
	}
	resp["linked_platforms"] = platforms
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	sessions, err := s.Core.ListSessions(r.Context(), tok.CoreSessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// core.Session carries no json tags, so marshalling it directly served
	// Go field names (ID, CreatedAt) and every client read an empty session.
	out := make([]map[string]any, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, map[string]any{
			"id":         sess.ID,
			"created_at": sess.CreatedAt,
			"expires_at": sess.ExpiresAt,
			// The session this bearer is bound to: the app marks it "this device", as the website does.
			"current": sess.ID == tok.CoreSessionID,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	id := r.PathValue("id")
	if err := s.Core.RevokeSession(r.Context(), tok.CoreSessionID, id); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if id == tok.CoreSessionID {
		_ = s.DB.RevokeAPIToken(r.Context(), tok.ID)
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "session revoked"})
}

func (s *Server) handleFriends(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	friends, err := s.Social.ListFriends(r.Context(), tok.AccountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	ids := make([]string, 0, len(friends))
	for _, f := range friends {
		ids = append(ids, f.AccountID)
	}
	// Presence is best-effort: a friends list that loads without it beats an
	// error page, so a presence failure is logged and the list still renders.
	w.Header().Set("Cache-Control", "private, no-store")
	statuses, statusErr := s.DB.CommunityStatuses(r.Context(), ids)
	presence, err := s.Invites.Presence(r.Context(), ids)
	if err != nil {
		s.log.Error("presence", "err", err)
	}
	// Built once per list, not once per friend.
	var catalogue map[string]string
	if len(presence) > 0 {
		catalogue = pages.TitleCatalogue(r.Context(), s.DB)
	}
	activity := lobbies.FriendActivity(r.Context(), ids, presence, statuses, statusErr)
	out := make([]map[string]any, 0, len(friends))
	for _, f := range friends {
		row := map[string]any{"account_id": f.AccountID, "display_name": f.DisplayName, "is_official": f.IsOfficial, "online": false, "avatar_url": s.avatarURL(r.Context(), f.AccountID)}
		status := statuses[f.AccountID].Status()
		if statusErr != nil || status == "invisible" {
			out = append(out, row)
			continue
		}
		if status != "" {
			row["status"] = status
			row["online"] = true
		}
		if p, ok := presence[f.AccountID]; ok && statuses[f.AccountID].CanShowGame() {
			row["online"] = true
			pj := s.presenceJSON(r.Context(), catalogue, p)
			if a := activity[f.AccountID]; a != "" {
				pj["game_activity"] = a
			}
			// Flat on the row, as the fields always were, and as one object
			// for clients that want presence in one place.
			for k, v := range pj {
				row[k] = v
			}
			row["presence"] = pj
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"friends": out})
}

func (s *Server) handleRequests(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	in, err := s.Social.ListIncoming(r.Context(), tok.AccountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	out, err := s.Social.ListOutgoing(r.Context(), tok.AccountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"incoming": s.friendsJSON(r.Context(), in), "outgoing": s.friendsJSON(r.Context(), out),
	})
}

// handleSendRequest: POST /api/v1/me/friends/requests {"friend_code": "..."}.
func (s *Server) handleSendRequest(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		FriendCode string `json:"friend_code"`
		// Kind is "openpak", "email", "switch", "3ds" or "wiiu"; omitted, an OpenPak-shaped
		// code is taken as one and anything else as a Switch code.
		Kind string `json:"kind"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	// The core's "switch" link subject is the BAAS user id, not the friend
	// code: the adapter mints codes and publishes them on the link. So the
	// published code first, the adapter while codes are not published yet, and
	// the subject last, for someone who pastes that verbatim.
	if req.Kind == accounts.CodeEmail {
		// Same answer whether or not the address has an account, so the
		// endpoint cannot be used to find out who is registered.
		if target := accounts.AccountByEmail(r.Context(), s.Moderation, req.FriendCode); target != "" && target != tok.AccountID {
			if err := s.Social.RequestFriend(r.Context(), tok.AccountID, target); err != nil && !errors.Is(err, core.ErrConflict) {
				s.log.Error("request friend by email", "err", err)
			}
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"message": "if that address has an account, a friend request was sent"})
		return
	}
	target := accounts.ResolveFriendCode(r.Context(), s.Identity, s.Links, s.Adapter, req.Kind, req.FriendCode, normalizeCode(req.FriendCode))
	if target == "" {
		writeError(w, http.StatusNotFound, "no account for that friend code")
		return
	}
	if target == tok.AccountID {
		writeError(w, http.StatusBadRequest, "cannot befriend yourself")
		return
	}
	if err := s.Social.RequestFriend(r.Context(), tok.AccountID, target); err != nil {
		if errors.Is(err, core.ErrConflict) {
			writeError(w, http.StatusConflict, "request exists or relationship conflicts")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"message": "friend request sent", "account_id": target})
}

func (s *Server) handleAccept(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	if err := s.Social.AcceptFriend(r.Context(), tok.AccountID, req.AccountID); err != nil {
		writeError(w, http.StatusConflict, "no pending request")
		return
	}
	s.invalidateViewerRelations(tok.AccountID, req.AccountID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "friend added"})
}

// Decline or cancel only a pending request, even if another device just accepted it.
func (s *Server) handleDecline(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	if err := s.Social.DeclineFriend(r.Context(), tok.AccountID, req.AccountID); err != nil && !errors.Is(err, core.ErrConflict) {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "declined"})
}

func (s *Server) handleRemove(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	if err := s.Social.RemoveFriend(r.Context(), tok.AccountID, req.AccountID); err != nil {
		if errors.Is(err, core.ErrBlocked) {
			writeError(w, http.StatusForbidden, "official account cannot be removed")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.invalidateViewerRelations(tok.AccountID, req.AccountID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "removed"})
}

func (s *Server) handleBlock(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	if err := s.Social.Block(r.Context(), tok.AccountID, req.AccountID); err != nil {
		if errors.Is(err, core.ErrBlocked) {
			writeError(w, http.StatusForbidden, "official account cannot be blocked")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.invalidateViewerRelations(tok.AccountID, req.AccountID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "blocked"})
}

func (s *Server) handleGetPreferences(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	pc, ok := s.Identity.(core.PreferencesClient)
	if !ok {
		writeJSON(w, http.StatusOK, core.Preferences{AccountID: tok.AccountID})
		return
	}
	prefs, err := pc.GetPreferences(r.Context(), tok.AccountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleUpdatePreferences(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		MuteOfficialNotifications *bool `json:"mute_official_notifications"`
		OptOutOfficialGifts       *bool `json:"opt_out_official_gifts"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	pc, ok := s.Identity.(core.PreferencesClient)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "preferences unavailable")
		return
	}
	prefs, err := pc.UpdatePreferences(r.Context(), tok.AccountID, req.MuteOfficialNotifications, req.OptOutOfficialGifts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleUnblock(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if !decodeSmall(w, r, &req) {
		return
	}
	if err := s.Social.Unblock(r.Context(), tok.AccountID, req.AccountID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.invalidateViewerRelations(tok.AccountID, req.AccountID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "unblocked"})
}

func decodeSmall(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// avatarURL is an account's picture as /me serves it: every account has one, its own or the preset
// its id picks, at /media/avatars/<id>/256, versioned by the media row so a change shows at once.
// "" when this deployment has no media service.
func (s *Server) avatarURL(ctx context.Context, accountID string) string {
	if s.Media == nil || accountID == "" {
		return ""
	}
	url := "/media/avatars/" + accountID + "/256"
	if rec, err := s.DB.GetMedia(ctx, accountID, "avatar"); err == nil && !rec.UpdatedAt.IsZero() {
		url += "?v=" + strconv.FormatInt(rec.UpdatedAt.UnixNano(), 10)
	}
	return url
}

func (s *Server) friendsJSON(ctx context.Context, fs []core.Friend) []map[string]any {
	out := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		out = append(out, map[string]any{"account_id": f.AccountID, "display_name": f.DisplayName, "avatar_url": s.avatarURL(ctx, f.AccountID)})
	}
	return out
}

// normalizeCode strips SW- display formatting (12 subject digits expected).
func normalizeCode(code string) string {
	out := make([]rune, 0, len(code))
	for _, c := range code {
		if c != '-' && c != ' ' {
			out = append(out, c)
		}
	}
	s := string(out)
	if len(s) == 14 && (s[:2] == "SW" || s[:2] == "sw") {
		s = s[2:]
	}
	return s
}

// friendCode formats a link subject for display (SW-xxxx-xxxx-xxxx when 16
// hex digits; verbatim otherwise). Mirrors the web page formatting.
func friendCode(subject string) string {
	var hex []rune
	for _, c := range subject {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
			hex = append(hex, c)
		case c == '-':
		default:
			return subject
		}
	}
	if len(hex) != 12 {
		return subject
	}
	return "SW-" + string(hex[0:4]) + "-" + string(hex[4:8]) + "-" + string(hex[8:12])
}

// clientKey is the visitor's address behind Cloudflare and Traefik (internal/clientip).
func clientKey(r *http.Request) string { return clientip.Of(r) }

// newID mints a random token id for the store (the raw bearer is hashed;
// the id is only for revocation).
func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// handleInvitations is the phone's inbox: what is waiting, who sent it, and
// when it lapses. It never consumes anything — delivery to the console is a
// separate path and reading this must not interfere with it.
func (s *Server) handleInvitations(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	ins, err := s.Invites.ListPending(r.Context(), tok.AccountID)
	if err != nil {
		s.log.Error("list invitations", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := make([]map[string]any, 0, len(ins))
	for _, in := range ins {
		out = append(out, map[string]any{
			"invitation_id":   in.ID,
			"from":            in.FromName,
			"from_avatar_url": s.avatarURL(r.Context(), in.FromAccount),
			"title_id":        in.TitleID,
			"namespace":       in.Namespace,
			"expires_at":      in.ExpiresAt.UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"invitations": out})
}

// handleDeclineInvitation is the decline button. Declining something already
// gone is not an error: the phone that asked twice, or raced the console, gets
// the same calm answer.
func (s *Server) handleDeclineInvitation(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		InvitationID string `json:"invitation_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.InvitationID == "" {
		writeError(w, http.StatusBadRequest, "invitation_id is required")
		return
	}
	declined, err := s.Invites.Decline(r.Context(), tok.AccountID, req.InvitationID)
	if err != nil {
		s.log.Error("decline invitation", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"declined": declined})
}

// handleRegisterPush records the device token this install can be reached at.
// Keyed by the token, so signing in as someone else on the same phone moves it
// rather than leaving the previous account's notifications arriving here.
func (s *Server) handleRegisterPush(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		Token    string `json:"token"`
		Platform string `json:"platform"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	if req.Platform == "" {
		req.Platform = "fcm"
	}
	if !s.Delivery.Accepts(req.Token) || (req.Platform == "webpush") != strings.HasPrefix(req.Token, push.Prefix) {
		writeError(w, 400, "unsupported push registration")
		return
	}
	if err := s.DB.SavePushToken(r.Context(), tok.AccountID, req.Token, req.Platform); err != nil {
		s.log.Error("save push token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registered": true})
}

// handleForgetPush drops a device token: sign-out, or notifications turned off.
func (s *Server) handleForgetPush(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	token := r.URL.Query().Get("token")
	if token == "" && r.Body != nil {
		var req struct {
			Token string `json:"token"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) == nil {
			token = req.Token
		}
	}
	if token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	if err := s.DB.DeletePushToken(r.Context(), tok.AccountID, token); err != nil {
		s.log.Error("delete push token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forgotten": true})
}

// handleUpdateProfile edits the account. Every field is optional and an empty
// one is left alone, so a screen that edits a single thing sends a single
// thing rather than having to echo back the rest.
func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	var req struct {
		Bio         *string `json:"bio"`
		Motto       *string `json:"motto"`
		DisplayName string  `json:"display_name"`
		Country     string  `json:"country"`
		Birthday    string  `json:"birthday"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var changed []string
	if req.DisplayName != "" {
		changed = append(changed, "display_name")
	}
	if req.Bio != nil {
		changed = append(changed, "bio")
	}
	if req.Motto != nil {
		changed = append(changed, "motto")
	}
	if req.Country != "" {
		changed = append(changed, "country")
	}
	if req.Birthday != "" {
		changed = append(changed, "birthday")
	}
	// The core keeps a blank display name but stores country and birthday as sent, so a
	// field the app left out is filled from the account before it can be erased.
	if req.Country == "" || req.Birthday == "" {
		acct, err := s.Identity.GetAccount(r.Context(), tok.AccountID)
		if err != nil {
			writeError(w, http.StatusBadGateway, "could not read the account")
			return
		}
		if req.Country == "" {
			req.Country = acct.Country
		}
		if req.Birthday == "" {
			req.Birthday = acct.Birthday
		}
	}
	err := s.Core.UpdateProfile(r.Context(), tok.CoreSessionID, req.Country, req.Birthday, req.DisplayName, core.ProfileText{Bio: req.Bio, Motto: req.Motto})
	if err != nil {
		// The core validates: a two-letter country, an ISO date, a name of a
		// sane length. Its complaint is the useful one to pass on.
		s.recordActivity(r.Context(), "account", "account.profile.update.failed", tok.AccountID, tok.AccountID,
			"@user profile update rejected",
			map[string]string{"fields": strings.Join(changed, ", ")})
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(changed) > 0 {
		s.recordActivity(r.Context(), "account", "account.profile.update", tok.AccountID, tok.AccountID,
			"@user updated their profile ("+strings.Join(changed, ", ")+")",
			map[string]string{"fields": strings.Join(changed, ", ")})
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

// handleAvatarChoices lists the built-in avatars and any purchased Rewards
// profile icons owned by the account, so the app can offer the same set as
// the website instead of hardcoding names that would drift.
func (s *Server) handleAvatarChoices(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	out := make([]map[string]any, 0, len(media.PresetIDs))
	for _, id := range media.PresetIDs {
		out = append(out, map[string]any{
			"id":   id,
			"name": titleCase(id),
			"url":  "/media/avatars/preset/" + id + ".png?v=3",
			"kind": "preset",
		})
	}
	if s.Rewards != nil && tok.CoreSessionID != "" {
		if items, err := s.Rewards.Inventory(r.Context(), tok.CoreSessionID); err == nil {
			for _, it := range items {
				if it.Kind != "profile_icon" {
					continue
				}
				out = append(out, map[string]any{
					"id":       it.ID,
					"name":     it.Name,
					"url":      "/account/rewards/preview/" + it.ID,
					"kind":     "profile_icon",
					"equipped": it.Equipped,
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"avatars": out})
}

func titleCase(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func ownsProfileIcon(items []rewards.Item, id string) bool {
	for _, it := range items {
		if it.ID == id && it.Kind == "profile_icon" {
			return true
		}
	}
	return false
}

// handleChooseAvatar sets one of the built-ins from JSON {"preset"}, applies an
// owned Rewards profile icon from {"reward_item"} (or {"preset":"icon-..."}),
// or stores an uploaded photo sent as multipart/form-data.
func (s *Server) handleChooseAvatar(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	if s.Media == nil {
		writeError(w, http.StatusServiceUnavailable, "avatars are not configured")
		return
	}
	if !s.MediaLimit.Allow(tok.AccountID) {
		writeError(w, http.StatusTooManyRequests, "too many changes; slow down")
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		s.uploadAvatar(w, r, tok)
		return
	}
	var req struct {
		Preset     string `json:"preset"`
		RewardItem string `json:"reward_item"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || (req.Preset == "" && req.RewardItem == "") {
		writeError(w, http.StatusBadRequest, "preset is required")
		return
	}
	itemID := req.RewardItem
	if itemID == "" && req.Preset != "" && !media.IsPreset(req.Preset) && strings.HasPrefix(req.Preset, "icon-") {
		itemID = req.Preset
	}
	if itemID != "" {
		s.chooseRewardAvatar(w, r, tok, itemID)
		return
	}
	if err := s.Media.StorePreset(r.Context(), tok.AccountID, req.Preset); err != nil {
		if errors.Is(err, media.ErrInvalid) {
			writeError(w, http.StatusBadRequest, "unknown avatar")
			return
		}
		s.log.Error("store preset avatar", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.stampAvatar(r, tok.AccountID)
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

func (s *Server) chooseRewardAvatar(w http.ResponseWriter, r *http.Request, tok store.APIToken, itemID string) {
	if s.Rewards == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "rewards are not available on this deployment", "code": "rewards_unavailable"})
		return
	}
	ctx := r.Context()
	items, err := s.Rewards.Inventory(ctx, tok.CoreSessionID)
	if err != nil {
		s.rewardsFailed(w, "inventory", err)
		return
	}
	if !ownsProfileIcon(items, itemID) {
		writeError(w, http.StatusForbidden, "you do not own this profile icon")
		return
	}
	imgBytes, err := s.Rewards.AvatarImage(ctx, itemID)
	if err != nil {
		s.rewardsFailed(w, "avatar", err)
		return
	}
	if err := s.Media.StoreAvatar(ctx, tok.AccountID, bytes.NewReader(imgBytes)); err != nil {
		if errors.Is(err, media.ErrInvalid) {
			writeError(w, http.StatusBadGateway, "not an image we can store")
			return
		}
		s.log.Error("store reward avatar", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.stampAvatar(r, tok.AccountID)
	if err := s.Rewards.Equip(ctx, tok.CoreSessionID, "profile_icon", itemID); err != nil {
		s.log.Warn("api: equip profile icon", "item", itemID, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

// handleListRequests: GET /api/v1/requests?kind=title|feature → every votable
// item with its vote count. Auth is optional: `voted` is false without a bearer
// and reflects the caller's own votes with one. The app fetches all and
// filters/sorts client-side, like the web /titles page.
func (s *Server) handleListRequests(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind") // "" = all
	reqs, err := s.DB.ListRequests(r.Context(), kind, s.optionalAccount(r))
	if err != nil {
		s.log.Error("api: list requests", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	var feats map[int64][]store.TitleFeature
	if kind == "" || kind == "title" {
		feats, _ = s.DB.ListTitleFeatures(r.Context())
	}
	items := make([]map[string]any, 0, len(reqs))
	for _, q := range reqs {
		m := requestJSON(q)
		if q.Kind == "title" {
			attachFeatures(m, feats[q.ID])
		}
		m["votes"], m["voted"] = q.Votes, q.Voted
		items = append(items, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleTitles: GET /api/v1/titles → the title catalogue in the order the website's /titles
// page shows it, each with its status. `requestable` marks the long tail the page keeps behind
// "Request a game"; votes stay on /requests.
func (s *Server) handleTitles(w http.ResponseWriter, r *http.Request) {
	// The per-token budget, keyed by address instead: a catalogue read must not spend the
	// sign-in budget that s.Auth keeps for the same address.
	if !s.PerToken.Allow("ip:" + clientKey(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	reqs, err := s.DB.ListRequests(r.Context(), "title", "")
	if err != nil {
		s.log.Error("api: list titles", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	play, err := s.DB.ListPlayability(r.Context())
	if err != nil {
		s.log.Error("api: list playability", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	feats, err := s.DB.ListTitleFeatures(r.Context())
	if err != nil {
		s.log.Error("api: list title features", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	idx := playabilityIndex(play)
	titles := make([]map[string]any, 0, len(reqs))
	for _, t := range store.CatalogOrder(reqs) {
		row := map[string]any{
			"id": t.ID, "name": t.Name, "console": t.Console, "category": t.Category, "backend": t.Backend,
			"title_id": t.TitleID, "title_ids": titleIDs(t), "status": t.Status, "notes": t.Notes,
			"requestable": t.Votable(), "playability": playabilityOf(idx, t.ID), "art_url": pages.TitleArtURL(t),
			"last_updated": t.LastUpdated.UTC().Format(time.RFC3339),
		}
		attachFeatures(row, feats[t.ID])
		titles = append(titles, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"titles": titles})
}

// handleVoteRequest: POST /api/v1/requests/{id}/vote → toggles the caller's vote
// and returns the fresh count. Idempotent: calling again removes the vote.
func (s *Server) handleVoteRequest(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request id")
		return
	}
	if _, err := s.DB.ToggleVote(r.Context(), id, tok.AccountID); err != nil {
		switch {
		case errors.Is(err, store.ErrNotVotable):
			writeError(w, http.StatusConflict, "this request is not votable")
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusBadRequest, "no such request")
		default:
			s.log.Error("api: toggle vote", "err", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	votes, voted, err := s.DB.RequestVotes(r.Context(), id, tok.AccountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "votes": votes, "voted": voted})
}

// optionalAccount resolves a bearer if one is present and valid, else "". Unlike
// s.auth it never rejects: an absent or stale token just means an anonymous read.
func (s *Server) optionalAccount(r *http.Request) string {
	raw := session.BearerFromRequest(r)
	if raw == "" {
		return ""
	}
	tok, err := s.DB.APITokenByHash(r.Context(), s.Sessions.HashToken(raw))
	if err != nil || strings.HasPrefix(tok.ID, "staff-review-") || staffTokenIdle(tok, time.Now()) {
		return ""
	}
	return tok.AccountID
}

func writeStatusBytes(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=30")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// handleStatus is the machine-readable half of the status page: who is online,
// per title and per console network. Public on purpose — the people most likely
// to check it are the ones who cannot sign in. Cached briefly so periodic
// polling from consoles, emulators, and dashboards does not fan out to the
// account core and database on every request.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if s.StatusCacheTTL > 0 {
		s.statusMu.Lock()
		if len(s.statusBody) > 0 && time.Since(s.statusAt) < s.StatusCacheTTL {
			cached := s.statusBody
			s.statusMu.Unlock()
			writeStatusBytes(w, cached)
			return
		}
		s.statusMu.Unlock()

		// Serialize refreshes so a burst of concurrent clients on cache expiry
		// triggers only one account-core RPC and one catalogue query.
		s.statusRefreshMu.Lock()
		defer s.statusRefreshMu.Unlock()

		s.statusMu.Lock()
		if len(s.statusBody) > 0 && time.Since(s.statusAt) < s.StatusCacheTTL {
			cached := s.statusBody
			s.statusMu.Unlock()
			writeStatusBytes(w, cached)
			return
		}
		s.statusMu.Unlock()
	}

	titles, networks, total, err := s.Invites.PlayerCounts(r.Context())
	if err != nil {
		s.log.Error("status: player counts", "err", err)
		writeError(w, http.StatusBadGateway, "counts unavailable")
		return
	}
	rows := make([]map[string]any, 0, len(titles))
	catalogue := pages.TitleCatalogue(r.Context(), s.DB)
	for _, t := range titles {
		if pages.CatalogueTitleName(catalogue, t.TitleID) == "" {
			continue
		}
		rows = append(rows, map[string]any{
			"title_id": t.TitleID, "namespace": t.Namespace, "players": t.Players,
		})
	}
	nets := make([]map[string]any, 0, len(networks))
	for ns, n := range networks {
		nets = append(nets, map[string]any{"namespace": ns, "players": n})
	}
	sort.Slice(nets, func(i, j int) bool {
		return nets[i]["namespace"].(string) < nets[j]["namespace"].(string)
	})
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]any{
		"players_online": total,
		"titles":         rows,
		"networks":       nets,
	})
	body := buf.Bytes()
	if s.StatusCacheTTL > 0 {
		s.statusMu.Lock()
		s.statusBody = body
		s.statusAt = time.Now()
		s.statusMu.Unlock()
	}
	writeStatusBytes(w, body)
}

func nodeJSON(n core.Node) map[string]any {
	var seen int64
	if !n.LastSeen.IsZero() {
		seen = n.LastSeen.Unix()
	}
	return map[string]any{"id": n.ID, "name": n.Name, "country": n.Country, "region": n.Region, "services": n.Services, "players": n.Players, "last_seen_unix": seen}
}

// handleRegions is cached for a moment because every matchmaking server polls
// it and the answer changes once a minute at most.
func (s *Server) handleRegions(w http.ResponseWriter, r *http.Request) {
	if s.Federation == nil {
		writeError(w, http.StatusServiceUnavailable, "federation not configured")
		return
	}
	nodes, err := s.Federation.ListNodes(r.Context())
	if err != nil {
		s.log.Error("regions", "err", err)
		writeError(w, http.StatusBadGateway, "regions unavailable")
		return
	}
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, nodeJSON(n))
	}
	w.Header().Set("Cache-Control", "public, max-age=15")
	writeJSON(w, http.StatusOK, map[string]any{"regions": out})
}

// nnAdapter is the Wii U/3DS adapter client, or nil until NN_ACCOUNT_INTERNAL_URL is set.
func nnAdapter() *adapter.Client {
	if u := os.Getenv("NN_ACCOUNT_INTERNAL_URL"); u != "" {
		return adapter.New(u, os.Getenv("NN_ACCOUNT_INTERNAL_KEY"))
	}
	return nil
}

// presenceJSON is one friend's live presence as the API answers it anywhere:
// where (namespace/platform), on what (client, and label to show it), and
// what (title_id, and title_name when any catalogue knows it). A phone reads
// "<title_name> on <label>", or "Online on <label>" when there is no title.
func (s *Server) presenceJSON(ctx context.Context, catalogue map[string]string, p core.Presence) map[string]any {
	name, _ := pages.FriendGame(ctx, catalogue, p.Namespace, p.TitleID)
	return map[string]any{
		"title_id":   p.TitleID,
		"namespace":  p.Namespace,
		"since":      p.Since.UTC().Format(time.RFC3339),
		"platform":   p.Namespace,
		"client":     p.Client,
		"label":      p.Label(),
		"title_name": name,
	}
}
