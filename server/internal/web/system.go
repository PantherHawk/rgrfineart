package web

import (
	"encoding/json"
	"net/http"

	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if err := s.Catalog.Ping(r.Context()); err != nil {
		s.log.Error("healthz", "err", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func (s *server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(seo.Robots(s.Config.Env, s.Config.BaseURL)))
}

func (s *server) sitemap(w http.ResponseWriter, r *http.Request) {
	entries, err := s.Catalog.SitemapEntries(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(seo.Sitemap(s.Config.BaseURL, entries))
}

func (s *server) manifest(w http.ResponseWriter, r *http.Request) {
	m := map[string]any{
		"name":             "Robert Rosenthal Fine Arts",
		"short_name":       "RGR Fine Arts",
		"description":      "Fine prints, paintings and works on paper.",
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"background_color": "#ffffff",
		"theme_color":      "#ffffff",
		"icons": []map[string]string{
			{"src": "/static/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any maskable"},
			{"src": "/static/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any maskable"},
		},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = json.NewEncoder(w).Encode(m)
}

func (s *server) serviceWorker(w http.ResponseWriter, r *http.Request) {
	f, ok := s.assets.byPath["/static/sw.js"]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(f.body)
}
