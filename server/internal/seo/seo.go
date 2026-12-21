// Package seo builds sitemaps, robots.txt, JSON-LD and legacy redirects.
// See docs/DESIGN.md §5 and §12.
package seo

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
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
func Sitemap(baseURL string, entries []URLEntry) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">` + "\n")
	for _, e := range entries {
		b.WriteString("  <url><loc>")
		_ = xml.EscapeText(&b, []byte(baseURL+e.Path))
		b.WriteString("</loc>")
		if !e.LastMod.IsZero() {
			b.WriteString("<lastmod>" + e.LastMod.UTC().Format("2006-01-02") + "</lastmod>")
		}
		for _, img := range e.Images {
			b.WriteString("<image:image><image:loc>")
			_ = xml.EscapeText(&b, []byte(img))
			b.WriteString("</image:loc></image:image>")
		}
		b.WriteString("</url>\n")
	}
	b.WriteString("</urlset>\n")
	return b.Bytes()
}

// Robots renders robots.txt. Production disallows /admin, /account, /api and
// links the sitemap; every other environment disallows everything.
func Robots(env Env, baseURL string) string {
	if env != EnvProd {
		return "User-agent: *\nDisallow: /\n"
	}
	return "User-agent: *\nDisallow: /admin\nDisallow: /account\nDisallow: /api\nDisallow: /auth\nDisallow: /signin\n\nSitemap: " + baseURL + "/sitemap.xml\n"
}

// marshal encodes JSON-LD. encoding/json escapes <, > and & by default, so the
// output is safe inside a <script> element.
func marshal(v map[string]any) []byte {
	out, err := json.Marshal(v)
	if err != nil {
		return []byte("{}") // unreachable: only strings, ints and nested maps go in
	}
	return out
}

func personName(artist catalog.Artist, baseURL string) map[string]any {
	return map[string]any{"@type": "Person", "name": artist.DisplayName, "url": baseURL + "/artists/" + artist.Slug}
}

// ArtworkJSONLD renders a schema.org VisualArtwork. Prices are never
// included (they are gated); an Offer with availability appears only for
// available works.
func ArtworkJSONLD(baseURL string, a catalog.Artwork, artist catalog.Artist, imageURL string) []byte {
	url := baseURL + "/artworks/" + a.Slug
	m := map[string]any{
		"@context": "https://schema.org",
		"@type":    "VisualArtwork",
		"name":     a.Title,
		"url":      url,
		"creator":  personName(artist, baseURL),
	}
	if a.Medium != "" {
		m["artMedium"] = a.Medium
	}
	if a.DateText != "" {
		m["dateCreated"] = a.DateText
	} else if a.Year != nil {
		m["dateCreated"] = strconv.Itoa(*a.Year)
	}
	if a.Edition != "" {
		m["artEdition"] = a.Edition
	}
	if a.Dimensions != "" {
		m["size"] = a.Dimensions
	}
	if imageURL != "" {
		m["image"] = imageURL
	}
	if a.Status == catalog.StatusAvailable {
		m["offers"] = map[string]any{"@type": "Offer", "url": url, "availability": "https://schema.org/InStock"}
	}
	return marshal(m)
}

// ArtistJSONLD renders a schema.org Person.
func ArtistJSONLD(baseURL string, a catalog.Artist) []byte {
	m := map[string]any{
		"@context": "https://schema.org",
		"@type":    "Person",
		"name":     a.DisplayName,
		"url":      baseURL + "/artists/" + a.Slug,
	}
	if a.Nationality != "" {
		m["nationality"] = a.Nationality
	}
	if a.Born != nil {
		m["birthDate"] = strconv.Itoa(*a.Born)
	}
	if a.Died != nil {
		m["deathDate"] = strconv.Itoa(*a.Died)
	}
	return marshal(m)
}

// OrganizationJSONLD renders the ArtGallery for the home page.
func OrganizationJSONLD(baseURL string) []byte {
	return marshal(map[string]any{
		"@context":      "https://schema.org",
		"@type":         "ArtGallery",
		"name":          "Robert Rosenthal Fine Arts",
		"alternateName": "RGR Fine Arts",
		"url":           baseURL + "/",
		"logo":          baseURL + "/static/icon-512.png",
	})
}

// Crumb is one breadcrumb.
type Crumb struct{ Name, Path string }

// BreadcrumbJSONLD renders a BreadcrumbList.
func BreadcrumbJSONLD(baseURL string, crumbs []Crumb) []byte {
	items := make([]any, len(crumbs))
	for i, c := range crumbs {
		items[i] = map[string]any{"@type": "ListItem", "position": i + 1, "name": c.Name, "item": baseURL + c.Path}
	}
	return marshal(map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": items})
}

// legacyCategories maps WordPress category slugs to current category paths.
var legacyCategories = map[string]string{
	"prints": "/prints", "paintings": "/paintings", "works-on-paper": "/works-on-paper",
	"sculptures": "/sculpture", "sculpture": "/sculpture", "art-books": "/art-books",
}

// LegacyRedirect maps a WordPress-era path to its new path (DESIGN §5).
// ok=false means "not a legacy URL". Exact per-item mappings recorded by the
// importer are checked by the store first; this handles the patterns.
func LegacyRedirect(path string) (target string, ok bool) {
	if path == "" || path[0] != '/' {
		return "", false
	}
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return "", false // "/" itself
	}
	switch {
	case strings.HasPrefix(trimmed, "/category_new/"):
		if slug := strings.TrimPrefix(trimmed, "/category_new/"); slug != "" && !strings.Contains(slug, "/") {
			return "/artists/" + slug, true
		}
	case strings.HasPrefix(trimmed, "/main-categories"):
		// Seen in the wild: "/main-categories//art-books/" (double slash).
		cat := strings.Trim(strings.TrimPrefix(trimmed, "/main-categories"), "/")
		if to, found := legacyCategories[cat]; found {
			return to, true
		}
		return "/artworks", true
	case trimmed == "/artists-names":
		return "/artists", true
	case trimmed == "/latest-releases":
		return "/recent", true
	case trimmed == "/contact-us":
		return "/contact", true
	case strings.HasPrefix(trimmed, "/wp-content/uploads/"):
		return "/artworks", true
	}
	if trimmed != path && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, "/\\") {
		return trimmed, true // trailing-slash normalisation
	}
	return "", false
}

// Meta holds the per-page head tags.
type Meta struct {
	Title, Description, Canonical, Image string
	NoIndex                              bool
}

const (
	siteSuffix    = " · RGR Fine Arts"
	maxTitleRunes = 60
	maxDescRunes  = 155
	ellipsis      = "…"
	siteNameOnly  = "RGR Fine Arts"
)

// truncate shortens s to at most max runes on a word boundary, appending an
// ellipsis. Strings that already fit are returned unchanged.
func truncate(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)[:limit-1]
	cut := string(r)
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.-–—") + ellipsis
}

// TitleFor builds "<page> · RGR Fine Arts", truncated to 60 chars on a word
// boundary with an ellipsis; the site name is always kept.
func TitleFor(page string) string {
	page = strings.Join(strings.Fields(page), " ")
	if page == "" {
		return siteNameOnly
	}
	room := maxTitleRunes - utf8.RuneCountInString(siteSuffix)
	return truncate(page, room) + siteSuffix
}

// DescriptionFor truncates to <=155 chars on a word boundary.
func DescriptionFor(s string) string { return truncate(s, maxDescRunes) }

// ItemListJSONLD renders an ItemList for a listing page. Entries are plain
// name/path pairs, so nothing price-related can appear.
func ItemListJSONLD(baseURL string, items []Crumb) []byte {
	list := make([]any, len(items))
	for i, it := range items {
		list[i] = map[string]any{"@type": "ListItem", "position": i + 1, "name": it.Name, "url": baseURL + it.Path}
	}
	return marshal(map[string]any{"@context": "https://schema.org", "@type": "ItemList", "itemListElement": list})
}
