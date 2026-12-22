# Discord link and the Pakka lookup

Online play, public help, bug reports and safety reporting do not require
linking. Pakka can answer directly in the configured public support channels.
Private account features check the current link and eligibility independently.
Linking does not replace acceptance of the Pakka data-use notice.

## Linking (Account > Linked platforms)

- `POST /account/link/discord` (signed in, CSRF) sends the person to Discord's
  OAuth2 consent with scope `identify` only, and a state bound to the browser
  (cookie nonce) and the account (HMAC).
- `GET /account/link/discord/callback` checks the state, trades the code for a
  token, reads the Discord user id and username, **revokes the token**, and
  stores `(account_id, discord_id, username)` in `discord_links`. The website
  never keeps a Discord token.
- `discord_id` is unique: one Discord account maps to one OpenPak account. A
  second account trying the same Discord user is refused ("already linked").
- `POST /account/link/discord/revoke` removes the link. Both directions, and a
  refused attempt, are written to the admin audit (`discord.link`,
  `discord.unlink`, `discord.link.refused`). Erasing the account deletes the row.
- The button only exists when `DISCORD_OAUTH_CLIENT_ID` and
  `DISCORD_OAUTH_CLIENT_SECRET` are set.

### Discord developer portal (what the owner must add)

In the application that owns the client id used above, OAuth2 > General:

- Redirect URI, exactly: `https://openpak.org/account/link/discord/callback`
- Scope used: `identify` (nothing else is requested).
- Copy the application's Client ID and Client Secret into the website env as
  `DISCORD_OAUTH_CLIENT_ID` and `DISCORD_OAUTH_CLIENT_SECRET`.

The bot token is not used by the website. The redirect URI is built from the
request host, so it is `https://<the host the person used>/account/link/discord/callback`;
register every host that serves the account page.

## Lookup for Pakka

`GET /internal/discord/{discord_id}` with `Authorization: Bearer <WEBSITE_INTERNAL_KEY>`
(or `X-Internal-Key`). Not in the OpenAPI. Never cached (`Cache-Control: no-store`).

```json
{"linked": false}
```
```json
{"linked": true, "account_id": "...", "display_name": "...",
 "supervised_or_minor": false, "pakka_notice_accepted": null}
```

- `400` for an id that is not a Discord snowflake, `401`/`503` for a wrong or
  missing key, `502` when the link store or the account core does not answer.
  Callers treat anything that is not a 200 with `linked: true` as "not allowed".
- Banned or closing accounts answer `linked: false`.
- `supervised_or_minor` is true unless the account's birthday is a real date
  at least 18 years ago. The website has no console-supervision flag, so an
  unknown or missing birthday counts as a child (fail closed). Accounts that
  predate the birthday field must set it on the account page.
- `pakka_notice_accepted` is `null` until a source is wired in
  (`api.Server.PakkaNotice`): the acceptance is stored by the Pakka chat
  service (`internal/chat/consent.go`, per account and notice version), which
  is on Pakka's `chat` branch and not merged. Callers must treat `null` as
  "not accepted". When chat merges, implement `PakkaNotice` against it (or
  move the store here) and the field fills in.

## Optional verification and public roles

The OAuth link proves who controls a Discord identity. It is optional for
gameplay, public help and private reporting. Linking does not join a server
or authorize moderation. Enable role settings with a dedicated
`WEBSITE_DISCORD_BRIDGE_KEY` of at least 32 bytes and a decimal
`WEBSITE_DISCORD_GUILD_ID`. These settings operate independently of
`WEBSITE_STAFF_PILOT`. Keep the bridge private to the bot and the role
synchronizer. Leave the key unset to disable those routes and hide the form.
OAuth credentials control new links independently. Existing links remain
when OAuth is disabled.

Under **Account → Linked platforms → Discord roles**, players select the
platforms and games they want to display publicly. All choices start empty.
Game and platform choices are independent. Clearing all boxes and saving
removes optional roles added by Pakka on the next successful sync. Existing manual choices stay in place. Keep the allowlist
in `internal/discordlink/roles.go` aligned with the Discord project's
`role_channels.json` (five platforms and 25 games). Staff roles cannot be
requested through this form.

`POST /account/link/discord/roles` requires the signed-in session, CSRF,
the current `discord_id` and repeated `platform` and `game` fields.
Migration `0043_discord_interests` adds arrays to `discord_links` and the
message author ID to `discord_reports`. Relinking the same Discord user
preserves the original timestamp and choices. Switching users resets both.
Unlinking from the website or app and deleting an account remove the link
and its choices. An older settings form cannot update a different link.

On a successful link or role save, the website asks Rewards for the
one-time five-point bonus with an account ID and a domain-separated digest
of the Discord ID. Rewards deduplicates both identities. A failed claim
does not prevent linking. Saving choices again retries the claim, even with
no selections.

### Internal endpoints

POST JSON with the dedicated bridge bearer. Derive the Discord ID from the
verified interaction and use only ephemeral replies for personal information.

| Endpoint | Request | Result |
| --- | --- | --- |
| `/internal/discord/membership` | `guild_id`, `discord_id` | Live `linked` flag plus `platforms` and `games` arrays. No account IDs, profile data or play activity. |
| `/internal/discord/memberships` | `guild_id` | Complete `members` array of active linked users, each with `discord_id`, `linked`, `platforms` and `games`. |
| `/internal/discord/profile` | `discord_id` | Display name, handle and optional `games_played` and `play_minutes` from recent Companion activity (up to 20 entries per network). No title names or session timestamps. |
| `/internal/discord/support` | `discord_id` | Up to 25 recent active tickets in `open_tickets`, each limited to numeric `id`, `status` and RFC 3339 `updated_at`. |
| `/internal/discord/rewards` | `discord_id` | Balance when the Rewards actor is configured. |

Membership checks require an active linked account. For personal profile,
support and balance reads the account must also be an adult and have a
successful unsupervised result from parental controls. A different guild
cannot request a role snapshot. The synchronizer should remove managed roles
when an ID disappears from a successful complete snapshot. Preserve the last
known state on errors. One failed identity check aborts the whole snapshot.
A confirmed inactive or deleted account is omitted.

See the [Staff pilot](staff-pilot.md) for private report intake and
subject-history permissions.

The linking prompt explains the public verification role and one-time bonus before authorization. Public support and gameplay remain accessible after unlinking.
