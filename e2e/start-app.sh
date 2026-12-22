#!/bin/sh
# Start (or restart) the UAT image with an empty database and the sample data.
set -eu
docker rm -f rgr >/dev/null 2>&1 || true
SESSION_KEY="$(openssl rand -base64 32)"
docker run -d --name rgr -p 8080:8080 \
  -e APP_ENV=test \
  -e BASE_URL=http://localhost:8080 \
  -e IMG_BASE=http://localhost:8080/img \
  -e DB_PATH=/tmp/uat.db \
  -e SEED_FIXTURES=/app/fixtures/catalog.json \
  -e ADMIN_EMAILS=owner@rgrfinearts.test \
  -e SESSION_KEY="$SESSION_KEY" \
  rgr:uat
for _ in $(seq 1 30); do curl -fsS http://localhost:8080/healthz && break; sleep 1; done
docker logs rgr | tail -20
