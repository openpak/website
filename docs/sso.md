# Sign-in for openpak.org subdomains (SSO)

The website's session cookie is host-only, so `splat.openpak.org`, `kart.openpak.org`,
`maker.openpak.org`, `verse.openpak.org` and `rewards.openpak.org` cannot see it. They sign people in through
openpak.org instead: an authorization-code flow with a one-minute single-use code and a
server-to-server exchange. The subsite then keeps its own session; nothing of openpak.org's
session leaves openpak.org.

## Flow

1. The subsite creates a random `state` (and optionally a PKCE `code_verifier`), stores them in
   its own short-lived cookie, and sends the browser to

       GET https://openpak.org/account/sso/authorize
           ?client=<id>&redirect_uri=<url>&state=<random, 8-256 chars>
           [&code_challenge=<base64url(sha256(verifier))>&code_challenge_method=S256]

2. openpak.org checks `client` and `redirect_uri` (see below). A bad pair is a 400 page, never a
   redirect. Signed out, the person goes through the normal login and comes back to the same URL.
   Signed in, the browser is redirected (303) to `redirect_uri?code=<code>&state=<state>`.
3. The subsite checks that `state` equals what it stored, then from its server calls

       POST /internal/sso/token        (form fields, or JSON is not accepted)
       Authorization: Basic base64(<client id>:<client secret>)     (or client_id / client_secret fields)
       code=<code>&redirect_uri=<the same url>[&code_verifier=<verifier>]

   `200 {"account_id": "...", "display_name": "...", "wiiu_pid": 1800000123 | null,
   "switch_pid": "12297829382472990721" | null, "wfc_user_id": "8899001122" | null}`.
   `wiiu_pid` is the account's Wii U PID (its PNID, created if needed) when nn-account
   answers; `null` otherwise. nn-account gives an account one PNID for both families, so the same
   number is the 3DS PID: there is no separate `n3ds_pid`, use `wiiu_pid` for 3DS too.
   `switch_pid` is the NEX principal id of the account's active Switch link (the 16-hex network
   service account id read as a number, as switch-nex does) as a decimal string, `null` without
   a link. `wfc_user_id` is the console user id of the account's active Wii/DS (WFC) link as a
   decimal string, `null` without one. New fields are only ever added. Errors are
   `{"error": "invalid_client" | "invalid_grant" |
   "invalid_request" | "rate_limited" | "temporarily_unavailable"}` (401, 400, 400, 429, 502).
4. The subsite starts its own session for `account_id`.

A code is valid for 60 seconds, works once, is bound to its client and its exact `redirect_uri`,
and is spent by any failed attempt. With a `code_challenge` the exchange must also present the
matching `code_verifier`. Codes live in the website's memory (a restart costs one more click).

Server to server, call the website on the private network (`http://openpak-website:20010`);
`/internal/sso/token` is not a browser route and needs the client secret.

## redirect_uri

Must be `https`, on a host registered for that client exactly (no wildcards, no other port),
without credentials or a fragment. Default per client: its own host.

## Sign out

A subsite clears its own session. To clear openpak.org's too, send the browser to

    GET https://openpak.org/account/sso/logout?redirect_uri=<url on any registered origin>

which shows a confirmation (a link on another site cannot sign anybody out by itself); confirming
is a CSRF-protected POST that ends the openpak.org session and redirects to `redirect_uri`.
Signed out already, it redirects straight back.

## Registering a client

Environment of the website (the shared `.env`); a client with no secret is not registered:

| Client | `client` (id) | Secret variable | Allowed origins (default) |
| --- | --- | --- | --- |
| OpenSplat | `opensplat` | `SSO_CLIENT_OPENSPLAT_SECRET` | `https://splat.openpak.org` |
| OpenKart | `openkart` | `SSO_CLIENT_OPENKART_SECRET` | `https://kart.openpak.org` |
| OpenMaker | `openmaker` | `SSO_CLIENT_OPENMAKER_SECRET` | `https://maker.openpak.org` |
| OpenVerse | `openverse` | `SSO_CLIENT_OPENVERSE_SECRET` | `https://verse.openpak.org` |
| Rewards | `rewards` | `SSO_CLIENT_REWARDS_SECRET` | `https://rewards.openpak.org` |

`SSO_CLIENT_<NAME>_REDIRECTS` (comma-separated https origins) replaces the default, for example
a staging host. `NN_ACCOUNT_INTERNAL_URL` and `NN_ACCOUNT_INTERNAL_KEY` (already used by the app
API) give `wiiu_pid`. Add a new client by adding a row to `builtin` in `internal/sso/sso.go`.

## OpenID Connect for Fluxer

This optional pilot uses the existing website session and its normal two-step login.
It has its own authorization codes, signing key and client registration. The legacy
subsite endpoints and their shared secrets remain separate.

Set the following on a single website process. Leave the callback unset to disable
the provider. A configured provider refuses to start with invalid key material.

| Setting | Value |
| --- | --- |
| `FLUXER_OIDC_CALLBACK` | Exact HTTPS URL of the Fluxer web app ending in `/auth/sso/callback` |
| `FLUXER_OIDC_SECRET` | Dedicated random client secret, at least 32 characters |
| `FLUXER_OIDC_SUBJECT_KEY` | Separate random key of at least 32 characters. Keep it stable and backed up to preserve account links |
| `FLUXER_OIDC_KEY_FILE` | Path to a private PEM-encoded PKCS8 RSA signing key of at least 2048 bits readable only by the service |

Use the issuer `https://openpak.org`, client ID `fluxer`, scope `openid profile`
and a username-mode instance with automatic provisioning and provider usernames.
Leave the allowed email domains empty. Keep local administrator recovery available
while testing. See [Fluxer provider configuration](https://docs.fluxer.com/operator/sign-in/).
For desktop handoff the system browser must trust both sites.

Discovery at `/.well-known/openid-configuration` advertises `/account/oidc/authorize`,
`/oidc/token`, `/oidc/jwks` and `/oidc/userinfo`. Preserve the exact request query.
Keep authorization URLs, cookies, headers and request bodies out of logs. Require
HTTPS throughout. Sign-in requires an active website session, a handle, Community
eligibility and explicit approval. The policy is rechecked at redemption. Codes
require PKCE S256 and expire after one minute. ID tokens use RS256 and expire
after two minutes. The single-use UserInfo bearer expires after one minute.
Only the pairwise subject and handle are disclosed. This bearer grants no access
to the app API. In-memory grants are lost on restart.

Signing out of OpenPak does not terminate an existing Fluxer session. Administrators
must terminate those sessions in Fluxer when removing access. Test revocation
and recovery before expanding the pilot.

### Native membership audit

Run `go run ./cmd/fluxer-audit` from the website repository with the same
trusted configuration as the website, open Community enrollment, a configured
parental service and an existing OIDC signing key. It checks active accounts
across the home directory, then filters using the Community handle, age and
supervision requirements. It checks both directions of each visible
friendship and pending request. It prints aggregate counts only. There is no
HTTP route, profile provisioning, credential issuance or relationship write.
An incomplete account or policy lookup aborts the audit. Missing results are
never instructions to delete a profile. OpenVerse posting permission alone
does not enable unrestricted messaging in Fluxer.

### Experimental native directory

Disabled by default. Keep this in an isolated test instance. Enabling it
creates visible guild members before their first login and can generate
friend notifications. Supervised accounts are excluded by default.
OpenVerse permissions alone do not control voice and private messaging.
Verify client sign-in, permission changes and voice on your instance before rollout.

Set `FLUXER_NATIVE_DIR` on the website to a dedicated absolute 0700
directory shared only with the trusted Fluxer API under the same UID.
The website creates `directory.sock` with mode 0600. This socket can
change friendships and must never be exposed to a proxy or other clients.
Set `FLUXER_NATIVE_SOCKET` in the [native configuration](#native-activity-in-stock-fluxer) to that socket and
`FLUXER_NATIVE_STATE` to a separate private writable persistent file
path for managed relationship pairs and sealed access references. Use a single writer. Treat the state
as sensitive and retain it across restarts. Remove the mounted configuration, unset the variables and
restart both services to stop synchronization. Existing records remain.

Build the API overlay with
`python3 scripts/fluxer-native/build.py avatar-api.mjs sync-api.mjs AppEntrypoint.js sync-main.mjs`
using the pinned avatar build. A different input digest is rejected.
Check both outputs with `node --check` and run
`node --test scripts/fluxer-native/*.test.mjs` followed by
`node scripts/fluxer-native/check-entry.mjs sync-main.mjs` and
`node scripts/fluxer-native/check-voice.mjs sync-api.mjs`. Install both outputs
together as `chunk-SDOHEAL7.js` and `AppEntrypoint.js`, respectively. Distribute
corresponding source for any deployed modified server. Place that release’s
archive under the website’s static directory and set `FLUXER_SOURCE_ARCHIVE`
on the website to its filename, for example `community-release-1.tar.gz`.
Use a lowercase filename with letters, digits, underscores or hyphens before
the suffix. Verify the sign-in page links to the matching archive when
upgrading. A missing or invalid filename leaves avatar-enabled deployments
with a link to the public setup guide instead.

Once SSO initializes, the worker checks the full directory at one-minute intervals. It
provisions by issuer and subject, rechecks eligibility and relationship
direction, preserves local blocks and only removes managed relationships
after an explicit state check. A missing member is never a deletion signal.
A second worker polls the private `/friend-changes` socket route every
three seconds. The website skips historical events on startup and sends
only pairs of opaque subjects from its current directory. Each hint
triggers an authoritative relationship check for already enrolled accounts.
The API logs aggregate counts and never receives event bodies. Local
blocks take priority. After an error the fast check retries in 15 seconds.
A missed hint, a restart or new enrollment can require the next full scan.
There is no public webhook or separate account service to configure.

Requests between linked users go through OpenPak. The two stores do not
commit atomically. Check aggregate failure counts after interruptions.

For enrolled users, the website issues an encrypted reference bound to
the issuer subject. It is valid only for a fresh eligibility check over
the private socket. Keep the subject key stable. Losing the state or
changing keys breaks rechecks. Linked sessions fail closed until the
worker has registered the user. The worker starts when SSO initializes,
so request the SSO status endpoint at startup. Linked accounts cannot
disconnect their OpenPak identity while this integration is enabled.

A successful snapshot that omits an enrolled subject triggers a separate
policy lookup. Only a confirmed denial revokes stored sessions and removes
the member. A later allowed decision restores
membership only if the bridge recorded the member as present when it
intervened and Fluxer permits the join. A new login is required. Previously
issued roles are not recreated by the bridge. If the snapshot fails, the worker rechecks
enrolled members individually. If a decision is unavailable it requests
gateway disconnection while preserving stored sessions, membership and
friendships. The authorization checks for new
requests reject uncertain decisions. Monitor failed checks and the age
of the last successful directory poll.

While both native settings are active, voice uses LiveKit for server
control, including calls that could otherwise connect peer to peer.
The API checks eligibility when issuing voice or stage listener tokens
and again when it receives a participant join webhook. A separate worker
checks active LiveKit rooms five seconds after each completed pass.
If an enrolled participant loses access or the policy check fails, the
worker requests removal and checks the result. A policy outage can
interrupt an ongoing call. The player can rejoin when checks succeed.
Monitor incomplete checks. This is asynchronous enforcement and depends
on LiveKit being reachable. A previously issued token may connect briefly
before removal. Test with an established call, an unavailable policy
service and a confirmed restriction separately.

### Test calls in the stock client

A visible channel does not guarantee a media path. Check
`features.voice_enabled` in the instance discovery response. For the
bundled server, review the [Fluxer settings](https://docs.fluxer.com/operator/settings/)
for `FLUXER_LIVEKIT_ENABLED` and the advertised node IP. A web tunnel
alone cannot deliver the default direct media traffic on UDP 7882 and
TCP 7881. Keep the control API private. Bind both media ports to the
interface behind the advertised address. Verify the firewall permits
each transport and that a call exchanges media between eligible clients.
The public discovery flag alone does not establish connectivity.

Run `scripts/fluxer-native/check-call.cjs` only with disposable Playwright
pages in an isolated network. Launch Chromium with
`--use-fake-device-for-media-stream`, `--use-fake-ui-for-media-stream`,
`--autoplay-policy=no-user-gesture-required` and
`--allow-loopback-in-peer-connection`. Call `await observe(page)` for each
page before navigation. Sign in as LabNorth and LabSouth in separate
contexts at `https://127.0.0.1:18443`. Open the test community with
General visible and both clients disconnected and unmuted.

```js
await checkCall(north, south, {
  isolated: true, fakeMedia: true, protocol: 'udp',
  withPolicyOutage: async check => {
    await stopFixturePolicy()
    try { await check() } finally { await restoreFixturePolicy() }
  }
})
```

Supply the stop and restore functions from the fixture harness. They must
interrupt only the disposable directory endpoint. The probe checks inbound
audio levels without recording, decoded video, mute, camera shutdown and
disconnection throughout a further 12 seconds of policy loss. Repeat with
`protocol: 'tcp'` in a fresh isolated network where UDP media is blocked.
This exercises the stock web client. Test real microphones, mobile clients
and the external network separately.

### Fluxer supervision in testing

Keep `FLUXER_SUPERVISION` unset until the parental service supports the
`fluxer` field, the native directory is running and both Fluxer server
modules enforce media restrictions. Enable it with `FLUXER_SUPERVISION=1`
on the website and use the same setting for the directory audit.
The website refuses this mode without `FLUXER_NATIVE_DIR`.

An active supervisor can change the setting under Parental controls.
Off is the default. Chat permits enrollment, private messages, posts and
friend requests. Chat with voice additionally permits calls, video and
screen sharing. The adult age requirement still applies. OpenVerse and
Pakka assistant permissions remain independent. Friends-only communication,
disabled communication, blocked friend requests, disabled posting or
restricted free communication prevent enrollment in either chat mode.

Test a downgrade during an active call. Chat should keep the signed-in
session and end media. Off should revoke sessions and remove membership
on reconciliation. During rollback, disable supervised access and confirm
revocations before removing the native worker or its private socket.

### Stock client regression check

Use an isolated, disposable English-language fixture with the stock client
on HTTPS loopback port 18443 and a test OpenPak issuer on port 19443.
Do not connect it to a live account directory. Seed LabNorth and LabWest
as friends and give LabSouth no friends or requests. In two separate
Playwright browser contexts, select each synthetic identity on the issuer
before calling `open(page, handle)` from `scripts/fluxer-native/check-friends.cjs`.
First run `changes(north, south, change)` with a callback that sets the
synthetic South-to-North request to pending, none or accepted and emits
the corresponding account event. Check both stock clients without reloading.
The function returns elapsed milliseconds for the five transitions and
leaves both accounts without a mutual relationship.

Run `exercise(north, south)` to send, cancel, ignore and accept requests.
Check the directory for the accepted pair and verify both lists after reload.
Use `remove(north, south)` to check removal from Fluxer and verify the
fixture no longer has the pair.

Open a populated channel as LabNorth and call `checkRecovery(north, whileOffline)`.
The fixture's async `whileOffline(read)` must pause only the test policy socket,
return the awaited read and restore the socket in a finally block. The test
expects HTTP 503 followed by 200 with the same credentials. A confirmed
denial still blocks the session. A longer outage spanning a gateway recheck
can disconnect clients and end calls. If the stock client displays “Missing
SSO code” after recovery, reload and sign in again.

### Native activity in stock Fluxer

The bundled Fluxer supervisor filters custom environment settings before
starting its API. Mount a read-only JSON file at
`/etc/fluxer/openpak-native.json` in the API container. This file takes
precedence over the equivalent environment settings used by a standalone
API. Include both absolute native paths. The API rejects invalid files.
Verify that the native directory actually checks in on startup. A missing
file with no environment settings leaves the integration off.

```json
{
  "FLUXER_NATIVE_SOCKET": "/run/openpak/directory.sock",
  "FLUXER_NATIVE_STATE": "/var/lib/fluxer/openpak/state.json",
  "FLUXER_ACTIVITY_GUILD": "100",
  "FLUXER_ACTIVITY_BOT": "101",
  "FLUXER_ACTIVITY_LOGS": "102",
  "FLUXER_ACTIVITY_MODERATION": "103",
  "FLUXER_ACTIVITY_ADMIN_LOG": "104"
}
```

Replace the example IDs. The last three values are **message** IDs.
Omit unused views. Restrict the text channels to staff before creating
one plain, non-sensitive Pakka bot message in each. For example, use
“Staff activity requires OpenPak access.” Keep these messages free of
mentions and attachments. Use a dedicated channel so each marker stays
on the first page. Restart the API after changing the mapping.

The integration personalizes only signed-in session reads of those
messages after normal Fluxer visibility checks. The OpenPak server
resolves the verified subject and rechecks eligibility and Community
scopes on every read. No private feed is posted to chat or indexed.
Other access paths, including bot credentials and notifications, get
only the original message. Leave these channels private even though
the saved message contains no sensitive information.

- `#logs` shows service actions and developer-level errors.
- `#moderation` shows actions only in the reader's managed rooms.
- `#admin-log` requires both site administrator and Community administrator
  access. It combines authorized events, admin anomalies and avatar changes.

A view is a snapshot, newest first. Reload to refresh. Like other already
displayed content, a snapshot can remain on screen after permission loss.
Verify the next fresh read returns the neutral message. Do not copy
private content into other channels.

For the isolated browser regression test, give both test users Fluxer
read access to the same test channel. Configure a test bot message
“Staff activity requires OpenPak access.” in `#logs`. Return “Demo server
was restarted manually” only for LabNorth through the synthetic directory
callback. From the Friends view call the exported function in
`scripts/fluxer-native/check-activity.cjs` with the LabNorth page, LabSouth
page and an async callback that toggles LabNorth’s test access. The check
covers the two responses, permission loss and restoration.

### Native staff roles

This opt-in feature requires the native directory, a Community chat backend
with `GET /internal/community/staff-roles` and an OpenPak SSO configuration.
The hosted launcher reads the same mounted JSON file as native activity.
Add these properties to its top-level object, replacing the example IDs.

```json
{
  "FLUXER_ROLE_GUILD": "100",
  "FLUXER_ROLE_MODE": "sync",
  "FLUXER_ROLE_DEVELOPER": "110",
  "FLUXER_ROLE_MODERATOR": "111",
  "FLUXER_ROLE_ADMIN": "112"
}
```

Create **dedicated** roles named exactly **OpenPak Developer**,
**OpenPak Moderator** and **OpenPak Admin**. Use zero guild permissions,
disable self-assignment and avoid simultaneous SSO group mappings. Omit
any role ID you do not need. Keep emergency administration and bot roles
separate. Ownership and the native server administrator role stay manual.
Every membership of a configured dedicated role is managed, including
assignments made manually. Never reuse an existing staff role.

The API refuses to add a configured role to a self-assignable section
and rejects requests by members to pick that role. The directory
checks section membership as well as guild permissions on each pass.
If the section list cannot be read, no dedicated grants are retained.
A verified mapping is recorded by guild, role ID and role kind in
the existing protected directory state before granting membership.
Preserve that file on upgrades. An unavailable state file can prevent
the worker from verifying ownership.

Verify an ordinary account cannot open a test channel before granting
View Channel to a dedicated role. Do not grant unrelated capabilities.
Grant staff chat access only on the chat channel. Map Developers to
the service logs view and Moderators to the moderation view. Deny
sending on these two views and leave ticket and admin overrides alone.
Private staff views still check each reader's OpenPak access separately.
An OpenPak Admin needs both Community admin scope and site admin access.
Moderators and developers need their explicit role and the relevant
Community activity scope. Supervised and restricted accounts are excluded.

The worker starts with SSO initialization and schedules the next check
30 seconds after each pass. It compares current membership to the private
staff projection, verifies linked identities in both directions and uses
Fluxer's managed-role update with auditing. Unavailable authority data
causes removal of mapped grants. If Fluxer itself cannot read or update
roles, access can remain stale. Monitor incomplete checks and revoke
channel overrides manually during prolonged failures. No guarantee of
instantaneous revocation is implied.

Before renaming, replacing or disabling mappings, switch the mode to
`revoke` with the original IDs still configured, restart, initialize SSO
and confirm the roles have no members. Remove channel overrides before
removing the mappings. A renamed role previously verified under the
same mapping
is drained on the next pass. An unknown ID with a mismatched name is
left alone. Both conditions log an incomplete check. Resolve the drift
and verify the original manual roles are unchanged.

### Native game reports in Pakka DMs

This opt-in server integration needs the native directory, the Community
catalogue and the same eligibility checks as app reports. Set
`FLUXER_REPORT_BOT` in the mounted native JSON to the string form of
Pakka's bot user ID. Restart the modified API with both rebuilt files.
No bot token is required. Omit the setting to disable this integration.
The website's private socket accepts `/game-report` for current linked
subjects only. Supervised accounts cannot use these commands.

Send `!help` as a new private message to the configured report bot to
discover game reports and any other command groups enabled for that same
bot ID. The menu checks the linked session. By default it lists examples only.
It does not fetch player history or change settings. Ticket replies,
edits and attachments do not trigger it.

Set `FLUXER_HOME_ACTIONS` to boolean `true` in the native settings to
enable interactive navigation on that bot. Restart Fluxer and send
`Hi`, `Hello`, `Menu`, 👋 or `!help` in a new private message.
Configure the same bot for each section you want shown.

For 🎫 My tickets, configure Pakka’s bug intake first. Set
`FLUXER_TICKET_BOT`, `FLUXER_TICKET_GUILD` and `FLUXER_TICKET_PARENT`
to the decimal strings for the same bot, guild and Bugs text channel.
Omit these keys to disable the menu. The parent must allow private threads
and replies. Keep public threads and ordinary messages disabled.
The menu lists active, unlocked private threads joined by the caller
and owned by the caller or Pakka. Moderator access alone does not count.
The list excludes other support systems. Selecting a thread opens it
in Fluxer. Only explicit confirmation creates a thread. Creation uses the
player’s own tier and parent permissions with invitations disabled.
After a creation attempt, refresh before retrying. Duplicate attempts
are suppressed for a minute in the running process.

Test only on the isolated two-client fixture described below. Keep
`scripts/fluxer-native/check-tickets.cjs` beside `private-fixture.cjs`.
With fewer than six active reports, run the ticket check in the desktop
CalendarLab DM. It cancels once, creates one private thread and returns
its ID. Run the same check in the touch DM with this ID as `thread`.
It refreshes the list, checks the destination and sends a synthetic
reply. Pass the returned `text` and `thread` to the desktop check's
`attach` function. It captures the test text and sends that PNG. Pass
its returned `label` and `thread` to `receive` on touch to check the image
decodes. Keep the corresponding isolation and client options on every
call. After a minute, return to both DMs and swap devices for the creation
and reply checks. Use disposable profiles with no external network route.

In the OpenVerse or game reports picker, tap 🔎 and send a title or
console in a separate message. Only an explicit prompt accepts a plain
search. The prompt applies to the current linked account and private
conversation for five minutes. It accepts a single line of up to 80
characters (160 bytes). Tap 🏠 to cancel. A failed match offers another
try. A search reads the catalogue without posting or voting. The
existing `!games title` command works independently.

Distribute the source bundle at the path linked from the sign-in page
in `internal/sso/oidc.go`. Check the published digest against the build.

Use the report, lobby and calendar action flags below for their interactive
submenus. A house reaction returns to the main menu. New commands replace
the previous controls, which also expire after five minutes. Each selection
rechecks the linked account and current chat access. Navigation uses
read-only requests. Personal results remain in the player's DM history.
Keep credentials and sign-in codes out of chat. The two-session test
`scripts/fluxer-native/check-home.cjs` requires disposable accounts, a
Trial Kart catalogue entry and separate trophy histories. The desktop fixture maps
Trial Kart (ID 1) to the demo community named Mario Kart 8 Deluxe.

For the desktop check, use a fresh profile in an isolated network with a
private display, a working non-loopback interface and no route to real
accounts. Provide a trusted server certificate with an IP subject alternative
name for the test instance. The native gateway validates certificates
independently of the browser. A CA certificate used directly as the server
certificate can leave the app stuck at connection issues after sign-in.

Pair the stock Linux Flatpak to the disposable instance, verify the expected
friend under **All**, restart the test profile and open the CalendarLab DM
as LabNorth. Pass the Playwright page for that desktop renderer to
`scripts/fluxer-native/check-flatpak.cjs` with
`{instance: 'https://127.0.0.1:18443', isolated: true}`. The check sends
`Hi` and uses reactions to read each section. Both game pickers must
offer a retry for an unmatched title and then find Trial Kart in the
same section. Game reports must open the setup list and OpenVerse must
open the mapped feed and switch sort order. The last steps verify the
wave greeting and cancellation with Home. Never use a production
profile or live credentials.

For a separate mobile web check, open the same test DM on the loopback
instance in a touch-enabled Playwright context at 390 × 844 after the
desktop test has finished. Pass the page to
`scripts/fluxer-native/check-touch.cjs` with `{isolated: true}`. It uses
the send button and taps the controls for both game pickers. Verify that
the restored desktop session receives those replies too. Test the iOS
and Android apps separately.

To enable reaction controls set `FLUXER_REPORT_ACTIONS` to boolean `true`
in the native JSON. Run one API process with the matching website build.
Send `!games kart` privately. Choose a title and setup using numbered
reactions below the latest reply. Only the final thumbs-up or thumbs-down
on the private ballot submits a result. Each choice expires after five
minutes or a new selection. Removing a reaction leaves the saved result
unchanged. Existing text commands remain available.

The bridge sends structured catalogue IDs and setup keys. Only the
server creates ballots. Test the stock client with two disposable users
using `scripts/fluxer-native/check-report-actions.cjs`. Verify totals
after replacement on one setup and a separate vote on another. Disable
the option and restart to revert to commands alone.

Use a disposable bot and two eligible test accounts first. In a direct
message with the bot, send `!games`, then the `!game` command for a live
or beta title. Send the suggested `!result` command and check for Saved.
Change the verdict and verify one vote for that setup in the app.
A different device has its own count. Confirm that guild messages,
ticket replies, edits and group DMs do not register votes. The API sends
the response through Fluxer's ordinary message service as the configured
bot. Commands and responses persist as DM history. Deleting a DM does
not retract the corresponding OpenPak result. If no reply appears,
check the directory, account eligibility and bot permissions before
retrying. The same verdict replaces the existing vote.

### Native OpenVerse in Pakka DMs

Enable the native directory and the Community OpenVerse integration first.
Set `FLUXER_VERSE_BOT` in the mounted native JSON to Pakka's bot user ID as
a string. Configure the report bot with the same ID for game lookup. Restart
the API with both rebuilt files. Omit the verse setting to disable these commands.
Keep the website socket and OpenVerse credentials private. The server uses
the existing Community eligibility checks, room permissions and live/beta
catalogue. OpenVerse must also allow the account and permit the operation.
Only explicitly mapped public rooms with readable history can be selected.

With `FLUXER_HOME_ACTIONS` enabled, a writable game feed offers 📝 New
post. The private website bridge returns the destination and write
permission separately from the rendered feed. Only an explicit composer
prompt accepts a plain message. It can stage one attachment if uploads
are enabled. The preview keeps the draft code on the server. Only ✅
on the active preview submits the post. ❌ consumes and discards the
draft. A user must send a new DM to start over after a menu expires.

When OpenVerse returns `canReactEmoji`, a discussion numbers its visible
posts and replies. A number opens a private picker. Only choosing an emoji
sends an explicit add or remove request through the existing authenticated
reaction API. Hidden spoilers have no reaction controls until revealed.
To exercise both directions, run `scripts/fluxer-native/check-threads.cjs`
with `{isolated: true, reactions: true}` against the disposable game fixture
with a fresh PostgreSQL reaction store. Seed the game first with
`check-compose.cjs` as described below. Never run this check on live accounts.

Run `scripts/fluxer-native/check-compose.cjs` only with an isolated
LabNorth browser session in the CalendarLab DM. Pass the page and
`{isolated: true, media: true}`. The disposable OpenVerse server needs
a writable clip directory and the client fixture needs
`/lab/runtime/clip-test.gif`. The test cancels a spoiler, then publishes
a synthetic post in the game community. Omit media to test text only.

Feed cards offer numbered reactions for up to five visible roots.
The bridge returns only the references of displayed posts. Thread pages
hide spoilers by default, including after paging. A reply preview must
match both the selected root and the game. Existing write checks run
again when the player confirms publication.

After the composer test, run `scripts/fluxer-native/check-threads.cjs`
with the same isolated page. Pass the string returned by the composer
test as `root` alongside `isolated: true`. The test selects the first
post, checks the exact root, publishes a synthetic spoiler reply and
checks that the new text appears only after an explicit reveal.

For cross-device tests, pair a disposable Linux Flatpak and a touch
browser to the same LabNorth account. Open CalendarLab on both. Use
`{isolated: true, instance: 'https://127.0.0.1:18443'}` for the desktop
renderer and `{isolated: true, touch: true}` for a 390 × 844 touch page.
Never attach a personal profile. The desktop URL only identifies the
renderer, so the harness must enforce network isolation. Run the composer
on one device and the reply check on the other, passing the returned
root. Swap devices and repeat. Keep the fixture files together with
`verse-fixture.cjs` and `private-fixture.cjs`. These checks send real writes to the test instance.

To check reaction sync, use a fresh composer root and the same two
clients. Pass the exact `root` and `reactions: 'add'` to the thread check
on one device. On the other use `reactions: 'remove'`. This checks that
one saved reaction belongs to the viewer before removing it. Use
`reactions: 'absent'` on the first client to verify all six totals are
zero. Swap devices and repeat. Each step opens the discussion again.
The touch check verifies the picker fits the screen horizontally.
This browser check does not exercise a native phone app.

Use a single website process for the socket. Each account can hold one
in-memory draft for five minutes. Restarting the process discards drafts.
The private `/verse` operation verifies the linked account, author visibility,
write access and destination again on confirmation. The code is consumed
before publishing. Check the feed after an uncertain result. Reactions are
immediate. Text previews, codes and feed excerpts are ordinary DM messages
and can outlive an OpenVerse edit, deletion or later block. Disabling the
integration does not purge messages. Review retention before enabling it.

On an isolated instance, verify a text draft does not publish by itself.
Confirm it once, retry the same code and verify only one post. Check a
spoiler reply stays hidden until reveal. The stock-client check in
`scripts/fluxer-native/check-verse.cjs` expects the local demo store,
one synthetic user in a bot DM and a writable mapped English channel.

#### Optional OpenVerse attachments

Set the boolean `FLUXER_VERSE_UPLOADS` to `true` in the same native JSON
to allow one attachment on a draft or reply. Leave it absent or false to
keep only text. Deploy the website and both matching Fluxer API files.
Configure OpenVerse with writable `OPENVERSE_CLIP_DIR`, ffmpeg and ffprobe.
Respect the existing upload, moderation and retention limits of both services.

Fluxer reads the accepted DM attachment from its own storage using the
channel, attachment ID and filename. The private socket receives the bytes
on `/verse-media`. Two uploads per process can run together. Pending drafts
share a 64 MiB attachment budget on the website. The preview identifies
the stored copy by MIME type, length and the first 16 hexadecimal digits
of SHA-256. Only confirmation forwards that copy for OpenVerse validation
and processing. Cancelling, replacing or expiring a draft releases the
pending copy. The original DM upload follows Fluxer retention separately.

For an isolated smoke test enable the demo media directory, place synthetic
`clip-test.png`, `clip-test.jpg`, `clip-test.gif` and `clip-test.mp4` under
the lab runtime directory and call the stock-client check with its media
argument set to true. It confirms each post and reads each served file
from the isolated OpenVerse endpoint.

#### Optional inline OpenVerse previews

Set the boolean `FLUXER_VERSE_PREVIEWS` to `true` in the mounted native
JSON and restart the API with both rebuilt files. This is separate from
uploads and defaults to off. Allow Pakka to attach files. The website
needs access to the OpenVerse post media and video routes on the same
configured origin as the Community API.

The private `/verse-preview` read checks account and channel access and
filters authors before selecting one visible attachment per page. It
only reads stored OpenVerse files. External URLs and redirects are
excluded. Verify an ordinary thread hides spoiler media and that reveal
displays it. Test the Next command with several images. The stock-client
test in `scripts/fluxer-native/check-previews.cjs` uses PNG, GIF, MP4
and spoiler JPEG post IDs from the isolated demo.

In guided discussions, a 📎 control requests one visible file at a time.
The website rechecks the thread, page and selected post before downloading.
The bot rechecks the session and account binding after staging. Going back
hides spoilers again. Neither opening a discussion nor revealing its text
automatically copies a file into the DM.

Run `scripts/fluxer-native/check-discussion-media.cjs` only with the
isolated CalendarLab conversation and the disposable OpenVerse server.
Use `{isolated: true}` for GIF decoding and add `video: true` to check
spoiler gating, MP4 playback and return to the hidden view. Provide
`/lab/runtime/clip-test.gif` and `/lab/runtime/clip-test.mp4`. These
checks publish test posts.

Previews use the standard Fluxer upload permissions and file limits.
Budget storage accordingly. Copies persist independently of OpenVerse
deletion or changes in access. Turning previews off stops future copies
and leaves existing messages in place.

### Native Games forum

Optional, off by default. In the native bridge configuration set
`FLUXER_GAMES_GUILD`, `FLUXER_GAMES_FORUM` and `FLUXER_GAMES_BOT`
to decimal strings identifying the guild, its Games forum and the Pakka
account. Enable the matching Pakka Games publisher separately. Use the same
Pakka account for the game report and OpenVerse DM commands.

The ordinary authorized message read can decorate an original Pakka
starter in that forum. The private socket accepts only a positive decimal
game ID for this lookup. It checks the linked reader's eligibility, uses
the existing report grid and requests a fresh OpenVerse feed for that
reader. It never submits a vote or publishes a reply. Do not cache these
responses. Bulk previews, gateway events and search use the shared
catalogue text. OpenVerse content can remain on a client until refreshed.
If access or connectivity is lost, the starter can revert to public
instructions or omit the feed. Disable by removing the three settings and
restarting the server. Existing forum posts remain.

### Game server rooms

With the lobby and report bots set to the same ID, enable home and lobby
actions to show 🕹️ Game servers. The private `!lobby servers` read uses
`COMMUNITY_LOBBY_URLS` and `NX_INTERNAL_KEY` on the website. It checks
eligibility before and after the read and bypasses group enrollment.
The website requests public data only and caches occupied seat counts
for ten seconds. No player identifiers, room codes or private counts
reach the bot. Search and paging operate on these counts. Room numbers
only describe the current view and cannot be used to join.

In the isolated stock client, run `scripts/fluxer-native/check-servers.cjs`
with the LabNorth CalendarLab DM and `{isolated: true}`. Provide an empty
ARMS server, an unavailable server, an occupied Duck Game server and
Pico Park with public rooms at 2/8 and 2/2 and a private room at 1/7.
Verify filtering, refresh and return to public groups.

### Native Community groups

Optional, off by default. In the native bridge settings, set
`FLUXER_LOBBY_BOT` to Pakka's decimal bot ID as a string and restart
Fluxer with the matching website bridge. The website needs its normal
Community backend, title catalogue and eligibility checks. Only enable
`COMMUNITY_OPEN_ENROLLMENT=1` for an installation already accepting
eligible new members. A denied first lobby read can then initialize
membership through the usual list action. Existing restrictions still apply.

Only fresh standalone session DMs to that bot invoke the private
`/lobby` socket route. Use `!lobbies` to browse and `!lobby games` to
search the catalogue. The bridge derives the platform from the selected
title and checks current group permissions. Hosting requires a single-use,
account-bound confirmation of the public preview within five minutes.
Drafts are in memory on the website instance and expire on restart.
A host can close the group. Other members can leave. Chat enforces
membership and capacity. No account IDs or member rosters are included
in list replies. The group is shared with Community and does not create
or connect a game server session.

Set `FLUXER_LOBBY_ACTIONS` to boolean `true` in the same native settings to
offer private reaction menus alongside the commands. This requires matching
website and server versions. The bridge returns choices from the filtered
snapshot. Titles and plans are display text only. Each new group menu
supersedes the previous menu for that player and expires within five
minutes. Selecting a group asks for confirmation. Hosting also requires a
single-use draft. The bridge checks current access and group state again
when applying changes. A server restart clears menus. Request `!lobbies`
again to recover. Test with two synthetic sessions and an empty disposable
Community database using `scripts/fluxer-native/check-group-actions.cjs`.

Remove the bot setting to disable the commands. Existing groups retain
their ordinary expiry. The isolated two-client check is in
`scripts/fluxer-native/check-groups.cjs`.

### Native event reminders

Optional, off by default. Set `FLUXER_CALENDAR_BOT` to Pakka's decimal
user ID as a string in the native bridge settings. Restart the matching
website and Fluxer server builds. The ordinary Community backend needs
a working calendar and the usual membership policy. Use a single bridge
worker with private persistent writable state. Enable Pakka's
`PAKKA_FLUXER_REMINDERS=1` forum hints only after testing the DMs.

A fresh standalone DM to Pakka accepts `!events`, `!reminders` (both
accept a page number), `!remind CODE` and `!forget CODE`. The code is
the first 12 hexadecimal characters of SHA-256 over the event ID, the
same marker used by the Calendar forum. The private socket resolves
the code against the current member's visible schedule. A missing or
ambiguous event cannot be booked. Saving and removing use Chat's existing
per-account reminders. Only explicit Fluxer requests queue DMs.

To enable numbered reactions, set `FLUXER_CALENDAR_ACTIONS` to boolean
`true` in the mounted native JSON alongside `FLUXER_CALENDAR_BOT`. Run
the matching website and Fluxer API build with one API process. New
`!events` replies offer private reminders for upcoming events and
`!reminders` offers cancellation. The arrow loads the next page. Each
number works once on the latest list for five minutes. Removing an emoji
has no effect. Refresh the list after a restart. The underlying commands
also work if reactions are disabled. Reactions in public channels and
group messages cannot book or cancel an event.

Exercise `scripts/fluxer-native/check-calendar-actions.cjs` with two
isolated stock client sessions and a synthetic calendar. Confirm one
participant gets one DM at the start and the other cancels without
delivery. Disable the option and restart to remove action handling.
Previously scheduled reminders continue under the normal mute policy.

Protect the native state file. Each queued reminder contains the linked
subject, user, bot, original DM channel and message IDs, event marker and
schedule. The worker checks for due reminders every 15 seconds and
periodically refreshes future schedules. It rechecks eligibility, saved
state, event visibility, mutes and the two DM recipients before sending.
Expired jobs are discarded. Delivery is best effort. A job is claimed
before sending to avoid duplicate messages after an ambiguous failure.
Remove the bot setting to pause processing and commands. Existing app
reminders remain saved and unexpired jobs can resume when re-enabled.
Use the isolated two-client test in `scripts/fluxer-native/check-calendar.cjs`
with a disposable Chat database and an upcoming synthetic event.

### Find players for live events

The native lobby bot accepts `!lobby events` and `!lobby event CODE`.
The first lists visible live events. The second filters public groups by
event and channel. Use the same bot for Calendar reminders and lobbies
to include Find players in start DMs. Enable the matching Pakka forum
hints separately with `PAKKA_FLUXER_EVENT_GROUPS=1`.

Appending a size and optional plan creates a private preview. Confirmation
requires a current live event, unchanged title, game, schedule and
destination, and write permission for its public channel. The bridge
resolves the event marker and uses the ordinary Chat event post with
capacity. Chat limits the group to two hours or the end of the event,
whichever comes first. The ordinary group commands manage membership.
No game-server room is created. The two-client test in
`scripts/fluxer-native/check-event-groups.cjs` requires a short synthetic
event in a disposable Chat database.

### Native friend profiles

Optional, off by default. In the native bridge settings set
`FLUXER_FRIEND_PROFILES` to boolean true, then restart the matching Fluxer
server and website builds. The existing native directory, Community
eligibility policy and companion play history service must be available.
Remove the flag to stop serving the additional section.

The website applies migration `0034_fluxer_game_card` on startup.
Every player starts with the card off. Configure the private Pakka
Game sharing menu below before enabling the profile feature. In that
menu select **Fluxer game card**, review the audience and confirm.
Only a player with a Friends or Community audience can enable it.
Choosing Nobody clears the card preference, including through the app.
Restoring the audience alone leaves the card off. Switching the card
off keeps the OpenPak roster audience unchanged.

Only an authenticated user session opening a mutual friend's ordinary
profile can receive the projection. The bridge checks both linked
subjects and uses the existing OpenPak friend profile permission checks.
Blocks in either direction, unavailable services, a restricted profile,
a hidden game audience or an ineligible account suppress the section.
The target needs both an Online Fluxer preference and an active Online
gateway presence. Automatic idle, AFK, disconnect, unavailable gateway
or a stale status change during the OpenPak read all suppress the card.
OpenPak idle, away, DND and invisible modes also suppress it.

On the single-node gateway, build the private presence check from the
matching clean Fluxer source using Gleam 1.19.2 and Erlang/OTP 29.1.1.
From `fluxer_gateway/` run `sh ../fluxer-native/build-idle.sh` (or point
to that script in this repository under `scripts/fluxer-native/`). Copy
`build/dev/erlang/fluxer_gateway/ebin/fluxer_gateway@presence@rpc.beam`
to the matching gateway package ebin directory and restart it alongside
the API. The internal `presence.openpak_game_card` operation returns only
a boolean derived from the local aggregate display. A missing row or an
older gateway cannot authorize a card. Multiple devices use Fluxer's
combined presence. No browser or desktop changes are required.
Run `check-idle.cjs` instead of `check-visibility.cjs` in the two-client
fixture to also test the automatic idle timer, mouse activity, disconnect
and reconnect.

The HTTP response appends complete game, network and playtime lines
within the default bio budget. It never writes to the original profile,
user cache or gateway. Preserve private no-store headers. The stock
client separately retains profile objects in memory for about a minute,
and can retain a displayed profile until it closes. Access is checked on
each server fetch. Previously displayed data cannot be recalled.
The isolated test in `scripts/fluxer-native/check-profile.cjs` exercises
a friend read and a subsequent policy denial after the cache expires.
Enable the LabSouth card before running that check.

### Game sharing controls

Set `FLUXER_PROFILE_BOT` in the native JSON configuration
to Pakka's decimal bot ID as a string. Restart the matching Fluxer and
website builds. A standalone DM of `!visibility` reads the linked
player's own game audience. Append `nobody`, `friends` or `community`
to change it. This uses the private bridge and requires Community
eligibility. Removing the bot setting disables the commands without
resetting stored preferences.

Use the same bot for `FLUXER_REPORT_BOT` and enable `FLUXER_HOME_ACTIONS`
to offer Game sharing in the private menu. Choosing an audience previews
the change. Confirm is always required in this flow. The private website
bridge returns a one-use challenge bound to the account, current audience
and selected audience. Pakka keeps the challenge out of the message.
Cancel or Home retires the pending reaction controls. A different menu
or a restart also makes old reactions inactive. Check the result in
Game sharing if a response was interrupted. In a disposable instance
start LabNorth on Friends and run `scripts/fluxer-native/check-sharing.cjs`
with its stock browser page in the CalendarLab DM and `{isolated: true}`.
The check cancels Community, saves Nobody and restores Friends.

For typed commands, widening visibility requires a second standalone DM with the returned
one-use command. The five-minute challenge is held by the issuing
website process. A restart loses pending confirmations. The write
compares the expected audience and preserves the presence lease, role,
idle flag and status. Community sharing includes eligible non-friends
in the OpenPak roster. Fluxer game details still require mutual friends.
Choosing nobody suppresses the whole Fluxer game section. The app's
separate play history is unaffected.

Optionally enable `FLUXER_LIVE_GAMES=1` on the website with friend
profiles enabled on Fluxer. This adds a known current title and network
above history on an authorized profile fetch. It needs the presence
service and works without history. Disable the flag to omit live games.
The same client cache limitations apply.

Live cards, Community members and the friends API use Connected for a
visible title session. In lobby requires the same account in the matching
Switch title's public directory. Configure `COMMUNITY_LOBBY_URLS` and
`NX_INTERNAL_KEY` as for public rooms. Unknown titles, private rooms and
lookups exceeding 500 ms keep the Connected label. No room ID, occupancy
or roster is added to the card. The API uses `game_activity` values
`connected` and `lobby` and omits the field without a visible game.
Update the Fluxer profile projection before the website so both old and
new live lines stay separate from history.

Use
`scripts/fluxer-native/check-visibility.cjs` with two disposable clients
in an isolated lab to verify the default, review, opt-in, hiding, restoration
and replay rejection. Start LabSouth on Friends with its card disabled.

### Private account menu

Testing only. In the native JSON configuration, set `FLUXER_ACCOUNT_BOT`
to Pakka's decimal ID as a string. Configure the profile bot with the
same ID for the separate visibility command. Restart both matching
builds. Remove the account bot key to disable the menu.

Only an eligible, linked user sending a new standalone one-to-one
message can request `!account`, `!account play` or `!account trophies`.
The private bridge resolves the sender, rejects peer selectors and
rechecks eligibility before returning records. It uses the website's
existing companion history and PS3 trophy sources. Configure them as
for the mobile API. No core login session or credentials enter chat.

The menu reads game sharing. History uses up to 20 titles per responding
network. Trophy records use game communication codes and omit the linked
online ID. Both lists support a one-based page number and eight games per
page. Missing services can leave a partial history or an unavailable
view. Replies persist as ordinary DMs. Disabling sharing or the feature
does not delete them. No account credentials or billing actions are
supported by this menu.

#### Copy an updated OpenPak avatar

For the optional 🖼️ **OpenPak avatar** action, use the same bot for
the home and account menus. Enable the website’s avatar provider with
`FLUXER_OIDC_AVATAR=1` and set `FLUXER_AVATAR_REFRESH=1`. Set
`FLUXER_AVATAR_REFRESH` to boolean `true` in the native Fluxer configuration.
Disable the website switch to stop new avatar reads.

The first prompt asks before sending the picture into the private chat.
The preview stays in DM history, even after cancellation. A separate
confirmation requests a one-time profile update using the signed-in
player’s own session. Both pictures are checked again. If either picture
changed, the player needs a fresh preview. Sign-in itself continues to
preserve existing custom avatars. No automatic updates run in the background.

Run `scripts/fluxer-native/check-avatar.cjs` only with a disposable LabNorth
account and a synthetic OpenPak avatar. It cancels the first preview and
confirms the second, changing that test account’s picture.

#### Cloud save browser

The optional 💾 **Cloud saves** view uses the existing private home and
account menus. The website needs its normal saves service configuration
and `FLUXER_SAVE_BROWSER=1`. Set `FLUXER_SAVE_BROWSER` to boolean `true`
in the native Fluxer configuration after updating the website. Both
settings default to off. Disable the website setting to stop reads,
then remove the menu option from Fluxer.

The account bridge calls the signed-in player's save list. It sends
storage totals, game and console labels, sizes, dates, version numbers
and current, pinned and conflict markers. These replies persist in DM
history. The browser has no storage connection, restore, deletion or
file transfer controls. It does not forward save files, provider settings,
paths, device identifiers or checksums. Missing catalogue matches use
**Unidentified game**. Test with `scripts/fluxer-native/check-saves.cjs`
against an isolated LabNorth account with a two-version Trial Kart backup.

#### Console game invitations

For an opt-in private inbox, deploy the website with
`FLUXER_GAME_INVITES=1` and set `FLUXER_GAME_INVITES` to boolean `true`
in the Fluxer native configuration. Enable the account and home menus
for the same Pakka bot. Both switches default to off. Disable the website
switch first to stop reads and declines, then remove the menu switch.

The inbox uses the account service’s non-consuming ListInvitations call.
Pakka lists five unexpired invitations per page, soonest expiry first.
Only a currently eligible friend with messaging access can be identified
by handle. Core IDs, display names and invitation payloads stay out of chat.
Players must accept on their console. The private review issues a single-use,
five-minute confirmation for one recipient and one invitation. Confirming
checks the current inbox again before calling RejectInvitation. Restarting
the website clears confirmations. No standalone chat command can decline.
If verification fails, refresh before retrying. Previous replies remain in
DM history.

Run `scripts/fluxer-native/check-invitations.cjs` only with the isolated
CalendarLab fixture and one disposable pending invitation for LabNorth.
It cancels a decline, then confirms it and verifies the empty inbox.

#### Game rankings

With the same home and account settings, 📊 **Rankings** opens a private
game picker with title and console search, then a board picker and a score table. The website uses
the companion rankings sources. It resolves opaque selections against the
current catalogue on each request. Choices and scores are paged in groups
of eight. The bridge sends ranks and scores, marking the requesting
player when the game identifies them. It omits player names, account IDs
and avatars. Results remain in DM history. No extra credentials, routes
or database changes are required. Deploy the website before the server
overlay. For a stock client smoke test, run
`scripts/fluxer-native/check-rankings.cjs` with the isolated CalendarLab
fixture, Trial Kart, a Time trial board and a personal time of 1:23.456.

#### History and trophies

With home controls enabled, history and trophy menus request typed page
metadata from the private account bridge. These lists accept only their
own read operations. Game shortcuts require a unique match between the
activity network and a catalogue title ID, including regional IDs.
Configure the OpenVerse and report bots with the same ID as the account
bot to allow navigation from a game to its community and report setups.
Opening a setup does not submit a vote.

Run `scripts/fluxer-native/check-history.cjs` with isolated CalendarLab
DM pages, passing `{isolated: true}` for LabNorth and adding `linked: true`
for LabSouth. Match the Trial Kart catalogue ID to its Switch play record
and use the demo OpenVerse mapping. Verify both trophy pages and a return
to the first, the missing profile and the game setup view.

Run `scripts/fluxer-native/check-account.cjs` only with disposable stock
clients on the isolated lab instance. The synthetic sources give the
second account nine games with one gold trophy each and the first no
PS3 profile. Check pagination and rejection of an account selector.

### Private rewards overview

The optional `!account rewards` view requires the private account menu,
`REWARDS_URL` on the website, and the matching rewards summary route.
Use a new random `REWARDS_SUMMARY_KEY` of at least 32 characters on
the website and rewards service. No change to the stock client or
Fluxer server is needed after the account menu build. The website
selects the core ID from the authenticated link. No player-provided
account selector, core bearer or admin operation is involved.

The summary credential can read any wallet's summary. Restrict it to
these two services and keep the route private. Disable the setting and
restart both services to remove access. Each read checks the returned
account, rejects redirects and rechecks eligibility. Only point counts
and mission information are rendered in the player's DM. Without the optional claim key, claims, shop
purchases and changes to equipment still need an OpenPak session.

To add 🎁 Rewards in the home menu, enable `FLUXER_REWARD_ACTIONS`
as a JSON boolean alongside `FLUXER_HOME_ACTIONS` and use the same
Pakka account for the report and account bots. Restart the matching
Fluxer and website builds. The menu is off by default. Removing the
menu flag hides the shortcut. Remove the service credentials to disable
the underlying operations, including typed commands.

The guided menu lists eight missions per page. Where claims are enabled,
a numbered reaction opens a private review. Only ✅ on that review
submits the server-provided offer. ↩️ requests a fresh list. The code
stays server-side in this flow. Changing accounts, starting another
menu or letting the offer expire invalidates confirmation.

Run `scripts/fluxer-native/check-missions.cjs` in isolated CalendarLab
DMs with `{isolated: true}` for LabNorth and add `earned: true` for
LabSouth. Seed the latter with 27 points, 42 earned and an unclaimed
three-point first-online mission. This check issues a real claim against
the disposable rewards database.

Use `scripts/fluxer-native/check-rewards.cjs` only with two isolated
stock clients, the synthetic linked accounts and a disposable rewards
database. Check an existing wallet and a second account with no wallet.

### Confirming a mission from Fluxer

With summaries enabled, set `REWARDS_CLAIM_KEY` to a separate random
secret of at least 32 characters on the website and rewards service.
Restart both matching builds. Holders of both service keys can claim
earned rewards for any account. Keep them out of clients, Fluxer and
Pakka configuration. Remove the claim key on both services and restart
to return to read-only summaries.

For each eligible mission in the typed command flow, the website displays the rewards service's
five-minute confirmation command. Only a fresh message from an eligible
linked player in the private bot conversation can submit it. The bridge
resolves the sender again. Claims use the existing rewards transaction
and opt-in badge activity. Confirmations remain in DM history but are
account-bound and cannot pay twice. After any uncertain response, read
the summary again. Purchases and equipment changes still require a
core session. Run the isolated rewards client check with its fourth
argument set to true and a synthetic completed first-online mission
on the second account to exercise the success, wrong-user and replay
paths. Never run this fixture against real accounts.
