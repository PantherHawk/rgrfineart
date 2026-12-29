# RGR Fine Arts

The new site for **Robert Rosenthal Fine Arts**: American art of the 19th and 20th centuries.

- **Design (start here):** [`docs/DESIGN.md`](docs/DESIGN.md)
- **For agents:** [`AGENTS.md`](AGENTS.md)
- **Set up staging:** [`docs/SETUP.md`](docs/SETUP.md)
- **Staging:** https://rgrfinearts20.fly.dev (once M8 lands)

| Part | Tech |
|---|---|
| Server | Go · `net/http` · `html/template` · SQLite (FTS5) · Litestream |
| Front-end islands & admin | Gleam · Lustre (JavaScript target) |
| UAT | Playwright acting as real visitors |
| Hosting | Fly.io · Cloudflare (DNS, CDN, R2) |

## Develop in the cloud
Open this repo in **GitHub Codespaces** (Code → Codespaces → Create). The devcontainer installs everything. Then:

```sh
make test     # Go + Gleam tests
make run      # http://localhost:8080 with sample data
make uat      # Playwright user-acceptance tests
```
