package web

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/analytics"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

// Analytics stores what visitors looked at (implemented by store.Store).
type Analytics interface {
	RecordView(ctx context.Context, v analytics.PageView) error
	RecordMiss(ctx context.Context, at time.Time, visitor, term string) error
	RecordBot(ctx context.Context, at time.Time, path string) error
}

func newSalts() *analytics.SaltRing {
	return analytics.NewSaltRing(func(b []byte) error { _, err := rand.Read(b); return err })
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// track records successful HTML pages server-side: no script and no cookie.
// The owner's own visits are left out.
func (s *server) track(next http.Handler) http.Handler {
	if s.Analytics == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if sw.status != http.StatusOK || !analytics.IsPageRequest(r) || info(r).viewer.Role == catalog.RoleAdmin ||
			!strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			return
		}
		ctx, now := context.WithoutCancel(r.Context()), nowFunc()
		if analytics.IsBot(r) {
			s.logFailure("record bot", s.Analytics.RecordBot(ctx, now, r.URL.Path))
			return
		}
		visitor := s.visitor(r, now)
		if visitor == "" {
			return
		}
		country := ""
		if c := r.Header.Get("CF-IPCountry"); s.TrustProxy && len(c) == 2 {
			country = strings.ToUpper(c)
		}
		own := ""
		if u, err := url.Parse(s.Config.BaseURL); err == nil {
			own = u.Hostname()
		}
		s.logFailure("record view", s.Analytics.RecordView(ctx, analytics.PageView{
			TS: now, Path: r.URL.Path, Visitor: visitor, UserID: info(r).viewer.UserID,
			Referrer: analytics.ReferrerHost(r.Referer(), own), Country: country,
			Device: analytics.Device(r.UserAgent()),
		}))
	})
}

func (s *server) visitor(r *http.Request, now time.Time) string {
	salt := s.salts.Current(now)
	if salt == nil {
		return ""
	}
	return analytics.VisitorID(salt, analytics.ClientIP(r, s.TrustProxy), r.UserAgent(), r.Host)
}

// noteMiss records a plain text search that found nothing. Filtered searches
// say nothing about what is missing from the catalogue, and anything that looks
// like an email address is not stored.
func (s *server) noteMiss(r *http.Request, total int) {
	q := r.URL.Query()
	term := strings.ToLower(strings.Join(strings.Fields(q.Get("q")), " "))
	q.Del("q")
	if s.Analytics == nil || total != 0 || term == "" || len(q) != 0 || len(term) > 100 || strings.Contains(term, "@") ||
		analytics.IsBot(r) || info(r).viewer.Role == catalog.RoleAdmin {
		return
	}
	now := nowFunc()
	if visitor := s.visitor(r, now); visitor != "" {
		s.logFailure("record search", s.Analytics.RecordMiss(context.WithoutCancel(r.Context()), now, visitor, term))
	}
}

func (s *server) logFailure(what string, err error) {
	if err != nil {
		s.log.Warn(what, "err", err)
	}
}
