// Command rgr runs the RGR Fine Arts web server.
//
// Configuration is entirely via environment variables (see .env.example):
//
//	APP_ENV        dev | test | staging | production
//	BASE_URL       public origin, e.g. https://rgrfinearts20.fly.dev
//	IMG_BASE       image CDN origin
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
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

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

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, env("DB_PATH", "/data/rgr.db"))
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

	h := web.New(web.Deps{
		Config: web.Config{
			Env:     seo.Env(env("APP_ENV", "dev")),
			BaseURL: env("BASE_URL", "http://localhost:8080"),
			ImgBase: env("IMG_BASE", "http://localhost:8080/img"),
		},
		Catalog: st,
		// Sessions wired in M4.
	})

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
