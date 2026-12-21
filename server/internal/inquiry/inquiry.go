// Package inquiry handles purchase/general/sell-to-us inquiries and
// newsletter signups. See docs/DESIGN.md §2 (Q3, Q8, Q9) and §7. M1: stubs.
package inquiry

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrSpam           = errors.New("rejected as spam")
	ErrRateLimited    = errors.New("too many requests")
	ErrInvalid        = errors.New("invalid inquiry")
)

type Kind string

const (
	KindPurchase Kind = "purchase"
	KindGeneral  Kind = "general"
	KindSell     Kind = "sell"
)

// Form is what a visitor submits.
type Form struct {
	Kind        Kind
	ArtworkSlug string // required for purchase
	Name        string
	Email       string
	Message     string
	Website     string // honeypot: humans never fill it
	Turnstile   string // Cloudflare Turnstile token
	UserID      int64  // when signed in
	IP          string
}

// FieldErrors maps form field → human message.
type FieldErrors map[string]string

const (
	MaxMessage = 5000
	MaxName    = 200
)

// Validate trims and checks a form. Returns field errors (empty map = ok).
func Validate(f Form) FieldErrors {
	errs := FieldErrors{}
	switch f.Kind {
	case KindPurchase:
		if strings.TrimSpace(f.ArtworkSlug) == "" {
			errs["artwork"] = "Please choose the work you are asking about"
		}
	case KindGeneral, KindSell:
	default:
		errs["kind"] = "Unknown kind of inquiry"
	}
	if name := strings.TrimSpace(f.Name); len([]rune(name)) > MaxName {
		errs["name"] = "That name is too long"
	} else if hasControl(name) {
		errs["name"] = "Please use plain text in your name"
	}
	switch email := strings.TrimSpace(f.Email); {
	case email == "":
		errs["email"] = "Please enter your email"
	case !validEmail(email):
		errs["email"] = "That email address doesn't look right"
	}
	switch msg := strings.TrimSpace(f.Message); {
	case msg == "":
		errs["message"] = "Please write a message"
	case len([]rune(msg)) > MaxMessage:
		errs["message"] = "That message is too long"
	}
	return errs
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) }) >= 0
}

// validEmail accepts a single bare address: no display name, spaces or control
// characters (which is what blocks header injection).
func validEmail(s string) bool {
	if len(s) > 254 || hasControl(s) || strings.ContainsAny(s, " <>,;\"") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s {
		return false
	}
	_, domain, _ := strings.Cut(s, "@")
	return strings.Contains(domain, ".")
}

// Clean trims the free-text fields; Submit saves and mails the cleaned form.
func Clean(f Form) Form {
	f.Name, f.Email, f.Message = strings.TrimSpace(f.Name), strings.ToLower(strings.TrimSpace(f.Email)), strings.TrimSpace(f.Message)
	f.ArtworkSlug = strings.TrimSpace(f.ArtworkSlug)
	return f
}

// Limiter is a per-key token bucket: `burst` requests, refilled at one per `every`.
type Limiter struct {
	mu      sync.Mutex
	burst   float64
	every   time.Duration
	buckets map[string]bucket
	swept   time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

func NewLimiter(burst int, every time.Duration) *Limiter {
	return &Limiter{burst: float64(burst), every: every, buckets: map[string]bucket{}}
}

// Allow consumes a token for key at now.
func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > time.Hour { // drop idle, fully refilled buckets so the map cannot grow forever
		for k, b := range l.buckets {
			if now.Sub(b.at) > time.Duration(l.burst)*l.every {
				delete(l.buckets, k)
			}
		}
		l.swept = now
	}
	b, ok := l.buckets[key]
	if !ok {
		b = bucket{tokens: l.burst, at: now}
	}
	if el := now.Sub(b.at); el > 0 {
		b.tokens = min(l.burst, b.tokens+float64(el)/float64(l.every))
		b.at = now
	}
	if b.tokens < 1 {
		l.buckets[key] = b
		return false
	}
	b.tokens--
	l.buckets[key] = b
	return true
}

// Mailer sends notification email (Resend in prod, fake in tests).
type Mailer interface {
	Send(ctx context.Context, to, replyTo, subject, textBody string) error
}

// Repo stores inquiries.
type Repo interface {
	SaveInquiry(ctx context.Context, f Form, at time.Time) (id int64, err error)
	ArtworkTitle(ctx context.Context, slug string) (title string, ok bool, err error)
}

// Captcha verifies Turnstile tokens.
type Captcha interface {
	Verify(ctx context.Context, token, ip string) (bool, error)
}

// Service wires it together.
type Service struct {
	Repo    Repo
	Mail    Mailer
	Captcha Captcha
	Limit   *Limiter
	Notify  string // owner's inbox
	Now     func() time.Time
}

// Submit: honeypot → rate limit (by IP) → validate → captcha → artwork exists
// → save → email owner with Reply-To set to the visitor. Validation runs
// before the captcha because a Turnstile token is single-use: a visitor who
// mistyped their email must be able to resubmit.
// Email failure must not lose the inquiry: it is saved first and the error is
// returned wrapped so the handler can still show success.
func (s *Service) Submit(ctx context.Context, f Form) (int64, FieldErrors, error) {
	now := s.Now()
	if f.Website != "" {
		return 0, nil, ErrSpam
	}
	if !s.Limit.Allow(f.IP, now) {
		return 0, nil, ErrRateLimited
	}
	f = Clean(f)
	if errs := Validate(f); len(errs) > 0 {
		return 0, errs, nil
	}
	ok, err := s.Captcha.Verify(ctx, f.Turnstile, f.IP)
	if err != nil {
		return 0, nil, fmt.Errorf("captcha: %w", err)
	}
	if !ok {
		return 0, nil, ErrSpam
	}
	title := ""
	if f.ArtworkSlug != "" {
		var found bool
		if title, found, err = s.Repo.ArtworkTitle(ctx, f.ArtworkSlug); err != nil {
			return 0, nil, err
		}
		if !found {
			return 0, FieldErrors{"artwork": "We couldn't find that work"}, nil
		}
	}
	id, err := s.Repo.SaveInquiry(ctx, f, now)
	if err != nil {
		return 0, nil, err
	}
	if err := s.Mail.Send(ctx, s.Notify, f.Email, subjectFor(f, title), bodyFor(f, title, id)); err != nil {
		return id, nil, fmt.Errorf("inquiry %d saved but email failed: %w", id, err)
	}
	return id, nil, nil
}

func subjectFor(f Form, title string) string {
	switch {
	case f.Kind == KindSell:
		return "Sell-to-us inquiry from " + oneLine(f.Name, f.Email)
	case title != "":
		return "Inquiry: " + title
	}
	return "Inquiry from " + oneLine(f.Name, f.Email)
}

func oneLine(name, email string) string {
	if name != "" {
		return name
	}
	return email
}

func bodyFor(f Form, title string, id int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Inquiry #%d (%s)\n", id, f.Kind)
	if title != "" {
		fmt.Fprintf(&b, "Work: %s (/artworks/%s)\n", title, f.ArtworkSlug)
	}
	fmt.Fprintf(&b, "From: %s <%s>\n", oneLine(f.Name, ""), f.Email)
	if f.UserID != 0 {
		b.WriteString("Signed-in collector\n")
	}
	fmt.Fprintf(&b, "\n%s\n", f.Message)
	return b.String()
}

// Newsletter subscribes an email (Buttondown in prod).
type Newsletter interface {
	Subscribe(ctx context.Context, email string, tags []string) error
}
