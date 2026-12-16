# Website

OpenPak's Website.

| | |
| --- | --- |
| Network | Switch, Wii U, 3DS, Wii, DS |
| Role | Public site, account portal and the `/api/v1` mobile API at openpak.org |
| Depends on | [`account`](https://github.com/openpak/account), PostgreSQL |
| Image | `ghcr.io/openpak/website` |
| Licence | AGPL-3.0-only |

## What it serves

| Endpoint | What |
| --- | --- |
| Site and account pages | Registration, sign-in, recovery, profile with friend code and console links, friends, invitations, moderation |
| `/api/v1` | Versioned mobile API, contract in [`openapi/openapi.yaml`](openapi/openapi.yaml) |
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
Use the same publication key and increment the revision for corrections.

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

POST /api/v1/me/community/presence refreshes an eligible player's 90-second presence lease. Omitting mode preserves the chosen setting. Invisible continues hiding game activity from friend views when the lease expires. Migration 0029 stores only the latest mode, idle flag and expiry per account. Erasure deletes this row.

POST /api/v1/me/community/lobbies reads configured Switch NEX feeds in parallel. Set COMMUNITY_LOBBY_URLS to a JSON object mapping game slugs (one entry per game) to trusted internal base URLs. The service uses NX_INTERNAL_KEY, rejects redirects, distinguishes unavailable feeds and returns anonymous slots except for self and visible friends.

Eligible clients can read a handle and avatar through GET /api/v1/me/community/players/{peer}. The OpenVerse profile action first verifies the selected game's post with the internal bridge and returns this same player projection. Blocked requests receive no card. Only accepted friends get message access or eligible recent games.

The cards-v2 OpenVerse projection is required for native feeds. Deploy the bridge first. The website removes internal bindings, replaces author labels with account handles and counts unresolved posts without returning them. Console authors use active Wii U links.

The web channel list omits the legacy welcome room. Existing room links and history remain available.

COMMUNITY_VERSE_ROOMS maps supported public channel slugs to decimal OpenVerse olive community IDs as JSON strings. Seed the general rooms first. Verify destinations before enabling them. Clients send either a channel slug or a catalogue game ID. The server checks channel visibility and write access on each request. Earlier chat stays readable and legacy sends are refused. Welcome, rules and updates remain read-only.

COMMUNITY_PILOT_COUNTS=1 requests anonymous private occupancy only for a single eligible account matching the complete COMMUNITY_ACCOUNT_IDS value. Omit the flag for public deployments. Expanding enrollment disables this view. Open membership requires a separate opt-in for anonymous counts.

POST /api/v1/me/community/staff/logs reads current pilot scopes from chat. Returns up to 200 timestamped activity summaries. The service scope includes manual operations from the latest 500 admin actions and the latest 100 service error groups since startup, grouped by service and minute. Raw logs remain in the admin viewer. The moderation scope includes only authorized channel actions. Account events require both site and Community administrator access and use the latest avatar metadata for up to 20 accounts. No new history of previous avatars is stored.

Community notifications support independent channel, category and app mutes. GET /api/v1/me/voice/rooms shows occupied public voice rooms to enrolled Community users. POST to the same route with listed=true to create a public room. Listing, lookup and socket access require enrollment. Default code rooms and game-specific invitations remain unlisted. Use the existing WebRTC client and signaling route for all three kinds.

POST `/api/v1/me/voice/call` with either `peer` or `group` to look up an active conversation call. Include `start: true` to create one when missing. A conversation ID never grants access. The API checks mutual messaging permission or joined group membership on lookup and socket connection and rechecks during the call every ten seconds. These calls stay out of public listings and expire on last departure. An eligible connected recipient can receive a `call:<room-id>` live event on first join, subject to group mute, Do Not Disturb and a 30-second per-caller cooldown. Fetch the room again before accepting. A pending invitation has `ringing: true`. Answer using `answer=1` on the signaling socket or POST to `/api/v1/me/voice/rooms/{code}/decline`. The first accepted response consumes the invitation. A `call-stop:<room-id>` hint clears banners on the recipient's other connected clients. A DM decline ends the unanswered room and sends a `declined` frame to the caller. A group decline affects that recipient only. As with other voice rooms, media links are peer to peer.

For optional mobile alerts, mount the Firebase service account file read-only on the website and set `FCM_CREDENTIALS_FILE` to its path. Keep that file out of app builds. The Community workflows read public Firebase client settings from repository variables `FCM_PROJECT_ID`, `FCM_SENDER_ID`, `FCM_ANDROID_APP_ID`, `FCM_ANDROID_API_KEY`, `FCM_IOS_APP_ID` and `FCM_IOS_API_KEY`. For iOS configure APNs in Firebase and sign with push entitlements. Unsigned CI bundles cannot receive alerts as built. Test with two consenting accounts and a signed build. Opt in on one phone, close the app, call it, tap the notification and check that joining requires Answer. Repeat with Do Not Disturb or a muted group and verify no alert arrives.

Incoming call alerts have an eight-second queue and send deadline, with no offline provider storage requested. Reconnecting clients can recover the newest eligible invitation within 30 seconds even without Firebase. Do Not Disturb, group mute and current membership checks apply to both paths.

GET `/api/v1/me/voice/history` filters the latest 50 records for current conversation access. DELETE clears all records owned by the authenticated account. Migration `0031_private_call_history` stores account and target IDs, group flag, start time, outcome and seconds connected with others on normal room closure. No media or join codes are stored. Entries expire after 720 hours with startup and hourly cleanup. Interrupted rooms may leave no record.


### OpenVerse video

The authenticated Community bridge accepts captioned post and reply uploads as video/mp4 with a known length up to 16 MiB. Send the JSON command in X-OpenVerse-Post as padded URL-safe Base64. Keep that header out of logs. The bridge checks the destination, supplies the signed-in identity and streams the body to OpenVerse for validation. See openapi/openapi.yaml.

The same endpoint accepts image/gif, image/jpeg and image/png with the same metadata header. OpenVerse enforces an 8 MiB image limit and re-encodes images before publication.

OpenVerse hearts are shared between the app and website. The app picker and OpenVerse website share up to 20 additional distinct emoji per post or reply. The heart still uses the console Yeah count. Deploy OpenVerse first with OPENVERSE_DATABASE_URL and COMMUNITY_VERSE_KEY. Startup creates openverse_reactions. Configure COMMUNITY_VERSE_URL and the matching key on the website for account erasure before upgrading clients. Eligible readers can add or remove a heart independently of posting permission. Read-only feeds in the app only offer a discussion link when replies already exist.

Game presence counts are independent of room discovery. Set COMMUNITY_RESTRICTED_COUNTS=1 to show eligible Community members anonymous occupancy and capacity for restricted rooms. The default is off. The internal request uses the existing pilot-counts scope. No private roster, friend markers, codes or join links are returned. Counts can reveal activity in a quiet game. Disable the flag and the single-account pilot flag to hide these rooms entirely.

Community presence accepts an optional roster request and a persistent game audience (friends, community or nobody). Migration 0030 adds the audience and public badge group to the existing lease. The pilot checks eligibility and blocks for up to 100 recently refreshed non-invisible desktop sessions. Only a public role from chat is displayed. The badge grants no permissions. Idle, Away and DND suppress live titles and friend lobby identification. Historical friend activity remains separate.

### Native live updates

Forward WebSocket upgrades and bearer headers for GET /api/v1/me/live. The single-process pilot allows four sockets per token. On ready, clients fetch their current authorized views. DM writes through the shared website chat client notify both participants. Successful Community and OpenVerse bridge requests establish one current interest of each kind per token. Writes through those routes send refresh hints to other interested sessions. No message bodies or room names travel on this socket. Typing frames contain the sending friend's account ID and expire on the client. POST /api/v1/me/chat/{peer}/typing accepts no draft text.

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

Set COMMUNITY_OPEN_ENROLLMENT=1 with the isolated Community backend configured to allow eligible signed-in accounts without a manual list. Active adult and supervision checks still run. The trusted chat backend creates an ordinary membership on the first successful channel list. This mode disables private lobby counts even if a single pilot ID remains configured. Leave the switch off for an invitation-only installation. The web feed displays the newest 20 archived Pakka announcements from COMMUNITY_NEWS_DIR.

### Private welcome in Updates

The first channel list that creates a new membership enables a private Pakka welcome with setup guides, rules and help. Existing memberships remain unchanged. Choosing **Got it** saves dismissal on the account across web and native clients. Visiting a guide leaves the card available. No greeting is posted to public channels or sent as a DM.

### Support sender and creator

Customer-facing support responses use Pakka's identity. Ticket messages retain the existing staff flag and audit actor. JSON messages add sender=Pakka only for outward staff replies. The authorised staff detail route can include ticket.creator with handle and avatar_url for an active linked account. No lookup by email or display name is attempted. Unlinked Discord tickets, missing accounts and lookup errors fall back to a generic label in Community.

## Optional Community plugin approval

For a single trusted Sharkord test instance, enable the connection with a dedicated random `COMMUNITY_SHARKORD_KEY` of at least 32 bytes shared only with that server. Both routes are absent by default. Keep the server endpoint private, use TLS between hosts and keep the key and request bodies out of logs. Do not share a key across instances. Keep a single website process for this preview.

The plugin server uses POST `/internal/community/sharkord` with its service credential and the authenticated Sharkord caller. A start request returns a private device secret and a five-minute approval code. The player signs in at `/account/community/connect`, enters the code and approves the connection. The form requires the website session and its CSRF token. A device grant authorizes only the linked caller, subject to Community eligibility, for up to eight hours. Supported operations include a read-only calendar filtered by channel history permissions, player cards, friend handles, lobby discovery, and game-specific OpenVerse interactions. Direct messages, staff views and general app access are excluded.

The plugin can disconnect its link. The player can revoke all links on the approval page. The website validates the original account session on protected requests. Restarting this process discards approvals. Do not enable this preview for public accounts without reviewing the plugin host and lifecycle. Test locally using `go test -race ./internal/api ./internal/pages`.

### Community sign-in

The website sign-in form accepts an email address or permanent handle, with
optional leading `@`, when paired with a handle-aware account service. Use email
for password recovery and account restoration. The same two-step check applies
to both identifiers. [OpenID Connect for Fluxer](docs/sso.md#openid-connect-for-fluxer)
describes the optional single-client provider, setup and session limitations.

For a compatible self-hosted Fluxer server, set `FLUXER_OIDC_AVATAR=1` to offer a picture import at approval. Leave it unset for stock Fluxer. Uncheck the picture option to skip the import. OpenPak sends the 256 px PNG in the single-use UserInfo response as `openpak_avatar_png` only when approved. A missing or oversized image is omitted. The server must check the configured issuer and matching verified subject, and preserve existing profile pictures.

The [Fluxer membership audit](docs/sso.md#native-membership-audit) checks eligibility and relationship counts without changing accounts. The [experimental native directory](docs/sso.md#experimental-native-directory) is disabled by default and intended for isolated testing.

### Fluxer lobby dashboard

Pakka can read `GET /internal/community/lobby-board` over the private
website connection using the existing website internal key. Keep this
route off the public proxy. It uses the same server directory as Community
(`COMMUNITY_LOBBY_URLS` and `NX_INTERNAL_KEY`). The result contains
`Total` and `Responding` game server counts plus `Games` entries with
`Title`, `Rooms`, `Players` and `Capacity` summed over occupied public
rooms only. The endpoint never requests restricted counts. No room
identifiers, account identifiers or join codes are returned. Treat zero
responders as unavailable, even when the games array is empty.

### Sharkord pilot sign-in

Leave SHARKORD_OIDC_SECRET unset to keep this issuer off. For the hosted pilot
set it and SHARKORD_OIDC_SUBJECT_KEY to distinct random secrets of at least
32 bytes. Keep the subject key stable. Point SHARKORD_OIDC_KEY_FILE at an RSA
PKCS8 private key of at least 2048 bits. Sharkord uses client ID sharkord,
issuer https://openpak.org/sharkord and the fixed callback
https://community.openpak.org/oidc/callback. Use HTTPS, enable OIDC, disable
local login and keep the setup credential private. With registration open,
eligible accounts are created on first successful sign-in. Use a fresh
database. No Fluxer account data is imported.

The authorization code flow checks the OpenPak session and Community policy
at approval and exchange. Sharkord requests email but receives only a
pairwise subject and handle. When approved, a single-use picture URL valid for 60 seconds lets Sharkord import the avatar on first registration. Keep these paths out of access logs. The server maintains its own login sessions.
Signing out of OpenPak alone does not end a Sharkord session. The scoped
connection above is separate. Use only a trusted plugin server on a private
network. To disable new sign-ins, remove the issuer configuration and restart
the website. Existing Sharkord sessions must be ended on Sharkord itself.

### Automatic Sharkord page access

For the trusted hosted instance use SHARKORD_AUTO_CONNECT=1 with the
Sharkord issuer, plugin 0.6.0 in automatic mode and a fresh
COMMUNITY_SHARKORD_KEY. The plugin server resolves each caller from the
local authenticated user ID. The website matches the issuer-specific
subject to an active account and checks Community and supervision policy
on every operation. A cached identifier never grants permission. Never
accept these claims directly from browsers or share the service key.

This mode removes the manual connection page and ignores all legacy links.
The approval page at sign-in describes the available actions. A member can
browse the schedule and lobbies immediately. A write still needs an action
such as publishing an OpenVerse post. Sign out of Sharkord to end access on a shared
device. An OpenPak website logout alone leaves the separate Sharkord
session active. The upstream server currently imports approved avatars on
new profile creation only.

### Sharkord directory and Find players

Plugin 0.6.0 uses the signed-in member's OpenPak friend list. The network
and title totals use the same aggregate source as the homepage, independent
of open rooms. Only the Switch NEX feeds currently provide room occupancy.
The website matches per-request proofs to friends with visible game activity
in automatic mode. A private room never exposes other participants or codes.
The Sharkord bridge no longer offers player-hosted group commands.

For pre-enrollment use a dedicated random SHARKORD_DIRECTORY_KEY (at least
32 bytes), shared only by the website and the host reconciler. Keep the
internal endpoint private. Install scripts/sharkord/directory.py and the
example user service and timer after checking paths, local login lockout,
backups, issuer and the stock 0.0.34 database schema. Run the tests with
`python3 -B -m unittest` in that directory. The host synchronizes handles
every three minutes. The job rejects incomplete, empty or unrelated snapshots,
preserves local bans and roles, and never enables a password. Loss of
eligibility invalidates sessions and restarts Sharkord to close live sockets.
Other clients may need to reload for membership changes. Picture tickets
are limited to recent sign-in consent and never overwrite an existing image.
Recheck the schema and permissions before upgrading Sharkord.
