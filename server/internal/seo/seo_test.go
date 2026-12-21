package seo

import (
	"encoding/json"
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

const base = "https://rgrfinearts20.fly.dev"

func ip(i int) *int     { return &i }
func cp(c int64) *int64 { return &c }

func TestSitemapIsValidXML(t *testing.T) {
	lm := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	out := Sitemap(base, []URLEntry{
		{Path: "/", LastMod: lm},
		{Path: "/artworks/close-quarters", LastMod: lm, Images: []string{"https://img.example/a.jpg"}},
	})
	var doc struct {
		XMLName xml.Name `xml:"urlset"`
		URLs    []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
			Images  []struct {
				Loc string `xml:"loc"`
			} `xml:"image"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("invalid XML: %v\n%s", err, out)
	}
	if len(doc.URLs) != 2 || doc.URLs[1].Loc != base+"/artworks/close-quarters" || doc.URLs[1].LastMod != "2026-11-01" {
		t.Errorf("unexpected sitemap: %+v", doc)
	}
	if len(doc.URLs[1].Images) != 1 {
		t.Error("image sitemap entries missing")
	}
	if !strings.Contains(string(out), `xmlns:image="http://www.google.com/schemas/sitemap-image/1.1"`) {
		t.Error("image namespace missing")
	}
}

func TestRobots(t *testing.T) {
	prod := Robots(EnvProd, base)
	for _, want := range []string{"Disallow: /admin", "Disallow: /account", "Disallow: /api", "Sitemap: " + base + "/sitemap.xml"} {
		if !strings.Contains(prod, want) {
			t.Errorf("prod robots missing %q:\n%s", want, prod)
		}
	}
	if strings.Contains(prod, "Disallow: /\n") {
		t.Error("prod must not disallow everything")
	}
	for _, env := range []Env{EnvStaging, EnvDev, EnvTest} {
		if !strings.Contains(Robots(env, base), "Disallow: /\n") {
			t.Errorf("%s must disallow everything", env)
		}
	}
}

func TestArtworkJSONLD(t *testing.T) {
	artist := catalog.Artist{Slug: "bacon-peggy", DisplayName: "Peggy Bacon", Nationality: "American", Born: ip(1895), Died: ip(1987)}
	a := catalog.Artwork{Slug: "country-dressmaking", Title: "Country Dressmaking", Medium: "Drypoint", DateText: "ca. 1925", Year: ip(1925),
		Edition: "Unknown, but small", PriceCents: cp(180000), Status: catalog.StatusAvailable}
	var m map[string]any
	if err := json.Unmarshal(ArtworkJSONLD(base, a, artist, "https://img.example/x.jpg"), &m); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if m["@context"] != "https://schema.org" || m["@type"] != "VisualArtwork" || m["name"] != "Country Dressmaking" || m["artMedium"] != "Drypoint" {
		t.Errorf("core fields wrong: %v", m)
	}
	if m["url"] != base+"/artworks/country-dressmaking" {
		t.Errorf("url %v", m["url"])
	}
	creator, _ := m["creator"].(map[string]any)
	if creator["@type"] != "Person" || creator["name"] != "Peggy Bacon" {
		t.Errorf("creator %v", creator)
	}
	raw := string(ArtworkJSONLD(base, a, artist, ""))
	if strings.Contains(raw, "1800") || strings.Contains(raw, "price\"") {
		t.Error("price must never appear in JSON-LD")
	}
	offers, _ := m["offers"].(map[string]any)
	if offers["availability"] != "https://schema.org/InStock" {
		t.Errorf("available works carry InStock offer: %v", offers)
	}
	a.Status = catalog.StatusSold
	var sold map[string]any
	_ = json.Unmarshal(ArtworkJSONLD(base, a, artist, ""), &sold)
	if _, has := sold["offers"]; has {
		t.Error("sold works have no offer")
	}
}

func TestArtistAndOrgJSONLD(t *testing.T) {
	var p map[string]any
	_ = json.Unmarshal(ArtistJSONLD(base, catalog.Artist{Slug: "bacon-peggy", DisplayName: "Peggy Bacon", Nationality: "American", Born: ip(1895), Died: ip(1987)}), &p)
	if p["@type"] != "Person" || p["birthDate"] != "1895" || p["deathDate"] != "1987" || p["nationality"] != "American" {
		t.Errorf("person %v", p)
	}
	var o map[string]any
	_ = json.Unmarshal(OrganizationJSONLD(base), &o)
	if o["@type"] != "ArtGallery" || o["name"] != "Robert Rosenthal Fine Arts" {
		t.Errorf("org %v", o)
	}
	var b map[string]any
	_ = json.Unmarshal(BreadcrumbJSONLD(base, []Crumb{{"Artists", "/artists"}, {"Peggy Bacon", "/artists/bacon-peggy"}}), &b)
	items, _ := b["itemListElement"].([]any)
	if b["@type"] != "BreadcrumbList" || len(items) != 2 {
		t.Errorf("breadcrumbs %v", b)
	}
}

func TestLegacyRedirects(t *testing.T) {
	cases := map[string]string{
		"/category_new/bacon-peggy/":       "/artists/bacon-peggy",
		"/category_new/bacon-peggy":        "/artists/bacon-peggy",
		"/main-categories/prints/":         "/prints",
		"/main-categories/works-on-paper/": "/works-on-paper",
		"/main-categories/sculptures/":     "/sculpture",
		"/main-categories/art-books/":      "/art-books",
		"/artists-names/":                  "/artists",
		"/artworks/":                       "/artworks",
		"/latest-releases/":                "/recent",
		"/contact-us/":                     "/contact",
		"/artworks/close-quarters/":        "/artworks/close-quarters",
		"/subjects/wpa/":                   "/subjects/wpa",
	}
	for in, want := range cases {
		got, ok := LegacyRedirect(in)
		if !ok || got != want {
			t.Errorf("LegacyRedirect(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, notLegacy := range []string{"/", "/artworks/close-quarters", "/artists/bacon-peggy", "/about"} {
		if _, ok := LegacyRedirect(notLegacy); ok {
			t.Errorf("%q is not legacy", notLegacy)
		}
	}
}

func TestTitleAndDescription(t *testing.T) {
	if got := TitleFor("Country Dressmaking by Peggy Bacon"); got != "Country Dressmaking by Peggy Bacon · RGR Fine Arts" {
		t.Errorf("title %q", got)
	}
	long := TitleFor(strings.Repeat("word ", 30))
	if len([]rune(long)) > 60 || !strings.HasSuffix(long, "· RGR Fine Arts") || !strings.Contains(long, "…") {
		t.Errorf("long title %q", long)
	}
	d := DescriptionFor(strings.Repeat("lorem ipsum ", 40))
	if len([]rune(d)) > 155 || strings.HasSuffix(d, " ") {
		t.Errorf("desc %q", d)
	}
}

func TestItemListJSONLD(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal(ItemListJSONLD(base, []Crumb{{"Close Quarters", "/artworks/close-quarters"}, {"Cash Dollars", "/artworks/cash-dollars"}}), &m); err != nil {
		t.Fatal(err)
	}
	items, _ := m["itemListElement"].([]any)
	first, _ := items[0].(map[string]any)
	if m["@type"] != "ItemList" || len(items) != 2 || first["url"] != base+"/artworks/close-quarters" || first["position"] != float64(1) {
		t.Errorf("item list %v", m)
	}
}

func TestLegacyRedirectNeverLeavesSite(t *testing.T) {
	for _, p := range []string{"//evil.example/", "//evil.example//", "/\\evil.example/", "///evil.example/x/"} {
		if to, ok := LegacyRedirect(p); ok {
			t.Errorf("LegacyRedirect(%q) = %q, must not redirect", p, to)
		}
	}
}
