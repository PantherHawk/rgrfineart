package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

// The JSON the search island reads, both embedded in the page and from
// /api/search. It is built per viewer: price_cents stays null for guests and
// for sold works, and a preview is only a teaser to a guest.

type searchCard struct {
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	DateText   string `json:"date_text"`
	Medium     string `json:"medium"`
	Status     string `json:"status"`
	PriceCents *int64 `json:"price_cents"`
	Thumb      string `json:"thumb"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

type searchFacet struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type searchResult struct {
	SignedIn bool                     `json:"signed_in"`
	Total    int                      `json:"total"`
	Query    string                   `json:"query"`
	Cards    []searchCard             `json:"cards"`
	Facets   map[string][]searchFacet `json:"facets"`
}

const thumbWidth = 640

func (s *server) searchCard(a catalog.Artwork, artists map[string]catalog.Artist, v catalog.Viewer) searchCard {
	c := searchCard{Slug: a.Slug, Status: string(a.Status), Thumb: "/static/placeholder.svg", Width: 800, Height: 1000}
	if a.Status == catalog.StatusPreview && !v.SignedIn() {
		c.Title = "Collector preview"
		return c
	}
	c.Title, c.Artist, c.DateText, c.Medium = a.Title, artists[a.ArtistSlug].DisplayName, a.DateText, a.Medium
	if v.SignedIn() && a.Status != catalog.StatusSold {
		c.PriceCents = a.PriceCents
	}
	if len(a.Images) > 0 && s.Config.ImgBase != "" {
		im := a.Images[0]
		widths := publicWidths(min(im.Width, thumbWidth))
		c.Thumb = s.variantURL(im.Key, widths[len(widths)-1], "jpg")
		c.Width, c.Height = im.Width, im.Height
	}
	return c
}

func (s *server) searchState(user catalog.Filter, g gridView, v catalog.Viewer) ([]byte, error) {
	out := searchResult{SignedIn: v.SignedIn(), Total: g.Total, Query: user.Encode(), Cards: []searchCard{}, Facets: map[string][]searchFacet{}}
	for _, a := range g.items {
		out.Cards = append(out.Cards, s.searchCard(a, g.artists, v))
	}
	for _, grp := range g.Groups {
		for _, f := range grp.Values {
			out.Facets[grp.Key] = append(out.Facets[grp.Key], searchFacet{f.Value, f.Label, f.Count})
		}
	}
	return json.Marshal(out)
}

// apiSearch serves the island. It goes through Catalog.List like the HTML
// listing does, so visibility and price gating live in one place.
func (s *server) apiSearch(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	user, err := catalog.ParseFilter(r.URL.Query())
	if err != nil {
		s.jsonError(w, http.StatusBadRequest, "invalid filter")
		return
	}
	v := info(r).viewer
	page, err := s.Catalog.List(r.Context(), user, v)
	switch {
	case errors.Is(err, ErrSignInRequired):
		s.jsonError(w, http.StatusUnauthorized, "sign in required")
		return
	case err != nil:
		s.log.Error("api search", "err", err)
		s.jsonError(w, http.StatusInternalServerError, "search failed")
		return
	}
	s.noteMiss(r, page.Total)
	artists, err := s.artistMap(r)
	if err != nil {
		s.log.Error("api search", "err", err)
		s.jsonError(w, http.StatusInternalServerError, "search failed")
		return
	}
	g := gridView{items: page.Items, artists: artists, Total: page.Total}
	for _, ft := range facetTitles {
		grp := facetGroup{Key: ft.key}
		for _, f := range page.Facets[ft.key] {
			grp.Values = append(grp.Values, facetValue{Value: f.Value, Label: f.Label, Count: f.Count})
		}
		g.Groups = append(g.Groups, grp)
	}
	body, err := s.searchState(user, g, v)
	if err != nil {
		s.log.Error("api search", "err", err)
		s.jsonError(w, http.StatusInternalServerError, "search failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body) //nolint:gosec // G705: encoding/json output served as application/json with nosniff
}

// islandScript is the bundle's hashed URL, or "" when it has not been built.
func (s *server) islandScript() string {
	return s.assets.hashed["islands.js"]
}
