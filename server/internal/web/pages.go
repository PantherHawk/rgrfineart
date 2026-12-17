package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

// --- errors -----------------------------------------------------------------

type errorView struct {
	base
	Heading, Message string
}

func (s *server) errorPage(w http.ResponseWriter, r *http.Request, status int, heading, msg string) {
	v := errorView{base: s.newBase(r, "", heading, msg, r.URL.Path), Heading: heading, Message: msg}
	v.Meta.NoIndex = true
	noStore(w)
	s.render(w, "error", v, status)
}

func (s *server) notFound(w http.ResponseWriter, r *http.Request) {
	s.errorPage(w, r, http.StatusNotFound, "We can’t find that page", "It may have moved or been sold and removed. You can browse everything we have right now.")
}

func (s *server) forbidden(w http.ResponseWriter, r *http.Request) {
	if isAPI(r) {
		s.jsonError(w, http.StatusForbidden, "forbidden")
		return
	}
	s.errorPage(w, r, http.StatusForbidden, "You don’t have access to that", "If you think this is a mistake, please contact us.")
}

func (s *server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed", "path", r.URL.Path, "err", err)
	s.errorPage(w, r, http.StatusInternalServerError, "Something went wrong", "We’ve logged the problem. Please try again in a moment.")
}

func (s *server) jsonError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"error":%q}`+"\n", msg)
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		s.notFound(w, r)
	case errors.Is(err, ErrSignInRequired):
		noStore(w)
		http.Redirect(w, r, "/signin?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
	default:
		s.serverError(w, r, err)
	}
}

func (s *server) catchAll(w http.ResponseWriter, r *http.Request) {
	if to, ok, err := s.Catalog.Redirect(r.Context(), r.URL.Path); err == nil && ok {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		http.Redirect(w, r, to, http.StatusMovedPermanently) //nolint:gosec // G710: target is a same-site path stored by the admin
		return
	}
	s.notFound(w, r)
}

// --- listings ---------------------------------------------------------------

type facetValue struct {
	Value, Label string
	Count        int
	Checked      bool
}

type facetGroup struct {
	Key, Title string
	Open       bool
	Values     []facetValue
}

type sortOption struct {
	Value, Label string
	Selected     bool
}

type gridView struct {
	Cards            []card
	Total            int
	Page, Pages      int
	PrevURL, NextURL string
	Groups           []facetGroup
	Sorts            []sortOption
	Active           bool // any user-chosen filter applied
	Query            string
	Sort             string
}

var facetTitles = []struct{ key, title string }{
	{"artist", "Artist"}, {"subject", "Subject"}, {"category", "Category"},
	{"decade", "Decade"}, {"status", "Availability"}, {"price", "Price"},
}

// buildGrid runs the query and shapes the result. user is what the visitor
// chose in the URL; fixed is added by the page itself (a category page, say)
// and is hidden from the facet UI and from canonical URLs.
func (s *server) buildGrid(w http.ResponseWriter, r *http.Request, user catalog.Filter, fixed func(*catalog.Filter), hide ...string) (gridView, bool) {
	f := user
	if fixed != nil {
		fixed(&f)
	}
	v := info(r).viewer
	page, err := s.Catalog.List(r.Context(), f, v)
	if err != nil {
		s.fail(w, r, err)
		return gridView{}, false
	}
	artists, err := s.artistMap(r)
	if err != nil {
		s.serverError(w, r, err)
		return gridView{}, false
	}
	g := gridView{Total: page.Total, Page: max(f.Page, 1), Query: user.Query, Sort: string(user.Sort)}
	for _, a := range page.Items {
		g.Cards = append(g.Cards, s.cardFor(a, artists, v))
	}
	per := f.PerPage
	if per < 1 {
		per = catalog.DefaultPerPage
	}
	g.Pages = max((page.Total+per-1)/per, 1)

	selected := map[string][]string{
		"artist": user.Artists, "subject": user.Subjects, "decade": user.Decades,
		"category": toStrings(user.Categories), "status": toStrings(user.Statuses), "price": toStrings(user.Prices),
	}
	for _, ft := range facetTitles {
		vals := page.Facets[ft.key]
		if len(vals) == 0 || slices.Contains(hide, ft.key) {
			continue
		}
		grp := facetGroup{Key: ft.key, Title: ft.title, Open: len(selected[ft.key]) > 0 || ft.key == "artist" || ft.key == "category"}
		for _, fc := range vals {
			grp.Values = append(grp.Values, facetValue{fc.Value, fc.Label, fc.Count, slices.Contains(selected[ft.key], fc.Value)})
		}
		g.Groups = append(g.Groups, grp)
	}
	for _, sel := range selected {
		if len(sel) > 0 {
			g.Active = true
		}
	}
	g.Sorts = s.sortOptions(user, v)

	pageURL := func(p int) string {
		u := user
		u.Page = p
		q := u.Encode()
		if q == "" {
			return r.URL.Path
		}
		return r.URL.Path + "?" + q
	}
	if g.Page > 1 {
		g.PrevURL = pageURL(g.Page - 1)
	}
	if g.Page < g.Pages {
		g.NextURL = pageURL(g.Page + 1)
	}
	return g, true
}

func toStrings[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}

func (s *server) sortOptions(f catalog.Filter, v catalog.Viewer) []sortOption {
	opts := []sortOption{{"recent", "Newest", false}, {"artist", "Artist A–Z", false}, {"year", "Year, oldest first", false}}
	if v.SignedIn() {
		opts = append(opts, sortOption{"price", "Price, low to high", false}, sortOption{"-price", "Price, high to low", false})
	}
	if f.Query != "" {
		opts = append([]sortOption{{"relevance", "Most relevant", false}}, opts...)
	}
	cur := string(f.Sort)
	if cur == "" {
		cur = opts[0].Value
	}
	for i := range opts {
		opts[i].Selected = opts[i].Value == cur
	}
	return opts
}

type listingView struct {
	base
	gridView
	Heading, Intro, Action string
	Search                 bool
	Crumbs                 []seo.Crumb
}

// listing renders any filterable grid page.
func (s *server) listing(w http.ResponseWriter, r *http.Request, nav, heading, intro, title string, fixed func(*catalog.Filter), hide ...string) {
	user, err := catalog.ParseFilter(r.URL.Query())
	if err != nil {
		s.errorPage(w, r, http.StatusBadRequest, "That filter isn’t valid", "Try clearing the filters and choosing again.")
		return
	}
	g, ok := s.buildGrid(w, r, user, fixed, hide...)
	if !ok {
		return
	}
	canonical := r.URL.Path
	if q := (catalog.Filter{Query: user.Query, Artists: user.Artists, Subjects: user.Subjects, Categories: user.Categories,
		Decades: user.Decades, Prices: user.Prices, Statuses: user.Statuses, Sort: user.Sort, Page: user.Page}).Encode(); q != "" && !isSearchPage(r) {
		canonical += "?" + q
	}
	if isSearchPage(r) {
		canonical = "/search"
	}
	desc := intro
	if desc == "" {
		desc = heading + " from Robert Rosenthal Fine Arts."
	}
	v := listingView{base: s.newBase(r, nav, title, desc, canonical), gridView: g, Heading: heading, Intro: intro, Action: r.URL.Path, Search: isSearchPage(r)}
	v.Meta.NoIndex = isSearchPage(r)
	var items []seo.Crumb
	for _, c := range g.Cards {
		if !c.Teaser {
			items = append(items, seo.Crumb{Name: c.Title, Path: c.Href})
		}
	}
	if len(items) > 0 && !isSearchPage(r) {
		v.JSONLD = jsonld(seo.ItemListJSONLD(s.Config.BaseURL, items))
	}
	cache(w, r, ttlPage)
	s.render(w, "listing", v, http.StatusOK)
}

func isSearchPage(r *http.Request) bool { return r.URL.Path == "/search" }

func (s *server) artworks(w http.ResponseWriter, r *http.Request) {
	s.listing(w, r, "artworks", "Artworks", "Browse every work we have, and filter by artist, subject, category, decade or availability.", "Artworks", nil)
}

func (s *server) recent(w http.ResponseWriter, r *http.Request) {
	s.listing(w, r, "recent", "Recent Acquisitions", "The newest additions to the gallery.", "Recent Acquisitions", func(f *catalog.Filter) {
		f.Sort = catalog.SortRecent
	})
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	s.listing(w, r, "search", "Search", "", "Search", nil)
}

func (s *server) category(c catalog.Category) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		label := categoryLabels[c]
		s.listing(w, r, string(c), label, label+" from Robert Rosenthal Fine Arts, with artist, subject and decade filters.", label,
			func(f *catalog.Filter) { f.Categories = []catalog.Category{c} }, "category")
	}
}

// --- home -------------------------------------------------------------------

type homeView struct {
	base
	Recent   []card
	Subjects []facetValue
}

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	v := info(r).viewer
	page, err := s.Catalog.List(r.Context(), catalog.Filter{Sort: catalog.SortRecent, Page: 1, PerPage: 8}, v)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	artists, err := s.artistMap(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	hv := homeView{base: s.newBase(r, "home", "Robert Rosenthal Fine Arts",
		"Fine prints, paintings and works on paper: American art of the 19th and 20th centuries, especially 1900 to 1950.", "/")}
	hv.JSONLD = jsonld(seo.OrganizationJSONLD(s.Config.BaseURL))
	for _, a := range page.Items {
		hv.Recent = append(hv.Recent, s.cardFor(a, artists, v))
	}
	for i, fc := range page.Facets["subject"] {
		if i == 12 {
			break
		}
		hv.Subjects = append(hv.Subjects, facetValue{Value: fc.Value, Label: fc.Label, Count: fc.Count})
	}
	cache(w, r, ttlPage)
	s.render(w, "home", hv, http.StatusOK)
}

// --- artwork ----------------------------------------------------------------

type detail struct{ Label, Value string }

type artworkView struct {
	base
	Work       catalog.Artwork
	Artist     catalog.Artist
	Caption    string
	Img        imgView
	PriceText  string
	PriceLink  bool // guests: the price text links to sign-in
	CanInquire bool
	OnHold     bool
	Details    []detail
	Notes      []string
	Tags       []tag
	More       []card
	Crumbs     []seo.Crumb
}

type tag struct{ Name, Path string }

func (s *server) artwork(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	a, artist, err := s.Catalog.Artwork(r.Context(), slug)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := info(r).viewer
	now := nowFunc()
	if !catalog.Visible(a, v, now) {
		if a.Status == catalog.StatusPreview && !v.SignedIn() && (a.PublishedAt == nil || !a.PublishedAt.After(now)) {
			noStore(w)
			http.Redirect(w, r, "/signin?next="+url.QueryEscape("/artworks/"+a.Slug), http.StatusSeeOther)
			return
		}
		s.notFound(w, r)
		return
	}

	caption := catalog.ArtistCaption(artist)
	desc := joinNonEmpty(". ", caption, joinNonEmpty(", ", a.Medium, a.DateText))
	if first := paragraphs(a.NotesMD); len(first) > 0 {
		desc = joinNonEmpty(". ", desc, first[0])
	}
	if len(desc) < 70 {
		desc = joinNonEmpty(". ", desc, "Available through Robert Rosenthal Fine Arts")
	}
	crumbs := []seo.Crumb{{Name: "Artworks", Path: "/artworks"}, {Name: artist.DisplayName, Path: "/artists/" + artist.Slug}, {Name: a.Title, Path: "/artworks/" + a.Slug}}

	av := artworkView{
		base: s.newBase(r, "artworks", a.Title+" by "+artist.DisplayName, desc, "/artworks/"+a.Slug),
		Work: a, Artist: artist, Caption: caption, Crumbs: crumbs,
		Img:        s.picture(a, a.Title+" by "+artist.DisplayName, "(min-width: 900px) 62vw, 100vw", true),
		OnHold:     a.Status == catalog.StatusOnHold,
		Notes:      paragraphs(a.NotesMD),
		CanInquire: a.Status == catalog.StatusAvailable || a.Status == catalog.StatusOnHold,
	}
	av.Meta.Image = s.ogImage(a)
	av.Meta.NoIndex = a.Status == catalog.StatusPreview || a.Status == catalog.StatusDraft
	av.PriceText = catalog.PriceLabel(a, v)
	av.PriceLink = !v.SignedIn() && a.Status != catalog.StatusSold

	framed := ""
	if a.Framed {
		framed = "Framed"
	}
	for _, d := range []detail{
		{"Medium", a.Medium}, {"Date", a.DateText}, {"Dimensions", a.Dimensions}, {"Edition", a.Edition},
		{"Signed", a.Signed}, {"Condition", a.Condition}, {"Provenance", a.Provenance},
		{"References", a.Refs}, {"Framing", framed},
	} {
		if d.Value != "" {
			av.Details = append(av.Details, d)
		}
	}
	for _, name := range a.Subjects {
		av.Tags = append(av.Tags, tag{name, "/subjects/" + catalog.Slugify(name)})
	}
	av.JSONLD = jsonld(
		seo.ArtworkJSONLD(s.Config.BaseURL, a, artist, imageOrEmpty(a, s.ogImage(a))),
		seo.BreadcrumbJSONLD(s.Config.BaseURL, crumbs),
	)

	// More by this artist is a nicety: if it fails the page still renders.
	if more, err := s.Catalog.List(r.Context(), catalog.Filter{Artists: []string{artist.Slug}, Sort: catalog.SortRecent, Page: 1, PerPage: 5}, v); err == nil {
		artists := map[string]catalog.Artist{artist.Slug: artist}
		for _, m := range more.Items {
			if m.Slug != a.Slug && m.ArtistSlug == artist.Slug && len(av.More) < 4 {
				c := s.cardFor(m, artists, v)
				c.Detail = "" // keep medium and date unique to the main work on this page
				av.More = append(av.More, c)
			}
		}
	}
	cache(w, r, ttlPage)
	s.render(w, "artwork", av, http.StatusOK)
}

// imageOrEmpty returns img only when the work really has an uploaded image,
// so JSON-LD never advertises the generic share card as the artwork itself.
func imageOrEmpty(a catalog.Artwork, img string) string {
	if len(a.Images) == 0 {
		return ""
	}
	return img
}

// --- artists and subjects ---------------------------------------------------

type letterGroup struct {
	Letter  string
	Artists []artistRow
}

type artistRow struct {
	Slug, SortName string
	Count          int
}

type artistsView struct {
	base
	Letters []letterGroup
}

func (s *server) artists(w http.ResponseWriter, r *http.Request) {
	list, err := s.Catalog.Artists(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	counts := map[string]int{}
	if page, err := s.Catalog.List(r.Context(), catalog.Filter{Page: 1, PerPage: 1}, info(r).viewer); err == nil {
		for _, fc := range page.Facets["artist"] {
			counts[fc.Value] = fc.Count
		}
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].SortName) < strings.ToLower(list[j].SortName) })
	av := artistsView{base: s.newBase(r, "artists", "Artists", "An A to Z index of the artists in our catalogue.", "/artists")}
	for _, a := range list {
		letter := "#"
		if rs := []rune(strings.ToUpper(a.SortName)); len(rs) > 0 && rs[0] >= 'A' && rs[0] <= 'Z' {
			letter = string(rs[0])
		}
		if n := len(av.Letters); n == 0 || av.Letters[n-1].Letter != letter {
			av.Letters = append(av.Letters, letterGroup{Letter: letter})
		}
		g := &av.Letters[len(av.Letters)-1]
		g.Artists = append(g.Artists, artistRow{a.Slug, a.SortName, counts[a.Slug]})
	}
	cache(w, r, ttlIndex)
	s.render(w, "artists", av, http.StatusOK)
}

type artistView struct {
	base
	Artist  catalog.Artist
	Caption string // "American (1895–1987)"
	Bio     []string
	gridView
	Crumbs []seo.Crumb
}

func (s *server) artist(w http.ResponseWriter, r *http.Request) {
	a, err := s.Catalog.Artist(r.Context(), r.PathValue("slug"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	user, err := catalog.ParseFilter(r.URL.Query())
	if err != nil {
		s.errorPage(w, r, http.StatusBadRequest, "That filter isn’t valid", "Try clearing the filters and choosing again.")
		return
	}
	user = catalog.Filter{Page: user.Page, Sort: user.Sort}
	g, ok := s.buildGrid(w, r, user, func(f *catalog.Filter) { f.Artists = []string{a.Slug} }, "artist")
	if !ok {
		return
	}
	full := catalog.ArtistCaption(a)
	life := strings.TrimPrefix(strings.TrimPrefix(full, a.DisplayName), ", ")
	crumbs := []seo.Crumb{{Name: "Artists", Path: "/artists"}, {Name: a.DisplayName, Path: "/artists/" + a.Slug}}
	desc := full + ". "
	if bio := paragraphs(a.BioMD); len(bio) > 0 {
		desc += bio[0]
	} else {
		desc += "Works by " + a.DisplayName + " at Robert Rosenthal Fine Arts."
	}
	v := artistView{base: s.newBase(r, "artists", a.DisplayName, desc, "/artists/"+a.Slug), Artist: a, Caption: life, Bio: paragraphs(a.BioMD), gridView: g, Crumbs: crumbs}
	v.JSONLD = jsonld(seo.ArtistJSONLD(s.Config.BaseURL, a), seo.BreadcrumbJSONLD(s.Config.BaseURL, crumbs))
	cache(w, r, ttlPage)
	s.render(w, "artist", v, http.StatusOK)
}

type subjectsView struct {
	base
	Subjects []facetValue
}

func (s *server) subjects(w http.ResponseWriter, r *http.Request) {
	page, err := s.Catalog.List(r.Context(), catalog.Filter{Page: 1, PerPage: 1}, info(r).viewer)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sv := subjectsView{base: s.newBase(r, "subjects", "Subjects", "Browse the catalogue by subject, from landscapes and portraits to social commentary.", "/subjects")}
	for _, fc := range page.Facets["subject"] {
		sv.Subjects = append(sv.Subjects, facetValue{Value: fc.Value, Label: fc.Label, Count: fc.Count})
	}
	sort.Slice(sv.Subjects, func(i, j int) bool {
		return strings.ToLower(sv.Subjects[i].Label) < strings.ToLower(sv.Subjects[j].Label)
	})
	cache(w, r, ttlIndex)
	s.render(w, "subjects", sv, http.StatusOK)
}

func (s *server) subject(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	// Find the display name from the subject facet; an unknown subject is a 404.
	probe, err := s.Catalog.List(r.Context(), catalog.Filter{Page: 1, PerPage: 1}, info(r).viewer)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	name := ""
	for _, fc := range probe.Facets["subject"] {
		if fc.Value == slug {
			name = fc.Label
		}
	}
	if name == "" {
		s.notFound(w, r)
		return
	}
	s.listing(w, r, "subjects", name, "Works on the subject “"+name+"” from Robert Rosenthal Fine Arts.", name,
		func(f *catalog.Filter) { f.Subjects = []string{slug} }, "subject")
}

// --- static pages -----------------------------------------------------------

type staticView struct {
	base
	Slug, Heading string
}

func (s *server) static(slug, heading, desc string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := staticView{base: s.newBase(r, slug, heading, desc, "/"+slug), Slug: slug, Heading: heading}
		cache(w, r, ttlIndex)
		s.render(w, "static", v, http.StatusOK)
	}
}

func (s *server) offline(w http.ResponseWriter, r *http.Request) {
	v := s.newBase(r, "", "Offline", "You appear to be offline.", "/offline")
	v.Meta.NoIndex = true
	cache(w, r, ttlIndex)
	s.render(w, "offline", v, http.StatusOK)
}

type contactView struct {
	base
	Artwork string
}

func (s *server) contact(w http.ResponseWriter, r *http.Request) {
	v := contactView{base: s.newBase(r, "contact", "Contact", "Contact Robert Rosenthal Fine Arts about a work, a purchase or a collection you’d like to sell.", "/contact")}
	if slug := r.URL.Query().Get("artwork"); catalog.Slugify(slug) == slug {
		v.Artwork = slug
	}
	private(w) // the page carries a per-visitor form
	s.render(w, "contact", v, http.StatusOK)
}

// contactPost is wired up with the inquiry service in M5.
func (s *server) contactPost(w http.ResponseWriter, r *http.Request) {
	s.errorPage(w, r, http.StatusNotImplemented, "The contact form isn’t switched on yet", "Please check back soon. It is part of the next release.")
}

// --- auth pages (flows arrive in M4) -----------------------------------------

type signinView struct {
	base
	Next string
}

func (s *server) signin(w http.ResponseWriter, r *http.Request) {
	next := auth.SafeNext(r.URL.Query().Get("next"))
	private(w)
	if info(r).sess != nil {
		http.Redirect(w, r, next, http.StatusSeeOther) //nolint:gosec // G710: next is validated by auth.SafeNext (same-site paths only)
		return
	}
	v := signinView{base: s.newBase(r, "", "Sign in", "Sign in to see prices and collector previews.", "/signin"), Next: next}
	v.Meta.NoIndex = true
	s.render(w, "signin", v, http.StatusOK)
}

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	private(w)
	if info(r).sess == nil {
		http.Redirect(w, r, "/signin?next=%2Faccount", http.StatusSeeOther)
		return
	}
	v := s.newBase(r, "", "Your account", "Your Robert Rosenthal Fine Arts account.", "/account")
	v.Meta.NoIndex = true
	s.render(w, "account", v, http.StatusOK)
}

// authCallback answers provider callbacks. Until the OIDC flow lands (M4)
// there is never a valid state to complete, so every callback is a bad request.
// It must not be a 403: Apple's form_post callback is deliberately cross-site.
func (s *server) authCallback(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("provider") {
	case "google", "apple":
		s.errorPage(w, r, http.StatusBadRequest, "That sign-in link has expired", "Please start again from the sign-in page.")
	default:
		s.notFound(w, r)
	}
}

func (s *server) adminShell(w http.ResponseWriter, r *http.Request) {
	v := s.newBase(r, "", "Admin", "Gallery administration.", "/admin")
	v.Meta.NoIndex = true
	private(w)
	s.render(w, "admin", v, http.StatusOK)
}

func (s *server) adminAPI(w http.ResponseWriter, r *http.Request) {
	s.jsonError(w, http.StatusNotImplemented, "not implemented yet")
}

// --- favourites API ---------------------------------------------------------

func (s *server) favoriteTarget(w http.ResponseWriter, r *http.Request) (slug string, userID int64, ok bool) {
	v := info(r).viewer
	if !v.SignedIn() {
		s.jsonError(w, http.StatusUnauthorized, "sign in required")
		return "", 0, false
	}
	slug = r.PathValue("slug")
	a, _, err := s.Catalog.Artwork(r.Context(), slug)
	if err != nil || !catalog.Visible(a, v, nowFunc()) {
		s.jsonError(w, http.StatusNotFound, "not found")
		return "", 0, false
	}
	return slug, v.UserID, true
}

func (s *server) favoriteAdd(w http.ResponseWriter, r *http.Request) {
	slug, uid, ok := s.favoriteTarget(w, r)
	if !ok {
		return
	}
	if s.Favorites == nil {
		s.jsonError(w, http.StatusNotImplemented, "favorites not available")
		return
	}
	if err := s.Favorites.Add(r.Context(), uid, slug); err != nil {
		s.log.Error("favorite add", "err", err)
		s.jsonError(w, http.StatusInternalServerError, "could not save")
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) favoriteRemove(w http.ResponseWriter, r *http.Request) {
	slug, uid, ok := s.favoriteTarget(w, r)
	if !ok {
		return
	}
	if s.Favorites == nil {
		s.jsonError(w, http.StatusNotImplemented, "favorites not available")
		return
	}
	if err := s.Favorites.Remove(r.Context(), uid, slug); err != nil {
		s.log.Error("favorite remove", "err", err)
		s.jsonError(w, http.StatusInternalServerError, "could not remove")
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}
