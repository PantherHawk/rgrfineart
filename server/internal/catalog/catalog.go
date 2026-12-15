// Package catalog holds the domain model and the pure business rules for the
// RGR Fine Arts catalogue: visibility, price labels, captions and filters.
//
// See docs/DESIGN.md §4.
package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ErrNotImplemented is returned by stubs until their milestone lands.
var ErrNotImplemented = errors.New("not implemented")

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPreview   Status = "preview"
	StatusAvailable Status = "available"
	StatusOnHold    Status = "on_hold"
	StatusSold      Status = "sold"
)

type Category string

const (
	CategoryPrints       Category = "prints"
	CategoryPaintings    Category = "paintings"
	CategoryWorksOnPaper Category = "works-on-paper"
	CategorySculpture    Category = "sculpture"
	CategoryArtBooks     Category = "art-books"
)

// Categories in navigation order.
var Categories = []Category{CategoryPrints, CategoryPaintings, CategoryWorksOnPaper, CategorySculpture, CategoryArtBooks}

type Role string

const (
	RoleGuest     Role = "guest"
	RoleCollector Role = "collector"
	RoleAdmin     Role = "admin"
)

// Viewer is whoever is looking at the catalogue.
type Viewer struct {
	Role   Role
	UserID int64
}

func (v Viewer) SignedIn() bool { return v.Role == RoleCollector || v.Role == RoleAdmin }

type Artist struct {
	ID          int64
	Slug        string
	SortName    string // "Bacon, Peggy"
	DisplayName string // "Peggy Bacon"
	Nationality string
	Born, Died  *int
	BioMD       string
	LegacyPath  string
}

type Image struct {
	Key           string
	Width, Height int
	Alt           string
	LQIP          string
}

type Artwork struct {
	ID          int64
	Slug        string
	ArtistID    int64
	ArtistSlug  string
	Title       string
	Category    Category
	Medium      string
	DateText    string
	Year        *int
	Dimensions  string
	Edition     string
	Signed      string
	Condition   string
	Provenance  string
	Refs        string
	NotesMD     string
	Framed      bool
	PriceCents  *int64 // nil = price on request
	Status      Status
	PublishedAt *time.Time
	Subjects    []string
	Images      []Image
	LegacyPath  string
}

// scheduledForFuture reports whether the work has a publish date still ahead.
func scheduledForFuture(a Artwork, now time.Time) bool {
	return a.PublishedAt != nil && a.PublishedAt.After(now)
}

// Visible reports whether v may see artwork a at time now (DESIGN §4 matrix).
// Drafts are admin-only; previews need sign-in; a non-nil PublishedAt in the
// future hides the work from everyone but admins.
func Visible(a Artwork, v Viewer, now time.Time) bool {
	if v.Role == RoleAdmin {
		return true
	}
	if scheduledForFuture(a, now) {
		return false
	}
	switch a.Status {
	case StatusDraft:
		return false
	case StatusPreview:
		return v.SignedIn()
	default:
		return true
	}
}

// Listed reports whether a appears in public listings for v. Guests see
// previews listed as teasers (so they are prompted to sign in); drafts never.
func Listed(a Artwork, v Viewer, now time.Time) bool {
	if v.Role == RoleAdmin {
		return true
	}
	if scheduledForFuture(a, now) {
		return false
	}
	return a.Status != StatusDraft
}

// PriceLabel is the price/CTA text for an artwork (DESIGN §4 price rule).
// Guests never get a number, and sold works never show one to anybody.
func PriceLabel(a Artwork, v Viewer) string {
	switch {
	case a.Status == StatusSold:
		return "Sold"
	case !v.SignedIn():
		return "Sign in for price"
	case a.PriceCents == nil:
		return "Price on request"
	default:
		return FormatUSD(*a.PriceCents)
	}
}

// FormatUSD renders cents as "$3,500" (whole dollars) or "$3,500.50".
func FormatUSD(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	dollars, rem := cents/100, cents%100
	digits := strconv.FormatInt(dollars, 10)
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := sign + "$" + b.String()
	if rem != 0 {
		out += fmt.Sprintf(".%02d", rem)
	}
	return out
}

// LifeDates renders "(1895–1987)", "(b. 1912)", "(d. 1950)" or "".
func LifeDates(born, died *int) string {
	switch {
	case born != nil && died != nil:
		return fmt.Sprintf("(%d–%d)", *born, *died)
	case born != nil:
		return fmt.Sprintf("(b. %d)", *born)
	case died != nil:
		return fmt.Sprintf("(d. %d)", *died)
	default:
		return ""
	}
}

// ArtistCaption renders "Peggy Bacon, American (1895–1987)".
func ArtistCaption(a Artist) string {
	out := a.DisplayName
	if a.Nationality != "" {
		out += ", " + a.Nationality
	}
	if d := LifeDates(a.Born, a.Died); d != "" {
		out += " " + d
	}
	return out
}

// Decade returns the decade facet label for a year, e.g. 1935 → "1930s"; nil → "".
func Decade(year *int) string {
	if year == nil {
		return ""
	}
	return fmt.Sprintf("%ds", *year/10*10)
}

// translit maps the accented Latin letters we expect in artist and title text
// to plain ASCII, so slugs stay readable without pulling in x/text.
var translit = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ā", "a",
	"ç", "c", "ć", "c", "č", "c",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ě", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ī", "i",
	"ñ", "n", "ń", "n", "ň", "n",
	"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ō", "o",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ū", "u", "ů", "u",
	"ý", "y", "ÿ", "y",
	"š", "s", "ś", "s", "ž", "z", "ź", "z", "ż", "z", "ł", "l", "ř", "r", "ď", "d", "ť", "t",
	"ß", "ss", "æ", "ae", "œ", "oe",
)

// Slugify lowercases, transliterates common accents, and joins words with "-".
func Slugify(s string) string {
	s = translit.Replace(strings.ToLower(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		if r < unicode.MaxASCII && (unicode.IsLower(r) || unicode.IsDigit(r)) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	return b.String()
}

// PriceBand is a facet bucket.
type PriceBand string

const (
	PriceUnder1000  PriceBand = "under-1000"
	Price1000to2500 PriceBand = "1000-2500"
	Price2500to5000 PriceBand = "2500-5000"
	PriceOver5000   PriceBand = "over-5000"
)

var priceBands = []PriceBand{PriceUnder1000, Price1000to2500, Price2500to5000, PriceOver5000}

// BandFor returns the bucket for a price; ok=false for price on request.
func BandFor(cents *int64) (PriceBand, bool) {
	if cents == nil {
		return "", false
	}
	switch c := *cents; {
	case c < 100_000:
		return PriceUnder1000, true
	case c < 250_000:
		return Price1000to2500, true
	case c < 500_000:
		return Price2500to5000, true
	default:
		return PriceOver5000, true
	}
}

type Sort string

const (
	SortRecent    Sort = "recent"
	SortArtist    Sort = "artist"
	SortYearAsc   Sort = "year"
	SortPriceAsc  Sort = "price"
	SortPriceDesc Sort = "-price"
	SortRelevance Sort = "relevance"
)

var sorts = []Sort{SortRecent, SortArtist, SortYearAsc, SortPriceAsc, SortPriceDesc, SortRelevance}

// Filter is the parsed state of a listing/search URL.
type Filter struct {
	Query      string
	Artists    []string // slugs
	Subjects   []string // slugs
	Categories []Category
	Decades    []string // "1930s"
	Prices     []PriceBand
	Statuses   []Status // only available|on_hold|sold accepted from URLs
	Sort       Sort
	Page       int // 1-based
	PerPage    int
}

// DefaultPerPage is the listing page size.
const DefaultPerPage = 48

const (
	maxQueryLen = 200
	maxPage     = 10_000
)

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	decadeRe = regexp.MustCompile(`^[0-9]{3}0s$`)
)

// urlStatuses are the only statuses a URL may ask for.
var urlStatuses = []Status{StatusAvailable, StatusOnHold, StatusSold}

// values returns the non-empty values for key, sorted and de-duplicated, so
// equivalent URLs parse to the same Filter.
func values(q url.Values, key string) []string {
	var out []string
	for _, v := range q[key] {
		if v != "" {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func checkAll[T ~string](key string, in []string, ok func(string) bool) ([]T, error) {
	var out []T
	for _, v := range in {
		if !ok(v) {
			return nil, fmt.Errorf("invalid %s %q", key, v)
		}
		out = append(out, T(v))
	}
	return out, nil
}

// ParseFilter validates query params. Unknown values are an error (so we can
// 400 junk URLs and keep crawl space tidy); empty → defaults.
func ParseFilter(q url.Values) (Filter, error) {
	f := Filter{Page: 1, PerPage: DefaultPerPage}

	f.Query = strings.TrimSpace(q.Get("q"))
	if len(f.Query) > maxQueryLen {
		return Filter{}, fmt.Errorf("q longer than %d bytes", maxQueryLen)
	}

	isSlug := func(s string) bool { return slugRe.MatchString(s) }
	var err error
	if f.Artists, err = checkAll[string]("artist", values(q, "artist"), isSlug); err != nil {
		return Filter{}, err
	}
	if f.Subjects, err = checkAll[string]("subject", values(q, "subject"), isSlug); err != nil {
		return Filter{}, err
	}
	if f.Decades, err = checkAll[string]("decade", values(q, "decade"), decadeRe.MatchString); err != nil {
		return Filter{}, err
	}
	if f.Categories, err = checkAll[Category]("category", values(q, "category"),
		func(s string) bool { return slices.Contains(Categories, Category(s)) }); err != nil {
		return Filter{}, err
	}
	if f.Prices, err = checkAll[PriceBand]("price", values(q, "price"),
		func(s string) bool { return slices.Contains(priceBands, PriceBand(s)) }); err != nil {
		return Filter{}, err
	}
	if f.Statuses, err = checkAll[Status]("status", values(q, "status"),
		func(s string) bool { return slices.Contains(urlStatuses, Status(s)) }); err != nil {
		return Filter{}, err
	}

	f.Sort = f.defaultSort()
	if s := q.Get("sort"); s != "" {
		if !slices.Contains(sorts, Sort(s)) {
			return Filter{}, fmt.Errorf("invalid sort %q", s)
		}
		f.Sort = Sort(s)
	}

	if p := q.Get("page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > maxPage {
			return Filter{}, fmt.Errorf("invalid page %q", p)
		}
		f.Page = n
	}
	return f, nil
}

// defaultSort is relevance for text searches, otherwise newest first.
func (f Filter) defaultSort() Sort {
	if f.Query != "" {
		return SortRelevance
	}
	return SortRecent
}

// Encode returns a canonical query string (sorted keys, sorted values,
// defaults omitted) so equivalent filters share one URL.
func (f Filter) Encode() string {
	q := url.Values{}
	if f.Query != "" {
		q.Set("q", f.Query)
	}
	for _, v := range f.Artists {
		q.Add("artist", v)
	}
	for _, v := range f.Subjects {
		q.Add("subject", v)
	}
	for _, v := range f.Categories {
		q.Add("category", string(v))
	}
	for _, v := range f.Decades {
		q.Add("decade", v)
	}
	for _, v := range f.Prices {
		q.Add("price", string(v))
	}
	for _, v := range f.Statuses {
		q.Add("status", string(v))
	}
	if f.Sort != "" && f.Sort != f.defaultSort() {
		q.Set("sort", string(f.Sort))
	}
	if f.Page > 1 {
		q.Set("page", strconv.Itoa(f.Page))
	}
	return q.Encode() // url.Values.Encode sorts by key
}
