package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

// ---- fixture-backed fakes -------------------------------------------------

type fixture struct {
	Artists []struct {
		Slug        string `json:"slug"`
		SortName    string `json:"sort_name"`
		DisplayName string `json:"display_name"`
		Nationality string `json:"nationality"`
		Bio         string `json:"bio"`
		LegacyPath  string `json:"legacy_path"`
		Born, Died  *int
	} `json:"artists"`
	Artworks []struct {
		Slug       string   `json:"slug"`
		Artist     string   `json:"artist"`
		Title      string   `json:"title"`
		Medium     string   `json:"medium"`
		Category   string   `json:"category"`
		Status     string   `json:"status"`
		LegacyPath string   `json:"legacy_path"`
		DateText   string   `json:"date_text"`
		Year       *int     `json:"year"`
		PriceCents *int64   `json:"price_cents"`
		Subjects   []string `json:"subjects"`
	} `json:"artworks"`
}

type fakeCatalog struct {
	artists  map[string]catalog.Artist
	artworks map[string]catalog.Artwork
}

func loadFake(t *testing.T) *fakeCatalog {
	t.Helper()
	b, err := os.ReadFile("../../testdata/fixtures/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	fc := &fakeCatalog{artists: map[string]catalog.Artist{}, artworks: map[string]catalog.Artwork{}}
	for i, a := range fx.Artists {
		fc.artists[a.Slug] = catalog.Artist{ID: int64(i + 1), Slug: a.Slug, SortName: a.SortName, DisplayName: a.DisplayName,
			Nationality: a.Nationality, Born: a.Born, Died: a.Died, BioMD: a.Bio}
	}
	for i, w := range fx.Artworks {
		fc.artworks[w.Slug] = catalog.Artwork{ID: int64(i + 1), Slug: w.Slug, ArtistSlug: w.Artist, Title: w.Title, Medium: w.Medium,
			Category: catalog.Category(w.Category), Status: catalog.Status(w.Status), DateText: w.DateText, Year: w.Year,
			PriceCents: w.PriceCents, Subjects: w.Subjects}
	}
	// extra works to exercise gating
	fc.artworks["secret-preview"] = catalog.Artwork{ID: 100, Slug: "secret-preview", ArtistSlug: "bacon-peggy", Title: "Secret Preview",
		Category: catalog.CategoryPrints, Status: catalog.StatusPreview}
	fc.artworks["draft-work"] = catalog.Artwork{ID: 101, Slug: "draft-work", ArtistSlug: "bacon-peggy", Title: "Draft Work",
		Category: catalog.CategoryPrints, Status: catalog.StatusDraft}
	return fc
}

func (f *fakeCatalog) Artwork(_ context.Context, slug string) (catalog.Artwork, catalog.Artist, error) {
	a, ok := f.artworks[slug]
	if !ok {
		return catalog.Artwork{}, catalog.Artist{}, ErrNotFound
	}
	return a, f.artists[a.ArtistSlug], nil
}
func (f *fakeCatalog) Artist(_ context.Context, slug string) (catalog.Artist, error) {
	a, ok := f.artists[slug]
	if !ok {
		return catalog.Artist{}, ErrNotFound
	}
	return a, nil
}
func (f *fakeCatalog) Artists(context.Context) ([]catalog.Artist, error) {
	out := []catalog.Artist{}
	for _, a := range f.artists {
		out = append(out, a)
	}
	return out, nil
}
func (f *fakeCatalog) List(_ context.Context, fl catalog.Filter, v catalog.Viewer) (Page, error) {
	p := Page{}
	for _, a := range f.artworks {
		if catalog.Listed(a, v, time.Now()) {
			p.Items = append(p.Items, a)
		}
	}
	p.Total = len(p.Items)
	return p, nil
}
func (f *fakeCatalog) Redirect(context.Context, string) (string, bool, error) { return "", false, nil }
func (f *fakeCatalog) SitemapEntries(context.Context) ([]seo.URLEntry, error) {
	return []seo.URLEntry{{Path: "/"}, {Path: "/artworks/close-quarters"}}, nil
}
func (f *fakeCatalog) Ping(context.Context) error { return nil }

type fakeSessions map[string]auth.Session

func (s fakeSessions) Lookup(_ context.Context, raw string) (auth.Session, error) {
	if sess, ok := s[raw]; ok {
		return sess, nil
	}
	return auth.Session{}, errors.New("no session")
}

type fakeFavorites struct{}

func (fakeFavorites) Add(context.Context, int64, string) error    { return nil }
func (fakeFavorites) Remove(context.Context, int64, string) error { return nil }

const (
	collectorTok = "collector-token"
	adminTok     = "admin-token"
)

func newServer(t *testing.T, env seo.Env) http.Handler {
	t.Helper()
	exp := time.Now().Add(time.Hour)
	return New(Deps{
		Config:    Config{Env: env, BaseURL: "https://rgrfinearts20.fly.dev", ImgBase: "https://img.example"},
		Catalog:   loadFake(t),
		Favorites: fakeFavorites{},
		Sessions: fakeSessions{
			collectorTok: {UserID: 7, Role: catalog.RoleCollector, CSRF: "csrf-c", ExpiresAt: exp},
			adminTok:     {UserID: 1, Role: catalog.RoleAdmin, CSRF: "csrf-a", ExpiresAt: exp},
		},
	})
}

type resp struct {
	code int
	hdr  http.Header
	body string
}

func do(t *testing.T, h http.Handler, method, path, token string, hdr map[string]string) resp {
	t.Helper()
	r := httptest.NewRequest(method, "https://rgrfinearts20.fly.dev"+path, nil)
	r.Header.Set("Accept", "text/html")
	if token != "" {
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: token})
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Result().Body)
	return resp{w.Code, w.Result().Header, string(b)}
}

// ---- tests ----------------------------------------------------------------

func TestPublicPagesRender(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	pages := map[string]string{
		"/":                             "Robert Rosenthal Fine Arts",
		"/artworks":                     "Makeshift Kitchen",
		"/artworks/country-dressmaking": "Country Dressmaking",
		"/artists":                      "Bacon, Peggy",
		"/artists/bacon-peggy":          "Peggy Bacon, American (1895–1987)",
		"/prints":                       "Drypoint",
		"/recent":                       "Recent Acquisitions",
		"/about":                        "About",
		"/how-to-purchase":              "How to Purchase",
		"/sell-to-us":                   "Sell to Us",
		"/contact":                      "Contact",
	}
	for path, want := range pages {
		r := do(t, h, "GET", path, "", nil)
		if r.code != 200 {
			t.Errorf("GET %s = %d", path, r.code)
			continue
		}
		if !strings.Contains(r.hdr.Get("Content-Type"), "text/html") {
			t.Errorf("%s content-type %q", path, r.hdr.Get("Content-Type"))
		}
		if !strings.Contains(r.body, want) {
			t.Errorf("%s missing %q", path, want)
		}
		if !strings.Contains(r.body, `<html lang="en"`) {
			t.Errorf("%s missing lang attribute (a11y)", path)
		}
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	for _, path := range []string{"/", "/artworks/close-quarters", "/nope", "/healthz", "/sitemap.xml"} {
		r := do(t, h, "GET", path, "", nil)
		csp := r.hdr.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "object-src 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s CSP missing %q: %q", path, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
			t.Errorf("%s CSP must not allow unsafe-*", path)
		}
		checks := map[string]string{
			"Strict-Transport-Security":  "max-age=63072000; includeSubDomains; preload",
			"X-Content-Type-Options":     "nosniff",
			"Referrer-Policy":            "strict-origin-when-cross-origin",
			"Cross-Origin-Opener-Policy": "same-origin",
		}
		for k, v := range checks {
			if r.hdr.Get(k) != v {
				t.Errorf("%s %s = %q want %q", path, k, r.hdr.Get(k), v)
			}
		}
		if !strings.Contains(r.hdr.Get("Permissions-Policy"), "geolocation=()") {
			t.Errorf("%s Permissions-Policy", path)
		}
		if r.hdr.Get("Server") != "" || r.hdr.Get("X-Powered-By") != "" {
			t.Errorf("%s leaks server identity", path)
		}
	}
}

func TestCSPNonceMatchesScripts(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	r1 := do(t, h, "GET", "/artworks", "", nil)
	r2 := do(t, h, "GET", "/artworks", "", nil)
	m := regexp.MustCompile(`'nonce-([A-Za-z0-9+/=_-]{16,})'`).FindStringSubmatch(r1.hdr.Get("Content-Security-Policy"))
	if m == nil {
		t.Fatal("CSP needs a script nonce")
	}
	if !strings.Contains(r1.body, `nonce="`+m[1]+`"`) {
		t.Error("inline/island scripts must carry the nonce")
	}
	if r1.hdr.Get("Content-Security-Policy") == r2.hdr.Get("Content-Security-Policy") {
		t.Error("nonce must be unique per response")
	}
}

func TestPriceGating(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	g := do(t, h, "GET", "/artworks/makeshift-kitchen", "", nil)
	if !strings.Contains(g.body, "Sign in for price") || strings.Contains(g.body, "$3,500") || strings.Contains(g.body, "350000") {
		t.Error("guest must not see the price anywhere in the HTML")
	}
	c := do(t, h, "GET", "/artworks/makeshift-kitchen", collectorTok, nil)
	if !strings.Contains(c.body, "$3,500") {
		t.Error("collector sees the price")
	}
	s := do(t, h, "GET", "/artworks/outskirts-of-town-from-wellfleet-series", collectorTok, nil)
	if !strings.Contains(s.body, "Sold") || strings.Contains(s.body, "$800") {
		t.Error("sold works hide price")
	}
}

func TestCacheHeaders(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	g := do(t, h, "GET", "/artworks/close-quarters", "", nil)
	if cc := g.hdr.Get("Cache-Control"); !strings.Contains(cc, "public") || !strings.Contains(cc, "s-maxage=300") || !strings.Contains(cc, "stale-while-revalidate") {
		t.Errorf("guest pages are CDN cacheable, got %q", cc)
	}
	c := do(t, h, "GET", "/artworks/close-quarters", collectorTok, nil)
	if cc := c.hdr.Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("signed-in pages must be private, no-store, got %q", cc)
	}
	if !strings.Contains(g.hdr.Get("Vary"), "Cookie") {
		t.Error("Vary: Cookie required")
	}
	for _, p := range []string{"/signin", "/account"} {
		if cc := do(t, h, "GET", p, collectorTok, nil).hdr.Get("Cache-Control"); cc != "private, no-store" {
			t.Errorf("%s cache %q", p, cc)
		}
	}
}

func TestPreviewAndDraftGating(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	r := do(t, h, "GET", "/artworks/secret-preview", "", nil)
	if r.code != http.StatusSeeOther || r.hdr.Get("Location") != "/signin?next=%2Fartworks%2Fsecret-preview" {
		t.Errorf("guest preview → sign-in redirect, got %d %q", r.code, r.hdr.Get("Location"))
	}
	if do(t, h, "GET", "/artworks/secret-preview", collectorTok, nil).code != 200 {
		t.Error("collector sees preview")
	}
	if do(t, h, "GET", "/artworks/draft-work", "", nil).code != 404 || do(t, h, "GET", "/artworks/draft-work", collectorTok, nil).code != 404 {
		t.Error("drafts 404 for non-admins (no existence leak)")
	}
	if do(t, h, "GET", "/artworks/draft-work", adminTok, nil).code != 200 {
		t.Error("admin can view drafts")
	}
	list := do(t, h, "GET", "/artworks", "", nil)
	if !strings.Contains(list.body, "Collector preview") || strings.Contains(list.body, "Draft Work") {
		t.Error("listing: preview teaser yes, draft no")
	}
}

func TestAdminGating(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	if r := do(t, h, "GET", "/admin", "", nil); r.code != http.StatusSeeOther || !strings.HasPrefix(r.hdr.Get("Location"), "/signin") {
		t.Errorf("guest /admin → signin, got %d", r.code)
	}
	if r := do(t, h, "GET", "/admin", collectorTok, nil); r.code != http.StatusForbidden {
		t.Errorf("collector /admin → 403, got %d", r.code)
	}
	if r := do(t, h, "GET", "/admin", adminTok, nil); r.code != 200 {
		t.Errorf("admin /admin → 200, got %d", r.code)
	}
	if r := do(t, h, "GET", "/api/admin/artworks", collectorTok, map[string]string{"Accept": "application/json"}); r.code != http.StatusForbidden {
		t.Errorf("collector admin API → 403, got %d", r.code)
	}
}

func TestCSRFOnStateChanges(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	base := map[string]string{"Origin": "https://rgrfinearts20.fly.dev", "Content-Type": "application/json"}
	if r := do(t, h, "POST", "/api/favorites/close-quarters", collectorTok, base); r.code != http.StatusForbidden {
		t.Errorf("missing CSRF token → 403, got %d", r.code)
	}
	ok := map[string]string{"Origin": "https://rgrfinearts20.fly.dev", "X-CSRF-Token": "csrf-c"}
	if r := do(t, h, "POST", "/api/favorites/close-quarters", collectorTok, ok); r.code != http.StatusNoContent {
		t.Errorf("valid CSRF → 204, got %d", r.code)
	}
	evil := map[string]string{"Origin": "https://evil.example", "X-CSRF-Token": "csrf-c"}
	if r := do(t, h, "POST", "/api/favorites/close-quarters", collectorTok, evil); r.code != http.StatusForbidden {
		t.Errorf("cross-origin → 403, got %d", r.code)
	}
}

// Sign in with Apple posts its callback cross-site (response_mode=form_post).
// The CSRF/Origin layer must not reject it; the sealed state decides instead.
// With no valid state the answer is 400, never the 403 reserved for CSRF.
func TestAppleFormPostCallbackIsNotCSRFBlocked(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	hdr := map[string]string{
		"Origin":         "https://appleid.apple.com",
		"Sec-Fetch-Site": "cross-site",
		"Content-Type":   "application/x-www-form-urlencoded",
	}
	r := do(t, h, "POST", "/auth/apple/callback", "", hdr)
	if r.code != http.StatusBadRequest {
		t.Errorf("apple callback with no valid state → 400, got %d", r.code)
	}
	// Everything else stays protected: a cross-site POST elsewhere is still refused.
	if r := do(t, h, "POST", "/api/favorites/close-quarters", collectorTok, hdr); r.code != http.StatusForbidden {
		t.Errorf("cross-site POST to /api → 403, got %d", r.code)
	}
}

func TestLegacyRedirects(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	cases := map[string]string{
		"/category_new/bacon-peggy/": "/artists/bacon-peggy",
		"/main-categories/prints/":   "/prints",
		"/latest-releases/":          "/recent",
		"/artworks/close-quarters/":  "/artworks/close-quarters",
	}
	for from, to := range cases {
		r := do(t, h, "GET", from, "", nil)
		if r.code != http.StatusMovedPermanently || r.hdr.Get("Location") != to {
			t.Errorf("%s → %d %q, want 301 %q", from, r.code, r.hdr.Get("Location"), to)
		}
	}
}

func TestNotFound(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	r := do(t, h, "GET", "/artworks/does-not-exist", "", nil)
	if r.code != 404 || !strings.Contains(r.body, "<html") {
		t.Errorf("friendly HTML 404 expected, got %d", r.code)
	}
	if r := do(t, h, "GET", "/artworks?category=posters", "", nil); r.code != 400 {
		t.Errorf("junk filter → 400, got %d", r.code)
	}
}

func TestSEOOnArtworkPage(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	r := do(t, h, "GET", "/artworks/country-dressmaking", "", nil)
	for _, want := range []string{
		`<link rel="canonical" href="https://rgrfinearts20.fly.dev/artworks/country-dressmaking">`,
		`<meta property="og:title"`,
		`<meta property="og:image"`,
		`<meta name="description"`,
		`<script type="application/ld+json"`,
		`"@type":"VisualArtwork"`,
		`"@type":"BreadcrumbList"`,
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("artwork page missing %s", want)
		}
	}
	if !regexp.MustCompile(`<title>Country Dressmaking[^<]*· RGR Fine Arts</title>`).MatchString(r.body) {
		t.Error("title format")
	}
	if !regexp.MustCompile(`<h1[^>]*>Country Dressmaking</h1>`).MatchString(r.body) {
		t.Error("exactly the artwork title as h1")
	}
}

func TestImagesHaveDimensionsAndAlt(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	r := do(t, h, "GET", "/artworks", "", nil)
	imgs := regexp.MustCompile(`<img [^>]*>`).FindAllString(r.body, -1)
	if len(imgs) == 0 {
		t.Fatal("listing should render artwork thumbnails")
	}
	for _, img := range imgs {
		for _, attr := range []string{"width=", "height=", "alt=", `loading=`, `decoding="async"`} {
			if !strings.Contains(img, attr) {
				t.Errorf("img missing %s: %s", attr, img)
			}
		}
	}
}

func TestRobotsAndNoindexPerEnv(t *testing.T) {
	prod := newServer(t, seo.EnvProd)
	stg := newServer(t, seo.EnvStaging)
	if r := do(t, prod, "GET", "/robots.txt", "", nil); !strings.Contains(r.body, "Disallow: /admin") || r.hdr.Get("X-Robots-Tag") != "" {
		t.Errorf("prod robots: %q / %q", r.body, r.hdr.Get("X-Robots-Tag"))
	}
	if r := do(t, stg, "GET", "/", "", nil); r.hdr.Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("staging must send X-Robots-Tag noindex, got %q", r.hdr.Get("X-Robots-Tag"))
	}
	if r := do(t, prod, "GET", "/sitemap.xml", "", nil); r.code != 200 || !strings.Contains(r.hdr.Get("Content-Type"), "xml") {
		t.Errorf("sitemap %d %q", r.code, r.hdr.Get("Content-Type"))
	}
}

func TestHealthz(t *testing.T) {
	r := do(t, newServer(t, seo.EnvProd), "GET", "/healthz", "", nil)
	if r.code != 200 || strings.TrimSpace(r.body) != "ok" || r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("healthz %d %q", r.code, r.body)
	}
}

func TestDevAuthNotInProductionBuild(t *testing.T) {
	// This file builds without the devauth tag, i.e. exactly like production.
	for _, env := range []seo.Env{seo.EnvProd, seo.EnvStaging} {
		h := newServer(t, env)
		if r := do(t, h, "GET", "/auth/dev/signin?email=owner@rgrfinearts.com", "", nil); r.code != 404 {
			t.Errorf("%s: dev auth route must not exist, got %d", env, r.code)
		}
	}
}

func TestPWAAssets(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	m := do(t, h, "GET", "/manifest.webmanifest", "", nil)
	var man map[string]any
	if err := json.Unmarshal([]byte(m.body), &man); err != nil || man["name"] != "Robert Rosenthal Fine Arts" || man["display"] != "standalone" {
		t.Errorf("manifest: %v %v", err, man)
	}
	if r := do(t, h, "GET", "/sw.js", "", nil); r.code != 200 || !strings.Contains(r.hdr.Get("Content-Type"), "javascript") {
		t.Errorf("service worker %d", r.code)
	}
	if home := do(t, h, "GET", "/", "", nil); !strings.Contains(home.body, `rel="manifest"`) {
		t.Error("home links manifest")
	}
}

func TestNoJavaScriptOnContentPages(t *testing.T) {
	// DESIGN §9: artwork, artist and home pages ship 0 KB of JS up front.
	h := newServer(t, seo.EnvProd)
	for _, p := range []string{"/", "/artworks/close-quarters", "/artists/bacon-peggy"} {
		body := do(t, h, "GET", p, "", nil).body
		if !strings.Contains(body, "</html>") {
			t.Errorf("%s did not render a page", p)
		}
		// JSON-LD blocks are data, not code; anything else with src= is eager JS.
		for _, tag := range regexp.MustCompile(`<script[^>]*>`).FindAllString(body, -1) {
			if strings.Contains(tag, "src=") {
				t.Errorf("%s loads a script eagerly: %s", p, tag)
			}
		}
	}
}

func TestArtworkPageKeepsMediumUnique(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	body := do(t, h, "GET", "/artworks/country-dressmaking", "", nil).body
	if n := strings.Count(body, ">Drypoint<"); n != 1 {
		t.Errorf("medium should appear once on the artwork page, got %d", n)
	}
}

func TestNoOpenRedirectViaDoubleSlash(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	for _, p := range []string{"//evil.example/", "//evil.example//", "/%5Cevil.example/"} {
		r := do(t, h, "GET", p, "", nil)
		// The mux may clean the path into a same-site redirect; it must never
		// produce a scheme-relative or backslash target that leaves the site.
		if loc := r.hdr.Get("Location"); loc != "" && (!strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") || strings.HasPrefix(loc, "/\\")) {
			t.Errorf("GET %q redirected off-site to %q", p, loc)
		}
	}
}
