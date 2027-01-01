# FriendMii bidirectional account linking

Optional bidirectional linking between OpenPak (`openpak.org`) and FriendMii
(`friendmii.cc`), implementing the v1.0 specification in
`openpak/prds/friendmii-integration-prd.md`.

## Model

OpenPak acts as the OAuth 2.0 / OIDC authorization server (PKCE `S256`, RS256 ID
tokens, pairwise `sub`). FriendMii acts as an OAuth 2.0 client with a
confirmation handoff page (`/auth/openpak/start`) and a webhook receiver
(`/api/openpak/webhook`).

- Neither platform exchanges internal database IDs: OpenPak issues a pairwise
  `sub = base64url(HMAC-SHA256(FRIENDMII_SUBJECT_KEY, client_id + "\x00" + account_id))`
  and FriendMii sends an opaque `partner_sub` (`^[A-Za-z0-9_-]{16,128}$`).
- Strict 1:1 uniqueness is enforced in `friendmii_links` (migration
  `0045_friendmii_links`). Attempting to claim an already-linked OpenPak or
  FriendMii account returns `409 Conflict` with `owner: "openpak"` or `"partner"`.
- No long-lived user OAuth tokens are stored on FriendMii: `/oauth/token` mints a
  single-use 60-second `access_token` consumed by `PUT /api/partner/v1/link`.
  Ongoing `GET`/`PATCH`/`DELETE` calls use FriendMii's HMAC-SHA256 S2S headers
  scoped strictly to active links.
- Linking requires an active, email-verified, adult, unsupervised OpenPak account
  with a `@handle`. Avatar URL sharing is opt-in on the consent screen.
- On OpenPak, the FriendMii link appears privately under
  **Account → Linked platforms** (`#friendmii`) and via `GET`/`DELETE /api/v1/me/friendmii`,
  and FriendMii is listed under the **Integrations** section on `/sites` when configured.
- Unlinking, banning, deleting, or erasing an account on OpenPak removes the link
  and enqueues a signed `link.revoked` event in `partner_webhook_outbox` (retried
  with exponential backoff up to 24 hours). Any subsequent `GET .../profile` for a
  revoked or ineligible account returns `410 Gone`.

## Routes

### OAuth 2.0 / OIDC
- `GET /oauth/jwks` — Public RS256 JWK for verifying `id_token` signatures.
- `GET /oauth/authorize`, `POST /oauth/authorize` — Explicit consent screen (`scope=openid profile friend_codes`, `code_challenge_method=S256`).
- `POST /oauth/token` — Server-to-server authorization-code exchange.

### Partner S2S API (HMAC-SHA256 signed)
Every request must include `X-Key-Id`, `X-Signature-Timestamp` (`±300s`), and
`X-Signature: v1=<hex>` over `<ts>.<METHOD>.<path>.<sha256_hex(raw_body)>`.

- `PUT /api/partner/v1/link` — Commits the 1:1 link using the 60s single-use `Bearer` token and `{partner_sub, username}`; returns the OpenPak profile snapshot.
- `GET /api/partner/v1/links/{sub}/profile` — Returns `{sub, handle, display_name, avatar_url?, codes: {switch?, 3ds?, wiiu?}, add_friend_url, updated_at}` with `ETag` (`304 Not Modified` on matching `If-None-Match`, `410 Gone` when revoked/ineligible).
- `PATCH /api/partner/v1/links/{sub}` — Updates cached FriendMii `username` (`partner_sub` must match).
- `DELETE /api/partner/v1/links/{sub}` — Removes the link when unlinked, banned, or deleted on FriendMii (`reason`: `user_unlinked`, `account_banned`, `account_deleted`).

### Website & Mobile
- `POST /account/link/friendmii` (CSRF) — Redirects to `FRIENDMII_START_URL?from=openpak`.
- `POST /account/link/friendmii/revoke` (CSRF) — Removes the link and enqueues `link.revoked`.
- `GET /account/friends?add=<handle>` — Redirects to `/account?add=<handle>#add-friend` with the handle prefilled.
- `GET /api/v1/me/friendmii`, `DELETE /api/v1/me/friendmii` — Mobile app status and unlink.

## Configuration

Leave `FRIENDMII_OAUTH_CALLBACK` unset to disable all FriendMii routes and hide
the UI row. When set, every required secret and key is validated at startup.

| Variable | Description |
| --- | --- |
| `FRIENDMII_OAUTH_CLIENT_ID` | OAuth `client_id` (default `friendmii`; use `friendmii-dev` for dev/staging) |
| `FRIENDMII_OAUTH_CLIENT_SECRET` | Confidential OAuth client secret (≥32 chars) |
| `FRIENDMII_OAUTH_CALLBACK` | Exact HTTPS callback URL (e.g. `https://friendmii.cc/auth/openpak/callback`) |
| `FRIENDMII_START_URL` | Exact HTTPS start-handoff URL (default `https://friendmii.cc/auth/openpak/start`) |
| `FRIENDMII_SUBJECT_KEY` | Dedicated ≥32-char HMAC key for pairwise `sub` (keep stable and backed up; distinct from transport secrets) |
| `FRIENDMII_S2S_KEY_ID` | Active incoming S2S key ID (default `k1`) |
| `FRIENDMII_S2S_SECRET` | Incoming FriendMii → OpenPak HMAC secret (≥32 chars) |
| `FRIENDMII_S2S_PREV_KEY_ID` / `FRIENDMII_S2S_PREV_SECRET` | Optional previous S2S key for zero-downtime secret rotation |
| `FRIENDMII_WEBHOOK_URL` | Exact HTTPS webhook endpoint (e.g. `https://friendmii.cc/api/openpak/webhook`) |
| `FRIENDMII_WEBHOOK_KEY_ID` | Active outgoing webhook key ID (default `k1`) |
| `FRIENDMII_WEBHOOK_SECRET` | Outgoing OpenPak → FriendMii webhook HMAC secret (≥32 chars) |
| `FRIENDMII_OIDC_KEY_FILE` | Path to PKCS8 RSA ≥2048-bit private key PEM (falls back to `PARTNER_OIDC_KEY_FILE`) |
| `FRIENDMII_ISSUER` | Canonical OpenPak issuer URL (default `https://openpak.org`) |
