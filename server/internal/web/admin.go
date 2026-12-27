package web

// The admin JSON API (DESIGN §3, §7). Every route here is behind adminGate and
// the CSRF check.

import (
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/media"
)

// ErrInvalid wraps a message the administrator should see.
type ErrInvalid string

func (e ErrInvalid) Error() string { return string(e) }

// AdminArtist is an artist as the admin edits it.
type AdminArtist struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	SortName    string `json:"sort_name"`
	DisplayName string `json:"display_name"`
	Nationality string `json:"nationality"`
	Born        *int   `json:"born"`
	Died        *int   `json:"died"`
	Bio         string `json:"bio"`
}

// AdminImage is one uploaded image. URL is for display only.
type AdminImage struct {
	Key    string `json:"key"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Alt    string `json:"alt"`
	LQIP   string `json:"lqip"`
	URL    string `json:"url"`
}

// AdminArtwork is a work as the admin edits it. Price travels as dollars in
// text ("2750", "2750.50", "" for price on request) and is stored as cents.
type AdminArtwork struct {
	ID         int64        `json:"id"`
	Slug       string       `json:"slug"`
	Title      string       `json:"title"`
	ArtistID   int64        `json:"artist_id"`
	Artist     string       `json:"artist"` // sort name, read only
	Category   string       `json:"category"`
	Medium     string       `json:"medium"`
	DateText   string       `json:"date_text"`
	Dimensions string       `json:"dimensions"`
	Edition    string       `json:"edition"`
	Signed     string       `json:"signed"`
	Condition  string       `json:"condition"`
	Provenance string       `json:"provenance"`
	Refs       string       `json:"refs"`
	Notes      string       `json:"notes"`
	Framed     bool         `json:"framed"`
	Price      string       `json:"price"`
	PriceCents *int64       `json:"-"`
	Status     string       `json:"status"`
	Subjects   []string     `json:"subjects"`
	Images     []AdminImage `json:"images"`
}

// AdminInquiry is one row of the inbox.
type AdminInquiry struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Message   string    `json:"message"`
	Artwork   string    `json:"artwork"`
	CreatedAt time.Time `json:"created_at"`
	Handled   bool      `json:"handled"`
}

// AdminUser is a signed-in visitor.
type AdminUser struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	Joined    string `json:"joined"`
	LastSeen  string `json:"last_seen"`
	Favorites int    `json:"favorites"`
	Viewed    int    `json:"viewed"`
	Inquiries int    `json:"inquiries"`
}

// Stat is one line of the analytics report.
type Stat struct {
	Label    string `json:"label"`
	Views    int    `json:"views"`
	Visitors int    `json:"visitors"`
}

// Report is the analytics dashboard: the last 30 days.
type Report struct {
	Days      []Stat `json:"days"`
	Pages     []Stat `json:"pages"`
	Works     []Stat `json:"works"`
	Artists   []Stat `json:"artists"`
	Referrers []Stat `json:"referrers"`
	Misses    []Stat `json:"misses"`
	Countries []Stat `json:"countries"`
	Devices   []Stat `json:"devices"`
	BotViews  int    `json:"bot_views"`
}

// AdminSummary is the dashboard.
type AdminSummary struct {
	Artworks      int `json:"artworks"`
	Drafts        int `json:"drafts"`
	OpenInquiries int `json:"open_inquiries"`
	People        int `json:"people"`
}

// Admin is the write side used by the admin API (implemented by store.Store).
type Admin interface {
	AdminSummary(ctx context.Context) (AdminSummary, error)
	AdminArtists(ctx context.Context) ([]AdminArtist, error)
	SaveArtist(ctx context.Context, a *AdminArtist) error
	AdminSubjects(ctx context.Context) ([]string, error)
	AdminArtworks(ctx context.Context) ([]AdminArtwork, error)
	AdminArtwork(ctx context.Context, id int64) (AdminArtwork, error)
	SaveArtwork(ctx context.Context, a *AdminArtwork) error
	AdminInquiries(ctx context.Context) ([]AdminInquiry, error)
	HandleInquiry(ctx context.Context, id int64) error
	DeleteInquiry(ctx context.Context, id int64) error
	AdminUsers(ctx context.Context) ([]AdminUser, error)
	AdminAnalytics(ctx context.Context, now time.Time) (Report, error)
}

var (
	priceText = regexp.MustCompile(`^(\d{1,9})(?:\.(\d{2}))?$`)
	imageKey  = regexp.MustCompile(`^[0-9a-f]{20}$`)
)

func parsePrice(s string) (*int64, error) {
	s = strings.NewReplacer(",", "", "$", "", " ", "").Replace(s)
	if s == "" {
		return nil, nil
	}
	m := priceText.FindStringSubmatch(s)
	if m == nil {
		return nil, ErrInvalid("price must be a dollar amount, such as 2750 or 2750.50")
	}
	cents, err := strconv.ParseInt(m[1]+(m[2] + "00")[:2], 10, 64)
	if err != nil {
		return nil, ErrInvalid("price is out of range")
	}
	return &cents, nil
}

func trim(fields ...*string) {
	for _, f := range fields {
		*f = strings.TrimSpace(*f)
	}
}

func checkArtist(a *AdminArtist) error {
	trim(&a.SortName, &a.DisplayName, &a.Nationality, &a.Bio)
	if a.SortName == "" || a.DisplayName == "" {
		return ErrInvalid("sort name and display name are required")
	}
	if catalog.Slugify(a.DisplayName) == "" {
		return ErrInvalid("display name needs at least one letter or number")
	}
	return nil
}

func checkArtwork(a *AdminArtwork) error {
	trim(&a.Title, &a.Medium, &a.DateText, &a.Dimensions, &a.Edition, &a.Signed, &a.Condition, &a.Provenance, &a.Refs, &a.Notes)
	if catalog.Slugify(a.Title) == "" {
		return ErrInvalid("title is required")
	}
	switch catalog.Status(a.Status) {
	case catalog.StatusDraft, catalog.StatusPreview, catalog.StatusAvailable, catalog.StatusOnHold, catalog.StatusSold:
	default:
		return ErrInvalid("unknown status")
	}
	known := false
	for _, c := range catalog.Categories {
		known = known || string(c) == a.Category
	}
	if !known {
		return ErrInvalid("choose a category")
	}
	for _, im := range a.Images {
		if !imageKey.MatchString(im.Key) || im.Width < 1 || im.Height < 1 ||
			(im.LQIP != "" && !strings.HasPrefix(im.LQIP, "data:image/jpeg;base64,")) {
			return ErrInvalid("that image was not uploaded here")
		}
	}
	var err error
	a.PriceCents, err = parsePrice(a.Price)
	return err
}

func (s *server) adminRoutes(mux *http.ServeMux) {
	// Anything unmatched under /api/admin/ is a JSON 404.
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		mux.HandleFunc(m+" /api/admin/", func(w http.ResponseWriter, _ *http.Request) {
			s.jsonError(w, http.StatusNotFound, "not found")
		})
	}
	if s.Admin == nil {
		return
	}
	a := s.Admin
	handle := func(pattern string, status int, fn func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			out, err := fn(r)
			s.adminReply(w, r, status, out, err)
		})
	}
	handle("GET /api/admin/dashboard", 200, func(r *http.Request) (any, error) { return a.AdminSummary(r.Context()) })

	handle("GET /api/admin/analytics", 200, func(r *http.Request) (any, error) { return a.AdminAnalytics(r.Context(), nowFunc()) })

	handle("GET /api/admin/artists", 200, func(r *http.Request) (any, error) { return items(a.AdminArtists(r.Context())) })
	saveArtist := func(r *http.Request) (any, error) {
		var in AdminArtist
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		in.ID = id
		if err := checkArtist(&in); err != nil {
			return nil, err
		}
		return in, a.SaveArtist(r.Context(), &in)
	}
	handle("POST /api/admin/artists", 201, saveArtist)
	handle("PUT /api/admin/artists/{id}", 200, saveArtist)
	handle("GET /api/admin/subjects", 200, func(r *http.Request) (any, error) { return items(a.AdminSubjects(r.Context())) })

	handle("GET /api/admin/artworks", 200, func(r *http.Request) (any, error) { return items(a.AdminArtworks(r.Context())) })
	handle("GET /api/admin/artworks/{id}", 200, func(r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		work, err := a.AdminArtwork(r.Context(), id)
		s.fillImageURLs(&work)
		return work, err
	})
	saveArtwork := func(r *http.Request) (any, error) {
		var in AdminArtwork
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		in.ID = id
		if err := checkArtwork(&in); err != nil {
			return nil, err
		}
		if err := a.SaveArtwork(r.Context(), &in); err != nil {
			return nil, err
		}
		work, err := a.AdminArtwork(r.Context(), in.ID)
		s.fillImageURLs(&work)
		return work, err
	}
	handle("POST /api/admin/artworks", 201, saveArtwork)
	handle("PUT /api/admin/artworks/{id}", 200, saveArtwork)

	handle("GET /api/admin/inquiries", 200, func(r *http.Request) (any, error) { return items(a.AdminInquiries(r.Context())) })
	onInquiry := func(fn func(context.Context, int64) error) func(*http.Request) (any, error) {
		return func(r *http.Request) (any, error) {
			id, err := pathID(r)
			if err != nil {
				return nil, err
			}
			return nil, fn(r.Context(), id)
		}
	}
	handle("POST /api/admin/inquiries/{id}/handled", 204, onInquiry(a.HandleInquiry))
	handle("DELETE /api/admin/inquiries/{id}", 204, onInquiry(a.DeleteInquiry))
	handle("GET /api/admin/users", 200, func(r *http.Request) (any, error) { return items(a.AdminUsers(r.Context())) })

	mux.HandleFunc("POST /api/admin/images", s.adminUpload)
}

// items wraps a list so the answer is always {"items": [...]}.
func items[T any](xs []T, err error) (any, error) {
	if xs == nil {
		xs = []T{}
	}
	return map[string]any{"items": xs}, err
}

// pathID is the {id} of the route, or 0 on routes that create.
func pathID(r *http.Request) (int64, error) {
	v := r.PathValue("id")
	if v == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id < 1 {
		return 0, ErrNotFound
	}
	return id, nil
}

func readJSON(r *http.Request, into any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return ErrInvalid("expected JSON")
	}
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		return ErrInvalid("could not read the form")
	}
	return nil
}

func (s *server) adminReply(w http.ResponseWriter, r *http.Request, status int, out any, err error) {
	var invalid ErrInvalid
	switch {
	case errors.As(err, &invalid):
		s.jsonError(w, http.StatusBadRequest, invalid.Error())
	case errors.Is(err, ErrNotFound):
		s.jsonError(w, http.StatusNotFound, "not found")
	case err != nil:
		s.log.Error("admin", "path", r.URL.Path, "err", err)
		s.jsonError(w, http.StatusInternalServerError, "something went wrong; nothing was saved")
	default:
		noStore(w)
		if status == http.StatusNoContent {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (s *server) fillImageURLs(a *AdminArtwork) {
	for i, im := range a.Images {
		widths := publicWidths(im.Width)
		a.Images[i].URL = s.variantURL(im.Key, widths[0], "jpg")
	}
}

// adminUpload validates one image, makes its variants and stores them.
func (s *server) adminUpload(w http.ResponseWriter, r *http.Request) {
	if s.Media == nil {
		s.jsonError(w, http.StatusNotImplemented, "image storage is not configured")
		return
	}
	// A 40 MB original takes longer than the server's ordinary deadlines.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(6 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxUploadBytes+1<<20)

	// Keep little of the upload in memory: the rest spills to a temporary file.
	err := r.ParseMultipartForm(1 << 20) //nolint:gosec // G120: the body is capped by MaxBytesReader above
	var file multipart.File
	if err == nil {
		file, _, err = r.FormFile("file")
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.jsonError(w, http.StatusRequestEntityTooLarge, "image is larger than 40 MB")
			return
		}
		s.jsonError(w, http.StatusBadRequest, "no file received")
		return
	}
	defer func() {
		_ = file.Close()
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	res, err := media.Process(file)
	switch {
	case errors.Is(err, media.ErrUnsupported):
		s.jsonError(w, http.StatusUnsupportedMediaType, "unsupported image type: use JPEG, PNG, TIFF or WebP")
		return
	case errors.Is(err, media.ErrTooLarge):
		s.jsonError(w, http.StatusRequestEntityTooLarge, "image is too large: 40 MB at most, 50 megapixels for an ordinary JPEG and 16 for other files")
		return
	case err != nil:
		s.adminReply(w, r, 0, nil, err)
		return
	}
	for _, v := range res.Variants {
		key := res.Key + "/" + strconv.Itoa(v.Width) + ".jpg"
		if err := s.Media.Put(r.Context(), key, v.Data, v.Width >= media.GatedWidth); err != nil {
			s.adminReply(w, r, 0, nil, err)
			return
		}
	}
	img := AdminImage{Key: res.Key, Width: res.Width, Height: res.Height, LQIP: res.LQIP}
	img.URL = s.variantURL(img.Key, publicWidths(img.Width)[0], "jpg")
	s.adminReply(w, r, http.StatusCreated, img, nil)
}
