// Package store is the SQLite repository (modernc.org/sqlite, pure Go, FTS5).
// It implements web.Catalog plus the write paths used by admin, auth and
// inquiries. See docs/DESIGN.md §4 and §10. M1: stubs.
//
// M2 adds the blank import `_ "modernc.org/sqlite"` (and go.sum); it is left out
// here so the stub tree builds with zero third-party dependencies.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

var ErrNotImplemented = errors.New("not implemented")

// Store wraps the database handle.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

// Open opens (creating if needed) the database at path with WAL, foreign
// keys and a busy timeout, then runs migrations.
func Open(ctx context.Context, path string) (*Store, error) { return nil, ErrNotImplemented }

// Close closes the database.
func (s *Store) Close() error { return nil }

// SchemaVersion returns the applied migration count.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) { return 0, ErrNotImplemented }

// LoadFixtures imports the dev/test sample catalog JSON (idempotent).
func (s *Store) LoadFixtures(ctx context.Context, path string) error { return ErrNotImplemented }

// SetStatus changes an artwork's status (admin).
func (s *Store) SetStatus(ctx context.Context, slug string, st catalog.Status) error {
	return ErrNotImplemented
}

// UpsertUser finds or creates a user by (provider, subject), linking by
// verified email, and sets the role. Returns the user id.
func (s *Store) UpsertUser(ctx context.Context, provider, subject, email string, verified bool, name string, role catalog.Role) (int64, error) {
	return 0, ErrNotImplemented
}

// web.Catalog implementation ------------------------------------------------

var _ web.Catalog = (*Store)(nil)

func (s *Store) Artwork(ctx context.Context, slug string) (catalog.Artwork, catalog.Artist, error) {
	return catalog.Artwork{}, catalog.Artist{}, ErrNotImplemented
}
func (s *Store) Artist(ctx context.Context, slug string) (catalog.Artist, error) {
	return catalog.Artist{}, ErrNotImplemented
}
func (s *Store) Artists(ctx context.Context) ([]catalog.Artist, error) { return nil, ErrNotImplemented }
func (s *Store) List(ctx context.Context, f catalog.Filter, v catalog.Viewer) (web.Page, error) {
	return web.Page{}, ErrNotImplemented
}
func (s *Store) Redirect(ctx context.Context, legacyPath string) (string, bool, error) {
	return "", false, ErrNotImplemented
}
func (s *Store) Ping(ctx context.Context) error { return ErrNotImplemented }

// SitemapEntries lists public pages: home, static pages, categories, every
// guest-visible artwork (with image URLs) and every artist with public works.
func (s *Store) SitemapEntries(ctx context.Context) ([]seo.URLEntry, error) {
	return nil, ErrNotImplemented
}
