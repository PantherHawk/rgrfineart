// Package seo builds sitemaps, robots.txt, JSON-LD and legacy redirects.
// See docs/DESIGN.md §5 and §12. M1: stubs only.
package seo

import (
	"time"

	"github.com/rgrfinearts/rgrfinearts/server/internal/catalog"
)

type Env string

const (
	EnvDev     Env = "dev"
	EnvTest    Env = "test"
	EnvStaging Env = "staging"
	EnvProd    Env = "production"
)

// URLEntry is one sitemap <url>.
type URLEntry struct {
	Path    string
	LastMod time.Time
	Images  []string // absolute image URLs (image sitemap extension)
}

// Sitemap renders sitemap.xml (with the image namespace) for baseURL.
func Sitemap(baseURL string, entries []URLEntry) []byte { return nil }

// Robots renders robots.txt. Production disallows /admin, /account, /api and
// links the sitemap; every other environment disallows everything.
func Robots(env Env, baseURL string) string { return "" }

// ArtworkJSONLD renders a schema.org VisualArtwork. Prices are never
// included (they are gated); an Offer with availability appears only for
// available works.
func ArtworkJSONLD(baseURL string, a catalog.Artwork, artist catalog.Artist, imageURL string) []byte {
	return nil
}

// ArtistJSONLD renders a schema.org Person.
func ArtistJSONLD(baseURL string, a catalog.Artist) []byte { return nil }

// OrganizationJSONLD renders the ArtGallery for the home page.
func OrganizationJSONLD(baseURL string) []byte { return nil }

// Crumb is one breadcrumb.
type Crumb struct{ Name, Path string }

// BreadcrumbJSONLD renders a BreadcrumbList.
func BreadcrumbJSONLD(baseURL string, crumbs []Crumb) []byte { return nil }

// LegacyRedirect maps a WordPress-era path to its new path (DESIGN §5).
// ok=false means "not a legacy URL". Exact per-item mappings recorded by the
// importer are checked by the store first; this handles the patterns.
func LegacyRedirect(path string) (target string, ok bool) { return "", false }

// Meta holds the per-page head tags.
type Meta struct {
	Title, Description, Canonical, Image string
	NoIndex                              bool
}

// TitleFor builds "<page> · RGR Fine Arts", truncated to 60 chars on a word
// boundary with an ellipsis; the site name is always kept.
func TitleFor(page string) string { return "" }

// DescriptionFor truncates to <=155 chars on a word boundary.
func DescriptionFor(s string) string { return "" }
