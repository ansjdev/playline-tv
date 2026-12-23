# syntax=docker/dockerfile:1
# Playline TV: one image with the server, the TV page and the tools it needs (ffmpeg, PulseAudio).
# The Soloist is NOT in the image (Spotify does not allow redistributing it): it is downloaded from
# Spotify's official link into /data on the first start and renewed there.

# ---- front (the TV page, /admin, /jam) ----
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---- server ----
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS server
ARG TARGETOS=linux
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web /src/web/dist ./web/dist
RUN GOARM="${TARGETVARIANT#v}" CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X github.com/ansjdev/playline-tv/internal/version.Version=${VERSION}" \
    -o /out/playline ./cmd/playline

# ---- runtime ----
FROM debian:bookworm-slim
# hadolint ignore=DL3008
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates ffmpeg pulseaudio pulseaudio-utils tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 1000 playline \
 && useradd --create-home --uid 1000 --gid 1000 --shell /usr/sbin/nologin playline \
 && mkdir -p /data /config \
 && chown 1000:1000 /data
COPY --from=server /out/playline /usr/local/bin/playline
COPY docker/entrypoint.sh /usr/local/bin/playline-entrypoint
RUN chmod 0755 /usr/local/bin/playline-entrypoint

ENV PLAYLINE_CONTAINER=1 \
    PLAYLINE_DATA=/data \
    XDG_RUNTIME_DIR=/tmp/playline-runtime
# by number, so the host and Kubernetes can tell it is not root (the user "playline")
USER 1000:1000
VOLUME ["/data"]
EXPOSE 8080 8081
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 CMD ["playline", "health"]
ENTRYPOINT ["playline-entrypoint"]
CMD ["playline"]
