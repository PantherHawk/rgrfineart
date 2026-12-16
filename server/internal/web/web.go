// Package web is the HTTP layer: routing, middleware, templates and JSON
// endpoints for islands/admin. See docs/DESIGN.md §5–§9. M1: stubs.
package web

import (
	"context"
	"errors"
	"net/http"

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
}

type Deps struct {
	Config    Config
	Catalog   Catalog
	Sessions  Sessions
	Favorites Favorites
}

// New returns the root handler with all middleware applied.
func New(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not implemented", http.StatusNotImplemented)
	})
}
