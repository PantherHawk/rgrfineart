package catalog

import (
	"net/url"
	"reflect"
	"testing"
	"time"
)

func ip(i int) *int             { return &i }
func cp(c int64) *int64         { return &c }
func tp(t time.Time) *time.Time { return &t }

var (
	now       = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	guest     = Viewer{Role: RoleGuest}
	collector = Viewer{Role: RoleCollector, UserID: 7}
	admin     = Viewer{Role: RoleAdmin, UserID: 1}
)

func TestVisibleMatrix(t *testing.T) {
	cases := []struct {
		status            Status
		guest, coll, admn bool
	}{
		{StatusDraft, false, false, true},
		{StatusPreview, false, true, true},
		{StatusAvailable, true, true, true},
		{StatusOnHold, true, true, true},
		{StatusSold, true, true, true},
	}
	for _, c := range cases {
		a := Artwork{Status: c.status}
		if got := Visible(a, guest, now); got != c.guest {
			t.Errorf("%s guest: got %v want %v", c.status, got, c.guest)
		}
		if got := Visible(a, collector, now); got != c.coll {
			t.Errorf("%s collector: got %v want %v", c.status, got, c.coll)
		}
		if got := Visible(a, admin, now); got != c.admn {
			t.Errorf("%s admin: got %v want %v", c.status, got, c.admn)
		}
	}
}

func TestVisibleScheduledPublish(t *testing.T) {
	a := Artwork{Status: StatusAvailable, PublishedAt: tp(now.Add(time.Hour))}
	if Visible(a, guest, now) || Visible(a, collector, now) {
		t.Fatal("future-dated work must be hidden from non-admins")
	}
	if !Visible(a, admin, now) {
		t.Fatal("admins see scheduled works")
	}
	a.PublishedAt = tp(now.Add(-time.Hour))
	if !Visible(a, guest, now) {
		t.Fatal("past publish date is public")
	}
}

func TestListedShowsPreviewTeasersToGuests(t *testing.T) {
	if !Listed(Artwork{Status: StatusPreview}, guest, now) {
		t.Error("guests should see preview teasers in listings")
	}
	if Listed(Artwork{Status: StatusDraft}, guest, now) || Listed(Artwork{Status: StatusDraft}, collector, now) {
		t.Error("drafts never listed for non-admins")
	}
	if !Listed(Artwork{Status: StatusAvailable}, guest, now) {
		t.Error("available works are listed")
	}
}

func TestPriceLabel(t *testing.T) {
	cases := []struct {
		name string
		a    Artwork
		v    Viewer
		want string
	}{
		{"guest gated", Artwork{Status: StatusAvailable, PriceCents: cp(350000)}, guest, "Sign in for price"},
		{"collector sees", Artwork{Status: StatusAvailable, PriceCents: cp(350000)}, collector, "$3,500"},
		{"admin sees", Artwork{Status: StatusOnHold, PriceCents: cp(445000)}, admin, "$4,450"},
		{"on request", Artwork{Status: StatusAvailable}, collector, "Price on request"},
		{"guest on request still gated", Artwork{Status: StatusAvailable}, guest, "Sign in for price"},
		{"sold hides price", Artwork{Status: StatusSold, PriceCents: cp(80000)}, collector, "Sold"},
		{"sold guest", Artwork{Status: StatusSold, PriceCents: cp(80000)}, guest, "Sold"},
	}
	for _, c := range cases {
		if got := PriceLabel(c.a, c.v); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestFormatUSD(t *testing.T) {
	cases := map[int64]string{0: "$0", 80000: "$800", 100000: "$1,000", 350000: "$3,500", 12345678: "$123,456.78", 100000000: "$1,000,000"}
	for in, want := range cases {
		if got := FormatUSD(in); got != want {
			t.Errorf("FormatUSD(%d) = %q want %q", in, got, want)
		}
	}
}

func TestLifeDatesAndCaption(t *testing.T) {
	if got := LifeDates(ip(1895), ip(1987)); got != "(1895–1987)" {
		t.Errorf("got %q", got)
	}
	if got := LifeDates(ip(1912), nil); got != "(b. 1912)" {
		t.Errorf("got %q", got)
	}
	if got := LifeDates(nil, ip(1950)); got != "(d. 1950)" {
		t.Errorf("got %q", got)
	}
	if got := LifeDates(nil, nil); got != "" {
		t.Errorf("got %q", got)
	}
	a := Artist{DisplayName: "Peggy Bacon", Nationality: "American", Born: ip(1895), Died: ip(1987)}
	if got := ArtistCaption(a); got != "Peggy Bacon, American (1895–1987)" {
		t.Errorf("caption %q", got)
	}
	if got := ArtistCaption(Artist{DisplayName: "Will Barnet"}); got != "Will Barnet" {
		t.Errorf("bare caption %q", got)
	}
}

func TestDecade(t *testing.T) {
	if got := Decade(ip(1935)); got != "1930s" {
		t.Errorf("got %q", got)
	}
	if got := Decade(ip(1900)); got != "1900s" {
		t.Errorf("got %q", got)
	}
	if got := Decade(nil); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Makeshift Kitchen":                        "makeshift-kitchen",
		"Outskirts of Town, from Wellfleet Series": "outskirts-of-town-from-wellfleet-series",
		"Bacon, Peggy":                             "bacon-peggy",
		"  Café  Society -- Night ":                "cafe-society-night",
		"Allen, James E.":                          "allen-james-e",
		"Rosenthal & Sons #2":                      "rosenthal-sons-2",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q want %q", in, got, want)
		}
	}
}

func TestBandFor(t *testing.T) {
	cases := []struct {
		c    *int64
		want PriceBand
		ok   bool
	}{
		{cp(80000), PriceUnder1000, true},
		{cp(100000), Price1000to2500, true},
		{cp(250000), Price2500to5000, true},
		{cp(445000), Price2500to5000, true},
		{cp(500000), PriceOver5000, true},
		{nil, "", false},
	}
	for _, c := range cases {
		got, ok := BandFor(c.c)
		if got != c.want || ok != c.ok {
			t.Errorf("BandFor(%v) = %q,%v want %q,%v", c.c, got, ok, c.want, c.ok)
		}
	}
}

func TestParseFilterDefaults(t *testing.T) {
	f, err := ParseFilter(url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if f.Sort != SortRecent || f.Page != 1 || f.PerPage != DefaultPerPage {
		t.Errorf("defaults wrong: %+v", f)
	}
	f, err = ParseFilter(url.Values{"q": {"drypoint"}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Sort != SortRelevance {
		t.Errorf("text query defaults to relevance sort, got %q", f.Sort)
	}
}

func TestParseFilterValues(t *testing.T) {
	q, _ := url.ParseQuery("artist=bacon-peggy&artist=barnet-will&subject=labor&category=prints&decade=1930s&price=under-1000&status=available&sort=-price&page=2")
	f, err := ParseFilter(q)
	if err != nil {
		t.Fatal(err)
	}
	want := Filter{
		Artists: []string{"bacon-peggy", "barnet-will"}, Subjects: []string{"labor"},
		Categories: []Category{CategoryPrints}, Decades: []string{"1930s"},
		Prices: []PriceBand{PriceUnder1000}, Statuses: []Status{StatusAvailable},
		Sort: SortPriceDesc, Page: 2, PerPage: DefaultPerPage,
	}
	if !reflect.DeepEqual(f, want) {
		t.Errorf("got %+v\nwant %+v", f, want)
	}
}

func TestParseFilterRejectsJunk(t *testing.T) {
	bad := []string{"category=posters", "decade=193", "price=cheap", "status=draft", "status=preview", "sort=random", "page=0", "page=-1", "page=abc", "artist=Bad%20Slug!"}
	for _, raw := range bad {
		q, _ := url.ParseQuery(raw)
		if _, err := ParseFilter(q); err == nil {
			t.Errorf("expected error for %q", raw)
		}
	}
}

func TestFilterEncodeIsCanonical(t *testing.T) {
	a, _ := ParseFilter(url.Values{"subject": {"wpa", "labor"}, "artist": {"barnet-will"}})
	b, _ := ParseFilter(url.Values{"artist": {"barnet-will"}, "subject": {"labor", "wpa"}})
	if a.Encode() != b.Encode() || a.Encode() == "" {
		t.Errorf("encodings differ or empty: %q vs %q", a.Encode(), b.Encode())
	}
	if got := a.Encode(); got != "artist=barnet-will&subject=labor&subject=wpa" {
		t.Errorf("got %q", got)
	}
	d, _ := ParseFilter(url.Values{})
	if d.Encode() != "" {
		t.Errorf("defaults should encode to empty, got %q", d.Encode())
	}
	// round trip
	p, _ := url.ParseQuery(a.Encode())
	r, _ := ParseFilter(p)
	if !reflect.DeepEqual(a, r) {
		t.Errorf("round trip mismatch")
	}
}
