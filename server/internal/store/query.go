package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

// artworkCols must match scanArtwork.
const artworkCols = `a.id, a.slug, a.artist_id, ar.slug, a.title, a.category, a.medium, a.date_text, a.year,
a.dimensions, a.edition, a.signed, a.condition, a.provenance, a.refs, a.notes_md, a.framed,
a.price_cents, a.status, a.published_at, COALESCE(a.legacy_path, '')`

const artworkFrom = `FROM artworks a JOIN artists ar ON ar.id = a.artist_id`

type scanner interface{ Scan(dest ...any) error }

func scanArtwork(r scanner) (catalog.Artwork, error) {
	var (
		a         catalog.Artwork
		cat, stat string
		framed    int
		published sql.NullString
	)
	err := r.Scan(&a.ID, &a.Slug, &a.ArtistID, &a.ArtistSlug, &a.Title, &cat, &a.Medium, &a.DateText, &a.Year,
		&a.Dimensions, &a.Edition, &a.Signed, &a.Condition, &a.Provenance, &a.Refs, &a.NotesMD, &framed,
		&a.PriceCents, &stat, &published, &a.LegacyPath)
	if err != nil {
		return a, err
	}
	a.Category, a.Status, a.Framed = catalog.Category(cat), catalog.Status(stat), framed != 0
	if published.Valid {
		t := parseTS(published.String)
		a.PublishedAt = &t
	}
	return a, nil
}

const artistCols = `id, slug, sort_name, display_name, nationality, born, died, bio_md, COALESCE(legacy_path, '')`

func scanArtist(r scanner) (catalog.Artist, error) {
	var a catalog.Artist
	err := r.Scan(&a.ID, &a.Slug, &a.SortName, &a.DisplayName, &a.Nationality, &a.Born, &a.Died, &a.BioMD, &a.LegacyPath)
	return a, err
}

// Artwork returns one artwork and its artist by slug, whatever its status.
// Callers decide visibility with catalog.Visible and price display with
// catalog.PriceLabel; this method does no viewer filtering.
func (s *Store) Artwork(ctx context.Context, slug string) (catalog.Artwork, catalog.Artist, error) {
	a, err := scanArtwork(s.DB.QueryRowContext(ctx, `SELECT `+artworkCols+` `+artworkFrom+` WHERE a.slug = ?`, slug))
	if err != nil {
		return catalog.Artwork{}, catalog.Artist{}, notFound(err)
	}
	artist, err := scanArtist(s.DB.QueryRowContext(ctx, `SELECT `+artistCols+` FROM artists WHERE id = ?`, a.ArtistID))
	if err != nil {
		return catalog.Artwork{}, catalog.Artist{}, notFound(err)
	}
	items := []catalog.Artwork{a}
	if err := s.attach(ctx, items); err != nil {
		return catalog.Artwork{}, catalog.Artist{}, err
	}
	return items[0], artist, nil
}

// Artist returns one artist by slug.
func (s *Store) Artist(ctx context.Context, slug string) (catalog.Artist, error) {
	a, err := scanArtist(s.DB.QueryRowContext(ctx, `SELECT `+artistCols+` FROM artists WHERE slug = ?`, slug))
	return a, notFound(err)
}

// Artists returns every artist in A–Z order by sort name.
func (s *Store) Artists(ctx context.Context) ([]catalog.Artist, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+artistCols+` FROM artists ORDER BY sort_name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []catalog.Artist
	for rows.Next() {
		a, err := scanArtist(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// attach loads subjects and images for items in two batched queries.
func (s *Store) attach(ctx context.Context, items []catalog.Artwork) error {
	if len(items) == 0 {
		return nil
	}
	idx := make(map[int64]int, len(items))
	args := make([]any, len(items))
	for i, a := range items {
		idx[a.ID] = i
		args[i] = a.ID
	}
	in := placeholders(len(items))

	//nolint:gosec // G202: `in` is only "?,?,…" placeholders; every value is bound
	rows, err := s.DB.QueryContext(ctx, `SELECT x.artwork_id, su.name FROM artwork_subjects x JOIN subjects su ON su.id = x.subject_id
WHERE x.artwork_id IN (`+in+`) ORDER BY x.artwork_id, su.name`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		items[idx[id]].Subjects = append(items[idx[id]].Subjects, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	//nolint:gosec // G202: `in` is only "?,?,…" placeholders; every value is bound
	irows, err := s.DB.QueryContext(ctx, `SELECT artwork_id, key, width, height, alt, lqip FROM images
WHERE artwork_id IN (`+in+`) ORDER BY artwork_id, position`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = irows.Close() }()
	for irows.Next() {
		var id int64
		var im catalog.Image
		if err := irows.Scan(&id, &im.Key, &im.Width, &im.Height, &im.Alt, &im.LQIP); err != nil {
			return err
		}
		items[idx[id]].Images = append(items[idx[id]].Images, im)
	}
	return irows.Err()
}

// ftsQuery turns free text into a safe FTS5 expression: every word becomes a
// quoted prefix term and all of them must match. Operators, column filters and
// punctuation in user input are therefore just text. Returns "" if nothing
// searchable remains.
func ftsQuery(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	const maxWords = 10
	if len(words) > maxWords {
		words = words[:maxWords]
	}
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

// where builds the shared filter clause. skip names one facet dimension to
// leave out (so a facet's own counts are not narrowed by its own selection).
type filterSQL struct {
	joinFTS bool
	cond    []string
	args    []any
}

func (s *Store) buildFilter(f catalog.Filter, v catalog.Viewer, skip string) filterSQL {
	var q filterSQL
	add := func(c string, args ...any) { q.cond = append(q.cond, c); q.args = append(q.args, args...) }

	if v.Role != catalog.RoleAdmin {
		add(`a.status <> 'draft' AND (a.published_at IS NULL OR a.published_at <= ?)`, ts(s.now()))
	}
	if f.Query != "" {
		q.joinFTS = true
		add(`artworks_fts MATCH ?`, ftsQuery(f.Query))
	}
	inList := func(col string, n int) string { return col + ` IN (` + placeholders(n) + `)` }
	if len(f.Artists) > 0 && skip != "artist" {
		add(inList("ar.slug", len(f.Artists)), toAny(f.Artists)...)
	}
	if len(f.Subjects) > 0 && skip != "subject" {
		add(`EXISTS (SELECT 1 FROM artwork_subjects x JOIN subjects su ON su.id = x.subject_id
WHERE x.artwork_id = a.id AND `+inList("su.slug", len(f.Subjects))+`)`, toAny(f.Subjects)...)
	}
	if len(f.Categories) > 0 && skip != "category" {
		add(inList("a.category", len(f.Categories)), toAny(f.Categories)...)
	}
	if len(f.Decades) > 0 && skip != "decade" {
		add(inList(decadeExpr, len(f.Decades)), toAny(f.Decades)...)
	}
	if len(f.Statuses) > 0 && skip != "status" {
		add(inList("a.status", len(f.Statuses)), toAny(f.Statuses)...)
	}
	if len(f.Prices) > 0 && skip != "price" {
		var bands []string
		for _, b := range f.Prices {
			bands = append(bands, bandCond(b))
		}
		// Sold works never expose a price, so they cannot match a price filter.
		add(`a.status <> 'sold' AND a.price_cents IS NOT NULL AND (` + strings.Join(bands, " OR ") + `)`)
	}
	return q
}

const decadeExpr = `(CAST(a.year / 10 * 10 AS TEXT) || 's')`

// priceBandExpr buckets a non-sold, priced work (same cut-offs as catalog.BandFor).
const priceBandExpr = `CASE WHEN a.price_cents < 100000 THEN 'under-1000' WHEN a.price_cents < 250000 THEN '1000-2500'
WHEN a.price_cents < 500000 THEN '2500-5000' ELSE 'over-5000' END`

func bandCond(b catalog.PriceBand) string {
	switch b {
	case catalog.PriceUnder1000:
		return `a.price_cents < 100000`
	case catalog.Price1000to2500:
		return `(a.price_cents >= 100000 AND a.price_cents < 250000)`
	case catalog.Price2500to5000:
		return `(a.price_cents >= 250000 AND a.price_cents < 500000)`
	default:
		return `a.price_cents >= 500000`
	}
}

func toAny[T any](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func (q filterSQL) from(extra string) string {
	from := artworkFrom + extra
	if q.joinFTS {
		from += ` JOIN artworks_fts ON artworks_fts.rowid = a.id`
	}
	where := ""
	if len(q.cond) > 0 {
		where = ` WHERE ` + strings.Join(q.cond, " AND ")
	}
	return from + where
}

// orderBy returns the ORDER BY clause. Price sorts ignore sold works (their
// price is hidden) by pushing them, and price-on-request works, to the end.
func orderBy(f catalog.Filter) string {
	priceKey := `CASE WHEN a.status = 'sold' THEN NULL ELSE a.price_cents END`
	switch f.Sort {
	case catalog.SortArtist:
		return `ar.sort_name COLLATE NOCASE, a.year IS NULL, a.year, a.title COLLATE NOCASE, a.id`
	case catalog.SortYearAsc:
		return `a.year IS NULL, a.year, a.title COLLATE NOCASE, a.id`
	case catalog.SortPriceAsc:
		return `(` + priceKey + `) IS NULL, ` + priceKey + `, a.id`
	case catalog.SortPriceDesc:
		return `(` + priceKey + `) IS NULL, ` + priceKey + ` DESC, a.id`
	case catalog.SortRelevance:
		if f.Query != "" {
			return `bm25(artworks_fts, 3.0, 3.0, 1.0, 1.0, 1.0), a.id` // title and artist weigh ×3
		}
	}
	return `COALESCE(a.published_at, a.created_at) DESC, a.id DESC`
}

// List returns one page of works visible to v plus facet counts.
//
// Guests get an error (web.ErrSignInRequired) for any price filter or price
// sort, because the order or membership of results would leak prices. Prices
// are also stripped from the returned works for anyone not signed in, and for
// sold works for everyone but admins, as defence in depth.
func (s *Store) List(ctx context.Context, f catalog.Filter, v catalog.Viewer) (web.Page, error) {
	if !v.SignedIn() && (len(f.Prices) > 0 || f.Sort == catalog.SortPriceAsc || f.Sort == catalog.SortPriceDesc) {
		return web.Page{}, web.ErrSignInRequired
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = catalog.DefaultPerPage
	}
	if f.Query != "" && ftsQuery(f.Query) == "" {
		return web.Page{Facets: map[string][]web.FacetCount{}}, nil // nothing searchable
	}

	filter := s.buildFilter(f, v, "")
	var page web.Page
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) `+filter.from(""), filter.args...).Scan(&page.Total); err != nil {
		return web.Page{}, fmt.Errorf("count: %w", err)
	}

	args := append(append([]any{}, filter.args...), f.PerPage, (f.Page-1)*f.PerPage)
	//nolint:gosec // G202: SQL is assembled from package constants and ? placeholders; filter values are bound
	rows, err := s.DB.QueryContext(ctx, `SELECT `+artworkCols+` `+filter.from("")+` ORDER BY `+orderBy(f)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return web.Page{}, fmt.Errorf("list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		a, err := scanArtwork(rows)
		if err != nil {
			return web.Page{}, err
		}
		if !v.SignedIn() || (a.Status == catalog.StatusSold && v.Role != catalog.RoleAdmin) {
			a.PriceCents = nil
		}
		page.Items = append(page.Items, a)
	}
	if err := rows.Err(); err != nil {
		return web.Page{}, err
	}
	if err := s.attach(ctx, page.Items); err != nil {
		return web.Page{}, err
	}
	if page.Facets, err = s.facets(ctx, f, v); err != nil {
		return web.Page{}, err
	}
	return page, nil
}

var categoryLabels = map[catalog.Category]string{
	catalog.CategoryPrints: "Prints", catalog.CategoryPaintings: "Paintings", catalog.CategoryWorksOnPaper: "Works on Paper",
	catalog.CategorySculpture: "Sculpture", catalog.CategoryArtBooks: "Art Books",
}

var priceLabels = map[string]string{
	string(catalog.PriceUnder1000): "Under $1,000", string(catalog.Price1000to2500): "$1,000 – $2,500",
	string(catalog.Price2500to5000): "$2,500 – $5,000", string(catalog.PriceOver5000): "Over $5,000",
}

var statusLabels = map[string]string{"available": "Available", "on_hold": "On hold", "sold": "Sold"}

// facets runs one grouped query per facet. Each facet is counted over the
// filtered set minus its own selection, so multi-select facets stay useful.
// Price facets exist only for signed-in viewers.
func (s *Store) facets(ctx context.Context, f catalog.Filter, v catalog.Viewer) (map[string][]web.FacetCount, error) {
	type spec struct {
		name, valueExpr, labelExpr, join, extraCond, order string
		label                                              func(string) string
	}
	specs := []spec{
		{name: "artist", valueExpr: "ar.slug", labelExpr: "ar.display_name", order: "COUNT(*) DESC, ar.sort_name COLLATE NOCASE"},
		{name: "subject", valueExpr: "su.slug", labelExpr: "su.name", order: "COUNT(*) DESC, su.name",
			join: ` JOIN artwork_subjects xs ON xs.artwork_id = a.id JOIN subjects su ON su.id = xs.subject_id`},
		{name: "category", valueExpr: "a.category", labelExpr: "a.category", order: "COUNT(*) DESC, a.category",
			label: func(v string) string { return categoryLabels[catalog.Category(v)] }},
		{name: "decade", valueExpr: decadeExpr, labelExpr: decadeExpr, extraCond: "a.year IS NOT NULL", order: "1"},
		{name: "status", valueExpr: "a.status", labelExpr: "a.status", extraCond: "a.status IN ('available','on_hold','sold')", order: "1",
			label: func(v string) string { return statusLabels[v] }},
	}
	if v.SignedIn() {
		specs = append(specs, spec{name: "price", valueExpr: priceBandExpr, labelExpr: priceBandExpr,
			extraCond: "a.status <> 'sold' AND a.price_cents IS NOT NULL", order: "MIN(a.price_cents)",
			label: func(v string) string { return priceLabels[v] }})
	}

	out := map[string][]web.FacetCount{}
	for _, sp := range specs {
		filter := s.buildFilter(f, v, sp.name)
		if sp.extraCond != "" {
			filter.cond = append(filter.cond, sp.extraCond)
		}
		//nolint:gosec // G202: spec fields are the constants above; filter values are bound
		rows, err := s.DB.QueryContext(ctx,
			`SELECT `+sp.valueExpr+`, `+sp.labelExpr+`, COUNT(*) `+filter.from(sp.join)+` GROUP BY 1, 2 ORDER BY `+sp.order, filter.args...)
		if err != nil {
			return nil, fmt.Errorf("facet %s: %w", sp.name, err)
		}
		for rows.Next() {
			var fc web.FacetCount
			if err := rows.Scan(&fc.Value, &fc.Label, &fc.Count); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if sp.label != nil {
				fc.Label = sp.label(fc.Value)
			}
			out[sp.name] = append(out[sp.name], fc)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
