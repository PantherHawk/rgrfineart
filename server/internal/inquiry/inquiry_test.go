package inquiry

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func valid() Form {
	return Form{Kind: KindPurchase, ArtworkSlug: "close-quarters", Name: "Ada Collector", Email: "ada@example.com",
		Message: "Is this still available?", Turnstile: "ok", IP: "203.0.113.9"}
}

func TestValidate(t *testing.T) {
	if errs := Validate(valid()); len(errs) != 0 {
		t.Fatalf("valid form rejected: %v", errs)
	}
	cases := []struct {
		field string
		mut   func(*Form)
	}{
		{"email", func(f *Form) { f.Email = "" }},
		{"email", func(f *Form) { f.Email = "not-an-email" }},
		{"email", func(f *Form) { f.Email = "a@b.com\r\nBcc: x@y.com" }}, // header injection
		{"message", func(f *Form) { f.Message = "   " }},
		{"message", func(f *Form) { f.Message = strings.Repeat("x", MaxMessage+1) }},
		{"name", func(f *Form) { f.Name = strings.Repeat("n", MaxName+1) }},
		{"name", func(f *Form) { f.Name = "Ada\nBcc: x@y.com" }},
		{"artwork", func(f *Form) { f.ArtworkSlug = "" }}, // purchase needs a work
		{"kind", func(f *Form) { f.Kind = "spam" }},
	}
	for _, c := range cases {
		f := valid()
		c.mut(&f)
		errs := Validate(f)
		if _, ok := errs[c.field]; !ok {
			t.Errorf("expected error on %q for %+v, got %v", c.field, f, errs)
		}
	}
	g := valid()
	g.Kind, g.ArtworkSlug = KindGeneral, ""
	if errs := Validate(g); len(errs) != 0 {
		t.Errorf("general inquiry needs no artwork: %v", errs)
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.Allow("ip1", now) {
			t.Fatalf("request %d should pass", i)
		}
	}
	if l.Allow("ip1", now) {
		t.Fatal("4th request in burst must be limited")
	}
	if !l.Allow("ip2", now) {
		t.Fatal("keys are independent")
	}
	if !l.Allow("ip1", now.Add(61*time.Second)) {
		t.Fatal("token refills after interval")
	}
}

type fakeRepo struct {
	saved  []Form
	titles map[string]string
}

func (r *fakeRepo) SaveInquiry(_ context.Context, f Form, _ time.Time) (int64, error) {
	r.saved = append(r.saved, f)
	return int64(len(r.saved)), nil
}
func (r *fakeRepo) ArtworkTitle(_ context.Context, slug string) (string, bool, error) {
	t, ok := r.titles[slug]
	return t, ok, nil
}

type fakeMail struct {
	to, replyTo, subject, body string
	err                        error
	calls                      int
}

func (m *fakeMail) Send(_ context.Context, to, replyTo, subject, body string) error {
	m.calls++
	m.to, m.replyTo, m.subject, m.body = to, replyTo, subject, body
	return m.err
}

type fakeCaptcha struct{ ok bool }

func (c fakeCaptcha) Verify(context.Context, string, string) (bool, error) { return c.ok, nil }

func svc(mail *fakeMail, captchaOK bool) (*Service, *fakeRepo) {
	repo := &fakeRepo{titles: map[string]string{"close-quarters": "Close Quarters"}}
	return &Service{Repo: repo, Mail: mail, Captcha: fakeCaptcha{captchaOK}, Limit: NewLimiter(5, time.Minute),
		Notify: "owner@rgrfinearts.com", Now: func() time.Time { return now }}, repo
}

func TestSubmitHappyPath(t *testing.T) {
	mail := &fakeMail{}
	s, repo := svc(mail, true)
	id, errs, err := s.Submit(context.Background(), valid())
	if err != nil || len(errs) != 0 || id == 0 {
		t.Fatalf("id=%d errs=%v err=%v", id, errs, err)
	}
	if len(repo.saved) != 1 || mail.calls != 1 {
		t.Fatalf("saved=%d mails=%d", len(repo.saved), mail.calls)
	}
	if mail.to != "owner@rgrfinearts.com" || mail.replyTo != "ada@example.com" || !strings.Contains(mail.subject, "Close Quarters") {
		t.Errorf("mail: %+v", mail)
	}
}

func TestSubmitHoneypot(t *testing.T) {
	mail := &fakeMail{}
	s, repo := svc(mail, true)
	f := valid()
	f.Website = "http://spam.example"
	if _, _, err := s.Submit(context.Background(), f); !errors.Is(err, ErrSpam) {
		t.Fatalf("want ErrSpam, got %v", err)
	}
	if len(repo.saved) != 0 || mail.calls != 0 {
		t.Error("spam must not be saved or mailed")
	}
}

func TestSubmitCaptchaFail(t *testing.T) {
	s, repo := svc(&fakeMail{}, false)
	if _, _, err := s.Submit(context.Background(), valid()); !errors.Is(err, ErrSpam) {
		t.Fatalf("want ErrSpam, got %v", err)
	}
	if len(repo.saved) != 0 {
		t.Error("not saved")
	}
}

func TestSubmitUnknownArtwork(t *testing.T) {
	s, _ := svc(&fakeMail{}, true)
	f := valid()
	f.ArtworkSlug = "does-not-exist"
	_, errs, _ := s.Submit(context.Background(), f)
	if _, ok := errs["artwork"]; !ok {
		t.Errorf("want artwork error, got %v", errs)
	}
}

func TestSubmitRateLimited(t *testing.T) {
	s, _ := svc(&fakeMail{}, true)
	var last error
	for i := 0; i < 6; i++ {
		_, _, last = s.Submit(context.Background(), valid())
	}
	if !errors.Is(last, ErrRateLimited) {
		t.Fatalf("6th submit should be rate limited, got %v", last)
	}
}

func TestSubmitMailFailureKeepsInquiry(t *testing.T) {
	mail := &fakeMail{err: errors.New("resend down")}
	s, repo := svc(mail, true)
	id, _, err := s.Submit(context.Background(), valid())
	if len(repo.saved) != 1 || id == 0 {
		t.Fatal("inquiry must be saved even when email fails")
	}
	if err == nil {
		t.Fatal("mail error should be reported for logging")
	}
}
