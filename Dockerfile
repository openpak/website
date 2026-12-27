# Multi-stage, cross-compiled: the build stage runs on the runner's native arch and Go
# emits the target arch, so linux/arm64 builds need no QEMU.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN apk add --no-cache curl && ./scripts/scalar.sh
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/website
# The v2 network registry ships in the same image but runs as its own container
# (command /app/openpak-registry; docs/registry.md): its keys never reach the website.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/openpak-registry ./cmd/openpak-registry
# The registry's operator console runs in the registry container (it needs that container's
# REGISTRY_* configuration); the box's refresh timer calls `openpak-policy refresh` there.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/openpak-policy ./cmd/openpak-policy

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/fluxer-audit ./cmd/fluxer-audit
RUN mkdir -p /out/storage/media

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
WORKDIR /app
COPY --from=build /out/app /app/app
COPY --from=build /out/openpak-registry /app/openpak-registry
COPY --from=build /out/openpak-policy /app/openpak-policy
COPY --from=build /out/fluxer-audit /app/fluxer-audit
COPY --from=build /src/web ./web
COPY --from=build --chown=65532:65532 /out/storage/media /app/storage/media/
# Runs unprivileged: rootless podman maps this uid into the host's subuid range, and every
# listener is >=20000 so no capability is needed to bind.
USER 65532:65532
# CMD, not ENTRYPOINT: the website is the default, and the registry container replaces it
# with its own command instead of passing /app/openpak-registry to the website as an argument.
CMD ["/app/app"]
