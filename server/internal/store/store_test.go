package store

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

var (
	guest     = catalog.Viewer{Role: catalog.RoleGuest}
	collector = catalog.Viewer{Role: catalog.RoleCollector, UserID: 1}
	admin     = catalog.Viewer{Role: catalog.RoleAdmin, UserID: 2}
)

func seeded(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.LoadFixtures(ctx, "../../testdata/fixtures/catalog.json"); err != nil {
		t.Fatalf("fixtures: %v", err)
	}
	return s
}

func list(t *testing.T, s *Store, raw string, v catalog.Viewer) web.Page {
	t.Helper()
	q, _ := url.ParseQuery(raw)
	f, err := catalog.ParseFilter(q)
	if err != nil {
		t.Fatalf("filter %q: %v", raw, err)
	}
	p, err := s.List(context.Background(), f, v)
	if err != nil {
		t.Fatalf("list %q: %v", raw, err)
	}
	return p
}

func slugs(p web.Page) []string {
	out := make([]string, len(p.Items))
	for i, a := range p.Items {
		out[i] = a.Slug
	}
	return out
}

func TestMigrationsAreIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	ctx := context.Background()
	s1, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	v1, _ := s1.SchemaVersion(ctx)
	_ = s1.Close()
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	v2, _ := s2.SchemaVersion(ctx)
	if v1 == 0 || v1 != v2 {
		t.Errorf("schema versions %d → %d", v1, v2)
	}
}

func TestFixturesLoadOnceAndRoundTrip(t *testing.T) {
	s := seeded(t)
	if err := s.LoadFixtures(context.Background(), "../../testdata/fixtures/catalog.json"); err != nil {
		t.Fatal("second load must be idempotent:", err)
	}
	if p := list(t, s, "", admin); p.Total != 7 {
		t.Errorf("want 7 artworks, got %d", p.Total)
	}
	a, artist, err := s.Artwork(context.Background(), "country-dressmaking")
	if err != nil {
		t.Fatal(err)
	}
	if a.Title != "Country Dressmaking" || a.Medium != "Drypoint" || a.Refs != "Flint 55" || a.PriceCents == nil || *a.PriceCents != 180000 {
		t.Errorf("artwork fields: %+v", a)
	}
	if artist.DisplayName != "Peggy Bacon" || artist.Born == nil || *artist.Born != 1895 {
		t.Errorf("artist: %+v", artist)
	}
	if len(a.Subjects) != 3 {
		t.Errorf("subjects %v", a.Subjects)
	}
	if _, _, err := s.Artwork(context.Background(), "nope"); !errors.Is(err, web.ErrNotFound) {
		t.Errorf("missing artwork must be web.ErrNotFound, got %v", err)
	}
}

func TestListingVisibility(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	if err := s.SetStatus(ctx, "close-quarters", catalog.StatusPreview); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStatus(ctx, "an-object-of-interest", catalog.StatusDraft); err != nil {
		t.Fatal(err)
	}
	g := slugs(list(t, s, "", guest))
	if contains(g, "an-object-of-interest") {
		t.Error("draft listed to guest")
	}
	if !contains(g, "close-quarters") {
		t.Error("preview teaser should be listed for guests")
	}
	if contains(slugs(list(t, s, "", collector)), "an-object-of-interest") {
		t.Error("draft listed to collector")
	}
	if !contains(slugs(list(t, s, "", admin)), "an-object-of-interest") {
		t.Error("admin sees drafts")
	}
}

func TestFacetsAndFilters(t *testing.T) {
	s := seeded(t)
	if got := list(t, s, "artist=barnet-will", guest).Total; got != 1 {
		t.Errorf("barnet works: %d", got)
	}
	if got := list(t, s, "artist=bacon-peggy&status=available", guest).Total; got != 4 {
		t.Errorf("bacon available: %d", got)
	}
	if got := list(t, s, "decade=1940s", guest).Total; got != 2 {
		t.Errorf("1940s: %d", got)
	}
	if got := list(t, s, "subject=rural-scenes", guest).Total; got != 3 {
		t.Errorf("rural scenes: %d", got)
	}
	if got := list(t, s, "price=1000-2500", collector).Total; got != 3 {
		t.Errorf("1000–2500: %d", got)
	}
	// Price filters/sorts ignore sold works, whose price is hidden (only sold work under $1,000 is 'outskirts').
	if got := list(t, s, "price=under-1000", collector).Total; got != 0 {
		t.Errorf("sold prices must not be filterable: %d", got)
	}
	p := list(t, s, "", guest)
	counts := map[string]int{}
	for _, fc := range p.Facets["artist"] {
		counts[fc.Value] = fc.Count
	}
	if counts["bacon-peggy"] != 6 || counts["barnet-will"] != 1 {
		t.Errorf("artist facet counts %v", counts)
	}
	if len(p.Facets["price"]) != 0 {
		t.Error("guests must not get price facets (prices are gated)")
	}
}

func TestPriceSortGatedForGuests(t *testing.T) {
	s := seeded(t)
	q, _ := url.ParseQuery("sort=price")
	f, _ := catalog.ParseFilter(q)
	if _, err := s.List(context.Background(), f, guest); err == nil {
		t.Error("guests cannot sort by price (would leak price order)")
	}
	got := slugs(list(t, s, "sort=-price&status=available", collector))
	if len(got) == 0 || got[0] != "makeshift-kitchen" && got[0] != "cash-dollars" {
		t.Errorf("highest available price first, got %v", got)
	}
}

func TestFullTextSearch(t *testing.T) {
	s := seeded(t)
	if got := slugs(list(t, s, "q=kitchen", guest)); len(got) == 0 || got[0] != "makeshift-kitchen" {
		t.Errorf("kitchen → %v", got)
	}
	if got := list(t, s, "q=drypoint", guest).Total; got != 6 {
		t.Errorf("drypoint → %d", got)
	}
	if got := slugs(list(t, s, "q=dress", guest)); !contains(got, "country-dressmaking") {
		t.Errorf("prefix search dress → %v", got)
	}
	if got := slugs(list(t, s, "q=peggy+bacon+steamship", guest)); len(got) == 0 || got[0] != "close-quarters" {
		t.Errorf("artist + notes → %v", got)
	}
	if got := list(t, s, `q=%22%29+OR+1%3D1+--`, guest).Total; got != 0 {
		t.Errorf("FTS syntax must be escaped, got %d", got)
	}
}

func TestUpsertUserLinksVerifiedEmailOnly(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	id1, err := s.UpsertUser(ctx, "google", "g-123", "ada@example.com", true, "Ada", catalog.RoleCollector)
	if err != nil || id1 == 0 {
		t.Fatal(err)
	}
	id2, _ := s.UpsertUser(ctx, "apple", "a-999", "ada@example.com", true, "Ada", catalog.RoleCollector)
	if id2 != id1 {
		t.Error("verified same email links identities")
	}
	id3, _ := s.UpsertUser(ctx, "apple", "a-evil", "ada@example.com", false, "Mallory", catalog.RoleCollector)
	if id3 == id1 {
		t.Error("unverified email must NOT link to an existing account")
	}
}

func TestRedirectsAndSitemap(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	to, ok, err := s.Redirect(ctx, "/artworks/makeshift-kitchen/")
	if err != nil || !ok || to != "/artworks/makeshift-kitchen" {
		t.Errorf("recorded legacy path: %q %v %v", to, ok, err)
	}
	entries, err := s.SitemapEntries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, e := range entries {
		paths[e.Path] = true
	}
	for _, want := range []string{"/", "/artworks/makeshift-kitchen", "/artists/bacon-peggy", "/prints", "/about"} {
		if !paths[want] {
			t.Errorf("sitemap missing %s", want)
		}
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func TestListNeverReturnsPricesToGuests(t *testing.T) {
	s := seeded(t)
	for _, a := range list(t, s, "", guest).Items {
		if a.PriceCents != nil {
			t.Errorf("guest got a price for %s", a.Slug)
		}
	}
	var sawPrice bool
	for _, a := range list(t, s, "", collector).Items {
		if a.Status == catalog.StatusSold && a.PriceCents != nil {
			t.Errorf("collector got a price for sold work %s", a.Slug)
		}
		if a.PriceCents != nil {
			sawPrice = true
		}
	}
	if !sawPrice {
		t.Error("collectors should see prices on unsold works")
	}
}

func TestGuestPriceFilterIsRejected(t *testing.T) {
	s := seeded(t)
	q, _ := url.ParseQuery("price=1000-2500")
	f, _ := catalog.ParseFilter(q)
	if _, err := s.List(context.Background(), f, guest); !errors.Is(err, web.ErrSignInRequired) {
		t.Errorf("price filter must not work for guests (membership leaks price), got %v", err)
	}
}

func TestPaginationAndSortOrder(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	f := catalog.Filter{Sort: catalog.SortYearAsc, Page: 2, PerPage: 3}
	p, err := s.List(ctx, f, guest)
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 7 || len(p.Items) != 3 {
		t.Fatalf("page 2 of 3: total=%d items=%d", p.Total, len(p.Items))
	}
	f.Page, f.PerPage = 1, 7
	all, _ := s.List(ctx, f, guest)
	last := all.Items[len(all.Items)-1]
	if last.Year != nil {
		t.Errorf("works without a year sort last, got %s with year %d", last.Slug, *last.Year)
	}
}

func TestFixtureReloadDoesNotClobberEdits(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	if err := s.SetStatus(ctx, "cash-dollars", catalog.StatusSold); err != nil {
		t.Fatal(err)
	}
	if err := s.LoadFixtures(ctx, "../../testdata/fixtures/catalog.json"); err != nil {
		t.Fatal(err)
	}
	a, _, _ := s.Artwork(ctx, "cash-dollars")
	if a.Status != catalog.StatusSold {
		t.Errorf("reloading fixtures reverted an edit: %s", a.Status)
	}
	if err := s.SetStatus(ctx, "nope", catalog.StatusSold); !errors.Is(err, web.ErrNotFound) {
		t.Errorf("unknown slug → ErrNotFound, got %v", err)
	}
	if err := s.SetStatus(ctx, "cash-dollars", "bogus"); err == nil {
		t.Error("invalid status must be rejected")
	}
}

func TestUpsertUserRoles(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	id, err := s.UpsertUser(ctx, "google", "g-1", "owner@example.com", true, "Owner", catalog.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	role := func() string {
		var r string
		_ = s.DB.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, id).Scan(&r)
		return r
	}
	if role() != "admin" {
		t.Fatalf("role %s", role())
	}
	// Removed from the allow-list: next sign-in demotes, and an empty name keeps the old one.
	if _, err := s.UpsertUser(ctx, "google", "g-1", "owner@example.com", true, "", catalog.RoleCollector); err != nil {
		t.Fatal(err)
	}
	var name string
	_ = s.DB.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, id).Scan(&name)
	if role() != "collector" || name != "Owner" {
		t.Errorf("role=%s name=%q", role(), name)
	}
	// An unverified email can never be admin.
	bad, err := s.UpsertUser(ctx, "apple", "a-x", "evil@example.com", false, "X", catalog.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	var r string
	_ = s.DB.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, bad).Scan(&r)
	if r != "collector" {
		t.Errorf("unverified user got role %s", r)
	}
	if _, err := s.UpsertUser(ctx, "google", "g-2", "x@example.com", true, "", "root"); err == nil {
		t.Error("invalid role must be rejected")
	}
}

func TestSitemapExcludesPreviewsAndDrafts(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	_ = s.SetStatus(ctx, "close-quarters", catalog.StatusPreview)
	_ = s.SetStatus(ctx, "an-object-of-interest", catalog.StatusDraft)
	entries, err := s.SitemapEntries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Path == "/artworks/close-quarters" || e.Path == "/artworks/an-object-of-interest" {
			t.Errorf("non-public work in sitemap: %s", e.Path)
		}
	}
	if to, ok, _ := s.Redirect(ctx, "/artworks/an-object-of-interest/"); ok {
		t.Errorf("drafts must not redirect (would reveal them): %q", to)
	}
}

func TestFacetsIgnoreTheirOwnSelection(t *testing.T) {
	s := seeded(t)
	p := list(t, s, "artist=barnet-will", guest)
	counts := map[string]int{}
	for _, fc := range p.Facets["artist"] {
		counts[fc.Value] = fc.Count
	}
	if counts["bacon-peggy"] != 6 {
		t.Errorf("selecting one artist should still show the others' counts: %v", counts)
	}
}
