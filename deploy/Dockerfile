# syntax=docker/dockerfile:1
# Build from repository root:
#   All-in-one image (server + prebuilt Flutter Web UI at /srv/web):
#     docker build -f deploy/Dockerfile -t agentic-im-server:latest .
#   API-only lean image (~25 MB, no Flutter build):
#     docker build -f deploy/Dockerfile --target server -t agentic-im-server:api .

FROM golang:1.24-alpine AS go-builder
WORKDIR /src

COPY server/go.mod server/go.sum ./server/
WORKDIR /src/server
RUN go mod download

COPY server/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/agentic-im-server ./cmd/agentic-im-server

FROM alpine:3.21 AS server
RUN addgroup -S openim && adduser -S -G openim openim \
    && mkdir -p /data/pebble /data/artifacts \
    && chown -R openim:openim /data

COPY --from=go-builder /out/agentic-im-server /usr/local/bin/agentic-im-server

USER openim
WORKDIR /data
VOLUME ["/data"]
EXPOSE 8090

ENV OPENIM_HTTP_ADDR=0.0.0.0:8090 \
    OPENIM_STORE=pebble \
    OPENIM_PEBBLE_DIR=/data/pebble \
    OPENIM_ARTIFACT_DIR=/data/artifacts \
    OPENIM_CACHE=memory \
    OPENIM_BROKER=memory

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8090/healthz >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/usr/local/bin/agentic-im-server"]

FROM ghcr.io/cirruslabs/flutter:stable AS web-builder
WORKDIR /src/client

COPY client/pubspec.yaml ./
RUN flutter pub get

COPY client/ ./
RUN flutter build web --release \
    --dart-define=OPENIM_LIVE=true \
    --dart-define=OPENIM_SERVER_URL=auto \
    --no-web-resources-cdn \
    --no-wasm-dry-run

FROM server AS allinone
USER root
COPY --from=web-builder --chown=openim:openim /src/client/build/web /srv/web
USER openim
ENV OPENIM_WEB_DIR=/srv/web
