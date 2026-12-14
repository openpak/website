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
