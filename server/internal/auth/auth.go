// Package auth implements sign-in (OIDC via Google and Apple), sessions,
// roles and CSRF protection. See docs/DESIGN.md §6.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrInvalidState   = errors.New("invalid or expired state")
	ErrExpired        = errors.New("session expired")
)

// SessionCookie uses the __Host- prefix: Secure, Path=/, no Domain.
const SessionCookie = "__Host-rgr_s"

const (
	CollectorTTL = 30 * 24 * time.Hour // sliding
	AdminTTL     = 12 * time.Hour      // absolute
)

// NewSessionToken returns a random URL-safe token (>= 32 bytes entropy) for
// the cookie and its SHA-256 hash for storage. Raw tokens are never stored.
func NewSessionToken() (raw string, hash []byte, err error) {
	raw, err = randomString(32)
	if err != nil {
		return "", nil, err
	}
	return raw, HashToken(raw), nil
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken hashes a raw cookie token the same way NewSessionToken does.
func HashToken(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}

// RoleFor decides the role at sign-in. Admin requires a verified email that is
// in the allow-list (case-insensitive, whitespace-trimmed).
func RoleFor(email string, emailVerified bool, adminAllowList []string) catalog.Role {
	if !emailVerified {
		return catalog.RoleCollector
	}
	e := strings.ToLower(strings.TrimSpace(email))
	for _, a := range adminAllowList {
		if e != "" && e == a {
			return catalog.RoleAdmin
		}
	}
	return catalog.RoleCollector
}

// ParseAllowList splits the ADMIN_EMAILS secret ("a@x.com, B@y.com").
func ParseAllowList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// TTLFor returns the session lifetime for a role.
func TTLFor(r catalog.Role) time.Duration {
	if r == catalog.RoleAdmin {
		return AdminTTL
	}
	return CollectorTTL
}

// Session is a stored session row.
type Session struct {
	UserID    int64
	Role      catalog.Role
	CSRF      string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Expired reports whether the session is no longer valid at now.
func (s Session) Expired(now time.Time) bool { return !now.Before(s.ExpiresAt) }

// Touch extends a collector session (sliding expiry). Admin sessions are
// absolute and never extended. Returns the new expiry.
func (s Session) Touch(now time.Time) time.Time {
	if s.Role == catalog.RoleAdmin {
		return s.ExpiresAt
	}
	return now.Add(CollectorTTL)
}

// PKCE returns an RFC 7636 code verifier (43–128 chars, unreserved charset)
// and its S256 challenge.
func PKCE() (verifier, challenge string, err error) {
	verifier, err = randomString(32) // 43 unreserved characters
	if err != nil {
		return "", "", err
	}
	return verifier, S256(verifier), nil
}

// S256 computes the PKCE challenge for a verifier.
func S256(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// FlowState is what we remember between /signin and the callback.
type FlowState struct {
	Provider string
	State    string // the value sent as the OAuth state parameter
	Nonce    string
	Verifier string
	Next     string // post-login redirect, must be a local path
	Expires  time.Time
}

// SealState serialises and HMAC-signs flow state for a short-lived cookie.
func SealState(key []byte, st FlowState) (string, error) {
	body, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + sign(key, payload), nil
}

func sign(key []byte, payload string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// OpenState verifies and decodes a sealed state; rejects tampering and expiry.
func OpenState(key []byte, sealed string, now time.Time) (FlowState, error) {
	payload, mac, ok := strings.Cut(sealed, ".")
	if !ok || !hmac.Equal([]byte(mac), []byte(sign(key, payload))) {
		return FlowState{}, ErrInvalidState
	}
	body, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return FlowState{}, ErrInvalidState
	}
	var st FlowState
	if err := json.Unmarshal(body, &st); err != nil || !now.Before(st.Expires) {
		return FlowState{}, ErrInvalidState
	}
	return st, nil
}

// SafeNext returns next if it is a local absolute path (no scheme, no host,
// no "//" or "/\"), else "/".
func SafeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	for _, r := range next {
		if r < 0x20 || r == 0x7f { // CR/LF/tab would allow header injection or parser tricks
			return "/"
		}
	}
	return next
}

// ValidCSRF compares tokens in constant time; empty never matches.
func ValidCSRF(expected, got string) bool {
	if expected == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(got)) == 1
}

// SameOrigin checks Origin (or Sec-Fetch-Site when Origin is absent) for
// state-changing requests.
func SameOrigin(r *http.Request, baseURL string) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		o, err := url.Parse(origin)
		b, err2 := url.Parse(baseURL)
		return err == nil && err2 == nil && o.Scheme == b.Scheme && o.Host == b.Host
	}
	// No Origin (some same-origin requests omit it): only an explicit
	// same-origin Fetch Metadata header is acceptable. same-site is not enough,
	// since a sibling subdomain is a different origin.
	return r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

// SessionCookieFor builds the Set-Cookie for a new session.
func SessionCookieFor(raw string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name: SessionCookie, Value: raw, Path: "/", Expires: expires,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

// ClearSessionCookie expires the session cookie on sign-out.
func ClearSessionCookie() *http.Cookie {
	c := SessionCookieFor("", time.Unix(0, 0)) //nolint:gosec // G124: Secure/HttpOnly/SameSite come from SessionCookieFor
	c.MaxAge = -1
	return c
}

// StateCookieName is the cookie holding the sealed OIDC flow state.
const StateCookieName = "__Host-rgr_oidc"

// StateCookie is the short-lived cookie that carries the sealed OIDC flow state
// between /signin and the provider callback. Google calls back with a GET
// (SameSite=Lax is enough). Sign in with Apple, when asked for name/email,
// must use response_mode=form_post, so the callback is a cross-site POST and
// the cookie needs SameSite=None; Secure to be sent at all.
func StateCookie(sealed, provider string) *http.Cookie {
	same := http.SameSiteLaxMode
	if provider == "apple" {
		same = http.SameSiteNoneMode
	}
	return &http.Cookie{ //nolint:gosec // G124: Secure and HttpOnly are set; SameSite=None is deliberate for Apple form_post (DESIGN §6)
		Name: StateCookieName, Value: sealed, Path: "/", MaxAge: int(StateTTL.Seconds()),
		Secure: true, HttpOnly: true, SameSite: same,
	}
}

// StateTTL bounds how long a sign-in attempt may take.
const StateTTL = 10 * time.Minute

// ClearStateCookie removes the flow-state cookie once a callback is handled.
func ClearStateCookie(provider string) *http.Cookie {
	c := StateCookie("", provider) //nolint:gosec // G124: Secure/HttpOnly/SameSite come from StateCookie
	c.MaxAge = -1
	return c
}

// Claims are the verified ID-token claims we use.
type Claims struct {
	Provider      string
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// Verifier exchanges an auth code and verifies the ID token. Real
// implementations wrap golang.org/x/oauth2 + go-oidc (oidc.go, M4); tests use
// a fake. The devauth build tag adds a fake provider for UAT only.
type Verifier interface {
	AuthCodeURL(state, nonce, challenge string) string
	Exchange(r *http.Request, code, verifier, nonce string) (Claims, error)
}
