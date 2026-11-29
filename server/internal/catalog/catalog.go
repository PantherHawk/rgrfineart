// Package catalog holds the domain model and the pure business rules for the
// RGR Fine Arts catalogue: visibility, price labels, captions and filters.
//
// M1 (tests-first): every function below is a stub. See docs/DESIGN.md §4.
package catalog

import (
	"errors"
	"net/url"
	"time"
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

// Visible reports whether v may see artwork a at time now (DESIGN §4 matrix).
// Drafts are admin-only; previews need sign-in; a non-nil PublishedAt in the
// future hides the work from everyone but admins.
func Visible(a Artwork, v Viewer, now time.Time) bool { return false }

// Listed reports whether a appears in public listings for v. Guests see
// previews listed as teasers (so they are prompted to sign in); drafts never.
func Listed(a Artwork, v Viewer, now time.Time) bool { return false }

// PriceLabel is the price/CTA text for an artwork (DESIGN §4 price rule).
func PriceLabel(a Artwork, v Viewer) string { return "" }

// FormatUSD renders cents as "$3,500" (whole dollars) or "$3,500.50".
func FormatUSD(cents int64) string { return "" }

// LifeDates renders "(1895–1987)", "(b. 1912)", "(d. 1950)" or "".
func LifeDates(born, died *int) string { return "" }

// ArtistCaption renders "Peggy Bacon, American (1895–1987)".
func ArtistCaption(a Artist) string { return "" }

// Decade returns the decade facet label for a year, e.g. 1935 → "1930s"; nil → "".
func Decade(year *int) string { return "" }

// Slugify lowercases, transliterates common accents, and joins words with "-".
func Slugify(s string) string { return "" }

// PriceBand is a facet bucket.
type PriceBand string

const (
	PriceUnder1000  PriceBand = "under-1000"
	Price1000to2500 PriceBand = "1000-2500"
	Price2500to5000 PriceBand = "2500-5000"
	PriceOver5000   PriceBand = "over-5000"
)

// BandFor returns the bucket for a price; ok=false for price on request.
func BandFor(cents *int64) (PriceBand, bool) { return "", false }

type Sort string

const (
	SortRecent    Sort = "recent"
	SortArtist    Sort = "artist"
	SortYearAsc   Sort = "year"
	SortPriceAsc  Sort = "price"
	SortPriceDesc Sort = "-price"
	SortRelevance Sort = "relevance"
)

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

// ParseFilter validates query params. Unknown values are an error (so we can
// 400 junk URLs and keep crawl space tidy); empty → defaults.
func ParseFilter(q url.Values) (Filter, error) { return Filter{}, ErrNotImplemented }

// Encode returns a canonical query string (sorted keys, sorted values,
// defaults omitted) so equivalent filters share one URL.
func (f Filter) Encode() string { return "" }
