# Setting up staging (one time, about 30 minutes)

Do these in order. Commands run in a GitHub Codespace on this repo, which already has `flyctl`.
Never paste a key or password into chat, an issue or a file in the repo.

## 1. Fly.io (required)
1. Create an account at fly.io and add a payment card.
2. In the Codespace: `fly auth login`
3. `fly apps create rgrfinearts20`
4. `fly secrets set --stage -a rgrfinearts20 SESSION_KEY="$(openssl rand -base64 32)" ADMIN_EMAILS=you@example.com`
   (use your own Google account address)
5. `fly tokens create deploy -a rgrfinearts20`
6. In GitHub: Settings → Secrets and variables → Actions → New repository secret, named `FLY_API_TOKEN`.
7. In GitHub: Actions → **Deploy staging** → Run workflow. It deploys, then tests the live site.

Staging now runs at https://rgrfinearts20.fly.dev with sample works and **no backups**.

## 2. Cloudflare R2 backups (required before real data)
1. Create a Cloudflare account and an R2 bucket named `rgr-backups`.
2. Create an R2 API token with read and write access to that bucket only.
3. `fly secrets set -a rgrfinearts20 R2_ACCOUNT_ID=... LITESTREAM_ACCESS_KEY_ID=... LITESTREAM_SECRET_ACCESS_KEY=...`

Production will not start without these.

## 3. R2 images (optional for staging)
Without this, uploaded images are kept on the Fly volume, which is **not** backed up.
1. Create two buckets: `rgr-images` (public, with a public URL) and `rgr-originals` (no public access).
2. Create a second R2 token for those two buckets.
3. `fly secrets set -a rgrfinearts20 R2_ACCESS_KEY_ID=... R2_SECRET_ACCESS_KEY=... R2_IMAGES_BUCKET=rgr-images R2_PRIVATE_BUCKET=rgr-originals IMG_BASE=https://...`

`R2_ACCOUNT_ID` from step 2 is needed too.

## 4. Google sign-in (needed to reach /admin)
1. In Google Cloud Console, create an OAuth client of type "Web application".
2. Redirect URI: `https://rgrfinearts20.fly.dev/auth/google/callback`
3. `fly secrets set -a rgrfinearts20 GOOGLE_CLIENT_ID=... GOOGLE_CLIENT_SECRET=...`

## 5. Email (optional for staging)
`fly secrets set -a rgrfinearts20 RESEND_API_KEY=... NOTIFY_EMAIL=you@example.com`
Until then, inquiries are saved and shown in /admin but no email is sent.
