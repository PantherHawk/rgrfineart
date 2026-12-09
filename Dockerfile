# syntax=docker/dockerfile:1.7

# ---- islands: Gleam → JavaScript -------------------------------------------
FROM ghcr.io/gleam-lang/gleam:v1.16.0-node-alpine AS islands
WORKDIR /src/web
COPY web/gleam.toml web/manifest.toml ./
RUN gleam deps download
COPY web/ ./
RUN gleam build --target javascript
# M5: bundle + minify build/dev/javascript into server/internal/web/static/islands.<hash>.js

# ---- server: Go ---------------------------------------------------------------
FROM golang:1.26-alpine AS gobuild
WORKDIR /src/server
COPY server/go.mod server/go.sum* ./
RUN go mod download
COPY server/ ./
ARG TAGS=""
RUN CGO_ENABLED=0 go build -tags "${TAGS}" -trimpath -ldflags="-s -w" -o /out/rgr ./cmd/rgr

FROM litestream/litestream:0.3 AS litestream

# ---- uat: test-only image with the fake sign-in provider ---------------------
FROM golang:1.26-alpine AS uatbuild
WORKDIR /src/server
COPY server/go.mod server/go.sum* ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -tags devauth -trimpath -o /out/rgr ./cmd/rgr

FROM gcr.io/distroless/static-debian12:nonroot AS uat
COPY --from=uatbuild /out/rgr /app/rgr
COPY server/testdata/fixtures /app/fixtures
EXPOSE 8080
ENTRYPOINT ["/app/rgr"]

# ---- production (default target) ---------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot AS prod
COPY --from=gobuild /out/rgr /app/rgr
COPY --from=litestream /usr/local/bin/litestream /app/litestream
COPY litestream.yml /etc/litestream.yml
EXPOSE 8080
USER nonroot:nonroot
# Litestream restores the DB if missing, then supervises the app and streams WAL to R2.
ENTRYPOINT ["/app/litestream", "replicate", "-exec", "/app/rgr"]
