// Package admin serves role-gated moderation and operator pages (WEB-06,
// WEB-07). Authorization is fail-closed: only account ids listed in
// WEBSITE_ADMIN_ACCOUNT_IDS may open any /admin route. Account search,
// ban/unban and the reports queue go through the core's Moderation service
// (CR-5, CR-6) — the website never touches core storage.
package admin

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/erasure"
	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/netmap"
	newsv1 "github.com/openpak/website/internal/newspb"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/profilecache"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/saves"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

// Server hosts the admin surface.
type Server struct {
	// Federation is set by main; nil hides the region page's actions.
	Federation core.Federation
	// Operators holds region-node applications; nil hides the review page.
	Operators store.OperatorStore
	// Moderation is the core's account search, bans and reports; nil says
	// "not configured" on /admin/users and /admin/reports.
	Moderation core.Moderation
	// Erasure restores a closed account within its grace period and says
	// when one will be erased; nil hides the restore button.
	Erasure ErasureCore
	// ErasureReport lists every service the erasure finaliser depends on and
	// its latest result; nil leaves /admin/erasure empty.
	ErasureReport func() []erasure.StepReport
	Core          core.Events
	// Profiles is the core read-through cache for the header name and email; nil shows none.
	Profiles *profilecache.Cache
	DB       store.Store
	Sessions sessionView
	AdminIDs []string

	// What the monitor reads. Every one is optional: nil (or an empty URL)
	// renders as "not configured", never as an error page.
	CoreHTTP healthChecker
	Activity func(context.Context) ([]core.TitleActivity, error)
	Media    healthChecker
	Players  interface {
		PlayerCounts(ctx context.Context) ([]core.TitlePlayers, map[string]int, int, error)
	}
	Saves *saves.Client
	Chat  *chat.Client
	// PushOn says the notifier runs, so its cursor is expected to move.
	PushOn bool
	// StatusAPI is the availability page's JSON (STATUS_API_URL).
	StatusAPI string
	// News is the news service's operator gRPC; nil says "not configured".
	News newsv1.NewsClient
	// Mods is the mods service's curation API; nil says "not configured".
	Mods *ModsAPI
	// Registry is the registry service's read-only status; nil says "not configured".
	Registry *RegistryAPI
	// Ops is the host agents behind /admin/services; nil says "not configured".
	Ops *OpsAPI
	// Support is the help-ticket service behind /admin/tickets; nil says "not configured".
	Support *support.Service
	// ConsoleNews is the news service's admin API behind /admin/console-news
	// (the Switch News tab); nil hides the section.
	ConsoleNews *ConsoleNewsAPI
	// Store is nx-baas's store admin API behind /admin/store; nil hides the section.
	Store *StoreAPI
	// Rewards is the points service behind /admin/rewards (the abuse queue and totals); nil hides the section.
	Rewards *rewards.Client
	// Pakka is the publisher's admin API behind /admin/pakka (the approval queue); nil hides the section.
	Pakka *PakkaAPI
	// CrashFiles holds crash-report attachments; nil means reports carry none.
	CrashFiles *attachments.Store
	// Logs is the service-log database behind /admin/logs; nil says "not configured".
	Logs LogSource
	// NetMap builds the graph behind /admin/network; nil says "not configured".
	NetMap *netmap.Service

	tmpl *template.Template
	log  *slog.Logger
}

// sessionView is the minimal session interface admin needs (avoids an
// import cycle with pages).
type sessionView interface {
	CoreSessionID(r *http.Request) string
	CSRFToken(coreSessionID string) string
	CheckCSRF(coreSessionID, token string) bool
}

// New builds the admin server.
func New(tpl *template.Template, coreEvents core.Events, db store.Store, sessions sessionView, adminIDs []string, log *slog.Logger) *Server {
	return &Server{Core: coreEvents, DB: db, Sessions: sessions, AdminIDs: adminIDs, tmpl: tpl, log: log}
}

// Shared layout and error pages use the ordinary sign-in route for admin requests.
func (base) SignInHref() string { return "/login" }

type base struct {
	// The optional sections this deployment configures, so the overview can
	// leave the others' cards out too.
	ShowConsoleNews, ShowStore, ShowRewards, ShowLogs bool
	// Same fingerprint the public pages use: _layout.html is shared, and without this field
	// every admin page fails to render.
	Asset  string
	Lang   string
	Title  string
	User   adminUser
	Flash  string
	Banner string
	CSRF   string
	Path   string
	Admin  bool
	// Theme is always nil here: the shared layout reads it, and /admin keeps its own look.
	Theme *noTheme
	Nav   []navLink
	// Updates is how many containers have a newer image, for the nav badge.
	Updates int
}

// noTheme has the fields the layout reads from an account's theme.
type noTheme struct {
	CSS         template.CSS
	Light, Dark string
}

// navLink is one entry of the admin sub-nav every admin page carries.
type navLink struct {
	Href, Label string
	Current     bool
}

// adminNav is the sub-nav, in reading order. One list, so a new page is one
// line here rather than an edit to every template.
var adminNav = []struct{ href, key string }{
	{"/admin", "admin.nav.overview"},
	{"/admin/monitor", "admin.monitor"},
	{"/admin/reliability", "admin.reliability"},
	{"/admin/services", "admin.services"},
	{"/admin/network", "admin.network"},
	{"/admin/news", "admin.news"},
	{"/admin/pakka", "admin.pakka"},
	{"/admin/console-news", "admin.cnews"},
	{"/admin/store", "admin.store"},
	{"/admin/titles", "admin.titles"},
	{"/admin/mods", "admin.mods"},
	{"/admin/nodes", "admin.nodes"},
	{"/admin/registry", "admin.registry"},
	{"/admin/config", "admin.nav.config"},
	{"/admin/events", "admin.nav.events"},
	{"/admin/logs", "admin.logs"},
	{"/admin/users", "admin.nav.users"},
	{"/admin/erasure", "admin.erasure"},
	{"/admin/rewards", "admin.rewards"},
	{"/admin/reports", "admin.reports"},
	{"/admin/tickets", "admin.tickets"},
	{"/admin/crashes", "admin.crashes"},
}

// navFor draws the sub-nav; hidden names the sections this deployment does
// not configure (console news and the store disappear rather than say so).
func navFor(path string, hidden ...string) []navLink {
	out := make([]navLink, 0, len(adminNav))
	for _, n := range adminNav {
		if slices.Contains(hidden, n.href) {
			continue
		}
		// A section owns its sub-pages (/admin/news/new is News), except the
		// overview, which would otherwise own everything.
		cur := path == n.href || (n.href != "/admin" && strings.HasPrefix(path, n.href+"/"))
		out = append(out, navLink{n.href, i18n.T("en", n.key), cur})
	}
	return out
}

// hiddenSections are the optional sections without a backend.
func (s *Server) hiddenSections() []string {
	var out []string
	if s.ConsoleNews == nil {
		out = append(out, "/admin/console-news")
	}
	if s.Pakka == nil {
		out = append(out, "/admin/pakka")
	}
	if s.Store == nil {
		out = append(out, "/admin/store")
	}
	if s.Rewards == nil {
		out = append(out, "/admin/rewards")
	}
	if s.Logs == nil {
		out = append(out, "/admin/logs")
	}
	return out
}

// adminUser matches the field shape the shared templates expect.
type adminUser struct{ DisplayName, Email, AvatarURL string }

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) (store.WebSession, bool) {
	id := s.Sessions.CoreSessionID(r)
	if id == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return store.WebSession{}, false
	}
	ws, err := s.DB.GetWebSession(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return store.WebSession{}, false
	}
	if !slices.Contains(s.AdminIDs, ws.AccountID) {
		s.render(w, http.StatusForbidden, "message.html", struct {
			base
			Message string
		}{s.page(r, ws, "Admin"), i18n.T("en", "admin.denied")})
		return ws, false
	}
	return ws, true
}

// adminUser reads the admin's name and email through the core cache.
func (s *Server) adminUser(r *http.Request, ws store.WebSession) adminUser {
	p := s.Profiles.Get(r.Context(), ws.CoreSessionID)
	return adminUser{DisplayName: p.DisplayName, Email: p.Email}
}

// page is the shared view base. CSRF is filled for every page so the admin
// forms and the layout's sign-out form both carry a valid token.
func (s *Server) page(r *http.Request, ws store.WebSession, title string) base {
	return base{Asset: pages.AssetVersion(), Admin: true, Path: r.URL.Path, Lang: "en", Title: title,
		User: s.adminUser(r, ws), CSRF: s.Sessions.CSRFToken(ws.CoreSessionID),
		Nav: navFor(r.URL.Path, s.hiddenSections()...), ShowConsoleNews: s.ConsoleNews != nil, ShowStore: s.Store != nil, ShowRewards: s.Rewards != nil, ShowLogs: s.Logs != nil, Updates: s.pendingUpdates(r.Context())}
}

func (s *Server) pendingUpdates(ctx context.Context) int {
	if s.Ops == nil {
		return 0
	}
	return s.Ops.Pending(ctx)
}

// authorizePost is authorize plus the CSRF check every state-changing admin
// form needs; the SameSite cookie alone is not the defence.
func (s *Server) authorizePost(w http.ResponseWriter, r *http.Request) (store.WebSession, bool) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return ws, false
	}
	// Multipart forms (ticket replies with a file) are parsed too, so the csrf
	// field is visible; files over 1 MiB spill to disk, never to memory.
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return ws, false
		}
	} else if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return ws, false
	}
	if !s.Sessions.CheckCSRF(ws.CoreSessionID, r.PostFormValue("csrf")) {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return ws, false
	}
	return ws, true
}

func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("admin template", "name", name, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// RegisterRoutes mounts /admin routes. Authorization runs per request.
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin", s.handleDashboard)
	mux.HandleFunc("GET /admin/monitor", s.handleMonitor)
	mux.HandleFunc("GET /admin/reliability", s.handleReliability)
	mux.HandleFunc("GET /admin/services", s.handleServices)
	mux.HandleFunc("GET /admin/network", s.handleNetwork)
	mux.HandleFunc("GET /admin/network/data", s.handleNetworkData)
	mux.HandleFunc("POST /admin/services/action", s.handleServiceAction)
	mux.HandleFunc("POST /admin/services/check", s.handleServicesCheck)
	mux.HandleFunc("GET /admin/news", s.handleNews)
	mux.HandleFunc("GET /admin/news/new", s.handleNewsNew)
	mux.HandleFunc("POST /admin/news", s.handleNewsSave)
	mux.HandleFunc("GET /admin/news/{id}", s.handleNewsEdit)
	mux.HandleFunc("POST /admin/news/{id}", s.handleNewsSave)
	mux.HandleFunc("POST /admin/news/{id}/publish", s.handleNewsPublish)
	mux.HandleFunc("POST /admin/news/{id}/unpublish", s.handleNewsPublish)
	mux.HandleFunc("GET /admin/pakka", s.handlePakka)
	mux.HandleFunc("POST /admin/pakka/advice", s.handlePakka)
	mux.HandleFunc("POST /admin/pakka/community", s.handleCommunityDraft)
	mux.HandleFunc("POST /admin/pakka/kill", s.handlePakkaKill)
	mux.HandleFunc("GET /admin/pakka/splatfest", s.handlePakkaSplatfest)
	mux.HandleFunc("POST /admin/pakka/splatfest/propose", s.handlePakkaSplatfestSubmit)
	mux.HandleFunc("POST /admin/pakka/splatfest/reward", s.handlePakkaSplatfestRewardSubmit)
	mux.HandleFunc("POST /admin/pakka/splatfest/s3/{id}/cancel", s.handlePakkaSplatfestCancelS3)
	mux.HandleFunc("GET /admin/pakka/events", s.handlePakkaEvents)
	mux.HandleFunc("POST /admin/pakka/events/propose", s.handlePakkaEventsSubmit)
	mux.HandleFunc("POST /admin/pakka/events/reward", s.handlePakkaEventsRewardSubmit)
	mux.HandleFunc("POST /admin/pakka/events/{kind}/{id}/cancel", s.handlePakkaEventsCancel)
	mux.HandleFunc("GET /admin/pakka/{id}", s.handlePakkaDraft)
	mux.HandleFunc("POST /admin/pakka/{id}/{action}", s.handlePakkaDecide)
	mux.HandleFunc("GET /admin/titles", s.handleTitles)
	mux.HandleFunc("POST /admin/titles", s.handleTitleSave)
	mux.HandleFunc("GET /admin/mods", s.handleMods)
	mux.HandleFunc("POST /admin/mods/{action}", s.handleModDecision)
	mux.HandleFunc("POST /admin/mods/{id}/{action}", s.handleModDecision)
	mux.HandleFunc("GET /admin/registry", s.handleRegistry)
	mux.HandleFunc("GET /admin/config", s.handleConfig)
	mux.HandleFunc("POST /admin/config", s.handleConfigSave)
	mux.HandleFunc("GET /admin/events", s.handleEvents)
	mux.HandleFunc("GET /admin/erasure", s.handleErasure)
	mux.HandleFunc("GET /admin/logs", s.handleLogs)
	mux.HandleFunc("GET /admin/logs/data", s.handleLogsData)
	mux.HandleFunc("GET /admin/logs/download", s.handleLogsDownload)
	mux.HandleFunc("GET /admin/users", s.handleUsers)
	mux.HandleFunc("GET /admin/rewards", s.handleRewards)
	mux.HandleFunc("POST /admin/rewards/flags/resolve", s.handleRewardsResolve)
	mux.HandleFunc("POST /admin/users/{id}/ban", s.handleBan)
	mux.HandleFunc("POST /admin/users/{id}/restore", s.handleRestore)
	mux.HandleFunc("GET /admin/fair-play", s.fairPlay)
	mux.HandleFunc("POST /admin/fair-play", s.fairPlay)
	mux.HandleFunc("GET /admin/reports", s.handleReports)
	mux.HandleFunc("POST /admin/reports/{id}/resolve", s.handleResolveReport)
	mux.HandleFunc("GET /admin/tickets", s.handleTickets)
	mux.HandleFunc("GET /admin/tickets/{id}", s.handleTicketView)
	mux.HandleFunc("POST /admin/tickets/{id}", s.handleTicketReply)
	mux.HandleFunc("POST /admin/tickets/{id}/{action}", s.handleTicketUpdate)
	mux.HandleFunc("GET /admin/tickets/attachments/{msg}", s.handleTicketAttachment)
	mux.HandleFunc("GET /admin/crashes", s.handleCrashes)
	mux.HandleFunc("GET /admin/crashes/{id}", s.handleCrash)
	mux.HandleFunc("GET /admin/crashes/{id}/attachment", s.handleCrashAttachment)
	mux.HandleFunc("POST /admin/crashes/{id}/resolve", s.handleCrashResolve)
	mux.HandleFunc("POST /admin/crashes/group/{sig}/resolve", s.handleCrashResolve)
	mux.HandleFunc("POST /admin/crashes/{id}/ticket", s.handleCrashTicket)
	mux.HandleFunc("GET /admin/store", s.handleStore)
	mux.HandleFunc("GET /admin/store/new", s.handleStoreNew)
	mux.HandleFunc("POST /admin/store", s.handleStoreSave)
	mux.HandleFunc("GET /admin/store/{id}", s.handleStoreTitle)
	mux.HandleFunc("POST /admin/store/{id}", s.handleStoreSave)
	mux.HandleFunc("POST /admin/store/{id}/icon", s.handleStoreIcon)
	mux.HandleFunc("POST /admin/store/{id}/versions", s.handleStoreUpload)
	mux.HandleFunc("POST /admin/store/{id}/{action}", s.handleStoreAction)
	mux.HandleFunc("GET /admin/console-news", s.handleConsoleNews)
	mux.HandleFunc("POST /admin/console-news/{op}", s.handleConsoleNewsBuild)
	mux.HandleFunc("GET /admin/console-news/channels/new", s.handleCNChannelNew)
	mux.HandleFunc("POST /admin/console-news/channels", s.handleCNChannelSave)
	mux.HandleFunc("GET /admin/console-news/channels/{topic}", s.handleCNChannel)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}", s.handleCNChannelSave)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}/retire", s.handleCNChannelRetire)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}/icon", s.handleCNImage)
	mux.HandleFunc("GET /admin/console-news/channels/{topic}/icon", s.handleCNImageShow)
	mux.HandleFunc("GET /admin/console-news/channels/{topic}/articles/new", s.handleCNArticleNew)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}/articles", s.handleCNArticleSave)
	mux.HandleFunc("GET /admin/console-news/channels/{topic}/articles/{id}", s.handleCNArticle)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}/articles/{id}", s.handleCNArticleSave)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}/articles/{id}/image", s.handleCNImage)
	mux.HandleFunc("GET /admin/console-news/channels/{topic}/articles/{id}/image", s.handleCNImageShow)
	mux.HandleFunc("POST /admin/console-news/channels/{topic}/articles/{id}/{op}", s.handleCNArticleState)
	mux.HandleFunc("GET /admin/nodes", s.handleNodes)
	mux.HandleFunc("POST /admin/nodes", s.handleNodeCreate)
	mux.HandleFunc("POST /admin/nodes/{id}/approve", s.handleNodeApprove)
	mux.HandleFunc("POST /admin/nodes/{id}/waiver", s.handleNodeWaiver)
	mux.HandleFunc("POST /admin/nodes/{id}/rotate-key", s.handleNodeRotateKey)
	mux.HandleFunc("POST /admin/nodes/servers/revoke", s.handleServerRevoke)
	mux.HandleFunc("GET /admin/nodes/applications", s.handleApplications)
	mux.HandleFunc("POST /admin/nodes/applications/{id}/{action}", s.handleApplicationDecide)
	mux.HandleFunc("GET /admin/nodes/locations", s.handleLocations)
	mux.HandleFunc("POST /admin/nodes/locations", s.handleLocationSave)
	mux.HandleFunc("POST /admin/nodes/locations/{code}/delete", s.handleLocationDelete)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	s.render(w, http.StatusOK, "admin.html", s.page(r, ws, i18n.T("en", "admin.title")))
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	cfg, err := s.DB.GetSiteConfig(r.Context())
	if err != nil {
		s.log.Error("get config", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	type cfgView struct {
		base
		store.SiteConfig
	}
	s.render(w, http.StatusOK, "admin_config.html", cfgView{s.page(r, ws, i18n.T("en", "admin.config")), cfg})
}

func (s *Server) handleConfigSave(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	cfg := store.SiteConfig{
		RegistrationsOpen: r.PostFormValue("registrations_open") == "on",
		BannerMessage:     r.PostFormValue("banner"),
	}
	if err := s.DB.SetSiteConfig(r.Context(), cfg); err != nil {
		s.log.Error("set config", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The banner is shown to every visitor, so what it said is part of the record.
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "site_config.update",
		fmt.Sprintf("registrations_open=%t banner=%q", cfg.RegistrationsOpen, cfg.BannerMessage))
	http.Redirect(w, r, "/admin/config", http.StatusSeeOther)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	// Core invalidation events are the durable audit log (WEB-06). The push
	// cursor trails the head by seconds when the notifier runs, so it is where
	// the walk starts; without it the walk starts at the beginning.
	cursor, _ := s.DB.PushCursor(r.Context())
	coreEvents, _, err := newestEvents(r.Context(), s.Core, cursor, 200)
	if err != nil {
		s.log.Error("poll events", "err", err)
	}
	siteAudit, err := s.DB.ListAudit(r.Context(), 100)
	if err != nil {
		s.log.Error("list audit", "err", err)
	}
	type eventsView struct {
		base
		CoreEvents []core.Event
		SiteAudit  []store.AuditEntry
	}
	s.render(w, http.StatusOK, "admin_events.html", eventsView{
		s.page(r, ws, i18n.T("en", "admin.events")),
		coreEvents, siteAudit,
	})
}
