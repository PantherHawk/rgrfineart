package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

var now = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func TestNewSessionToken(t *testing.T) {
	raw1, h1, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	raw2, _, _ := NewSessionToken()
	if raw1 == raw2 {
		t.Fatal("tokens must be random")
	}
	b, err := base64.RawURLEncoding.DecodeString(raw1)
	if err != nil || len(b) < 32 {
		t.Fatalf("token must be base64url of >=32 bytes, got %d bytes err=%v", len(b), err)
	}
	if !bytes.Equal(h1, HashToken(raw1)) {
		t.Fatal("HashToken must match NewSessionToken hash")
	}
	want := sha256.Sum256([]byte(raw1))
	if !bytes.Equal(h1, want[:]) {
		t.Fatal("hash must be sha256(raw)")
	}
	if bytes.Contains(h1, []byte(raw1)) {
		t.Fatal("raw token leaked into hash")
	}
}

func TestRoleFor(t *testing.T) {
	allow := ParseAllowList(" Owner@RGRFineArts.com, partner@example.com ,")
	if len(allow) != 2 {
		t.Fatalf("allow list parse: %v", allow)
	}
	cases := []struct {
		email    string
		verified bool
		want     catalog.Role
	}{
		{"owner@rgrfinearts.com", true, catalog.RoleAdmin},
		{"OWNER@rgrfinearts.com", true, catalog.RoleAdmin},
		{"owner@rgrfinearts.com", false, catalog.RoleCollector}, // unverified never admin
		{"someone@gmail.com", true, catalog.RoleCollector},
		{"owner@rgrfinearts.com.evil.com", true, catalog.RoleCollector},
	}
	for _, c := range cases {
		if got := RoleFor(c.email, c.verified, allow); got != c.want {
			t.Errorf("RoleFor(%q,%v) = %q want %q", c.email, c.verified, got, c.want)
		}
	}
}

func TestSessionTTLAndExpiry(t *testing.T) {
	if TTLFor(catalog.RoleCollector) != 30*24*time.Hour || TTLFor(catalog.RoleAdmin) != 12*time.Hour {
		t.Fatal("TTL mismatch with DESIGN §6")
	}
	s := Session{Role: catalog.RoleCollector, CreatedAt: now, ExpiresAt: now.Add(CollectorTTL)}
	if s.Expired(now.Add(time.Hour)) {
		t.Error("fresh session expired")
	}
	if !s.Expired(now.Add(CollectorTTL + time.Second)) {
		t.Error("old session not expired")
	}
	if got := s.Touch(now.Add(10 * 24 * time.Hour)); !got.Equal(now.Add(40 * 24 * time.Hour)) {
		t.Errorf("collector sliding expiry: got %v", got)
	}
	a := Session{Role: catalog.RoleAdmin, CreatedAt: now, ExpiresAt: now.Add(AdminTTL)}
	if got := a.Touch(now.Add(time.Hour)); !got.Equal(now.Add(AdminTTL)) {
		t.Errorf("admin sessions are absolute: got %v", got)
	}
}

func TestPKCE(t *testing.T) {
	v, c, err := PKCE()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-Za-z0-9\-._~]{43,128}$`).MatchString(v) {
		t.Errorf("verifier charset/length invalid: %q", v)
	}
	if c != S256(v) {
		t.Error("challenge must be S256(verifier)")
	}
	// RFC 7636 Appendix B test vector
	if got := S256("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Errorf("S256 vector: %q", got)
	}
}

func TestStateSealing(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	st := FlowState{Provider: "google", Nonce: "n", Verifier: "v", Next: "/artworks/close-quarters", Expires: now.Add(10 * time.Minute)}
	sealed, err := SealState(key, st)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenState(key, sealed, now)
	if err != nil || got.Nonce != "n" || got.Next != st.Next || got.Provider != "google" {
		t.Fatalf("round trip failed: %+v %v", got, err)
	}
	if _, err := OpenState(key, sealed, now.Add(11*time.Minute)); err == nil {
		t.Error("expired state accepted")
	}
	tampered := sealed[:len(sealed)-2] + "xx"
	if _, err := OpenState(key, tampered, now); err == nil {
		t.Error("tampered state accepted")
	}
	if _, err := OpenState([]byte("another-key-another-key-another-k"), sealed, now); err == nil {
		t.Error("state verified with wrong key")
	}
}

func TestSafeNext(t *testing.T) {
	cases := map[string]string{
		"/account":            "/account",
		"/artworks/x?y=1":     "/artworks/x?y=1",
		"":                    "/",
		"https://evil.com":    "/",
		"//evil.com":          "/",
		"/\\evil.com":         "/",
		"javascript:alert(1)": "/",
		"account":             "/",
	}
	for in, want := range cases {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q want %q", in, got, want)
		}
	}
}

func TestCSRF(t *testing.T) {
	if !ValidCSRF("abc123", "abc123") {
		t.Error("equal tokens rejected")
	}
	if ValidCSRF("abc123", "abc124") || ValidCSRF("", "") || ValidCSRF("abc", "") {
		t.Error("bad tokens accepted")
	}
}

func TestSameOrigin(t *testing.T) {
	base := "https://rgrfinearts20.fly.dev"
	mk := func(h map[string]string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, base+"/api/inquiries", nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		return r
	}
	if !SameOrigin(mk(map[string]string{"Origin": base}), base) {
		t.Error("same origin rejected")
	}
	if SameOrigin(mk(map[string]string{"Origin": "https://evil.com"}), base) {
		t.Error("cross origin accepted")
	}
	if !SameOrigin(mk(map[string]string{"Sec-Fetch-Site": "same-origin"}), base) {
		t.Error("sec-fetch-site same-origin rejected")
	}
	if SameOrigin(mk(map[string]string{"Sec-Fetch-Site": "cross-site"}), base) {
		t.Error("sec-fetch-site cross-site accepted")
	}
	if SameOrigin(mk(nil), base) {
		t.Error("missing headers must be rejected for state-changing requests")
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	c := SessionCookieFor("tok", now.Add(time.Hour))
	if c == nil {
		t.Fatal("nil cookie")
	}
	if c.Name != SessionCookie || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie attributes wrong: %+v", c)
	}
	if !strings.HasPrefix(c.Name, "__Host-") {
		t.Error("must use __Host- prefix")
	}
}

func TestStateCookieAttributes(t *testing.T) {
	g := StateCookie("sealed", "google")
	a := StateCookie("sealed", "apple")
	if g == nil || a == nil {
		t.Fatal("nil cookie")
	}
	for _, c := range []*http.Cookie{g, a} {
		if c.Name != StateCookieName || !strings.HasPrefix(c.Name, "__Host-") || !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" {
			t.Errorf("state cookie attributes wrong: %+v", c)
		}
		if c.MaxAge <= 0 || c.MaxAge > 600 {
			t.Errorf("state cookie must be short-lived (<=10 min), MaxAge=%d", c.MaxAge)
		}
	}
	if g.SameSite != http.SameSiteLaxMode {
		t.Errorf("google callback is a top-level GET, Lax suffices: %v", g.SameSite)
	}
	if a.SameSite != http.SameSiteNoneMode {
		t.Errorf("apple form_post callback is a cross-site POST, needs SameSite=None: %v", a.SameSite)
	}
}
