# Website

OpenPak's Website.

| | |
| --- | --- |
| Network | Switch, Wii U, 3DS, Wii, DS |
| Role | Public site, account portal and the `/api/v1` mobile API at openpak.org |
| Depends on | [`account`](https://github.com/openpak/account), PostgreSQL |
| Image | `ghcr.io/openpak/website` |
| Licence | AGPL-3.0-only |

## Public lobby activity

The account friends page, `GET /api/v1/me/friends` and the Community presence roster use the existing game audience rules. A visible title session starts as `connected`. The optional `game_activity` field changes to `lobby` only when the matching game's public directory lists that account. The friends API returns the field on the row and inside `presence`.

The lookup reuses `COMMUNITY_LOBBY_URLS` and `NX_INTERNAL_KEY` with a shared 500 ms deadline. It requests no restricted scopes. Missing feeds, invalid rooms and timeouts leave the session connected. Run `go test ./internal/lobbies ./internal/api ./internal/pages` to check the behavior.

## What it serves

| Endpoint | What |
| --- | --- |
| Site and account pages | Registration, sign-in, recovery, profile with friend code and console links, friends, invitations, moderation |
| `/api/v1` | Versioned mobile API, contract in [`openapi/openapi.yaml`](openapi/openapi.yaml) |
| [Staff pilot](docs/staff-pilot.md) | Separate two-factor sessions, suggestions, case assignments, incident acknowledgements and private Discord reports |
| [Developer workspace](docs/developers.md) | Self-hosted Scalar API client, OpenPak SSO and per-account access at `/account/developers` |
| `/admin` | Operator and moderation pages, for accounts in `WEBSITE_ADMIN_ACCOUNT_IDS` |
| `/status`, `/healthz` | Game servers, console networks and players; liveness |

## Run

```sh
cp example.env .env   # then export the values
go run ./cmd/website
```

## Docs

- [Protocol](docs/protocol.md)
- [Deploy](docs/deploy.md)
- [Ban lookup](docs/ban-lookup.md)
- [Glossary](docs/glossary.md)
- [Handles](docs/handles.md)
- [Host agent (openpak-opsd)](docs/opsd.md)
- [Registry](docs/registry.md)
- [Title companion pages](docs/companion.md)
- [SSO](docs/sso.md)
- [FriendMii linking](docs/friendmii.md)

PRDs: openpak/prds (private)

## Local testing and contributing

Run the clean-checkout check without owner credentials or production access:

```sh
GOWORK=off go vet ./... && GOWORK=off go test -race ./...
```

Unit and template tests run standalone without production secrets or a live `account` instance.

- **Quickstart & starter tasks:** [Repository quickstarts](https://docs.openpak.org/contributors/quickstarts/) · [Contributor backlog](https://docs.openpak.org/contributors/backlog/) · [Ports](https://docs.openpak.org/contributors/ports/)
- **Owner & triage:** `core` team · [Issues](https://github.com/openpak/website/issues) · [CONTRIBUTING.md](https://github.com/openpak/.github/blob/main/CONTRIBUTING.md) · [SECURITY.md](https://github.com/openpak/.github/blob/main/SECURITY.md)

## Licence

AGPL-3.0-only. See [LICENSE](LICENSE).

## Rewards requests

The companion API returns HTTP 429 with code `rate_limited` when the rewards
service throttles a request. Respect `Retry-After` before refreshing. Never
automatically resubmit a claim. A throttled component stops the rest of the
rewards page fetch so clients can keep their previous view.

`/account/rewards?tab=shop` lands on top-level category cards (`?kind=`, `?sub=`
for icon packs/game shelves, `?slot=` for game cosmetic slots, `?q=`,
`?affordable=1`, and `?page=` at 24 items per page), while `/api/v1/me/rewards`
continues returning the full shop catalogue enriched with additive `pack_slug`,
`pack`, `slot` and `rarity` item fields.

The Rewards client accepts up to 16 MiB of decoded JSON from `/v1/catalog`
and `/v1/me/catalog`, including upcoming items. Other JSON responses retain
the 4 MiB limit. A malformed or oversized active catalogue makes the companion
API return HTTP 502 (`rewards_unavailable`) so it cannot appear as an empty shop.
The website displays its existing loading failure message. Items without a
preview use game art when available. An empty `img` signals that the app should
skip the thumbnail in category artwork and display its fallback on the item card.

For game categories the website and companion API use 4:3 covers from
`web/static/rewards/subcats/game-<game-id>.webp`. The shop uses the dedicated
`game-crash-team-racing.webp` cover for Crash Team Racing Nitro-Fueled.
The collection keeps the original title icon. Each of the seven kart racing
slots uses its own `game-crash-team-racing-<slot>.webp` cover. Profile titles
use their individual preview assets through `/account/rewards/preview/{id}`.
Preview changes leave the title text and account entitlements unchanged.

## Community pilot

The signed-in /account/community page and POST /api/v1/me/community use
the configured chat service. The pilot requires an active,
unsupervised adult account with a known birthday. Unavailable eligibility
checks deny channel access. Game links and News remain available independently.
Use a matching chat build with its private Pakka monitor configured. Channel
interactions require JavaScript. The private assistant is separate from the Community screen. See [the mobile API contract](openapi/openapi.yaml).

Native reports and appeals are scoped to channel staff. The staff tools
links use existing website operator checks. A Community role does not
grant access to the site administration panel.

### Community compatibility pilot

Eligible accounts can report whether online play worked for a live or beta
title. The Community web form and POST /api/v1/me/community/results use
the same title_reports ledger as the catalogue. Send {} for supported setups
and aggregate counts. To replace a vote send game (numeric catalogue ID),
client, os and works (boolean) from one supported option. The account comes
from the session. No voter list is exposed. Erasure deletes the account's
reports. These reports do not set staff status or request priorities.
The optional numeric verse query selects an OpenVerse community after login.

Community channel controls include search and older pages, follows, moderator
slow mode and pending screening counts. Admins can apply category and channel
rules, inspect effective access without reading messages and review changes.
Deploy the matching chat backend before testing the controls.

Updates can show official cups, rotations, in-app reminders and event
rooms from chat. Retry an unconfirmed send without editing to reuse its
nonce. To test the rendered controls offline, make playwright-core
available to Node, set CHROMIUM to the browser executable and run
`COMMUNITY_BROWSER_TEST=1 go test ./internal/pages -run TestCommunityBrowser -count=1`.

In the Pakka staff queue, an enabled Community publisher exposes a draft
form for Updates. A second website administrator must approve each bulletin.
Review the submitted preview above the editor for the destination and role
audience. Changes to the audience require a new proposal. Use the same
publication key and increment the revision for corrections.

Community event cards offer an OpenVerse composer for matching live or
beta games. Enable the matching OpenVerse build first. The handoff sends
only the community ID and typed public event reference with no referrer.
It never forwards a room code, roster, message or user draft.

For an invitation-only pilot, configure COMMUNITY_CHAT_URL and COMMUNITY_CHAT_KEY
for the isolated chat instance, plus COMMUNITY_ACCOUNT_IDS with comma-separated
account UUIDs. Enrol those same accounts in the pilot database. The website
checks active adult status and supervision for every request. Remove access
from both lists when the pilot ends. Leave CHAT_URL and CHAT_INTERNAL_KEY
pointing to the normal direct-message service.

While the separate backend is configured, /healthz/community monitors it and
the account erasure worker deletes data from both chat databases. Removing a
pilot invitation does not skip erasure. Keep the backend configured while it
retains data, including after invitations are closed.

Community forwards attachment sends and downloads to chat under the current
account. Allow 1,500,000 bytes for JSON and 4,500,000 for URL-encoded forms.
No public attachment URL is issued. Channel moderation runs in the background.

For the native OpenVerse feed configure COMMUNITY_VERSE_URL on the private
network and a separate COMMUNITY_VERSE_KEY shared with OpenVerse. The
website verifies membership and resolves the game and account before
forwarding requests. Game and account IDs are never taken from a discussion URL.

The website migration `0032_verse_mentions` stores account-scoped post references for 30 days. Expired records are purged hourly and at startup. Configure the native OpenVerse integration and account handle resolution before testing. With two eligible test accounts, post a mention in a shared public test community. Check unread state on the second account, open the original, then verify that blocking the author hides the entry. No extra service is required.

GET `/api/v1/me/community/mentions` reads ten references at a time with optional `offset` and `unread=1`. Recheck current public channel or catalogue access, thread visibility, blocks and author binding before returning a preview. POST `/api/v1/me/community/mentions/read` accepts a posts array of up to ten IDs and updates only the authenticated account. Native publishing checks up to five handles. Indexing failure does not undo a successful post.

Apply the chat update before the website migration `0033_private_mentions`. The chat response includes a new group message ID only on a fresh send. Test with two eligible accounts. Mention a joined member and verify that leaving and rejoining does not recover the old preview. No separate private message text store is needed.

Pass `private=1` on the mentions endpoint to include private entries. For these, use the opaque post key for acknowledgements and the numeric message field for navigation. Request DM history with `from_mention=1` to recheck messaging access. Group history checks join boundaries. The gateway strips internal delivery receipts before replying to clients.

GET /api/v1/me/friends/{peer}/profile rechecks permission to message the
peer before returning their handle and avatar. A recent game summary is
available only when both friends qualify for Community. Responses are
uncached and omit real names, session timestamps and contact details.

Set COMMUNITY_NEWS_DIR to a read-only archive directory outside the web
root. Its news.json contains an items array, newest first, with title,
body, date (ISO 8601) and optional image (numeric attachment ID plus
.jpg or .png). Use only previously published Pakka announcements and
their images. Leave unset for an empty archive. This is separate from
the approval workflow for new announcements.

### Community support desk

POST /api/v1/me/community/staff/tickets requires a site administrator with active pilot access and live manage and history permissions for the private tickets channel. Use list with open, waiting or closed status, then view, reply, note, close or reopen by ID. The draft and t3 actions invoke the existing authenticated Pakka bridge. A draft is private until a staff member sends it.

## Desktop availability and game servers

POST /api/v1/me/community/presence refreshes an eligible player's 90-second presence lease. Omitting mode preserves the chosen setting. Invisible continues hiding game activity from friend views when the lease expires. The roster also surfaces live console and emulator sessions (`platform`, `client`, `console`) for non-invisible eligible accounts while keeping `game` visibility gated by `audience` and friendships. Migration 0029 stores only the latest mode, idle flag and expiry per account. Erasure deletes this row.

`GET /api/v1/me/community/channels`, `PUT /api/v1/me/community/channels` and `GET /api/v1/me/community/channels/subscribers` persist and query each account's subscribed sidebar game IDs and console channel slugs in Postgres (migrations `0036_community_channel_prefs` and `0037_community_channel_prefs_gin`), normalize aliases such as `wiiu`/`xbox360`, filter subscribers against account blocks, notify other live `/api/v1/me/live` connections for the same account with `"channel-prefs"`, and are deleted on account erasure.

POST /api/v1/me/community/lobbies reads configured Switch NEX feeds in parallel. Set COMMUNITY_LOBBY_URLS to a JSON object mapping game slugs (one entry per game) to trusted internal base URLs. The service uses NX_INTERNAL_KEY, rejects redirects, distinguishes unavailable feeds and returns anonymous slots except for self and visible friends. Verified `admin`, `developer` and `moderator` callers request `X-Community-Scope: staff-inspect` to view all public and private rooms with resolved member identities and room metadata. `GET /api/v1/avatars` and `/account` also include owned Rewards `profile_icon` items alongside the embedded 3D preset PNGs.

Eligible clients can read a handle and avatar through GET /api/v1/me/community/players/{peer}. The OpenVerse profile action first verifies the selected game's post with the internal bridge and returns this same player projection. Blocked requests receive no card. Only accepted friends get message access or eligible recent games.

The cards-v2 OpenVerse projection is required for native feeds. Deploy the bridge first. The website removes internal bindings, replaces author labels with account handles and counts unresolved posts without returning them. Console authors use active Wii U links.

The web channel list omits the legacy welcome room. Existing room links and history remain available.

COMMUNITY_VERSE_ROOMS maps supported public channel slugs to decimal OpenVerse olive community IDs as JSON strings. Seed the general rooms first. Verify destinations before enabling them. Clients send either a channel slug or a catalogue game ID. The server checks channel visibility and write access on each request. Earlier chat stays readable and legacy sends are refused. Welcome, rules and updates remain read-only.

COMMUNITY_PILOT_COUNTS=1 requests anonymous private occupancy only for a single eligible account matching the complete COMMUNITY_ACCOUNT_IDS value. Omit the flag for public deployments. Expanding enrollment disables this view. Open membership requires a separate opt-in for anonymous counts.

POST /api/v1/me/community/staff/logs reads current pilot scopes from chat. Returns up to 200 timestamped activity summaries with optional structured `details` (category, action, source, actor, subject, account_id, points delta, diagnostic fields, and troubleshooting hint) for the Community app's clickable detail dialog. The service scope includes manual operations from the latest 500 admin actions, the latest 100 service error groups and structured anomalies since startup, and anonymized recent crash reports. Raw logs remain in the admin viewer. The moderation scope includes authorized channel actions (with actor, subject, and post metadata) and account moderation audit entries. Verified site and Community administrators also see Rewards points earned/spent/adjusted/refunded and abuse flags (via `GET /internal/v1/admin/ledger` and `/flags`), small diagnostic activities from migration `0041_staff_activity` (auth failures, profile/password/linking changes, rewards claim/redeem/equip/settings events), support tickets, Discord links, and recent avatar changes. No secrets, passwords, tokens, or emails are recorded.

Community notifications support independent channel, category and app mutes. GET /api/v1/me/voice/rooms shows occupied public voice rooms to enrolled Community users. POST to the same route with listed=true to create a public room. Listing, lookup and socket access require enrollment. Default code rooms and game-specific invitations remain unlisted. Use the existing WebRTC client and signaling route for all three kinds.

POST `/api/v1/me/voice/call` with either `peer` or `group` to look up an active conversation call. Include `start: true` to create one when missing. A conversation ID never grants access. The API checks mutual messaging permission or joined group membership on lookup and socket connection and rechecks during the call every ten seconds. These calls stay out of public listings and expire on last departure. An eligible connected recipient can receive a `call:<room-id>` live event on first join, subject to group mute, Do Not Disturb and a 30-second per-caller cooldown. Fetch the room again before accepting. A pending invitation has `ringing: true`. Answer using `answer=1` on the signaling socket or POST to `/api/v1/me/voice/rooms/{code}/decline`. The first accepted response consumes the invitation. A `call-stop:<room-id>` hint clears banners on the recipient's other connected clients. A DM decline ends the unanswered room and sends a `declined` frame to the caller. A group decline affects that recipient only. As with other voice rooms, media links are peer to peer.

Companion registers each device token to one account with `POST /api/v1/me/push`.
Registering the same token again moves it to the current account.
Both `DELETE /api/v1/me/push` and cleanup after a permanent delivery failure
match the account and token in a single delete. A delayed request from the
previous account is a successful no-op, with the same response as a missing token.

For encrypted Web Push and UnifiedPush registrations, see [push configuration](docs/deploy.md#push-notifications).

For optional Firebase alerts, mount the Firebase service account file read-only on the website and set `FCM_CREDENTIALS_FILE` to its path. Keep that file out of app builds. The Community workflows read public Firebase client settings from repository variables `FCM_PROJECT_ID`, `FCM_SENDER_ID`, `FCM_ANDROID_APP_ID`, `FCM_ANDROID_API_KEY`, `FCM_IOS_APP_ID` and `FCM_IOS_API_KEY`. For iOS configure APNs in Firebase and sign with push entitlements. Unsigned CI bundles cannot receive alerts as built. Test with two consenting accounts and a signed build. Opt in on one phone, close the app, call it, tap the notification and check that joining requires Answer. Repeat with Do Not Disturb or a muted group and verify no alert arrives.

Incoming call alerts have an eight-second queue and send deadline, with no offline provider storage requested. Reconnecting clients can recover the newest eligible invitation within 30 seconds even without Firebase. Do Not Disturb, group mute and current membership checks apply to both paths.

GET `/api/v1/me/voice/history` filters the latest 50 records for current conversation access. DELETE clears all records owned by the authenticated account. Migration `0031_private_call_history` stores account and target IDs, group flag, start time, outcome and seconds connected with others on normal room closure. No media or join codes are stored. Entries expire after 720 hours with startup and hourly cleanup. Interrupted rooms may leave no record.


### OpenVerse video

The authenticated Community bridge accepts captioned post and reply uploads as video/mp4 with a known length up to 16 MiB. Send the JSON command in X-OpenVerse-Post as padded URL-safe Base64. Keep that header out of logs. The bridge checks the destination, supplies the signed-in identity and streams the body to OpenVerse for validation. See openapi/openapi.yaml.

The same endpoint accepts image/gif, image/jpeg and image/png with the same metadata header. OpenVerse enforces an 8 MiB image limit and re-encodes images before publication.

OpenVerse hearts are shared between the app and website. The app picker and OpenVerse website share up to 20 additional distinct emoji per post or reply. The heart still uses the console Yeah count. Deploy OpenVerse first with OPENVERSE_DATABASE_URL and COMMUNITY_VERSE_KEY. Startup creates openverse_reactions. Configure COMMUNITY_VERSE_URL and the matching key on the website for account erasure before upgrading clients. Eligible readers can add or remove a heart independently of posting permission. Read-only feeds in the app only offer a discussion link when replies already exist.

Game presence counts are independent of room discovery. Set COMMUNITY_RESTRICTED_COUNTS=1 to show eligible Community members anonymous occupancy and capacity for restricted rooms. The default is off. The internal request uses the existing pilot-counts scope. No private roster, friend markers, codes or join links are returned. Counts can reveal activity in a quiet game. Disable the flag and the single-account pilot flag to hide these rooms entirely. For Community staff (`admin`, `developer`, `moderator`, excluding linked plugin grants), `POST /api/v1/me/community/lobbies` also inspects live `switch-nex` rooms (`staff-inspect`) and active console/emulator game sessions from the account core (`active_players`).

Community presence accepts an optional roster request and a persistent game audience (`community`, `friends` or `nobody`; defaulting to `community` since migration 0038). Migration 0030 adds the audience and public badge group to the existing lease, and `/account#privacy` (`POST /account/presence`) lets users restrict or opt out of game rich presence on the web. The pilot checks eligibility and blocks for recently refreshed non-invisible desktop sessions and active console/emulator sessions. Only a public role from chat is displayed. The badge grants no permissions. Idle, Away and DND keep active console game rich presence visible when allowed by audience, while Invisible hides the session and game. Historical friend activity remains separate.

### Native live updates

Install an account build supporting Social/DeclineFriend before upgrading the website. Decline and cancel only affect pending requests. Handle lookup accepts a single leading @.

The website polls account events every four seconds. A `friends` hint tells both participants’ connected apps to fetch friends and incoming and outgoing requests again. It contains no identity or relationship data. This works without phone push credentials.

Forward WebSocket upgrades and bearer headers for GET /api/v1/me/live. The single-process pilot allows four sockets per token. On ready, clients fetch their current authorized views. DM writes through the shared website chat client notify both participants. Successful Community and OpenVerse bridge requests establish one current interest of each kind per token. Writes through those routes send refresh hints (`channel` and `verse`) to other interested sessions. No message bodies or room names travel on this socket. Typing frames contain the sending friend's account ID and expire on the client. POST /api/v1/me/chat/{peer}/typing accepts no draft text.

Migration `0039_verse_channel_unreads` tracks per-account OpenVerse post cursors and events (`community_verse_events`, `community_verse_reads`) so `POST /api/v1/me/community` exposes block-filtered `unread_count` values across both chat-backed channels (`openpak-community468`) and OpenVerse-backed channels (`english`, `switch`, etc.) as well as `game_unreads` for subscribed game channels. Opening page 1 of a channel/game feed (`fresh`, `popular`, or `thread`) or calling `read` / `read_all` advances the reader's cursor and clears unread counts.

Token and core session checks run before delivery and every 30 seconds. Private channel access and direct-message eligibility are checked again. Queues are bounded. The socket is advisory, with cursor catch-up, periodic reconciliation and reconnect after restart. Direct server writes and other gateway replicas require polling until shared event distribution is available. The optional 32-hex-character DM nonce scopes retry deduplication to the sender and recipient using the chat store. Retry the same body with the same nonce.

### Direct message changes

Deploy the chat service with revision support before upgrading the gateway. Native clients request GET /api/v1/me/chat/{peer}?sync=1&after={revision} and POST /api/v1/me/chat/{peer}/messages/{id} with action and value. Edits and reactions require permission to message the peer. The chat store verifies authorship and permits removal of your own text after a block. The account chat page exposes the same controls with guarded forms. Website users refresh to see remote changes.

The conversation list includes incoming unread counts. POST /api/v1/me/chat/{peer}/read accepts a through ID. Only the authenticated recipient can clear their unread messages. This produces no sender notification.

A direct message send accepts reply_to for a same-conversation text. Both friends can use pin and unpin. Reply links and the pin list on the website use the current 200-message page. Refresh after a remote edit or deletion. The API also returns reply_to and pinned for the native thread view.

### Private groups

Deploy chat with group support first. The web inbox at /account/chat/groups and the authenticated POST /api/v1/me/chat-groups use the existing chat authority. The caller identity comes from the session or bearer token. Membership and messaging policy are checked by chat. The gateway strips internal notification recipients and sends a content-free groups refresh hint. The app also refreshes the open conversation periodically.

Owners manage group titles, invitations, membership and ownership in the conversation. The gateway forwards a target account for membership changes. Deploy the chat service with distinct close, decline and leave commands before this gateway. Older clients must update or use the website to decline invitations and close groups. A removal deletes the member’s messages and a transfer keeps the previous owner in the group.

Group conversation actions require chat support for linked replies, pins, emoji reactions, author edits and deletion. Search terms are posted in form bodies. Pinned and filtered pages omit the mark-as-read control. Each web reply has its own nonce. Refresh to see changes by other members.

### Private message attachments

DM and group sends accept an optional filename and base64 attachment (one PNG, JPEG, UTF-8 TXT or LOG up to 1 MiB). Images are re-encoded. A blank caption defaults to the filename. History exposes the filename only. Use the authenticated group command `download` with room and message or `download_dm` with peer account in target and message. Only these responses include bytes. Each download rechecks interaction permissions and message scope, including the group join boundary. Caption edits retain the file. Deleting a message clears its attachment.

### Private reactions

Deploy the chat version supporting `react_add` and `react_remove` first. The gateway applies the same messaging permission checks as edits. DM responses include optional `sender_reactions` and `recipient_reactions` arrays alongside their singular compatibility fields. Web forms accept one fully qualified Unicode Emoji 17.0 sequence per request. Group messages continue using `react` and `unreact`. The chat service enforces the limit of 20 distinct emoji per private message. No new configuration is required.

### Community author deletion

Deploy OpenVerse with native author deletion first. The authenticated Community verse endpoint accepts action `delete` with a post ID and one game or channel. It verifies write access, checks the current account binding, forwards only the authenticated identity and requires the same post ID in the acknowledgement. Other clients receive a verse refresh signal. No migration or new secrets are needed.

## Private OpenVerse reports

The native OpenVerse bridge accepts the report action with a post ID, a web report reason and an optional note in body. It checks visibility and account eligibility, including blocks, and returns the matching reported ID. Reports stay in the OpenVerse moderation queue.

### Open Community enrollment

Set COMMUNITY_OPEN_ENROLLMENT=1 with the isolated Community backend configured to enroll every eligible adult, unsupervised signed-in account automatically (both on account events such as creation, handle assignment, profile updates, and restoration, and on initial channel access) and to signal open enrollment (`X-Community-Enroll: member`) on authenticated requests to chat and OpenVerse's `/internal/community/verse` bridge. Active adult and supervision checks still run. The offline-capable member roster is cached briefly (`30s` by default in production) and preserves bidirectional blocks and staff badges. This mode disables private lobby counts even if a single pilot ID remains configured. Leave the switch off for an invitation-only installation. The web feed displays the newest 20 archived Pakka announcements from COMMUNITY_NEWS_DIR.

### Title catalogue and feature checklists

Titles in `requests` (`kind='title'`) support the `no-multiplayer` status alongside `live`, `beta`, `alpha`, `in-development`, `planned`, `requestable`, and `not-feasible`. `no-multiplayer` titles are non-votable library entries (`Votable() == false`, refused with `409 Conflict` by `POST /api/v1/requests/{id}/vote`, and excluded from `/titles` request dialogs and `?sort=votes` scoreboards) so single-player games and media apps can resolve covers and live presence without appearing on the voting list. `GET /titles/icon/{id}` falls back to a canonical primary Switch `title_id` when upstream artwork lacks an alternate/patched ID stored in `title_ids`. Migration `0034_title_features` adds per-title tracked feature checklists (`title_features`), editable via `PATCH /api/v1/admin/titles/{id}` and `POST /admin/titles/features`, and exposed on `/titles`, `/api/v1/titles`, and `/api/v1/requests?kind=title`.

Permanent copy rules for the catalogue: `title_features` rows must be atomic (one player-facing feature per row, never bundled), must never include hardware or emulator verification rows (use `title_playability` instead), and player-facing `/titles` surfaces must stay free of internal protocol/service names and raw hex title IDs.

### Private welcome in Updates

Fluxer enrollment sets a pending welcome only on a new identity. A missing
flag on an existing entry means complete. Preserve the enrollment state
across upgrades and restores. The authenticated POST endpoint
`/users/@me/openpak/welcome` accepts only `{"action":"read"}` or
`{"action":"dismiss"}` and returns `{"welcome":true}` while pending.
It checks the current session and access policy and accepts no target ID.
Dismissal is idempotent and a failed write leaves the welcome pending.
No greeting is posted to public channels or sent as a DM. Run
`node --test access.test.mjs` in `scripts/fluxer-native` to check this.

### Support sender and creator

Customer-facing support responses use Pakka's identity. Ticket messages retain the existing staff flag and audit actor. JSON messages add sender=Pakka only for outward staff replies. The authorised staff detail route can include ticket.creator with handle and avatar_url for an active linked account. No lookup by email or display name is attempted. Unlinked Discord tickets, missing accounts and lookup errors fall back to a generic label in Community.

## Optional Community plugin approval

For a single trusted Sharkord test instance, enable the connection with a dedicated random `COMMUNITY_SHARKORD_KEY` of at least 32 bytes shared only with that server. Both routes are absent by default. Keep the server endpoint private, use TLS between hosts and keep the key and request bodies out of logs. Do not share a key across instances. Keep a single website process for this preview.

The plugin server uses POST `/internal/community/sharkord` with its service credential and the authenticated Sharkord caller. A start request returns a private device secret and a five-minute approval code. The player signs in at `/account/community/connect`, enters the code and approves the connection. The form requires the website session and its CSRF token. A device grant authorizes only the linked caller, subject to Community eligibility, for up to eight hours. Supported operations include player cards, friend handles, lobby discovery and membership, and game-specific OpenVerse interactions. Direct messages, staff views and general app access are excluded.

The plugin can disconnect its link. The player can revoke all links on the approval page. The website validates the original account session on protected requests. Restarting this process discards approvals. Do not enable this preview for public accounts without reviewing the plugin host and lifecycle. Test locally using `go test -race ./internal/api ./internal/pages`.

### Community sign-in

The website sign-in form accepts an email address or permanent handle, with
optional leading `@`, when paired with a handle-aware account service. Use email
for password recovery and account restoration. The same two-step check applies
to both identifiers. [OpenID Connect for Fluxer](docs/sso.md#openid-connect-for-fluxer)
describes the optional single-client provider, setup and session limitations.

### Fluxer friendship experiment

The in-process FriendBridge prototype is disabled. There is no public relationship write endpoint or running Fluxer connector. Its test fixture requires a separate disclosure during sign-in, binds only redeemed OpenPak subjects and forgets the bindings on restart. Never pass client-supplied subjects to the bridge. A server adapter must resolve authenticated Fluxer identities, check local restrictions and blocks, and reconcile both devices from fresh account snapshots.

For a compatible self-hosted Fluxer server, set `FLUXER_OIDC_AVATAR=1` to offer a picture import at approval. Leave it unset for stock Fluxer. Uncheck the picture option to skip the import. OpenPak sends the 256 px PNG in the single-use UserInfo response as `openpak_avatar_png` only when approved. A missing or oversized image is omitted. The server must check the configured issuer and matching verified subject, and preserve existing profile pictures.

### Support and Pakka review

Community links to `/help`. Signed-out players return there or to the
requested `/help/{id}` after sign-in, including a second factor. Only positive
canonical decimal ticket numbers are carried. Query text and attachments
stay out of the return address. Each request still checks ticket ownership.

The authenticated app route `POST /api/v1/me/tickets/suggest` and CSRF-checked
`POST /help/suggest` ask for a draft suggestion without saving a ticket.
Only the text fields go to Pakka. Players can keep editing and send normally.
The ticket queue groups named game updates by title and category in the
current results. PostgreSQL reports automatic answers from 7–37 days ago,
same-thread reopens and subsequent same-category contacts within seven days.
The latter is a proxy for repeat contact and may include unrelated requests.

The Pakka admin page shows capacity stream freshness, moderation decisions
and delivery outcomes. Open a draft for its destination receipts. The event
reward form can preview a UTC time window, artwork and recipient eligibility
without publishing or granting anything.

Update groups use catalog names and consoles, preferring the longest match
and omitting ambiguous console matches. For a public staff reply, mark the
repeat-check box only when requesting a check already attempted. The queue
counts those marked requests over 30 days. Internal notes are excluded.

### Support review and model usage

Administrators can inspect per-feature model calls, average latency, failures, budget refusals, escalations and token counts on /admin/pakka. Totals reset on service restart. Reported tokens cover only calls with usage metadata and overlap estimates. The private drafting form requires an administrator session, CSRF token and explicit confirmation. Its response is escaped, marked no-store and never submitted for publication. Review drafts through the existing approval workflow.

In the shared website and Community support queue, mark a public staff reply when it corrects an automated answer. The queue counts these audit events over 30 days alongside repeat checks. These are staff reports and may include multiple replies per ticket. Reopens and moderation reversals remain separate indicators.

### Community staff notices

The Staff → Logs endpoint reads Pakka activity with the server-side ticket bridge credential. Logs, alerts and case summaries use the service, error and moderation filters. Moderation or verified admin scope and current management and history permissions on private logs and the source channel are required. The developer shortcut grants no access to these notices. If Pakka is unavailable the rest of the timeline remains usable.

### Tickets waiting for a player

Once per minute and on startup the shared website and app service closes up to 50 waiting tickets whose latest public message was a staff reply at least 48 hours ago. Internal notes and assignment changes do not reset the clock. Open tickets, Discord-origin tickets and takedown notices are excluded. The transaction locks each ticket, checks the latest visible message again and stores a single signed Pakka reply with the closure. A player reply reopens the same thread. Normal app push notifications apply. No Discord event is emitted.

### Staff reply identities and drafts

Authorized ticket staff use `personal_reply` to send with a verified public handle. The existing `reply` action sends as Pakka. Private notes never carry a public identity. Channel sends accept `as_pakka` only from current admins, developers or moderators who can write there. The channel `draft_reply` action reads the selected post and up to eight earlier visible messages using the caller's live permissions. Only sanitized text goes to the model. The response is private and sending requires a separate action.

### SD Tool downloads

The OpenPak section of `/downloads` links to the latest stable SD Tool release. The card links to the player setup guide. The light and dark screenshots at `/static/clients/sd-light.png` and `/static/clients/sd-dark.png` show the version 1.0 desktop interface.

### Community lobby totals

Pakka reads `GET /internal/community/lobby-board` with website internal
authorization. Keep the route private. It polls named games configured in
`COMMUNITY_LOBBY_URLS` using `NX_INTERNAL_KEY`, with ten concurrent
requests and an eleven-second overall deadline. The response includes
`Total`, `Responding` and `Games` with title, occupied public room count,
players and capacity only. Unmapped or invalid responses reduce coverage.
A zero response count means availability is unknown.

### Community channel views

The OpenPak web and desktop clients can read the public catalogue, player
counts and schedule with credential-free GET requests to `/api/v1/titles`,
`/api/v1/status` and `/static/announce/community/calendar.json`. These paths
vary by Origin and accept `https://community.openpak.org` and
`fluxer-app://app` without query strings. Account routes are unchanged.

**Subscribe to all games** offers a copyable public calendar URL with
optional 15-minute alarms. The link always covers all games. The client
doesn't read or write the player's calendar. Users paste the link into
their calendar app, which controls refresh and alarm delivery.

Event details derive OpenKart links from the matching game and numeric
cup ID. Wii U uses `/tournaments/{id}` and Switch uses `/mk8d/tournaments/{id}`.
Only a 12-digit code on the first tournament line can be copied. Splatoon 3
rotations link to OpenSplat when the slot ID matches the start time.
No destination is read from free text. Stale and ended entries omit these
actions.

Public calendar subscriptions use `GET /calendar.ics` or
`GET /calendar.ics?reminder=15` for display alarms on events starting
more than 15 minutes from now. Add `game=Splatoon+3` to either URL to
match the exact URL-encoded game label, including any console suffix.
A complete snapshot without matches returns an empty calendar.
The website reads Pakka’s complete snapshot
at `web/static/announce/community/calendar.json`. It exports event IDs,
games, titles and UTC times only. Missing, incomplete or stale snapshots
return 503 so subscribers can retry without losing their current schedule.

### Switch app catalogue

With `STORE_ADMIN_URL` and `STORE_ADMIN_KEY` (fallback `NX_INTERNAL_KEY`),
`GET /eshop` lists published Switch apps in descending revision order.
Search by name with `q` and paginate with `page` (24 results per page).
Pakka links to `/eshop?app=<slug>` using the first 24 lowercase hex digits
of SHA-256 of the trimmed, lowercased title ID. A missing app returns 404.

The server reads only `GET /internal/store/titles`, refuses redirects and
caches the public projection for one minute or errors for five seconds.
A store failure returns 503. The page exposes no install action, binary,
source URL or administrative credentials. Test with
`GOWORK=off go test ./internal/pages -run TestSwitchCatalog`.

### Community rotation squad prototype

Run `node --test scripts/fluxer-native/rotation-squads.test.mjs` with Node 22.
The module implements voluntary, public Splatoon 3 squads for the Regular Battle
and Anarchy (Open) slots in Pakka's calendar. The patched Fluxer API serves
`POST /users/@me/openpak/squads` for current, signed-in users only.
Resolve `ssoService` and `userRepository` from the Fluxer request context on each call. The shared room queue must never retain the first request’s services.
Pass the public calendar slot ID and action (list, create, join or leave).
Create takes mode (regular or open) and capacity. Join and leave take the
room UUID. Never send an account ID. The private website bridge resolves
issuer subjects at `/squad-pair` on its Unix socket. It returns only allow
or deny. Deploy that bridge first. The private `/squad-calendar`
operation reads only Pakka's calendar.json from the website's public calendar
directory. Fluxer needs no outbound network access for this feed. A lookup failure hides results.
Run `node --test scripts/fluxer-native/*.test.mjs` and
`GOWORK=off go test -race ./internal/sso` before deployment.
Each player may hold one place per rotation. The host chooses 2–4 places.
Leaving as host closes the room. Listings show host, mode and occupancy.
Only members see the roster. No chat, console codes or automatic game joins.

The adapter must provide the authenticated Fluxer ID as a string, a trusted
calendar snapshot, current membership eligibility and a bidirectional block
check. Return booleans for decisions and throw on lookup failures. The
schedule must be complete and less than 15 minutes old. Leaving an existing
room does not require the schedule. The module serializes decisions per
rotation within one process, limits rooms to 32 per slot and bounds pending
operations at 64. Room state is volatile and swept on access. Do not mount
across replicas without shared transactional membership and expiry.

### Community DM alerts

The HOME background service follows one verified game player automatically.
There is no browser setup or time limit. Close the game before opening
Chat while suspended-game freezes are under investigation. Read
[HOME alerts](docs/sso.md#home-chat-alerts) for the private socket,
preview negotiation and player-change checks.

Preview-capable HOME polls also cover the eight shared Chat channels.
Run `node scripts/check-chat-rooms.mjs` to check the channel allowlist
against Chat. An unread friend DM takes priority over a channel preview.
Silent sends are excluded on Switch and Companion. Only HOME can deliver
a direct mention in an individually muted conversation.

Switch polling and Companion push share the unread friend DM check in
`scripts/fluxer-native/switch-alerts.js`. After checking Community blocks,
read state and mutes, verify both guild memberships, sender eligibility and
distinct linked subjects. Reuse the private website socket’s `/squad-pair`
decision to check both OpenPak accounts and both block directions. Deploy
the pair bridge before enabling alerts. A missing link, denial or lookup
error suppresses that alert. Switch polling advances past skipped messages
so unblocking does not replay them. This check does not change chat history.

Recheck the recipient’s read position after the final session check. A
receipt at or beyond the candidate message suppresses delivery, as does a
failed final lookup. Continue checking other conversations in the burst.
Receipts after dispatch cannot recall an alert.

For both destinations, check the recipient's Community status with
`userRepository.findSettings` before requesting a pair decision. Active
Do Not Disturb and lookup errors suppress notification delivery. A missing
settings row uses the default online status. While a scheduled reset is
stored, respect its fallback status and suppress delayed messages sent
during Do Not Disturb. Once the client replaces the schedule, only the
current status is available. The Switch cursor advances silently even
when the status check fails. Run `node --test scripts/fluxer-native/*.test.mjs`
to check both paths, including status expiry and recovery.

### Community session dashboard

The official Lobbies channel requests POST /users/@me/openpak/lobbies every
15 seconds. The Fluxer API authenticates the session and guild membership
and derives the actor for the private /lobbies socket request. Deploy the
website first. The website caches game snapshots for ten seconds and counts
distinct accounts in the active console feed. Unavailable counts stay null.
The public Pakka summary is independent.

COMMUNITY_RESTRICTED_COUNTS controls private counts. The website matches
request-scoped friend proofs only on supporting servers and checks current
friendship, game visibility and eligibility. Fluxer filters blocks in both
directions before returning handles. The client never receives account IDs,
room proofs, codes, passwords, inspection metadata or stranger rosters.

### Lightweight Community chat

The Community proxy serves the experimental /chat-lite/ after the same
host and access checks as /install. The embedded HTML, CSS and JavaScript
use the same-origin v1 handoff API with a short-lived code. Session state
stays in memory. On the Switch HOME origin only, Chat asks the system
for the selected player's Lhub ID token and posts it to the same-origin
Switch login route. The initial HTML displays a plain opening message
without a blocking stylesheet. When the Switch adapter inlines the stylesheet
as `<style id="chat-css">` on `/`, HOME skips the separate `chat.css` fetch;
otherwise on `/chat-lite/` the CSS request follows load,
visibility and a frame callback. Its presence in access logs confirms
JavaScript reached that callback, but cannot prove display on hardware.
Wait for CSS to load and another second before the native call. Retry
replaces a stalled stylesheet. Ignore stale loads after exit or retry. If the
page cannot reach this point in seven seconds, cancel startup and offer
retry. Close Chat invalidates pending work before requesting applet exit.
On automatic launch, allow the Lhub prefetch window (3000 seconds in the
firmware age calculation). Only a manual retry forces renewal. The server
still requires an unexpired, signed HOME proof with a lifetime of at most
900 seconds and a current account link. Chat stores no profile proof.
The native request has an eight-second timeout and a nine-second JS guard.
A missing bridge or rejected profile offers a retry. The JS guard can
recover a stalled promise only if the browser event loop remains responsive.
Opening Chat during a suspended game has frozen HOME on hardware.
For diagnosis, sign out with other software closed. **Pause automatic sign-in**
sets only a ten-minute expiry timestamp in browser local storage under
`op.chat.pauseUntil`. Reopen with software still closed and verify the startup
check first. A paused launch follows the normal visibility, frame, CSS and
delay path but skips the profile call and all authenticated requests. The
setting may be shared by profiles using the same browser storage. Resume
removes it. Missing, blocked or expired storage allows normal automatic
sign-in. Browser handoff code loads separately on non-HOME clients only.
Switch login verifies the active link, membership, account and second
factor policy before creating a bearer session. For an eligible first-time
user, run the same RPC session-start lifecycle as Companion before issuing
the token. This initializes messaging for HTTP-only clients. Never set the
started flag directly. Reject a missing, mismatched or still-uninitialized
user. Existing sessions require a fresh sign-in to take this path.
Both paths verify the returned user ID against /users/@me. A mismatch
triggers a logout request before the client discards the session. HOME
also attempts logout on pagehide using fetch keepalive when supported.
This is best effort. Explicit sign-out clears the local chat immediately
and reports whether the server confirmed logout. Users can read the latest 25 messages and send text in
existing one-to-one conversations and the eight OpenPak chat channels.
The list filter is for navigation only. The API must enforce permissions.
The client polls the selected conversation every ten seconds and never
downloads attachments. For one-to-one messages it posts an empty JSON object
to /channels/{channel}/messages/{message}/ack when the latest message is
visible at the bottom. Follow incoming messages only within two CSS pixels
of the bottom, using the same threshold for read receipts. Otherwise preserve
the first visible message and its offset, or return to the oldest available
row if it leaves the 25-message window. Keep message IDs as decimal strings. The browser
retains a failed draft and nonce in memory for an unchanged retry in the
same conversation. Automatic history refresh resumes without resending.
Refreshing history leaves the emoji picker open while composing. Sending,
switching conversations or losing access closes it.
Server deduplication is time limited. Check delivery before retrying.
Run `node scripts/chat-lite-test.cjs` with playwright-core on NODE_PATH
and /usr/bin/chromium to exercise these paths with synthetic responses.
Run go test ./cmd/website -run TestCommunityPreview
to check the asset routes and cache policy.

## Community support links

The OpenPak build sends feedback to [OpenPak Help](https://openpak.org/help)
and uses contact@openpak.org for support. The desktop Help menu links to
[OpenPak Community Desktop](https://github.com/openpak/community-desktop).
After updating the upstream source, run the channel overlay's
`check-community.cjs` against the prepared tree to check these destinations.
