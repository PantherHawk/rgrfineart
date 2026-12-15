package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

// fixtureFile mirrors testdata/fixtures/catalog.json.
type fixtureFile struct {
	Subjects []string `json:"subjects"`
	Artists  []struct {
		Slug        string `json:"slug"`
		LegacyPath  string `json:"legacy_path"`
		SortName    string `json:"sort_name"`
		DisplayName string `json:"display_name"`
		Nationality string `json:"nationality"`
		Born        *int   `json:"born"`
		Died        *int   `json:"died"`
		Bio         string `json:"bio"`
	} `json:"artists"`
	Artworks []struct {
		Slug       string   `json:"slug"`
		LegacyPath string   `json:"legacy_path"`
		Artist     string   `json:"artist"`
		Title      string   `json:"title"`
		Medium     string   `json:"medium"`
		Category   string   `json:"category"`
		DateText   string   `json:"date_text"`
		Year       *int     `json:"year"`
		Dimensions string   `json:"dimensions"`
		Edition    string   `json:"edition"`
		Signed     string   `json:"signed"`
		Condition  string   `json:"condition"`
		Provenance string   `json:"provenance"`
		References string   `json:"references"`
		Notes      string   `json:"notes"`
		Framed     bool     `json:"framed"`
		PriceCents *int64   `json:"price_cents"`
		Status     string   `json:"status"`
		Subjects   []string `json:"subjects"`
	} `json:"artworks"`
}

// LoadFixtures imports the dev/test sample catalog JSON. It is idempotent and
// never overwrites a row that already exists, so edits made afterwards (a
// status change in admin, say) survive a restart.
func (s *Store) LoadFixtures(ctx context.Context, path string) error {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from operator config, not a request
	if err != nil {
		return fmt.Errorf("read fixtures: %w", err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(raw, &fx); err != nil {
		return fmt.Errorf("parse fixtures: %w", err)
	}
	now := ts(s.now())

	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, name := range fx.Subjects {
			if err := ensureSubject(ctx, tx, name); err != nil {
				return err
			}
		}
		for _, a := range fx.Artists {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO artists (slug, sort_name, display_name, nationality, born, died, bio_md, legacy_path, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)
ON CONFLICT(slug) DO NOTHING`,
				a.Slug, a.SortName, a.DisplayName, a.Nationality, a.Born, a.Died, a.Bio, a.LegacyPath, now, now); err != nil {
				return fmt.Errorf("artist %s: %w", a.Slug, err)
			}
		}
		for _, w := range fx.Artworks {
			var artistID int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM artists WHERE slug = ?`, w.Artist).Scan(&artistID); err != nil {
				return fmt.Errorf("artwork %s: unknown artist %q: %w", w.Slug, w.Artist, err)
			}
			res, err := tx.ExecContext(ctx, `
INSERT INTO artworks (slug, artist_id, title, category, medium, date_text, year, dimensions, edition, signed,
                      condition, provenance, refs, notes_md, framed, price_cents, status, legacy_path, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)
ON CONFLICT(slug) DO NOTHING`,
				w.Slug, artistID, w.Title, w.Category, w.Medium, w.DateText, w.Year, w.Dimensions, w.Edition, w.Signed,
				w.Condition, w.Provenance, w.References, w.Notes, boolInt(w.Framed), w.PriceCents, w.Status, w.LegacyPath, now, now)
			if err != nil {
				return fmt.Errorf("artwork %s: %w", w.Slug, err)
			}
			if n, _ := res.RowsAffected(); n == 0 {
				continue // already loaded
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			for _, name := range w.Subjects {
				if err := ensureSubject(ctx, tx, name); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx,
					`INSERT OR IGNORE INTO artwork_subjects (artwork_id, subject_id) SELECT ?, id FROM subjects WHERE slug = ?`,
					id, catalog.Slugify(name)); err != nil {
					return err
				}
			}
			if err := reindex(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func ensureSubject(ctx context.Context, tx *sql.Tx, name string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO subjects (slug, name) VALUES (?, ?) ON CONFLICT DO NOTHING`, catalog.Slugify(name), name)
	return err
}

// reindex rebuilds the full-text row for one artwork. Call it after any
// change to title, artist, medium, subjects or notes.
func reindex(ctx context.Context, tx *sql.Tx, artworkID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM artworks_fts WHERE rowid = ?`, artworkID); err != nil {
		return err
	}
	var title, artist, medium, notes, provenance string
	err := tx.QueryRowContext(ctx, `
SELECT a.title, ar.display_name || ' ' || ar.sort_name, a.medium, a.notes_md, a.provenance
FROM artworks a JOIN artists ar ON ar.id = a.artist_id WHERE a.id = ?`, artworkID).Scan(&title, &artist, &medium, &notes, &provenance)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `
SELECT su.name FROM artwork_subjects x JOIN subjects su ON su.id = x.subject_id WHERE x.artwork_id = ? ORDER BY su.name`, artworkID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var subjects []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		subjects = append(subjects, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO artworks_fts (rowid, title, artist, medium, subjects, notes) VALUES (?, ?, ?, ?, ?, ?)`,
		artworkID, title, artist, medium, strings.Join(subjects, " "), notes+" "+provenance)
	return err
}
