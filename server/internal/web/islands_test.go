package web

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

type apiBody struct {
	SignedIn bool   `json:"signed_in"`
	Total    int    `json:"total"`
	Query    string `json:"query"`
	Cards    []struct {
		Slug       string `json:"slug"`
		Title      string `json:"title"`
		Artist     string `json:"artist"`
		Status     string `json:"status"`
		PriceCents *int64 `json:"price_cents"`
		Thumb      string `json:"thumb"`
	} `json:"cards"`
}

func apiSearch(t *testing.T, token, query string) (resp, apiBody) {
	t.Helper()
	r := do(t, newServer(t, seo.EnvProd), "GET", "/api/search?"+query, token, nil)
	var b apiBody
	if r.code == 200 {
		if err := json.Unmarshal([]byte(r.body), &b); err != nil {
			t.Fatalf("bad JSON: %v: %s", err, r.body)
		}
	}
	return r, b
}

func TestAPISearchNeverSendsPricesToGuests(t *testing.T) {
	r, b := apiSearch(t, "", "")
	if r.code != 200 || r.hdr.Get("Cache-Control") != "no-store" || b.SignedIn || b.Total == 0 {
		t.Fatalf("guest search = %d %q %+v", r.code, r.hdr.Get("Cache-Control"), b)
	}
	for _, c := range b.Cards {
		if c.PriceCents != nil {
			t.Errorf("%s sends a price to a guest", c.Slug)
		}
		if c.Status == "preview" && (c.Title != "Collector preview" || c.Artist != "" || strings.Contains(c.Thumb, "img.example")) {
			t.Errorf("preview leaks details to a guest: %+v", c)
		}
		if c.Slug == "draft-work" {
			t.Error("draft listed")
		}
	}
	if strings.Contains(r.body, "350000") || strings.Contains(r.body, "$") {
		t.Errorf("price in guest JSON: %s", r.body)
	}
}

func TestAPISearchPricesForCollectorsExceptSold(t *testing.T) {
	_, b := apiSearch(t, collectorTok, "")
	seen := 0
	for _, c := range b.Cards {
		switch {
		case c.Status == "sold" && c.PriceCents != nil:
			t.Errorf("sold %s sends a price", c.Slug)
		case c.Slug == "makeshift-kitchen":
			seen++
			if c.PriceCents == nil || *c.PriceCents != 350000 {
				t.Errorf("collector price = %v", c.PriceCents)
			}
		}
	}
	if !b.SignedIn || seen != 1 {
		t.Errorf("signed_in=%v seen=%d", b.SignedIn, seen)
	}
}

func TestAPISearchRejectsJunk(t *testing.T) {
	if r, _ := apiSearch(t, "", "artist=%3Cscript%3E"); r.code != http.StatusBadRequest {
		t.Errorf("junk filter = %d", r.code)
	}
}

func islandServer(t *testing.T) http.Handler {
	t.Helper()
	s := build(Deps{Config: Config{Env: seo.EnvProd, BaseURL: "https://rgrfinearts20.fly.dev"}, Catalog: loadFake(t)})
	s.assets.add("islands.js", []byte(strings.Repeat("console.log(1);", 200)))
	return s.middleware(s.routes())
}

func TestIslandScriptOnlyOnListingPagesAndOnlyWhenBuilt(t *testing.T) {
	h := islandServer(t)
	for _, p := range []string{"/artworks", "/search?q=x"} {
		body := do(t, h, "GET", p, "", nil).body
		for _, want := range []string{`<script type="module" src="/static/islands.`, `data-island="search"`, `id="search-state"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %q", p, want)
			}
		}
	}
	for _, p := range []string{"/", "/artworks/close-quarters", "/artists/bacon-peggy", "/prints"} {
		if strings.Contains(do(t, h, "GET", p, "", nil).body, "islands.") {
			t.Errorf("%s loads the island bundle", p)
		}
	}
}

func TestScriptsAreServedGzipped(t *testing.T) {
	s := build(Deps{Config: Config{Env: seo.EnvProd}, Catalog: loadFake(t)})
	src := strings.Repeat("console.log(1);", 200)
	s.assets.add("islands.js", []byte(src))
	r := httptest.NewRequest("GET", s.assets.URL("islands.js"), nil)
	r.Header.Set("Accept-Encoding", "gzip, br")
	w := httptest.NewRecorder()
	s.assets.serve(w, r)
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("headers %v", w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); string(got) != src {
		t.Error("gzip body does not round-trip")
	}
}

func TestArtworkPageControlsWorkWithoutJavaScript(t *testing.T) {
	h := contactServer(t, &fakeInquiries{}, &fakeAccounts{})
	guest := req(h, "GET", "/artworks/close-quarters", nil, nil, nil).Body.String()
	for _, want := range []string{`popovertarget="viewer"`, `popovertarget="inquire"`, `action="/contact"`, `href="/signin?next=%2Fartworks%2Fclose-quarters"`} {
		if !strings.Contains(guest, want) {
			t.Errorf("guest page missing %q", want)
		}
	}
	sold := req(h, "GET", "/artworks/outskirts-of-town-from-wellfleet-series", nil, nil, nil).Body.String()
	if strings.Contains(sold, `popovertarget="inquire"`) {
		t.Error("sold work offers an inquiry")
	}
	signed := do(t, h, "GET", "/artworks/close-quarters", collectorTok, nil).body
	for _, want := range []string{`action="/artworks/close-quarters/favorite"`, `aria-pressed="false"`, `value="ada@example.com"`, `value="csrf-c"`} {
		if !strings.Contains(signed, want) {
			t.Errorf("collector page missing %q", want)
		}
	}
}

func TestSaveFormRedirectsBackAndShowsSaved(t *testing.T) {
	acc := &fakeAccounts{favs: []string{"close-quarters"}}
	h := contactServer(t, &fakeInquiries{}, acc)
	if body := do(t, h, "GET", "/artworks/close-quarters", collectorTok, nil).body; !strings.Contains(body, `aria-pressed="true"`) {
		t.Error("saved work not marked")
	}
	session := []*http.Cookie{{Name: "__Host-rgr_s", Value: collectorTok}}
	w := req(h, "POST", "/artworks/close-quarters/favorite", session, sameOrigin, url.Values{"csrf": {"csrf-c"}, "action": {"add"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/artworks/close-quarters" {
		t.Errorf("save = %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := req(h, "POST", "/artworks/close-quarters/favorite", session, sameOrigin, url.Values{"action": {"add"}}); w.Code != http.StatusForbidden {
		t.Errorf("missing csrf = %d", w.Code)
	}
	if w := req(h, "POST", "/artworks/close-quarters/favorite", nil, sameOrigin, url.Values{"action": {"add"}}); !strings.HasPrefix(w.Header().Get("Location"), "/signin?") {
		t.Errorf("guest save = %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestNoInlineStylesUnderStrictCSP(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	for _, p := range []string{"/", "/artworks", "/search?q=x", "/artworks/close-quarters"} {
		if strings.Contains(do(t, h, "GET", p, "", nil).body, `style="`) {
			t.Errorf("%s has an inline style, which the CSP blocks", p)
		}
	}
}
