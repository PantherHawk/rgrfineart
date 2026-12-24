package web

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

// middleware order (outermost first): recover → security headers → legacy
// redirects → session → CSRF/origin → admin gate → handlers.
func (s *server) middleware(next http.Handler) http.Handler {
	return s.recoverer(s.secure(s.legacy(s.session(s.csrf(s.adminGate(s.track(next)))))))
}

func newNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("web: crypto/rand failed: " + err.Error()) // cannot serve safely without entropy
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// csp builds the Content-Security-Policy (DESIGN §7). No unsafe-inline or
// unsafe-eval anywhere: scripts need the per-response nonce or must be
// same-origin files.
func (s *server) csp(nonce string) string {
	img := "'self' data:"
	if s.Config.ImgBase != "" {
		img = "'self' " + s.Config.ImgBase + " data:"
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self' 'nonce-" + nonce + "'",
		"style-src 'self'",
		"img-src " + img,
		"font-src 'self'",
		"connect-src 'self'",
		"manifest-src 'self'",
		"worker-src 'self'",
		"object-src 'none'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
		"form-action 'self' https://appleid.apple.com https://accounts.google.com",
	}, "; ")
}

// secure sets the security headers on every response, including errors.
func (s *server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ri := &reqInfo{nonce: newNonce(), viewer: catalog.Viewer{Role: catalog.RoleGuest}}
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp(ri.nonce))
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=(), payment=(), usb=(), interest-cohort=()")
		h.Add("Vary", "Cookie")
		if s.Config.Env != seo.EnvProd {
			h.Set("X-Robots-Tag", "noindex, nofollow") // never let staging/dev be indexed
		}
		next.ServeHTTP(w, withInfo(r, ri))
	})
}

func (s *server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "path", r.URL.Path, "err", fmt.Sprint(rec), "stack", string(debug.Stack()))
				if w.Header().Get("Content-Security-Policy") == "" {
					w.Header().Set("Content-Security-Policy", "default-src 'none'")
				}
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// legacy 301s WordPress-era URLs and trailing-slash variants.
func (s *server) legacy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if to, ok := seo.LegacyRedirect(r.URL.Path); ok {
				if r.URL.RawQuery != "" {
					to += "?" + r.URL.RawQuery
				}
				w.Header().Set("Cache-Control", "public, max-age=3600")
				http.Redirect(w, r, to, http.StatusMovedPermanently) //nolint:gosec // G710: target comes from seo.LegacyRedirect, a fixed same-site path map
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// session resolves the cookie to a viewer. Anything wrong with the cookie
// (unknown, expired) just means "guest".
func (s *server) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ri := info(r)
		if c, err := r.Cookie(auth.SessionCookie); err == nil && c.Value != "" && s.Sessions != nil {
			if sess, err := s.Sessions.Lookup(r.Context(), c.Value); err == nil && !sess.Expired(nowFunc()) {
				ri.sess = &sess
				ri.viewer = catalog.Viewer{Role: sess.Role, UserID: sess.UserID}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// csrfExempt are the only state-changing routes that may arrive cross-site.
// Sign in with Apple posts its callback (response_mode=form_post) from Apple;
// the sealed state cookie authenticates it instead of the Origin check.
func csrfExempt(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/auth/apple/callback"
}

// csrf protects state-changing requests: same-origin always, plus the
// per-session token for signed-in users (header or form field).
func (s *server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !csrfExempt(r) {
				if !auth.SameOrigin(r, s.Config.BaseURL) {
					s.forbidden(w, r)
					return
				}
				if sess := info(r).sess; sess != nil {
					got := r.Header.Get("X-CSRF-Token")
					if got == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
						got = r.PostFormValue("csrf")
					}
					if !auth.ValidCSRF(sess.CSRF, got) {
						s.forbidden(w, r)
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// adminGate: guests are sent to sign in, collectors get 403.
func (s *server) adminGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin" || strings.HasPrefix(r.URL.Path, "/admin/") || strings.HasPrefix(r.URL.Path, "/api/admin/") {
			v := info(r).viewer
			switch {
			case v.Role == catalog.RoleAdmin:
			case !v.SignedIn() && !isAPI(r):
				noStore(w)
				http.Redirect(w, r, "/signin?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
				return
			case !v.SignedIn():
				s.jsonError(w, http.StatusUnauthorized, "sign in required")
				return
			default:
				s.forbidden(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// --- cache policy -----------------------------------------------------------

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// private marks per-visitor pages that no shared cache may keep.
func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

// cache sets Cache-Control for an HTML page: CDN-cacheable for guests,
// private for anyone signed in (their HTML contains prices).
func cache(w http.ResponseWriter, r *http.Request, sMaxAge int) {
	if info(r).sess != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		return
	}
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=0, s-maxage=%d, stale-while-revalidate=60", sMaxAge))
}

const (
	ttlPage  = 300  // 5 min
	ttlIndex = 3600 // 1 h
)
