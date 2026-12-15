# AGENTS.md — operating manual for coding agents

You are working on **RGR Fine Arts** (Robert Rosenthal Fine Arts), a fine-art
showcase site. `docs/DESIGN.md` is the contract; read it before changing
anything. If a change contradicts the design, stop and ask the owner in the PR
rather than editing the design yourself.

## Stack
- `server/` Go (stdlib `net/http`, `html/template`, SQLite via `modernc.org/sqlite`).
- `web/` Gleam + Lustre, **JavaScript target**: small islands + the admin SPA.
- `e2e/` Playwright UAT (TypeScript) acting as real visitors.
- Deploy: Fly.io (app + SQLite volume), Cloudflare (DNS/CDN/R2), Litestream backups.

## Commands
| Task | Command |
|---|---|
| Install deps | `make deps` |
| Format | `make fmt` |
| Lint | `make lint` |
| Unit/integration tests | `make test` |
| Run locally with sample data | `make run` → http://localhost:8080 |
| UAT (needs app running with `-tags devauth`) | `make uat` |

## Rules
1. **Tests first.** New behaviour starts as a failing test. Never delete or weaken a test to make it pass; if a test is wrong, explain why in the PR.
2. **Never send prices to guests**: not in HTML, JSON, JSON-LD, facets, sort order or alt text.
3. **Security headers on every response** (DESIGN §7). No `unsafe-inline` or `unsafe-eval`.
4. **No JavaScript on content pages** (home, artwork, artist). Islands only where DESIGN §3 lists them.
5. The `devauth` build tag is for UAT only. Never set it in the Dockerfile, fly.toml or any deploy workflow.
6. Secrets live only in Fly secrets and GitHub secrets. Never commit `.env`.
7. Keep PRs small and stacked: one milestone per branch, based on the previous one (DESIGN §17).
8. Every PR description has **What / Why / How tested / Screenshots (from UAT)**.
9. Accessibility: WCAG 2.2 AA. Use semantic HTML, labels on every input, visible focus, and 44 px tap targets.

## Review gates
CI (lint + tests) → independent AI review (`ai-review.yml`) → UAT (`uat.yml`) → owner approval.
In Codespaces, push through the gate with `git push no-mistakes` (see `.no-mistakes.yaml`).
