// Package inquiry handles purchase/general/sell-to-us inquiries and
// newsletter signups. See docs/DESIGN.md §2 (Q3, Q8, Q9) and §7. M1: stubs.
package inquiry

import (
	"context"
	"errors"
	"time"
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
func Validate(f Form) FieldErrors { return FieldErrors{"_": "not implemented"} }

// Limiter is a per-key token bucket: `burst` requests, refilled at one per `every`.
type Limiter struct{}

func NewLimiter(burst int, every time.Duration) *Limiter { return &Limiter{} }

// Allow consumes a token for key at now.
func (l *Limiter) Allow(key string, now time.Time) bool { return false }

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

// Submit: honeypot → rate limit (by IP) → captcha → validate → artwork exists
// (purchase) → save → email owner with Reply-To set to the visitor.
// Email failure must not lose the inquiry: it is saved first and the error is
// returned wrapped so the handler can still show success.
func (s *Service) Submit(ctx context.Context, f Form) (int64, FieldErrors, error) {
	return 0, nil, ErrNotImplemented
}

// Newsletter subscribes an email (Buttondown in prod).
type Newsletter interface {
	Subscribe(ctx context.Context, email string, tags []string) error
}
