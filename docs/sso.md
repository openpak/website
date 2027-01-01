# Sign-in for openpak.org subdomains (SSO)

The website's session cookie is host-only, so `splat.openpak.org`, `kart.openpak.org`,
`maker.openpak.org`, `smash.openpak.org`, `crossing.openpak.org`, `verse.openpak.org` and `rewards.openpak.org` cannot see it. They sign people in through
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
| OpenSmash | `opensmash` | `SSO_CLIENT_OPENSMASH_SECRET` | `https://smash.openpak.org` |
| OpenCrossing | `opencrossing` | `SSO_CLIENT_OPENCROSSING_SECRET` | `https://crossing.openpak.org` |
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
| `FLUXER_OIDC_AVATAR` | Set to `1` with the OpenPak Community adapter to share profile pictures across OpenPak and Community |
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

## Developer workspace

The optional [developer workspace](developers.md) redeems single-use codes in the website process with a fixed callback and PKCE. Its separate grant list controls access.

## Community account enrollment

Community reuses OpenPak sign-in. Keep the existing issuer, subject key,
client ID and callback. On Fluxer enable SSO enforcement and automatic
provisioning with username identity, closed registration, one community and
no email-domain filter. Preserve the PostgreSQL data, objects and
`openpak/state.json` together. Keep the retired route in place until the
checks below pass. Do not reuse the separate Companion chat listener.

The opt-in directory reads all pages of active OpenPak accounts when
`COMMUNITY_OPEN_ENROLLMENT=1` and the Community chat configuration is present.
The same active account, handle, age and supervision rules apply at sign-in
and enrollment. A failed policy lookup aborts the snapshot. No password,
email, birthday, account ID or friend graph is returned by the enrollment
socket. The worker rechecks each handle, matches by issuer and pairwise
subject and never uses names to claim an existing account. It preserves
independent friendships, messages and channels. A confirmed denial revokes
sessions and push subscriptions before checking guild membership. The
worker attempts to close live connections even if session cleanup fails.
A failed membership lookup leaves removal pending for the next directory
pass. A missing row alone cannot trigger revocation. Removing membership
does not erase Fluxer messages, profile data or attachments. Existing bans
and voluntary departures prevent automatic rejoining.
User sessions and user-owned keys require exactly one linked OpenPak identity.
Check administrative access with a linked operator before reopening.

1. Run `go run ./cmd/fluxer-audit` in the website service environment for
   aggregate coverage. With `--compare`, pipe one existing OpenPak issuer
   subject per line on stdin within the trusted host. Never log the input.
   Check unmatched records before proceeding. A changed subject key can
   produce duplicate profiles.
   Pipe the private enrollment state into `--review` on the same host to
   recheck sealed references. Unknown decisions return a nonzero exit code.
2. Set `COMMUNITY_FLUXER_SOCKET_DIR` to an absolute private directory with
   mode 0700 shared only with the trusted API under the same UID. The website
   creates `directory.sock` with mode 0600. The socket accepts POST requests
   for the directory, member recheck and access decision. Never proxy it.
   The adapter also uses this Unix socket for POST /oidc/token and GET
   /oidc/jwks and /oidc/userinfo. Deploy the website first. These routes
   reuse the public provider's grant store and session checks. The browser
   still uses HTTPS on openpak.org for sign-in and consent. Configure the
   canonical OpenPak endpoints explicitly. Other providers fail closed.
   The older pilot setting alone does not enable this listener.
3. Build the server adapter against the official 2026.1215.203449 API files
   with the commands below. The script checks both input hashes. Package
   the two outputs in place of their respective originals in the server
   image. Ship corresponding source with the modified server. Mount a read-only JSON object at
   `/etc/fluxer/openpak-native.json`. The bundled supervisor filters custom
   environment variables. Set the JSON key `FLUXER_NATIVE_SOCKET` with the socket path inside the API container and
   `FLUXER_NATIVE_STATE` with the restored private state file. Keep backups.
4. Verify the one-minute member check reports zero failures. Exercise a
   returning account, a new eligible account, denial, restored eligibility,
   private DMs and staff-only channels on a disposable instance. Check web,
   mobile callback and gateway access before enabling public routing.
   To roll back, close ingress first and stop the worker. Disabling the
   adapter also disables session rechecks.

```sh
d=/opt/fluxer/current/api/dist
python3 scripts/fluxer-native/build.py "$d/chunk-SDOHEAL7.js" api.mjs "$d/AppEntrypoint.js" main.mjs "$d/chunk-YG7LXH5Q.js" send.mjs
node --check api.mjs
node --check main.mjs
node --check send.mjs
node scripts/fluxer-native/check-dm-retry.mjs api.mjs send.mjs
node scripts/fluxer-native/check-entry.mjs main.mjs
node scripts/fluxer-native/check-mobile.mjs api.mjs
node --test scripts/fluxer-native/*.test.mjs
```

### Isolated enrollment test

Use a disposable restored volume and a container with `--network none`.
Mount `scripts/fluxer-native/check-enrollment.mjs` as `/check.mjs`.
For this fixture only, set both the read-only configuration and the
container environment to use `/run/fluxer/test-directory.sock` and
`/run/fluxer/test-enrollment.json` for the socket and state respectively.
Never point this fixture at the saved enrollment state. Start the fixture
as the Fluxer user with `node /check.mjs` and start an SSO request to
initialize the service. Confirm the synthetic member has no assigned roles.

Create `/run/fluxer/test-denied` inside the container. After the next
directory check, confirm the test entry is denied and revoked, its guild
membership is absent and its identity remains. Remove the marker and wait
for another check. Verify the same identity rejoins without privileged
roles or duplicate accounts. Compare message and relationship counts
at each stage. Destroy the disposable container and volume after testing.

### Restricted Community deployment

The website image includes `/app/fluxer-audit`. Set
`COMMUNITY_FLUXER_AUDIENCE=test:<account-id>,<account-id>` using immutable
OpenPak account IDs without spaces. The bridge requires an explicit audience.
Malformed or empty settings fail startup. Set `all` for automatic enrollment after
verifying existing account links. Keep ingress closed during reconciliation.
This switch is independent of Companion. It narrows existing policy and
cannot admit a suspended, supervised or otherwise ineligible player.

The adapter starts reconciliation at API initialization. Each pass uses a
fresh service context and cache. The next pass begins 60 seconds after
the previous pass finishes, including after a directory outage. Each pass
checks missing accounts for revocation first. Newly eligible and reinstated
members are checked before routine membership refreshes. Both groups retain
directory order and use the same live eligibility, identity and ban checks.
A failed join is retried on the next pass if still eligible. Check the
aggregate member and failure counts after a cold start without opening
the login page. Compare the active subjects against a current directory
snapshot before enabling ingress.

Mobile and web requests must return the client binding from the matching
sign-in start. Both enforce a linked account’s second factor if configured.
Older mobile builds that omit the binding must be updated.

The website second-factor form carries the validated return destination
through **Start again**. The login form applies the same destination checks
again. Neither the challenge nor the submitted authenticator or recovery
code is part of the restart link. Restarting repeats password verification
and keeps the original authorization request, including state and PKCE.
It does not extend the lifetime of the client request or invalidate a prior
challenge. If the client request expires, restart in Community.
Run `GOWORK=off go test ./internal/pages -run 'TestOIDCSessionAndEligibility|TestSecondFactorRestart'`
to check recovery through consent and token exchange with a simulated account service.

The same filter applies to consent, token exchange, profile resolution,
directory results, enrollment checks and session access. The private
`/access` response `excluded` blocks access but does not remove a membership.
Stop the staging API and gateway before changing audiences so existing
connections cannot survive a change. Restrict ingress at the network layer
as well. Start with a restored volume and invalidate old sessions on the
copy before allowing testers in. Keep outgoing mail, push and bot publication
disabled on staging. Never connect two servers to the same data volume.

The **Community server** workflow on main checks the arm64 image against
the recovered upstream release and tests the adapter. Run it with publication
disabled first. The publish option writes `ghcr.io/openpak/website-fluxer:latest`
and a short SHA tag. The source inputs are
[Fluxer](https://github.com/fluxerapp/fluxer/tree/3679864de7b730b0ef817b724249260006128897)
and the adapter in `scripts/fluxer-native`. Retain the matching revisions.

The browser build uses a separate [pinned Fluxer source tree](https://github.com/fluxerapp/fluxer/tree/a53b83280dd9b1d233504110477bef3e9e721511).
From this checkout, run `bash scripts/fluxer-native/client/build.sh /path/to/clean/fluxer YYYY.MMDD.HHMMSS`
with a numeric UTC version, Node 24, pnpm 11.27.0, rustup, Clang and
wasm-bindgen 0.2.130. The command modifies the disposable checkout.
Copy the contents of its `fluxer_app/dist` into
`scripts/fluxer-native/community-web` before building the server image.
The workflow transfers this output from Linux x64 to the arm64 packaging job.
Only the web files change in the pinned server. Old hashed assets remain
available for existing tabs. Reload the installed web app to receive an update.
The source changes under `client/tool/fluxer-views` match the Community
desktop export. Review them together on every rebase. Calendar and Games
use permission-checked forum channels and keep Discussions available.
Calendar grids up to 36rem wide reserve one dot per date and show it only
when the active game filter matches at least one event. The date button
announces the filtered count. Wider grids show up to two event rows.
The Games detail dialog opens OpenMaker browse and search links only for
the matching platform and catalogue ID. Switch 10 maps to smm2 and Wii U
1014 to smm1. Only Wii U offers a separate browse-only archive.
Search parameters are encoded locally before opening a link.
The image sets `FLUXER_CSP_EXTRA_CONNECT_SRC` for the public titles, status
and calendar feeds. Keep the three exact HTTPS paths when overriding this
setting. Check the served `connect-src` directive after deployment.

The example Quadlet in `scripts/fluxer-native/deploy` has no port publishing
or automatic startup. Prepare the named staging volume from a verified
backup first. Under `~/openpak/community`, install the supplied `native.json`,
a private server environment file and an owner-only `bridge` directory.
Mount the same directory read-write at `/run/openpak` in the website service,
set `COMMUNITY_FLUXER_SOCKET_DIR=/run/openpak` and map both processes to
UID 65532. The API mounts the directory read-only. Verify gateway and
sign-in checks on the internal service before configuring any test ingress.

### Web app on iPhone

Use `https://community.openpak.org/install` to add Community before signing
in. This GET/HEAD page runs behind the same Community host and access checks.
It links the live manifest without starting SSO or carrying query parameters
into the app. Check that the page remains on Community until the player
chooses Open Community. The manifest still starts at `/app`.


On an isolated restore of the documented version, run
`psql -v isolated_restore=yes -f scripts/fluxer-native/deploy/prepare-staging.sql`
with the private database connection. The transaction requires exactly one
public configuration row and one SSO enforcement row. It updates the product
name, icon, favicon, theme and sign-in requirement, preserving other fields.
Restart the isolated instance. Verify the web manifest at `/manifest.json`
and Apple home screen metadata both report OpenPak Community. Check that
`/app` opens in standalone mode and that the icon loads before inviting
testers. The navy and teal icon matches the Android Community launcher. Render it with
`rsvg-convert -w 512 -h 512 web/static/clients/openpak-community.svg >web/static/clients/openpak-community.png`.

### Community launch destination

The installed app keeps its existing manifest ID and starts at `/app`.
Plain visits to `/` and `/app` route to the official Updates channel.
Signed-out visits use the same path as the local sign-in return destination.
The fixed path in `scripts/fluxer-native/client/tool/fluxer-views/community.ts` must match the
Android client's Community guild and Updates IDs. Confirm membership and
channel visibility on the restored server before deployment. No grant
is made by the redirect. URLs with a query string or a fragment and all
other routes retain Fluxer routing.

On gateway close 4004, the installed web client preserves a numeric
`/channels/@me/<id>` path only when Fluxer invalidates the active session.
It captures the path before async account cleanup and passes it through
the ordinary login redirect without the query or fragment. The server
still enforces channel access after OpenPak consent. Verify a cold start
with an expired session and an explicit logout separately. Logout must
return to plain `/login` without carrying a conversation destination.

The installed web app marks original, delivered Updates from the configured
Pakka bot with a checkmarked OpenPak label and the bundled website avatar.
Every Updates message starts a new header. Keep the publisher ID in
`client/tool/fluxer-views/community.ts` aligned with the restored bot account.
The workflow copies `web/static/pakka.png` into the build context.
Run `node scripts/fluxer-native/client/tool/fluxer-views/check-community.cjs /path/to/patched/fluxer`
to check identity exclusions, routing and login targets. Keep
the server posting restriction in place independently of this visual label.

Verify the emitted router against the pinned image at build time. Test
the installed web app, a direct message link and device approval separately
in a fresh browser profile. A previous service worker may need an update
before the new launch destination takes effect.

### Android callback compatibility

Deploy the Community client and server adapter together. OpenPak still
returns to `https://community.openpak.org/auth/sso/callback`. For mobile
state the web client forwards the response to
`org.openpak.community://auth/sso/callback`. Earlier test clients using
the stock Fluxer scheme must be updated. The app checks state and supplies
the client binding on exchange. The custom scheme alone does not establish
the caller's identity.

The source build sets the callback before bundling. After the worker build,
`client/verify.mjs` records its final digest, checks module hashes, page and
worker integrity, and creates Brotli variants. It checks the resulting files
again inside the image build. The older chunk transforms remain reference
fixtures for the previous release. Run
`node check-mobile.mjs api.mjs` to verify the generated API accepts the
dedicated callback and rejects the shared scheme.

### Community profile pictures

With picture sharing enabled, the approval page explains that both profiles
use the same picture. UserInfo can include `openpak_avatar_png` (up to
300 KiB before encoding) for an empty profile after subject verification.
The ID token never carries image data.

After each directory refresh the adapter checks a rotating batch of up to
128 eligible members, starting no new checks after 15 seconds. After
one regular check, up to eight places in the same batch go to newly
enrolled or reinstated members. Spare places in those eight go to
eligible members missing either picture hash. A separate
`pictureRetryAfter` cursor resumes after the last attempted retry, including
after a restart. Next, the private `/directory` reply can prioritize
`recentPictures`, a list of eligible subjects drawn from the 20 most
recent avatar records updated in the last hour. No media timestamps
or account IDs are included. A missing hint, unavailable metadata or a
burst beyond this limit leaves the ordinary rotation in place. These
checks use the same batch and time limits and advance neither cursor.
The adapter filters by current membership and the website rechecks
eligibility on each picture request. Each subject is checked at most once
per batch. Priority checks do not advance the regular rotation. The adapter
saves the last checked subject as `pictureAfter` in its existing private
state alongside the image hashes. A restart resumes at the next subject in
sort order, wrapping at the end. Failed refreshes of previously imported
pictures remain on the regular rotation. Only current directory members are considered. The private
`/picture` route supplies the OpenPak picture or the player's existing
OpenPak preset. For a reset the adapter requests the account preset before
preparing the replacement asset, so the profile never falls back to a blank
Community avatar. OpenPak is authoritative on initial sync, including for
members with an existing Community avatar. Back up existing assets and
profile references before enabling synchronization. The adapter tracks
the source digest and destination hash to avoid repeated writes.

Authenticated self-edits use the private `/set-picture` route for PNG or
JPEG uploads and reset to the account preset. The website checks eligibility
and upload limits. Bot and server-specific pictures stay separate. Per-player
serialization in the adapter keeps an older import from replacing a concurrent
Community edit. If a refresh fails, the next pass retries it.

Run `node --test provider.test.mjs` in `scripts/fluxer-native`. On a disposable
account verify preset import, changes from both clients, reset and denied
access after loss of eligibility.

### Community message report evidence

The Community image restricts authenticated POST /api/v1/reports/message
to the selected message for channels without a guild ID. Fluxer still
checks membership and preserves the selected message's own attachments
and reporter metadata. Guild reports retain the upstream context window.
This change applies to new reports and does not rewrite existing cases.

Run node check-report.mjs against the generated API module from build.py.
The image build checks that neither preceding nor following messages are
read for DMs. Before opening access, exercise a report on a disposable
server and verify message_context in iar_submissions contains one entry
matching reported_message_id. Include a third account denied access to
the conversation. Verify moderator delivery independently of the receipt.

### Pending message reports during an outage

On the pinned Fluxer schema run
`psql -X -f scripts/fluxer-native/deploy/report-queue.sql` as the owner of
`public.fluxer_kv`. The view reads pending message submissions only. Give a
dedicated reviewer role schema USAGE and SELECT on the view only. Check
inherited permissions including PUBLIC before granting membership. Keep
the database private. Never distribute the server database credentials.

```sql
SELECT * FROM public.openpak_pending_message_reports
ORDER BY CASE queue WHEN 'urgent' THEN 0 WHEN 'review' THEN 1 ELSE 2 END,
         first_report_id;
```

The lowest pending receipt identifies the group for this snapshot. It
can change after resolution. Look up evidence only through separately
authorized moderation tools. Matching channel, message and author IDs
group submissions together. Incomplete targets stay separate. Safety,
violence and doxxing reports take precedence. Review uncertain reports
before routine spam. These priorities reflect submitted reasons only.
All decisions require staff review. The view sends nothing to Pakka
and makes no changes to cases or player accounts.

Run `scripts/fluxer-native/check-queue.sh -d DATABASE` against a fresh
disposable PostgreSQL cluster only. The test creates a role and tables.
Discard the cluster afterwards.

### Fluxer reviewer authorization

Install the Pakka version with the separate internal GET /v1/staff/reports
endpoint. Use the existing server-side ticket bridge. The website exposes
POST /api/v1/me/community/staff/reports with a dedicated two-step OpenPak Staff bearer session.
It checks eligibility and asks the Fluxer API before fetching summaries
and again before returning them. There is no fallback to legacy roles.
A missing permission check returns 403. An unavailable queue returns 503.

Leave both settings absent until role and channel permissions are verified.
In the mounted native JSON add a reviewers object with roles (an array of
one to ten human moderator role IDs), logs and moderation (distinct text
channel IDs). Use decimal strings. The configured server must have an
explicit everyone View Channel denial in each channel. Reviewers need
view, history and channel management on both. Individual denials apply
even when the gateway otherwise grants access.

Mount a dedicated empty directory owned by the Fluxer process, mode 0700,
at /run/openpak-review. Mount it read-only for the website using the same
mapped UID and set COMMUNITY_FLUXER_REVIEW_SOCKET to the absolute path of
review.sock inside that directory. Never share the directory with clients.
After an unclean shutdown check for a stale socket before restarting.
Verify positive and negative access using isolated accounts. Repeat after
revoking each grant and after disconnecting the socket. No report contents
or reporter identities should be visible in either staff feed.

### Persistent Community routing

The dedicated website listener still uses `RETIRED_COMMUNITY_ADDR`.
Leave all route and test variables unset to keep the documentation
redirect and HTTP 410 responses. Persistent mode is separate from the
two-hour device preview. Never mount the preview socket for this mode.

1. Require OpenPak SSO on the restored instance. Verify enrollment,
   restricted accounts, backups and private channel permissions before
   routing traffic. Keep the listener accessible only through a trusted
   edge that overwrites visitor headers. Set `WEBSITE_TRUSTED_PROXIES`
   to the actual peer ranges and disable shared caching.
2. Share a dedicated empty directory at `/run/openpak-community`.
   Use mode 0700 with the Fluxer UID as owner. Map the website to the
   same UID and mount the directory read-only there. Never expose the
   database, directory service, staff sockets or Switch alert socket.
3. Set `"communityIngress": true` in the mounted native JSON and restart
   Fluxer. At startup the adapter binds `http.sock` and relays to the
   bundled frontend at 127.0.0.1 port 8080. Verify discovery over the
   socket before enabling a website route. A permission error, live
   listener or unexpected file must be investigated before proceeding.
4. Clear `COMMUNITY_TEST_IP` and `COMMUNITY_TEST_UNTIL`. Set
   `COMMUNITY_ROUTE=private` and `COMMUNITY_ROUTE_IP` to one canonical
   public IPv4 or IPv6 address. Restart the website. Every device behind
   that address shares access until rollback. Verify discovery returns
   200 there and 410 from elsewhere. Verify the gateway, consent return,
   DM privacy, revocation and reconnection after restarting each service.
5. For an approved public launch only, remove `COMMUNITY_ROUTE_IP` and
   change `COMMUNITY_ROUTE` to `public`. Restart the website and repeat
   the authenticated checks. Omitted or conflicting settings keep the
   route retired. A configured route without its socket returns 503.
6. To roll back, clear both route and both test settings and restart the
   website to disconnect upgraded sessions. Confirm discovery returns
   410 from both networks. Disable `communityIngress` and restart Fluxer
   before removing the socket mounts. Leave account and message data intact.

### Temporary Community device tests

The retired listener (`RETIRED_COMMUNITY_ADDR`) normally redirects the
home page to documentation and returns 410 elsewhere. For a test on
`community.openpak.org`, configure both variables on the website service
and restart it.

- `COMMUNITY_TEST_IP` accepts a single public address. Use a dedicated
  connection. Every device behind that NAT can reach the test server.
- `COMMUNITY_TEST_UNTIL` accepts an RFC3339 UTC timestamp up to two hours
  from startup. Invalid, missing or expired settings keep the old behavior.

Use a trusted Cloudflare path with caching disabled. Restrict the listener
to your own proxy, configure `WEBSITE_TRUSTED_PROXIES` for the actual peer,
and ensure the edge overwrites incoming client address headers. The
Cloudflare visitor address and the website's resolved address must both
match. Keep OpenPak SSO enforced. Never use address matching as account
authorization.

Mount a dedicated directory containing only the private Fluxer HTTP socket
at `/run/fluxer-preview` read-only in the website container. Give the
website UID permission to connect to `http.sock`. Never mount the database
or reuse the directory service socket. Stop the socket relay at expiry.
Missing upstream connectivity returns 503 for admitted clients. Responses
are marked private and non-cacheable. The deadline covers upgraded gateway
connections too.

Check discovery, sign-in, callback and gateway from the test network and
confirm 410 on discovery from a different network. Remove both variables,
the temporary mount and the relay after testing. Recheck discovery and
the root documentation redirect. Do not enable a shared cache or publish
the restored instance during testing.

### Optional Switch DM alerts

The Fluxer adapter defaults to disabled. To test, set the boolean
`switchAlerts` in the native configuration and provide an empty
`/run/openpak-switch` directory owned by the Fluxer UID with mode 0700.
Share only this directory with the console server using the same mapped
UID. Give the console server read-only mount access to `alerts.sock`.
Do not expose the socket to the website router, browsers or a public proxy.
Use a dedicated directory and a single Fluxer writer. After an abrupt stop,
the API can reclaim an unchanged socket owned by its UID if the connection
is refused. An active listener, a symlink, a regular file or an ambiguous
probe failure leaves alerts disabled. Stop the old API before restarting.

After explicit opt-in, POST to `/api/v1/users/@me/openpak/switch-alerts`
with a current user session, `X-OpenPak-Alerts: enable` and
`X-OpenPak-Installation-SHA256` containing the lowercase hex SHA-256 digest
of the installation secret's ASCII hex representation. Use `disable`
with the same digest for revocation. Success returns 204. Limit eight
active registrations per player. Enabling again rotates the grant and
cleans up obsolete session registrations. Store only digests, the issuer
subject and the grant ID in the adapter state.

The private console lookup posts `account` and `installation_sha256` as
JSON to `/v1/switch/snapshot`. The bridge checks the pair against the
fresh directory and current eligibility over the private `/switch-match`
route. The adapter checks membership and the approving session on each
poll. Successful responses use a 32-digit hex grant ID, 16-digit hex DM
high-water mark and one notification bit separated by colons. Omit alerts
on errors or absent grants. No message text or sender leaves Fluxer.

This is a best-effort alert for new unread one-to-one messages from
friends. It samples the newest message in each open DM. A reply before
the next poll can supersede an incoming alert. Muting, blocking or reading
before the poll suppresses alerts. A new grant or server restart seeds
silently. Clients must use the conversation history for reliable catch-up.

### HOME Chat alerts

Enable switchLogin and switchAlerts. Deploy the website before the
Community server and the updated Switch backend before the console module.
The standalone applet keeps its separate session and consent flow.

For HOME, the device-token poll supplies the authenticated account and
installation and live link digests to /v1/switch/home over the private
socket. The private /switch-playing bridge verifies the current active
Switch link digest, fresh directory and eligibility. No browser setup or
saved browser session is required. Each installation and link has an
independent volatile cursor (4096 entries, oldest evicted first). First
poll, restart and relink seed silently. The console checks the player
again before showing a notification.

Only preview-capable HOME requests set preview to the string 1. For a
new eligible unread friend DM or shared channel post, return JSON with signal, name, text and
avatar (16 hex digits from the sender's active Switch link, zero if
unavailable). The private /switch-avatar request checks both players and
their relationship. Keep payloads out of logs. Other polls retain the
51-byte signal or no result. Test with two profiles, a read during polling,
a mute, a block and a link change. The sender's picture depends on the
firmware avatar cache.

The Community process keeps the 32 most recent shared channel sends in
memory as channel ID, message ID and sequence. A restart clears the list.
Only fresh sends to the eight shared text channels qualify. Check parity
with `node scripts/check-chat-rooms.mjs`. Preview polls read up to 25 recent
messages per candidate channel as the recipient, checking visibility, read
state, membership, blocks and OpenPak eligibility. Friendship is required
for DM alerts only. Channel text starts with the channel name.

Resolve notification level from the channel, category, guild settings and
guild default in that order. Only mentions and muted conversations require
an explicit mention of the recipient. Role and everyone mentions do not
qualify for that exception. Nothing, silent sends and per-DM or channel
mutes still apply in their respective scopes. Switch HOME/in-game alerts
are enabled by default and ignore global desktop/mobile Do Not Disturb
status; each Switch profile can toggle notifications on or off for its own
Switch link from HOME Chat via `POST /users/@me/openpak/switch-home-alerts`
without affecting other Switch profiles or other devices. Toggling off
advances the cursor silently so messages sent while muted are not replayed
when re-enabled. HOME Chat also reads `GET /users/@me/openpak/read-states`
to display per-DM, per-channel and cross-tab unread dots and clears them
on `/ack`. Its default styling uses OpenPak's light/dark console palette,
and `/switch-login` returns the signed-in account's equipped Rewards
`openpak-theme/1` tokens when present so HOME Chat matches the account's
active OpenPak theme (failing soft to the default palette).
Each poll returns at most one alert, preferring a friend DM. Bursts can
coalesce. Roll out the Community image and restart the service. No new
console setup is needed for existing preview clients.

### Switch profile resume

Deploy the Switch account service and website before enabling
`"switchResume": true` in the mounted Fluxer native JSON. Restart Fluxer.
Keep native state and backups private. Never log request bodies, session
credentials or the returned key. With the option off, resume returns 404.

After OpenPak sign-in, POST /api/v1/users/@me/openpak/switch-resume binds
the approved session to a random installation secret and a current Switch
profile. POST /api/v1/auth/openpak/switch-resume releases the same key only
for that installation, live session, eligible member and unchanged link.
Both take JSON with installation (64 lowercase hex characters) and proof
(a current console ID token). The private /switch-profile socket request
checks the actor against the Switch service. No new session is issued.
Verify another player cannot resume it, then revoke the original session
and check that the same installation is refused. Keep passphrase saves
available for shared devices.

### Linked Switch sign-in

When the private directory socket is enabled, website startup runs a
single background directory check with a 90-second deadline. Look for
`Community directory ready` before testing a linked player. A failed
check publishes no partial index. The regular Fluxer sync retries the
read and remains responsible for creating memberships. The website
does not restore membership from disk or skip live policy checks.

After deploying the scoped Switch device-login issuer and the website,
set `"switchLogin": true` in the mounted native JSON and restart Fluxer.
Keep this off with an older identity resolver. The applet posts a current
signed console proof to /api/v1/auth/openpak/switch-login. The private
/switch-login request derives the pairwise subject from the live link.
Never accept a player name, account number or caller-selected subject.
The server requires an enrolled, eligible OpenPak identity, active guild
membership and no pending second factor. A valid device login gets a
normal SSO session. The applet closes that session on exit. Never record
proofs, request bodies or session tokens. Test an unlinked player, a
revoked link and a different player on the same console.

Community console sign-in logs a fixed refusal stage on the server while
keeping the public 403 response empty. Directory covers profile verification
and eligibility. Identity, access, membership and account name subsequent
checks. Second-factor requires interactive sign-in. Never log player proofs,
subjects, account IDs, response bodies or codes when diagnosing a refusal.

The website records a fixed stage for refused Switch checks. `profile`
means the adapter did not return both identifiers. `stale` indicates an
expired directory snapshot. `binding` indicates a saved session mismatch.
For an absent login entry, check `audience`, `account`, `handle`, `birthday`
(missing), `age` (invalid or below minimum) and `supervision` before
investigating directory sync. Only an eligible account missing from the
snapshot reports `enrollment`. A later policy denial reports `eligibility`.
The live check never grants access without enrollment. `policy-unavailable` means the live check failed. All branches
return the same empty 403. Check service health before asking a player to retry.

For a refused Switch sign-in, correlate the fixed stage with the website
verification log. The Community handler records the active step even when
a service throws a 403. A session creation refusal is distinct from a
directory failure. No rejection starts a new session through a fallback.

With Node.js installed, run `go test -race ./internal/sso -run TestSwitchTransport -v`.
This exercises the JS sign-in handler, private Unix socket, Go directory and
HTTP adapter with a synthetic profile verifier and Fluxer account. Check
that the selected player succeeds, an unknown proof fails and a missing
guild membership prevents login. Hardware verification is still necessary.

### Companion alerts for Community DMs

Deploy the patched API and send service together. The API signals Companion
only when the send service explicitly confirms fresh recipient delivery.
A cached nonce returns the existing message without a second signal.
A suppressed send never signals. The stock nonce cache has a five-minute
TTL in this build. This is a retry window, not a permanent guarantee.
Never mix an older send module with this API. Missing delivery status
silences Companion alerts. The Switch reads the latest message ID separately.


The private directory response advertises `companionAlerts` when the
Companion bridge is connected. Foreground alerts work without FCM.
The server adapter checks
new one-to-one sends against the same friend, unread, block and mute rules
as Switch, except that Companion never overrides a mute for direct mentions.
Outside that HOME exception, a timed mute on private messages or an individual
chat must have ended by the message creation time and the alert check.
Use Fluxer’s snowflakeToDate on the message ID to avoid late alerts
when a Switch poll spans the deadline. Missing or invalid expiry on a muted
entry suppresses delivery. Explicitly disabled notifications still take
precedence. Run `node --test scripts/fluxer-native/switch-alerts.test.mjs`
for both paths. Companion checks recipient eligibility again after loading the message.
The adapter checks up to 32 recipients concurrently. For each recipient it
checks one send and holds up to eight pending conversations in memory by
ID, keeping the latest message ID per pending conversation. It checks at
most nine candidates per burst. If a chat is muted, read, blocked or
unavailable, the next candidate gets fresh settings and eligibility checks.
The first eligible message triggers one generic signal. A lost response
does not repeat the signal. Excess work is dropped. Delivery is best effort
and a failure does not interrupt sending a DM. Run
`node --test scripts/fluxer-native/switch-alerts.test.mjs` to exercise
simultaneous sends, deduplication and recovery.

Only the private Unix socket accepts POST `/companion-alert` with the
recipient's OpenPak subject in `actor`. The bridge resolves a fresh
directory entry, checks eligibility, then signals the recipient's live sessions.
Only sockets opened with `?community_alerts=1` receive `community-dm`
after a fresh session and Community eligibility check. This event carries
no message data and is never replayed. With the website FCM sender
configured, registered devices can also get a generic `community_dm`
notification. No peer, chat ID, link
or message text travels to the phone provider. Switch alert registration
and Companion push registration remain independent.

### Shared direct messages

Pair the website with the matching Community API before enabling the
mobile inbox. Community ingress also binds `/run/openpak-community/dms.sock`
in the private 0700 directory. Only the website and Community process may
access it. Never forward this socket through the public proxy. The website
uses POST `/v1/dms` internally with pairwise subjects derived from OpenPak
account IDs. The mobile bearer session supplies the actor. No client can
supply an author, channel ID or Community session.

GET `/api/v1/me/community/dms` lists existing friend threads. GET
`/api/v1/me/community/dms/{peer}` returns up to 30 messages. Use the oldest
decimal string ID as `before` for the preceding page. POST text and a nonce
to the same path to send. POST a visible message ID as `through` to
`/api/v1/me/community/dms/{peer}/read` to acknowledge it. The adapter checks
current enrollment, membership, Community friendship and blocks. The website
also enforces the OpenPak messaging policy in both directions. Accounts
requiring an additional Community sign-in factor cannot use the adapter.
On the first send by a newly enrolled user, the adapter runs the stock
session-start lifecycle after validating the account and pair. No previous
desktop sign-in is required. There is no history import or dual write to
`/me/chat`. A timeout can leave
delivery uncertain. Refresh the conversation before retrying.

### Community Android app links

The Community listener owns `/.well-known/assetlinks.json`. GET returns
an empty JSON array after the normal host and visitor checks. This prevents
the upstream client bundle from granting Android link handling on the
OpenPak domain. HEAD has no body. Keep this empty until the release
signing certificate for `org.openpak.community` has been verified for
the distribution channel. Never publish a debug fingerprint. Companion
can open the package directly without relying on website associations.

### Community erasure binding test

Leave `COMMUNITY_FLUXER_ERASURE` unset and `erasureBinding` off in production.
The opt-in receiver only records the account binding and revokes Switch
installation grants. It never issues a completion receipt. Account deletion
will remain pending. Use disposable storage, synthetic identities and a
single trusted issuer with a stable subject key.

Run `go test -count=1 -v ./internal/erasure -run TestFluxerPendingReceiver`
with Node installed to test the Go finaliser and Node receiver together.
Run `node --test erasure.test.mjs` from `scripts/fluxer-native` to check
conflicts, concurrent retries, restart and failed persistence.

For a separate isolated deployment, keep the existing sign-in directory
read-only in the Fluxer container. Mount a second private directory (0700)
at `/run/openpak-erasure` writable by the Fluxer UID. Set `erasureBinding`
to true in openpak-native.json. Mount the same directory read-only for the
website and set `COMMUNITY_FLUXER_ERASURE_DIR` to its absolute path.
After confirming the socket is ready, set `COMMUNITY_FLUXER_ERASURE=1`
on the test website with the directory and provider configured.

Only the account core's due-deletion queue triggers POST /v1/erase over
`erasure.sock` (0600). The text/plain body is the 43-byte pairwise subject.
The receiver checks both directions of the SSO link, previous revocation,
absent membership, empty session list and a fresh policy denial. A policy
change alone cannot queue a job. Resolve excluded accounts separately.
A successful binding stores the subject, issuer, user ID and bound phase
under `erasing` in the enrollment state. This prevents re-enrollment.
The same atomic save removes that subject's Switch resume and alert grants.

HTTP 202 means pending, including on retry. An unknown or conflicting
identity cannot progress. The client waits up to 15 seconds and requires
HTTP 200 with exactly `erased ` followed by the same subject without a
newline. A future cleanup worker must verify removal and persist a
repeatable receipt before returning success. Independent service steps
still run while the account waits for finalization.

Verify the binding also blocks interactive SSO. A fresh directory snapshot
may include the account again, or an earlier authorization may still be
in flight. Check the pending subject before processing claims, binding a
pending link, joining the guild and issuing a session. In the isolated
fixture, both web and mobile completion must return 403 for a bound
subject. Check that no session or membership was created in storage and
another player can still sign in. The existing session checks alone cannot
verify this property.
