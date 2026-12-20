# syntax=docker/dockerfile:1

ARG NODE_VERSION=26.15.1
ARG GO_VERSION=1.27

FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-bookworm-slim AS frontend
WORKDIR /src/frontend
COPY frontend/package.json ./
RUN npm install --global "$(node -p 'require("./package.json").packageManager')"
COPY frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN --mount=type=cache,target=/pnpm/store \
    pnpm install --frozen-lockfile --store-dir=/pnpm/store
COPY frontend/ ./
RUN pnpm run build

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
# Keep modules in the layer: GitHub Actions exports layers, not cache mounts.
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=frontend /src/frontend/dist/ ./internal/webassets/dist/
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -tags embedweb,nomsgpack -trimpath -ldflags="-s -w" -o /out/gothrough ./cmd

FROM alpine:3 AS runtime
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 app \
    && adduser -S -D -H -u 10001 -G app app \
    && mkdir -p /app/config /data/uploads /data/temp_uploads /data/clipboard \
    && chown -R app:app /data
WORKDIR /app
ENV GOTHROUGH_DATA_DIR=/data \
    GOTHROUGH_OPEN_BROWSER=false
COPY --from=backend /out/gothrough /app/gothrough
COPY config/config.yaml /app/config/config.yaml
USER 10001:10001
EXPOSE 9815
VOLUME ["/data"]
STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/gothrough"]
