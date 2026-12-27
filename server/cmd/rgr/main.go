// Command rgr runs the RGR Fine Arts web server.
//
// Configuration is entirely via environment variables (see .env.example):
//
//	APP_ENV        dev | test | staging | production
//	BASE_URL       public origin, e.g. https://rgrfinearts20.fly.dev
//	IMG_BASE       image origin (default BASE_URL/img, served from disk)
//	MEDIA_DIR      image files (default: "media" beside the database)
//	R2_ACCOUNT_ID / R2_ACCESS_KEY_ID / R2_SECRET_ACCESS_KEY / R2_IMAGES_BUCKET /
//	R2_PRIVATE_BUCKET  store images in R2 instead (IMG_BASE is then required)
//	DB_PATH        SQLite file (default /data/rgr.db)
//	ADMIN_EMAILS   comma-separated admin allow-list
//	SESSION_KEY    32+ random bytes, base64 (state cookie HMAC)
//	GOOGLE_CLIENT_ID / GOOGLE_CLIENT_SECRET
//	APPLE_CLIENT_ID / APPLE_TEAM_ID / APPLE_KEY_ID / APPLE_PRIVATE_KEY
//	RESEND_API_KEY / NOTIFY_EMAIL / BUTTONDOWN_API_KEY / TURNSTILE_SECRET
//	TRUST_PROXY    1 = trust CF-Connecting-IP / Fly-Client-IP (set on Fly only)
//	SEED_FIXTURES  path to fixtures JSON (any env except production)
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/inquiry"
	"github.com/pantherhawk/rgrfineart/server/internal/media"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
	"github.com/pantherhawk/rgrfineart/server/internal/store"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// sessionKey decodes SESSION_KEY (base64, >= 32 bytes). Outside production and
// staging a missing key is replaced by a random one for the life of the process.
func sessionKey(v string, env seo.Env) ([]byte, error) {
	if v == "" {
		if env == seo.EnvProd || env == seo.EnvStaging {
			return nil, errors.New("required in production and staging")
		}
		k := make([]byte, 32)
		_, err := rand.Read(k)
		return k, err
	}
	k, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, fmt.Errorf("not valid base64: %w", err)
	}
	if len(k) < 32 {
		return nil, errors.New("must decode to at least 32 bytes")
	}
	return k, nil
}

// providersFromEnv enables a provider only when all of its settings are present.
func providersFromEnv(baseURL string, env seo.Env) (map[string]auth.Verifier, error) {
	out := map[string]auth.Verifier{}
	if id, secret := os.Getenv("GOOGLE_CLIENT_ID"), os.Getenv("GOOGLE_CLIENT_SECRET"); id != "" && secret != "" {
		out["google"] = auth.NewGoogle(id, secret, baseURL+"/auth/google/callback")
	}
	k := auth.AppleKey{ClientID: os.Getenv("APPLE_CLIENT_ID"), TeamID: os.Getenv("APPLE_TEAM_ID"),
		KeyID: os.Getenv("APPLE_KEY_ID"), PrivateKey: os.Getenv("APPLE_PRIVATE_KEY")}
	if k.ClientID != "" && k.TeamID != "" && k.KeyID != "" && k.PrivateKey != "" {
		a, err := auth.NewApple(k, baseURL+"/auth/apple/callback")
		if err != nil {
			return nil, err
		}
		out["apple"] = a
	}
	// The fake provider exists only in devauth (UAT) builds, never in production or staging.
	if dev := auth.DevVerifier(); dev != nil && env != seo.EnvProd && env != seo.EnvStaging {
		out["dev"] = dev
	}
	return out, nil
}

// inquiries builds the contact-form service. Without RESEND_API_KEY mail is
// only logged (inquiries are still saved). Turnstile is not wired yet: its
// widget needs a CSP change that the owner has to approve (see the M5 PR).
func inquiries(st *store.Store, log *slog.Logger) *inquiry.Service {
	var mailer inquiry.Mailer = inquiry.LogMailer{Log: log}
	if key := os.Getenv("RESEND_API_KEY"); key != "" {
		mailer = inquiry.Resend{APIKey: key, From: env("MAIL_FROM", "RGR Fine Arts <onboarding@resend.dev>")}
	} else {
		log.Warn("RESEND_API_KEY not set: inquiry emails are logged, not sent")
	}
	if os.Getenv("TURNSTILE_SECRET") != "" {
		log.Warn("TURNSTILE_SECRET is set but ignored until the Turnstile CSP change is approved")
	}
	return &inquiry.Service{
		Repo: st, Mail: mailer, Captcha: inquiry.AllowAll{},
		Limit: inquiry.NewLimiter(inquiryBurst, 2*time.Minute), Notify: env("NOTIFY_EMAIL", "owner@rgrfinearts.test"),
		Now: time.Now,
	}
}

// imageStorage picks R2 when it is fully configured, otherwise local disk
// (with a handler to serve it).
func imageStorage(dbPath, imgBase string) (media.Storage, http.Handler, error) {
	r2 := &media.R2{AccessKey: os.Getenv("R2_ACCESS_KEY_ID"), SecretKey: os.Getenv("R2_SECRET_ACCESS_KEY"),
		Public: os.Getenv("R2_IMAGES_BUCKET"), Private: os.Getenv("R2_PRIVATE_BUCKET")}
	if r2.Public == "" && r2.Private == "" {
		local := media.NewLocal(env("MEDIA_DIR", filepath.Join(filepath.Dir(dbPath), "media")))
		return local, local.Handler(), nil
	}
	account := os.Getenv("R2_ACCOUNT_ID")
	if account == "" || r2.AccessKey == "" || r2.SecretKey == "" || r2.Public == "" || r2.Private == "" ||
		r2.Public == r2.Private || imgBase == "" {
		return nil, nil, errors.New("R2 images need R2_ACCOUNT_ID, both keys, two different buckets and IMG_BASE")
	}
	r2.Endpoint = "https://" + account + ".r2.cloudflarestorage.com"
	return r2, nil, nil
}

// purgeSessions removes expired session rows once an hour.
func purgeSessions(ctx context.Context, st *store.Store, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := st.PurgeExpiredSessions(ctx); err != nil {
				log.Warn("purge sessions", "err", err)
			} else if n > 0 {
				log.Info("purged sessions", "n", n)
			}
		}
	}
}

// maintainAnalytics rolls up and prunes page views at start and then daily.
func maintainAnalytics(ctx context.Context, st *store.Store, log *slog.Logger) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if err := st.MaintainAnalytics(ctx, time.Now()); err != nil {
			log.Warn("analytics maintenance", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPath := env("DB_PATH", "/data/rgr.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		log.Error("open store", "err", err)
		os.Exit(1)
	}
	defer func() { _ = st.Close() }()
	if fx := os.Getenv("SEED_FIXTURES"); fx != "" {
		if env("APP_ENV", "dev") == "production" {
			log.Error("SEED_FIXTURES must not be set in production")
			os.Exit(1)
		}
		if err := st.LoadFixtures(ctx, fx); err != nil {
			log.Error("seed", "err", err)
			os.Exit(1)
		}
	}

	appEnv := seo.Env(env("APP_ENV", "dev"))
	baseURL := env("BASE_URL", "http://localhost:8080")
	key, err := sessionKey(os.Getenv("SESSION_KEY"), appEnv)
	if err != nil {
		log.Error("SESSION_KEY", "err", err)
		os.Exit(1)
	}
	providers, err := providersFromEnv(baseURL, appEnv)
	if err != nil {
		log.Error("auth providers", "err", err)
		os.Exit(1)
	}
	names := make([]string, 0, len(providers))
	for n := range providers {
		names = append(names, n)
	}
	log.Info("auth providers", "enabled", names)

	storage, imageFiles, err := imageStorage(dbPath, os.Getenv("IMG_BASE"))
	if err != nil {
		log.Error("image storage", "err", err)
		os.Exit(1)
	}

	h := web.New(web.Deps{
		Admin:      st,
		Analytics:  st,
		Media:      storage,
		ImageFiles: imageFiles,
		Config: web.Config{
			Env:     appEnv,
			BaseURL: baseURL,
			ImgBase: env("IMG_BASE", strings.TrimSuffix(baseURL, "/")+"/img"),
		},
		Catalog:     st,
		Sessions:    st,
		Favorites:   st,
		Accounts:    st,
		Inquiries:   inquiries(st, log),
		TrustProxy:  os.Getenv("TRUST_PROXY") == "1",
		Providers:   providers,
		SessionKey:  key,
		AdminEmails: auth.ParseAllowList(os.Getenv("ADMIN_EMAILS")),
		Log:         log,
	})
	go purgeSessions(ctx, st, log)
	go maintainAnalytics(ctx, st, log)

	srv := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}
