.PHONY: test-deploy deps fmt lint test test-go test-gleam uat build build-uat islands run dev clean

deps:
	cd server && go mod download
	cd web && gleam deps download
	cd e2e && npm ci

fmt:
	cd server && gofmt -w .
	cd web && gleam format src test
	cd e2e && npx eslint --fix . || true

lint:
	cd server && test -z "$$(gofmt -l .)" && go vet ./... && golangci-lint run ./...
	cd web && gleam format --check src test && gleam build
	cd e2e && npx tsc --noEmit && npx eslint .

test: test-go test-gleam

test-go:
	cd server && go test -race -count=1 -cover ./...

test-gleam:
	cd web && gleam test

# Needs a Litestream 0.3 binary: LITESTREAM_BIN=/path make test-deploy
test-deploy:
	sh deploy/run_test.sh

# Bundle the Gleam islands into the files the Go binary embeds.
ESBUILD := npx -y esbuild@0.28.2
islands:
	cd web && gleam build --target javascript
	cd web && $(ESBUILD) entry.mjs --bundle --minify --format=esm --outfile=../server/internal/web/static/islands.js
	cd web && $(ESBUILD) admin.mjs --bundle --minify --format=esm --outfile=../server/internal/web/static/admin.js

build: islands
	cd server && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../bin/rgr ./cmd/rgr

# UAT build includes the fake sign-in provider; NEVER used for staging/prod.
build-uat: islands
	cd server && CGO_ENABLED=0 go build -tags devauth -o ../bin/rgr-uat ./cmd/rgr

run: build
	APP_ENV=dev DB_PATH=./tmp/dev.db SEED_FIXTURES=server/testdata/fixtures/catalog.json ./bin/rgr

uat:
	cd e2e && npx playwright test

clean:
	rm -rf bin tmp web/build e2e/playwright-report e2e/test-results
