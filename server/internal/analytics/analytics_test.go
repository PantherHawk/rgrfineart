package analytics

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"testing"
	"time"
)

const (
	iphoneUA   = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1"
	ipadUA     = "Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1"
	androidTab = "Mozilla/5.0 (Linux; Android 14; SM-X710) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
	desktopUA  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	googlebot  = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
)

func TestVisitorID(t *testing.T) {
	salt := []byte("salt-a")
	a := VisitorID(salt, "203.0.113.9", desktopUA, "rgrfinearts.com")
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(a) {
		t.Fatalf("want 16 hex chars, got %q", a)
	}
	if a != VisitorID(salt, "203.0.113.9", desktopUA, "rgrfinearts.com") {
		t.Error("must be deterministic within a day")
	}
	if a == VisitorID([]byte("salt-b"), "203.0.113.9", desktopUA, "rgrfinearts.com") {
		t.Error("different salt must give a different id")
	}
	if a == VisitorID(salt, "203.0.113.10", desktopUA, "rgrfinearts.com") {
		t.Error("different ip must give a different id")
	}
	if bytes.Contains([]byte(a), []byte("203")) {
		t.Error("ip leaked")
	}
}

func TestSaltRotatesDaily(t *testing.T) {
	n := byte(0)
	ring := NewSaltRing(func(b []byte) error {
		n++
		for i := range b {
			b[i] = n
		}
		return nil
	})
	d1 := time.Date(2026, 11, 28, 1, 0, 0, 0, time.UTC)
	s1 := ring.Current(d1)
	if len(s1) < 16 {
		t.Fatalf("salt too short: %d", len(s1))
	}
	if !bytes.Equal(s1, ring.Current(d1.Add(20*time.Hour))) {
		t.Error("same UTC day must keep the salt")
	}
	if bytes.Equal(s1, ring.Current(d1.Add(24*time.Hour))) {
		t.Error("next day must rotate the salt")
	}
}

func req(method, path string, h map[string]string) *http.Request {
	r := httptest.NewRequest(method, "https://rgrfinearts.com"+path, nil)
	r.Header.Set("Accept", "text/html,application/xhtml+xml")
	r.Header.Set("User-Agent", desktopUA)
	for k, v := range h {
		r.Header.Set(k, v)
	}
	return r
}

func TestIsBot(t *testing.T) {
	if !IsBot(req("GET", "/", map[string]string{"User-Agent": googlebot})) {
		t.Error("googlebot")
	}
	if !IsBot(req("GET", "/", map[string]string{"User-Agent": ""})) {
		t.Error("empty UA treated as bot")
	}
	for _, ua := range []string{"curl/8.5.0", "UptimeRobot/2.0", "facebookexternalhit/1.1", "Mozilla/5.0 (compatible; bingbot/2.0)", "python-requests/2.32", "HeadlessChrome/131"} {
		if !IsBot(req("GET", "/", map[string]string{"User-Agent": ua})) {
			t.Errorf("%s should be a bot", ua)
		}
	}
	if IsBot(req("GET", "/", nil)) {
		t.Error("desktop chrome is human")
	}
}

func TestDevice(t *testing.T) {
	cases := map[string]string{iphoneUA: "mobile", ipadUA: "tablet", androidTab: "tablet", desktopUA: "desktop"}
	for ua, want := range cases {
		if got := Device(ua); got != want {
			t.Errorf("Device(%q) = %q want %q", ua[:40], got, want)
		}
	}
}

func TestShouldRecord(t *testing.T) {
	yes := []*http.Request{req("GET", "/", nil), req("GET", "/artworks/close-quarters", nil), req("GET", "/search?q=wpa", nil)}
	for _, r := range yes {
		if !ShouldRecord(r) {
			t.Errorf("should record %s", r.URL.Path)
		}
	}
	no := []*http.Request{
		req("HEAD", "/", nil),
		req("POST", "/api/inquiries", nil),
		req("GET", "/api/search", nil),
		req("GET", "/admin/artworks", nil),
		req("GET", "/static/app.css", nil),
		req("GET", "/healthz", nil),
		req("GET", "/favicon.ico", nil),
		req("GET", "/", map[string]string{"Sec-Purpose": "prefetch"}),
		req("GET", "/", map[string]string{"Purpose": "prefetch"}),
		req("GET", "/", map[string]string{"User-Agent": googlebot}),
		req("GET", "/", map[string]string{"Accept": "application/json"}),
	}
	for _, r := range no {
		if ShouldRecord(r) {
			t.Errorf("should NOT record %s %s %v", r.Method, r.URL.Path, r.Header)
		}
	}
}

func TestClientIP(t *testing.T) {
	r := req("GET", "/", map[string]string{"Fly-Client-IP": "198.51.100.1", "CF-Connecting-IP": "198.51.100.2"})
	r.RemoteAddr = "10.0.0.5:1234"
	if got := ClientIP(r, true); got != "198.51.100.2" {
		t.Errorf("behind Cloudflare the visitor is CF-Connecting-IP, got %q", got)
	}
	flyOnly := req("GET", "/", map[string]string{"Fly-Client-IP": "198.51.100.1"})
	flyOnly.RemoteAddr = "10.0.0.5:1234"
	if got := ClientIP(flyOnly, true); got != "198.51.100.1" {
		t.Errorf("direct to Fly uses Fly-Client-IP, got %q", got)
	}
	if got := ClientIP(r, false); got != "10.0.0.5" {
		t.Errorf("untrusted must ignore headers: %q", got)
	}
}

func TestReferrerHost(t *testing.T) {
	if got := ReferrerHost("https://www.google.com/search?q=peggy+bacon", "rgrfinearts.com"); got != "www.google.com" {
		t.Errorf("got %q", got)
	}
	if got := ReferrerHost("https://rgrfinearts.com/artists", "rgrfinearts.com"); got != "" {
		t.Errorf("same-site should be empty, got %q", got)
	}
	if got := ReferrerHost("", "rgrfinearts.com"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestRollup(t *testing.T) {
	d := func(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC) }
	views := []PageView{
		{TS: d(27, 9), Path: "/", Visitor: "a"},
		{TS: d(27, 10), Path: "/", Visitor: "a"},
		{TS: d(27, 11), Path: "/", Visitor: "b"},
		{TS: d(27, 11), Path: "/artists", Visitor: "b"},
		{TS: d(28, 1), Path: "/", Visitor: "a"},
	}
	want := []Daily{
		{Day: "2026-11-27", Path: "/", Views: 3, Visitors: 2},
		{Day: "2026-11-27", Path: "/artists", Views: 1, Visitors: 1},
		{Day: "2026-11-28", Path: "/", Views: 1, Visitors: 1},
	}
	if got := Rollup(views); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
