package web

import (
	"errors"
	"net/http"

	"github.com/pantherhawk/rgrfineart/server/internal/analytics"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/inquiry"
)

type contactView struct {
	base
	Kind         string // "general" or "sell"
	Heading      string
	Artwork      string // slug, when asking about a work
	ArtworkTitle string
	Values       map[string]string
	Errors       inquiry.FieldErrors
	Sent         bool
	Unavailable  bool
}

// contactPage prepares the form for a request. It never reveals drafts: the
// artwork title is only shown for works the viewer may see.
func (s *server) contactPage(r *http.Request, slug, kind string) contactView {
	v := contactView{Kind: "general", Heading: "Contact", Values: map[string]string{}, Errors: inquiry.FieldErrors{}}
	if kind == "sell" {
		v.Kind, v.Heading = "sell", "Sell to us"
	}
	if slug != "" && catalog.Slugify(slug) == slug {
		if a, _, err := s.Catalog.Artwork(r.Context(), slug); err == nil && catalog.Visible(a, info(r).viewer, nowFunc()) {
			v.Artwork, v.ArtworkTitle, v.Heading = a.Slug, a.Title, "Inquire about "+a.Title
		}
	}
	title := v.Heading
	v.base = s.newBase(r, "contact", title, "Contact Robert Rosenthal Fine Arts about a work, a purchase or a collection you’d like to sell.", "/contact")
	v.Meta.NoIndex = v.Artwork != "" || v.Kind == "sell"
	v.Unavailable = s.Inquiries == nil
	return v
}

func (s *server) contact(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := s.contactPage(r, q.Get("artwork"), q.Get("kind"))
	v.Sent = q.Get("sent") == "1"
	if v.Sent {
		v.Meta.NoIndex = true
	}
	if ri := info(r); ri.sess != nil && s.Accounts != nil {
		if u, err := s.Accounts.User(r.Context(), ri.sess.UserID); err == nil {
			v.Values["name"], v.Values["email"] = u.Name, u.Email
		}
	}
	private(w) // carries a per-visitor form and csrf token
	s.render(w, "contact", v, http.StatusOK)
}

func (s *server) contactPost(w http.ResponseWriter, r *http.Request) {
	private(w)
	if s.Inquiries == nil {
		s.errorPage(w, r, http.StatusServiceUnavailable, "The contact form isn’t available right now", "Please try again a little later.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		s.errorPage(w, r, http.StatusBadRequest, "That message couldn’t be read", "Please go back and try again.")
		return
	}
	f := inquiry.Form{
		Kind: inquiry.KindGeneral, ArtworkSlug: r.PostFormValue("artwork"),
		Name: r.PostFormValue("name"), Email: r.PostFormValue("email"), Message: r.PostFormValue("message"),
		Website: r.PostFormValue("website"), Turnstile: r.PostFormValue("cf-turnstile-response"),
		IP: analytics.ClientIP(r, s.TrustProxy),
	}
	switch {
	case f.ArtworkSlug != "":
		f.Kind = inquiry.KindPurchase
	case r.PostFormValue("kind") == "sell":
		f.Kind = inquiry.KindSell
	}
	if ri := info(r); ri.sess != nil {
		f.UserID = ri.sess.UserID
	}

	id, errs, err := s.Inquiries.Submit(r.Context(), f)
	switch {
	case errors.Is(err, inquiry.ErrSpam):
		if f.Website != "" { // a bot: say it worked and keep nothing
			http.Redirect(w, r, "/contact?sent=1", http.StatusSeeOther)
			return
		}
		s.errorPage(w, r, http.StatusBadRequest, "We couldn’t verify your message", "Please go back and try again.")
	case errors.Is(err, inquiry.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		s.errorPage(w, r, http.StatusTooManyRequests, "Too many messages", "Please wait a minute and try again.")
	case len(errs) > 0:
		v := s.contactPage(r, f.ArtworkSlug, string(f.Kind))
		v.Errors = errs
		v.Values = map[string]string{"name": f.Name, "email": f.Email, "message": f.Message}
		s.render(w, "contact", v, http.StatusUnprocessableEntity)
	case err != nil && id == 0:
		s.serverError(w, r, err)
	default:
		if err != nil { // saved, but the notification email failed: the owner can still read it in admin
			s.log.Error("inquiry saved but not emailed", "id", id, "err", err)
		}
		http.Redirect(w, r, "/contact?sent=1", http.StatusSeeOther)
	}
}
