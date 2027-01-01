// Command website serves openpak.org: public landing, account portal,
// moderation pages and the versioned mobile API.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/achievements"
	"github.com/openpak/website/internal/adapter"
	"github.com/openpak/website/internal/admin"
	"github.com/openpak/website/internal/api"
	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/companion"
	"github.com/openpak/website/internal/config"
	"github.com/openpak/website/internal/consolesync"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/discordlink"
	"github.com/openpak/website/internal/erasure"
	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/recomp"
	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/leaderboards"
	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/matchmaking"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/metrics"
	"github.com/openpak/website/internal/netmap"
	"github.com/openpak/website/internal/netprofile"
	"github.com/openpak/website/internal/news"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/pakkachat"
	"github.com/openpak/website/internal/pctl"
	"github.com/openpak/website/internal/profilecache"
	"github.com/openpak/website/internal/push"
	"github.com/openpak/website/internal/ratelimit"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/saves"
	"github.com/openpak/website/internal/session"
	"github.com/openpak/website/internal/sso"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/supervision"
	"github.com/openpak/website/internal/support"
	"github.com/openpak/website/internal/titlestorage"
	"github.com/openpak/website/internal/turnstile"
	"github.com/openpak/website/internal/xbl"
)

func main() {
	// WEBSITE_LOG_LEVEL=debug also logs every request; anything else is info.
	level := slog.LevelInfo
	if os.Getenv("WEBSITE_LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Website-owned Postgres.
	db, err := store.New(ctx, cfg.SiteDatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	go func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if err := db.PurgeMentions(ctx); err != nil && ctx.Err() == nil {
				log.Warn("mention cleanup failed")
			}
			if err := db.PurgeCalls(ctx); err != nil && ctx.Err() == nil {
				log.Warn("private call history cleanup failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	// Core clients: versioned HTTP + gRPC contracts only.
	coreHTTP, err := core.NewHTTP(cfg.CoreBaseURL, cfg.CoreHTTPTimeout)
	if err != nil {
		return err
	}
	// The OpenPak password is also the Wii U / 3DS console password: sign-in and password change
	// hand it to nn-account in the background (internal/consolesync).
	var nnForSync *adapter.Client
	if u := os.Getenv("NN_ACCOUNT_INTERNAL_URL"); u != "" {
		nnForSync = adapter.New(u, os.Getenv("NN_ACCOUNT_INTERNAL_KEY"))
	}
	var coreHTTPSync core.HTTP = consolesync.New(coreHTTP, nnForSync, log)
	coreGRPC, err := core.DialGRPC(cfg.CoreGRPCAddr, cfg.CoreInternalKey)
	if err != nil {
		return err
	}
	defer coreGRPC.Close()

	sessions := session.New(cfg.SessionCookieName, cfg.SessionSecret, cfg.Environment == "production", cfg.CoreSessionTTL)

	// Avatars live in Postgres. Files left on the old media volume are copied
	// in once (keys already present are kept); the directory is never touched.
	mediaStore := media.NewPGStorage(db.Pool())
	if n, k, err := mediaStore.ImportDir(ctx, cfg.MediaDir); err != nil {
		log.Warn("media import from directory failed", "dir", cfg.MediaDir, "imported", n, "already_present", k, "err", err)
	} else if n+k > 0 {
		log.Info("media import from directory", "imported", n, "already_present", k)
	}
	mediaSvc := media.New(mediaStore)
	// Every stored avatar also goes to the core's Media service (CR-2), so
	// adapters can serve it to consoles. Best effort: a failure is logged.
	mediaSvc.Publisher, mediaSvc.Log = coreGRPC, log

	tmpl, err := pages.LoadTemplates()
	if err != nil {
		return err
	}

	pageSrv := pages.New(tmpl, log)
	pageSrv.Core = coreHTTPSync
	pageSrv.Identity = coreGRPC
	pageSrv.Mii = coreGRPC
	pageSrv.Social = coreGRPC
	pageSrv.Moderation = coreGRPC
	pageSrv.Links = coreGRPC
	pageSrv.Federation = coreGRPC
	pageSrv.Operators = db
	pageSrv.Events = coreGRPC
	pageSrv.Invites = coreGRPC
	pageSrv.AccountCount = coreGRPC.CountActiveAccounts
	pageSrv.Playtime = coreGRPC
	pageSrv.DB = db
	pageSrv.Media = mediaSvc
	pageSrv.Sessions = sessions
	pageSrv.Production = cfg.Environment == "production"
	pageSrv.AdminAccountIDs = cfg.AdminAccountIDs
	pageSrv.AuthLimit = ratelimit.New(20, time.Minute)
	pageSrv.MediaLimit = ratelimit.New(5, time.Hour)
	pageSrv.MailLimit = accounts.NewMailLimit()
	pageSrv.MinAge = cfg.MinAge
	pageSrv.Turnstile = turnstile.New(cfg.TurnstileSiteKey, cfg.TurnstileSecret)
	if pageSrv.Turnstile == nil {
		log.Warn("turnstile: WEBSITE_TURNSTILE_SITE_KEY/WEBSITE_TURNSTILE_SECRET not set; signup and password-reset bot checks are off")
	}
	log.Info("signup minimum age", "years", cfg.MinAge)
	savesCli := saves.New(os.Getenv("SAVES_URL"), os.Getenv("SAVES_INTERNAL_KEY"))
	if savesCli == nil {
		log.Info("saves: SAVES_URL not set; the saves page says so and the API answers 503")
	}
	pageSrv.Saves = savesCli

	chatCli := chat.New(os.Getenv("CHAT_URL"), os.Getenv("CHAT_INTERNAL_KEY"))
	communityChat := chat.New(os.Getenv("COMMUNITY_CHAT_URL"), os.Getenv("COMMUNITY_CHAT_KEY"))
	if chatCli == nil {
		log.Info("chat: CHAT_URL not set; the chat page says so and the API answers 503")
	}
	pageSrv.Chat = chatCli
	if chatCli != nil {
		members := map[string]bool{}
		for _, id := range strings.Split(os.Getenv("COMMUNITY_ACCOUNT_IDS"), ",") {
			if id = strings.TrimSpace(id); id != "" {
				members[id] = true
			}
		}
		backend := communityChat
		openEnrollment := os.Getenv("COMMUNITY_OPEN_ENROLLMENT") == "1"
		chatCli.CommunityBackend = backend
		pageSrv.CommunityMember = func(id string) bool {
			return backend != nil && backend.Key != "" && id != "" && (openEnrollment || members[id])
		}
		chatCli.CommunityEligible = func(ctx context.Context, id string) bool {
			return pageSrv.CommunityMember(id) && pageSrv.PakkaEligible(ctx, id)
		}
	}

	// The neutral leaderboards core: only its health (/healthz/leaderboards) and account erasure
	// concern the site; the rankings it shows come through the rankings contract.
	lbCli := leaderboards.New(os.Getenv("LEADERBOARDS_URL"), os.Getenv("LEADERBOARDS_INTERNAL_KEY"))
	if lbCli == nil {
		log.Info("leaderboards: LEADERBOARDS_URL not set; no health route and no erasure step")
	}

	// The neutral achievements core: only its health (/healthz/achievements) and account erasure
	// concern the site; PS3 trophies still come through np-trophy's private API, which fronts it.
	achCli := achievements.New(os.Getenv("ACHIEVEMENTS_URL"), os.Getenv("ACHIEVEMENTS_INTERNAL_KEY"))
	if achCli == nil {
		log.Info("achievements: ACHIEVEMENTS_URL not set; no health route and no erasure step")
	}

	// /link: xbl's private approval API (device-code sign-in for games). The key
	// defaults to the shared WEBSITE_INTERNAL_KEY, which xbl also defaults to.
	pageSrv.XBL = xbl.New(os.Getenv("XBL_INTERNAL_URL"), cmp.Or(os.Getenv("XBL_INTERNAL_KEY"), os.Getenv("WEBSITE_INTERNAL_KEY")))
	if pageSrv.XBL == nil {
		log.Info("link: XBL_INTERNAL_URL not set; /link says linking is unavailable")
	}
	pageSrv.LinkLimit = ratelimit.New(20, 10*time.Minute)

	apiSrv := api.New(coreHTTPSync, coreGRPC, coreGRPC, coreGRPC, coreGRPC, db, sessions, mediaSvc, log)
	apiSrv.Federation = coreGRPC
	apiSrv.Moderation = coreGRPC
	apiSrv.Saves = savesCli
	// Parental controls: nx-baas owns the device records because the console
	// asks it for them; the app reaches them through /api/v1/me/parental-*.
	parentalCli := pctl.New(os.Getenv("NX_BAAS_URL"), os.Getenv("NX_BAAS_INTERNAL_KEY"))
	if parentalCli == nil {
		log.Info("parental controls: NX_BAAS_URL not set; the page says so and the API answers 503")
	}
	apiSrv.Parental = parentalCli
	// Account-level supervision (the parental controls core): Pakka, the Discord lookup and the
	// parent page ask it, and an unreachable core counts as supervised.
	sup, err := supervision.New(os.Getenv("PARENTAL_GRPC_ADDR"), os.Getenv("PARENTAL_HTTP_URL"), os.Getenv("PARENTAL_INTERNAL_KEY"), os.Getenv("WEBSITE_PARENTAL_KEY"))
	if err != nil {
		return err
	}
	if sup == nil {
		log.Warn("parental controls core: PARENTAL_GRPC_ADDR not set; supervision is not checked and the account section is hidden")
	}
	apiSrv.Supervision = sup
	pageSrv.Supervision = sup
	pageSrv.Parental = parentalCli
	apiSrv.SaveTitle = pages.SaveTitle
	pages.SaveCatalogue = func(ctx context.Context) map[string]string { return pages.TitleCatalogue(ctx, db) }
	// Title companion pages and the play history: one service behind the site and the API.
	comp := companion.New(db)
	comp.History = coreGRPC
	comp.Catalogue = func(ctx context.Context) map[string]string { return pages.TitleCatalogue(ctx, db) }
	comp.Namer = pages.FriendGame
	registerCompanionTitles(comp, coreGRPC, coreGRPC, log)
	// Rewards: points, missions, shop. REWARDS_URL is the private address (http://openpak-rewards:20180).
	pageSrv.Rewards = rewards.New(os.Getenv("REWARDS_URL"), os.Getenv("REWARDS_INTERNAL_KEY"), os.Getenv("REWARDS_ADMIN_KEY"))
	pageSrv.HKIAClaimCode = pages.NewHKIAClaimCodeFunc(os.Getenv("HELLOKITTY_URL"), os.Getenv("HELLOKITTY_INTERNAL_KEY"))
	apiSrv.Pages, apiSrv.Rewards, apiSrv.Operators = pageSrv, pageSrv.Rewards, db
	if pageSrv.Rewards == nil {
		log.Info("rewards: REWARDS_URL not set; /account/rewards says it is not available")
	}
	// Subsite sign-in: only clients with SSO_CLIENT_<NAME>_SECRET set are registered.
	clients := sso.FromEnv()
	developerAddr := os.Getenv("DEVELOPERS_ADDR")
	if developerAddr != "" {
		clients = append(clients, sso.Client{ID: "developers", Origins: []string{"https://developer.openpak.org"}})
	}
	pageSrv.SSO = sso.New(clients)
	pageSrv.OIDC, err = sso.ProviderFromEnv()
	if err != nil {
		return err
	}
	if pageSrv.OIDC != nil && mediaSvc != nil && os.Getenv("FLUXER_OIDC_AVATAR") == "1" {
		pageSrv.OIDC.AvatarPNG = func(ctx context.Context, id string) ([]byte, error) {
			if _, err := db.GetMedia(ctx, id, "avatar"); errors.Is(err, store.ErrNotFound) {
				return media.PresetImage(media.PresetForAccount(id), media.SizeSmall)
			}
			return mediaSvc.Avatar(ctx, id, media.SizeSmall)
		}
	}
	// Discord account linking for Pakka: needs DISCORD_OAUTH_CLIENT_ID and DISCORD_OAUTH_CLIENT_SECRET.
	apiSrv.Discord = discordlink.FromEnv()
	apiSrv.StaffPilot = os.Getenv("WEBSITE_STAFF_PILOT") == "true"
	apiSrv.DiscordBridgeKey = os.Getenv("WEBSITE_DISCORD_BRIDGE_KEY")
	apiSrv.DiscordGuildID = os.Getenv("WEBSITE_DISCORD_GUILD_ID")
	apiSrv.DiscordRewardsActor = os.Getenv("WEBSITE_DISCORD_REWARDS_ACTOR")
	pageSrv.DiscordRoles = len(apiSrv.DiscordBridgeKey) >= 32 && discordlink.ValidID(apiSrv.DiscordGuildID)
	if pageSrv.Discord = discordlink.FromEnv(); pageSrv.Discord == nil {
		log.Info("discord: DISCORD_OAUTH_CLIENT_ID/SECRET not set; the Link Discord button is hidden")
	}
	friendmiiSvc, err := friendmiilink.FromEnv()
	if err != nil {
		return err
	}
	if friendmiiSvc != nil {
		pageSrv.FriendMii = friendmiiSvc
		apiSrv.FriendMii = friendmiiSvc
		go friendmiiSvc.RunOutbox(ctx, db, log)
		log.Info("friendmii: partner linking enabled", "client_id", friendmiiSvc.ClientID())
	} else {
		log.Info("friendmii: FRIENDMII_OAUTH_CALLBACK not set; FriendMii linking is disabled")
	}
	recompSvc := recomp.New(db, sessions.CheckCSRF)
	pageSrv.Recomp = recompSvc
	apiSrv.Recomp = recompSvc
	if !pageSrv.SSO.Enabled() {
		log.Info("sso: no SSO_CLIENT_*_SECRET set; /account/sso is off")
	}
	if u := os.Getenv("NN_ACCOUNT_INTERNAL_URL"); u != "" {
		pageSrv.NNAdapter = adapter.New(u, os.Getenv("NN_ACCOUNT_INTERNAL_KEY"))
	}
	pageSrv.Companion = comp
	apiSrv.Companion = comp
	apiSrv.Achievements = achCli
	apiSrv.Chat = chatCli
	if socket := os.Getenv("COMMUNITY_FLUXER_REVIEW_SOCKET"); socket != "" {
		apiSrv.FluxerReviewer = pageSrv.OIDC.Reviewer(socket, pageSrv.FluxerHandle)
	}
	if chatCli != nil {
		chatCli.OnStored = apiSrv.MessageStored
		chatCli.OnPrivateMessage = apiSrv.PrivateMentions
		chatCli.OnGroup = apiSrv.GroupChanged
	}
	apiSrv.AdminIDs = cfg.AdminAccountIDs
	apiSrv.ActiveSessions = func(ctx context.Context) ([]core.ActiveSession, error) {
		return coreHTTP.ActiveSessions(ctx, cfg.CoreInternalKey)
	}
	apiSrv.ActiveSessionsCacheTTL = 5 * time.Second
	apiSrv.RosterCacheTTL = 30 * time.Second
	apiSrv.StatusCacheTTL = 30 * time.Second
	apiSrv.MailLimit = pageSrv.MailLimit // one mail budget per address across site and app
	apiSrv.MinAge = cfg.MinAge
	apiSrv.Turnstile = pageSrv.Turnstile // one key pair for the forms, the app and the widget page

	// The network profile (PRD prds/network-profile-service-prd.md): generated from
	// the live Traefik routing, so adding a title is a server deploy, not six
	// client releases. The file is mounted read-only; without it there is
	// nothing to generate from and /api/v1/network/* answers 503 while the
	// rest of the site is unaffected.
	//
	// The signed redirect ceiling (docs/signed-ceiling.md) is served from a
	// file the owner signs off the box and scp's in; it is re-read on change.
	// Without a verified file the endpoint answers 503 and profiles are
	// bounded by the compiled fallback.
	ceiling := netprofile.NewCeilingStore(cfg.NetProfileCeilingFile, nil, log)
	ceiling.Current() // log the state at startup
	apiSrv.Ceiling = ceiling
	apiSrv.ClientUpdates = api.NewClientUpdates()
	apiSrv.SwitchHomeEvents = api.NewSwitchHomeEventsFetcher(os.Getenv("PAKKA_URL"), os.Getenv("PAKKA_PUBLISH_ADMIN_KEY"))
	shopKey := os.Getenv("SHOP_CORE_INTERNAL_KEY")
	if shopKey == "" {
		shopKey = os.Getenv("SHOP_CORE_API_KEY")
	}
	apiSrv.SwitchHomeShopVersions = api.NewSwitchHomeShopVersionsFetcher(os.Getenv("SHOP_CORE_URL"), shopKey, apiSrv.ClientUpdates)
	apiSrv.SwitchHomeTitleVersions = api.NewSwitchHomeTitleDBFetcher(os.Getenv("SWITCH_TITLEDB_VERSIONS_URL"))
	if cfg.NetProfileTraefikFile != "" {
		np, err := netprofile.New(netprofile.Options{
			Ceiling:     ceiling,
			TraefikFile: cfg.NetProfileTraefikFile,
			PlatformMap: cfg.NetProfilePlatformMap,
			CA:          apiSrv.Adapter.CA,
			Log:         log,
		})
		if err != nil {
			return err
		}
		apiSrv.Profiles = np
		log.Info("network profile enabled", "traefik", cfg.NetProfileTraefikFile)
	} else {
		log.Info("network profile: NETPROFILE_TRAEFIK_FILE not set; /api/v1/network/* answers 503")
	}

	// The v2 bundle registry (/api/v2/network/*) is a separate process,
	// cmd/openpak-registry: its signing key and database never load here.

	// Push. Absent credentials is a supported configuration: the site runs, the
	// app can still register a token, and nothing is delivered until a service
	// account exists.
	pushOn := false
	apiSrv.FluxerHandle = pageSrv.FluxerHandle
	apiSrv.CommunitySubject = pageSrv.OIDC.CommunitySubject
	apiSrv.CommunityDMSocket = "/run/openpak-community/dms.sock"
	var companionPush func(context.Context, string) error
	companionAlert := func(ctx context.Context, recipient string) error {
		apiSrv.CommunityDM(recipient)
		if companionPush != nil {
			return companionPush(ctx, recipient)
		}
		return nil
	}
	var pushSender push.Sender
	fcm, err := push.NewFCM(cfg.FCMCredentialsFile)
	if err != nil {
		return err
	}
	delivery, err := push.NewDelivery(fcm, os.Getenv("WEBPUSH_KEY_FILE"))
	if err != nil {
		return err
	}
	apiSrv.Delivery = delivery
	if delivery.Enabled() {
		notifier := push.NewNotifier(coreGRPC, coreGRPC, coreGRPC, db, delivery, log)
		companionPush = notifier.CommunityDM
		go notifier.Run(ctx)
		apiSrv.StartCallPush(ctx, notifier.Call)
		if chatCli != nil {
			// A slow provider must never block message delivery or spawn unlimited workers.
			queue := make(chan string, 128)
			chatCli.OnDelivered = func(recipient string) {
				select {
				case queue <- recipient:
				default:
					log.Warn("push: chat alert queue full")
				}
			}
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case recipient := <-queue:
						sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
						err := notifier.Chat(sendCtx, recipient)
						cancel()
						if err != nil {
							log.Error("push: chat alert", "err", err)
						}
					}
				}
			}()
		}
		pushOn = true
		pushSender = delivery
		if apiSrv.StaffPilot {
			apiSrv.StartStaffPush(ctx, delivery)
		}
		log.Info("push: notifier started")
	}

	// Help tickets and crash-report files live in Postgres. Files left on the
	// old attachments volume are copied in once; the directory is never touched.
	files := attachments.NewPG(db.Pool())
	if n, k, err := attachments.ImportDir(ctx, db.Pool(), cfg.AttachmentsDir); err != nil {
		log.Warn("attachments import from directory failed", "dir", cfg.AttachmentsDir, "imported", n, "skipped", k, "err", err)
	} else if n+k > 0 {
		log.Info("attachments import from directory", "imported", n, "skipped", k)
	}
	// The neutral title storage core: only its health (/healthz/title-storage) and account erasure
	// concern the site; console adapters (np-tus, np-uploader) use it over gRPC.
	tsCli := titlestorage.New(os.Getenv("TITLE_STORAGE_URL"), os.Getenv("TITLE_STORAGE_INTERNAL_KEY"))
	if tsCli == nil {
		log.Info("title-storage: TITLE_STORAGE_URL not set; no health route and no erasure step")
	}
	// The neutral matchmaking core: only its health (/healthz/matchmaking) concerns the site (erasure goes through ERASURE_SERVICES
	// like the other cores); console adapters (np-matching2) use it over gRPC.
	mmCli := matchmaking.New(os.Getenv("MATCHMAKING_URL"), os.Getenv("MATCHMAKING_INTERNAL_KEY"))
	if mmCli == nil {
		log.Info("matchmaking: MATCHMAKING_URL not set; no health route")
	}
	ticketBridgeKey := strings.TrimSpace(os.Getenv("PAKKA_TICKETS_KEY"))
	if ticketBridgeKey == "" {
		ticketBridgeKey = strings.TrimSpace(os.Getenv("WEBSITE_INTERNAL_KEY"))
	}
	var ticketBridge support.TicketBridge
	if pb := support.NewPakkaBridge(os.Getenv("PAKKA_URL"), ticketBridgeKey, log); pb != nil {
		ticketBridge = pb
	}
	supportSvc := &support.Service{DB: db, Files: files, Push: pushSender, Bridge: ticketBridge, Log: log}
	go supportSvc.RunWaitingClosures(ctx, db)

	// Account erasure: once a closed account's grace period is over, erase it
	// in every service, then in the core. Saves, chat and mods must be
	// configured for an account to finish: an unconfigured service fails its
	// step, and the account waits (closed, not restorable) until it is.
	erasureSteps := []erasure.Step{
		{Name: "saves", Erase: savesCli.WipeAccount},
		{Name: "chat", Erase: chatCli.EraseAccount},
	}
	// Emoji selections use the same OpenVerse bridge key and must also
	// be erased after a member loses Community access.
	if base, key := os.Getenv("COMMUNITY_VERSE_URL"), os.Getenv("COMMUNITY_VERSE_KEY"); base != "" && key != "" {
		erasureSteps = append(erasureSteps, erasure.HTTPStep("openverse-reactions", []string{strings.TrimRight(base, "/")}, key, &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}))
	}
	if mode := os.Getenv("COMMUNITY_FLUXER_ERASURE"); mode != "" {
		dir := os.Getenv("COMMUNITY_FLUXER_ERASURE_DIR")
		if mode != "1" || pageSrv.OIDC == nil || os.Getenv("COMMUNITY_FLUXER_SOCKET_DIR") == "" || dir == "" || dir == os.Getenv("COMMUNITY_FLUXER_SOCKET_DIR") {
			return errors.New("invalid Community erasure configuration")
		}
		erasureSteps = append(erasureSteps, erasure.FluxerStep(dir, pageSrv.OIDC.ErasureSubject))
	}
	// Do not check pilot invitations here. Revocation can precede erasure.
	if communityChat != nil && communityChat.Key != "" {
		erasureSteps = append(erasureSteps, erasure.Step{Name: "community", Erase: communityChat.EraseAccount})
	}
	if lbCli != nil { // optional: an unconfigured step would hold every account back
		erasureSteps = append(erasureSteps, erasure.Step{Name: "leaderboards", Erase: lbCli.EraseAccount})
	}
	if achCli != nil { // optional, like leaderboards
		erasureSteps = append(erasureSteps, erasure.Step{Name: "achievements", Erase: achCli.EraseAccount})
	}
	if tsCli != nil { // optional, like leaderboards
		erasureSteps = append(erasureSteps, erasure.Step{Name: "title-storage", Erase: tsCli.EraseAccount})
	}
	// Pakka's chat conversations are keyed by the core account id; optional like the other cores.
	pakkaBridge := pakkachat.New(os.Getenv("PAKKA_URL"), os.Getenv("PAKKA_CHAT_KEY"), pageSrv.PakkaTools())
	if pakkaBridge != nil {
		erasureSteps = append(erasureSteps, erasure.Step{Name: "pakka", Erase: pakkaBridge.EraseAccount})
	}
	// Every other service that keeps per-account data: ERASURE_SERVICES lists
	// name=base-url pairs (comma or newline separated; a name may repeat for a
	// game with several containers) and ACCOUNT_ERASE_KEY is the shared bearer.
	// A service in erasure.ExpectedServices with no entry is logged on each
	// erasure and shown on /admin/erasure.
	var lastSteps []erasure.Step
	if svcs, perr := erasure.ParseServices(os.Getenv("ERASURE_SERVICES")); perr != nil {
		log.Error("erasure: ERASURE_SERVICES is invalid; no service steps added", "err", perr)
	} else if len(svcs) > 0 {
		var first []erasure.Step
		first, lastSteps = erasure.ServiceSteps(svcs, os.Getenv("ACCOUNT_ERASE_KEY"), &http.Client{Timeout: time.Minute})
		erasureSteps = append(erasureSteps, first...)
	}
	erasureSteps = append(erasureSteps,
		erasure.ModsStep(os.Getenv("MODS_INTERNAL_URL"), os.Getenv("MODS_INTERNAL_KEY"), &http.Client{Timeout: time.Minute}),
		erasure.FriendMiiStep(friendmiiSvc, db),
		erasure.WebsiteStep(db, files, mediaSvc, log))
	erasureSteps = append(erasureSteps, lastSteps...) // services whose ids other services resolve go last
	finaliser := &erasure.Finaliser{Core: coreGRPC, Lock: db, Interval: cfg.ErasureInterval, Log: log, Steps: erasureSteps, Expected: erasure.ExpectedServices}
	if pakkaBridge != nil {
		apiSrv.Pakka = pakkaBridge
		pageSrv.CommunityPakka = pakkaBridge
		log.Info("pakka app bridge enabled")
	}
	pageSrv.Support = supportSvc
	apiSrv.Support = supportSvc
	apiSrv.Crashes = files
	// Service logs: the host collector (openpak-logd) ships here, /admin/logs reads. LOGS_DATABASE_URL
	// unset leaves the section out; LOGS_INGEST_KEY unset refuses the ingest route.
	var logsStore *logstore.Store
	if u := os.Getenv("LOGS_DATABASE_URL"); u != "" {
		opts := logstore.Options{Log: log}
		if v, err := strconv.Atoi(os.Getenv("LOGS_KEEP_DAYS")); err == nil && v > 0 {
			opts.KeepDays = v
		}
		if raw := strings.TrimSpace(os.Getenv("LOGS_MAX_MB")); raw != "" {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
				if v <= 0 {
					opts.MaxBytes = -1 // explicitly disabled
				} else {
					opts.MaxBytes = v << 20
				}
			}
		}
		ls, err := logstore.OpenWithOptions(ctx, u, opts)
		if err != nil {
			log.Error("logs: database unavailable; /admin/logs is left out", "err", err)
		} else {
			defer ls.Close()
			go ls.Run(ctx, log)
			logsStore = ls
		}
	}
	adminSrv := admin.New(tmpl, coreGRPC, db, sessions, cfg.AdminAccountIDs, log)
	adminSrv.Federation = coreGRPC
	if logsStore != nil { // a nil *Store in the interface would read as configured
		adminSrv.Logs = logsStore
		apiSrv.StaffLogs = logsStore
	}
	adminSrv.Operators = db
	adminSrv.Moderation = coreGRPC
	// The Pakka approval queue: PAKKA_URL plus Pakka's publisher admin key; either missing leaves the section out.
	adminSrv.Pakka = admin.NewPakkaAPI(os.Getenv("PAKKA_URL"), os.Getenv("PAKKA_PUBLISH_ADMIN_KEY"))
	adminSrv.Rewards = pageSrv.Rewards // nil without REWARDS_URL: the section is left out
	adminSrv.Erasure = coreGRPC
	adminSrv.ErasureReport = finaliser.Report
	// The monitor's sources. Each is optional and reads as "not configured"
	// when absent; a typed nil must not reach an interface field, or it would
	// read as configured and broken.
	adminSrv.CoreHTTP = coreHTTP
	adminSrv.Activity = func(ctx context.Context) ([]core.TitleActivity, error) {
		return coreHTTP.TitleActivity(ctx, cfg.CoreInternalKey)
	}
	adminSrv.Profiles = profilecache.New(func(ctx context.Context, id string) (profilecache.Profile, error) {
		a, err := coreHTTP.Whoami(ctx, id)
		return profilecache.Profile{DisplayName: a.DisplayName, Email: a.Email}, err
	})
	if mediaSvc != nil {
		adminSrv.Media = mediaSvc
	}
	adminSrv.Players = coreGRPC
	adminSrv.Saves = savesCli
	adminSrv.Chat = chatCli
	adminSrv.PushOn = pushOn
	adminSrv.StatusAPI = envOr("STATUS_API_URL", "https://status.openpak.org/api/status")
	pageSrv.StatusAPI = adminSrv.StatusAPI
	pageSrv.ReleaseCheck = pages.GitHubReleaseCheck()
	adminSrv.Mods = admin.NewModsAPI(os.Getenv("MODS_INTERNAL_URL"), os.Getenv("MODS_INTERNAL_KEY"))
	adminSrv.Registry = admin.NewRegistryAPI(os.Getenv("REGISTRY_INTERNAL_URL"), os.Getenv("REGISTRY_ADMIN_KEY"))
	adminSrv.Ops = admin.NewOpsAPI(os.Getenv("WEBSITE_OPSD_HOSTS"), os.Getenv("WEBSITE_OPSD_KEY"))
	// The network map (/admin/network, and the public map on /status): built from what the host
	// agents report, so it needs them. NETMAP_HOST_IPS names each agent's box by public address
	// ("quilted-waffle=145.241.199.19,draughts=145.241.228.207") so a reference to that address resolves.
	if adminSrv.Ops != nil {
		ips := parseKV(envOr("NETMAP_HOST_IPS", "quilted-waffle=145.241.199.19,draughts=145.241.228.207"))
		nm := &netmap.Service{
			Topology: func(ctx context.Context) []netmap.HostTopo { return adminSrv.Ops.Topology(ctx, ips) },
			Status: func(ctx context.Context) *netmap.StatusPage {
				var sp netmap.StatusPage
				if adminSrv.StatusAPI == "" || admin.GetJSON(ctx, adminSrv.StatusAPI, "", &sp) != nil {
					return nil
				}
				return &sp
			},
			Stages: pageSrv.ConsoleStages,
			LogsOn: logsStore != nil,
		}
		adminSrv.NetMap, pageSrv.NetMap = nm, nm
	}
	adminSrv.Support = supportSvc
	adminSrv.CrashFiles = files
	// Console news (the Switch News tab) and the homebrew store: each section
	// exists only when its service is configured.
	adminSrv.ConsoleNews = admin.NewConsoleNewsAPI(os.Getenv("NEWS_ADMIN_URL"), os.Getenv("NEWS_ADMIN_KEY"))
	storeKey := os.Getenv("STORE_ADMIN_KEY")
	if storeKey == "" {
		storeKey = os.Getenv("NX_INTERNAL_KEY") // the same key nx-baas checks
	}
	adminSrv.Store = admin.NewStoreAPI(os.Getenv("STORE_ADMIN_URL"), storeKey)
	pageSrv.SwitchCatalog = pages.NewSwitchCatalog(os.Getenv("STORE_ADMIN_URL"), storeKey)

	// News: the public feed for the landing page, and the operator gRPC for
	// /admin/news. Either can be absent; the landing page then has no news
	// section and the admin page says the service is not configured.
	pageSrv.News = news.NewFeed(os.Getenv("NEWS_URL"))
	apiSrv.News = pageSrv.News // GET /api/v1/news, for the app
	apiSrv.BCAT, err = news.NewBCATProxy(os.Getenv("BCAT_URL"))
	if err != nil {
		return err
	}
	if addr, key := os.Getenv("NEWS_GRPC_ADDR"), os.Getenv("NEWS_OPERATOR_KEY"); addr != "" && key != "" {
		newsCli, conn, err := news.DialOperator(addr, key)
		if err != nil {
			return err
		}
		defer conn.Close()
		adminSrv.News = newsCli
	} else {
		log.Info("news: NEWS_GRPC_ADDR/NEWS_OPERATOR_KEY not set; /admin/news says so")
	}

	if err := serveFluxer(ctx, log, pageSrv, coreGRPC, companionAlert, apiSrv.LobbyDashboard); err != nil {
		return fmt.Errorf("Community directory unavailable: %w", err)
	}

	go finaliser.Run(ctx)
	log.Info("erasure: finaliser started", "every", cfg.ErasureInterval)

	mux := http.NewServeMux()
	if logsStore != nil {
		mux.HandleFunc("POST /internal/logs/ingest", logstore.IngestHandler(logsStore, os.Getenv("LOGS_INGEST_KEY"), log))
	}
	pageSrv.RegisterRoutes(mux)
	apiSrv.RegisterRoutes(mux)
	go apiSrv.FollowFriends(ctx, coreGRPC)
	adminSrv.RegisterRoutes(mux)
	mux.Handle("GET /calendar.ics", communityCalendar(os.DirFS("web/static/announce/community"), time.Now))
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir("web/static"))))
	if cfg.GuidesDir != "" {
		mux.Handle("GET /media/guides/", newGuidesHandler(cfg.GuidesDir))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"website"}`))
	})
	// The internal services behind the site, for status.openpak.org: it watches from another host
	// and can only reach what is public. Up or down only, nothing else about them.
	// ponytail: one fixed map; add a service here when the status page should watch it.
	behind := map[string]healthChecker{}
	// The account core lost its own public name: account.openpak.org is the consoles' sign-in host.
	behind["core"] = coreHTTP
	if savesCli != nil {
		behind["saves"] = savesCli
	}
	if chatCli != nil {
		behind["chat"] = chatCli
	}
	if communityChat != nil && communityChat.Key != "" {
		behind["community"] = communityChat
	}
	if lbCli != nil {
		behind["leaderboards"] = lbCli
	}
	if achCli != nil {
		behind["achievements"] = achCli
	}
	if tsCli != nil {
		behind["title-storage"] = tsCli
	}
	if mmCli != nil {
		behind["matchmaking"] = mmCli
	}
	// Postgres connection pressure: 503 from 240 open connections, 80% of max_connections=300.
	behind["db-connections"] = connLoad{db, 240}
	// Services with a plain GET /healthz, named by the same URLs the site already uses to reach
	// them. A service whose URL is unset is left out (404), so a dev setup does not report them.
	for name, base := range map[string]string{
		"mods":                os.Getenv("MODS_URL"),
		"rewards":             os.Getenv("REWARDS_URL"),
		"parental":            os.Getenv("PARENTAL_HTTP_URL"),
		"pokemon-global-link": os.Getenv("POKEMON_GLOBAL_LINK_URL"),
		"pakka":               os.Getenv("PAKKA_URL"),
		"registry":            os.Getenv("REGISTRY_INTERNAL_URL"),
		"wfc-api":             os.Getenv("WFC_API_URL"),
		"nn-account":          os.Getenv("NN_ACCOUNT_INTERNAL_URL"),
		"pokemon-home":        os.Getenv("POKEMON_HOME_URL"),
		"pokemon-legality":    os.Getenv("POKEMON_LEGALITY_URL"),
		"voice":               os.Getenv("VOICE_URL"),
		"shop-core":           os.Getenv("SHOP_CORE_URL"),
		"terraria":            os.Getenv("TERRARIA_URL"),
		"minecraft":           os.Getenv("MINECRAFT_URL"),
	} {
		if base != "" {
			behind[name] = httpHealth{base}
		}
	}
	// The log pipeline: each host collector (openpak-logd) ships continuously.
	// Check primary (unprefixed) and statusbox ("statusbox/*") independently so
	// one host cannot mask a stalled collector on the other.
	if logsStore != nil {
		behind["logs"] = logsFresh{s: logsStore, source: "", max: 15 * time.Minute}
		behind["logs-statusbox"] = logsFresh{s: logsStore, source: "statusbox", max: 15 * time.Minute}
	}
	mux.HandleFunc("GET /healthz/{service}", healthzBehind(behind))

	// Minimal metrics/pprof listener on the website block's +2 port.
	metrics := metrics.New()
	metricsSrv := &http.Server{
		Addr:              cfg.MetricsAddr,
		Handler:           metrics.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Info("metrics listening", "addr", cfg.MetricsAddr)
		if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("metrics server", "err", err)
		}
	}()

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: metrics.Middleware(logRequests(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			communityFeedHeaders(w, r)
			mux.ServeHTTP(w, r.WithContext(core.WithLang(r.Context(), i18n.FromRequest(r))))
		}))),
		ReadHeaderTimeout: 10 * time.Second,
	}

	listeners := []*http.Server{metricsSrv, srv}
	errCh := make(chan error, 3)
	if developerAddr != "" {
		workspace := &http.Server{Addr: developerAddr, Handler: pageSrv.DeveloperWorkspace(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second}
		listeners = append(listeners, workspace)
		go func() { errCh <- workspace.ListenAndServe() }()
	}
	if addr := os.Getenv("RETIRED_COMMUNITY_ADDR"); addr != "" {
		legacy := &http.Server{Addr: addr, Handler: push.WithGateway(communityListener(), os.Getenv("OPENPAK_NTFY_SOCKET"), delivery.PublicKey(), os.Getenv("COMMUNITY_VAPID_PUBLIC")), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
		listeners = append(listeners, legacy)
		go func() { errCh <- legacy.ListenAndServe() }()
	}
	go apiSrv.StartVerseSync(ctx, 10*time.Second)
	go func() { errCh <- srv.ListenAndServe() }()
	log.Info("website listening", "addr", cfg.HTTPAddr, "environment", cfg.Environment, "lang", i18n.Lang("en"))

	select {
	case <-ctx.Done():
		drain(6*time.Second, listeners...)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// envOr reads an optional URL with a default; the literal "off" turns it off.
// parseKV reads "a=1,b=2" into a map.
func parseKV(s string) map[string]string {
	m := map[string]string{}
	for _, p := range strings.Split(s, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}

func envOr(key, def string) string {
	v := os.Getenv(key)
	if v == "" {
		v = def
	}
	if v == "off" {
		return ""
	}
	return v
}

type healthChecker interface{ Healthy(context.Context) error }

// httpHealth is a service answering 200 to GET <base>/healthz.
type httpHealth struct{ base string }

func (h httpHealth) Healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.base, "/")+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", resp.Status)
	}
	return nil
}

// logsFresh is unhealthy when the newest stored log line for source is older than max.
// An empty source checks unprefixed (primary host) services; a non-empty source
// (e.g. "statusbox") checks services with that "<source>/" prefix.
type logsFresh struct {
	s      *logstore.Store
	source string
	max    time.Duration
}

func (l logsFresh) Healthy(ctx context.Context) error {
	if l.s.RecentCommitSource(l.source, l.max) {
		return nil
	}
	t, err := l.s.NewestSource(ctx, l.source)
	if err != nil {
		return err
	}
	if age := time.Since(t); age > l.max {
		if l.source != "" {
			return fmt.Errorf("newest %s log line is %s old", l.source, age.Round(time.Second))
		}
		return fmt.Errorf("newest primary log line is %s old", age.Round(time.Second))
	}
	return nil
}

// connLoad is unhealthy once the server holds max or more client connections.
type connLoad struct {
	db interface {
		Connections(context.Context) (int, error)
	}
	max int
}

func (c connLoad) Healthy(ctx context.Context) error {
	n, err := c.db.Connections(ctx)
	if err != nil {
		return err
	}
	if n >= c.max {
		return fmt.Errorf("%d connections, limit %d", n, c.max)
	}
	return nil
}

// healthzBehind answers GET /healthz/{service} for the services in behind: 200 when the service's
// own health check passes, 503 when it fails, 404 for anything not listed.
func healthzBehind(behind map[string]healthChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("service")
		h, ok := behind[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := h.Healthy(r.Context()); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprintf(w, `{"status":"down","service":%q}`, name)
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"ok","service":%q}`, name)
	}
}
