// Package analytics records cookie-free, first-party page views.
// See docs/DESIGN.md §11. M1: stubs only.
package analytics

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// SaltRing holds the current daily salt; yesterday's is discarded on rotation
// so visitor IDs cannot be correlated across days.
type SaltRing struct {
	// unexported fields in implementation
}

// NewSaltRing creates a ring that rotates at 00:00 UTC. rand supplies salt bytes.
func NewSaltRing(rand func([]byte) error) *SaltRing { return &SaltRing{} }

// Current returns the salt for now, rotating if the UTC day changed.
func (s *SaltRing) Current(now time.Time) []byte { return nil }

// VisitorID = hex(sha256(salt || ip || ua || host))[:16].
func VisitorID(salt []byte, ip, userAgent, host string) string { return "" }

// IsBot reports whether the request comes from a crawler/monitor/prefetcher.
func IsBot(r *http.Request) bool { return false }

// Device classifies a UA as "mobile", "tablet" or "desktop".
func Device(userAgent string) string { return "" }

// ShouldRecord: only successful-looking HTML page GETs from humans; never
// /api, /admin, /static, /img, /healthz, assets, or prefetches.
func ShouldRecord(r *http.Request) bool { return false }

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
func ReferrerHost(referrer, ownHost string) string { return "" }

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
func Rollup(views []PageView) []Daily { return nil }
