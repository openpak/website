# openpak-discord-titles

Syncs active OpenPak titles (`live`, `beta`, `alpha` — excluding `requestable` and `planned`) from `https://openpak.org/api/v1/titles` into per-console Discord Forum channels using incoming webhooks only (no Discord bot or Gateway session).

## Build

```sh
GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o openpak-discord-titles ./cmd/openpak-discord-titles
```

## Discord setup

1. Create one read-only **Forum channel** per active console (`#switch-titles`, `#wii-titles`, `#ds-titles`, `#3ds-titles`, `#wii-u-titles`).
   - Switch titles include cover art (`art_url`), so **Gallery View** works especially well for `#switch-titles`.
   - Optionally add Forum Tags (`Live`, `Beta`, `Alpha`) and copy their tag IDs if you want new posts tagged automatically.
2. In each Forum channel, create a webhook (**Channel Settings → Integrations → Webhooks**).
3. Copy `config.example.json` to `~/openpak-discord-titles/config.json` (`chmod 600`, outside git) and paste each console's webhook URL (and optional tag IDs).

## Running

Preview first without touching Discord:

```sh
./openpak-discord-titles -config ~/openpak-discord-titles/config.json -dry-run
```

Run a one-shot sync (resumes automatically via `state.json` if interrupted, and handles Discord 429 rate limits automatically):

```sh
./openpak-discord-titles -config ~/openpak-discord-titles/config.json -state ~/.local/state/openpak-discord-titles/state.json
```

Sync one console at a time:

```sh
./openpak-discord-titles -config ~/openpak-discord-titles/config.json -state ~/.local/state/openpak-discord-titles/state.json -console Switch
```

For periodic updates, install `openpak-discord-titles.service` and `openpak-discord-titles.timer` in `~/.config/systemd/user/` and enable the timer (`systemctl --user enable --now openpak-discord-titles.timer`).
