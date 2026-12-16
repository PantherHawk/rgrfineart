# RGR Fine Arts — Design Document

Status: **Draft for review** · Author: Claude · Date: 2026-11-28
Repo: `pantherhawk/rgrfineart` · Staging: `rgrfinearts20.fly.dev`

This document is the contract for implementation. The tests in this repo were written against it *before* any implementation exists; every test currently fails (or is skipped with a reason) until its milestone lands.

---

## 1. Goals and non-goals

**Goals**

1. A sleek, minimalist, image-first showcase for Robert Rosenthal Fine Arts (American art, 19th–20th c., focus 1900–1950).
2. Fast: server-rendered HTML, near-zero JavaScript on public pages, aggressive CDN caching.
3. Secure by default: OAuth sign-in, least-privilege admin, strict CSP, no secrets in the repo.
4. Know who visits: first-party, cookie-free analytics plus per-user activity for signed-in collectors.
5. Strong SEO, including preserving search ranking from the current WordPress URLs.
6. Installable on phones (PWA) with a path to app-store wrappers.
7. Cheap to run (target **< $10/month**) with documented upgrade paths.
8. Fully cloud-developed: nothing installed on the owner's machine.

**Non-goals (for v1)**

- Online checkout/payments (sales are by inquiry; Stripe is a later milestone).
- Multi-language, multi-currency.
- Native iOS/Android apps (PWA first; Capacitor wrapper later).
- Consignment/invoicing back office.

## 2. Decisions captured from the Q&A

| # | Topic | Decision |
|---|---|---|
| 1 | Migration | Small hand-collected sample now (`server/testdata/fixtures/catalog.json`); full scrape/import later via `cmd/import`. |
| 2 | Artwork fields | Artist, nationality & life dates, title, medium, date, dimensions, edition/state, signed, condition, provenance, catalogue raisonné refs, subjects, price / price on request, status (available / on hold / sold), multiple images. |
| 3 | Selling | Prices shown (to signed-in users) + inquiry to buy. |
| 4 | Gating | Prices and early previews require sign-in; separate admin area. |
| 5 | Providers | Google and Apple (OIDC). |
| 6 | Admin | Built-in admin; email allow-list; automatic image processing. |
| 7 | Pages | About, How to Purchase, Sell to Us. (No Shows page in v1.) |
| 8 | Newsletter | Buttondown. |
| 9 | Contact | Inquiries stored in DB + emailed via Resend; no phone shown. |
| 10 | Search | Full-text + facets: artist, subject, medium, decade, price band, availability. |
| 11–13 | Design | Fresh design, gallery-white, serif; best ideas from the reference sites (see §8). |
| 14 | Accessibility | WCAG 2.2 AA. |
| 15 | Language | English only. |
| 16 | Mobile | PWA now; Capacitor wrapper later. |
| 17 | Stack | Go server + Gleam (Lustre) front-end islands and admin SPA. |
| 18 | DB | SQLite + Litestream (to R2). |
| 19 | Hosting | Fly.io + Cloudflare (DNS/CDN) + R2 (images, backups). |
| 20 | Domain | Do **not** touch GoDaddy/rgrfinearts.com yet. Staging on `rgrfinearts20.fly.dev`; optionally buy `rgrfinearts20.com` and put it on Cloudflare. Cut over the real domain at launch. |
| 21 | Environments | Staging auto-deploys from `main`; production deploys from tags `v*`. |
| 22–23 | Analytics | First-party, cookie-free, built in (see §11) → no cookie banner. |
| 24 | SEO | SSR, JSON-LD, sitemap, OG, 301s from every legacy URL. |
| 25 | Dev env | All work in cloud: this agent's workspace + GitHub Codespaces devcontainer. |
| 26 | Process | Stacked branches/PRs; each PR gets CI, an independent AI review, and UAT. |
| 27 | Order | Design + failing tests reviewed first (this PR stack), then implementation. |
| 28 | Agentic stack | Adopt Kun Chen's (kunchenguid) tooling where it fits (see §15). |

**One deliberate deviation:** Q22's default was self-hosted Umami. Umami needs its own Postgres/MySQL (≈ +$5–40/month) and another service to patch. A small built-in analytics module (§11) gives the same cookie-free page-view data *plus* the signed-in-user activity you asked for, at $0 extra. Umami remains a drop-in option later.

## 3. Architecture

```mermaid
flowchart LR
  V[Visitor browser / PWA] -->|HTTPS| CF[Cloudflare<br/>DNS · CDN · WAF · Turnstile]
  CF -->|cache miss| FLY
  CF -->|img.rgrfinearts…| R2[(Cloudflare R2<br/>image variants)]
  subgraph FLY[Fly.io machine · shared-cpu-1x]
    GO[Go server<br/>net/http · html/template]
    DB[(SQLite + FTS5<br/>on Fly volume)]
    LS[Litestream]
    GO --- DB
    LS --- DB
  end
  LS -->|WAL stream| R2B[(R2 backup bucket)]
  GO -->|OIDC| IDP[Google / Apple]
  GO -->|email| RS[Resend]
  GO -->|subscribe| BD[Buttondown]
  GO -->|upload variants| R2
```

### Why "Go renders, Gleam enhances"

Gleam compiles to Erlang *or* JavaScript, not to Go, so it cannot render inside the Go process. Options considered:

| Option | SEO | JS shipped | Moving parts | Verdict |
|---|---|---|---|---|
| A. Go SSR (`html/template`) + Lustre **islands** for interactive bits + Lustre **SPA** for admin | Excellent | ~0 KB on most pages; ~25 KB on search | 1 service | **Chosen** |
| B. Lustre SSR on BEAM (Wisp) as the web tier, Go as API | Excellent | Similar | 2 services, 2 runtimes in prod | More cost/ops |
| C. Lustre SPA for everything, Go JSON API | Poor without prerender | 60–100 KB | 1 service | Hurts SEO/perf |

With A, every public page is complete HTML from Go (fast first paint, perfect for crawlers). Lustre components mount onto `<div data-island="…">` elements and receive their initial state as embedded JSON, so they hydrate without an extra request. Pages work with JS disabled (search falls back to a normal `GET /search?…` form).

**Islands (Gleam/Lustre, JS target):**
- `search` — instant faceted filtering on `/artworks` and `/search`.
- `viewer` — full-screen image viewer with pinch/zoom; deep zoom of high-res only for signed-in users.
- `favorites` — heart toggle + "My collection" list (signed-in).
- `inquiry` — progressive-enhanced inquiry form with inline validation.

**Admin SPA (Gleam/Lustre):** `/admin` — artworks, artists, subjects, images (drag-drop upload), inquiries inbox, users, analytics dashboard. Talks to `/api/admin/*` JSON endpoints.

### Repository layout

```
.
├── AGENTS.md / CLAUDE.md        # agent operating manual (one file, symlinked)
├── docs/DESIGN.md               # this file
├── server/                      # Go module
│   ├── cmd/rgr/                 # main: HTTP server
│   ├── cmd/import/              # legacy WordPress importer (later milestone)
│   ├── internal/catalog/        # domain types, slugs, price/date formatting, filters
│   ├── internal/store/          # SQLite repository, migrations, FTS search
│   ├── internal/auth/           # OIDC, sessions, roles, CSRF
│   ├── internal/web/            # handlers, templates, middleware
│   ├── internal/seo/            # sitemap, JSON-LD, legacy redirects
│   ├── internal/analytics/      # cookie-free visitor hashing, bot filter, rollups
│   ├── internal/inquiry/        # validation, rate limiting, mail/newsletter adapters
│   ├── internal/media/          # image validation + variant generation
│   └── testdata/fixtures/       # sample catalog
├── web/                         # Gleam project (target = javascript)
│   ├── src/rgr_web/islands/…    # search, viewer, favorites, inquiry
│   ├── src/rgr_web/admin/…      # admin SPA
│   └── test/
├── e2e/                         # Playwright UAT (TypeScript)
├── Dockerfile · fly.toml · fly.staging.toml · litestream.yml
├── .devcontainer/               # Codespaces: Go, Gleam, Erlang, Node, Playwright, flyctl, agent tools
└── .github/workflows/           # ci, uat, ai-review, deploy-staging, deploy-prod, codeql
```

## 4. Data model (SQLite)

```sql
CREATE TABLE artists (
  id            INTEGER PRIMARY KEY,
  slug          TEXT NOT NULL UNIQUE,
  sort_name     TEXT NOT NULL,          -- "Bacon, Peggy"
  display_name  TEXT NOT NULL,          -- "Peggy Bacon"
  nationality   TEXT NOT NULL DEFAULT '',
  born          INTEGER, died INTEGER,
  bio_md        TEXT NOT NULL DEFAULT '',
  legacy_path   TEXT UNIQUE,
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL
);

CREATE TABLE subjects (id INTEGER PRIMARY KEY, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL UNIQUE);

CREATE TABLE artworks (
  id            INTEGER PRIMARY KEY,
  slug          TEXT NOT NULL UNIQUE,
  artist_id     INTEGER NOT NULL REFERENCES artists(id),
  title         TEXT NOT NULL,
  category      TEXT NOT NULL CHECK (category IN ('prints','paintings','works-on-paper','sculpture','art-books')),
  medium        TEXT NOT NULL DEFAULT '',
  date_text     TEXT NOT NULL DEFAULT '',   -- as catalogued: "ca. 1935"
  year          INTEGER,                    -- normalized for sort/decade facet
  dimensions    TEXT NOT NULL DEFAULT '',
  edition       TEXT NOT NULL DEFAULT '',
  signed        TEXT NOT NULL DEFAULT '',
  condition     TEXT NOT NULL DEFAULT '',
  provenance    TEXT NOT NULL DEFAULT '',
  refs          TEXT NOT NULL DEFAULT '',   -- catalogue raisonné, e.g. "Flint 55"
  notes_md      TEXT NOT NULL DEFAULT '',
  framed        INTEGER NOT NULL DEFAULT 0,
  price_cents   INTEGER,                    -- NULL = price on request
  status        TEXT NOT NULL CHECK (status IN ('draft','preview','available','on_hold','sold')),
  published_at  TEXT,                       -- public from this time; 'preview' = signed-in only
  legacy_path   TEXT UNIQUE,
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE artwork_subjects (artwork_id INTEGER REFERENCES artworks(id) ON DELETE CASCADE,
                               subject_id INTEGER REFERENCES subjects(id) ON DELETE CASCADE,
                               PRIMARY KEY (artwork_id, subject_id));
CREATE TABLE images (
  id INTEGER PRIMARY KEY, artwork_id INTEGER NOT NULL REFERENCES artworks(id) ON DELETE CASCADE,
  position INTEGER NOT NULL, key TEXT NOT NULL UNIQUE,   -- content hash
  width INTEGER NOT NULL, height INTEGER NOT NULL, alt TEXT NOT NULL DEFAULT '',
  lqip TEXT NOT NULL DEFAULT ''                          -- tiny base64 blur placeholder
);
CREATE VIRTUAL TABLE artworks_fts USING fts5(title, artist, medium, subjects, notes,
                                             content='', contentless_delete=1,   -- re-index a row without its old text
                                             tokenize='porter unicode61');

CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL, email_verified INTEGER NOT NULL DEFAULT 0,
                    name TEXT NOT NULL DEFAULT '',
                    role TEXT NOT NULL CHECK (role IN ('collector','admin')),
                    created_at TEXT NOT NULL, last_seen_at TEXT);
-- Only verified emails are unique, so an unverified identity can neither collide with nor link to a verified account.
CREATE UNIQUE INDEX users_verified_email ON users(email) WHERE email_verified = 1;
CREATE TABLE identities (provider TEXT NOT NULL, subject TEXT NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id),
                         PRIMARY KEY (provider, subject));
CREATE TABLE sessions (id_hash BLOB PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
                       csrf TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL, ua TEXT, ip_prefix TEXT);
CREATE TABLE favorites (user_id INTEGER, artwork_id INTEGER, created_at TEXT, PRIMARY KEY (user_id, artwork_id));
CREATE TABLE inquiries (id INTEGER PRIMARY KEY, artwork_id INTEGER, user_id INTEGER, kind TEXT NOT NULL
                        CHECK (kind IN ('purchase','general','sell')), name TEXT, email TEXT NOT NULL,
                        message TEXT NOT NULL, created_at TEXT NOT NULL, handled_at TEXT);
CREATE TABLE pageviews (ts TEXT NOT NULL, path TEXT NOT NULL, visitor TEXT NOT NULL, user_id INTEGER,
                        referrer_host TEXT, country TEXT, device TEXT);   -- raw, 90-day retention
CREATE TABLE pageviews_daily (day TEXT, path TEXT, views INTEGER, visitors INTEGER, PRIMARY KEY (day, path));
```

Visibility rule (single function, heavily tested — `catalog.Visible`):

| status | guest | collector | admin |
|---|---|---|---|
| draft | ✗ | ✗ | ✓ |
| preview | ✗ (listed as "Collector preview — sign in") | ✓ | ✓ |
| available / on_hold | ✓ | ✓ | ✓ |
| sold | ✓ (marked Sold, no price) | ✓ | ✓ |

Price rule (`catalog.PriceLabel`): guests see **"Sign in for price"**; signed-in users see `$3,500`, or **"Price on request"** when `price_cents IS NULL`; sold works show **"Sold"** to everyone.

## 5. URLs and pages

| Route | Page | Auth | Cache |
|---|---|---|---|
| `/` | Home: hero work, Recent Acquisitions, browse by subject | public | CDN 5 min + SWR |
| `/artworks` | All works grid + facets (`?artist=&subject=&category=&decade=&price=&status=&sort=`) | public | CDN 5 min |
| `/artworks/{slug}` | Artwork detail (same path as legacy → no redirect needed) | public / preview gated | CDN 5 min (vary by "signed-in" via bypass cookie) |
| `/artists` | A–Z artist index | public | CDN 1 h |
| `/artists/{slug}` | Artist bio + works | public | CDN 5 min |
| `/subjects/{slug}` | Subject listing (same as legacy) | public | CDN 5 min |
| `/prints`, `/paintings`, `/works-on-paper`, `/sculpture`, `/art-books` | Category listings | public | CDN 5 min |
| `/recent` | Recent Acquisitions | public | CDN 5 min |
| `/search?q=` | Full-text search | public | no CDN |
| `/about`, `/how-to-purchase`, `/sell-to-us`, `/contact` | Static content (Markdown in DB, edited in admin) | public | CDN 1 h |
| `/signin`, `/auth/{provider}/callback`, `/signout` | OIDC | — | no-store |
| `/account`, `/account/favorites` | Profile, favorites, inquiry history | collector | no-store |
| `/admin/*` | Admin SPA | admin | no-store |
| `/api/…` | JSON for islands/admin | varies | no-store |
| `/sitemap.xml`, `/robots.txt`, `/manifest.webmanifest`, `/sw.js` | SEO/PWA | public | CDN 1 h |
| `/healthz` | Liveness + DB check | public | no-store |

Signed-in HTML is never cached at the CDN: the server sets `Cache-Control: private, no-store` whenever a session is present, and Cloudflare is configured to bypass cache when the `__Host-rgr_s` cookie exists.

**Legacy redirects (301, permanent):** `/category_new/{slug}/` → `/artists/{slug}`, `/main-categories/{cat}/` → `/{cat}`, `/artists-names/` → `/artists`, `/latest-releases/` → `/recent`, `/contact-us/` → `/contact`, `/artworks/{slug}/` → `/artworks/{slug}` (trailing-slash normalisation), `/wp-content/uploads/*` → matching image on R2 when known, else `/artworks`. The importer records every legacy path so redirects are exact, not pattern guesses.

## 6. Authentication and authorization

- **Protocol:** OpenID Connect authorization-code flow with **PKCE** and `state` + `nonce`, for Google and Sign in with Apple. Library: `golang.org/x/oauth2` + `github.com/coreos/go-oidc/v3`.
- **Account linking:** `identities(provider, subject)` → `users`. A new identity with a **verified** email matching an existing user links to it; unverified emails never link and never grant admin.
- **Roles:** `collector` (anyone who signs in) and `admin` (email in the `ADMIN_EMAILS` allow-list secret **and** `email_verified=true`). The role is re-evaluated at every sign-in, so removing an email from the list revokes admin on the next session.
- **Sign in with Apple callback:** Apple only returns name and email with `response_mode=form_post`, so its callback is a **cross-site POST** to `/auth/apple/callback`. Consequences, all deliberate: (1) the short-lived (≤ 10 min) flow-state cookie `__Host-rgr_oidc` is `SameSite=None; Secure; HttpOnly` for Apple and `Lax` for Google; (2) the callback is the one route exempt from the `Origin`/`Sec-Fetch-Site` check, because the sealed state (HMAC, expiry, nonce, PKCE verifier) is what authenticates it and a bad or missing state is a `400`; (3) the session cookie is set on the response and stays `SameSite=Lax`, since the redirect that follows is a normal top-level navigation. Apple sends the user's name only on the first authorization, so we store it then.
- **Sessions:** 32 random bytes → cookie `__Host-rgr_s` (`Secure; HttpOnly; SameSite=Lax; Path=/`). Only the SHA-256 hash is stored. 30-day sliding expiry for collectors; 12 h absolute for admins. Sign-out deletes the row.
- **CSRF:** per-session token required on every non-GET request (header `X-CSRF-Token` or form field), plus an `Origin`/`Sec-Fetch-Site` check.
- **Test-only auth:** a fake OIDC provider exists **only** under the `devauth` build tag. The production Docker build does not set the tag, and a test asserts that the production binary exposes no `/auth/dev` route.

## 7. Security baseline

| Control | Implementation |
|---|---|
| Transport | HTTPS only; HSTS `max-age=63072000; includeSubDomains; preload` |
| CSP | `default-src 'self'; script-src 'self' 'nonce-…'; img-src 'self' https://img.<domain> data:; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self' https://appleid.apple.com https://accounts.google.com` |
| Other headers | `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy` (camera, mic, geolocation off), `Cross-Origin-Opener-Policy: same-origin` |
| Input | All SQL parameterised; templates auto-escape; Markdown rendered with an allow-list sanitiser |
| Abuse | Per-IP token bucket on `/api/inquiries`, `/signin`, `/search` (in-memory; fine for one machine); Cloudflare Turnstile (free) on inquiry and newsletter forms; honeypot field |
| Uploads | Admin only; 40 MB cap; magic-byte check (JPEG/PNG/TIFF/WebP); decoded and **re-encoded** (strips EXIF/GPS); stored under a content-hash key |
| Secrets | Fly secrets / GitHub encrypted secrets only; `gitleaks` in CI |
| Supply chain | Dependabot; `govulncheck`; `npm audit` (all e2e packages are dev dependencies); CodeQL; actions pinned to major versions now, switched to commit SHAs in M8; minimal Alpine runtime image (a shell is needed for the Litestream restore step). Fly mounts volumes root-owned, so `deploy/run.sh` starts as root only to `chown` `/data`, then re-execs as the unprivileged `rgr` user via `su-exec`; Litestream and the app never run as root, and CI asserts it |
| Backups | Litestream (pinned **0.3.x**) continuous to R2; daily snapshot retention 30 days. `deploy/run.sh` runs `litestream restore -if-db-not-exists -if-replica-exists` before `replicate -exec`, so an empty volume is rebuilt from R2 on boot (plain `replicate -exec` does **not** restore; `replicate -restore-if-db-not-exists` only exists from 0.5.6). Restore tested in CI weekly |
| Privacy | Raw IPs never stored (see §11); inquiry data deletable from admin |

## 8. Visual design

The design takes the best ideas from the three reference sites and leaves the clutter behind:

- **From William P. Carl:** scholarly captions (artist, nationality, life dates · title · medium · date), a *Recent Acquisitions* page, *How to Purchase* and *Sell to Us* pages, a newsletter signup, and an accessibility-first stance.
- **From The Annex Galleries:** thorough catalogue fields (edition, state, catalogue raisonné references, condition, provenance) and browsing by artist and by subject.
- **From Fine Art America:** an image-first grid with generous thumbnails, faceted filtering, and a fast full-screen viewer. Left out: banner ads, upsells, and visual noise.

**Design language "Gallery White":**
- Colours: background `#FFFFFF`; text `#111111`; muted text `#6B6B6B`; hairlines `#E6E6E6`; one accent, deep oxblood `#6E1E1E`, used only for links on hover and the "On hold" badge. Dark mode mirrors these with true black and warm grey.
- Type: self-hosted **Newsreader** (serif, for display and titles) and **Inter** (sans, for UI and captions), subset and `font-display: swap`, about 60 KB total.
- Layout: a 12-column fluid grid with 24/40/64 px gutters. Artworks always appear on a neutral field and are never cropped; thumbnails keep their true aspect ratio in a masonry-free justified grid.
- Motion: none beyond 150 ms fades, and `prefers-reduced-motion` is honoured.
- Header: wordmark on the left; *Artworks · Artists · Subjects · Recent · About*; a search icon; *Sign in* on the right. Collapses to a sheet menu on mobile.
- Artwork page: the image takes about 65% of the width on desktop and the full width on mobile. A caption column holds the price/CTA ("Inquire"), "♡ Save", and the details list. Below that come *More by this artist* and *Related subjects*.

## 9. Performance budget (enforced by tests)

| Metric | Budget |
|---|---|
| Server time (p95, warm) | < 50 ms for any public page |
| HTML (gzip) | < 30 KB per page |
| CSS (gzip, total) | < 15 KB |
| JS on artwork/artist/home pages | **0 KB** required (viewer is ~8 KB, loaded on first tap) |
| JS on search/listing pages | < 35 KB gzip |
| LCP (Moto G Power / slow 4G, Lighthouse) | < 2.0 s |
| CLS | < 0.05 (all images carry width/height + LQIP) |
| Lighthouse (Perf / A11y / Best Practices / SEO) | ≥ 95 / 100 / 100 / 100 |

Images are served at widths 320, 640, 960, 1280, 1920 and 2560 in AVIF, WebP and JPEG via `<picture>` with `srcset` and `sizes`. They come from R2 behind Cloudflare with `Cache-Control: public, max-age=31536000, immutable`; keys are content hashes, so no cache purges are ever needed. High-resolution 2560 px and deep-zoom variants are served only through a signed short-TTL URL for signed-in users (Q4).

## 10. Search

SQLite FTS5 handles text search (porter stemming, prefix matching, `bm25` ranking with title and artist weighted ×3). Facet counts come from one grouped query per facet on the filtered set, which is fast at this catalogue size (< 10k works). The `search` island calls `GET /api/search?…` with 150 ms debounce and keeps the URL in sync so results are shareable and crawlable.

## 11. Analytics: who visits

**Anonymous visitors (cookie-free, à la Plausible):**
`visitor = hex(sha256(daily_salt || ip || user_agent || host))[:16]`. The salt rotates every 24 h and the old one is deleted, so no one can correlate visitors across days or recover an IP. No cookies or local storage are used, so no consent banner is needed.

**Which IP:** behind Cloudflare, `Fly-Client-IP` is Cloudflare's edge address, so the real visitor is `CF-Connecting-IP`. The server reads `CF-Connecting-IP` first, then `Fly-Client-IP` (staging, which is not proxied), then the socket address. Proxy headers are trusted only when `TRUST_PROXY=1` (set in the Fly configs), because anyone can forge them otherwise. Rate limits use the same function.
- Recorded server-side in middleware for HTML GETs (no JS beacon, so ad-blockers don't skew it). Each row stores path, referrer host, coarse device class (mobile/tablet/desktop from the UA), and country (from Cloudflare's `CF-IPCountry` header).
- Bots are excluded with a UA deny-list, `Sec-Purpose: prefetch`, and HEAD requests. Bots are counted separately so you can see crawler activity (for SEO).
- Rollup to `pageviews_daily` runs nightly. Raw rows are kept for 90 days.

**Signed-in users:** the admin *People* view shows each collector's name, email, sign-up date, last seen, works viewed, favorites, and inquiries. This is disclosed in the privacy policy.

**Dashboard (admin):** visitors and views over time, top works, top artists, top referrers, search terms with zero results (to show what people want that isn't listed), countries, and devices.

Optional and free: Cloudflare Web Analytics can be switched on as an independent cross-check.

## 12. SEO

- Every public page is server-rendered with a unique `<title>` and meta description, a canonical URL, Open Graph and Twitter tags, and a 1200×630 OG image (the artwork itself, letterboxed).
- JSON-LD on each page type:
  - Home: `ArtGallery` (Organization)
  - Artwork pages: `VisualArtwork` (creator, dateCreated, artMedium, artEdition, width/height) plus an `Offer` only when available. No price appears in JSON-LD, because prices are gated.
  - Artist pages: `Person` (birthDate, deathDate, nationality)
  - All pages: `BreadcrumbList`
- `sitemap.xml` is generated from the DB and includes only public works and artists, with `lastmod`. It also includes an image sitemap.
- `robots.txt` disallows `/admin`, `/account` and `/api`. Staging sends `X-Robots-Tag: noindex` and a `robots.txt` that disallows everything, so staging never competes with production.
- Legacy 301s are covered in §5. At cutover, Search Console gets the new sitemap and a change-of-address check.

## 13. Mobile (PWA)

`manifest.webmanifest` (name, icons, theme colour), a service worker with a network-first strategy for HTML and cache-first for images and fonts, an offline page, and "Add to Home Screen". Lighthouse PWA checks are part of UAT. A later milestone wraps the same site with Capacitor for the App Store and Play Store. Apple requires Sign in with Apple when other social logins are offered, which is already planned.

## 14. Hosting, cost and scaling

**Start (target ≈ $3–6/month):**

| Item | Choice | Cost |
|---|---|---|
| App | Fly.io, 1× shared-cpu-1x 256 MB, region `iad` (US East) | ≈ $2.19/mo |
| Disk | 1 GB Fly volume for SQLite | ≈ $0.15/mo |
| Staging | Same size, auto-stop when idle | < $1/mo |
| Images + backups | Cloudflare R2 (10 GB/month free, zero egress fees) | $0 to start |
| DNS/CDN/WAF/Turnstile | Cloudflare Free | $0 |
| Email | Resend free tier (3k/month) | $0 |
| Newsletter | Buttondown free tier (100 subscribers), then paid | $0 → $9 |
| Domain `rgrfinearts20.com` (optional) | Cloudflare Registrar | ≈ $10/yr |

Fly.io pricing was checked on 2026-11-28 (fly.io/pricing). There is no free plan now, so a small always-on machine costs about $2/month.

**Scaling ladder (each step is a config change, not a rewrite):**

| Trigger | Step | Est. cost |
|---|---|---|
| p95 > 100 ms or memory > 80% | Bump to shared-cpu-1x 1 GB | ≈ $7/mo |
| Want zero-downtime deploys / HA | 2 machines; LiteFS or move to Postgres | +$7–40/mo |
| Many writers / reporting | **Neon** or **Fly Managed Postgres**; `store` already sits behind an interface | $0–38/mo |
| Heavy traffic spikes | Cloudflare cache rules already absorb most; add Cloudflare APO-style HTML caching or Workers | $0–20/mo |
| Cheapest fixed cost at scale | Hetzner CX22 VPS + Kamal deploys | ≈ €4–8/mo |
| Image volume > 10 GB | R2 at $0.015/GB-month | pennies |

## 15. Development workflow

### Stacked PRs
Each milestone is a branch based on the previous one (`m0-design` ← `m1-tests` ← `m2-skeleton` ← …). Every PR targets its parent branch. When a parent merges, the child is rebased onto `main`.

### Gates on every PR
1. **CI** (`ci.yml`): `gofmt`, `go vet`, `golangci-lint`, `go test -race -cover`, `govulncheck`; `gleam format --check`, `gleam test`; `tsc` + `eslint` for `e2e/`; `actionlint`; `gitleaks`.
2. **AI review** (`ai-review.yml`): `anthropics/claude-code-action` runs as an **independent reviewer**. It has a fresh context, a reviewer-only prompt, read-only permissions, and it posts review comments. It never pushes. Needs the `ANTHROPIC_API_KEY` repo secret.
3. **UAT** (`uat.yml`): builds the Docker image, starts it with seeded fixtures and the `devauth` fake provider, and runs Playwright **as real visitors**. Screenshots and traces are attached to the PR as artifacts, and a summary comment is posted. Personas:
   - **Guest:** browses, filters, searches, opens a work, sees "Sign in for price", sends an inquiry.
   - **Collector:** signs in, sees prices and previews, saves favourites, signs out.
   - **Admin:** creates an artist and an artwork, uploads an image, publishes, and it appears publicly.
   - **Mobile guest:** iPhone viewport, menu, viewer gestures, PWA installability.
   - **Crawler:** checks meta tags, JSON-LD validity, sitemap, legacy redirects, and noindex on staging.
   - **Accessibility:** axe-core with zero violations on every public template.
   - **Performance:** byte budgets from §9.
4. After merge to `main`, `deploy-staging.yml` deploys to `rgrfinearts20.fly.dev` and re-runs UAT against the live staging URL.
5. A tag `v*` triggers `deploy-prod.yml`, which requires a manual approval in the GitHub `production` environment.

### Kun Chen's agentic stack (kunchenguid)
I reviewed his public tools and adopt them where they fit a cloud-only workflow:

| Tool | What it is | How we use it |
|---|---|---|
| **AGENTS.md** convention | Agent operating manual | Root `AGENTS.md` (symlinked as `CLAUDE.md`) covering commands, architecture rules, test-first policy, and "never" rules. |
| **no-mistakes** | Local git proxy: you `git push no-mistakes`, it runs review/test/lint in a disposable worktree, forwards only when green, opens the PR, and repairs CI | Installed in the devcontainer, with `.no-mistakes.yaml` in the repo. Agents working in Codespaces push through it. GitHub Actions remains the source of truth. |
| **firstmate** | "Agent distro": one coordinator agent spawns crewmate agents in tmux and git worktrees and reports back with PRs | Optional, inside a Codespace, for running several milestones in parallel. Not needed for a single agent. |
| **gnhf** | Orchestrator for long-running agent tasks in iterative, committed steps | Optional, for overnight bulk work (for example the full legacy import). |
| **/kun skill** | Principal-engineer knowledge base skill | Optional; installed in the devcontainer for agents to consult. |

These tools run locally in a terminal, so their home here is the **Codespaces devcontainer**, not GitHub Actions. Nothing runs on your own machine.

## 16. Test plan (written first)

| Suite | Location | Runs in | Covers |
|---|---|---|---|
| Domain unit | `server/internal/catalog/*_test.go` | CI | slugs, visibility matrix, price labels, date→decade, caption formatting, filter parsing |
| Store integration | `server/internal/store/*_test.go` | CI | migrations, fixture load, CRUD, FTS ranking, facets, preview gating at the query level |
| Auth | `server/internal/auth/*_test.go` | CI | state/nonce/PKCE, session hashing and expiry, role from allow-list + `email_verified`, CSRF |
| Web/HTTP | `server/internal/web/*_test.go` | CI | status codes, gating, security headers, cache headers, legacy redirects, healthz |
| SEO | `server/internal/seo/*_test.go` | CI | sitemap contents, JSON-LD shape, robots per environment |
| Analytics | `server/internal/analytics/*_test.go` | CI | hashing, salt rotation, bot filter, device class, rollups |
| Inquiry | `server/internal/inquiry/*_test.go` | CI | validation, honeypot, rate limit, email sent via fake mailer |
| Media | `server/internal/media/*_test.go` | CI | type sniffing, size cap, EXIF stripping, variant widths |
| Front-end | `web/test/*_test.gleam` | CI | island view rendering, filter state → URL encoding, price label parity with Go |
| UAT | `e2e/tests/*.spec.ts` | UAT workflow | the personas in §15 |

Stubs exist so every Go test **compiles**. Each stub returns `ErrNotImplemented` or a zero value, so its tests fail on assertions, not on build errors. That keeps CI output readable while milestones land.

## 17. Milestones (one stacked PR each)

| M | Branch | Scope | Done when |
|---|---|---|---|
| 0 | `m0-design` | This document | Approved |
| 1 | `m1-tests` | All tests + compile stubs + CI/UAT/AI-review workflows + devcontainer + AGENTS.md | CI runs; failures are expected |
| 2 | `m2-catalog` | `catalog` + `store` + fixture seeding | Domain + store tests green |
| 3 | `m3-public-site` | Templates, CSS, public pages, SEO, redirects, headers | Web + SEO tests green; guest/crawler UAT green |
| 4 | `m4-auth` | OIDC, sessions, gating, favourites | Auth tests + collector UAT green |
| 5 | `m5-islands` | Gleam search, viewer, favourites, inquiry islands | Gleam tests + mobile UAT green |
| 6 | `m6-admin` | Admin SPA, image pipeline, R2 | Admin UAT green |
| 7 | `m7-analytics` | Middleware, rollups, dashboard | Analytics tests green |
| 8 | `m8-deploy` | Dockerfile, fly configs, Litestream, Cloudflare, staging live | Staging UAT green |
| 9 | `m9-import` | Full legacy scrape and import + redirect map | Redirect UAT on every legacy URL |
| 10 | `m10-launch` | Prod domain cutover, Search Console | Lighthouse budgets met in prod |

## 18. What you'll need to set up (one-time, about 30 minutes, all in a browser)

1. Install the Claude GitHub App on `pantherhawk/rgrfineart`.
2. Create a Fly.io account; add `FLY_API_TOKEN` as a repo secret.
3. Create a Cloudflare account; create R2 buckets `rgr-images` and `rgr-backups`; add `R2_*` secrets.
4. Create Google OAuth credentials and a Sign in with Apple service ID (Apple needs a $99/yr Apple Developer account). Google alone works until then.
5. Add `ANTHROPIC_API_KEY` as a repo secret (for the AI reviewer).
6. Create Resend and Buttondown accounts and add their keys.

I'll write a click-by-click checklist for each item in M8.

## 19. Risks and open items

- **Apple sign-in cost:** requires a paid Apple Developer account. Fallback: ship with Google, then add Apple.
- **Single-machine SQLite:** a deploy has a few seconds of downtime. That's acceptable for v1; the scaling ladder fixes it.
- **Gleam ecosystem maturity:** Lustre is stable, but it is a small ecosystem. Islands are deliberately small, so any one could be rewritten in plain TypeScript in a day if needed.
- **Image rights:** the legacy images are yours; the importer keeps originals in a private bucket.
