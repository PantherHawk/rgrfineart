package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/media"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
	"github.com/pantherhawk/rgrfineart/server/internal/store"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

const base = "https://gallery.test"

type client struct {
	t           *testing.T
	h           http.Handler
	token, csrf string
}

func (c client) do(method, path, ctype string, body io.Reader) *httptest.ResponseRecorder {
	c.t.Helper()
	r := httptest.NewRequest(method, base+path, body)
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	if method != http.MethodGet {
		r.Header.Set("Origin", base)
		r.Header.Set("X-CSRF-Token", c.csrf)
	}
	if c.token != "" {
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: c.token})
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	return w
}

// call sends JSON, checks the status and decodes the answer into out.
func (c client) call(method, path string, in any, status int, out any) string {
	c.t.Helper()
	var body io.Reader
	ct := ""
	if in != nil {
		b, _ := json.Marshal(in)
		body, ct = bytes.NewReader(b), "application/json"
	}
	w := c.do(method, path, ct, body)
	if w.Code != status {
		c.t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			c.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return w.Body.String()
}

func (c client) upload(name string, data []byte) *httptest.ResponseRecorder {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	f, _ := mw.CreateFormFile("file", name)
	_, _ = f.Write(data)
	_ = mw.Close()
	return c.do(http.MethodPost, "/api/admin/images", mw.FormDataContentType(), &buf)
}

func newAdmin(t *testing.T) (admin, guest client, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "rgr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.UpsertUser(ctx, "google", "1", "owner@gallery.test", true, "Owner", catalog.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := st.CreateSession(ctx, id, catalog.RoleAdmin, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.Lookup(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}
	local := media.NewLocal(t.TempDir())
	h := web.New(web.Deps{
		Config:  web.Config{Env: seo.EnvProd, BaseURL: base, ImgBase: base + "/img"},
		Catalog: st, Sessions: st, Favorites: st, Accounts: st,
		Admin: st, Analytics: st, Media: local, ImageFiles: local.Handler(),
	})
	return client{t, h, tok, sess.CSRF}, client{t: t, h: h}, st
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAdminPublishesAWorkThatGuestsCanSee(t *testing.T) {
	admin, guest, _ := newAdmin(t)

	var artist web.AdminArtist
	admin.call("POST", "/api/admin/artists", map[string]any{"sort_name": "Marsh, Reginald", "display_name": "Reginald Marsh",
		"nationality": "American", "born": 1898, "died": 1954}, 201, &artist)

	up := admin.upload("print.jpg", jpegBytes(t, 1500, 1000))
	if up.Code != 201 {
		t.Fatalf("upload: %d %s", up.Code, up.Body)
	}
	var img web.AdminImage
	if err := json.Unmarshal(up.Body.Bytes(), &img); err != nil {
		t.Fatal(err)
	}

	work := map[string]any{"title": "Bowery", "artist_id": artist.ID, "category": "prints", "medium": "Etching",
		"date_text": "ca. 1930", "price": "2,750", "status": "draft", "subjects": []string{"New York"}, "images": []web.AdminImage{img}}
	var saved web.AdminArtwork
	admin.call("POST", "/api/admin/artworks", work, 201, &saved)
	if saved.Slug != "bowery" || saved.Price != "2750" || len(saved.Images) != 1 {
		t.Fatalf("saved %+v", saved)
	}
	if w := guest.do("GET", "/artworks/bowery", "", nil); w.Code != 404 {
		t.Errorf("draft visible to guest: %d", w.Code)
	}

	work["status"] = "available"
	admin.call("PUT", "/api/admin/artworks/"+strconv.FormatInt(saved.ID, 10), work, 200, &saved)
	page := guest.do("GET", "/artworks/bowery", "", nil)
	html := page.Body.String()
	if page.Code != 200 || !strings.Contains(html, "Sign in for price") || strings.Contains(html, "2,750") || strings.Contains(html, "2750") {
		t.Errorf("guest page %d or price leaked", page.Code)
	}
	// Every image URL on the page must exist.
	for _, f := range strings.FieldsFunc(html, func(r rune) bool { return r == '"' || r == ' ' || r == ',' }) {
		if strings.HasPrefix(f, base+"/img/") {
			if w := guest.do("GET", strings.TrimPrefix(f, base), "", nil); w.Code != 200 {
				t.Errorf("%s → %d", f, w.Code)
			}
		}
	}
	if !strings.Contains(html, "/img/"+img.Key+"/1280.jpg") || strings.Contains(html, "image/avif") {
		t.Error("expected JPEG variants only")
	}
	if !strings.Contains(guest.do("GET", "/search?q=etching", "", nil).Body.String(), "Bowery") {
		t.Error("new work is not searchable")
	}

	// A second work with the same title gets its own address.
	work["images"] = []web.AdminImage{}
	var second web.AdminArtwork
	admin.call("POST", "/api/admin/artworks", work, 201, &second)
	if second.Slug == "bowery" || !strings.HasPrefix(second.Slug, "bowery-") {
		t.Errorf("slug %q", second.Slug)
	}
	// Renaming an artist re-indexes their works.
	admin.call("PUT", "/api/admin/artists/"+strconv.FormatInt(artist.ID, 10),
		map[string]any{"sort_name": "Zorn, Anders", "display_name": "Anders Zorn"}, 200, nil)
	if !strings.Contains(guest.do("GET", "/search?q=zorn", "", nil).Body.String(), "Bowery") {
		t.Error("renamed artist is not searchable")
	}
}

func TestAdminRejectsBadInput(t *testing.T) {
	admin, _, _ := newAdmin(t)
	w := admin.upload("evil.svg", []byte(`<svg onload="alert(1)"/>`))
	if w.Code != 415 || !strings.Contains(w.Body.String(), "unsupported image") {
		t.Errorf("svg: %d %s", w.Code, w.Body)
	}
	admin.call("POST", "/api/admin/artists", map[string]any{"display_name": "x"}, 400, nil)
	var artist web.AdminArtist
	admin.call("POST", "/api/admin/artists", map[string]any{"sort_name": "A, B", "display_name": "B A"}, 201, &artist)
	for name, patch := range map[string]map[string]any{
		"no title":       {"title": " "},
		"bad price":      {"price": "-5"},
		"text price":     {"price": "call"},
		"bad category":   {"category": "nfts"},
		"bad status":     {"status": "live"},
		"unknown artist": {"artist_id": 999},
		"bad image key":  {"images": []web.AdminImage{{Key: "../x", Width: 1, Height: 1}}},
	} {
		in := map[string]any{"title": "T", "artist_id": artist.ID, "category": "prints", "status": "draft"}
		for k, v := range patch {
			in[k] = v
		}
		t.Run(name, func(t *testing.T) { c := admin; c.t = t; c.call("POST", "/api/admin/artworks", in, 400, nil) })
	}
	admin.call("GET", "/api/admin/artworks/999", nil, 404, nil)
	admin.call("GET", "/api/admin/nothing", nil, 404, nil)

	forged := admin
	forged.csrf = "wrong"
	forged.call("POST", "/api/admin/artists", map[string]any{"sort_name": "C, D", "display_name": "D C"}, 403, nil)
}

func TestAdminInquiriesAndPeople(t *testing.T) {
	admin, guest, st := newAdmin(t)
	if _, err := st.DB.Exec(`INSERT INTO inquiries (kind, name, email, message, created_at) VALUES ('general','Ann','ann@example.test','Hello','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []web.AdminInquiry `json:"items"`
	}
	admin.call("GET", "/api/admin/inquiries", nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].Email != "ann@example.test" || list.Items[0].Handled {
		t.Fatalf("inquiries %+v", list.Items)
	}
	id := strconv.FormatInt(list.Items[0].ID, 10)
	guest.call("DELETE", "/api/admin/inquiries/"+id, nil, 401, nil)
	admin.call("POST", "/api/admin/inquiries/"+id+"/handled", nil, 204, nil)
	admin.call("GET", "/api/admin/inquiries", nil, 200, &list)
	if !list.Items[0].Handled {
		t.Error("not marked handled")
	}
	admin.call("DELETE", "/api/admin/inquiries/"+id, nil, 204, nil)
	admin.call("GET", "/api/admin/inquiries", nil, 200, &list)
	if len(list.Items) != 0 {
		t.Error("not deleted")
	}
	if body := admin.call("GET", "/api/admin/users", nil, 200, nil); !strings.Contains(body, "owner@gallery.test") {
		t.Error("people list", body)
	}
	admin.call("GET", "/api/admin/dashboard", nil, 200, nil)
}

func TestAdminShell(t *testing.T) {
	admin, _, _ := newAdmin(t)
	for _, p := range []string{"/admin", "/admin/artworks/new", "/admin/people"} {
		w := admin.do("GET", p, "", nil)
		b := w.Body.String()
		if w.Code != 200 || !strings.Contains(b, `id="admin-app"`) || !strings.Contains(b, `data-csrf="`+admin.csrf+`"`) {
			t.Errorf("%s: %d", p, w.Code)
		}
		if strings.Contains(b, `aria-label="Main"`) {
			t.Errorf("%s: public navigation would clash with the admin links", p)
		}
	}
}
