package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

const human = "Mozilla/5.0 (Macintosh) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"

func visit(c client, path, ua string) {
	r := httptest.NewRequest(http.MethodGet, base+path, nil)
	r.Header.Set("Accept", "text/html")
	r.Header.Set("User-Agent", ua)
	if c.token != "" {
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: c.token})
	}
	c.h.ServeHTTP(httptest.NewRecorder(), r)
}

// The admin app cannot read null where it expects a list.
func TestEmptyAnalyticsReportHasNoNulls(t *testing.T) {
	admin, _, _ := newAdmin(t)
	if body := admin.call("GET", "/api/admin/analytics", nil, 200, nil); strings.Contains(body, "null") {
		t.Error(body)
	}
}

func TestPageViewsAreRecorded(t *testing.T) {
	admin, guest, st := newAdmin(t)
	if err := st.LoadFixtures(context.Background(), "../../testdata/fixtures/catalog.json"); err != nil {
		t.Fatal(err)
	}
	visit(guest, "/artworks/close-quarters", human)
	visit(guest, "/search?q=zeppelin", human)
	visit(guest, "/artworks/not-a-real-print", human) // 404: not counted
	visit(guest, "/", "Googlebot/2.1")                // counted as a bot
	visit(admin, "/about", human)                     // the owner is not a visitor

	var r web.Report
	admin.call("GET", "/api/admin/analytics", nil, 200, &r)
	paths := map[string]int{}
	for _, p := range r.Pages {
		paths[p.Label] = p.Views
	}
	if len(paths) != 2 || paths["/artworks/close-quarters"] != 1 || paths["/search"] != 1 {
		t.Errorf("pages %+v", r.Pages)
	}
	if len(r.Misses) != 1 || r.Misses[0].Label != "zeppelin" {
		t.Errorf("misses %+v", r.Misses)
	}
	if r.BotViews != 1 {
		t.Errorf("bot views %d", r.BotViews)
	}
	guest.call("GET", "/api/admin/analytics", nil, 401, nil)
}
