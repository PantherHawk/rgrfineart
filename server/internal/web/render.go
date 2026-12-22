package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/media"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

//go:embed templates
var templateFS embed.FS

// parseTemplates builds one template set per page: the shared layout plus that
// page's own file, so every page can define its own "content" block.
func parseTemplates(a *assets) (map[string]*template.Template, error) {
	funcs := template.FuncMap{
		"asset":         a.URL,
		"providerLabel": providerLabel,
		"plural": func(n int, one, many string) string {
			if n == 1 {
				return fmt.Sprintf("%d %s", n, one)
			}
			return fmt.Sprintf("%d %s", n, many)
		},
		"paras": paragraphs,
	}
	shared, err := fs.Glob(templateFS, "templates/layout/*.gohtml")
	if err != nil {
		return nil, err
	}
	pages, err := fs.Glob(templateFS, "templates/pages/*.gohtml")
	if err != nil {
		return nil, err
	}
	out := map[string]*template.Template{}
	for _, p := range pages {
		name := strings.TrimSuffix(path.Base(p), ".gohtml")
		t, err := template.New(name).Funcs(funcs).ParseFS(templateFS, append(append([]string{}, shared...), p)...)
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", name, err)
		}
		out[name] = t
	}
	return out, nil
}

// paragraphs splits plain text on blank lines. Notes and bios are stored as
// Markdown but rendered as escaped paragraphs until the admin editor (M6)
// decides on a safe Markdown subset.
func paragraphs(s string) []string {
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// --- view building blocks ---------------------------------------------------

// base is embedded in every page view.
type base struct {
	Meta       seo.Meta
	JSONLD     []template.JS
	Nonce      string
	Nav        string
	SignedIn   bool
	IsAdmin    bool
	SignInURL  string
	CSRF       string
	Year       int
	Providers  []string
	Categories []navCat
	// Scripts are same-origin modules, sent with the nonce.
	Scripts []string
}

type navCat struct{ Path, Label string }

var categoryNav = func() []navCat {
	var out []navCat
	for _, c := range catalog.Categories {
		out = append(out, navCat{"/" + string(c), categoryLabels[c]})
	}
	return out
}()

var categoryLabels = map[catalog.Category]string{
	catalog.CategoryPrints: "Prints", catalog.CategoryPaintings: "Paintings", catalog.CategoryWorksOnPaper: "Works on Paper",
	catalog.CategorySculpture: "Sculpture", catalog.CategoryArtBooks: "Art Books",
}

// newBase fills the common head/nav data. title is the page-specific part;
// the site name is appended by seo.TitleFor.
func (s *server) newBase(r *http.Request, nav, title, desc, canonicalPath string) base {
	ri := info(r)
	b := base{
		Meta: seo.Meta{
			Title:       seo.TitleFor(title),
			Description: seo.DescriptionFor(desc),
			Canonical:   s.Config.BaseURL + canonicalPath,
			Image:       s.Config.BaseURL + "/static/og-default.png",
		},
		Nonce: ri.nonce,
		// Pages with an island or the admin app replace this with their bundle.
		Scripts:    []string{s.assets.URL("register-sw.js")},
		Nav:        nav,
		SignedIn:   ri.viewer.SignedIn(),
		IsAdmin:    ri.viewer.Role == catalog.RoleAdmin,
		SignInURL:  "/signin?next=" + url.QueryEscape(r.URL.RequestURI()),
		Year:       nowFunc().Year(),
		Providers:  s.Config.AuthProviders,
		Categories: categoryNav,
	}
	if ri.sess != nil {
		b.CSRF = ri.sess.CSRF
	}
	return b
}

func jsonld(parts ...[]byte) []template.JS {
	out := make([]template.JS, 0, len(parts))
	for _, p := range parts {
		out = append(out, template.JS(p)) //nolint:gosec // produced by encoding/json in package seo, which escapes <, > and &
	}
	return out
}

// render executes a page template into a buffer first, so a template error
// becomes a clean 500 instead of a half-written page.
func (s *server) render(w http.ResponseWriter, page string, view any, status int) {
	t, ok := s.tpl[page]
	if !ok {
		s.log.Error("missing template", "page", page)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base", view); err != nil {
		s.log.Error("render", "page", page, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// --- images -----------------------------------------------------------------

type source struct {
	Type   string
	Srcset template.Srcset
}

type imgView struct {
	Sources       []source
	Src           template.URL
	Srcset        template.Srcset
	Sizes         string
	Width, Height int
	Alt           string
	Eager         bool
}

// Variant URLs are {ImgBase}/{key}/{width}.jpg; the media pipeline writes
// exactly these.
func (s *server) variantURL(key string, width int, ext string) string {
	return fmt.Sprintf("%s/%s/%d.%s", s.Config.ImgBase, key, width, ext)
}

// publicWidths are the widths the pipeline wrote for an original of this width
// that anyone may fetch (not the gated ones).
func publicWidths(original int) []int {
	var out []int
	for _, w := range media.VariantWidths(original) {
		if w < media.GatedWidth {
			out = append(out, w)
		}
	}
	return out
}

// picture returns the responsive <img> for an artwork. Works that have no
// uploaded image yet get a neutral placeholder with the same 4:5 box, so the
// layout never shifts.
func (s *server) picture(a catalog.Artwork, alt, sizes string, eager bool) imgView {
	if len(a.Images) == 0 || s.Config.ImgBase == "" {
		return imgView{Src: "/static/placeholder.svg", Width: 800, Height: 1000, Alt: "Image coming soon", Eager: eager}
	}
	im := a.Images[0]
	if im.Alt != "" {
		alt = im.Alt
	}
	widths := publicWidths(im.Width)
	srcset := func(ext string) template.Srcset {
		parts := make([]string, len(widths))
		for i, w := range widths {
			parts[i] = fmt.Sprintf("%s %dw", s.variantURL(im.Key, w, ext), w)
		}
		return template.Srcset(strings.Join(parts, ", ")) //nolint:gosec // G203: built from our own storage keys and integer widths
	}
	fallback := widths[len(widths)-1]
	return imgView{
		Src:    template.URL(s.variantURL(im.Key, fallback, "jpg")), //nolint:gosec // G203: built from our own storage key
		Srcset: srcset("jpg"),
		Sizes:  sizes,
		Width:  im.Width, Height: im.Height,
		Alt: alt, Eager: eager,
	}
}

// ogImage is the absolute share-card image for an artwork.
func (s *server) ogImage(a catalog.Artwork) string {
	if len(a.Images) == 0 || s.Config.ImgBase == "" {
		return s.Config.BaseURL + "/static/og-default.png"
	}
	widths := publicWidths(a.Images[0].Width)
	best := widths[0]
	for _, w := range widths {
		if w <= 1280 {
			best = w
		}
	}
	return s.variantURL(a.Images[0].Key, best, "jpg")
}

// --- cards ------------------------------------------------------------------

type card struct {
	Href, Title, ArtistLine, Detail string
	Badge, BadgeClass               string
	Price                           string // listing pages only
	Teaser                          bool
	Img                             imgView
}

const cardSizes = "(min-width: 900px) 230px, 50vw"

// cardFor builds a grid card. Previews are teasers for guests: no title,
// image or details, only an invitation to sign in.
func (s *server) cardFor(a catalog.Artwork, artists map[string]catalog.Artist, v catalog.Viewer) card {
	c := card{Href: "/artworks/" + a.Slug}
	if a.Status == catalog.StatusPreview && !v.SignedIn() {
		c.Teaser = true
		c.Title = "Collector preview"
		c.Detail = "Sign in to see this work"
		c.Img = s.picture(catalog.Artwork{}, "", cardSizes, false)
		return c
	}
	artist := artists[a.ArtistSlug]
	c.Title = a.Title
	c.ArtistLine = artist.DisplayName
	c.Detail = joinNonEmpty(" · ", a.Medium, a.DateText)
	c.Img = s.picture(a, a.Title+" by "+artist.DisplayName, cardSizes, false)
	switch a.Status {
	case catalog.StatusSold:
		c.Badge = "Sold"
	case catalog.StatusOnHold:
		c.Badge, c.BadgeClass = "On hold", "hold"
	case catalog.StatusPreview:
		c.Badge = "Collector preview"
	case catalog.StatusDraft:
		c.Badge = "Draft"
	}
	return c
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func (s *server) artistMap(r *http.Request) (map[string]catalog.Artist, error) {
	list, err := s.Catalog.Artists(r.Context())
	if err != nil {
		return nil, err
	}
	m := make(map[string]catalog.Artist, len(list))
	for _, a := range list {
		m[a.Slug] = a
	}
	return m, nil
}
