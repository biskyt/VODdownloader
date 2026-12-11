# syntax=docker/dockerfile:1

# 1. Build the web UI. It runs on the build machine for all target platforms.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# 2. Build a static Go binary for the target platform (cross-compiled).
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH TARGETVARIANT
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/voddownloader ./cmd/voddownloader

# 3. Small runtime image.
FROM alpine:3.22
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/voddownloader /usr/local/bin/voddownloader
ENV PORT=6789 \
    DATA_DIR=/config \
    TV_DIR=/mediaroot/tvshows \
    MOVIE_DIR=/mediaroot/movies
VOLUME ["/config"]
EXPOSE 6789
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s \
  CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/api/status" || exit 1
ENTRYPOINT ["/usr/local/bin/voddownloader"]
