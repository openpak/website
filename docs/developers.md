# Developer workspace

[Open the API workspace](https://developer.openpak.org/) or read the
[contributor guide](https://docs.openpak.org/contributors/developer-api/).
The website serves a pinned copy of Scalar and three embedded OpenAPI 3.1 files.

- [Core v1](../openapi/openapi.yaml) includes the mobile API, Community, mods and restricted operations.
- [Open sites](../openapi/sites.yaml) includes public site APIs (OpenSplat Wii U/Splatoon 2/Splatoon 3, OpenVerse, OpenCrossing), companion web pages and downloads (OpenMaker, OpenKart, OpenSmash), status, feeds, themes and emulator delivery. Web pages are labelled as `(HTML)`. Game server internal read APIs stay private.
- [Network v2](../openapi/registry.yaml) covers build credentials and policy distribution.

## Run

The container build installs the browser bundle. From source, run
`./scripts/scalar.sh` before starting the website. It verifies the pinned npm
archive and places the bundle and its licence outside the public asset tree.
The listener is disabled unless `DEVELOPERS_ADDR` is set. Use a separate listener
such as `:20014` and publish it only to your TLS reverse proxy, preserving
the host. The default origins are `https://openpak.org` and
`https://developer.openpak.org`. For another domain update the origins in
the website, SSO callback and API contracts together. Keep the two hosts on
the same process because authorization codes and workspace sessions live in memory.

The SSO client uses a fixed callback and S256 PKCE. The server redeems its
own code in process. There is no client secret to install. The one-hour,
host-only session is rechecked against the website session, core and active
grant on each request. Signing out of OpenPak clears access. A restart
requires a new SSO redirect.

## Manage access

Website administrators can grant and revoke workspace access at
`/account/developers`. Contributors can copy their account ID from that page.
Use an active account. Changes are recorded in the website audit log and
account erasure removes grants. Community staff roles are independent.
A workspace grant does not authorize requests on behalf of the contributor.

## Send requests

The client targets live services. Use a test account. The same-origin request
handler accepts documented Core v1 client operations and selected public site
reads. It fixes the upstream hosts, drops browser cookies, rejects redirects
and caps both bodies at 20 MiB. It never supplies credentials. Use the
original authorized client for service, staff, federation, CI, site-cookie,
WebSocket, HTML and large binary operations. No third-party relay is used.
The contracts can be downloaded by authorized users. Never include secret
values, personal data or production credentials in examples.

Run `go test ./...` and validate all three contracts with
`openapi-spec-validator openapi/*.yaml` after route changes.

## Export and update

The authenticated [Postman collection](https://developer.openpak.org/openpak.postman_collection.json)
is generated in memory from the embedded contracts. The first download after a restart
builds the collection. Exported requests include a synthetic default JSON body where
applicable. Additional examples and alternate content types are in Scalar. The
collection never reads the browser session or fills in credentials. Configure
`openpakToken` privately in the importing client. Optional parameters start disabled.

When changing a handler, keep its method, route and media types in sync with the
appropriate YAML file. Give each operation a clear Title Case Verb + Noun `summary`
(keep sorting, limits, and caveats in `description`), a stable `operationId`, a tag,
a non-empty `description`, parameter descriptions, and an example for each JSON success
response. Give JSON requests an example or a named default. Use synthetic values and
document fields omitted for privacy or permissions. A response without a body should not
have a JSON example. Run the contract tests and OpenAPI validation before releasing.
