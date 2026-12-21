package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

// fakeVerifier stands in for Google/Apple: the "code" is the email to sign in.
type fakeVerifier struct {
	verified bool
	fail     bool
	gotNonce string
}

func (f *fakeVerifier) AuthCodeURL(state, nonce, challenge string) string {
	f.gotNonce = nonce
	return "https://idp.example/authorize?state=" + url.QueryEscape(state) + "&nonce=" + url.QueryEscape(nonce) + "&code_challenge=" + url.QueryEscape(challenge)
}

func (f *fakeVerifier) Exchange(_ *http.Request, code, verifier, nonce string) (auth.Claims, error) {
	if f.fail || verifier == "" || nonce != f.gotNonce {
		return auth.Claims{}, errors.New("bad exchange")
	}
	return auth.Claims{Provider: "google", Subject: "sub-" + code, Email: code, EmailVerified: f.verified, Name: "Ada"}, nil
}

type fakeAccounts struct {
	upserts  []string
	roles    []catalog.Role
	sessions map[string]int64
	deleted  []string
	favs     []string
	history  []InquiryItem
}

func (a *fakeAccounts) UpsertUser(_ context.Context, _, subject, email string, _ bool, _ string, role catalog.Role) (int64, error) {
	a.upserts = append(a.upserts, email)
	a.roles = append(a.roles, role)
	return 42, nil
}
func (a *fakeAccounts) CreateSession(_ context.Context, uid int64, _ catalog.Role, _, _ string) (string, error) {
	if a.sessions == nil {
		a.sessions = map[string]int64{}
	}
	tok := "tok-" + time.Now().Format("150405.000000000")
	a.sessions[tok] = uid
	return tok, nil
}
func (a *fakeAccounts) DeleteSession(_ context.Context, raw string) error {
	a.deleted = append(a.deleted, raw)
	return nil
}
func (a *fakeAccounts) User(context.Context, int64) (User, error) {
	return User{ID: 42, Email: "ada@example.com", Name: "Ada", Role: catalog.RoleCollector}, nil
}
func (a *fakeAccounts) InquiryHistory(context.Context, int64) ([]InquiryItem, error) {
	return a.history, nil
}
func (a *fakeAccounts) FavoriteSlugs(context.Context, int64) ([]string, error) { return a.favs, nil }

func flowServer(t *testing.T, v *fakeVerifier, acc *fakeAccounts) http.Handler {
	t.Helper()
	return New(Deps{
		Config:      Config{Env: seo.EnvProd, BaseURL: "https://rgrfinearts20.fly.dev", ImgBase: "https://img.example"},
		Catalog:     loadFake(t),
		Favorites:   fakeFavorites{},
		Accounts:    acc,
		Providers:   map[string]auth.Verifier{"google": v},
		SessionKey:  testKey,
		AdminEmails: auth.ParseAllowList("owner@rgrfinearts.com"),
		Sessions: fakeSessions{
			collectorTok: {UserID: 42, Role: catalog.RoleCollector, CSRF: "csrf-c", ExpiresAt: time.Now().Add(time.Hour)},
		},
	})
}

func req(h http.Handler, method, target string, cookies []*http.Cookie, hdr map[string]string, form url.Values) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	r := httptest.NewRequest(method, "https://rgrfinearts20.fly.dev"+target, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func cookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// start runs /auth/google/start and returns the state cookie and state param.
func start(t *testing.T, h http.Handler, next string) (*http.Cookie, string) {
	t.Helper()
	w := req(h, "GET", "/auth/google/start?next="+url.QueryEscape(next), nil, nil, nil)
	if w.Code != http.StatusSeeOther && w.Code != http.StatusFound {
		t.Fatalf("start = %d", w.Code)
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil || loc.Host != "idp.example" {
		t.Fatalf("start must redirect to the provider, got %q", w.Header().Get("Location"))
	}
	q := loc.Query()
	if q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge") == "" {
		t.Fatalf("state, nonce and PKCE challenge required: %v", q)
	}
	sc := cookie(w, auth.StateCookieName)
	if sc == nil || !sc.HttpOnly || !sc.Secure {
		t.Fatalf("state cookie missing or weak: %+v", sc)
	}
	return sc, q.Get("state")
}

func TestSignInFlowCreatesSessionAndReturnsToPage(t *testing.T) {
	acc := &fakeAccounts{}
	h := flowServer(t, &fakeVerifier{verified: true}, acc)
	sc, state := start(t, h, "/artworks/close-quarters")

	w := req(h, "GET", "/auth/google/callback?code=ada@example.com&state="+url.QueryEscape(state), []*http.Cookie{sc}, nil, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/artworks/close-quarters" {
		t.Fatalf("callback = %d %q", w.Code, w.Header().Get("Location"))
	}
	sess := cookie(w, auth.SessionCookie)
	if sess == nil || sess.Value == "" || !sess.Secure || !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie: %+v", sess)
	}
	if c := cookie(w, auth.StateCookieName); c == nil || c.MaxAge >= 0 {
		t.Errorf("state cookie must be cleared after use: %+v", c)
	}
	if len(acc.upserts) != 1 || acc.roles[0] != catalog.RoleCollector {
		t.Errorf("upsert: %v %v", acc.upserts, acc.roles)
	}
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("callback must not be cached: %q", cc)
	}
}

func TestSignInRoleComesFromVerifiedAllowList(t *testing.T) {
	for _, c := range []struct {
		email    string
		verified bool
		want     catalog.Role
	}{
		{"owner@rgrfinearts.com", true, catalog.RoleAdmin},
		{"Owner@RGRFineArts.com", true, catalog.RoleAdmin},
		{"owner@rgrfinearts.com", false, catalog.RoleCollector},
		{"other@example.com", true, catalog.RoleCollector},
	} {
		acc := &fakeAccounts{}
		h := flowServer(t, &fakeVerifier{verified: c.verified}, acc)
		sc, state := start(t, h, "/")
		w := req(h, "GET", "/auth/google/callback?code="+url.QueryEscape(c.email)+"&state="+url.QueryEscape(state), []*http.Cookie{sc}, nil, nil)
		if w.Code != http.StatusSeeOther || len(acc.roles) != 1 || acc.roles[0] != c.want {
			t.Errorf("%s verified=%v: code=%d roles=%v want %s", c.email, c.verified, w.Code, acc.roles, c.want)
		}
	}
}

func TestCallbackRejectsBadState(t *testing.T) {
	h := flowServer(t, &fakeVerifier{verified: true}, &fakeAccounts{})
	sc, state := start(t, h, "/")

	cases := map[string]struct {
		cookies []*http.Cookie
		query   string
	}{
		"no cookie":       {nil, "code=a@b.co&state=" + state},
		"wrong state":     {[]*http.Cookie{sc}, "code=a@b.co&state=other"},
		"missing state":   {[]*http.Cookie{sc}, "code=a@b.co"},
		"tampered cookie": {[]*http.Cookie{{Name: sc.Name, Value: sc.Value[:len(sc.Value)-2] + "xx"}}, "code=a@b.co&state=" + state},
	}
	for name, c := range cases {
		w := req(h, "GET", "/auth/google/callback?"+c.query, c.cookies, nil, nil)
		if w.Code != http.StatusBadRequest || cookie(w, auth.SessionCookie) != nil {
			t.Errorf("%s: code=%d session=%v", name, w.Code, cookie(w, auth.SessionCookie))
		}
	}
	// Provider mismatch: state minted for google cannot complete apple.
	w := req(h, "POST", "/auth/apple/callback", []*http.Cookie{sc}, nil, url.Values{"code": {"a@b.co"}, "state": {state}})
	if w.Code != http.StatusBadRequest && w.Code != http.StatusNotFound {
		t.Errorf("cross-provider callback = %d", w.Code)
	}
}

func TestCallbackFailedExchangeIsBadRequestAndStateIsSingleUse(t *testing.T) {
	v := &fakeVerifier{verified: true, fail: true}
	h := flowServer(t, v, &fakeAccounts{})
	sc, state := start(t, h, "/")
	w := req(h, "GET", "/auth/google/callback?code=a@b.co&state="+state, []*http.Cookie{sc}, nil, nil)
	if w.Code != http.StatusBadRequest || cookie(w, auth.SessionCookie) != nil {
		t.Fatalf("failed exchange = %d", w.Code)
	}
	if c := cookie(w, auth.StateCookieName); c == nil || c.MaxAge >= 0 {
		t.Error("state cookie must be cleared even on failure")
	}
}

func TestProviderDeniedReturnsToSignIn(t *testing.T) {
	h := flowServer(t, &fakeVerifier{}, &fakeAccounts{})
	sc, state := start(t, h, "/")
	w := req(h, "GET", "/auth/google/callback?error=access_denied&state="+state, []*http.Cookie{sc}, nil, nil)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/signin") {
		t.Errorf("denied = %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestStartSanitisesNext(t *testing.T) {
	h := flowServer(t, &fakeVerifier{verified: true}, &fakeAccounts{})
	for _, bad := range []string{"https://evil.example/", "//evil.example", "/\\evil.example"} {
		sc, state := start(t, h, bad)
		w := req(h, "GET", "/auth/google/callback?code=a@b.co&state="+state, []*http.Cookie{sc}, nil, nil)
		if loc := w.Header().Get("Location"); loc != "/" {
			t.Errorf("next=%q redirected to %q", bad, loc)
		}
	}
}

func TestUnknownProviderIs404(t *testing.T) {
	h := flowServer(t, &fakeVerifier{}, &fakeAccounts{})
	if w := req(h, "GET", "/auth/github/start", nil, nil, nil); w.Code != http.StatusNotFound {
		t.Errorf("unknown provider start = %d", w.Code)
	}
}

func TestSignOut(t *testing.T) {
	acc := &fakeAccounts{}
	h := flowServer(t, &fakeVerifier{}, acc)
	c := []*http.Cookie{{Name: auth.SessionCookie, Value: collectorTok}}
	// CSRF protected like every other POST.
	if w := req(h, "POST", "/auth/signout", c, map[string]string{"Origin": "https://rgrfinearts20.fly.dev"}, nil); w.Code != http.StatusForbidden {
		t.Errorf("sign-out without csrf = %d", w.Code)
	}
	w := req(h, "POST", "/auth/signout", c, map[string]string{"Origin": "https://rgrfinearts20.fly.dev"}, url.Values{"csrf": {"csrf-c"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("sign-out = %d %q", w.Code, w.Header().Get("Location"))
	}
	if cc := cookie(w, auth.SessionCookie); cc == nil || cc.MaxAge >= 0 {
		t.Errorf("session cookie must be cleared: %+v", cc)
	}
	if len(acc.deleted) != 1 || acc.deleted[0] != collectorTok {
		t.Errorf("session row not deleted: %v", acc.deleted)
	}
}

func TestSignInPageListsConfiguredProviders(t *testing.T) {
	h := flowServer(t, &fakeVerifier{}, &fakeAccounts{})
	w := req(h, "GET", "/signin?next=%2Fartworks%2Fclose-quarters", nil, nil, nil)
	body := w.Body.String()
	if !strings.Contains(body, `action="/auth/google/start"`) || !strings.Contains(body, `name="next" value="/artworks/close-quarters"`) ||
		!strings.Contains(body, ">Continue with Google</button>") {
		t.Errorf("sign-in page: %s", body)
	}
	if strings.Contains(body, "Apple") {
		t.Error("unconfigured providers must not be offered")
	}
}

func TestAccountPagesNeedSignIn(t *testing.T) {
	acc := &fakeAccounts{favs: []string{"close-quarters"}}
	h := flowServer(t, &fakeVerifier{}, acc)
	for _, p := range []string{"/account", "/account/favorites"} {
		if w := req(h, "GET", p, nil, nil, nil); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/signin?next=") {
			t.Errorf("%s as guest = %d %q", p, w.Code, w.Header().Get("Location"))
		}
	}
	c := []*http.Cookie{{Name: auth.SessionCookie, Value: collectorTok}}
	w := req(h, "GET", "/account", c, nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ada@example.com") {
		t.Errorf("account page: %d", w.Code)
	}
	w = req(h, "GET", "/account/favorites", c, nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Close Quarters") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("favorites page: %d cc=%q", w.Code, w.Header().Get("Cache-Control"))
	}
}

func TestHeaderMenuForSignedInUsers(t *testing.T) {
	h := flowServer(t, &fakeVerifier{}, &fakeAccounts{})
	c := []*http.Cookie{{Name: auth.SessionCookie, Value: collectorTok}}
	body := req(h, "GET", "/artworks", c, nil, nil).Body.String()
	for _, want := range []string{`aria-label="Account menu"`, `action="/auth/signout"`, `name="csrf" value="csrf-c"`, "Sign out"} {
		if !strings.Contains(body, want) {
			t.Errorf("signed-in header missing %q", want)
		}
	}
	guest := req(h, "GET", "/artworks", nil, nil, nil).Body.String()
	if strings.Contains(guest, "csrf") || strings.Contains(guest, "Sign out") {
		t.Error("guest pages must not carry csrf tokens or sign-out")
	}
}
