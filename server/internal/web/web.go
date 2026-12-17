// Package web is the HTTP layer: routing, middleware, templates and JSON
// endpoints for islands/admin. See docs/DESIGN.md §5–§9.
package web

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

var (
	ErrNotFound = errors.New("not found")
	// ErrSignInRequired is returned for listings that would reveal price
	// information (price sort, price filter) to a viewer who may not see prices.
	ErrSignInRequired = errors.New("sign in required")
)

// Page is one page of listing results.
type Page struct {
	Items  []catalog.Artwork
	Total  int
	Facets map[string][]FacetCount // "artist", "subject", "category", "decade", "price", "status"
}

type FacetCount struct {
	Value, Label string
	Count        int
}

// Catalog is the read side the web layer needs (implemented by store.Store).
type Catalog interface {
	Artwork(ctx context.Context, slug string) (catalog.Artwork, catalog.Artist, error)
	Artist(ctx context.Context, slug string) (catalog.Artist, error)
	Artists(ctx context.Context) ([]catalog.Artist, error)
	List(ctx context.Context, f catalog.Filter, v catalog.Viewer) (Page, error)
	Redirect(ctx context.Context, legacyPath string) (string, bool, error)
	SitemapEntries(ctx context.Context) ([]seo.URLEntry, error)
	Ping(ctx context.Context) error
}

// Sessions resolves a raw cookie token to a session.
type Sessions interface {
	Lookup(ctx context.Context, rawToken string) (auth.Session, error)
}

// Favorites is the signed-in collector's saved works.
type Favorites interface {
	Add(ctx context.Context, userID int64, slug string) error
	Remove(ctx context.Context, userID int64, slug string) error
}

type Config struct {
	Env     seo.Env
	BaseURL string // e.g. https://rgrfinearts20.fly.dev
	ImgBase string // e.g. https://img.rgrfinearts20.com
	// AuthProviders lists the sign-in providers that are configured
	// ("google", "apple"). Empty means the sign-in page says it is unavailable.
	AuthProviders []string
}

type Deps struct {
	Config    Config
	Catalog   Catalog
	Sessions  Sessions
	Favorites Favorites
	Log       *slog.Logger // optional
}

// server holds the parsed templates and dependencies.
type server struct {
	Deps
	tpl    map[string]*template.Template
	assets *assets
	log    *slog.Logger
}

// New returns the root handler with all middleware applied. It panics if the
// embedded templates or assets are broken, which is a build-time bug.
func New(d Deps) http.Handler {
	s := &server{Deps: d, log: d.Log}
	if s.log == nil {
		s.log = slog.Default()
	}
	var err error
	if s.assets, err = loadAssets(); err != nil {
		panic("web: load assets: " + err.Error())
	}
	if s.tpl, err = parseTemplates(s.assets); err != nil {
		panic("web: parse templates: " + err.Error())
	}
	return s.middleware(s.routes())
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	get := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("GET "+pattern, h) }

	get("/{$}", s.home)
	get("/artworks", s.artworks)
	get("/artworks/{slug}", s.artwork)
	get("/artists", s.artists)
	get("/artists/{slug}", s.artist)
	get("/subjects", s.subjects)
	get("/subjects/{slug}", s.subject)
	get("/recent", s.recent)
	get("/search", s.search)
	for _, c := range catalog.Categories {
		get("/"+string(c), s.category(c))
	}
	get("/about", s.static("about", "About", "Robert Rosenthal Fine Arts buys and sells American fine prints, paintings and works on paper."))
	get("/how-to-purchase", s.static("how-to-purchase", "How to Purchase", "How to see prices, ask about a work and buy from Robert Rosenthal Fine Arts."))
	get("/sell-to-us", s.static("sell-to-us", "Sell to Us", "We buy American fine prints, paintings and works on paper. Here is how to offer us a work."))
	get("/contact", s.contact)
	mux.HandleFunc("POST /contact", s.contactPost)
	get("/offline", s.offline)

	get("/signin", s.signin)
	get("/account", s.account)
	mux.HandleFunc("POST /auth/{provider}/callback", s.authCallback)

	get("/admin", s.adminShell)
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		mux.HandleFunc(m+" /api/admin/", s.adminAPI)
	}
	mux.HandleFunc("POST /api/favorites/{slug}", s.favoriteAdd)
	mux.HandleFunc("DELETE /api/favorites/{slug}", s.favoriteRemove)

	get("/healthz", s.healthz)
	get("/robots.txt", s.robots)
	get("/sitemap.xml", s.sitemap)
	get("/manifest.webmanifest", s.manifest)
	get("/sw.js", s.serviceWorker)
	get("/static/", s.assets.serve)
	mux.HandleFunc("HEAD /static/", s.assets.serve)

	get("/", s.catchAll) // everything else: store redirects, then a friendly 404
	return mux
}

// --- request context --------------------------------------------------------

type ctxKey int

const reqKey ctxKey = iota

// reqInfo is per-request state set by the middleware.
type reqInfo struct {
	nonce  string
	viewer catalog.Viewer
	sess   *auth.Session
}

func info(r *http.Request) *reqInfo {
	if ri, ok := r.Context().Value(reqKey).(*reqInfo); ok {
		return ri
	}
	return &reqInfo{viewer: catalog.Viewer{Role: catalog.RoleGuest}}
}

func withInfo(r *http.Request, ri *reqInfo) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), reqKey, ri))
}

// nowFunc exists so tests can pin the clock if they ever need to.
var nowFunc = time.Now

func isAPI(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/api/") }
