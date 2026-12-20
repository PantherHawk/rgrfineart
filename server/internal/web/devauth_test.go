//go:build devauth

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

// The fake provider must drive the same flow as a real one, including PKCE.
func TestDevProviderEndToEnd(t *testing.T) {
	acc := &fakeAccounts{}
	h := New(Deps{
		Config: Config{Env: seo.EnvTest, BaseURL: "https://rgrfinearts20.fly.dev"}, Catalog: loadFake(t), Favorites: fakeFavorites{},
		Accounts: acc, Providers: map[string]auth.Verifier{"dev": auth.DevVerifier()}, SessionKey: testKey,
		AdminEmails: auth.ParseAllowList("owner@rgrfinearts.test"), Sessions: fakeSessions{},
	})
	w := req(h, "GET", "/auth/dev/start?next=%2Fartworks%2Fclose-quarters", nil, nil, nil)
	sc := cookie(w, auth.StateCookieName)
	loc, _ := url.Parse(w.Header().Get("Location"))
	if sc == nil || loc.Path != "/auth/dev/authorize" {
		t.Fatalf("start: %d %q", w.Code, w.Header().Get("Location"))
	}
	if g := req(h, "GET", loc.String(), nil, nil, nil); g.Code != 200 || !strings.Contains(g.Body.String(), "Authorize") {
		t.Fatalf("authorize page: %d", g.Code)
	}
	q := loc.Query()
	p := req(h, "POST", "/auth/dev/authorize", nil, map[string]string{"Origin": "https://rgrfinearts20.fly.dev"},
		url.Values{"email": {"Owner@RGRFineArts.test"}, "state": {q.Get("state")}, "nonce": {q.Get("nonce")}, "challenge": {q.Get("challenge")}})
	if p.Code != http.StatusSeeOther {
		t.Fatalf("authorize post: %d", p.Code)
	}
	cb := req(h, "GET", p.Header().Get("Location"), []*http.Cookie{sc}, nil, nil)
	if cb.Code != http.StatusSeeOther || cb.Header().Get("Location") != "/artworks/close-quarters" || cookie(cb, auth.SessionCookie) == nil {
		t.Fatalf("callback: %d %q", cb.Code, cb.Header().Get("Location"))
	}
	if len(acc.roles) != 1 || acc.roles[0] != catalog.RoleAdmin {
		t.Errorf("owner@ must be admin via the allow-list: %v", acc.roles)
	}
}
