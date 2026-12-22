package inquiry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	resendURL    = "https://api.resend.com/emails"
	turnstileURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
)

// Resend sends mail through Resend's HTTP API.
type Resend struct {
	APIKey string
	From   string // e.g. "RGR Fine Arts <inquiries@rgrfinearts20.fly.dev>"; the domain must be verified in Resend
	URL    string // override for tests
	Client *http.Client
}

func (m Resend) Send(ctx context.Context, to, replyTo, subject, textBody string) error {
	body, err := json.Marshal(map[string]any{
		"from": m.From, "to": []string{to}, "reply_to": replyTo, "subject": subject, "text": textBody,
	})
	if err != nil {
		return err
	}
	endpoint := m.URL
	if endpoint == "" {
		endpoint = resendURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client(m.Client).Do(req)
	if err != nil {
		return fmt.Errorf("resend: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// LogMailer writes the message to the log instead of sending it. Used when no
// RESEND_API_KEY is set (local development, UAT). It never logs the body.
type LogMailer struct{ Log *slog.Logger }

func (m LogMailer) Send(_ context.Context, to, _, subject, textBody string) error {
	if m.Log != nil {
		m.Log.Info("inquiry email (not sent: no mail provider configured)", "to", to, "subject", subject, "bytes", len(textBody))
	}
	return nil
}

// Turnstile verifies Cloudflare Turnstile tokens.
type Turnstile struct {
	Secret string
	URL    string // override for tests
	Client *http.Client
}

func (t Turnstile) Verify(ctx context.Context, token, ip string) (bool, error) {
	if token == "" {
		return false, nil
	}
	endpoint := t.URL
	if endpoint == "" {
		endpoint = turnstileURL
	}
	form := url.Values{"secret": {t.Secret}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client(t.Client).Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil {
		return false, err
	}
	return out.Success, nil
}

// AllowAll is the captcha used when Turnstile is not configured (dev, UAT).
// The honeypot and the per-IP limiter still apply.
type AllowAll struct{}

func (AllowAll) Verify(context.Context, string, string) (bool, error) { return true, nil }

func client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 10 * time.Second}
}
