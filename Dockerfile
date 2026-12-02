# syntax=docker/dockerfile:1

# ---------- stage 1: React frontend ----------
FROM node:24-alpine AS web

WORKDIR /src

# pnpm version that produced web/pnpm-lock.yaml (lockfile 9.0).
RUN corepack enable && corepack prepare pnpm@11.19.0 --activate

# Install dependencies first so this layer is cached independently of source.
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./web/
# --ignore-scripts keeps the image build hermetic. esbuild ships its platform
# binary as an optional dependency, so no install script is required.
RUN cd web && pnpm install --frozen-lockfile --ignore-scripts

COPY web ./web
# "pnpm build" runs scripts/vendor-swagger.mjs and vite; vite writes to
# ../internal/web/dist (see web/vite.config.ts).
RUN cd web && pnpm build


# ---------- stage 2: Go binary ----------
# go.mod requires Go 1.26 (modernc.org/sqlite); the build image provides 1.27.
FROM golang:1.27-alpine AS build

ARG VERSION=1.0.0
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src

# Cache module downloads separately from the source copy.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web /src/internal/web/dist ./internal/web/dist

# CGO is not needed: the SQLite driver (modernc.org/sqlite) is pure Go.
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
      -o /out/assetkit ./cmd/assetkit


# ---------- stage 3: runtime ----------
FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -S -g 10001 assetkit \
    && adduser -S -D -H -u 10001 -G assetkit -h /data assetkit \
    && mkdir -p /data \
    && chown assetkit:assetkit /data

COPY --from=build /out/assetkit /assetkit

# The default config generated on first start binds to 127.0.0.1, which would
# make the container unreachable. Override it for container use; a mounted
# config file can still set listen explicitly, and ASSETKIT_LISTEN wins.
ENV ASSETKIT_LISTEN=0.0.0.0:8080

USER 10001:10001

VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -q -O - http://127.0.0.1:8080/health >/dev/null || exit 1

ENTRYPOINT ["/assetkit"]
CMD ["serve", "-config", "/data/assetkit.yaml"]
