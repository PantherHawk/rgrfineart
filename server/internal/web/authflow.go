package web

import (
	"crypto/subtle"
	"net/http"
	"net/url"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
)

// providerLabel is how a provider is named on buttons.
func providerLabel(name string) string {
	switch name {
	case "google":
		return "Google"
	case "apple":
		return "Apple"
	case "dev":
		return "test provider"
	}
	return name
}

type signinView struct {
	base
	Next   string
	Denied bool
}

func (s *server) signin(w http.ResponseWriter, r *http.Request) {
	next := auth.SafeNext(r.URL.Query().Get("next"))
	private(w)
	if info(r).sess != nil {
		http.Redirect(w, r, next, http.StatusSeeOther) //nolint:gosec // G710: next is validated by auth.SafeNext (same-site paths only)
		return
	}
	v := signinView{base: s.newBase(r, "", "Sign in", "Sign in to see prices and collector previews.", "/signin"), Next: next, Denied: r.URL.Query().Get("error") != ""}
	v.Meta.NoIndex = true
	s.render(w, "signin", v, http.StatusOK)
}

// authStart begins the OIDC authorization-code flow with PKCE, state and nonce.
func (s *server) authStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("provider")
	v, ok := s.Providers[name]
	if !ok {
		s.notFound(w, r)
		return
	}
	verifier, challenge, err := auth.PKCE()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	state, _, err := auth.NewSessionToken()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	nonce, _, err := auth.NewSessionToken()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	sealed, err := auth.SealState(s.SessionKey, auth.FlowState{
		Provider: name, State: state, Nonce: nonce, Verifier: verifier,
		Next: auth.SafeNext(r.URL.Query().Get("next")), Expires: nowFunc().Add(auth.StateTTL),
	})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	noStore(w)
	http.SetCookie(w, auth.StateCookie(sealed, name))
	http.Redirect(w, r, v.AuthCodeURL(state, nonce, challenge), http.StatusSeeOther) //nolint:gosec // G710: the URL comes from the configured provider verifier, not from the request
}

// authCallback completes sign-in. Google arrives by GET; Sign in with Apple by
// cross-site form POST. In both cases the sealed state cookie is what
// authenticates the request, and anything wrong with it is a 400.
func (s *server) authCallback(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("provider")
	if name != "google" && name != "apple" && name != "dev" {
		s.notFound(w, r)
		return
	}
	noStore(w)
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	http.SetCookie(w, auth.ClearStateCookie(name)) // single use, success or not
	bad := func() {
		s.errorPage(w, r, http.StatusBadRequest, "That sign-in link has expired", "Please start again from the sign-in page.")
	}

	v, ok := s.Providers[name]
	c, err := r.Cookie(auth.StateCookieName)
	if !ok || s.Accounts == nil || err != nil { // not configured, or no flow in progress
		bad()
		return
	}
	st, err := auth.OpenState(s.SessionKey, c.Value, nowFunc())
	got := r.FormValue("state")
	if err != nil || st.Provider != name || got == "" || subtle.ConstantTimeCompare([]byte(st.State), []byte(got)) != 1 {
		bad()
		return
	}
	if r.FormValue("error") != "" { // the person declined at the provider
		http.Redirect(w, r, "/signin?error=denied&next="+url.QueryEscape(st.Next), http.StatusSeeOther)
		return
	}
	claims, err := v.Exchange(r, r.FormValue("code"), st.Verifier, st.Nonce)
	if err != nil || claims.Email == "" || claims.Subject == "" {
		if err != nil {
			s.log.Warn("sign-in exchange failed", "provider", name, "err", err)
		}
		bad()
		return
	}
	role := auth.RoleFor(claims.Email, claims.EmailVerified, s.AdminEmails)
	uid, err := s.Accounts.UpsertUser(r.Context(), name, claims.Subject, claims.Email, claims.EmailVerified, claims.Name, role)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	raw, err := s.Accounts.CreateSession(r.Context(), uid, role, r.UserAgent(), "")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.SetCookie(w, auth.SessionCookieFor(raw, nowFunc().Add(auth.TTLFor(role))))
	http.Redirect(w, r, auth.SafeNext(st.Next), http.StatusSeeOther) //nolint:gosec // G710: validated by auth.SafeNext when stored and again here
}

// signout deletes the session row and cookie. CSRF is enforced by middleware.
func (s *server) signout(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if c, err := r.Cookie(auth.SessionCookie); err == nil && s.Accounts != nil {
		if err := s.Accounts.DeleteSession(r.Context(), c.Value); err != nil {
			s.log.Error("sign-out", "err", err)
		}
	}
	http.SetCookie(w, auth.ClearSessionCookie())
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

type accountView struct {
	base
	User      User
	Inquiries []InquiryItem
}

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	private(w)
	ri := info(r)
	if ri.sess == nil || s.Accounts == nil {
		http.Redirect(w, r, "/signin?next=%2Faccount", http.StatusSeeOther)
		return
	}
	u, err := s.Accounts.User(r.Context(), ri.sess.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hist, err := s.Accounts.InquiryHistory(r.Context(), ri.sess.UserID)
	if err != nil {
		s.log.Error("inquiry history", "err", err) // the page is still useful without it
	}
	v := accountView{base: s.newBase(r, "", "Your account", "Your Robert Rosenthal Fine Arts account.", "/account"), User: u, Inquiries: hist}
	v.Meta.NoIndex = true
	s.render(w, "account", v, http.StatusOK)
}

type favoritesView struct {
	base
	Cards []card
}

func (s *server) favorites(w http.ResponseWriter, r *http.Request) {
	private(w)
	ri := info(r)
	if ri.sess == nil || s.Accounts == nil {
		http.Redirect(w, r, "/signin?next=%2Faccount%2Ffavorites", http.StatusSeeOther)
		return
	}
	slugs, err := s.Accounts.FavoriteSlugs(r.Context(), ri.sess.UserID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := favoritesView{base: s.newBase(r, "", "My collection", "Works you have saved.", "/account/favorites")}
	v.Meta.NoIndex = true
	for _, slug := range slugs {
		a, artist, err := s.Catalog.Artwork(r.Context(), slug)
		if err != nil || !catalog.Visible(a, ri.viewer, nowFunc()) {
			continue // removed or hidden since it was saved
		}
		v.Cards = append(v.Cards, s.cardFor(a, map[string]catalog.Artist{artist.Slug: artist}, ri.viewer))
	}
	s.render(w, "favorites", v, http.StatusOK)
}
