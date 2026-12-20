package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

// Provider endpoints. Fixed constants, so there is no discovery request at
// startup and a provider outage cannot stop the site from booting; signing
// keys (JWKS) are fetched and cached lazily by go-oidc.
const (
	googleIssuer = "https://accounts.google.com"
	appleIssuer  = "https://appleid.apple.com"
)

type oidcConfig struct {
	name         string
	issuer       string
	clientID     string
	clientSecret string // static for Google; Apple builds one per exchange
	redirectURL  string
	authURL      string
	tokenURL     string
	jwksURL      string
	scopes       []string
	authOpts     []oauth2.AuthCodeOption
	secretFn     func(now time.Time) (string, error)
	client       *http.Client // optional, tests
}

// OIDC is a Verifier for an OpenID Connect provider (authorization-code flow
// with PKCE, state and nonce).
type OIDC struct {
	cfg      oidcConfig
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newOIDC(cfg oidcConfig) *OIDC {
	ctx := context.Background()
	if cfg.client != nil {
		ctx = oidc.ClientContext(ctx, cfg.client)
	}
	keys := oidc.NewRemoteKeySet(ctx, cfg.jwksURL)
	return &OIDC{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID: cfg.clientID, ClientSecret: cfg.clientSecret, RedirectURL: cfg.redirectURL, Scopes: cfg.scopes,
			Endpoint: oauth2.Endpoint{AuthURL: cfg.authURL, TokenURL: cfg.tokenURL, AuthStyle: oauth2.AuthStyleInParams},
		},
		verifier: oidc.NewVerifier(cfg.issuer, keys, &oidc.Config{
			ClientID:             cfg.clientID,
			SupportedSigningAlgs: []string{"RS256", "ES256"},
		}),
	}
}

// NewGoogle returns the Google verifier. redirectURL is BASE_URL + /auth/google/callback.
func NewGoogle(clientID, clientSecret, redirectURL string) *OIDC {
	return newOIDC(oidcConfig{ //nolint:gosec // G101: public endpoint URLs, not credentials
		name: "google", issuer: googleIssuer, clientID: clientID, clientSecret: clientSecret, redirectURL: redirectURL,
		authURL: "https://accounts.google.com/o/oauth2/v2/auth", tokenURL: "https://oauth2.googleapis.com/token",
		jwksURL: "https://www.googleapis.com/oauth2/v3/certs", scopes: []string{oidc.ScopeOpenID, "email", "profile"},
	})
}

// AppleKey is what Sign in with Apple needs to mint its client secret.
type AppleKey struct {
	ClientID   string // the Services ID
	TeamID     string
	KeyID      string
	PrivateKey string // PEM (PKCS#8) contents of the .p8 file; "\n" escapes are accepted
}

// NewApple returns the Sign in with Apple verifier. Apple only returns the
// name and email with response_mode=form_post, so its callback is a cross-site
// POST (see DESIGN §6).
func NewApple(k AppleKey, redirectURL string) (*OIDC, error) {
	key, err := parseApplePrivateKey(k.PrivateKey)
	if err != nil {
		return nil, err
	}
	return newOIDC(oidcConfig{ //nolint:gosec // G101: public endpoint URLs, not credentials
		name: "apple", issuer: appleIssuer, clientID: k.ClientID, redirectURL: redirectURL,
		authURL: "https://appleid.apple.com/auth/authorize", tokenURL: "https://appleid.apple.com/auth/token",
		jwksURL: "https://appleid.apple.com/auth/keys", scopes: []string{"name", "email"},
		authOpts: []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("response_mode", "form_post")},
		secretFn: func(now time.Time) (string, error) { return appleClientSecret(k, key, now) },
	}), nil
}

func parseApplePrivateKey(pemText string) (*ecdsa.PrivateKey, error) {
	pemText = strings.ReplaceAll(pemText, `\n`, "\n")
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil {
		return nil, errors.New("apple private key: not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("apple private key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("apple private key: not an EC key")
	}
	return key, nil
}

// appleClientSecret builds the short-lived ES256 JWT Apple wants as client_secret.
func appleClientSecret(k AppleKey, key *ecdsa.PrivateKey, now time.Time) (string, error) {
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", k.KeyID))
	if err != nil {
		return "", err
	}
	return jwt.Signed(sig).Claims(jwt.Claims{
		Issuer: k.TeamID, Subject: k.ClientID, Audience: jwt.Audience{appleIssuer},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(5 * time.Minute)),
	}).Serialize()
}

// AuthCodeURL builds the provider redirect with state, nonce and an S256 PKCE challenge.
func (o *OIDC) AuthCodeURL(state, nonce, challenge string) string {
	opts := append([]oauth2.AuthCodeOption{
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	}, o.cfg.authOpts...)
	return o.oauth.AuthCodeURL(state, opts...)
}

// flexBool accepts true/false as a JSON bool or the strings "true"/"false"
// (Apple sends the string form).
type flexBool bool

func (b *flexBool) UnmarshalJSON(d []byte) error {
	switch strings.Trim(string(d), `"`) {
	case "true":
		*b = true
	default:
		*b = false
	}
	return nil
}

type idClaims struct {
	Subject       string   `json:"sub"`
	Email         string   `json:"email"`
	EmailVerified flexBool `json:"email_verified"`
	Name          string   `json:"name"`
}

// Exchange trades the code (with the PKCE verifier) for tokens, verifies the
// ID token's signature, issuer, audience, expiry and nonce, and returns the claims.
func (o *OIDC) Exchange(r *http.Request, code, verifier, nonce string) (Claims, error) {
	if code == "" {
		return Claims{}, errors.New("missing code")
	}
	ctx := r.Context()
	if o.cfg.client != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, o.cfg.client)
	}
	cfg := o.oauth
	if o.cfg.secretFn != nil {
		secret, err := o.cfg.secretFn(time.Now())
		if err != nil {
			return Claims{}, err
		}
		cfg.ClientSecret = secret
	}
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("token exchange: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return Claims{}, errors.New("no id_token in response")
	}
	idt, err := o.verifier.Verify(ctx, raw)
	if err != nil {
		return Claims{}, fmt.Errorf("verify id_token: %w", err)
	}
	if idt.Nonce != nonce || nonce == "" {
		return Claims{}, errors.New("nonce mismatch")
	}
	var c idClaims
	if err := idt.Claims(&c); err != nil {
		return Claims{}, err
	}
	out := Claims{Provider: o.cfg.name, Subject: c.Subject, Email: c.Email, EmailVerified: bool(c.EmailVerified), Name: c.Name}
	if o.cfg.name == "apple" && out.Name == "" {
		out.Name = appleFirstAuthName(r.PostFormValue("user"))
	}
	return out, nil
}

// appleFirstAuthName reads the name Apple posts, once, on first authorization:
// {"name":{"firstName":"Ada","lastName":"Lovelace"},"email":"..."}.
func appleFirstAuthName(userJSON string) string {
	if userJSON == "" {
		return ""
	}
	var u struct {
		Name struct {
			First string `json:"firstName"`
			Last  string `json:"lastName"`
		} `json:"name"`
	}
	if json.Unmarshal([]byte(userJSON), &u) != nil {
		return ""
	}
	return strings.TrimSpace(u.Name.First + " " + u.Name.Last)
}
