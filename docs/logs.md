# Service logs

Every OpenPak service writes its log to stdout/stderr; podman hands that to the user
journal. `openpak-logd` (`cmd/openpak-logd`) is the host collector that keeps it.

## Where logs are

| What | Where | Kept |
| --- | --- | --- |
| Day files | `~/openpak-logs/<service>/<YYYY-MM-DD>.log` (UTC day; `.log.gz` after 1 day, capped at 250 MiB/service/day for info/debug) | 90 days |
| Database | Postgres database `logs`, table `log_lines`, one partition per UTC day (`log_lines_YYYYMMDD`) | 14 days (5 GiB hard cap) |
| Viewer | `https://openpak.org/admin/logs` (admins only): service, day, level, text search, tail, download | 14 days |
| journald | `journalctl --user -u openpak-<service>` | `SystemMaxUse=6G` (about 3 weeks) |

`<service>` is the quadlet unit name without `.service` (`openpak-nx-baas`). A line is
`2026-11-03T20:55:01.123Z LEVEL message`; the level is read from the text (Go's `log` writes
everything to stderr, so journald's priority is useless).

Why both: the files are the plain-text long-term archive (90 days, gzipped after 1 day) that
survives a broken database or website; the database is the hot searchable store for `/admin/logs`
and Community anomalies (14 days by default, capped at 5 GiB so a log storm cannot fill the disk).
The `logs` database is excluded from nightly `openpak-backup` dumps so operational logs cannot
bloat encrypted backups.

## How it works

- `openpak-logd.service` (user unit) runs `journalctl --user -o json -f` and, every 2 s,
  appends the new lines to the day files, saves the journal cursor, and POSTs them
  (NDJSON, `X-Internal-Key`) to the website's `/internal/logs/ingest`. The website owns the
  Postgres side because the host cannot reach Postgres. If the website is down, lines wait in
  memory (up to 50 000) and the day files carry on regardless.
- Skipped: podman's health-check lines and other transient hash-named units, transient
  `*.scope` units (`init.scope`, `podman-*.scope`, `run-*.scope`), and `session-*` units.
  Rootless `pasta` spliced-TCP teardown lines (`Flow <n> (TCP connection (spliced)): ERROR on epoll_ctl()`)
  are downgraded to `DEBUG` so they do not flood `ERROR` alerts.
- Stall watchdog: if `journalctl` yields no lines for `LOGD_STALL_TIMEOUT` (default `10m`, `0`
  disables), `openpak-logd` restarts the follower; after two consecutive stalls it exits
  non-zero so systemd `OnFailure` alerts fire rather than sitting silently idle. On hosts where
  the service user is in `adm`, set `LOGD_JOURNAL_ARGS=_UID=<uid>` so the collector keeps
  receiving user logs even if `systemd-journald` falls back to volatile `/run/log/journal/system.journal`.
- Redaction: passwords, tokens, cookies, `Authorization`, JWTs, PEM blocks and `key=value`
  secrets are masked before a line is written anywhere. This is a safety net; services must
  not log secrets, request bodies, or query strings on auth endpoints in the first place.
- `openpak-logd-prune.timer` runs `openpak-logd prune` daily: gzips day files older than 1
  day, deletes files older than 90 days, and prints the free disk space.
- Per-service rate limiting: `openpak-logd` applies a per-service token bucket (`LOGD_DB_INFO_PER_SEC`,
  default 30 lines/sec, burst 300) to `INFO`/`DEBUG` lines shipped to Postgres, emitting one
  `WARN` summary line per minute when shedding. `WARN`, `ERROR`, and `[ANOMALY]` lines are never
  rate-limited. Each uncompressed day file is also capped (`LOGD_FILE_MAX_MB`, default 250 MiB/service/day)
  for `INFO`/`DEBUG` lines while still recording `WARN`/`ERROR`/`[ANOMALY]` lines.
- The website drops partitions older than `LOGS_KEEP_DAYS` (default 14 days) at start and every
  hour, and also enforces a hard database size ceiling (`LOGS_MAX_MB`, default 5120 MiB = 5 GiB)
  by dropping the oldest partitions (never today or yesterday) whenever `pg_database_size` exceeds
  budget. Retention is dropping a partition, never a `DELETE`.

## Status box

The status box (`ubuntu@145.241.228.207`, amd64) runs the same collector: day files under
`~/openpak-logs/`, same 90-day retention and gzip, same timer (`openpak-logd`,
`openpak-logd-prune.timer`, user units) and journald limits. It also ships to
`https://api.openpak.org/internal/logs/ingest` (key-protected, same key), with
`LOGD_DB_PREFIX=statusbox/`, so its services show in `/admin/logs` as `statusbox/<service>`.

## Size

About 300 000 lines (75 MB) a day across all services before request logging was added,
roughly 60 MB a day in Postgres with its index, 8 MB a day gzipped. 90 days is about 5 GB in
Postgres and 1 GB of files. Postgres connections: the logs pool holds at most 3.

## Configuration (host, `~/.config/openpak-logd.env`)

| Variable | Default | Meaning |
| --- | --- | --- |
| `LOGD_DIR` | `~/openpak-logs` | Day files root. |
| `LOGD_INGEST_URL` / `LOGD_INGEST_KEY` | unset | Website ingest and its key (`LOGS_INGEST_KEY`). Unset: files only. |
| `LOGD_DB_PREFIX` | unset | Prefix for service names in the database. |
| `LOGD_KEEP_DAYS` | 90 | Retention for files. |
| `LOGD_GZIP_AFTER_DAYS` | 1 | Gzip day files older than this. |
| `LOGD_DB_INFO_PER_SEC` | 30 | Max `INFO`/`DEBUG` lines/sec per service sent to Postgres (`0` disables). `WARN`/`ERROR`/`[ANOMALY]` bypass. |
| `LOGD_FILE_MAX_MB` | 250 | Max uncompressed MiB/service/day for `INFO`/`DEBUG` day files (`0` disables). |
| `LOGD_BACKFILL` | 48h | First start only: how far back to read the journal. |
| `LOGD_STALL_TIMEOUT` | 10m | Restart `journalctl` (and exit non-zero after 2 consecutive stalls) if no lines arrive (`0` disables). |
| `LOGD_JOURNAL_ARGS` | `--user` | Arguments for `journalctl` (select the units; use `_UID=<uid>` on `adm` hosts to survive journald volatile fallback). |

Website: `LOGS_DATABASE_URL` (database `logs`; unset hides `/admin/logs`), `LOGS_INGEST_KEY`
(unset refuses ingest), `LOGS_KEEP_DAYS` (default `14`), and `LOGS_MAX_MB` (default `5120` = 5 GiB;
`0` disables). The database role must own `logs`.

## What a service should log

One line per request or command: method, path or command, status or result, duration. Never
secrets, passwords, tokens, cookies, certificates, bodies, or query strings on auth endpoints.

## Structured server anomalies (`[ANOMALY]`)

Servers may emit closed-vocabulary operational anomalies into stdout/stderr for aggregation
into Community **Staff → Logs** (Activity) while keeping the full raw line in the main logs:

```text
[ANOMALY] code=<enum> sev=<warn|error> audience=<dev|admin>
```

Rules enforced by `internal/logstore` and `internal/api/staff_logs.go`:

- The line must contain **only** those three fields after stripping a known server logger
  envelope (Go `log`/`slog`, C# `OpenPak.Server.Core.Log`, RFC3339/level prefix). No optional
  fields, free text, IDs, player data or addresses are permitted.
- Service identity and timestamp are derived strictly from trusted `openpak-logd` ingestion
  metadata, never from the log body.
- A closed registry keyed by `(service, code)` owns the display service name, human label,
  permitted severities and minimum audience:
  - `openpak-monster-hunter-generations-ultimate` / `mhgu_health_bridge_refused` (`error`, min `dev`)
  - `openpak-splatoon-3` / `splat3_ugc_commit_rejected` (`warn|error`, min `dev`)
  - `openpak-photon` / `photon_bridge_reset` (`warn|error`, min `dev`)
  - `openpak-photon` / `photon_presence_bad_request` (`warn|error`, min `dev`)
  - `openpak-account` / `account_heartbeat_not_found_spike` (`warn|error`, min `admin`)
- Unknown, mismatched, extra, duplicate or malformed `[ANOMALY]` lines are rejected from
  Community and excluded from generic `ServiceError` counts so restricted occurrences cannot
  leak or double-count.
- A log line can escalate `dev` to `admin` but can never downgrade a registry `admin` minimum
  audience.
- Valid anomalies are parsed before the `Error`-level gate so `warn` severities survive,
  deduplicated across replayed ingest batches, aggregated per `(service, code, severity,
  effective audience, UTC minute)` with separate bounded rings per audience, and projected into
  `POST /api/v1/me/community/staff/logs` (`kind: "service"` for `warn`, `kind: "error"` for
  `error`) after checking caller permissions (`services` or verified `admin` for `dev`; both
  `admin` scope and `AdminIDs` membership for `admin`).

## Freshness check

Freshness is tracked independently per log source so one host cannot mask a
stalled collector on another:

- `GET /healthz/logs` checks unprefixed (primary host) services (`service` without `/`).
- `GET /healthz/logs-statusbox` checks secondary/status-box services (`statusbox/*`).

Each endpoint uses the newest timestamp from successfully committed local
batches for its source. A cold process or one without a recent commit checks
PostgreSQL directly so a second ingest replica can keep the pipeline healthy.
Replaying old batches does not reset freshness. This check measures delivery
within the configured window, independently of message volume.

A failed request whose context already ended is logged as `http interrupted`
with its original status. Check the context before attributing these responses
to an outage. A conflicting friend code request returns 409. Temporary upstream
icon failures use the local OpenPak icon for one minute. Unknown titles still
return 404.
