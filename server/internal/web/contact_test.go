package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/inquiry"
	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

type fakeInquiries struct {
	got  []inquiry.Form
	errs inquiry.FieldErrors
	err  error
	id   int64
}

func (f *fakeInquiries) Submit(_ context.Context, form inquiry.Form) (int64, inquiry.FieldErrors, error) {
	f.got = append(f.got, form)
	return f.id, f.errs, f.err
}

func contactServer(t *testing.T, in *fakeInquiries, acc *fakeAccounts) http.Handler {
	t.Helper()
	return New(Deps{
		Config:  Config{Env: seo.EnvProd, BaseURL: "https://rgrfinearts20.fly.dev", ImgBase: "https://img.example"},
		Catalog: loadFake(t), Favorites: fakeFavorites{}, Accounts: acc, Inquiries: in,
		Providers: map[string]auth.Verifier{}, SessionKey: testKey, TrustProxy: true,
		Sessions: fakeSessions{collectorTok: {UserID: 42, Role: catalog.RoleCollector, CSRF: "csrf-c", ExpiresAt: farFuture()}},
	})
}

func farFuture() time.Time { return time.Now().Add(time.Hour) }

var sameOrigin = map[string]string{"Origin": "https://rgrfinearts20.fly.dev"}

func TestContactPostSendsInquiryAndRedirects(t *testing.T) {
	in := &fakeInquiries{id: 7}
	h := contactServer(t, in, &fakeAccounts{})
	hdr := map[string]string{"Origin": sameOrigin["Origin"], "CF-Connecting-IP": "203.0.113.9"}
	w := req(h, "POST", "/contact", nil, hdr, url.Values{"name": {"Grace"}, "email": {"grace@example.test"}, "message": {"Any Marsh etchings?"}, "cf-turnstile-response": {"tok"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/contact?sent=1" {
		t.Fatalf("post = %d %q", w.Code, w.Header().Get("Location"))
	}
	if len(in.got) != 1 {
		t.Fatalf("submitted %d", len(in.got))
	}
	g := in.got[0]
	if g.Kind != inquiry.KindGeneral || g.Email != "grace@example.test" || g.IP != "203.0.113.9" || g.Turnstile != "tok" || g.UserID != 0 {
		t.Errorf("form %+v", g)
	}
	page := req(h, "GET", "/contact?sent=1", nil, nil, nil).Body.String()
	if !strings.Contains(page, `role="status"`) || !strings.Contains(page, "Thank you") {
		t.Error("sent page must show a thank-you status")
	}
}

func TestContactPurchaseKindAndSignedInUser(t *testing.T) {
	in := &fakeInquiries{id: 1}
	h := contactServer(t, in, &fakeAccounts{})
	c := []*http.Cookie{{Name: auth.SessionCookie, Value: collectorTok}}
	w := req(h, "POST", "/contact", c, sameOrigin, url.Values{"csrf": {"csrf-c"}, "artwork": {"close-quarters"}, "email": {"a@b.co"}, "message": {"hi"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("post = %d", w.Code)
	}
	if g := in.got[0]; g.Kind != inquiry.KindPurchase || g.ArtworkSlug != "close-quarters" || g.UserID != 42 {
		t.Errorf("form %+v", g)
	}
	// Signed-in POSTs are CSRF-protected like all others.
	if w := req(h, "POST", "/contact", c, sameOrigin, url.Values{"email": {"a@b.co"}, "message": {"hi"}}); w.Code != http.StatusForbidden {
		t.Errorf("no csrf = %d", w.Code)
	}
}

func TestContactSellKind(t *testing.T) {
	in := &fakeInquiries{id: 1}
	h := contactServer(t, in, &fakeAccounts{})
	req(h, "POST", "/contact", nil, sameOrigin, url.Values{"kind": {"sell"}, "email": {"a@b.co"}, "message": {"x"}})
	if in.got[0].Kind != inquiry.KindSell {
		t.Errorf("kind %q", in.got[0].Kind)
	}
	req(h, "POST", "/contact", nil, sameOrigin, url.Values{"kind": {"purchase"}, "email": {"a@b.co"}, "message": {"x"}})
	if in.got[1].Kind != inquiry.KindGeneral {
		t.Errorf("a visitor cannot self-select purchase without a work, got %q", in.got[1].Kind)
	}
}

func TestContactValidationErrorsAreAccessible(t *testing.T) {
	in := &fakeInquiries{errs: inquiry.FieldErrors{"email": "Please enter your email", "message": "Please write a message"}}
	h := contactServer(t, in, &fakeAccounts{})
	w := req(h, "POST", "/contact", nil, sameOrigin, url.Values{"name": {"Grace <b>"}, "email": {""}, "message": {""}})
	body := w.Body.String()
	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("status %d", w.Code)
	}
	for _, want := range []string{"Please enter your email", `aria-invalid="true"`, `role="alert"`, `value="Grace &lt;b&gt;"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "Grace <b>") {
		t.Error("user input must be escaped")
	}
}

func TestContactFailureModes(t *testing.T) {
	cases := []struct {
		name string
		in   *fakeInquiries
		want int
	}{
		{"rate limited", &fakeInquiries{err: inquiry.ErrRateLimited}, http.StatusTooManyRequests},
		{"spam", &fakeInquiries{err: inquiry.ErrSpam}, http.StatusBadRequest},
		{"mail failed but saved", &fakeInquiries{id: 9, err: errors.New("resend down")}, http.StatusSeeOther},
		{"storage failed", &fakeInquiries{err: errors.New("db")}, http.StatusInternalServerError},
	}
	for _, c := range cases {
		h := contactServer(t, c.in, &fakeAccounts{})
		w := req(h, "POST", "/contact", nil, sameOrigin, url.Values{"email": {"a@b.co"}, "message": {"x"}})
		if w.Code != c.want {
			t.Errorf("%s: %d want %d", c.name, w.Code, c.want)
		}
	}
	// A bot that fills the honeypot is told it worked, and is not retried.
	in := &fakeInquiries{err: inquiry.ErrSpam}
	w := req(contactServer(t, in, &fakeAccounts{}), "POST", "/contact", nil, sameOrigin, url.Values{"email": {"a@b.co"}, "message": {"x"}, "website": {"http://spam"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/contact?sent=1" {
		t.Errorf("honeypot = %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestContactFormShape(t *testing.T) {
	h := contactServer(t, &fakeInquiries{}, &fakeAccounts{})
	body := req(h, "GET", "/contact?artwork=close-quarters", nil, nil, nil).Body.String()
	for _, want := range []string{`name="website"`, `name="artwork" value="close-quarters"`, "Close Quarters", `for="email"`, `for="message"`, `for="name"`} {
		if !strings.Contains(body, want) {
			t.Errorf("contact form missing %q", want)
		}
	}
	// Signed-in visitors get their details prefilled.
	c := []*http.Cookie{{Name: auth.SessionCookie, Value: collectorTok}}
	body = req(h, "GET", "/contact", c, nil, nil).Body.String()
	if !strings.Contains(body, `value="ada@example.com"`) || !strings.Contains(body, `value="Ada"`) || !strings.Contains(body, `name="csrf" value="csrf-c"`) {
		t.Error("signed-in contact form should be prefilled and carry csrf")
	}
}

func TestAccountShowsInquiryHistory(t *testing.T) {
	acc := &fakeAccounts{history: []InquiryItem{{Kind: "purchase", ArtworkTitle: "Country Dressmaking", ArtworkSlug: "country-dressmaking"}}}
	h := contactServer(t, &fakeInquiries{}, acc)
	c := []*http.Cookie{{Name: auth.SessionCookie, Value: collectorTok}}
	body := req(h, "GET", "/account", c, nil, nil).Body.String()
	if !strings.Contains(body, "Country Dressmaking") || !strings.Contains(body, "/artworks/country-dressmaking") {
		t.Error("account page should list the collector's inquiries")
	}
}
