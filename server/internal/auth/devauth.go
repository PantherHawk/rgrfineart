//go:build devauth

package auth

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
)

// DevVerifier is a fake OIDC provider for UAT builds only (build tag devauth).
// It walks the same start → authorize → callback path as Google so state,
// nonce, PKCE and session creation are exercised end to end. The "code" it
// issues carries the email, the PKCE challenge and the nonce.
func DevVerifier() Verifier { return devVerifier{} }

type devVerifier struct{}

func (devVerifier) AuthCodeURL(state, nonce, challenge string) string {
	q := url.Values{"state": {state}, "nonce": {nonce}, "challenge": {challenge}}
	return "/auth/dev/authorize?" + q.Encode()
}

// DevCode mints the authorization code the fake provider hands back.
func DevCode(email, challenge, nonce string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(email + "\x00" + challenge + "\x00" + nonce))
}

func (devVerifier) Exchange(_ *http.Request, code, verifier, nonce string) (Claims, error) {
	raw, err := base64.RawURLEncoding.DecodeString(code)
	parts := strings.Split(string(raw), "\x00")
	if err != nil || len(parts) != 3 || parts[0] == "" {
		return Claims{}, ErrInvalidState
	}
	if S256(verifier) != parts[1] || nonce != parts[2] {
		return Claims{}, ErrInvalidState
	}
	email := strings.ToLower(parts[0])
	name, _, _ := strings.Cut(email, "@")
	return Claims{Provider: "dev", Subject: "dev:" + email, Email: email, EmailVerified: true, Name: name}, nil
}
