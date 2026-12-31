// Package pages serves the server-rendered website (landing, account
// portal, friends, status). No JavaScript is required for any journey
// (WEB-10): every action is an HTML form.
package pages

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/adapter"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/clientip"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/recomp"
	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/netmap"
	"github.com/openpak/website/internal/news"
	"github.com/openpak/website/internal/pakkachat"
	"github.com/openpak/website/internal/pctl"
	"github.com/openpak/website/internal/profilecache"
	"github.com/openpak/website/internal/ratelimit"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/saves"
	"github.com/openpak/website/internal/session"
	"github.com/openpak/website/internal/sso"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/supervision"
	"github.com/openpak/website/internal/support"
	"github.com/openpak/website/internal/titleart"
	"github.com/openpak/website/internal/turnstile"
	"github.com/openpak/website/internal/wfc"
	"github.com/openpak/website/internal/xbl"
)

// Server wires the page handlers.
type Server struct {
	SwitchCatalog *SwitchCatalog
	Core          core.HTTP
	Identity      core.Identity
	Social        core.Social
	// Moderation finds an account by exact email for "add friend by email".
	Moderation core.Moderation
	Links      core.Links
	Events     core.Events
	Invites    core.InvitationsView
	// AccountCount reports the number of active registered accounts for the landing page; nil hides it.
	AccountCount func(ctx context.Context) (int, error)
	accountCount accountCountCache
	// Rewards is the points, missions and shop service; nil renders the page as "not available".
	Rewards *rewards.Client
	// HKIAClaimCode mints one-time S1 Support Codes via hellokittyd for 1..20 owned Hello Kitty Island Adventure items.
	HKIAClaimCode func(ctx context.Context, itemIDs []int) (string, error)
	// NetMap builds the network graph behind the map on /status; nil leaves the section out.
	NetMap    *netmap.Service
	profs     *profilecache.Cache
	profsOnce sync.Once
	themes    themeCache // equipped themes and theme assets, kept briefly (theme.go)
	// SSO signs subsites (splatnet.openpak.org, ...) in with this site's login; nil or with no
	// client registered, the /account/sso routes are 404.
	SSO  *sso.Service
	OIDC *sso.Provider
	// NNAdapter is nn-account, which knows the Wii U / 3DS PID of an account; nil leaves it out of SSO.
	NNAdapter *adapter.Client
	// Companion serves the per-title pages (rankings, stats) and the play history; nil leaves
	// /titles/<slug> a 404 and the activity page "not available".
	Companion *companion.Service
	// Playtime marks titles tested from online play; nil leaves the titles page on player reports.
	Playtime core.Playtime
	DB       store.Store
	// Federation is the core's node register: the operator figures and the
	// coverage plan. Operators holds the applications. Either nil says
	// "applications are not available".
	Federation core.Federation
	Operators  store.OperatorStore
	Media      *media.Service
	// Mii is the account's Mii from the core, shown beside the avatar as a Mii Studio link; nil hides it.
	Mii core.MiiSource
	// Adapter answers what only the Switch adapter knows: the friend code.
	Adapter *adapter.Client
	// WFC resolves Wii/DS friend codes for the link flow; nil hides the form.
	WFC *wfc.Client
	// Discord links a Discord account to the signed-in account; nil (no DISCORD_OAUTH_* env) hides the button.
	Discord      *discordlink.Client
	DiscordRoles bool
	// FriendMii implements bidirectional FriendMii account linking; nil (no FRIENDMII_OAUTH_CALLBACK) disables all routes and hides the button.
	FriendMii *friendmiilink.Service
	// Recomp implements OAuth 2.0 + PKCE sign-in for registered static recompilation / native-port clients.
	Recomp *recomp.Service
	// Saves is the cloud saves service; nil renders the page as "not available".
	Saves *saves.Client
	// Parental relays to nx-baas's parental-controls records; nil renders the
	// page as "not available".
	Parental *pctl.Client
	// Supervision is the parental controls core's account-level supervision and the
	// parent-controlled OpenVerse level; nil = not configured (the section is hidden).
	Supervision *supervision.Client
	// Chat is the neutral chat service; nil renders the page as "not available".
	Chat            *chat.Client
	CommunityMember func(string) bool
	CommunityPakka  *pakkachat.Bridge
	live            liveState // the /status overview, cached a few seconds

	// StatusAPI is status.openpak.org/api/status, the checks run from another host; empty hides that part of /status.
	StatusAPI string

	// ReleaseCheck says whether a client's latest-release link leads to a published release; nil offers every client.
	ReleaseCheck func(ctx context.Context, url string) bool
	// Support is the help-ticket service; nil says tickets are not available.
	Support *support.Service
	// News is the public news feed for the landing page; nil shows none.
	News       *news.Feed
	Sessions   *session.Manager
	Production bool
	// AdminAccountIDs mirrors the admin allowlist so the portal can show
	// the moderation section to the accounts that can actually open it.
	AdminAccountIDs []string
	AuthLimit       *ratelimit.Limiter
	MediaLimit      *ratelimit.Limiter
	// MailLimit caps verification and reset mails per address
	// (accounts.MailAllowed); nil allows everything.
	MailLimit *ratelimit.Limiter
	// Turnstile guards signup and password reset; nil means the check is off.
	Turnstile *turnstile.Verifier
	// MinAge is the youngest age that may register (WEBSITE_MIN_AGE); 0 is off.
	MinAge int
	// XBL is xbl's private approval API for /link (device-code sign-in); nil
	// makes the page say linking is unavailable.
	XBL *xbl.Client
	// LinkLimit caps /link code attempts, per account and per address; nil allows all.
	LinkLimit *ratelimit.Limiter
	tmpl      *template.Template
	log       *slog.Logger
}

// New compiles templates and returns the server.
func New(tpl *template.Template, log *slog.Logger) *Server {
	return &Server{tmpl: tpl, log: log,
		Adapter: adapter.New(os.Getenv("ADAPTER_INTERNAL_URL"), os.Getenv("NX_INTERNAL_KEY")),
		WFC:     wfc.New(os.Getenv("WFC_API_URL"), os.Getenv("WFC_API_SECRET"))}
}

// profiles is the 60 s read-through cache of name and email, built on the
// core's Whoami the first time it is needed.
func (s *Server) profiles() *profilecache.Cache {
	s.profsOnce.Do(func() {
		s.profs = profilecache.New(func(ctx context.Context, id string) (profilecache.Profile, error) {
			a, err := s.Core.Whoami(ctx, id)
			return profilecache.Profile{DisplayName: a.DisplayName, Email: a.Email}, err
		})
	})
	return s.profs
}

// viewer is the signed-in identity for one request.
type viewer struct {
	CoreSessionID string
	store.WebSession
	// Email and DisplayName come from the core through the profile cache.
	Email, DisplayName string
}

func (d baseData) SignInHref() string {
	if d.SignInNext == "" {
		return "/login"
	}
	return "/login?next=" + url.QueryEscape(d.SignInNext)
}

// baseData feeds the layout template.
type baseData struct {
	SignInNext string
	// Asset is a fingerprint of the static files, appended to their URLs. Without it a CDN
	// keeps serving the previous deploy's stylesheet for as long as its TTL says it may —
	// which is exactly what happened: a cached 2.6 KB site.css against a 16 KB one on disk.
	Asset           string
	Lang            string
	Title           string
	Banner          string
	RegOpen         bool
	User            *viewUser
	Flash           string
	CSRF            string
	Path            string
	CommunityAccess bool
	Admin           bool
	// Theme is the signed-in account's equipped Rewards theme; nil draws the default look (theme.go).
	Theme *themeView
}

type viewUser struct {
	ID          string
	Email       string
	DisplayName string
	AvatarURL   string
}

// data builds baseData for a request.
func (s *Server) data(r *http.Request, v *viewer, title string) baseData {
	d := baseData{Asset: assetVersion(), Lang: i18n.FromRequest(r), Title: title, Path: r.URL.Path}
	if r.URL.Path == "/help" {
		d.SignInNext = "/help"
	}
	if cfg, err := s.DB.GetSiteConfig(r.Context()); err == nil {
		d.Banner = cfg.BannerMessage
		d.RegOpen = cfg.RegistrationsOpen
	}
	if v != nil {
		d.User = &viewUser{ID: v.AccountID, Email: v.Email, DisplayName: v.DisplayName}
		d.User.AvatarURL = "/media/avatars/" + v.AccountID + "/256"
		if rec, err := s.DB.GetMedia(r.Context(), v.AccountID, "avatar"); err == nil && !rec.UpdatedAt.IsZero() {
			d.User.AvatarURL += "?v=" + strconv.FormatInt(rec.UpdatedAt.UnixNano(), 10)
		}
		d.CommunityAccess = s.CommunityMember != nil && s.CommunityMember(v.AccountID)
		d.Admin = slices.Contains(s.AdminAccountIDs, v.AccountID)
		d.CSRF = s.Sessions.CSRFToken(v.CoreSessionID)
		d.Theme = s.equippedTheme(r.Context(), v.AccountID, v.CoreSessionID)
	}
	d.Flash = flashText(d.Lang, r.URL.Query().Get("m"))
	return d
}

// flashText maps short redirect codes to catalogue strings.
func flashText(lang, code string) string {
	switch code {
	case "saved":
		return i18n.T(lang, "msg.saved")
	case "pwreset":
		return i18n.T(lang, "auth.reset.ok")
	case "frequest":
		return i18n.T(lang, "friends.request.ok")
	case "frequest-email":
		return i18n.T(lang, "friends.request.email")
	case "funknown":
		return i18n.T(lang, "friends.request.unknown")
	case "fself":
		return i18n.T(lang, "friends.request.self")
	case "console-saved":
		return i18n.T(lang, "account.console.msg.saved")
	case "console-mismatch":
		return i18n.T(lang, "account.console.msg.mismatch")
	case "console-rules":
		return i18n.T(lang, "account.console.msg.rules")
	case "console-wrongpassword":
		return i18n.T(lang, "account.console.msg.wrongpassword")
	case "console-wrongcode":
		return i18n.T(lang, "account.console.msg.wrongcode")
	case "console-failed":
		return i18n.T(lang, "account.console.msg.failed")
	case "password-changed":
		return i18n.T(lang, "account.password.ok")
	case "password-mismatch":
		return i18n.T(lang, "account.password.mismatch")
	case "password-failed":
		return i18n.T(lang, "account.password.failed")
	case "profile-saved":
		return i18n.T(lang, "account.profile.ok")
	case "profile-failed":
		return i18n.T(lang, "account.profile.failed")
	case "presence-saved":
		return i18n.T(lang, "account.privacy.ok")
	case "presence-failed":
		return i18n.T(lang, "account.privacy.failed")
	case "delete-unconfirmed":
		return i18n.T(lang, "account.delete.unconfirmed")
	case "email-sent":
		return i18n.T(lang, "account.email.sent")
	case "email-wrongpassword":
		return i18n.T(lang, "account.email.wrongpassword")
	case "email-invalid":
		return i18n.T(lang, "account.email.invalid")
	case "verify-sent":
		return i18n.T(lang, "account.verify.sent")
	case "2fa-disabled":
		return i18n.T(lang, "account.2fa.disabled")
	case "2fa-wrongpassword":
		return i18n.T(lang, "account.2fa.wrongpassword")
	case "2fa-wrongcode":
		return i18n.T(lang, "account.2fa.wrongcode")
	case "2fa-locked":
		return i18n.T(lang, "auth.2fa.locked")
	case "2fa-state":
		return i18n.T(lang, "account.2fa.state")
	case "chat-blocked":
		return i18n.T(lang, "chat.blocked")
	case "chat-notfriends":
		return i18n.T(lang, "chat.notfriends")
	case "storage-saved":
		return i18n.T(lang, "saves.storage.ok")
	case "storage-saved-moving":
		return i18n.T(lang, "saves.storage.ok.moving")
	case "storage-warning":
		return i18n.T(lang, "saves.storage.warning")
	case "storage-failed":
		return i18n.T(lang, "saves.storage.failed")
	case "storage-disconnected":
		return i18n.T(lang, "saves.storage.disconnected")
	case "storage-moving":
		return i18n.T(lang, "saves.storage.moving")
	case "saves-saved":
		return i18n.T(lang, "msg.saved")
	case "saves-restored":
		return i18n.T(lang, "saves.restored")
	case "saves-deleted":
		return i18n.T(lang, "saves.deleted")
	case "saves-deleted-all":
		return i18n.T(lang, "saves.deleted.all")
	case "ticket-opened":
		return i18n.T(lang, "help.opened")
	case "ticket-replied":
		return i18n.T(lang, "help.replied")
	case "saves-failed":
		return i18n.T(lang, "saves.failed")
	default:
		return ""
	}
}

// render executes a template with the layout.
func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("template", "name", name, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if m, ok := data.(interface{ markMedia() string }); ok && m.markMedia() != "" {
		// An equipped theme whose paper does not follow the system setting: pick the console marks by its paper.
		buf = *bytes.NewBuffer(bytes.ReplaceAll(buf.Bytes(), []byte(`-dark.svg" media="(prefers-color-scheme: dark)"`), []byte(`-dark.svg" media="`+m.markMedia()+`"`)))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	style := "'self'"
	if h, ok := data.(interface{ styleHash() string }); ok && h.styleHash() != "" {
		style += " " + h.styleHash() // the account's theme, as the layout prints it
	}
	img := "'self' data:"
	if h, ok := data.(interface{ miiImageHost() string }); ok && h.miiImageHost() != "" {
		img += " " + h.miiImageHost() // the account's Mii is a link to Mii Studio, which the browser follows
	}
	csp := "default-src 'self'; img-src " + img + "; style-src " + style + "; frame-ancestors 'none'"
	if s.Turnstile != nil {
		// The Turnstile widget is a script and an iframe from Cloudflare.
		csp += "; script-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com"
	}
	w.Header().Set("Content-Security-Policy", csp)
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// viewerOf resolves the signed-in user or nil. A dead core session clears
// the cookie and the index row so state never lies.
func (s *Server) viewerOf(w http.ResponseWriter, r *http.Request) *viewer {
	id := s.Sessions.CoreSessionID(r)
	if id == "" {
		return nil
	}
	ws, err := s.DB.GetWebSession(r.Context(), id)
	if err != nil {
		s.Sessions.ClearCookie(w)
		return nil
	}
	// Validate against the core: a revoked session (logout elsewhere, ban,
	// password reset) ends the website session too.
	if _, err := s.Core.ListSessions(r.Context(), id); err != nil {
		_ = s.DB.DeleteWebSession(r.Context(), id)
		s.Sessions.ClearCookie(w)
		return nil
	}
	p := s.profiles().Get(r.Context(), id)
	return &viewer{CoreSessionID: id, WebSession: ws, Email: p.Email, DisplayName: p.DisplayName}
}

// requireViewer redirects signed-out users to the login page.
func (s *Server) requireViewer(w http.ResponseWriter, r *http.Request) *viewer {
	v := s.viewerOf(w, r)
	if v == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	return v
}

// postGuard enforces method + CSRF for state-changing forms. Multipart
// bodies (avatar upload) are parsed too so the csrf field is visible.
func (s *Server) postGuard(w http.ResponseWriter, r *http.Request) (*viewer, bool) {
	v := s.requireViewer(w, r)
	if v == nil {
		return nil, false
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return nil, false
		}
	} else if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return nil, false
	}
	if !s.Sessions.CheckCSRF(v.CoreSessionID, r.PostFormValue("csrf")) {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return nil, false
	}
	return v, true
}

func redirectMsg(w http.ResponseWriter, r *http.Request, to, msg string) {
	path, frag, hasFrag := strings.Cut(to, "#")
	target := path + "?m=" + url.QueryEscape(msg)
	if hasFrag {
		target += "#" + frag
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// Handler returns a standalone mux with all page routes; used by tests and
// usable for embedding the page surface in another server.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	return mux
}

// RegisterRoutes wires the public page routes.
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.handleLanding)
	mux.HandleFunc("GET /titles", s.handleTitles)
	if s.SwitchCatalog != nil {
		mux.HandleFunc("GET /eshop", s.handleSwitchCatalog)
	}
	mux.HandleFunc("GET /rankings", s.handleRankingsHub)
	mux.HandleFunc("POST /request/vote", s.handleVote)
	mux.HandleFunc("POST /admin/titles/status", s.handleSetTitleStatus)
	mux.HandleFunc("POST /admin/titles/shops", s.handleSetShopLinks)
	mux.HandleFunc("POST /admin/titles/playability", s.handleSetPlayability)
	mux.HandleFunc("POST /admin/titles/features", s.handleSetTitleFeatures)
	mux.HandleFunc("GET /register", s.handleRegisterForm)
	mux.HandleFunc("POST /register", s.handleRegisterSubmit)
	mux.HandleFunc("GET /verify", s.handleVerify)
	mux.HandleFunc("GET /login", s.handleLoginForm)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)
	mux.HandleFunc("POST /login/2fa", s.handleLogin2FASubmit)
	mux.HandleFunc("POST /login/restore", s.handleLoginRestore)
	mux.HandleFunc("GET /email/confirm", s.handleEmailConfirmForm)
	mux.HandleFunc("POST /email/confirm", s.handleEmailConfirmSubmit)
	mux.HandleFunc("POST /account/email", s.handleEmailChange)
	mux.HandleFunc("POST /account/verify/resend", s.handleVerifyResend)
	mux.HandleFunc("POST /account/2fa/setup", s.handle2FASetup)
	mux.HandleFunc("POST /account/2fa/enable", s.handle2FAEnable)
	mux.HandleFunc("POST /account/2fa/disable", s.handle2FADisable)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /forgot-password", s.handleForgotForm)
	mux.HandleFunc("GET /turnstile-widget", s.handleTurnstileWidget)
	mux.HandleFunc("POST /forgot-password", s.handleForgotSubmit)
	mux.HandleFunc("GET /reset-password", s.handleResetForm)
	mux.HandleFunc("POST /reset-password", s.handleResetSubmit)
	mux.HandleFunc("GET /account", s.handleAccount)
	mux.HandleFunc("POST /account/password", s.handleChangePassword)
	mux.HandleFunc("POST /account/console-password", s.handleConsolePassword)
	mux.HandleFunc("POST /account/profile", s.handleUpdateProfile)
	mux.HandleFunc("POST /account/presence", s.handleUpdatePresence)
	mux.HandleFunc("POST /account/delete", s.handleDeleteAccount)
	mux.HandleFunc("POST /account/sessions/revoke", s.handleRevokeSession)
	mux.HandleFunc("POST /account/link/revoke", s.handleUnlink)
	mux.HandleFunc("POST /account/link/discord", s.handleDiscordStart)
	mux.HandleFunc("GET /account/link/discord/callback", s.handleDiscordCallback)
	mux.HandleFunc("POST /account/link/discord/revoke", s.handleDiscordRevoke)
	mux.HandleFunc("POST /account/link/discord/roles", s.handleDiscordRoles)
	s.registerFriendMii(mux)
	mux.HandleFunc("POST /account/networks/{network}/{field}", s.handleNetworkField)
	mux.HandleFunc("POST /account/avatar", s.handleAvatarUpload)
	mux.HandleFunc("GET /media/avatars/{accountID}/{size}", s.handleAvatarServe)
	mux.HandleFunc("GET /account/friends", s.handleFriends)
	mux.HandleFunc("POST /account/friends/request", s.handleFriendRequest)
	mux.HandleFunc("POST /account/friends/accept", s.handleFriendAccept)
	mux.HandleFunc("POST /account/friends/decline", s.handleFriendDecline)
	mux.HandleFunc("POST /account/friends/remove", s.handleFriendRemove)
	mux.HandleFunc("POST /account/friends/block", s.handleFriendBlock)
	mux.HandleFunc("POST /account/friends/unblock", s.handleFriendUnblock)
	mux.HandleFunc("POST /account/preferences", s.handlePreferencesUpdate)
	mux.HandleFunc("GET /account/invitations", s.handleInvitations)
	mux.HandleFunc("POST /account/invitations/decline", s.handleDeclineInvitation)
	mux.HandleFunc("GET /account/chat/groups", s.handleGroupPage)
	mux.HandleFunc("POST /account/chat/groups", s.handleGroupAction)
	mux.HandleFunc("GET /account/chat", s.handleChat)
	s.registerCommunity(mux)
	mux.HandleFunc("POST /account/chat/send", s.handleChatSend)
	mux.HandleFunc("GET /account/saves", s.handleSaves)
	mux.HandleFunc("GET /account/parental", s.handleParental)
	mux.HandleFunc("POST /account/parental/accounts/invite", s.handleSupervisionInvite)
	mux.HandleFunc("POST /account/parental/accounts/accept", s.handleSupervisionAccept)
	mux.HandleFunc("POST /account/parental/accounts/remove", s.handleSupervisionRemove)
	mux.HandleFunc("POST /account/parental/accounts/openverse", s.handleSupervisionOpenVerse)
	mux.HandleFunc("POST /account/parental/pair", s.handleParentalPair)
	mux.HandleFunc("POST /account/parental/pin", s.handleParentalPin)
	mux.HandleFunc("POST /account/parental/pin/set", s.handleParentalSetPin)
	mux.HandleFunc("POST /account/parental/setting", s.handleParentalSetting)
	mux.HandleFunc("POST /account/parental/remove", s.handleParentalRemove)
	mux.HandleFunc("POST /account/parental/name", s.handleParentalName)
	mux.HandleFunc("GET /account/parental/{moonID}/players/{playerID}/image", s.handleParentalPlayerImage)
	mux.HandleFunc("GET /titles/icon/{id}", s.handleSwitchIcon)
	mux.HandleFunc("GET /titles/{slug}", s.handleCompanion)
	mux.HandleFunc("GET /titles/{slug}/{tab}", s.handleCompanion)
	mux.HandleFunc("GET /account/activity", s.handleActivity)
	mux.HandleFunc("GET /account/trophies", s.handleTrophies)
	mux.HandleFunc("GET /account/rewards", s.handleRewards)
	mux.HandleFunc("POST /account/rewards/claim", s.handleRewardsClaim)
	mux.HandleFunc("POST /account/rewards/redeem", s.handleRewardsRedeem)
	mux.HandleFunc("POST /account/rewards/equip", s.handleRewardsEquip)
	mux.HandleFunc("POST /account/rewards/claim-code", s.handleRewardsClaimCode)
	mux.HandleFunc("POST /account/rewards/settings", s.handleRewardsSettings)
	mux.HandleFunc("GET /account/rewards/preview/{id}", s.handleRewardsPreview)
	mux.HandleFunc("GET /themes/{id}", s.handleTheme)
	s.OIDC.Register(mux, s.handleOIDC, s.oidcProfile)
	mux.HandleFunc("GET /account/sso/authorize", s.handleSSOAuthorize)
	mux.HandleFunc("GET /account/sso/logout", s.handleSSOLogoutForm)
	mux.HandleFunc("POST /account/sso/logout", s.handleSSOLogout)
	mux.HandleFunc("POST /internal/sso/token", s.handleSSOToken)
	mux.HandleFunc("POST /account/saves/storage", s.handleSavesStorage)
	mux.HandleFunc("POST /account/saves/storage/disconnect", s.handleSavesDisconnect)
	mux.HandleFunc("POST /account/saves/storage/move", s.handleSavesMove)
	mux.HandleFunc("GET /account/saves/storage/oauth/{provider}/start", s.handleSavesOAuthStart)
	mux.HandleFunc("GET /account/saves/storage/oauth/{provider}/callback", s.handleSavesOAuthCallback)
	mux.HandleFunc("POST /account/saves/storage/nextcloud/start", s.handleSavesNextcloudStart)
	mux.HandleFunc("POST /account/saves/storage/nextcloud/poll", s.handleSavesNextcloudPoll)
	mux.HandleFunc("POST /account/saves/storage/nextcloud/finish", s.handleSavesNextcloudFinish)
	mux.HandleFunc("POST /account/saves/restore", s.handleSavesRestore)
	mux.HandleFunc("GET /account/saves/delete", s.handleSavesConfirm)
	mux.HandleFunc("POST /account/saves/delete", s.handleSavesDelete)
	mux.HandleFunc("POST /account/saves/delete-title", s.handleSavesDeleteTitle)
	mux.HandleFunc("GET /account/saves/manage", s.handleSavesManage)
	mux.HandleFunc("GET /account/saves/download/{id}", s.handleSavesDownload)
	mux.HandleFunc("POST /account/saves/download", s.handleSavesDownloadPost)
	mux.HandleFunc("GET /terms", s.staticPage("terms", "footer.terms"))
	mux.HandleFunc("GET /privacy", s.staticPage("privacy", "footer.privacy"))
	mux.HandleFunc("GET /legal", s.handleLegal)
	mux.HandleFunc("POST /legal/takedown", s.handleTakedown)
	mux.HandleFunc("GET /operators", s.handleOperatorsTerms)
	mux.HandleFunc("GET /press", s.handlePress)
	mux.HandleFunc("GET /account/operator", s.handleOperator)
	mux.HandleFunc("POST /account/operator", s.handleOperatorApply)
	mux.HandleFunc("POST /account/operator/waitlist", s.handleOperatorWaitlist)
	mux.HandleFunc("POST /account/operator/reply", s.handleOperatorReply)
	mux.HandleFunc("GET /.well-known/security.txt", handleSecurityTxt)
	mux.HandleFunc("GET /features", s.handleFeatures)
	mux.HandleFunc("GET /sites", s.handleSites)
	mux.HandleFunc("GET /account/developers", s.developerAccess)
	mux.HandleFunc("POST /account/developers", s.developerAccess)
	mux.HandleFunc("GET /downloads", s.handleDownloads)
	mux.HandleFunc("GET /status", s.handleStatus)
	mux.HandleFunc("GET /status/map.json", s.handleNetMapJSON)
	mux.HandleFunc("GET /status/live.json", s.handleStatusLive)
	mux.HandleFunc("GET /lang", s.handleLang)
	mux.HandleFunc("GET /feed/news.xml", s.handleNewsFeed)
	mux.HandleFunc("GET /feed/titles.xml", s.handleTitlesFeed)
	mux.HandleFunc("GET /fair-play", s.fairPlay)
	mux.HandleFunc("POST /fair-play", s.fairPlay)
	mux.HandleFunc("GET /help", s.handleHelp)
	mux.HandleFunc("POST /help/suggest", s.handleHelpSuggest)
	mux.Handle("GET /support", http.RedirectHandler("/help", http.StatusMovedPermanently))
	mux.HandleFunc("POST /help", s.handleHelpOpen)
	mux.HandleFunc("GET /help/{id}", s.handleHelpTicket)
	mux.HandleFunc("POST /help/{id}", s.handleHelpReply)
	mux.HandleFunc("GET /help/attachments/{msg}", s.handleHelpAttachment)
	// /link itself is the device-code page (a game shows a code; link.go). The Switch
	// adapter's console-link pages, when mounted, keep the paths below it: a phone must reach
	// them under a name with a certificate it trusts — a QR pointing at a bare IP means a
	// warning page, and one pointing at accounts.nintendo.com only resolves on the console.
	mux.HandleFunc("GET /link", s.handleLinkForm)
	mux.HandleFunc("POST /link", s.handleLinkCheck)
	mux.HandleFunc("POST /link/approve", s.handleLinkApprove)
	if adapter := os.Getenv("ADAPTER_LINK_URL"); adapter != "" {
		mux.Handle("/link/", adapterProxy(adapter))
	}
	// The mod catalogue is its own service; the emulator and the app reach it under openpak.org
	// with the same bearer they already hold (mods asks /api/v1/me who it belongs to).
	if mods := os.Getenv("MODS_URL"); mods != "" {
		for _, prefix := range []string{"/api/v1/titles/", "/api/v1/mods/", "/api/v1/submissions", "/api/v1/me/submissions", "/api/v1/me/favourites", "/api/v1/me/favourites/"} {
			mux.Handle(prefix, adapterProxy(mods))
		}
	}
}

func (s *Server) handleLanding(w http.ResponseWriter, r *http.Request) {
	v := s.viewerOf(w, r)
	d := s.data(r, v, i18n.T(i18n.FromRequest(r), "page.home"))
	titles, err := s.DB.ListRequests(r.Context(), "title", "")
	if err != nil {
		s.log.Error("list requests", "err", err)
	}
	// The HOME shelf: what is being played right now first, then the featured
	// few, as tiles. Players 0 is a featured title nobody is in at the moment.
	type tile struct {
		Name, Console, Href string
		Art                 string // the tile's art: a Switch icon or a cover tile; "" draws the console mark
		Players             int
	}
	type landing struct {
		baseData
		Shelf       []tile
		TitlesTotal int
		News        []news.Article
		Platforms   []platform
		// The live readout: who is on right now. CountsOK false hides it rather
		// than showing zeros that would read as an empty network.
		CountsOK       bool
		Online, InGame int
		AccountsOK     bool
		Accounts       int
	}
	// News is a nice-to-have on this page: unset or failing, the section is
	// simply not drawn.
	view := landing{baseData: d, TitlesTotal: len(titles), News: s.News.Latest(r.Context(), 3), Platforms: platformsAt(s.consoleStages(r.Context()))[:8]}
	if n, ok := s.registeredAccounts(r.Context()); ok && n > 0 {
		view.AccountsOK, view.Accounts = true, n
	}
	byID := map[string]store.Request{}
	for _, t := range titles {
		if t.Name == "" {
			continue
		}
		for _, id := range append([]string{t.TitleID}, t.TitleIDs...) {
			if id != "" {
				byID[strings.ToUpper(id)] = t
			}
		}
	}
	href := func(t store.Request) string { return "/titles#t-" + strconv.FormatInt(t.ID, 10) }
	const shelfMax = 5
	seen := map[string]bool{}
	if s.Invites != nil {
		if counts, _, total, err := s.Invites.PlayerCounts(r.Context()); err == nil {
			view.CountsOK, view.Online = true, total
			sort.Slice(counts, func(i, j int) bool { return counts[i].Players > counts[j].Players })
			for _, c := range counts {
				t, ok := byID[strings.ToUpper(c.TitleID)]
				if !ok {
					t, ok = byID[baseTitleID(c.TitleID)]
				}
				if !ok {
					continue
				}
				view.InGame += c.Players
				if len(view.Shelf) == shelfMax {
					continue
				}
				tl := tile{Name: t.Name, Console: namespaceConsole(c.Namespace), Href: href(t), Players: c.Players}
				if c.Namespace == "switch" && switchID.MatchString(c.TitleID) {
					artID := c.TitleID
					if t.TitleID != "" {
						artID = t.TitleID
					}
					tl.Art = "/titles/icon/" + artID
				}
				seen[t.Name] = true
				if tl.Art == "" {
					tl.Art = artPath(t.Console, t.Name)
				}
				view.Shelf = append(view.Shelf, tl)
			}
		} else {
			s.log.Error("player counts", "err", err)
		}
	}
	for _, t := range popularTitles(titles) {
		if len(view.Shelf) == shelfMax || seen[t.Name] {
			continue
		}
		tl := tile{Name: t.Name, Console: t.Console, Href: href(t), Art: artPath(t.Console, t.Name)}
		if t.Console == "Switch" && t.TitleID != "" {
			tl.Art = "/titles/icon/" + t.TitleID
		}
		view.Shelf = append(view.Shelf, tl)
	}
	s.render(w, http.StatusOK, "landing.html", view)
}

// handleFeatures is the honest feature matrix: every network feature and its
// real status (working/broken/partial/planned/…), from the requests table.
// Display-only — voting is for games, so there are no vote controls here.
func (s *Server) handleFeatures(w http.ResponseWriter, r *http.Request) {
	v := s.viewerOf(w, r)
	d := s.data(r, v, i18n.T(i18n.FromRequest(r), "features.title"))
	reqs, err := s.DB.ListRequests(r.Context(), "feature", "")
	if err != nil {
		s.log.Error("list requests", "err", err)
	}
	// Distinct statuses for the filter dropdown, in stable order.
	seen := map[string]bool{}
	var statuses, consoles []string
	for _, group := range featureGroups(reqs) {
		consoles = append(consoles, group.Console)
		for _, f := range group.Features {
			if f.Status != "" && !seen[f.Status] {
				seen[f.Status] = true
				statuses = append(statuses, f.Status)
			}
		}
	}
	sort.Strings(statuses)
	type featuresPage struct {
		baseData
		Features []store.Request
		Statuses []string
		Consoles []string
	}
	s.render(w, http.StatusOK, "features.html", featuresPage{d, reqs, statuses, consoles})
}

// handleVote toggles the viewer's vote on one request and returns them to the
// page they voted from. Session-gated and CSRF-checked by postGuard.
func (s *Server) handleVote(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	back := safeBack(r.PostFormValue("back"))
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	// A vote on a non-votable id (live/beta game, or a feature) is silently
	// dropped: the UI never offers the button, so this only fires on a stale
	// page or a crafted request, and it is not an error worth logging.
	if _, err := s.DB.ToggleVote(r.Context(), id, v.AccountID); err != nil &&
		!errors.Is(err, store.ErrNotVotable) && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("toggle vote", "err", err)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// safeBack allows only the two pages that carry vote buttons, optionally in the
// scoreboard view — never an arbitrary URL, so the form cannot open-redirect.
func safeBack(back string) string {
	switch back {
	case "/titles", "/titles?sort=votes", "/features", "/features?sort=votes":
		return back
	default:
		return "/titles"
	}
}

// download is one client on the downloads page. URL empty means it is not public yet;
// Icon, when set, stands in for the console's mark.
type download struct {
	Name, Console, Kind, Status, URL, Icon string
}

// Each client links to its repository's latest GitHub release. Name, console,
// kind, status, URL, icon; a client with no URL shows "Not public yet".
var emulators = []download{
	{"Harbor", "Switch", "downloads.kind.emulator", "", "https://github.com/openpak/harbor/releases/latest", "/static/clients/harbor.svg"},
	{"Quay", "Wii U", "downloads.kind.emulator", "", "https://github.com/openpak/quay/releases/latest", "/static/clients/quay.svg"},
	{"Azahar", "3DS", "downloads.kind.emulator", "", "https://github.com/openpak/azahar/releases/latest", "/static/clients/azahar.png"},
	{"Marina", "Wii", "downloads.kind.emulator", "", "https://github.com/openpak/marina/releases/latest", "/static/clients/marina.svg"},
	{"melonDS", "DS", "downloads.kind.emulator", "", "https://github.com/openpak/melonds/releases/latest", "/static/clients/melonds.png"},
	{"Berth", "Xbox", "downloads.kind.emulator", "", "https://github.com/openpak/berth/releases/latest", "/static/clients/berth.svg"},
	{"Wharf", "Xbox 360", "downloads.kind.emulator", "", "https://github.com/openpak/wharf/releases/latest", "/static/clients/wharf.svg"},
	{"Pier", "PS3", "downloads.kind.emulator", "", "https://github.com/openpak/pier/releases/latest", "/static/clients/pier.svg"},
}

var downloads = []download{
	{"OpenPak Switch Patcher", "Switch", "downloads.kind.patch", "", "https://github.com/openpak/switch-patcher/releases/latest", "/static/clients/patcher-switch.svg"},
	{"OpenPak Wii U Patcher", "Wii U", "downloads.kind.patch", "", "https://github.com/openpak/wiiu-patcher/releases/latest", "/static/clients/patcher-wiiu.svg"},
	{"OpenPak 3DS Patcher", "3DS", "downloads.kind.patch", "", "https://github.com/openpak/3ds-patcher/releases/latest", "/static/clients/patcher-3ds.svg"},
	{"OpenPak Wii Patcher", "Wii", "downloads.kind.patch", "", "https://github.com/openpak/wii-patcher/releases/latest", "/static/clients/patcher-wii.svg"},
	{"OpenPak DS Patcher", "DS", "downloads.kind.patch", "", "https://github.com/openpak/ds-patcher/releases/latest", "/static/clients/patcher-ds.svg"},
	{"OpenPak patch", "Xbox", "downloads.kind.patch", "", "", "/static/clients/patcher-xbox.svg"},
	{"OpenPak patch", "Xbox 360", "downloads.kind.patch", "", "", "/static/clients/patcher-xbox360.svg"},
	{"OpenPak PS3 Patcher", "PS3", "downloads.kind.patch", "", "https://github.com/openpak/ps3-patcher/releases/latest", "/static/clients/patcher-ps3.svg"},
}

// Official OpenPak apps.
const (
	sdToolReleases    = "https://github.com/openpak/sd-tool/releases/latest"
	companionReleases = "https://github.com/openpak/app/releases/latest"
)

var apps = []download{
	{"OpenPak SD Tool", "Windows · macOS · Linux", "downloads.kind.app", "", sdToolReleases, "/static/clients/sd-tool.svg"},
	{"OpenPak Companion", "Android · iOS", "downloads.kind.app", "", companionReleases, "/static/clients/companion.svg"},
	{"OpenPak Community", "Android · Desktop", "downloads.kind.app", "", "", "/static/clients/community-app.svg"},
	{"OpenPak Staff", "Android · iOS · Desktop", "downloads.kind.app", "", "", "/static/clients/staff-app.svg"},
}

// communityDownload is an independent, community-built client or tool for OpenPak.
type communityDownload struct {
	download
	Label, Guide, DescKey, Author string
}

// communityApps lists community-built apps and emulators maintained outside the openpak org.
var communityApps = []communityDownload{
	{
		download: download{
			Name:    "LemoNX",
			Console: "Switch",
			Kind:    "downloads.kind.emulator",
			URL:     "https://codeberg.org/ltchipotle/LemoNX.Binaries/releases",
			Icon:    "/static/clients/lemonx.png",
		},
		Label:   "Switch · iOS & macOS",
		Guide:   "https://ltchipotle.codeberg.page/LemoNX.Binaries/",
		DescKey: "downloads.community.lemonx",
		Author:  "ltchipotle",
	},
	{
		download: download{
			Name:    "Ryujinx-OpenPak",
			Console: "Switch",
			Kind:    "downloads.kind.emulator",
			URL:     "https://github.com/KKiiya/Ryujinx-OpenPak/releases/latest",
			Icon:    "/static/clients/ryujinx-openpak.png",
		},
		Label:   "Switch · Windows, Linux & macOS",
		Guide:   "https://github.com/KKiiya/Ryujinx-OpenPak",
		DescKey: "downloads.community.ryujinx",
		Author:  "KKiiya",
	},
	{
		download: download{
			Name:    "Eden Harbor",
			Console: "Switch",
			Kind:    "downloads.kind.emulator",
			URL:     "https://github.com/shulinbao/eden-harbor/releases/latest",
			Icon:    "/static/clients/eden-harbor.png",
		},
		Label:   "Switch · Android",
		Guide:   "https://github.com/shulinbao/eden-harbor",
		DescKey: "downloads.community.edenharbor",
		Author:  "shulinbao",
	},
	{
		download: download{
			Name:    "OpenPak HOME",
			Console: "Switch",
			Kind:    "downloads.kind.homebrew",
			URL:     "https://github.com/tiderunner/OpenPak-Home/releases/latest",
			Icon:    "/static/clients/openpak-home.jpg",
		},
		Label:   "Switch",
		Guide:   "https://github.com/tiderunner/OpenPak-Home",
		DescKey: "downloads.community.openpakhome",
		Author:  "tiderunner",
	},
}

// staticPage serves a page that is only text, for signed-in and signed-out
// visitors alike.
func (s *Server) staticPage(name, titleKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := s.viewerOf(w, r)
		s.render(w, http.StatusOK, legalTemplate(name, i18n.FromRequest(r)), s.data(r, v, i18n.T(i18n.FromRequest(r), titleKey)))
	}
}

// legalTemplate picks the template for a legal page: the English text is
// <name>.html, each translation <name>_<lang>.html (e.g. terms_pt-BR.html).
func legalTemplate(name, lang string) string {
	if lang == "en" || lang == "" {
		return name + ".html"
	}
	return name + "_" + lang + ".html"
}

// securityTxt is RFC 9116. Expires is fixed on purpose: when it lapses, someone
// has to look at the file again rather than a date that renews itself.
const securityTxt = "Contact: mailto:" + ContactEmail + `
Expires: 2027-10-23T00:00:00Z
Policy: https://github.com/openpak/.github/blob/main/SECURITY.md
Preferred-Languages: en
Canonical: https://openpak.org/.well-known/security.txt
`

func handleSecurityTxt(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(securityTxt))
}

func (s *Server) handleRegisterForm(w http.ResponseWriter, r *http.Request) {
	v := s.viewerOf(w, r)
	if v != nil {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	d := s.data(r, nil, i18n.T(i18n.FromRequest(r), "nav.register"))
	type reg struct {
		baseData
		Closed      bool
		Countries   []country
		MaxBirthday string
		Turnstile   string
		MinAge      int
	}
	// No date in the future, and no JavaScript to enforce it.
	s.render(w, http.StatusOK, "register.html", reg{d, !d.RegOpen, countriesForLang(d.Lang), time.Now().Format("2006-01-02"), s.Turnstile.Key(), s.MinAge})
}

func (s *Server) handleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.DB.GetSiteConfig(r.Context())
	if err == nil && !cfg.RegistrationsOpen {
		s.render(w, http.StatusForbidden, "message.html", struct {
			baseData
			Message string
		}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "nav.register")), i18n.T(i18n.FromRequest(r), "auth.register.closed")})
		return
	}
	if !s.AuthLimit.Allow(clientKey(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !s.humanCheck(w, r, "nav.register") {
		return
	}
	email := normalizeEmail(r.PostFormValue("email"))
	password := r.PostFormValue("password")
	display := strings.TrimSpace(r.PostFormValue("display_name"))
	country := strings.TrimSpace(r.PostFormValue("country"))
	birthday := strings.TrimSpace(r.PostFormValue("birthday"))
	if err := accounts.CheckAge(birthday, s.MinAge, time.Now()); err != nil {
		msg := i18n.T(i18n.FromRequest(r), "auth.birthday.invalid")
		if errors.Is(err, accounts.ErrTooYoung) {
			msg = fmt.Sprintf(i18n.T(i18n.FromRequest(r), "auth.register.tooyoung"), s.MinAge)
		}
		s.render(w, http.StatusBadRequest, "message.html", struct {
			baseData
			Message string
		}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "nav.register")), msg})
		return
	}
	// A taken-but-unverified address makes the core mail again, so the mail
	// budget is spent here too; past it the answer is the same, and no mail.
	if !accounts.MailAllowed(s.MailLimit, email) {
		s.render(w, http.StatusOK, "message.html", struct {
			baseData
			Message string
		}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "nav.register")), i18n.T(i18n.FromRequest(r), "auth.register.sent")})
		return
	}
	// Enumeration resistance is enforced by the core: taken-but-unverified
	// emails resend, and the response shape is identical.
	if err := s.Core.RegisterWithProfile(r.Context(), email, password, display, r.PostFormValue("handle"), country, birthday); err != nil {
		if message := core.HandleErrorMessage(err); message != "" {
			s.render(w, http.StatusBadRequest, "message.html", struct {
				baseData
				Message string
			}{s.data(r, nil, "Choose a handle"), message})
			return
		}
		s.log.Info("register rejected", "err", err)
	}
	s.render(w, http.StatusOK, "message.html", struct {
		baseData
		Message string
	}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "nav.register")), i18n.T(i18n.FromRequest(r), "auth.register.sent")})
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	err := s.Core.VerifyEmail(r.Context(), r.URL.Query().Get("token"))
	msg := i18n.T(i18n.FromRequest(r), "auth.verify.ok")
	loginURL := "/login?next=%2Faccount%2Fsaves"
	if err != nil {
		msg = i18n.T(i18n.FromRequest(r), "auth.verify.bad")
		loginURL = "/login"
	}
	s.render(w, http.StatusOK, "verify.html", struct {
		baseData
		Message  string
		LoginURL string
	}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "page.verify")), msg, loginURL})
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	next := linkNext(r.URL.Query().Get("next"))
	if v := s.viewerOf(w, r); v != nil {
		http.Redirect(w, r, cmp.Or(next, "/account"), http.StatusSeeOther)
		return
	}
	s.render(w, http.StatusOK, "login.html", struct {
		baseData
		Next string
	}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.login.title")), next})
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.AuthLimit.Allow(clientKey(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	email := normalizeEmail(r.PostFormValue("email"))
	password := r.PostFormValue("password")

	// WEB-01/WEB-02: log in through the core's HTTP route and bind the website
	// cookie to the core session id. A 2FA account gets a challenge instead of
	// a session, and the second step asks for the code.
	coreSession, err := s.Core.Login(r.Context(), email, password)
	s.afterLogin(w, r, email, coreSession, err)
}

// afterLogin answers a sign-in or a restore: a session finishes it, a 2FA
// account gets its second step, and a closed account (the password was right)
// is offered its restore until the erasure date.
func (s *Server) afterLogin(w http.ResponseWriter, r *http.Request, email, coreSession string, err error) {
	var challenge *core.LoginChallenge
	var pending *core.DeletionPending
	switch {
	case errors.As(err, &challenge):
		s.renderLogin2FA(w, r, http.StatusOK, challenge.Challenge, "")
	case errors.As(err, &pending):
		s.renderLoginRestore(w, r, email, pending.EraseAfter)
	case errors.Is(err, core.ErrErasureStarted):
		s.loginFailed(w, r, http.StatusGone, "auth.restore.gone")
	case err != nil:
		s.loginFailed(w, r, http.StatusUnauthorized, "auth.login.failed")
	default:
		s.finishLogin(w, r, coreSession)
	}
}

// loginRestoreView offers a closed account its restore. The password is asked
// again rather than carried in the page.
type loginRestoreView struct {
	baseData
	Email   string
	Message string
	Next    string // where to go once signed in (linkNext); "" is /account
}

func (s *Server) renderLoginRestore(w http.ResponseWriter, r *http.Request, email string, eraseAfter time.Time) {
	lang := i18n.FromRequest(r)
	when := i18n.T(lang, "auth.restore.soon")
	if !eraseAfter.IsZero() {
		when = i18n.Date(lang, eraseAfter)
	}
	s.render(w, http.StatusOK, "login_restore.html", loginRestoreView{
		baseData: s.data(r, nil, i18n.T(lang, "auth.restore.title")),
		Email:    email,
		Message:  strings.ReplaceAll(i18n.T(lang, "auth.restore.sub"), "{date}", when),
		Next:     linkNext(r.PostFormValue("next")),
	})
}

// handleLoginRestore reopens a closed account with its password and signs in.
func (s *Server) handleLoginRestore(w http.ResponseWriter, r *http.Request) {
	if !s.AuthLimit.Allow(clientKey(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	email := normalizeEmail(r.PostFormValue("email"))
	coreSession, err := s.Core.RestoreLogin(r.Context(), email, r.PostFormValue("password"))
	s.afterLogin(w, r, email, coreSession, err)
}

// login2FAView is the second sign-in step. The challenge is the core's own:
// ten minutes, single use, burned after five wrong codes, and worthless
// without the code, so a hidden field is as safe a place for it as any.
type login2FAView struct {
	baseData
	Challenge string
	Error     string
	Next      string // carried from the first step (linkNext)
}

func (s *Server) renderLogin2FA(w http.ResponseWriter, r *http.Request, status int, challenge, errKey string) {
	v := login2FAView{baseData: s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.2fa.title")), Challenge: challenge,
		Next: linkNext(r.PostFormValue("next"))}
	if errKey != "" {
		v.Error = i18n.T(i18n.FromRequest(r), errKey)
	}
	s.render(w, status, "login_2fa.html", v)
}

// handleLogin2FASubmit is the second step: the challenge from the first and a
// code from the authenticator app, or one recovery code.
func (s *Server) handleLogin2FASubmit(w http.ResponseWriter, r *http.Request) {
	if !s.AuthLimit.Allow(clientKey(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	challenge := r.PostFormValue("challenge")
	code, recovery := accounts.SplitSecondFactor(r.PostFormValue("code"))
	if challenge == "" || (code == "" && recovery == "") {
		s.renderLogin2FA(w, r, http.StatusBadRequest, challenge, "auth.2fa.missing")
		return
	}
	coreSession, err := s.Core.Login2FA(r.Context(), challenge, code, recovery)
	switch {
	case err == nil:
		s.finishLogin(w, r, coreSession)
	case errors.Is(err, core.ErrInvalidCode):
		// A wrong code and a spent challenge look the same from here; the
		// core burns the challenge after five tries, and then only a fresh
		// sign-in helps, which the page offers.
		s.renderLogin2FA(w, r, http.StatusUnauthorized, challenge, "auth.2fa.wrong")
	case errors.Is(err, core.ErrTwoFactorLocked):
		s.loginFailed(w, r, http.StatusTooManyRequests, "auth.2fa.locked")
	default:
		s.log.Error("login 2fa", "err", err)
		s.loginFailed(w, r, http.StatusBadGateway, "msg.error")
	}
}

func (s *Server) loginFailed(w http.ResponseWriter, r *http.Request, status int, key string) {
	d := s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.login.title"))
	if next := r.PostFormValue("next"); helpDestination(next) {
		d.SignInNext = next
	}
	s.render(w, status, "message.html", struct {
		baseData
		Message string
	}{d, i18n.T(d.Lang, key)})
}

// finishLogin turns a fresh core session into a website session. Whoami
// (CR-4) names the account; the password is never checked a second time.
func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request, coreSession string) {
	acct, err := s.Core.Whoami(r.Context(), coreSession)
	if err != nil {
		// Login worked core-side but the session could not be resolved; keep
		// the user signed out rather than serving a half session.
		_ = s.Core.Logout(context.Background(), coreSession)
		s.log.Error("whoami", "err", err)
		s.loginFailed(w, r, http.StatusInternalServerError, "msg.error")
		return
	}
	if acct.Status == "banned" {
		_ = s.Core.Logout(context.Background(), coreSession)
		s.loginFailed(w, r, http.StatusForbidden, "auth.login.banned")
		return
	}
	if err := s.DB.PutWebSession(r.Context(), store.WebSession{
		CoreSessionID: coreSession, AccountID: acct.ID,
	}); err != nil {
		_ = s.Core.Logout(context.Background(), coreSession)
		s.log.Error("put web session", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.profiles().Put(coreSession, profilecache.Profile{DisplayName: acct.DisplayName, Email: acct.Email})
	s.Sessions.SetCookie(w, coreSession)
	http.Redirect(w, r, cmp.Or(linkNext(r.PostFormValue("next")), "/account"), http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	v := s.viewerOf(w, r)
	if v != nil {
		if err := r.ParseForm(); err != nil || !s.Sessions.CheckCSRF(v.CoreSessionID, r.PostFormValue("csrf")) {
			http.Error(w, "invalid CSRF token", http.StatusForbidden)
			return
		}
		if err := s.Core.Logout(r.Context(), v.CoreSessionID); err != nil {
			s.log.Info("logout", "err", err)
		}
		_ = s.DB.DeleteWebSession(r.Context(), v.CoreSessionID)
	}
	s.Sessions.ClearCookie(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleForgotForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "forgot.html", struct {
		baseData
		Turnstile string
	}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.forgot.title")), s.Turnstile.Key()})
}

func (s *Server) handleForgotSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.AuthLimit.Allow(clientKey(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !s.humanCheck(w, r, "auth.forgot.title") {
		return
	}
	// Core-side enumeration resistance: identical response either way, and
	// past the per-address budget no mail is sent.
	if email := normalizeEmail(r.PostFormValue("email")); accounts.MailAllowed(s.MailLimit, email) {
		_ = s.Core.ForgotPassword(r.Context(), email)
	}
	s.render(w, http.StatusOK, "message.html", struct {
		baseData
		Message string
	}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.forgot.title")), i18n.T(i18n.FromRequest(r), "auth.forgot.sent")})
}

func (s *Server) handleResetForm(w http.ResponseWriter, r *http.Request) {
	type reset struct {
		baseData
		Token string
	}
	s.render(w, http.StatusOK, "reset.html", reset{s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.reset.title")), r.URL.Query().Get("token")})
}

func (s *Server) handleResetSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.AuthLimit.Allow(clientKey(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	err := s.Core.ResetPassword(r.Context(), r.PostFormValue("token"), r.PostFormValue("password"))
	if err != nil {
		s.render(w, http.StatusOK, "message.html", struct {
			baseData
			Message string
		}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "auth.forgot.title")), i18n.T(i18n.FromRequest(r), "auth.reset.bad")})
		return
	}
	// The core revoked every web session on reset; the website must forget
	// its index rows and bearer tokens for this account too. We do not know
	// the account id without the password, so expiry + core-side revocation
	// do the enforcement; local rows die on next use.
	redirectMsg(w, r, "/login", "pwreset")
}

// clientKey is the visitor's address behind Cloudflare and Traefik (internal/clientip).
func clientKey(r *http.Request) string { return clientip.Of(r) }

// humanCheck verifies the form's Turnstile answer when Turnstile is configured,
// and answers the request itself when it fails. Cloudflare not answering is a
// failure too: the check fails closed.
func (s *Server) humanCheck(w http.ResponseWriter, r *http.Request, titleKey string) bool {
	err := s.Turnstile.Verify(r.Context(), r.PostFormValue(turnstile.FormField), clientKey(r))
	if err == nil {
		return true
	}
	if !errors.Is(err, turnstile.ErrFailed) {
		s.log.Error("turnstile", "err", err)
	}
	lang := i18n.FromRequest(r)
	s.render(w, http.StatusBadRequest, "message.html", struct {
		baseData
		Message string
	}{s.data(r, nil, i18n.T(lang, titleKey)), i18n.T(lang, "auth.human.failed")})
	return false
}

func normalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// fmtFriendCode renders a link subject as SW- plus dash-separated groups of
// four when the adapter stored 12 or 16 hex digits (both are in the wild;
// the subject is adapter-owned, CR-3). Anything else is shown verbatim.
// Deprecated: a link subject is a console user id, not a friend code. Kept
// only for the Wii U/3DS namespaces whose subjects really are hex ids.
func fmtFriendCode(subject string) string {
	hex := make([]rune, 0, 16)
	for _, c := range subject {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
			hex = append(hex, c)
		case c == '-':
		default:
			return subject
		}
	}
	if len(hex) != 12 && len(hex) != 16 {
		return subject
	}
	groups := make([]string, 0, 4)
	for i := 0; i < len(hex); i += 4 {
		groups = append(groups, string(hex[i:i+4]))
	}
	return "SW-" + strings.Join(groups, "-")
}

// AssetVersion is the fingerprint appended to static URLs; admin templates share the layout,
// so they need it too.
func AssetVersion() string { return assetVersion() }

// assetVersion hashes the files served from web/static, once per process. A new deploy has a
// new binary, so a new fingerprint, so browsers and caches fetch the new files.
var assetVersion = sync.OnceValue(func() string {
	h := sha256.New()
	filepath.WalkDir("web/static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err == nil {
			h.Write([]byte(path))
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:10]
})

// titleArt is the cover tiles in web/static/art/titles (scripts/title-art), listed once
// per process like assetVersion: a deploy that adds tiles is a new process.
var titleArt = sync.OnceValue(func() titleart.Set {
	return titleart.Load(filepath.Join("web/static", titleart.Dir))
})

// artPath is the URL of a non-Switch title's cover tile, fingerprinted like every static
// file, or "" when it has none and draws its console's mark.
func artPath(console, name string) string {
	if p := titleArt().Path(console, name); p != "" {
		return p + "?v=" + assetVersion()
	}
	return ""
}

// adapterProxy forwards the console-link pages to the Switch adapter, so they are served under
// openpak.org's certificate. Only /link is proxied: nothing else of the adapter is exposed.
func adapterProxy(target string) http.Handler {
	u, err := url.Parse(target)
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "link service is not configured", http.StatusServiceUnavailable)
		})
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "the link service is unavailable", http.StatusBadGateway)
	}
	return proxy
}

// handleLang stores the footer's language choice and returns to the page it
// came from (same-site paths only).
func (s *Server) handleLang(w http.ResponseWriter, r *http.Request) {
	if l := i18n.Match(r.URL.Query().Get("l")); l != "" {
		http.SetCookie(w, &http.Cookie{Name: i18n.CookieName, Value: l, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: s.Sessions.Secure, SameSite: http.SameSiteLaxMode})
	}
	back := r.URL.Query().Get("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.HasPrefix(back, "/\\") {
		back = "/"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
