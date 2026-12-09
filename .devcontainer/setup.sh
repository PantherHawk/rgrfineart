#!/usr/bin/env bash
# Codespaces bootstrap: everything runs in the cloud; nothing on your machine.
set -euo pipefail

GLEAM_VERSION=v1.16.0

sudo apt-get update -q
sudo apt-get install -y -q tmux sqlite3 erlang-nox rebar3

# Gleam
curl -fsSL "https://github.com/gleam-lang/gleam/releases/download/${GLEAM_VERSION}/gleam-${GLEAM_VERSION}-x86_64-unknown-linux-musl.tar.gz" | sudo tar xz -C /usr/local/bin

# Go tools
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
go install golang.org/x/vuln/cmd/govulncheck@latest

# Fly.io CLI
curl -fsSL https://fly.io/install.sh | sh

# Agents + Kun Chen's agentic stack (see docs/DESIGN.md §15)
npm install -g @anthropic-ai/claude-code
curl -fsSL https://raw.githubusercontent.com/kunchenguid/no-mistakes/main/docs/install.sh | sh
git clone --depth 1 https://github.com/kunchenguid/firstmate "$HOME/firstmate" || true
npx -y skills add kunchenguid/kun -g || true

# Project deps
make deps
(cd e2e && npx playwright install --with-deps chromium webkit)

echo
echo "Ready. Try:  make test   |   make run   |   cd e2e && npx playwright test --ui"
echo "Gate pushes through review/test with:  no-mistakes init && git push no-mistakes"
