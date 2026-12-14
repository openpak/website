# Pakka app bridge

The website has no browser chat or chat endpoints. The mobile app uses a separate bearer API.
Discord linking, ticket mirroring and publisher approvals are independent integrations.

## Who may use it

Only active accounts whose recorded date of birth makes them 18 or over (`pages.PakkaEligible`).
Child, supervised, under-18, no-birthday and unreadable-status accounts are refused, with no
parental override, because the model provider's terms require end users to be 18. The check is
made here and again by Pakka (it asks `/internal/pakka/tool/eligibility` on every gated call and
refuses when the answer is no or cannot be obtained).

## Routes

- App: `/api/v1/pakka/...` (bearer), documented in openapi.yaml.
- The API resolves the person, then `pakkachat.Bridge.Forward` calls Pakka with `Authorization: Bearer
  PAKKA_CHAT_KEY`, `X-Account-Id` (what this site resolved; a client-supplied one is ignored) and
  `X-Pakka-Grant`.
- Pakka reads about the person with `GET /internal/pakka/tool/{status,consoles,friends,rewards,
  eligibility}`. The service key must match, and the grant (random, valid for the one request, at most
  three minutes) decides whose data is read; no tool takes an account argument. Answers are minimal:
  platform names, a friends count, Rewards balance and missions, public service status.

## Configuration

`PAKKA_URL` (http://openpak-pakka:24800) and `PAKKA_CHAT_KEY` (same value as Pakka's). Either empty
disables the app chat bridge.

## Admin Splatfest console (`/admin/pakka/splatfest`)

When `PAKKA_URL` and `PAKKA_PUBLISH_ADMIN_KEY` are set, `/admin/pakka/splatfest` exposes
Pakka's Splatfest control surface behind the admin session and CSRF checks:

- **Live status:** proxies `GET /v1/splatfest/status` for Splatoon 1 (Wii U), Splatoon 2 (Switch),
  and Splatoon 3 (Switch), displaying reachability, publish capability notes, current fest
  metadata, team standings, and scheduled fests.
- **Splatoon 1 (Wii U · BOSS):** submits a festival ID, two 1–12 character team names, three
  stage IDs (`0..15`), and `announce < start < end < result` UTC timestamps to
  `POST /v1/splatfest/dry-run` (Rotationator BYAML round-trip without BOSS upload) or
  `POST /v1/splatfest/propose` (queues a non-editable `splatfest.publish` draft under `/admin/pakka/{id}`).
- **Splatoon 2 (Switch · BCAT & NEX):** submits a festival ID, two 1–12 character team
  names, optional `#RRGGBB` team colors, optional Shifty Station ID, and `announce < start < end < result`
  UTC timestamps to `POST /v1/splatfest/dry-run` (`bcatserve` `Festival.byaml` round-trip without writing)
  or `POST /v1/splatfest/propose` (`splatfest.publish` draft).
- **Splatoon 3 (Switch · NPLN):** validates via `POST /v1/splatfest/dry-run` (without writing
  to NPLN), queues `splatfest.publish` drafts via `POST /v1/splatfest/propose`, and cancels
  scheduled fests via `POST /admin/pakka/splatfest/s3/{id}/cancel` (`DELETE /v1/splatfest/s3/{id}`).
- **OpenPak Rewards grants (`POST /admin/pakka/splatfest/reward`):** previews eligible linked
  participants from Judd (S1), `switch-nex` (S2), or NPLN (S3) via `POST /v1/splatfest/reward/preview`
  (filtering by minimum matches, winning team, or explicit team) and queues non-editable
  `splatfest.reward` drafts via `POST /v1/splatfest/reward/propose`.
  Every proposal, approval/rejection, and cancellation is recorded in the website's own admin audit log.
