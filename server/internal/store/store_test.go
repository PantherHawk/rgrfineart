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
