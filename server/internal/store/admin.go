package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

var _ web.Admin = (*Store)(nil)

// AdminSummary counts what needs attention.
func (s *Store) AdminSummary(ctx context.Context) (web.AdminSummary, error) {
	var out web.AdminSummary
	err := s.DB.QueryRowContext(ctx, `SELECT
(SELECT COUNT(*) FROM artworks), (SELECT COUNT(*) FROM artworks WHERE status = 'draft'),
(SELECT COUNT(*) FROM inquiries WHERE handled_at IS NULL), (SELECT COUNT(*) FROM users)`).
		Scan(&out.Artworks, &out.Drafts, &out.OpenInquiries, &out.People)
	return out, err
}

// collect runs a query and scans every row.
func collect[T any](ctx context.Context, db *sql.DB, query string, scan func(scanner, *T) error, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AdminArtists lists every artist by sort name.
func (s *Store) AdminArtists(ctx context.Context) ([]web.AdminArtist, error) {
	return collect(ctx, s.DB, `SELECT id, slug, sort_name, display_name, nationality, born, died, bio_md
FROM artists ORDER BY sort_name COLLATE NOCASE, id`, func(r scanner, a *web.AdminArtist) error {
		return r.Scan(&a.ID, &a.Slug, &a.SortName, &a.DisplayName, &a.Nationality, &a.Born, &a.Died, &a.Bio)
	})
}

// freeSlug returns the first candidate no row of table uses.
func freeSlug(ctx context.Context, tx *sql.Tx, query string, candidates ...string) (string, error) {
	last := candidates[len(candidates)-1]
	for i := 0; ; i++ {
		slug := ""
		if i < len(candidates) {
			slug = candidates[i]
		} else {
			slug = last + "-" + strconv.Itoa(i-len(candidates)+2)
		}
		var one int
		err := tx.QueryRowContext(ctx, query, slug).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// SaveArtist inserts (ID 0) or updates an artist. A slug never changes once
// given, so published addresses keep working.
func (s *Store) SaveArtist(ctx context.Context, a *web.AdminArtist) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		now := ts(s.now())
		if a.ID == 0 {
			slug, err := freeSlug(ctx, tx, `SELECT 1 FROM artists WHERE slug = ?`, catalog.Slugify(a.DisplayName))
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO artists
(slug, sort_name, display_name, nationality, born, died, bio_md, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				slug, a.SortName, a.DisplayName, a.Nationality, a.Born, a.Died, a.Bio, now, now)
			if err != nil {
				return err
			}
			a.Slug = slug
			a.ID, err = res.LastInsertId()
			return err
		}
		err := tx.QueryRowContext(ctx, `UPDATE artists SET sort_name = ?, display_name = ?, nationality = ?, born = ?, died = ?,
bio_md = ?, updated_at = ? WHERE id = ? RETURNING slug`,
			a.SortName, a.DisplayName, a.Nationality, a.Born, a.Died, a.Bio, now, a.ID).Scan(&a.Slug)
		if err != nil {
			return notFound(err)
		}
		ids, err := tx.QueryContext(ctx, `SELECT id FROM artworks WHERE artist_id = ?`, a.ID)
		if err != nil {
			return err
		}
		defer func() { _ = ids.Close() }()
		var works []int64
		for ids.Next() {
			var id int64
			if err := ids.Scan(&id); err != nil {
				return err
			}
			works = append(works, id)
		}
		if err := ids.Err(); err != nil {
			return err
		}
		for _, id := range works {
			if err := reindex(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// AdminSubjects lists subject names.
func (s *Store) AdminSubjects(ctx context.Context) ([]string, error) {
	return collect(ctx, s.DB, `SELECT name FROM subjects ORDER BY name COLLATE NOCASE`,
		func(r scanner, n *string) error { return r.Scan(n) })
}

// AdminArtworks lists every work, newest change first.
func (s *Store) AdminArtworks(ctx context.Context) ([]web.AdminArtwork, error) {
	return collect(ctx, s.DB, `SELECT a.id, a.slug, a.title, ar.sort_name, a.status `+artworkFrom+`
ORDER BY a.updated_at DESC, a.id DESC`, func(r scanner, a *web.AdminArtwork) error {
		return r.Scan(&a.ID, &a.Slug, &a.Title, &a.Artist, &a.Status)
	})
}

func priceString(cents *int64) string {
	switch {
	case cents == nil:
		return ""
	case *cents%100 == 0:
		return strconv.FormatInt(*cents/100, 10)
	default:
		return strconv.FormatInt(*cents/100, 10) + "." + strconv.FormatInt(100+*cents%100, 10)[1:]
	}
}

// AdminArtwork loads one work for editing.
func (s *Store) AdminArtwork(ctx context.Context, id int64) (web.AdminArtwork, error) {
	a, err := scanArtwork(s.DB.QueryRowContext(ctx, `SELECT `+artworkCols+` `+artworkFrom+` WHERE a.id = ?`, id))
	if err != nil {
		return web.AdminArtwork{}, notFound(err)
	}
	works := []catalog.Artwork{a}
	if err := s.attach(ctx, works); err != nil {
		return web.AdminArtwork{}, err
	}
	a = works[0]
	out := web.AdminArtwork{
		ID: a.ID, Slug: a.Slug, Title: a.Title, ArtistID: a.ArtistID, Category: string(a.Category), Medium: a.Medium,
		DateText: a.DateText, Dimensions: a.Dimensions, Edition: a.Edition, Signed: a.Signed, Condition: a.Condition,
		Provenance: a.Provenance, Refs: a.Refs, Notes: a.NotesMD, Framed: a.Framed, Price: priceString(a.PriceCents),
		Status: string(a.Status), Subjects: append([]string{}, a.Subjects...), Images: []web.AdminImage{},
	}
	for _, im := range a.Images {
		out.Images = append(out.Images, web.AdminImage{Key: im.Key, Width: im.Width, Height: im.Height, Alt: im.Alt, LQIP: im.LQIP})
	}
	return out, nil
}

var fourDigits = regexp.MustCompile(`\b(1[5-9]|20)\d\d\b`)

// yearOf is the sortable year in a catalogued date such as "ca. 1935".
func yearOf(dateText string) *int {
	y, err := strconv.Atoi(fourDigits.FindString(dateText))
	if err != nil {
		return nil
	}
	return &y
}

// SaveArtwork inserts (ID 0) or updates a work with its subjects and images.
// The slug, publish date and legacy path are never changed by an edit.
func (s *Store) SaveArtwork(ctx context.Context, a *web.AdminArtwork) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var artistSlug string
		err := tx.QueryRowContext(ctx, `SELECT slug FROM artists WHERE id = ?`, a.ArtistID).Scan(&artistSlug)
		if errors.Is(err, sql.ErrNoRows) {
			return web.ErrInvalid("choose an artist")
		}
		if err != nil {
			return err
		}
		now := ts(s.now())
		vals := []any{a.ArtistID, a.Title, a.Category, a.Medium, a.DateText, yearOf(a.DateText), a.Dimensions, a.Edition,
			a.Signed, a.Condition, a.Provenance, a.Refs, a.Notes, boolInt(a.Framed), a.PriceCents, a.Status, now}
		if a.ID == 0 {
			base := catalog.Slugify(a.Title)
			slug, err := freeSlug(ctx, tx, `SELECT 1 FROM artworks WHERE slug = ?`, base, base+"-"+artistSlug)
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO artworks
(artist_id, title, category, medium, date_text, year, dimensions, edition, signed, condition, provenance, refs,
 notes_md, framed, price_cents, status, updated_at, slug, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(vals, slug, now)...)
			if err != nil {
				return err
			}
			if a.ID, err = res.LastInsertId(); err != nil {
				return err
			}
		} else {
			res, err := tx.ExecContext(ctx, `UPDATE artworks SET artist_id = ?, title = ?, category = ?, medium = ?, date_text = ?,
year = ?, dimensions = ?, edition = ?, signed = ?, condition = ?, provenance = ?, refs = ?, notes_md = ?, framed = ?,
price_cents = ?, status = ?, updated_at = ? WHERE id = ?`, append(vals, a.ID)...)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return web.ErrNotFound
			}
		}
		if err := saveSubjects(ctx, tx, a.ID, a.Subjects); err != nil {
			return err
		}
		if err := saveImages(ctx, tx, a.ID, a.Images); err != nil {
			return err
		}
		return reindex(ctx, tx, a.ID)
	})
}

func saveSubjects(ctx context.Context, tx *sql.Tx, id int64, names []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM artwork_subjects WHERE artwork_id = ?`, id); err != nil {
		return err
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if catalog.Slugify(name) == "" {
			continue
		}
		if err := ensureSubject(ctx, tx, name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO artwork_subjects (artwork_id, subject_id)
SELECT ?, id FROM subjects WHERE slug = ?`, id, catalog.Slugify(name)); err != nil {
			return err
		}
	}
	return nil
}

func saveImages(ctx context.Context, tx *sql.Tx, id int64, images []web.AdminImage) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM images WHERE artwork_id = ?`, id); err != nil {
		return err
	}
	for i, im := range images {
		var used int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM images WHERE key = ?`, im.Key).Scan(&used)
		if err == nil {
			return web.ErrInvalid("that image is already on another work")
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO images (artwork_id, position, key, width, height, alt, lqip)
VALUES (?, ?, ?, ?, ?, ?, ?)`, id, i, im.Key, im.Width, im.Height, strings.TrimSpace(im.Alt), im.LQIP); err != nil {
			return err
		}
	}
	return nil
}

// AdminInquiries is the inbox, newest first.
func (s *Store) AdminInquiries(ctx context.Context) ([]web.AdminInquiry, error) {
	return collect(ctx, s.DB, `SELECT i.id, i.kind, COALESCE(i.name, ''), i.email, i.message, COALESCE(a.title, ''),
i.created_at, i.handled_at IS NOT NULL FROM inquiries i LEFT JOIN artworks a ON a.id = i.artwork_id
ORDER BY i.created_at DESC, i.id DESC LIMIT 500`, func(r scanner, q *web.AdminInquiry) error {
		var created string
		err := r.Scan(&q.ID, &q.Kind, &q.Name, &q.Email, &q.Message, &q.Artwork, &created, &q.Handled)
		q.CreatedAt = parseTS(created)
		return err
	})
}

func (s *Store) execOne(ctx context.Context, query string, args ...any) error {
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return web.ErrNotFound
	}
	return nil
}

// HandleInquiry marks an inquiry as dealt with.
func (s *Store) HandleInquiry(ctx context.Context, id int64) error {
	return s.execOne(ctx, `UPDATE inquiries SET handled_at = COALESCE(handled_at, ?) WHERE id = ?`, ts(s.now()), id)
}

// DeleteInquiry removes an inquiry and the personal data in it (DESIGN §7).
func (s *Store) DeleteInquiry(ctx context.Context, id int64) error {
	return s.execOne(ctx, `DELETE FROM inquiries WHERE id = ?`, id)
}

// AdminUsers lists the people who have signed in.
func (s *Store) AdminUsers(ctx context.Context) ([]web.AdminUser, error) {
	return collect(ctx, s.DB, `SELECT u.name, u.email, u.role, substr(u.created_at, 1, 10), substr(COALESCE(u.last_seen_at, ''), 1, 10),
(SELECT COUNT(*) FROM favorites f WHERE f.user_id = u.id),
(SELECT COUNT(DISTINCT p.path) FROM pageviews p WHERE p.user_id = u.id AND p.path LIKE '/artworks/%'), (SELECT COUNT(*) FROM inquiries i WHERE i.user_id = u.id)
FROM users u ORDER BY u.last_seen_at DESC, u.id DESC LIMIT 1000`, func(r scanner, u *web.AdminUser) error {
		return r.Scan(&u.Name, &u.Email, &u.Role, &u.Joined, &u.LastSeen, &u.Favorites, &u.Viewed, &u.Inquiries)
	})
}
