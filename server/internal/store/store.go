// Package store is the SQLite repository (modernc.org/sqlite, pure Go, FTS5).
// It implements web.Catalog plus the write paths used by admin, auth and
// inquiries. See docs/DESIGN.md §4 and §10.
//
// Privacy rule enforced here, not just in templates: List never returns a
// price to a viewer who may not see one.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

// Store wraps the database handle.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

var _ web.Catalog = (*Store)(nil)

// timeLayout is the one on-disk timestamp format: UTC, second precision, so
// lexical order equals chronological order.
const timeLayout = "2006-01-02T15:04:05Z"

func ts(t time.Time) string { return t.UTC().Format(timeLayout) }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Open opens (creating if needed) the database at path with WAL, foreign
// keys and a busy timeout, then runs migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "foreign_keys(1)", "busy_timeout(5000)", "synchronous(NORMAL)"} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate") // write transactions take the lock up front, no upgrade deadlocks
	dsn := (&url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: q.Encode()}).String()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(8)
	s := &Store{DB: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.DB.Close() }

// Ping checks the database is reachable (used by /healthz).
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.DB.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
}

// SchemaVersion returns the applied migration count.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.DB.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v)
	return v, err
}

// notFound maps sql.ErrNoRows to web.ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return web.ErrNotFound
	}
	return err
}

// inTx runs fn in a write transaction.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// SetStatus changes an artwork's status (admin).
func (s *Store) SetStatus(ctx context.Context, slug string, st catalog.Status) error {
	switch st {
	case catalog.StatusDraft, catalog.StatusPreview, catalog.StatusAvailable, catalog.StatusOnHold, catalog.StatusSold:
	default:
		return fmt.Errorf("invalid status %q", st)
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE artworks SET status = ?, updated_at = ? WHERE slug = ?`, string(st), ts(s.now()), slug)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return web.ErrNotFound
	}
	return nil
}

// UpsertUser finds or creates a user by (provider, subject), linking by
// verified email, and sets the role. Returns the user id.
//
// An unverified email never links to an existing account and never grants
// admin: it gets its own collector account and cannot claim the address.
func (s *Store) UpsertUser(ctx context.Context, provider, subject, email string, verified bool, name string, role catalog.Role) (int64, error) {
	if role != catalog.RoleCollector && role != catalog.RoleAdmin {
		return 0, fmt.Errorf("invalid role %q", role)
	}
	if !verified {
		role = catalog.RoleCollector
	}
	email = strings.ToLower(strings.TrimSpace(email))
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		now := ts(s.now())
		err := tx.QueryRowContext(ctx, `SELECT user_id FROM identities WHERE provider = ? AND subject = ?`, provider, subject).Scan(&id)
		switch {
		case err == nil:
			// Returning user: role is re-evaluated on every sign-in (revocation).
		case errors.Is(err, sql.ErrNoRows):
			id = 0
			if verified {
				err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ? AND email_verified = 1`, email).Scan(&id)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			}
			if id == 0 {
				res, err := tx.ExecContext(ctx,
					`INSERT INTO users (email, email_verified, name, role, created_at) VALUES (?, ?, ?, ?, ?)`,
					email, boolInt(verified), name, string(role), now)
				if err != nil {
					return err
				}
				if id, err = res.LastInsertId(); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO identities (provider, subject, user_id) VALUES (?, ?, ?)`, provider, subject, id); err != nil {
				return err
			}
		default:
			return err
		}
		// Apple only sends the name on first authorization: never blank it out.
		_, err = tx.ExecContext(ctx,
			`UPDATE users SET role = ?, last_seen_at = ?, name = CASE WHEN ? <> '' THEN ? ELSE name END WHERE id = ?`,
			string(role), now, name, name, id)
		return err
	})
	return id, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Redirect resolves a recorded legacy path to its canonical URL. Drafts are
// not redirected, so their existence is not revealed.
func (s *Store) Redirect(ctx context.Context, legacyPath string) (string, bool, error) {
	var slug string
	err := s.DB.QueryRowContext(ctx, `SELECT slug FROM artworks WHERE legacy_path = ? AND status <> 'draft'`, legacyPath).Scan(&slug)
	if err == nil {
		return "/artworks/" + slug, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	err = s.DB.QueryRowContext(ctx, `SELECT slug FROM artists WHERE legacy_path = ?`, legacyPath).Scan(&slug)
	if err == nil {
		return "/artists/" + slug, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return "", false, err
}

// staticPaths are the public pages that exist regardless of catalogue content.
var staticPaths = []string{"/", "/artworks", "/artists", "/recent", "/about", "/how-to-purchase", "/sell-to-us", "/contact"}

// SitemapEntries lists public pages: home, static pages, categories, every
// guest-visible artwork and every artist with public works. Previews and
// drafts never appear. Image URLs are added with the media pipeline (M6),
// which is what defines them.
func (s *Store) SitemapEntries(ctx context.Context) ([]seo.URLEntry, error) {
	var out []seo.URLEntry
	for _, p := range staticPaths {
		out = append(out, seo.URLEntry{Path: p})
	}
	for _, c := range catalog.Categories {
		out = append(out, seo.URLEntry{Path: "/" + string(c)})
	}
	pub := `a.status IN ('available','on_hold','sold') AND (a.published_at IS NULL OR a.published_at <= ?)`
	now := ts(s.now())

	rows, err := s.DB.QueryContext(ctx, `SELECT a.slug, a.updated_at FROM artworks a WHERE `+pub+` ORDER BY a.id`, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var slug, upd string
		if err := rows.Scan(&slug, &upd); err != nil {
			return nil, err
		}
		out = append(out, seo.URLEntry{Path: "/artworks/" + slug, LastMod: parseTS(upd)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	arows, err := s.DB.QueryContext(ctx, `SELECT ar.slug, MAX(a.updated_at) FROM artists ar JOIN artworks a ON a.artist_id = ar.id WHERE `+pub+` GROUP BY ar.id ORDER BY ar.sort_name`, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = arows.Close() }()
	for arows.Next() {
		var slug, upd string
		if err := arows.Scan(&slug, &upd); err != nil {
			return nil, err
		}
		out = append(out, seo.URLEntry{Path: "/artists/" + slug, LastMod: parseTS(upd)})
	}
	return out, arows.Err()
}

func parseTS(v string) time.Time {
	t, err := time.Parse(timeLayout, v)
	if err != nil {
		return time.Time{}
	}
	return t
}
