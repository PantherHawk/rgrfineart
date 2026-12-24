// Package analytics records cookie-free, first-party page views.
// See docs/DESIGN.md §11.
package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// SaltRing holds the current daily salt; yesterday's is discarded on rotation
// so visitor IDs cannot be correlated across days. It lives in memory only.
type SaltRing struct {
	mu   sync.Mutex
	rand func([]byte) error
	day  string
	salt []byte
}

// NewSaltRing creates a ring that rotates at 00:00 UTC. rand supplies salt bytes.
func NewSaltRing(rand func([]byte) error) *SaltRing { return &SaltRing{rand: rand} }

// Current returns the salt for now, rotating if the UTC day changed. It returns
// nil if no salt can be made, and the caller must then record nothing.
func (s *SaltRing) Current(now time.Time) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != s.day {
		salt := make([]byte, 32)
		if err := s.rand(salt); err != nil {
			s.day, s.salt = "", nil
			return nil
		}
		s.day, s.salt = day, salt
	}
	return s.salt
}

// VisitorID = hex(sha256(salt || ip || ua || host))[:16].
func VisitorID(salt []byte, ip, userAgent, host string) string {
	h := sha256.New()
	_, _ = h.Write(salt)
	for _, part := range []string{ip, userAgent, host} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0}) // keep the parts from running together
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

var botMarks = []string{"bot", "crawl", "spider", "slurp", "curl/", "wget/", "python", "headless",
	"facebookexternalhit", "monitor", "lighthouse", "go-http-client", "httpclient"}

// IsBot reports whether the request comes from a crawler or monitor.
func IsBot(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	return ua == "" || slices.ContainsFunc(botMarks, func(m string) bool { return strings.Contains(ua, m) })
}

// Device classifies a UA as "mobile", "tablet" or "desktop".
func Device(userAgent string) string {
	switch {
	case strings.Contains(userAgent, "iPad"),
		strings.Contains(userAgent, "Android") && !strings.Contains(userAgent, "Mobile"):
		return "tablet"
	case strings.Contains(userAgent, "Mobi"):
		return "mobile"
	}
	return "desktop"
}

// IsPageRequest reports whether r asks for a public HTML page, whoever sends it.
// Prefetches, assets, the API, the admin and sign-in routes are not pages.
func IsPageRequest(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	if strings.Contains(r.Header.Get("Sec-Purpose")+r.Header.Get("Purpose"), "prefetch") {
		return false
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch first {
	case "api", "admin", "static", "img", "auth", "healthz", "offline":
		return false
	}
	return path.Ext(r.URL.Path) == ""
}

// ShouldRecord: page requests from humans.
func ShouldRecord(r *http.Request) bool { return IsPageRequest(r) && !IsBot(r) }

// ClientIP returns CF-Connecting-IP (the real visitor behind Cloudflare), else
// Fly-Client-IP (direct to Fly, or staging), else the RemoteAddr host.
// Fly-Client-IP is Cloudflare's address when traffic is proxied, so it must
// come second. Headers are only trusted when trustProxy is true.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		for _, h := range []string{"CF-Connecting-IP", "Fly-Client-IP"} {
			if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
				return v
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ReferrerHost returns the host of an external referrer, "" for same-site or none.
func ReferrerHost(referrer, ownHost string) string {
	u, err := url.Parse(referrer)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.EqualFold(u.Hostname(), ownHost) {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// PageView is one raw row.
type PageView struct {
	TS       time.Time
	Path     string
	Visitor  string
	UserID   int64
	Referrer string
	Country  string
	Device   string
}

// Daily is one rollup row.
type Daily struct {
	Day      string // YYYY-MM-DD
	Path     string
	Views    int
	Visitors int
}

// Rollup aggregates raw views into per-day, per-path counts, sorted by day then path.
func Rollup(views []PageView) []Daily {
	type key struct{ day, path string }
	count := map[key]int{}
	seen := map[key]map[string]bool{}
	for _, v := range views {
		k := key{v.TS.UTC().Format(time.DateOnly), v.Path}
		count[k]++
		if seen[k] == nil {
			seen[k] = map[string]bool{}
		}
		seen[k][v.Visitor] = true
	}
	var out []Daily
	for k, n := range count {
		out = append(out, Daily{Day: k.day, Path: k.path, Views: n, Visitors: len(seen[k])})
	}
	slices.SortFunc(out, func(a, b Daily) int {
		if c := strings.Compare(a.Day, b.Day); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out
}
