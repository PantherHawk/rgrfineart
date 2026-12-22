# syntax=docker/dockerfile:1.7

# ---- islands: Gleam → JavaScript -------------------------------------------
FROM ghcr.io/gleam-lang/gleam:v1.19.2-node-alpine AS islands
WORKDIR /src/web
COPY web/gleam.toml web/manifest.toml ./
RUN gleam deps download
COPY web/ ./
RUN gleam build --target javascript \
 && npx -y esbuild@0.28.2 entry.mjs --bundle --minify --format=esm --outfile=/out/islands.js \
 && npx -y esbuild@0.28.2 admin.mjs --bundle --minify --format=esm --outfile=/out/admin.js

# ---- server: Go ---------------------------------------------------------------
FROM golang:1.27-alpine AS gobuild
WORKDIR /src/server
COPY server/go.mod server/go.sum* ./
RUN go mod download
COPY server/ ./
COPY --from=islands /out/islands.js /out/admin.js ./internal/web/static/
ARG TAGS=""
RUN CGO_ENABLED=0 go build -tags "${TAGS}" -trimpath -ldflags="-s -w" -o /out/rgr ./cmd/rgr

# Pinned to 0.3.x: `restore -if-db-not-exists -if-replica-exists` is what run.sh uses.
# (`replicate -restore-if-db-not-exists` only exists from 0.5.6.)
FROM litestream/litestream:0.5.20 AS litestream

# ---- uat: test-only image with the fake sign-in provider ---------------------
FROM golang:1.27-alpine AS uatbuild
WORKDIR /src/server
COPY server/go.mod server/go.sum* ./
RUN go mod download
COPY server/ ./
COPY --from=islands /out/islands.js /out/admin.js ./internal/web/static/
RUN CGO_ENABLED=0 go build -tags devauth -trimpath -o /out/rgr ./cmd/rgr

FROM gcr.io/distroless/static-debian12:nonroot AS uat
COPY --from=uatbuild /out/rgr /app/rgr
COPY server/testdata/fixtures /app/fixtures
EXPOSE 8080
ENTRYPOINT ["/app/rgr"]

# ---- production (default target) ---------------------------------------------
# Alpine, not distroless: the entrypoint needs a shell to restore before replicating.
# Fly mounts /data root-owned, so run.sh starts as root only to chown the volume,
# then re-execs itself as the unprivileged `rgr` user (via su-exec) before it
# restores, replicates, or serves anything.
FROM alpine:3.24 AS prod
RUN apk add --no-cache ca-certificates tzdata su-exec \
 && addgroup -S rgr && adduser -S -G rgr -H -h /data rgr
COPY --from=gobuild /out/rgr /app/rgr
COPY --from=litestream /usr/local/bin/litestream /app/litestream
COPY litestream.yml /etc/litestream.yml
COPY server/testdata/fixtures /app/fixtures
COPY deploy/run.sh /app/run.sh
EXPOSE 8080
ENTRYPOINT ["/app/run.sh"]
