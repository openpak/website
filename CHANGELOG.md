# Changelog — website

> **Current Switch client (2026-10-13): Harbor**, at
> `~/REPOS/Openpak/emulators/harbor`. Harbor is an independent
> OpenPak project based on Eden. Citron, Ryujinx (desktop and Android), and
> the former OpenPak Eden checkouts have been removed. References to those
> forks below record historical evidence only: do not run their commands,
> reinstall them, or select them for current work. Use Harbor's README and
> current handoff for builds and testing; old results do not establish Harbor parity.

Written by hand for recent releases; older entries are the commit subjects of each
release, taken from git history. `git log` stays the source of truth.

## Unreleased

- Harden service logs freshness checks and `openpak-logd` resilience (`openpak/prds#802`):
  - Track per-source log freshness in `internal/logstore`: `GET /healthz/logs` now checks primary (unprefixed) services only, and `GET /healthz/logs-statusbox` checks `statusbox/*` services independently so one collector cannot mask a stalled collector on the other host.
  - Add a journal follower stall watchdog (`LOGD_STALL_TIMEOUT`, default `10m`) in `cmd/openpak-logd` that restarts `journalctl` on silence and exits non-zero after two consecutive stalls so systemd `OnFailure` alerts fire, and skip transient `*.scope` units (`podman-*.scope`, `run-*.scope`).
- Narrow Switch `.ea.com` redirects in `internal/netprofile/platforms.yml` from the `*.ea.com` wildcard family to the nine exact EA hostnames used by *Plants vs. Zombies: Battle for Neighborville* (`accounts.ea.com`, `demangler.ea.com`, `gateway.ea.com`, `gosca.ea.com`, `gosca18.ea.com`, `pin-river.data.ea.com`, `rl.data.ea.com`, `signin.ea.com`, `spring18.gosredirector.ea.com`), keeping `.ea.com` in the signed ceiling (`openpak/prds#781`). Avoids upstream Atmosphère `dns_mitm`'s `clibs/wildcardcmp` subsequence-matching bug where `*.ea.com` hijacked unrelated `.com` hosts such as Cloudflare R2 (`themezer.*.r2.cloudflarestorage.com`) and SteamGridDB (`www.steamgriddb.com`, `cdn2.steamgriddb.com`), returning HTTP 404 in OpenPak mode.
- Bound Postgres `logs` database size and `openpak-logd` ingestion/storage (`openpak/prds#768`):
  - Default `logstore` DB retention reduced from 90 to 14 days (configurable via `LOGS_KEEP_DAYS`), with hourly partition maintenance and a 5 GiB hard DB size ceiling (`LOGS_MAX_MB`, default `5120`) that drops oldest partitions (preserving today and yesterday) when exceeded.
  - Add per-service `INFO`/`DEBUG` DB rate limiting (`LOGD_DB_INFO_PER_SEC`, default 30 lines/sec, burst 300; `WARN`/`ERROR`/`[ANOMALY]` bypass with 60s summary warnings), per-service uncompressed day-file cap (`LOGD_FILE_MAX_MB`, default 250 MiB/day), 1-day gzip (`LOGD_GZIP_AFTER_DAYS` default 1), and a 32 MiB byte cap on `openpak-logd` pending retry buffers.
  - Skip fast `2xx`/`3xx` website access log lines for `/media/avatars/` and `/titles/icon/` (`HEAD`/`GET`).

## v0.130.16 — 2026-12-21

- Add dedicated 4:3 covers for all seven Crash Team Racing Nitro-Fueled shop subcategories and check their lookup keys.

## v0.130.15 — 2026-12-21

- Add a dedicated 4:3 Crash Team Racing Nitro-Fueled shop cover for the website and Community app.

## v0.130.14 — 2026-12-21

- Skip missing item previews in Community shop categories while retaining game artwork and all purchasable items.

## v0.130.13 — 2026-12-21

- Restore active Rewards shop categories on the website and Community app when the catalogue exceeds 4 MiB. Allow 16 MiB for catalogue JSON and report incomplete responses as failures.

- **OpenDoom registration & Switch redirect ceiling v27 (`internal/sso/sso.go`, `internal/pages/sites.go`, `internal/i18n/sites.go`, `internal/netmap/classify.go`, `internal/netprofile/platforms.yml`, `internal/netprofile/testdata/netprofile-ceiling.json`, `openpak/prds#659`):** register SSO client `opendoom` (`SSO_CLIENT_OPENDOOM_SECRET`, `https://doom.openpak.org`), list OpenDoom in `/sites` with six-language copy and mark, link `DOOM + DOOM II` (`Switch`) on `/titles`, map `open-doom` in `internal/netmap`, and sign Switch redirect ceiling v27 adding `.api.bethesda.net` and `.ugcmods.bethesda.net`.
- **DOOM + DOOM II Switch redirect ceiling v25 (`internal/netprofile/platforms.yml`, `internal/netprofile/testdata/netprofile-ceiling.json`, `openpak/prds#656`):** signed Switch redirect ceiling v25 adding `.nso-bridge.game.idtech.services` and listed `nso-bridge.game.idtech.services` under `switch.exact` for DOOM + DOOM II NSO membership verification.
- **Hello Kitty Island Adventure batch Support Code & App API (`internal/pages/rewards.go`, `internal/pages/templates/rewards.html`, `internal/api/rewards.go`, `internal/i18n/rewards.go`, `openpak/prds#654`):** allow minting a single one-time `S1` Support Code covering all owned HKIA Rewards items (up to 20 per code) via **"Get 1 code for all"** on `/account/rewards?tab=collection`, and expose `POST /api/v1/me/rewards/claim-code` (`{"item"|"items"|"all"}`) for the OpenPak App.
- **Dynamic server-driven community channels and platforms (`internal/chat/verse_rooms.go`, `internal/chat/community.go`, `internal/api/mentions.go`, `internal/api/mention_tags.go`, `openpak/prds#647`):** removed hardcoded public language/platform slug gates from `COMMUNITY_VERSE_ROOMS` (retaining explicit staff/internal channel blocking plus live `!private && history` checks) and wired broadcast `@channel`/`@platform` mentions to read live channels from `openpak-chat` (also adding `global`, `русский`, and `помощь` to offline/fallback slug maps).

## v0.130.12 — 2026-12-20

- **Full localized country list (`internal/pages/countries.go`, `internal/pages/account.go`, `internal/pages/pages.go`, `internal/pages/templates/register.html`, `openpak/prds#645`):** expanded the account profile settings and registration country selectors from 22 countries to all 250 ISO 3166-1 alpha-2 countries and territories (plus Kosovo `XK`), including Chile and every LATAM country, localized and alphabetically sorted across all six supported site languages (`en`, `de`, `es`, `fr`, `it`, `pt-BR`), with an explicit empty prompt option on `/register`.

## v0.130.11 — 2026-12-20

- **Complete Rewards Shop artwork coverage (`web/static/rewards/subcats/`, `web/static/art/switch/`, `internal/pages/rewards_shop.go`, `internal/pages/rewards_api.go`):**
  - Added the remaining 35 bespoke 800×600 WebP subcategory banners covering all 16 Don't Starve Together collections (including seasonal Hallowed Nights), all 15 Minecraft Bedrock Dressing Room & Marketplace slots, Fall Guys `upper`, and Super Animal Royale `glasses`, `gravestone`, and `pet` (reaching 100/100 subcategory coverage).
  - Added 12 bespoke 800×600 WebP top-level game category cover banners for every game in the Rewards Shop (`game-<game_id>.webp`), wired into both the Website Shop root and `GET /api/v1/me/rewards` (`shop[].game_img`) so the OpenPak App displays them automatically.
  - Added local Switch title icon fallback `web/static/art/switch/0100A7C01B792000.jpg` (+ `SOURCES.tsv`) so `/titles/icon/0100A7C01B792000` serves Minecraft Dungeons II artwork instead of 404.
  - Added friendly `slotCategoryLabels` for all 15 Minecraft Bedrock slots (`Add-Ons`, `Back Items`, `Bottoms`, `Capes`, `Emotes`, `Face Accessories`, `Footwear`, `Hand Items`, `Headwear`, `Hoods`, `Outerwear`, `Tops`, `Resource Packs`, `Skin Packs`, `Worlds`).
- `/link` device-code title matching (`internal/pages/link.go`): register Grounded (`000000004027A245`) in `linkTitles` and normalize `client_id` case-insensitively so Switch titles sending lowercase hex display their game name on confirmation and completion screens.
- Minecraft Dungeons & Minecraft Dungeons II Rewards Shop banners (`web/static/rewards/subcats/`, `openpak/prds#639`): added 8 bespoke 800×600 WebP subcategory banners covering Capes, Pets, Skins, Emotes, and Flairs for Minecraft Dungeons and Capes, Pets, and Skins for Minecraft Dungeons II.
- Minecraft Dungeons Rewards Shop support (`internal/pages/rewards.go`, `internal/pages/rewards_shop.go`, `openpak/prds#638`): register `minecraft-dungeons` (`Switch`, `01006C100EC08000`) in Rewards game names and artwork lookup and add the `flair` ("Flairs") cosmetic slot category label.

## v0.130.10 — 2026-12-20

- **Rewards Shop custom subcategory banners (`internal/pages/rewards_shop.go`, `internal/pages/rewards_api.go`, `web/static/rewards/subcats/`, `openapi/openapi.yaml`):** added 57 bespoke 800×600 WebP 4:3 banners covering Profile Icon packs, Theme collections, Badges, and game cosmetic subcategories, auto-discovered from disk, exposed on `GET /api/v1/me/rewards` (`subcat_art`), with 2×2 per-item preview mosaics as fallback instead of repeating game box art.
- **Staff activity event logging & diagnostics (`internal/store/staff_activity.go`, `internal/api/staff_logs.go`, `internal/api/mention_tags.go`, `internal/api/staff_profile.go`):** persisted structured staff activity events for account, rewards, and moderation diagnostics, added detail fields to staff log responses, and refined mention tag handling and staff profile metadata.
- Minecraft Dungeons II support (`internal/pages/link.go`, `internal/pages/gameservers.go`, `internal/pages/rewards.go`, `internal/pages/rewards_shop.go`, `internal/pages/ladders.go`, `internal/store/title_ids.go`, `internal/netprofile/platforms.yml`, `openpak/prds#632`): register MSA client `00000000497C1B94` as `"Minecraft Dungeons II"` on `/link`, add `.minecraftservices.com` to Switch netprofile families, map `0100A7C01B792000` (and `01006C100EC08000`) to `openpak-minecraft-dungeons:23522/health`, register `minecraft-dungeons-2` in Rewards game names/icons and `cape`/`pet` slot labels, and add `first-session-minecraft-dungeons-2` badge metadata.
- Hello Kitty Island Adventure Rewards Shop & Support Code delivery: added `hello-kitty-island-adventure` (Switch `010027901C89C000`) to Rewards game names/icons, added `furniture`/`decor`/`outfit` slot labels, and added `POST /account/rewards/claim-code` (`HELLOKITTY_URL` + `HELLOKITTY_INTERNAL_KEY`) so players can mint one-time `S1` Support Codes for owned HKIA cosmetics directly from `/account/rewards?tab=collection`.

- Minecraft Bedrock support (`internal/pages/gameservers.go`, `internal/pages/link.go`, `internal/netmap/classify.go`, `openpak/prds#625`): separate legacy `Minecraft: Nintendo Switch Edition` (`01006BD001E06000` → NEX `22312`) from `Minecraft` Bedrock (`0100D71004694000` → `MINECRAFT_BEDROCK_HEALTH_URL` `openpak-minecraft-bedrock:23591/healthz`), register Bedrock MSA client ID `00000000441CC96B` as `"Minecraft"` on `/link`, and map `minecraft-bedrock` in `netmap`.
- OpenSplat Splatoon 3 link (`internal/pages/sites.go`, `internal/i18n/sites.go`, `openpak/prds#614`): map `Splatoon 3` (`Switch`) to OpenSplat (`https://splat.openpak.org`) on `/titles` and include Splatoon 3 in `/sites` six-language OpenSplat game lists.
- OpenSplat Splatoon 2 link (`internal/pages/sites.go`, `internal/i18n/sites.go`, `openpak/prds#613`): map `Splatoon 2` (`Switch`) to OpenSplat (`https://splat.openpak.org`) on `/titles` and update `/sites` six-language copy to include Splatoon 2 rotations, Salmon Run, League rankings, and Splatfest.
- Splatoon 2 regional parity and League webview host (`internal/pages/titles.go`, `internal/pages/gameservers.go`, `internal/netprofile/platforms.yml`, `openpak/prds#613`): register Japanese Splatoon 2 (`01003C700009C000`) alongside US/EU for title resolution, evidence canonicalization, and health mapping, and add `app.splatoon2.nintendo.net` to the Switch network profile exact host list.

## v0.130.6 — 2026-12-18

- **OpenCrossing registration (`openpak/prds#589`):** register SSO client `opencrossing` (`SSO_CLIENT_OPENCROSSING_SECRET`, `https://crossing.openpak.org`), list OpenCrossing in `/sites` with a bespoke leaf mark and six-language copy, link `Animal Crossing: New Horizons` (`Switch`) on `/titles`, and map `open-crossing` in `internal/netmap`.

## v0.130.5 — 2026-12-16

- **OpenSmash registration (`openpak/prds#569`):** register SSO client `opensmash` (`SSO_CLIENT_OPENSMASH_SECRET`, `https://smash.openpak.org`), list OpenSmash in `/sites` with a bespoke mark and six-language copy, link `Super Smash Bros. Ultimate` (`Switch`) on `/titles`, and map `open-smash` in `internal/netmap`.

## v0.130.4 — 2026-12-15

- Voice lobby (`GET /internal/voice/room`): fall back to an active connected companion-app `code` or `game` voice room via `Hub.ActiveRoomOf` when the account is not currently in a NEX matchmaking gathering (keeping NEX gatherings higher priority and excluding private/public room kinds), so Switch Online Lounge displays active companion-app voice chat rooms (`openpak/prds#545`).

## v0.130.1 — 2026-12-14

- Handle termination during service restarts. Allow active requests up to six seconds to finish. Long-lived connections can close at the deadline.

## v0.130.0 - 2026-12-14

- Admin Pakka Live Events console (`openpak/prds#372`): added `/admin/pakka/events` (live status across all 8 event kinds for Splatoon 3, Mario Kart 8 / 8 Deluxe Weekend Cups, ARMS Party Crash, Pokémon SV Tera Raids, and Tetris 99 Maximus Cups; dry-run validation and approval-queued `events.publish` scheduling; event cancellation; and OpenPak Rewards participant grant preview/propose `events.reward`), plus structured non-editable draft review on `/admin/pakka/{id}` with admin audit logging.

## v0.129.0 - 2026-12-14

- Queue a generic mobile alert after a successful website or app chat send when Firebase is configured. Neither sender nor message text is included.

## v0.128.0 - 2026-12-14
- Admin Pakka Splatfest S2 publishing & Rewards grants (`openpak/prds#274`): added the Splatoon 2 (`bcatserve` `fesdata/Festival.byaml`) dry-run/propose form and OpenPak Rewards badge grant preview/propose form (`POST /admin/pakka/splatfest/reward`) to `/admin/pakka/splatfest`, plus structured `splatfest.reward` draft review on `/admin/pakka/{id}`.

## v0.127.0 - 2026-12-14
- Admin Pakka Splatfest console (`openpak/prds#268`): added `/admin/pakka/splatfest` (live S1/S2/S3 status cards, read-only notice for Splatoon 2 until native `fesdata/` BCAT exists, S1 & S3 dry-run + approval-queued schedule forms, and S3 cancel action) plus structured `splatfest.publish` schedule review on `/admin/pakka/{id}` with audit logging.

## v0.115.5 - 2026-12-01
- Rankings (`openpak/prds#70`): remove dead `Monster Hunter 4 Ultimate` rankings target (no Ranking protocol / no `ServeRankings` in `nex`) and wire `Tetris: Axis` (`http://openpak-tetris-axis:9090`).
- Tests: use future dates (`2099-12-01`) in `rewardstest` upcoming shop fixture so `TestShopPreviewAndUpcoming` does not fail after 2026-12-01.

## v0.115.4 - 2026-11-29
- Crash reports: modernized `CrashSources` (and `openapi.yaml` `CrashMeta.source`) to accept all active OpenPak emulators (`harbor`, `azahar`, `marina`, `quay`, `melonds`, `pier`, `wharf`, `berth`) plus `nro`, `app`, and `console`, removing retired emulators (`ryujinx`, `citron`, `eden`) from new intake and the default `/admin/crashes` source filter. Admin crash views label sources cleanly (with graceful rendering and legacy filter preservation for historical rows).

## v0.115.3 - 2026-11-29
- Console News admin form: raised `lifetime_days` / `pickup_days` / `essential_days` input max from `30` to `3650` to match `openpak/news` `v0.3.2` (prds#178).

## v0.115.2 - 2026-11-10
- Network profile: ps3 lists `b0.ww.np.dl.playstation.net` under `never`, so the patcher (v0.2.20) sends game-update packages (`/tppkg/`) console to Sony instead of through np-update. `a0` (patch list, `/tss/`, `/user_storage/`) stays caught (prds#176).

## v0.115.1 - 2026-11-09
- Network profile: wiiu and 3ds send `nncs2.app.nintendowifi.net` to OpenPak's second address (145.241.228.207), like the Switch's nncs2. The NAT check needs nncs1 and nncs2 on two public addresses (prds#166).

## v0.115.0 - 2026-11-09
- `/healthz/minecraft`: health of the Minecraft service (common/minecraft, Java world + Wii U adapter), read from `MINECRAFT_URL` (prds#162).

## v0.114.0 - 2026-11-07
- `/healthz/terraria`: health of the Terraria service (common/terraria, the cross-play relay), read from `TERRARIA_URL` (prds#157).

## v0.112.0 - 2026-11-06
- Card #150: buying a Don't Starve Together chest the game would not sell yet (it holds skins for a character the player has not unlocked) says so, in all six languages, instead of "you already have that".

## v0.111.0 - 2026-11-06
- Rewards (cards #141/#148): the game chip on a tile carries the full game name ("Don't Starve Together"), wrapped; game items are shown one shelf per game, each headed by the game's icon and name, in the Shop and My items; the app JSON groups carry `game` and `game_img`. Each item shows its own ledger picture.

## v0.110.0 - 2026-11-05

- Wii/DS link-first (prds#139): `/link` takes the 8-symbol code (Mario Kart Wii) or the 5-digit error code (24000-29999) an unlinked Wii or DS shows; a number also needs the browser on the console's network (wfc-api compares keyed network tags from the browser's address) or the console's in-game name (new optional field). The confirm screen names "your Wii"/"your DS", the game and the name. wfc-api makes the core link (`/api/pair/approve` with the signed-in account), so the website no longer calls `Links.Link` for `wfc`.
- Account page: one row per linked Wii or DS (games played, never the console id), unlink per console through wfc-api with an optional "also erase its online game data"; the friend-code link form and `POST /account/link/wfc` are gone.
- API: `POST /api/v1/me/links/wfc {code, name}` (friend codes are no longer accepted; `friend_code` is read as the code), new `GET /api/v1/me/links/wfc`, `DELETE /api/v1/me/links/wfc?link_id=&erase=1`, `linked_platforms` lists each console with its `unit`; error codes `wfc_code_unknown`, `wfc_link_failed`, `wfc_choose_console`. OpenAPI updated.
- SSO `wfc_user_id` reads the console id out of link-first subjects (`<user_id>.<n>`).

## v0.109.0 — 2026-11-05

- Card #141: game cosmetics in Rewards. A "Game items" kind in the Shop and My items, drawn with the game's own title art (Switch games from the icon route, others from the cover tiles), a game chip and the console on every card, the item name once, no Equip button (the game equips them). Intro text mentions game items in all six languages. The app JSON carries the game art. Nothing is listed until the rewards service marks an item deliverable.

## v0.108.0 - 2026-11-05

- Matchmaking core (prds#28): `/healthz/matchmaking` (`MATCHMAKING_URL`), network-map labels, `matchmaking` in the expected erasure services (production wiring: `matchmaking=http://openpak-matchmaking:20240` in `ERASURE_SERVICES`).

## v0.107.0 - 2026-11-05

- Account erasure chain (prds#120): `ExpectedServices` now lists nx-baas, splatnet, plants-vs-zombies and pokemon-global-link, and names the Among Us front `among-us` (it forwards to Impostor inside its container, so there is no separate `impostor` step). Production wiring: `ERASURE_SERVICES` and `ACCOUNT_ERASE_KEY` come from the `20-erase.conf` drop-in (`deploy/erasure-services.env`, `deploy/erase.env`).

## v0.106.0

- Data duplication audit phase 4 (openpak/prds#131): `web_sessions` keeps only `core_session_id`,
  `account_id` and `created_at`. Display name and email are read from the account core (`Whoami`)
  through a 60 s in-process cache (`internal/profilecache`): last cached value when the core is
  unreachable, an empty name when there is none. Login seeds the cache; profile and email edits
  drop the entry. Migration `0027_web_sessions_ids_only` drops the `email` and `display_name`
  columns. Erasure still deletes `web_sessions` by `account_id`.

## v0.105.0

- `GET /api/v1/clients/{client}/latest`, `latest.sig` and `download/{file}`: relay the newest GitHub
  release of a console tool (`ps3-patcher` first) over plain HTTP, cached 10 minutes. The PS3's
  4.93 TLS stack cannot reach modern TLS; the manifest is signed by the release-signing key the
  client pins, so the transport is not the trust. No deploy per release.

## v0.104.0 — 2026-11-04

- `/healthz/shop-core` (board prds#124): health of shop-core, the console-neutral shop catalog, for the status page. Set `SHOP_CORE_URL`; unset leaves the route out (404).

## v0.103.0 — 2026-11-04

- Downloads: the PS3 row is now the OpenPak PS3 Patcher (openpak/ps3-patcher), linking to its latest release (the installable `.pkg`, v0.2.0).

## v0.102.0 — 2026-11-04

- The profile shows the account's Mii (board prds#123): read from the account core (`Mii.GetMii`, Ver3) and drawn as a Mii Studio link beside the avatar, with the avatar's existing style. The page's CSP admits `https://studio.mii.nintendo.com` for images only when a Mii is shown; the website never fetches or stores the image. New `internal/miistudio` (copy of nn-account's, same test vectors). Needs account core v0.20.0 and account-api v0.2.0.

## v0.101.0 — 2026-11-04

- Database only (board prds#85): avatars (`media_objects`) and ticket/crash attachments (`attachment_files`) are stored in Postgres, not on the `openpak-media` and `openpak-attachments` volumes. At start-up any files still in `WEBSITE_MEDIA_DIR` / `WEBSITE_ATTACHMENTS_DIR` are imported once (keys already in the database are kept; counts are logged; the old files are never deleted). `/downloads` ordering from the unreleased commits rides in this tag.

## v0.100.0 — 2026-11-04

- `/downloads` follows the status pages' order: Nintendo, Sony, Microsoft and OpenPak headings (from `internal/netorder`), each console under its family oldest first with its status badge and its downloads; the phone app sits under OpenPak. The platforms grid is folded into the console headings. A console with nothing to download is left out, and a client whose repository has no published release is not offered (checked against the GitHub API, cached half an hour) and appears once a release exists. The original Xbox reads "Original Xbox".

## v0.99.0 — 2026-11-04

- `/status` family headings are the companies: Nintendo, Sony, Microsoft, then OpenPak over Shared services and Websites (from `shared/networks.json`); no more gap-only group. The PlayStation 4 card says "0 online" like the others.

## v0.98.0 — 2026-11-04

- Networks are ordered by family, then generation, oldest first, on `/status` (cards) and in the network map (lanes): Nintendo (Wii / DS, Wii U / 3DS, Switch), PlayStation (PS3, PSP, PS Vita, PS4, PS5), Xbox (Original Xbox, Xbox 360, Xbox One), then Shared services and Websites. One definition, `internal/netorder/networks.json`, copied from the status repository's `shared/networks.json` (`scripts/sync-status-shared.sh`, drift test), read by both views and by status.openpak.org. Networks nobody runs (PSP, PS Vita, Xbox One) have their place but appear once they exist. The cards carry small family headings. The map calls the original Xbox "Original Xbox".

- Account erasure now reaches every service that keeps per-account data (card openpak/prds#120). `ERASURE_SERVICES` (name=url pairs, one per container; a name may repeat) and the shared `ACCOUNT_ERASE_KEY` add one finaliser step per service, calling `DELETE /internal/accounts/{id}/data`. Steps for nn-account and x360-xuacs run last because other services resolve ids through them.
- `erasure.ExpectedServices` lists every service the chain depends on. One with no step is logged on every erasure and shown as "Not configured" on the new `/admin/erasure` page, next to the latest result of each step.

## v0.96.0 — 2026-11-04

- `/status` is a live overview for players, one design with status.openpak.org: a banner (everything works, or the problem named, e.g. "Switch: eShop", with a link to the details), who is online and playing, a card per console network with its rolled-up status and players online, and "Being played right now" with each game's cover art, console and player count, busiest first (one friendly line when nobody is playing). It updates itself every 30 seconds from `/status/live.json` (numbers ease to their new value unless reduced motion is on) and is complete without scripting. Counts only, never names.
- The old four panels and the "Checked from outside" section are gone; per-service rows live on status.openpak.org ("Full service status"). The public network map is an Overview / Map toggle on the same page.
- The badge, banner and icon styles are shared with the status repository (`web/static/statusview.css`, `scripts/sync-status-shared.sh`, drift test).
- The problem banner groups by network ("Switch: eShop and ARMS") and names games by the catalogue.
- A network's stage label follows the map's rule and its /features rows (no row means planned); both read the same rows.
- Needs status v0.3.0 (`/api/status` roll-ups).

## v0.95.2 — 2026-11-04

- Network map: fits to the stage on load and on resize (and refits when the panel opens, or pans just enough to reveal the selected node when shrinking would make the text too small); boxes and text are larger (14 px labels, about 12 px or more on screen at the default fit); large lanes fold into one group node per kind (services, partner hosts, games) that opens when searched, filtered or selected; the map sits inside the admin settings shell and stretches to the window's right edge.
- `pillselect.js`: a row laid out as a column (the admin section nav beside the page on desktop) is no longer collapsed into a dropdown; only sideways overflow counts for it. This fixes the 160 px "Network map" box on every admin page at desktop width.
- Console stages on the maps come from the `/features` rows and were already right in production (Wii and DS beta); the earlier "Planned" came from a stale test fixture.

## v0.95.1 — 2026-11-04

- The public map is not drawn on `/status` for now (the page is being redesigned); the `netmapPublic` template and `/status/map.json` stay ready for the new design.
- Network map: `NETMAP_HOST_IPS` defaults to the real agent names (`quilted-waffle`, `draughts`), and the first agent is labelled the primary server.

## v0.95.0 — 2026-11-04

- Network map. `/admin/network` (staff only, in the admin nav) draws every node of the network from live data: the ten console networks (Switch, Wii U, 3DS, Wii, DS, PS3, PS4, PS5, Xbox 360, Xbox), each one's services, the shared core, the sites and API, and the infrastructure and servers, with the lines between them. Search, filter by network or status, zoom and pan; clicking a node opens a panel with what it does, its repo and version, live status, a logs link, its databases and what it uses and is used by. A list view is the accessible twin and the phone layout. Status colours are fixed and always come with an icon and a word; network identity uses five validated hues.
- Public network map on `/status` (data at `/status/map.json`): consoles, the services each uses and the shared core, in plain language with live status. No address, port, repo, database or server name leaves the building; a test guards that. UI strings in all six languages.
- `openpak-opsd` answers `GET /v1/topology`: the quadlets read on the host (unit, description, image, ports, Requires/Wants, state) plus every reference to another service in the environment, as variable name and target address only, never a value. New services appear on the map by being deployed; see `docs/network-map.md`.

## v0.94.3 — 2026-11-04

- `/status` and the admin monitor read the checker's game-session-port checks too (`Ports` in status.openpak.org's `/api/status`), shown in a folded list per group.

## v0.94.2 — 2026-11-04

- Rebuilt `web/static/site.css`: the stylesheet shipped in v0.94.0 lacked `.max-w-xl`, used by the new admin pages.

## v0.94.1 — 2026-11-04

- Console filter pills (titles, features): the marks are a 64x24 wordmark slot instead of an 18 px square, so 3DS, PS3, PSP and Xbox 360 read in dark and light. They use the lifted `-dark` files like every other mark; a selected pill (inverted colours) keeps a `--paper` tile behind its mark.
## v0.94.0 — 2026-11-04

- Admin: Pakka posts (`/admin/pakka`), the staff queue for what Pakka's model drafted for OpenVerse and News. Staff publish a draft as written, edit the text and publish, or reject with a reason (required); each draft shows its audit history, and every decision is also written to the website audit log. A kill switch (with a confirmation box) stops all Pakka publishing. Needs `PAKKA_URL` and `PAKKA_PUBLISH_ADMIN_KEY`; without them the section is absent. Requires Pakka v0.12.0.
- Account erasure now includes Pakka: the finaliser calls Pakka's new `DELETE /v1/chat/account` for every erased account (chat conversations, consent, rate state). Steps are skipped when Pakka is not configured.
- Legal pages (terms, privacy, trademarks and takedowns, all six languages) give takedown@openpak.org as the contact for copyright and takedown notices.
- Trademarks and takedowns: a "Report a takedown" form that opens a help ticket tagged `takedown`, signed in or not (Turnstile and the auth rate limit guard it). Anonymous notices are answered by email to the address in the notice.

## v0.93.0 — 2026-11-04

- `/status` shows every check status.openpak.org runs from another host, grouped as that page groups them (web, companion sites, core services, each console network, game session ports). A long group folds behind "Show all" unless something in it is down; the banner counts those checks too. If the outside checker cannot be reached the page says so as its own line, not as an outage.
- `GET /healthz/{service}` also answers for `mods`, `rewards`, `parental`, `pokemon-global-link`, `pokemon-home`, `pokemon-legality`, `voice`, `registry`, `pakka`, `wfc-api` and `nn-account` (each runs the service's own `/healthz`; a service whose URL is not set is a 404) and for `logs`, which is 503 when the newest stored log line is more than 15 minutes old.
- `logstore.Store.Newest`.

## v0.92.1 — 2026-11-04

- Phones: tab and filter rows that do not fit on one line become one native dropdown (titles and features console filter, rewards tabs and shop chips, title companion tabs and ranking boards, account section list, admin section list and filter rows). Pills stay on desktop, and without JavaScript. New `web/static/pillselect.js` and `pillselect.css`.

## v0.92.0 — 2026-11-04

- Console marks no longer sit on a white chip. `.console-mark` is transparent, so a mark takes the tile it is on (`--paper`, `--paper-2` or `--raised`) in light and dark. Every `<picture class="console-mark">` (titles grid, filters, art placeholders, downloads, account friend codes and friends, saves, landing, the title page header) now carries a `<source srcset="…-dark.svg" media="(prefers-color-scheme: dark)">`.
- An equipped Rewards theme whose paper does not follow the system setting (dark paper in light mode, or light in dark) swaps that media query when the page is rendered, so its marks use the matching file (`markMedia`, theme.go).
- Contrast: with no white behind them, black wordmarks went dim grey on dark. The dark files now lift near-neutrals to 7:1 (`#c4c4c4`) and coloured fills to 4.5:1; the light files darken the Wii U blue, Wii greys and the Xbox 360 greens to the same bar. Rule documented in `web/static/consoles/CREDITS.md`; `scripts/consoles.py` applies it against the hardest tile of each theme.

## v0.91.0 — 2026-11-04
- Link a Wii or DS from the console: an unlinked Mario Kart Wii shows a pairing code in its Wi-Fi menu message (wfc-gpcm v0.2.0); enter it at `/link` (or in the app, in the friend-code field) to make the `wfc` core link. Codes live in Postgres, last 30 minutes and work once; attempts are rate limited per account and address. The friend-code form on `/account` still works, and now points to `/link`.
- `POST /api/v1/me/links/wfc` accepts `{"code"}` (or a pairing code in `friend_code`). Unlinking a Wii/DS tells wfc-api (`/api/pair/forget`) so the console is offered a code again. Needs wfc-api v0.2.0.

## v0.90.0 — 2026-11-04
- Rankings hub (`/rankings`) lists every game that has rankings, grouped by console, games with scores first. A game nobody has scored in shows "No scores yet — be the first" and its board names (an unnamed board is "Board N", never an id).
- A game's Rankings tab exists for every ranked game whose server answers, and shows the same empty state until there are scores; with scores it opens on a board that has some.
- `GET /api/v1/rankings` includes every ranked game: new `has_scores`, `scored_boards` and `board_names`; boards in `/rankings/{slug}` and the companion ranking carry `has_scores` / `no_scores`. Documented in the OpenAPI file.
- Reads the leaderboards core with `?all=1` (leaderboards v0.2.3) so empty boards are named.

## v0.89.9 — 2026-11-04
- Rankings lines for the 11 other switch-nex titles on the core leaderboards (Castle Crashers Remastered, Monopoly, Mario Party Superstars, ARMS, Animal Crossing: New Horizons, Luigi's Mansion 3, Minecraft, Super Mario Maker 2, Super Mario Odyssey, 3D World + Bowser's Fury, Don't Starve Together); each shows once it has scores (card #63).

## v0.89.8 — 2026-11-04
- The 13 switch-nex Ranking/Ranking2 titles on the Rankings tab read the core leaderboards (`/t/<title>`) instead of their host-network ports (switch-nex v0.13.0, card #63).

## v0.89.7 — 2026-11-04
- Test: the Xbox 360 rankings test expects the `/t/x360:<title id>` URLs (v0.89.6 shipped without it).

## v0.89.6 — 2026-11-04
- Xbox 360 rankings lines use the core's title key `/t/x360:<title id>`; v0.89.5's `/n/x360/t/<id>` form does not resolve native ids in the core (it takes the neutral key).

## v0.89.5 — 2026-11-04
- The 30 Xbox 360 rankings lines read the leaderboards core (`http://openpak-leaderboards:20210/n/x360/t/<title id>`) instead of x360-xstats' own listener, since x360-xstats v0.7.0 (card #64).

## v0.89.4 — 2026-11-04
- Mario Kart 8 Deluxe (Switch) rankings come from the core leaderboards (`http://openpak-leaderboards:20210/t/mario-kart-8-deluxe`)
  instead of the switch-nex host-network port, since switch-nex v0.12.0 (card #63).

## v0.89.3 — 2026-11-04
- Mario Kart Wii rankings now come from the leaderboards core (`/t/mario-kart-wii`) instead of wfc-race's own contract listener.

## v0.89.2 — 2026-11-04
- Saves page: PS3 saves show the PS3 logo and the game's catalogue title (by the product code the save directory starts with) instead of the raw `ps3:folder` id; an unknown code shows the save directory name.

## v0.89.1 — 2026-11-03
- One info line per request (`http method path status ms`) instead of a debug-only one. Never the query, headers, cookies or body; opaque path segments (24+ token characters) are masked as `{id}`; static files, health probes, metrics and the log ingest are left out (card #84).

## v0.89.0 — 2026-11-03
- Service logs: `openpak-logd` host collector (one file per service per UTC day, gzip after 2 days, 90 days kept), `POST /internal/logs/ingest` (key `LOGS_INGEST_KEY`) into a day-partitioned Postgres `logs` database (`LOGS_DATABASE_URL`, pool of 3, partitions dropped after 90 days), and the admins-only `/admin/logs` viewer: service, day, level, text search, paging, live tail, day download. Secrets are masked before storage. See `docs/logs.md` (card #84).

## v0.88.1 — 2026-11-03
- Demon's Souls and Armored Core V (PS3) show the boards of all their regional NP communication ids, as region-labelled boards ("US: ...", "EU: ...", "JP: ..."), so EU and JP scores no longer go unseen. They are listed side by side, not merged: ranks are counted per server (`companion.Multi`, `rankingRegions`).

## v0.88.0 — 2026-11-03

- Missions tab: Sports, Royale and Hunt session ladders, the first-session badges for ARMS, Mario Tennis Aces, Mario Strikers,
  Mario Golf, Super Mario Bros. 35, Pac-Man 99 and the Monster Hunter games, and the Hunt Collector (`ladderOf`, family names in six
  languages, rewardstest fixtures, card #80).

## v0.87.0 — 2026-11-03
- Title ids for 26 more Xbox 360 rows (30 of 30 now) and 29 of 31 PS3 rows (migration 0025). Xbox 360 ids are the 8-hex title ids; PS3 rows carry the NP communication id (`NPWR00000_00`, the key np-score and the leaderboards core use) first, then the serials of the same game. Every id is sourced from a public list (xenia-canary game patches and compatibility issues, RPCS3's RPCN game list), none yet seen by our own servers. Ultra Street Fighter IV and Metal Gear Online (PS3) have no id in those lists and stay empty. `title_ids` now accepts NPWR ids and 4-letter serials.
- Rankings: each of those rows is wired to x360-xstats (`/t/<hex>`) or the leaderboards core (`/n/np/t/<NPWR>`), so a title gets its Rankings tab as soon as it has scores.

## v0.86.3 — 2026-11-03
- `/healthz/db-connections` counts backends by `datid` (client backends only); `backend_type` is hidden from non-superuser roles, so v0.86.2 undercounted.

## v0.86.2 — 2026-11-03
- `GET /healthz/db-connections` answers 503 once the Postgres server holds 240 or more client connections (80% of `max_connections=300`), for a status.openpak.org alert.

## v0.86.1 — 2026-11-03
- `GET /healthz/core` reports the account core's health, so the status page no longer needs the core's own public address (account.openpak.org goes to the Wii U/3DS sign-in server).

## v0.86.0 — 2026-11-03

- The OpenPak password is now the Wii U / 3DS console password. Signing in (website or app, including after a second factor) and changing the password hand it to nn-account (`NN_ACCOUNT_INTERNAL_URL`), which stores the console form of it, in the background: a slow or failed nn-account never blocks a sign-in, and the password is never logged (`internal/consolesync`). Existing accounts are fixed by signing out and back in once; then "Link an existing Network ID" on the console takes the ID and the OpenPak password.
- Linked platforms shows the Network ID to type. Only when the OpenPak password cannot be typed on a Wii U (longer than 16, accents, or containing the ID) does it offer a separate console password, which asks for the OpenPak password again. `GET`/`POST /api/v1/me/wiiu/console-password` give the app the same.

## v0.85.1 — 2026-11-03
- Rewards ladder targets group thousands in each language ("1,000 h", "1.000 h") instead of "1000 h".

## v0.85.0

- Rewards: the play ladders get the full nine tiers and the medal finishes. Hours Online 1, 10, 25, 50, 100, 250, 500,
  1,000, 2,500; Days Played 1, 7, 30, 60, 100, 200, 365, 730, 1,000; Different Games 1, 3, 5, 10, 25, 50, 100, 200, 300.
  The existing mission ids and badges keep their places (10, 50, 100 hours and so on); `ladderOf` and the rewardstest
  fixtures follow, with a preview of the play ladders at about 72 hours.

## v0.84.1

- Recent points: the `history` ledger source (rewards v0.7.0, "Play before Rewards") has a title in all locales and
  the Play time art.

## v0.84.0

- Rankings wired for the newly persisting servers: 12 Wii U / 3DS titles (nex v1.5.0), 13 Switch titles (switch-nex
  v0.10.0, host-network ports; players resolve through the same NEX-pid lookup as Mario Kart 8 Deluxe) and four Xbox 360
  titles (x360-xstats v0.5.0, per-title `/t/<hex title id>` URLs). Tetris Axis has no catalogue row and is not listed.
- A companion source can match a catalogue title by `title_ids` as well as by name; Xbox 360 lines do.
- Catalogue title ids may be 8 hex digits (Xbox 360). Migration `0024_catalog_title_ids_x360` sets Halo 3 (4D5307E6),
  Halo: Reach (4D53085B), Halo 4 (4D530919) and Call of Duty 4 (415607E6) on rows that have no ids yet. Other 360 rows and all
  PS3 rows wait for ids that can be verified.

## v0.83.2

- Rewards ladders: the Splatoon 3 first-session badge (`splatoon-first-s3`, `badge-first-splat-s3`) joins the Turf
  family; fixtures show the three-game Splatoon Collector.

## v0.83.1

- Console marks: `ps4.svg` and `ps5.svg` are now the Commons public-domain text logos (with `-dark` files), replacing the
  user-supplied pack that had no recorded licence; CREDITS.md records every source.

## v0.83.0

- Title storage core (`TITLE_STORAGE_URL`, `TITLE_STORAGE_INTERNAL_KEY`; both optional): `/healthz/title-storage`
  for the status page and an account-erasure step that deletes the account's variables and objects.

## v0.82.0

- Achievements core: `/healthz/achievements` for the status page and an account-erasure step, both
  active only when `ACHIEVEMENTS_URL` is set (`ACHIEVEMENTS_INTERNAL_KEY` is the erasure key). The
  PS3 trophy page still reads np-trophy's private API, which now fronts the core.

## v0.81.0

- Leaderboards core (`LEADERBOARDS_URL`, `LEADERBOARDS_INTERNAL_KEY`; both optional): `/healthz/leaderboards`
  for the status page, and an account-erasure step that deletes the account's entries. The rankings
  themselves still come through the rankings contract (the core serves it natively, so a title's
  `rankingServers` URL is `http://openpak-leaderboards:20210/t/<title>`).

## v0.80.2 — 2026-11-03

- App API: every place an account appears carries its picture, as `/me` does (`avatar_url`, the media-versioned `/media/avatars/<id>/256`): friends, incoming and outgoing requests, blocked, voice-room members; chat conversations as `peer_avatar_url`; invitations as `from_avatar_url` (the core's sender account id is now read).
- `GET /requests` and `GET /titles`: every title carries `art_url`, the titles page's rule (a Switch title's `/titles/icon/<id>`, else the cover tile under `/static/art/titles`, empty when it has none).

## v0.80.1 — 2026-11-03

- App API: `GET /me` lists Wii U and 3DS console accounts in `linked_platforms` (namespaces `wiiu`, `3ds`, as /account does); `DELETE /me/links/wiiu|3ds` answers 403, as the site does not revoke them. `GET /me/sessions` marks the bearer's own session with `current: true`. `GET /requests` carries `verse_url` (the OpenVerse community of live and beta titles, the site's own rule).

## v0.80.0 — 2026-11-03

- App API for the signed-in features the app lacked (all bearer, `/api/v1`, in `openapi.yaml`):
  - Rewards: `GET /me/rewards` (header, missions as tiles, points history, shop of unowned items plus upcoming, My items; texts in
    the caller's language, pictures as site paths), `GET /me/rewards/theme` (the equipped theme's validated tokens or null),
    `POST /me/rewards/claim|redeem|equip|settings`. The web page and the API share one builder (`buildRewards`).
  - Discord: `GET /me/discord` (`configured` stays false without Discord OAuth credentials, so the app hides the row like the site),
    `DELETE /me/discord`. Linking stays a browser round trip.
  - Region node operator: `GET|POST /me/operator`, `POST /me/operator/waitlist`, `POST /me/operator/reply`, same checks as the form.

## v0.79.0 — 2026-11-03

- Equipped Rewards theme applies on the whole site: the layout writes the account's theme (openpak-theme/1 tokens, light and dark)
  as a `<style>` after the stylesheet and sets `<meta name="theme-color">` from its paper colours. Every value is checked as a strict
  hex or rgb() colour (`theme.go`); the style's sha256 is added to the CSP's `style-src`. The equipped theme is cached 45 s per
  account (dropped on equip or buy); a slow, broken or unavailable rewards service never blocks a page, it shows the default look.
  `--on-accent` is a new custom property: text on accent fills follows the theme.
- Preview: a Preview button on every theme (Shop tile and dialog, My items). `GET /themes/{id}` (public, validated tokens only, 404
  for anything that is not an active shop theme) feeds `static/themepreview.js`, which applies the tokens at once, following the
  system light/dark setting, and keeps the preview for the session. A bottom bar (a region; above the tab bar on phones) shows
  "Previewing <theme>", Buy <price> or Equip, and Stop preview; Escape stops it. Buying, equipping or stopping clears it.
- Shop: seasonal items before their date show as cards after the shelves with "Coming <date>" (localised) and their price, not
  buyable and hidden once owned or closed. Needs rewards v0.4.0 (`?upcoming=1`).

## v0.78.1 — 2026-11-02

- Rewards, Missions: no mission is a list row any more. Every mission is a tile with a picture: a mission that gives a badge shows it; the
  series (first friend, 5 and 10 friends; 10, 50 and 100 hours; 30 and 100 days; 3, 10 and 25 games) are ladder tiles like the others
  (`ladders.go`); daily and weekly missions that give points only show static art in the badge system (`web/static/rewards`).
  Sections are Ready to claim, In progress and Completed, all tiles. Play time targets read "10 h".
- Rewards, Recent points: each entry is a small card with a picture (the mission's badge or art, the shop item, art for play time, the
  daily check-in and a new game), the title, the date and the signed points.
- Test fake and previews use the real item ids and the live missions.

## v0.78.0 — 2026-11-02
- **Rewards redesign.** `/account/rewards` is now a header (balance, today's cap, next step) over four
  tabs: Missions, Shop (tile shelf and a confirm dialog), Collection (Founder seal, equip) and Settings,
  with typed success and error messages and every string in all six languages. `/admin/rewards` moved
  into the admin package and the System Settings nav. Shared rewards fake: `internal/rewards/rewardstest`.
- **Badge ladders as tiles.** A ladder shows once: its next tier in Missions, its highest earned tier in My items. The Shop lists only what you do not own; My items has the equip buttons. Every /account page shares one section nav, which now links Pakka for accounts that may use it.

## v0.77.1 — 2026-11-02
- Adds the hub page handler missing from v0.77.0 (its build failed); no other change.

## v0.77.0 — 2026-11-02
- **Rankings contract, hub and public API.** Every game server that keeps rankings serves the same
  read-only internal endpoints (`/internal/rankings/boards`, `/boards/{id}`), documented in
  `docs/rankings-contract.md`; `rankingsapi/rankingsapi.go` is the helper servers copy. The website reads
  them with one generic client (`internal/companion/contract.go`) instead of per-title adapters, names the
  players through the account core, and shows a Rankings tab only for a title whose server has scored boards.
- New `/rankings` hub: every game with rankings, by console, with search; the Rankings tab pages
  (`?offset=`) and shows player pictures.
- New public `GET /api/v1/rankings`, `/rankings/{slug}`, `/rankings/{slug}/{board}` (limit, offset,
  `around=<account id>`), cached 30 seconds.
- Mario Kart Wii moves onto the contract (wfc-race v0.4.1); Pokémon Global Link keeps its own source.
  Titles served: Mario Kart Wii, 7, 8 and 8 Deluxe, Pikmin 3, Splatoon (Wii U), Puyo Puyo Tetris, Sonic &
  All-Stars Racing Transformed, Terraria (Wii U), Dr. Luigi, Dr. Mario: Miracle Cure.
- Switch players are named through nx-baas `GET /internal/switch/player` (nx-baas v0.57.0).
- `WFC_RACE_URL` is no longer read.

## v0.76.0 — 2026-11-02
- Features page grouped by console, with a "Core services" group.
- Friend codes for the Wii U, Xbox, Xbox 360 and PSN networks; five planned networks listed; console icon and filter tweaks.

## v0.74.1

- SSO token answer gains `switch_pid` (NEX principal id, decimal string) and `wfc_user_id`
  (console user id, decimal string), each null without an active link. No `n3ds_pid`: the
  PNID is one for Wii U and 3DS, `wiiu_pid` serves both.
- OpenKart lists Mario Kart 8, 8 Deluxe, 7 and Wii; their game pages get the Open OpenKart button.

## v0.76.0

- **Supervised accounts.** Account > Parental controls gains a "Supervised accounts" section backed by the
  parental controls core (`PARENTAL_GRPC_ADDR`, `PARENTAL_HTTP_URL`, `PARENTAL_INTERNAL_KEY`,
  `WEBSITE_PARENTAL_KEY`): invite an account by handle, accept or decline, stop supervising, and set
  "OpenVerse: off / read / read + post" per supervised account (default off). Translated (en, de, es, fr, it, pt-BR).
- Pakka is never available to a supervised account (no parental override), and the Discord lookup's
  `supervised_or_minor` is true for a supervised account. A core that cannot answer counts as supervised.

## v0.74.2 — 2026-11-02
- **Link Discord.** Account > Linked platforms can link a Discord account (OAuth2, `identify` only; the
  token is revoked at once, one Discord account per OpenPak account, unlink, audit log). Pakka on
  Discord reads it through `GET /internal/discord/{discord_id}` (internal key). Needs
  `DISCORD_OAUTH_CLIENT_ID`/`DISCORD_OAUTH_CLIENT_SECRET`. See docs/discord-link.md.
- **Pakka, the assistant.** A chat panel at `/account/pakka` (linked from the account menu and the
  Help page) and `/api/v1/pakka/*` for the app, forwarded to the Pakka service with a service key,
  the account id this site resolved, and a short-lived grant Pakka hands back to read the
  signed-in person's own consoles, friends count, Rewards and service status
  (`/internal/pakka/tool/*`). For accounts aged 18 or over only: child, supervised, under-18 and
  no-birthday accounts get a plain "not available" page and no entry point. A data-use notice must be
  accepted first (Meta's terms for the model allow training on content). New privacy section
  (`/privacy#pakka`), docs/pakka.md. Enabled by `PAKKA_URL` and `PAKKA_CHAT_KEY`.
- **Open sites directory.** `/sites` lists OpenSplat, OpenKart, OpenMaker and OpenVerse as tiles
  (menu and footer link it); the details of Splatoon, Mario Kart 8 (Wii U) and Super Mario Maker
  1 and 2 gain an "Open <site>" button. SSO built-in origins are now splat., kart., maker. and
  verse.openpak.org.
- **Companion sources.** Mario Kart Wii course rankings (wfc-race v0.2.0 JSON endpoint),
  Pokémon Global Showcase rankings and GTS listings on DS and 3DS Pokémon titles, and PS3
  trophies at `/account/trophies` (`GET /api/v1/me/trophies`). See docs/companion.md.
- **Sign-in for subdomains.** `GET /account/sso/authorize`, `POST /internal/sso/token`,
  `/account/sso/logout`: an authorization-code flow (60 s single-use code, exact https redirect
  allowlist per client, optional PKCE) so opensplat, openkart, openmaker, openverse and rewards reuse the
  openpak.org login. See docs/sso.md.
- **Rewards.** `/account/rewards` (points, missions, shop, inventory) and `/admin/rewards` (flags
  queue) over the rewards service.
- **Title companion pages.** `/titles/<slug>` with tabs per feature (rankings, "my stats"), a shared
  rankings component (podium, list, around you, board picker) and a shared stat card, plus the JSON
  beside them under `/api/v1/companion/titles/...`. Titles opt in through `internal/companion`; a
  title with no feature has no page. See docs/companion.md.
- **Play activity.** `/account/activity` and `GET /api/v1/me/activity`: what the signed-in account
  played per title and network, from the account core's play log (`GetPlayHistory`).
- `/link`: the page where a game's device-code sign-in (Minecraft Dungeons first) is approved, now in the site layout with the site's own sign-in. Signed out it offers sign-in and comes back (`/login?next=`, kept through two-factor and restore; only `/link?code=` is accepted); signed in it takes the code (prefilled from `?code=` or `?otc=`), asks "Link <title> to <account>?", and approves through xbl's private API (`XBL_INTERNAL_URL`). Expired, unknown and already-used codes each say so; attempts are limited per account and per address. The Switch adapter's pages, when mounted, keep `/link/…` only.
- `/press`: a press kit (description, fact sheet with live title counts per console, logo and emulator icon downloads, credits, contact, disclaimer), linked from the footer. Screenshots are still to come.
- **Turnstile for the app.** `POST /api/v1/register` and `POST /api/v1/password/forgot` now take a
  `turnstile_token` and, when `WEBSITE_TURNSTILE_SITE_KEY`/`WEBSITE_TURNSTILE_SECRET` are set,
  verify it with the client address exactly like the website's forms (400 `turnstile_failed`;
  503 `turnstile_unavailable` when Cloudflare does not answer, failing closed). Unconfigured,
  they behave as before. New public `GET /api/v1/auth/config` says whether Turnstile is on, with
  the site key and the widget path; `GET /turnstile-widget` is the widget alone for the app's
  webview, handing the token over its `OpenPakTurnstile` channel (`static/turnstile-widget.js`).
  Served from openpak.org, so the Turnstile widget needs no new hostname.
- **Automatic account erasure.** `internal/erasure` runs every `WEBSITE_ERASURE_INTERVAL` (1h)
  under a Postgres advisory lock: for each closed account whose grace period is over (the core's
  `ListDueAccountDeletions`) it erases saves (`DELETE /internal/accounts/{a}/saves`), chat
  (`DELETE /internal/accounts/{a}/messages`) and the website (ticket and crash files, avatar files,
  sessions, tokens, media, push installs, votes, compatibility reports, tickets, crash reports, ban
  record, operator applications), then calls the core's `FinalizeAccountDeletion`. A failed step
  is logged and retried next run; the account is finalized only when every step succeeded.
- Signing in to a closed account with the right password offers "Restore my account" until the
  erasure date (`POST /login/restore`); the API answers 409 `account_deletion_pending` and adds
  `POST /api/v1/token/restore`. Admins restore from the users page. Push installs are revoked at
  close. Delete-account copy and the privacy policy describe the 30-day grace and erasure.

- **Federation admission.** Servers join a node with the node key (`POST /api/v1/federation/join`)
  and get their own key; each announces its roles and hardware report, and runs a daily
  home-measured bandwidth self-test (`GET`/`POST /api/v1/federation/selftest`). `/api/v1/regions`
  lists only nodes in rotation and now carries `region`; waivers and server detail never appear in it.
- **Region node applications.** `/account/operator`: apply for an open location with the planned
  servers, contact and the operator terms, or join a country's waitlist; see the status and answer
  questions. Admin › Region nodes gains per-server specs, self-tests, compliance, rotation, waivers
  (audited), server revocation and key rotation, plus Applications (approve creates the node and shows
  its key once, reject with a reason, ask for info) and Wanted locations (the coverage plan).
- `/operators`: operator terms with the core's figures (store migration 0023 for applications).
- `/operators` adds the data processing agreement (rooms only, logs deleted within 7 days, incidents
  within 72 hours, deletion on leaving), a dedicated box with OpenPak Node OS (Fedora CoreOS)
  preferred, and the location policy: no nodes in mainland China or Russia. Applications and
  waitlist entries for CN and RU are refused.
- Feature status `in-development` (badge "in development"; status page "In development", which
  is also the new label of "building"). Xbox, Xbox 360 and PS3 fall back to it; PSP and later
  stay planned.
- `/privacy` names Cloudflare, Oracle Cloud, Zoho Mail, regional node operators and GitHub
  downloads, and says essential cookies only. `/legal` gains the name and logo rule.

## v0.72.4 — 2026-10-17

- Status page: "Wii U / 3DS" share one row too, each row with both logos and a summed count.

- Status page: Wii and DS share one "Wii / DS" row (one online count).

## v0.72.3 — 2026-10-17

- Status page: Wii U, 3DS, Wii, DS now live with online counts; Xbox, Xbox 360 and PlayStation 3 added as live.

## v0.72.1 — 2026-10-17

- Account page and `/me` friend codes now also list the Xbox gamertag, Xbox 360 gamertag and PS3 PSN ID.

## v0.72.0 — 2026-10-17

- **Networks area and one Xbox gamertag.** `/account` has a Networks section built from a table (`internal/pages/netsections.go`); the Xbox gamertag is its first entry. The edit goes to xb-account over mTLS (`XB_ACCOUNT_URL`, `XB_ACCOUNT_CLIENT_CERT_FILE`, `XB_ACCOUNT_CLIENT_KEY_FILE`, `XB_ACCOUNT_CA_FILE`, `XB_ACCOUNT_SERVER_NAME`; the certificate carries `spiffe://openpak/xb-provisioner`). The Xbox 360 target is skipped until its backend exists. A partial failure names the networks changed and not changed, and a retry reuses the request id.
- **BCAT relay** to the dataset service (`BCAT_URL`) for emulator delivery, previously only in the local image.

## v0.71.3 — 2026-10-12 (release cancelled)

- **Switch artwork for newly listed games.** The catalogue's 17 missing title IDs are now filled, checked against the local games and title database. The 31 remaining requested beta games have working image endpoints. Minecraft Dungeons 2 (`0100A7C01B792000`) was moved to requestable by the owner; its official Nintendo artwork and support for serving local Switch icons are prepared in source, but the release was cancelled before deployment.

## v0.71.2 — 2026-10-11

- **Don't Starve Together is listed as a game server.** Its Switch title (`010090100E334000`) now has a health probe in the status page and admin monitor. The status page shows its live player count under Game servers as well as Being played right now.

## v0.71.1 — 2026-10-11

- **Unknown apps count as online.** Titles absent from the website's database, such as DBI, no longer appear under "Being played right now" or increase the homepage's "In a game" count. They still count toward online totals. The status page, status API and admin monitor use the database's title names.

## v0.71.0 — 2026-10-11

- **Tiles without the name.** On /titles and the landing shelf the art carries the game's name, so the tile shows none: console and status sit on the bottom of the art, as on the HOME shelf (the shelf shows the players online instead of the console while someone is playing). The name stays for screen readers and as the tile's tooltip, and a tile with no picture shows it under "Picture coming soon".
- **A new title dialog.** A header with a larger picture, the name, console, status and dates; a close button; the body scrolls under it and the footer sticks. On a phone it is a sheet that rises from the bottom.

## v0.70.2 — 2026-10-11

- **Titles with a game server are listed.** Clubhouse Games: 51 Worldwide Classics and Super Mario 3D World + Bowser's Fury are alpha, which put them behind "Request a game" even though players were on them (the landing page counted them). A title OpenPak runs a server for now sits in the grid whatever its status.

## v0.70.1 — 2026-10-10

- **Risk of Rain has its picture again.** The catalogue names an update title (`…800`) for some games, and the icon source only knows the base game (`…000`); the icon relay and the name lookup now map an update to its base title.
- **"Picture coming soon" placeholder.** A title without art, or whose icon fails to load, shows its console's logo with "Picture coming soon" (translated) on the tile; the dialog shows the logo alone.

## v0.70.0 — 2026-10-09

- **Game tiles on /titles.** Every title is a square tile as on the HOME shelf: the art, then the name, console and status underneath (nothing sits on the art). A title not served yet is dimmed, like archived software on a console.
- **Real cover tiles for the other consoles.** 276 of the 296 non-Switch titles get a 256 px tile cut from the game's real art: a SteamGridDB square grid that is only the game's own art and title logo, otherwise the published cover cropped past its platform band and badges. Sources and SteamGridDB authors are in `web/static/art/titles/SOURCES.tsv`; `scripts/title-art` rebuilds them and makes pick sheets for new titles. The titles grid, the title dialog and the HOME shelf use them; a title without one keeps its console's mark.
- **OpenPak is a real console or Harbor.** A Switch title's compatibility grid is the Switch and Harbor (Windows, macOS, Linux, Android, iOS); other consoles list only the consoles that play them. Playability accepts `Harbor`. The downloads page lists Harbor (not public yet) in place of the retired emulator forks, with Harbor's own mark.

## v0.69.0 — 2026-10-09

- **Redesign: the site is a console's system UI.** The landing page is a HOME screen: a shelf of title tiles (what is being played right now first, with real Switch icons, then the featured titles, then "See all supported titles") and a row of round system buttons. The account page is a user page with a large round user icon and the friend codes, and `/admin` is laid out like System Settings, with the sections on the left and the page on the right.
- The selection cursor, a cyan ring that breathes around whatever is hovered or focused, is the site-wide keyboard focus indicator. Cyan only marks where you are; indigo stays for links, primary actions and beta.
- New palette: a cool console-shell grey with white tiles in light mode, charcoal in dark mode. The gradients, glass effects and all-caps labels are gone. Headings and UI text use M PLUS Rounded 1c, self-hosted under `/static/fonts` (OFL).
- Switch title icons are fetched at 256 px instead of 128, so tiles stay sharp.
- The page preview harness also renders the titles, saves, parental and admin pages.

## v0.68.0 — 2026-10-08

- **Save Data Cloud management.** `/account/saves` lists the account's console backups per game (name and icon from the catalogue) with date, size and which console made each (`Harbor` or `Switch`; never a device id). A game's "Manage backups" page deletes one backup or all of them. Deleting is two steps: a confirmation page, then a POST carrying `confirm=yes` and the CSRF token, for the signed-in account only. A deleted backup leaves the console's own list at once.
- API: `DELETE /api/v1/me/saves/{platform}/{title}` deletes every backup of a title (`{"deleted": n}`, 404 when none); each version in `GET /api/v1/me/saves` carries `console` instead of `device`, and the list's `usage` is the account's use against its quota.
- breaking: the emulator save routes `GET`/`PUT /api/v1/me/saves/{platform}/{title}` answer 410 Gone; the cloud is console archives only (saves v0.4.0).

## v0.66.0 — 2026-09-30

- **Playability: how far a game itself runs, per client.** A second axis beside `status`, which
  says how far OpenPak serves a title's online play. Every title row in `GET
  /api/v1/catalog.json` and in the `titles` array of `GET /api/v1/titles` gains `playability`,
  always present and `{}` when nothing is known: `{"Ryujinx": "playable", "Citron": "ingame"}`.
  The five words are `playable`, `ingame`, `menus`, `boots`, `nothing` — the ones Ryujinx, Eden
  and Citron already localize — and the client is named the way the /titles grid spells it.
- `PATCH /api/v1/admin/titles/{id}` takes `{"playability": {"Citron": "ingame", "Eden": ""}}`.
  It merges: only the named clients change, an empty status deletes that client's row, and a
  client left out keeps what it had. It goes through `store.UpdateRequest` like every other
  title edit, so the `request_changes` line and the `last_updated` bump come from one place.
  Anything but the five words, or a client the grid does not name, is a 400.
- The title dialog on /titles has an admin control per client, next to the product links.
- Ryujinx's own compatibility list seeds the `Ryujinx` column (`scripts/seed-playability`);
  Eden and Citron start empty, since neither ships a working list today.

## v0.65.0 — 2026-09-27

- **Parental controls: play activity says who played** (nx-baas v0.48.0). In `GET
  /api/v1/me/parental-controls/{moonID}/activity` each title gains `players` `[{id, nickname,
  minutes}]`, most first, and `anonymous_minutes`, the time played with no user selected. The
  nickname comes from the console's own player list and is left out for a user it no longer
  lists; a title from an older nx-baas reads as `[]` and 0.
- The page shows, under each title, who played it and for how long, with the player's picture
  ("A user no longer on this console" for one it no longer lists), and "No user selected" as its
  own line only when there was such time. The wording is the app's, in all six languages.

## v0.64.0 — 2026-09-27

- **Parental controls: a parent names each console** (nx-baas v0.48.0), so two under one account
  can be told apart; the console never sends a name of its own. `PUT
  /api/v1/me/parental-controls/{moonID}/name {"name"}` answers 204, 400 `invalid_name` over 32
  characters (characters, not bytes) or with control characters, or 404. Surrounding whitespace
  is trimmed and an empty name clears it. Until nx-baas stores names it answers 502
  `service_unavailable` for a console the caller does manage.
- `GET /api/v1/me/parental-controls`: `nickname` is now the name to show (the parent's, else
  "Switch ···" and the last four of the serial number, else empty), and each console adds `named`
  (the parent chose it), `serial_number` and `firmware` (either may be empty).
- The page: a Rename button on each console (a form post, no password: a name is not a secret),
  and the serial number and system version in the console's status panel when known. The wording
  is the app's, in all six languages.

## v0.63.1 — 2026-09-27

- Parental controls page: removing a console asks for the account password again (and the
  second factor where there is one), like revealing or changing the PIN and saving restrictions
  (owner decision). The confirmation's wording is unchanged. `DELETE
  /api/v1/me/parental-controls/{moonID}` is unchanged: on the app, the phone's own unlock is the
  gate.

## v0.63.0 — 2026-09-27

- **Parental controls: what the parent changes** (nx-baas v0.46.0). `PUT
  /api/v1/me/parental-controls/{moonID}/setting {"setting"}` stores the whole document the console
  is served and answers `{"etag", "updated_at"}`. The client sends back what it was served with its
  changes applied, so keys it does not edit (the per-title entries a console reports) survive.
  Anything the console's parse table would not take is refused, not thinned: 400
  `{"error", "code": "invalid_setting", "path"}`, `path` naming the key, e.g.
  `customSettings.ageRestriction.ratingAge`.
- `PUT …/{moonID}/pin {"unlock_code"}` gives the console a new PIN at its next sync: 204, or 400
  `invalid_pin` unless it is exactly four digits (the console's entry field has four places).
  `Cache-Control: no-store`; the body is never logged.
- `DELETE …/{moonID}` takes a console off the account's list (204). The console is not told: it
  stays linked until it is unlinked there, with the PIN.
- `GET …/{moonID}/activity?days=7` (1 to 30, else 400) is the time used per day, newest first,
  and per title, named from the titles catalogue (`name` absent for a title it does not know).
  A day's `total_minutes` is the console's own count, HOME menu included, so it can be more than
  its titles add up to.
- Every new route answers 404 for a console another account manages, the same as for one that
  does not exist.
- **The page edits too.** `/account/parental` gains, per console, a "Change restrictions" editor
  with the parse table's fields only (level; under Custom, the age limit, rating system,
  communication, social media and VR; the play timer, every day or each day of the week, with
  minutes a day up to 360, bedtime and what happens when time is up), the per-title exceptions
  and always-allowed games read-only by name, "Change PIN" (asked twice), "Remove console" behind
  a confirmation, and play activity for the last 7 days. The editor writes only the controls the
  parent changed into the served document, refuses a form drawn before the document changed
  elsewhere, and after a save says "Saved. Waiting for the console." until the console's receipt
  names it — never "applied". Saving and changing the PIN ask for the password again (and the
  second factor where there is one), like revealing it. Every write is a form post with the
  site's CSRF token; the Custom and per-day controls are shown and hidden by CSS, with no script.
  The wording is the app's, in all six languages; the PIN note now says it is changed here.

## v0.62.0 — 2026-09-27

- **Parental controls: what the parent reads** (nx-baas v0.45.0). `GET /api/v1/me/parental-controls`
  adds per console `nickname`, `setting` (the document as served to the console), `players`
  `[{id, nickname}]`, `synced_at` and `synced` (the console's last receipt names the document now
  served), and `wrong_pin_attempts` (unix seconds, newest first, at most 20). The PIN is not in
  the list.
- `GET /api/v1/me/parental-controls/{moonID}/pin` answers `{"unlock_code"}` with
  `Cache-Control: no-store`, and 404 until the console has reported its PIN.
  `GET …/{moonID}/players/{playerID}/image` relays a player's JPEG. Both answer 404 for a console
  another account manages, the same as for one that does not exist.
- `POST /api/v1/me/parental-controls/unlock {"password"}` answers 204 or 403 (`wrong_password`)
  for a phone that cannot ask for its own unlock: it checks the password the way every step-up
  here does, returns no token and changes nothing. Five tries per account per minute, then 429.
- **A parental-controls page**, `/account/parental`, linked from the account menu: the app's
  screen with the same fields, words and order. The code while one is live, then each console
  with its sync state, restrictions, players, PIN and wrong-PIN attempts, and the pair button.
  The PIN is shown only after the account password is given again (and a code, where the account
  has two-factor authentication), by a form post whose answer is the page itself, so it is never
  in a URL. The strings are the app's, in all six languages.

## v0.61.1 — 2026-09-27

- Parental controls: minting a pairing code sends the account's display name to nx-baas, so the
  console's confirmation screen names the parent instead of showing "OpenPak". A failed name
  lookup costs the name, not the pairing.

## v0.61.0 — 2026-09-26

- **Parental controls for the app** (app v0.15.0): `GET /api/v1/me/parental-controls` lists the
  consoles an account manages and `POST /api/v1/me/parental-controls/pairing` mints the code to
  type on one. Both relay to nx-baas with `X-Internal-Key` — the device records live with the
  console-facing service because that is what the console asks for them — so this needs
  `NX_BAAS_URL` and `NX_BAAS_INTERNAL_KEY`; unset, the routes answer 503 and say they are not
  configured, which is kept distinct from 502 when the service itself answers badly.
- The account is always the bearer's: no request field names an account, or one household could
  read another's consoles.

## v0.60.3 — 2026-09-26

- Titles: a shop without a stored product page falls back to that shop's own search (GameStop,
  Micromania), not a Google search. The product pages themselves are being filled from web
  searches.

## v0.60.2 — 2026-09-26

- Titles: the compatibility line under the heading is one short sentence ("Coloured: played
  online. Grey: untested."). v0.60.0 and v0.60.1 were never built; this carries both.

## v0.60.1 — 2026-09-26

- Titles: a French reader gets Micromania where everyone else gets GameStop (chosen by the page
  language). The admin form still edits all three shops. v0.60.0 was never built; this carries it.

## v0.60.0 — 2026-09-26

- Titles: buy buttons for CeX, GameStop and Micromania link the game's own product page when one
  is stored (table `title_shop_links`, pasted by an admin in the title's dialog — only https links on
  that shop's own site are accepted) and search until then: CeX's own search, a Google site search
  for GameStop and Micromania. ↗ marks a product page, a magnifier a search. All three shops sit
  behind Cloudflare, which challenges scripted lookups, so the links are not filled automatically.

## v0.59.2 — 2026-09-26

- Titles: the dialog's buttons sit in even columns that fill its width and stack full-width on a
  narrow phone; the store buttons carry an ↗ (they open another site) and Close is the primary one.

## v0.59.1 — 2026-09-26

- Titles: CeX and GameStop are two plain buttons side by side; the CeX storefront picker is gone
  (webuy.com already sends a visitor to their own country's store).
- Titles: the dialog no longer shows the category (NEX, NPLN, …); only when it was added and updated.
- Titles: player reports are switched off for now: no "it worked / it did not" form and no
  `POST /titles/report`. The grid runs on playtime; `title_reports` and its store stay.

## v0.59.0 — 2026-09-26

- Titles: playtime marks a combination tested. The core (account v0.11.0 `GetPlaytime`) reports
  how long each title has been played online per client and OS across every player; a cell turns
  green at 15 minutes in one session or 30 in total, and amber when failure reports disagree (to
  investigate, neither side outvotes the other). Emulators name their OS in `X-OpenPak-Client`
  (`ryujinx/1.3.2 (macos)`); a console counts on its hardware cell; an emulator that named no OS
  is left out. The tooltip shows the minutes played. Without the core call the page keeps player
  reports alone.
- Titles: a "Find it on GameStop" button (the US store; its other storefronts closed or changed
  hands) next to CeX.

## v0.58.2 — 2026-09-26

- Titles: the compatibility grid is icons — a row per console or emulator, a column per OS
  (Windows, macOS, Linux, Android, iOS). Colour means players report it working, greyscale means
  untested; an amber or red ring means mixed or failing reports. A blank cell is a client that does
  not ship there. The dialog drops network, title ids and notes, and no longer lists Switch 2.
  Citron, Azahar and PPSSPP gain iOS.

## v0.58.1 — 2026-09-26

- Titles: a "Report a problem" button in each title's dialog opens a help ticket with the
  subject, category (Switch, Wii U/3DS or other) and a message naming the title already filled
  in. `/help` accepts `subject`, `category` and `message` query parameters for this.

## v0.58.0 — 2026-09-26

- Titles: clicking a title opens its details (category, network, title ids, notes, dates), a
  compatibility grid of every console, backwards-compatible console and emulator × OS that can
  play it (untested until someone reports), a signed-in "it worked / it did not" report per
  combination (one per account, latest wins; table `title_reports`), and a CeX search link —
  webuy.com by default, which sends a visitor to their own country's store, or a remembered
  storefront. `#t-<id>` links straight to a title.

## v0.57.7 — 2026-09-25

- Network status lists Risk of Rain Returns (switch-nexd, 23002). It went live on block 23000
  and was console-verified playable the same evening, but the game-server health map is keyed
  by title id by hand, so it was absent from the page while the catalogue already said `live`.

## v0.57.6 — 2026-09-25

- Network status lists Streets of Rage 4 (switch-nexd, 22882).

## v0.57.5 — 2026-09-25

- Network status lists Moving Out 2. Its sessions will live on Photon (the Fusion stack Outbound
  runs), so it answers on Photon's health endpoint; its Team17 gate is in nx-baas.

## v0.57.4 — 2026-09-25

- Network status lists Terraria (NPLN, openpak-terraria:21117) and Risk of Rain (switch-nexd,
  22892). Both were serving but neither had a health URL, so neither appeared on the page.

## v0.57.3 — 2026-09-24

- healthz: GET /healthz/{saves,chat} answers up (200) or down (503) for the off-box status page
- deps: grpc 1.83.2, x/image 0.46, pgx 5.11 (Dependabot)

## v0.57.2 — signed redirect ceiling (v0.57.1 rebuilt)

- The website serves the signed redirect ceiling at `/api/v1/network/ceiling` and generates
  network profiles against it; `openpak-policy` signs it on the owner's machine
  (docs/signed-ceiling.md).
- v0.57.1 carried this but its image did not build (the CI scratch directory sat inside the
  build context); v0.57.2 is the same code with the image built.

## v0.57.0 — add a friend by email; the address among your friend codes

- Add friend has an "Email address" choice, on the site and in the API (`kind: "email"`). The
  answer is the same whether or not the address has an account, so the field cannot be used to
  find out who is registered; only an exact, active address sends a request.
- Your email is listed with your friend codes (with a copy button) and in `/me`'s
  `friend_codes`, instead of under the name in the banner.
- The banner shows the account's current name. It read a copy saved at sign-in, which could be
  blank, so it showed the email instead.

## v0.56.3 — friend codes one column until a wide desktop

- The profile's friend codes are one column on phones, tablets and laptops, two from 64rem,
  and a code never wraps mid-way (at 940px the Switch code broke onto two lines).

## v0.56.2 — console logos from Wikimedia Commons

- Switch, 3DS, DS, Wii, Wii U, PS3, PSP, Vita and Xbox 360 use their Commons logos, generated
  into `web/static/consoles/` by the new `scripts/consoles.py`: cropped to the drawn art,
  fitted to the 36x24 slot, and given the contrast rule in both directions (lighter for the
  dark file, darker for the light one). `CREDITS.md` lists the sources.
- Console tiles are 3:2 instead of square, and the filter chips' logos wider, so the
  wordmarks are not shrunk to a hairline.

## v0.56.1 — two game servers named

- The status page named two game servers by their title id: Mario Golf: Super Rush (its server
  is keyed by the update's id) and Splatoon 2 (the European edition's id). Both are named now.

## v0.56.0 — add a Wii U friend by NNID

- The add-friend dialog has a **Wii U Nintendo Network ID** option, resolved through the NNID
  nn-account (v0.8.0) publishes on the Wii U link. The API's `kind` takes `wiiu` too, and the
  profile's friend codes show the NNID once it is published.
- The per-kind patterns live in `site.js` only: a single static pattern could not accept a name
  without also accepting a malformed code. Without script the field takes any text and a code
  that is not one gets "no account for that code", as a wrong code always has.

## v0.55.1 — every friend code in /me

- `GET /api/v1/me` returns `friend_codes`: the list the profile banner shows (kind, console,
  label, code), so the app can show the 3DS code and, once published, the Wii U NNID.
  `openpak_code` and `friend_code` stay, read from the same list. The banner and `/me` share
  `accounts.FriendCodes`, so they cannot list different codes.

## v0.55.0 — friend codes and an OpenPak code

- **OpenPak codes.** Every account has one (`OP-XXXX-XXXX`, minted on first use, table
  `openpak_codes`, migration `0012`), for adding friends whatever console either of you has.
  Website-owned: only the site and the app take one. `GET /api/v1/me` returns `openpak_code`.
- **The profile banner lists every code** people can add you by: OpenPak, Switch, the 3DS
  friend code (derived from the 3DS link's principal id exactly as nn-account derives it), and
  Wii U's NNID once nn-account publishes it on the link. Each has a copy button. The email and
  its verified state sit under the name.
- **Add friend** is a button on the Friends card that opens a dialog: pick the kind of code
  (OpenPak, Switch, 3DS), type it into a field masked to that shape, send. Works without
  script (one pattern accepts all three). `POST /api/v1/me/friends/requests` takes an optional
  `kind`; omitted, an OpenPak-shaped code is taken as one and anything else as Switch.
- Wii U and 3DS links now show under Linked platforms, without a revoke button: they are
  nn-account's console accounts.

## v0.54.1 — account page fixes

- The account section nav becomes the sidebar from 48rem instead of 60rem, so a laptop-sized
  window no longer cuts the row off; on a phone the row fades at its right edge to show it scrolls.
- The profile card: only the avatar reaches into the cover, the name and friend code sit below
  it, and the code has room before its copy button.
- `/titles?console=…` scrolls the chosen console chip into view on a phone.

## v0.54.0 — redesign

- **New look across the site.** Same indigo from the logo, a warmer dark palette, pill buttons,
  larger cards and one set of status colours: live green, **beta indigo** (it runs, so it is no
  longer amber), alpha/partial amber, planned grey, down red (`badgeClass` returns `beta`).
- **Mobile first chrome.** Glass header; below 60rem the links move into a bottom tab bar (Home,
  Titles, Status, Get started, Account). Plain links, so every page still works without script.
  The footer is three link columns with the language picker, which now submits on change.
- **Landing** is a live dashboard: a hero with the people online, in a game and the titles
  being played right now (from the session leases, hidden if they cannot be read), the
  platform tiles, how it works, a feature grid with cloud saves and chat, news and titles.
- **Titles and features** share one filter bar: search (`/` focuses it), a state toggle and
  console chips over a card grid. `/titles?console=Wii` opens with that console chosen.
- **Status** is a summary banner with counts and four panels. **Downloads** is a card per
  client. **Account** has a section nav (sidebar on desktop, a swipeable row on a phone), a
  profile card with a copyable friend code, and every section in its own card.
- `web/static/site.js`: the copy button and the language auto-submit; both optional.
- New strings in all six languages (`nav.home`, `nav.getstarted`, `landing.live.*`,
  `landing.trust.*`, `landing.f4/f5.*`, `landing.cta.*`, `landing.head.accent`, `footer.*`,
  `account.copy/copied`).

## v0.53.1 — voice chat hardening

- A phone may send at most 40 signaling frames a second; the rest are ignored. Before, one
  phone flooding a room could fill another phone's queue and get that phone dropped.

## v0.53.0 — voice chat

- **Voice chat for the phone app** (`internal/voice`). As on Nintendo's service the audio
  never touches the console: the app talks WebRTC phone to phone and this process only
  holds rooms and relays signaling. `GET /api/v1/me/voice` finds the room of the game you
  are in (the matchmaking gathering, asked of the title servers in `VOICE_GATHERING_URLS`;
  switch-nex v0.3.1 answers), `POST /api/v1/me/voice/rooms` makes a code room,
  `GET /api/v1/me/voice/rooms/{code}` shows one, and `GET /api/v1/me/voice/ws?code=` is the
  signaling WebSocket (bearer in the header, or subprotocol `bearer.<token>` from a
  browser). Full mesh, 8 phones a room. The welcome carries STUN and a time-limited TURN
  credential for coturn's shared secret (`VOICE_TURN_SECRET`, `VOICE_TURN_URLS`,
  `VOICE_STUN_URLS`). `GET /internal/voice/room?account_id=` (`WEBSITE_INTERNAL_KEY`) is the
  console lobby page's data, through nx-baas. New error codes `voice_room_unknown`,
  `voice_room_full`. New dependency `github.com/coder/websocket`.

## v0.52.0 — 2026-09-23

- **Help tickets.** Signed-in people open a ticket on `/help` (`/support` redirects there):
  subject, topic, message and an optional file (10 MB), then follow and answer the thread.
  The app gets the same under `/api/v1/me/tickets` (list, open, thread, reply, attachment;
  JSON or multipart; in openapi.yaml). `/admin/tickets` is the queue (open, waiting,
  closed, assigned to me) with replies, internal notes, reply-and-close, assign, close and
  reopen, all audited. The website has no mail path, so nothing is emailed: replies show
  on the site and in the app, plus an FCM push (`data.type = ticket_reply`) when push is
  configured. Migration 0010.
- **Crash reports.** `POST /api/v1/crash-reports` (public, 20 per 10 minutes per client,
  optional bearer links the account): multipart `meta` JSON + `attachment` up to 20 MB
  streamed to disk, or bare JSON; sources ryujinx, citron, eden, nro, app. `POST
  /api/v1/internal/crash-reports` takes nx-baas's console error reports with
  `X-Internal-Key` = `WEBSITE_INTERNAL_KEY` (only bad input is a 4xx). `/admin/crashes`
  groups by signature (source + error code + title + top frame or message, numbers
  blanked) with counts and versions, filters by source, version, title, error code, date
  and state, and a report shows its fields and file, resolves alone or with its group, and
  links to a ticket. Migration 0011.
- **Console news.** `/admin/console-news` authors the Switch News tab through the news
  service's admin API (`NEWS_ADMIN_URL`, `NEWS_ADMIN_KEY`): channels (create, edit, icon,
  retire/restore), articles (languages, body, footer, lifetime, published-at, pickup,
  priority, essential pickup, motif or image, game/shop/browser button; retire, restore,
  delete), Publish with the build it switched to or why nothing switched, Rollback to the
  previous or any kept build. Hidden when unset.
- **Store.** `/admin/store` manages the homebrew eShop through nx-baas's store admin API
  (`STORE_ADMIN_URL`, `STORE_ADMIN_KEY` or `NX_INTERNAL_KEY`): titles, metadata per
  language, icon, publish/unpublish, delete, per-title download stats, and version upload
  (base or update, with the content list nx-baas verifies the NSP against). The NSP is
  streamed browser → website → nx-baas and never buffered. Hidden when unset.
- **Bans everywhere.** `docs/ban-lookup.md` is the contract other services code against:
  the core's `Identity.GetAccount` status (plus the `account_banned` event), or the
  website's `GET /internal/bans/{account_id}` / `?namespace=&subject=` (internal key) with
  reason, actor and time. `/admin/users` lists banned accounts with who banned them and
  why (migration 0009, backfilled from `admin_audit`), and a ban drops the account's
  website sessions and bearers at once.
- Files for tickets and crash reports live under `WEBSITE_ATTACHMENTS_DIR`
  (default `storage/attachments`; mount a volume) and are always served as downloads.

## v0.51.0 — 2026-09-23

- A title holds every id it has: `title_ids` (one per region, both games of a pair like
  Pokémon X / Y), primary first, with `title_id` kept as the first. Shown in
  `/api/v1/catalog.json`, `/api/v1/titles` and the admin write answers; `PATCH
  /api/v1/admin/titles/{id}` takes `title_ids` to replace the list (a bare `title_id` still
  replaces only the primary, `""` clears them all). No id may belong to two titles.
- Migration 0007 adds the column; 0008 fills every Wii U (27, 84 ids) and 3DS title (39 of
  40, 154 ids) and 104 Switch titles that had none (156 ids), only where a row has no ids
  yet. Sources and cross-checks are in `internal/store/title_ids.go`.
- The title-name lookup (`/internal/titles/name`, and `title_name` in the friends APIs)
  matches any of a title's ids, and a Wii U or 3DS update id (`0005000E…` / `0004000E…`)
  names its game. `/internal/titles/name` also takes `?id=`.

## v0.50.0 — 2026-09-23

- Cross-network presence with client labels. Every online friend in `/api/v1/me/friends`
  gains `platform` (switch, wiiu, 3ds), `client` (switch, ryujinx, eden, citron, wiiu, 3ds,
  cemu, azahar, or empty), `label` (Switch, Ryujinx, Eden, Citron, Wii U, 3DS, Cemu,
  Azahar; the platform's name when the client is unknown) and `title_name` (from the
  catalogue, nlib for Switch titles; empty when unknown), flat on the row as before and
  again under `presence`. `/api/v1/me/switch` friends' `presence` objects gain the same
  four. The phone shows "<title_name> on <label>" / "Online on <label>".
- The account page's friends list says which emulator a friend is on ("Kirby · Ryujinx",
  "Nintendo Switch (Ryujinx)").
- `GET /internal/titles/name?namespace=&title_id=` (internal key): the title name the
  adapters put into a friend's presence line on another platform.

## v0.49.6 — 2026-09-23

- The Switch claims every family it reaches, Nintendo's and the third parties both:
  `.nintendowifi.net` (so the connection test reaches OpenPak's own answer rather than
  measuring somebody else's internet), `.among.us`, `.photonengine.io`, `.exitgames.com`,
  `.demonware.net`, `.epicgames.dev`, `.ea.com`, `.xboxlive.com`, `.live.com`,
  `.mojang.com` and `.microsoft.com`. A console on OpenPak now reaches OpenPak for
  everything it resolves; `never` and the per-name `exact` list are empty, because a
  family covers each of them.
- `Universe`, the ceiling a platform map may narrow from, grows to match. It is still a
  ceiling: a family outside it is a startup error, and no profile can ask a client to
  redirect a name its own build does not already allow.
- Two tests that had stopped reflecting the code are fixed, and `main` builds green again:
  the v2 journey verified a fixture publication against the wall clock, so it began
  failing seven days after it was written, and the rollback journey still required the
  bundle digest to survive a rollback that now reissues and re-signs the bundle.

## v0.49.5 — 2026-09-20

- The catalogue names the game servers; the players file only knows where they answer.

## v0.49.4 — 2026-09-20

- Every game server has its title id, so its players are counted.

## v0.49.3 — 2026-09-20

- A game's players are counted whatever case its id arrives in.

## v0.49.2 — 2026-09-20

- Friends: the game they are playing, not a title id.
- docs: the hosts' ssh agent moved off /tmp.

## v0.49.1 — 2026-09-20

- Avatar URLs carry the media row's version: after changing the picture, the overview
  and `GET /api/v1/me` serve `/media/avatars/<id>/<size>?v=<…>` instead of the bare URL,
  so the browser and the app show the new picture at once instead of the cached one
  (`Cache-Control: max-age=300`).

## v0.49.0 — 2026-09-19

- Catalog entries carry `title_id`: the console's 16-hex title id, upper case, unique when
  set, empty when unknown. Written through the catalog API like any field (logged, bumps
  last_updated) and returned by `/requests`, `/titles` and `/catalog.json`, so emulators and
  tools join on the id instead of the name. Migration 0006 fills it from notes that lead with
  one (14 Switch titles).

## v0.48.0 — 2026-09-19

The database is the catalog. openpak/catalog's catalog.json no longer feeds the site.

- Write API: `POST /api/v1/admin/titles`, `PATCH` and `DELETE /api/v1/admin/titles/{id}`,
  for titles and features alike. Auth is a signed-in admin (plus `X-CSRF-Token`) or the new
  `WEBSITE_CATALOG_KEY` bearer. Status must be one of live, working, beta, alpha, partial,
  planned, requestable, not-feasible (`scaffold` is gone from the admin forms). A duplicate
  (kind, name, console) and deleting a title with votes are 409s.
- `requests` gains `date_added` and `last_updated`; a new `request_changes` table logs every
  create, update and delete (actor, time, old and new value per field) in the write's
  transaction. The admin title forms go through the same store call.
- `GET /api/v1/requests` carries `sort`, `date_added` and `last_updated`; `GET
  /api/v1/catalog.json` exports the catalog in the old file's shape plus the two dates.
- Removed: the catalog refresh loop, the embedded catalog.json, `CATALOG_URL`,
  `CATALOG_REFRESH` and `WEBSITE_SEED_TITLES`.
- `scripts/backfill-request-dates`: the one-off that dates existing rows from the catalog
  repository's history, run once after migration 0005.

## v0.47.0 — 2026-09-19

The site speaks German, French, Brazilian Portuguese, Italian and Spanish.

- Languages: the UI language follows Accept-Language (q-values; `pt` and `pt-PT` read
  `pt-BR`, `de-AT` reads `de`); a `lang` cookie set by a footer form (`GET /lang`, no
  JavaScript) beats it. Five catalogues (`internal/i18n/catalogue_*.go`, machine-drafted and
  reviewed against `docs/glossary.md`, the shared terms and form of address for the site and
  the app); admin pages stay English. A test fails when a non-admin key is missing from any
  language. Page titles, flash messages, nav landmarks and long dates follow the language.
- Account emails: calls to the account core carry the page language as `Accept-Language`,
  so verification, email-change and reset mails arrive in it (needs account core with
  `internal/mailtext`, 2a69299; older cores send English).
- API errors carry a stable `code` beside the English `error` (33 codes, listed in
  `openapi.yaml`) for the app to translate; a test fails when a mapped message is reworded.
- Atom feeds: `/feed/news.xml` (published articles) and `/feed/titles.xml` (title status
  changes from the `title.status` audit rows; notes and the admin stay out), linked from
  every page and cached five minutes.

## v0.46.0 — 2026-09-19

Wired to the account core v0.9.0 contracts (stubs refreshed from account 7b87201).

- Sign-in: the core names the session's account (`GET /v1/whoami`, CR-4); the password is no
  longer checked a second time over gRPC. Two-factor accounts get a second step on the web
  (`POST /login/2fa`, authenticator or recovery code) and in the API (`POST /api/v1/token`
  answers `202 {two_factor_required, challenge}`; `POST /api/v1/token/2fa` mints the bearer).
- Account security: two-factor setup (key and otpauth URI as text), enable (ten recovery codes
  shown once) and disable, with a warning first that consoles signing in with the password
  (Switch, Wii U, 3DS) cannot complete a second factor yet. Email change with a confirmation page
  at `/email/confirm`; a resend button while the address is unconfirmed. API:
  `/api/v1/me/2fa/setup|enable|disable`, `/api/v1/me/email`, `/api/v1/email/confirm`,
  `/api/v1/me/verify/resend`; `/api/v1/me` gains `email_verified` and `two_factor_enabled`.
- Deleting a 2FA account asks for a code as well as the password (web and `DELETE /api/v1/me`).
- Blocked accounts: listed on the account page with unblock; `GET /api/v1/me/blocked`.
- Friend codes: the code the adapter publishes on the link (`public_code`) is shown and looked
  up first; the adapter answer stays the fallback until adapters publish.
- Avatars: both PNG sizes are also published to the core's Media service (CR-2), best effort.
- Admin: `/admin/users` (search, ban/unban with a reason) and `/admin/reports` (queue, resolve)
  over the core's Moderation service (CR-5, CR-6), audited in the core under the admin's id and
  in `admin_audit`.
- `GET /api/v1/news`: the latest published articles for the app; empty when no news service is
  configured.
- Admin pages follow the public site's design: row lists with status badges instead of wide
  tables, one page head, consistent buttons.
- Account page: the profile, password, Wii/DS link and delete forms draw their inputs again (they
  used an undefined `stack` class); the avatar picker is a modal again.
- Downloads: the titles list's rows — logo, name, status, a Download button for the public
  releases — instead of step lists, per-platform paragraphs and a four-column table.
- Status: the switch-nexd titles are probed on their host health ports (switch-nex v0.2.16), and
  3D World, Kirby's Dream Buffet and Clubhouse Games 51 get rows.
- OpenAPI: the Switch, Wii U and 3DS emulator identity responses have schemas.

## v0.45.0 — 2026-09-19

- Registry: the v2 network registry runs as its own service, `cmd/openpak-registry` (same image,
  command `/app/openpak-registry`, ports 20140/20142); the website no longer serves `/api/v2`,
  holds the signing key or links sigstore/TUF. `GET /internal/status` for the admin page.
- Admin: `/admin/monitor`, `/admin/services` (every container on every host via
  `openpak-opsd`, filter by network, restart/start/stop/update, update badge), `/admin/news`,
  `/admin/titles`, `/admin/mods`, `/admin/registry`; a shared sub-nav; title-status and banner
  changes are audited; events show the newest 200.
- `openpak-opsd`: the per-host agent behind the services page (docs/opsd.md).
- Account: delete the account (password asked again), web and `DELETE /api/v1/me`; display name
  editable on the web; friends list shows who is online; decline an invitation on the web.
- Chat asks the core before sending, so a block is refused up front.
- API: decline a friend request, `GET /api/v1/titles`, `POST /api/v1/password/reset`; a profile
  edit that leaves out country or birthday keeps them.
- Landing: the latest news articles, when the news service is configured.
- Push: a fresh install starts at the newest event instead of replaying the history.
- Pages and API share the Wii/DS link and storage OAuth state (`internal/accounts`).
- OpenAPI validates; docs, example.env and CI (Go 1.27) brought up to date.

## v0.44.4 — 2026-09-19

- Security: every `/admin` form checks a CSRF token (config, federation node create and
  approve/revoke); signing out from an admin page works again.
- Status: the Switch-era NEX titles run inside `switch-nexd`, which has no health endpoint, so
  their rows say "Not checked" instead of reporting running servers as down. The banner now
  counts a game server that is not answering.
- Status: Wii U, 3DS, Wii and DS networks read "Beta" (DS was missing).
- Downloads: links to the published Wii U, 3DS, Wii and DS clients (Inkay, nimbus, the WFC
  patcher, Azahar, Dolphin, melonDS); platform states match the deployed networks.
- Copy: supported titles no longer claim to be "known to work"; invitations say joining from one
  does not work yet; landing mentions chat, cloud saves and Wii/DS linking; stale feature
  strings removed from the catalogue.
- Catalog: feature statuses follow the catalog (title statuses stay admin-owned), and a row the
  catalog drops is removed unless someone voted for it. The duplicate "Nintendo DS network"
  row is gone.
- Repository: the accidentally committed `openpak-policy` binary is removed and ignored.

## v0.44.3 — 2026-09-19

- Catalog: Dinkum and Kirby's Dream Buffet are beta.
- Saves: the list is sorted by game name.
- API: `POST /api/v1/register` and `POST /api/v1/password/forgot` (public, rate limited per IP,
  same answer whether or not the address exists); `POST /api/v1/me/password`.
- API: `POST /api/v1/me/links/wfc` links a Wii/DS by friend code; `DELETE /api/v1/me/links/{namespace}`
  unlinks the caller's own console.
- API: `POST /api/v1/me/avatar` also takes a multipart photo upload (`avatar`, PNG/JPEG ≤ 4 MiB);
  choosing an avatar through the API now stamps the media row, so consoles pick up the change.
- API: chat conversations serialise as `peer`/`newest` (were `Peer`/`Newest`).
- Security: `/account/link/revoke` only revokes one of the signed-in account's own links.
- OpenAPI: chat, saves, storage and `/me/switch*` routes documented; the contract test now reads
  every route file in `internal/api`, not only `api.go`.

## v0.44.2 — 2026-09-18

- API: restore, download and delete a save version (`/api/v1/me/saves/versions/{id}`), the
  same actions the saves page has, for the app.

## v0.44.1 — 2026-09-18

- API: `GET /api/v1/me/saves` names each game and gives its icon path, the same the saves
  page shows, so the app can draw them.

## v0.44.0 — 2026-09-18

- Saves: one row per game — icon, name, console logo, a version dropdown (picking one makes it
  current) and download/delete icon buttons; search and console filters above the list.
- Saves: the pin button is gone; the storage usage bar sits inside its row, themed.
- Saves: the storage section's missing strings (Google Drive, OneDrive, S3, WebDAV) are filled in.

## v0.43.2 — 2026-09-18

- Saves: Switch games show their icon and name from nlib; icons are relayed through
  `/titles/icon/{id}` so a player's game list never leaves this site from their browser.

## v0.43.1 — 2026-09-18

- Saves: each game shows its console logo, name and console instead of a bare title id.

## v0.43.0 — 2026-09-18

- Catalog: Super Mario 3D World + Bowser's Fury, Kirby's Dream Buffet and Clubhouse Games 51
  (served by switch-nexd) and Human Fall Flat and Dinkum (registered in npln) are alpha.
- `POST /api/v1/me/switch/link`: the console-link token for a signed-in emulator.

## v0.42.1 — 2026-09-15

- api: a half-configured registry names its missing variables

## v0.42.0 — 2026-09-15

- registry: the root is provisioned once, not minted at every restart

## v0.41.4 — 2026-09-14

- fetchtool: materialize nested payload paths

## v0.41.3 — 2026-09-14

- openpak-network: authenticate exchanges the CI identity for a build credential

## v0.41.2 — 2026-09-14

- registry: an empty registration scope is an empty array, not a null

## v0.41.1 — 2026-09-14

- Dockerfile: the builder image tracks go.mod's 1.27

## v0.41.0 — 2026-09-14

- netprofile: battle.net joins the universe
- policy: the v2 canonical policy, its schema and deterministic generation
- registry: revisions, sequences, atomic promotion and TUF signing
- api: the /api/v2/network distribution surface
- openpak-network: the certified build-time fetch tool
- openpak-policy: the operator console for the registry
- release: publish static openpak-network binaries and checksums

## v0.40.0 — 2026-09-13

- netprofile: names with an address of their own

## v0.39.0 — 2026-09-12

- release: build on the self-hosted runner with podman; private-repo minutes are metered
- release: job-scoped registry auth file
- WD-0: the app sees the Wii/DS link
- NP-0..NP-3: the network profile, generated from the live routing
- chat + catalog + friend-code lookup: land the remaining working tree
- release: REGISTRY_AUTH_FILE belongs on the steps

## v0.38.0 — 2026-09-11

- API: /me/wiiu and /me/3ds, the account's console identity from nn-account
- gofmt

## v0.37.0 — 2026-09-11

- Titles: the list is what has a server; the long tail is a Request-a-game dialog

## v0.36.0 — 2026-09-11

- Titles: the database is the source of truth for status

## v0.35.0 — 2026-09-11

- Titles: playable first, by console, alphabetically

## v0.34.0 — 2026-09-11

- Catalog: fetch the live openpak/catalog on a timer and reseed

## v0.33.0 — 2026-09-11

- Catalog: Mario vs. Donkey Kong: Tipping Stars

## v0.32.0 — 2026-09-11

- Catalog: fourteen more Wii U/3DS servers and Mario Kart 8 (Wii U)

## v0.31.0 — 2026-09-11

- Catalog: sync with docs/catalog (Wii U/3DS game servers, NPLN and Switch additions, statuses)

## v0.30.0 — 2026-09-11

- Proxy the mod catalogue under /api/v1 when MODS_URL is set

## v0.29.0 — 2026-09-10

- Link a Wii or DS from a friend code

## v0.28.0 — 2026-09-10

- Push: tell the requester when a friend request is accepted

## v0.27.1 — 2026-09-10

- Saves page: one-click clouds first, the bucket and WebDAV forms behind advanced

## v0.27.0 — 2026-09-10

- Storage of every kind: S3, WebDAV, Google Drive and OneDrive

## v0.26.0 — 2026-09-10

- Storage settings on the mobile API

## v0.25.1 — 2026-09-10

- Send the adapter the header it checks

## v0.25.0 — 2026-09-10

- The emulator surface: /api/v1/me/switch and the CA

## v0.24.2 — 2026-09-10

- Console marks: their real colours, and a variant that survives dark mode

## v0.24.1 — 2026-09-10

- Console marks: the real logos in a 3:2 slot, with credits

## v0.24.0 — 2026-09-10

- Cloud saves: the saves page, your own storage, and the emulator API

## v0.23.0 — 2026-09-10

- catalog: games for all eleven consoles, not just Switch

## v0.22.0 — 2026-09-10

- titles/features: match the app — coloured status pills, single-line feature rows

## v0.21.0 — 2026-09-10

- titles: console logo + name left, status pill or Request button right; ranking is admin-only

## v0.20.0 — 2026-09-10

- requests: votes for not-yet-playable games only; features display-only
- requests: enforce the votable rule server-side, not just in the UI

## v0.19.1 — 2026-09-10

- requests API: optional-auth list + path-param vote for the app

## v0.19.0 — 2026-09-10

- requests: votable titles + features seeded from the catalog
- site: embed the full 157-entry catalog (132 titles) for request seeding

## v0.18.1 — 2026-09-10

- site: fix /titles 500 (use $.Lang inside the titles range) + render test

## v0.18.0 — 2026-09-10

- site: featured titles on the landing page + a filterable/searchable /titles catalogue

## v0.17.0 — 2026-09-10

- site: list the 15 NEX titles + Splatoon 3 in the catalog and game-servers health page
- site: alphabetize the title catalog and game-servers list

## v0.16.0 — 2026-09-09

- Region nodes: public list, announce relay, admin page

## v0.15.5 — 2026-09-08

- Say online where the number means online
- Show the friend code, not the console's user id dressed as one

## v0.15.4 — 2026-09-08

- console.jpg answers for every account, not just consoles that uploaded

## v0.15.3 — 2026-09-08

- Every account has a face

## v0.15.2 — 2026-09-08

- The console's avatar reaches the site but never moves its version

## v0.15.1 — 2026-09-08

- docs: bring website's docs in line with what is deployed
- A core that cannot answer must not sign a phone out

## v0.15.0 — 2026-09-08

- An avatar set on a console is the account's avatar

## v0.14.1 — 2026-09-08

- Status rows are one line

## v0.14.0 — 2026-09-08

- Status rows carry their state in the tint

## v0.13.0 — 2026-09-08

- Rebuild the site on Tailwind, mobile first

## v0.12.0 — 2026-09-08

- Document the status page's health checks and the off switch
- Make the site behave on a phone

## v0.11.0 — 2026-09-08

- Check the game servers for real, and publish the numbers

## v0.10.0 — 2026-09-08

- Game servers and console networks on the status page

## v0.9.0 — 2026-09-08

- A status page about games and players, not about processes

## v0.8.0 — 2026-09-08

- Profile editing and avatars on the mobile API

## v0.7.0 — 2026-09-08

- Push notifications, driven by the core's event stream

## v0.6.0 — 2026-09-08

- Presence and an invitations inbox on the mobile API

## v0.5.1 — 2026-09-08

- Country and date of birth on the account page

## v0.5.0 — 2026-09-07

- Ask for country and date of birth when creating an account

## v0.4.0 — 2026-09-07

- Give the site the brand's colour and more presence

## v0.3.0 — 2026-09-07

- Change your password from the account page, and stop caches serving stale CSS

## v0.2.1 — 2026-09-07

- Adopt the OpenPak logo: site icon and header mark

## v0.2.0 — 2026-09-07

- Site UI pass: new landing/features/downloads, avatar presets, friend codes

## v0.1.2 — 2026-09-07

- CI: drop the sibling account checkout, the contracts are vendored
- Verification links worked nowhere: JoinPath ate the query string

## v0.1.1 — 2026-09-07

- Vendor the account-core stubs so the image builds outside the workspace

## v0.1.0 — 2026-09-07

- Ship a container image on tag: rootless-ready Dockerfile + ghcr release workflow [d7df6d3]
- store: idempotent migration SQL (safe re-run after schema_migrations loss) [f970d78]
- website: openpak.org site, account portal, mobile /api/v1 (W1-W4) [dac898e]
