# Staff and Discord pilot

The website serves Staff through the existing API. Enable the pilot first on a
test instance with PostgreSQL, Account and Community configured. Migration
`0042_staff_queue` adds `discord_reports`, `staff_acknowledgements` and
`tickets.staff_escalated` on normal database startup. The in-memory store
does not offer persistent queues.

## Switches

Staff routes and room restrictions default to off. The [Discord bridge](discord-link.md) has separate settings. Restart the website
after changing settings.

| Setting | Effect |
| --- | --- |
| `WEBSITE_STAFF_PILOT=true` | Enables Staff sign-in and queue routes. Keep existing administrative routes available for parity checks. |
| `WEBSITE_DISCORD_GUILD_ID` | Accept one server's decimal ID for report intake and review. Changing it hides previous reports without deleting them. |
| `WEBSITE_DISCORD_BRIDGE_KEY` | Dedicated random bearer secret of at least 32 bytes shared with the trusted bot. All bridge calls require a valid server ID. Only report intake and status require the Staff pilot. Restrict its network access to the bot. |
| `WEBSITE_DISCORD_REWARDS_ACTOR` | Optional authorized service account ID for Rewards balance reads. Omit it to disable this lookup. |
| `WEBSITE_COMMUNITY_ROOMS_READ_ONLY=true` | Independently reject new posts, likes, pins, lobby creation and joins forwarded through the website's Community command handler. History, downloads, safety actions, deletion and leaving remain subject to normal permissions. This switch does not disable direct messages, OpenVerse or direct access to other services. |

Keep secrets outside the client bundle and logs. Configure parental controls
before enabling personal lookups. Personal lookups fail closed if supervision is
unconfigured, unavailable or reports a supervised account.

## Staff API

Paths below are relative to `/api/v1`. POST JSON to `/staff/token` with
`email` and `password`. Use the 202 challenge and `code` at
`/staff/token/2fa`. Only the second step can return a Staff bearer (201).
Use it in the Authorization header for up to 30 days, or until 7 days of
inactivity (whichever comes first), before full two-step re-authentication
is required (matching the bound core session; bans, role revocation, and
2FA removal still take effect immediately). Sign out with `DELETE /token`.
Regular tokens cannot access the new workspace.
bearers cannot open live or voice subscriptions.

Every protected Staff request checks active status, two-factor enrolment,
Community eligibility and current role. `GET /staff/session` returns
`account_id`, `role` (admin, moderator or developer), `can_moderate`,
`can_manage_tickets` and `can_acknowledge`. The existing player, ticket and
log endpoints retain their own authorization rules.

| Resource | Access and actions |
| --- | --- |
| `GET /staff/reports`, `POST /staff/reports/{id}` | Admin or moderator. Up to 500 cases, active first. Assign, release, escalate, close or reopen. |
| `GET /staff/assignments`, `POST /staff/assignments/{id}` | Listed website administrators with ticket management permission. Assign, release or escalate an existing active ticket. Ticket status stays independent. |
| `GET /staff/acknowledgements`, `POST /staff/acknowledgements` | Services scope or admin scope plus website admin access. Submit a stable incident `key`. First actor and time persist across retries. Lists the latest 500. |
| `POST /staff/players` | Admin or moderator. Lists all OpenPak accounts (paginated via `after` cursor, enriched with ban and presence status) and searches by handle, display name, email, account ID, or linked console subject. |
| `POST /staff/violations` | Admin or moderator. Lists (`action: "list"`, `status: open\|resolved\|all`) and resolves (`action: "resolve"`, `id`, `resolution`) core OpenPak player violation reports (profanity, harassment, abuse, cheating). |
| `POST /staff/moderation` | Admin or moderator. Proxies Pakka's moderation review queue (`action: "list"`, `status: all\|open\|banned\|actioned\|closed`, enriched with linked OpenPak accounts) and executes audited case actions (`dismiss`, `warn`, `silence`, `kick`, `ban`, `reverse` / Discord unban). |

Use lowercase `action` and a `reason` of up to 1024 bytes. Escalate, close
and reopen require a reason. Assignment claims the case for the caller.
On 409 reload the queue before any further action. Even an administrator
must release an existing assignment before claiming another person's case.
Report reads are audited. Case updates and their audit entry commit together.
Closing a report never issues a sanction on either service.

For Staff sessions, the existing `POST /me/community` commands `remove`,
`dismiss`, `reverse` and `uphold` require a post ID and a private reason
of up to 1024 bytes. The website records the request before forwarding
and logs the returned HTTP status with the same reference. If the result
is missing, check the channel service's audit before any retry.

### Report inspection

`GET /staff/reports/{id}` requires a dedicated moderator or administrator
session. The server audits inspection before returning details. It uses
the stored Discord message author ID and configured guild. A current active
OAuth link must predate report intake. If absent or newer, the response
contains only `report`. The optional `subject` contains `account_id`, `handle`
and recent moderation `history` for that same account. An empty array means
no recent actions. Missing history means the lookup was unavailable. No
moderation action is taken from this view.

## Bot bridge

POST JSON to `/internal/discord/` with the dedicated bearer. Derive IDs from
verified Discord interactions. Use private replies only. Never accept a
user-supplied identity for a lookup.

- `reports` accepts decimal strings `guild_id`, `channel_id`, `message_id`,
  `reporter_id`, optional `subject_id` from the Discord message author, a non-empty `reason` (2048 bytes maximum) and
  `idempotency_key`. Send a reference without message contents or attachments.
  Identical retries return the same numeric `id`. A conflicting retry returns 409.
- `report-status` accepts `guild_id`, `reporter_id` and numeric `id`.
  It returns only the report ID and `status` (received, reviewing or closed).
  A different reporter or guild gets the same 404 as a missing report.
- `profile`, `support` and `rewards` accept `discord_id` for the invoking user. Active
  linked adults may receive recent play totals, active ticket status or balance.
  Reporting and checking progress require no account link.

Incident and idempotency keys allow 1–160 ASCII letters, digits, dots,
underscores, colons or hyphens.

## Verification and rollback

Run `GOWORK=off go test ./...`. To exercise SQL migrations, duplicate
delivery, concurrent claims and audit persistence, set
`WEBSITE_TEST_DATABASE_URL` to a disposable database and run
`GOWORK=off go test ./internal/store -run StaffQueue -count=1`. The database
tests truncate tables.

Before rollout, compare open case and ticket IDs, deny a regular bearer,
revoke a pilot role and check the next request, submit a duplicate report,
and verify status with a second reporter. Check that the archive switch
blocks posts from an older client while appeals and deletion still work.
On a mismatch stop delivery, remove the bridge key to pause intake, and
disable the Staff pilot to block Staff sessions. Keep the current website
binary through rollback so its Staff token checks remain in force. Restore
room writes independently if required. Preserve the additive schema and
reconcile by case ID before retrying any action.

## Suggestions

Migration 0044 adds a guild-scoped suggestion queue, weekly snapshots and
development tasks. Dedicated staff sessions can read GET /api/v1/staff/suggestions
and POST an id, revision, status and optional duplicate target to the same route.
A stale revision, a merge chain or promotion before acceptance returns 409.
Promoting a Planned or In Progress idea creates one task assigned to the
reviewer. Its status follows the suggestion. Decisions are audited in the same
transaction. The board is internal to Staff.

POST /internal/discord/suggestions uses the Discord bridge key and guild.
A post ID, title, initial status and thumbs-up total refresh the queue. No
message bodies or voter IDs are stored. Send only the guild to retrieve pending
decisions and freeze the five highest-voted open ideas on the first poll of
each UTC week. Acknowledge delivered revisions with guild, id and delivered.
The last status wins if a reviewer makes several changes between polls.

The Staff suggestions request schema and example are in [OpenAPI](../openapi/openapi.yaml) under `/staff/suggestions`.

## Staff workspace

With a dedicated Staff bearer, POST /api/v1/staff/presence renews a 90-second
in-memory heartbeat. GET /api/v1/staff/history/{account} requires moderation,
records an audit entry and matches only the current verified Discord link at
the time of a report (latest 500 guild reports). Up to 100 account tickets
are included only for administrators with live ticket access. Missing feeds
mean unavailable or unauthorized.

POST /api/v1/staff/alerts accepts an FCM token, tickets/reports flags, urgent
(escalations only), start/end minutes of local quiet time and offset in minutes
west of UTC. An empty object removes that session's subscription. Set
FCM_CREDENTIALS_FILE to enable delivery. Use the same Firebase project on
the device and provision APNs for iOS. The server polls every 30 seconds,
rechecks session and permissions, and sends a generic alert plus a case route.
Subscriptions live in process memory until session expiry, revocation or
restart. The first snapshot establishes a baseline. No historical replay.

The Staff ticket draft response keeps staff_summary separate from result. Only result belongs in the editable player reply.

## Public ticket sender and manual handoff

Every public ticket reply defaults to **Pakka** (`action: "reply"`). Claiming, assigning, escalating (`staff_escalated`), drafting or opening a T3 Code thread never changes public identity. Only an explicit `action: "handoff_human"` (audited in `admin_audit`) switches a ticket to the authenticated staff member's handle for `action: "personal_reply"`. Returning to Pakka (`action: "handoff_pakka"`) restores the default. Clients may supply `expected_sender_mode`, `expected_sender`, `target_status` (`waiting` or `closed`) and `last_message_id` so stale drafts or newer incoming player replies return `409` before sending or resolving.

## Fluxer Staff Chat bridge

`POST /api/v1/staff/chat` (`history`, `send`, `edit`, `delete`, `pin`, `unpin`) and `GET /api/v1/staff/chat/stream` (SSE) connect Staff Chat to OpenPak Community’s private staff channel. Live reads and writes fail closed (`503 staff_chat_unconfigured`) unless `WEBSITE_FLUXER_STAFF_CHANNEL_ID` (canonical STAFF `#chat`: `1582521815618551808` in guild `1582520607717720065`) and `WEBSITE_FLUXER_STAFF_TOKEN` are configured. All Fluxer snowflake IDs are serialized as strings end-to-end. Staff Chat uses individual staff identities and never falls back to a public channel.

## Community report reviewers

Configure the [Fluxer reviewer socket](sso.md#fluxer-reviewer-authorization)
and enable the Staff pilot. Staff sign-in requires two-step verification.
When no existing Staff role applies, a live reviewer grant can issue a
restricted `reviewer` session. Its only permitted operations are session
verification, POST /me/community/staff/reports and sign-out. It retains
those limits even if a broader role is later assigned. A regular bearer
cannot read the report queue.

The session response includes `can_review_community`. This grant is
independent of Discord moderation. Test with two accounts, remove the
reviewer's role while the view is open and verify the next request fails.

## Thread review

`POST /api/v1/staff/threads` requires a dedicated, current Staff session.
Send `action=list` for summaries, `view` with an `id` for one transcript,
or `ask` with a `question` (up to 2,000 UTF-8 bytes) and an optional existing
personal conversation ID. The website audits the action and reference, excluding
question text. Pakka enforces ownership of direct questions. Ticket history
requires current ticket access. Discord history is restricted to the configured
guild and administrators. Community investigation history requires admin access.

For eligible service errors, the activity response carries `investigation_id`.
Use `action=investigate` with that ID. The website rebuilds the caller's scoped
feed and returns 409 if the event has expired. Only the server constructs the
diagnostic brief. Repeated requests use the same delivery key. The existing
ticket bridge forwards requests to Pakka's private `POST /v1/staff/threads`.
Provision the channel model, persistent triage store and signed callbacks before
enabling the workflow. No automatic deployment or player reply is requested.

Ticket detail now reports `handoff_mine` in human mode. A different operator
or a changed public handle requires explicit handoff before sending. A stale
personal reply receives 409 with `handoff_required`. Bug reports use the same
audited close and reopen actions as other Discord cases.
