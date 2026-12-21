package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func TestAppleClientSecret(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	k := AppleKey{ClientID: "com.example.web", TeamID: "TEAM123", KeyID: "KEY456", PrivateKey: strings.ReplaceAll(pemText, "\n", `\n`)}
	parsed, err := parseApplePrivateKey(k.PrivateKey) // env-var style with \n escapes
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	secret, err := appleClientSecret(k, parsed, now)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := jwt.ParseSigned(secret, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		t.Fatal(err)
	}
	if tok.Headers[0].KeyID != "KEY456" {
		t.Errorf("kid %q", tok.Headers[0].KeyID)
	}
	var c jwt.Claims
	if err := tok.Claims(&key.PublicKey, &c); err != nil {
		t.Fatalf("signature: %v", err)
	}
	if c.Issuer != "TEAM123" || c.Subject != "com.example.web" || !c.Audience.Contains("https://appleid.apple.com") ||
		c.Expiry.Time().After(now.Add(10*time.Minute)) {
		t.Errorf("claims %+v", c)
	}
	if _, err := parseApplePrivateKey("not a key"); err == nil {
		t.Error("garbage key accepted")
	}
}

func TestFlexBoolAndAppleName(t *testing.T) {
	for in, want := range map[string]bool{`true`: true, `"true"`: true, `false`: false, `"false"`: false, `null`: false} {
		var c idClaims
		if err := json.Unmarshal([]byte(`{"email_verified":`+in+`}`), &c); err != nil || bool(c.EmailVerified) != want {
			t.Errorf("email_verified %s → %v (%v)", in, c.EmailVerified, err)
		}
	}
	if got := appleFirstAuthName(`{"name":{"firstName":"Ada","lastName":"Lovelace"},"email":"a@b.co"}`); got != "Ada Lovelace" {
		t.Errorf("name %q", got)
	}
	if appleFirstAuthName("") != "" || appleFirstAuthName("{") != "" {
		t.Error("bad user json must yield no name")
	}
}

func TestAuthCodeURLCarriesPKCEStateAndNonce(t *testing.T) {
	g := NewGoogle("cid", "sec", "https://x.example/auth/google/callback")
	u, _ := url.Parse(g.AuthCodeURL("st", "no", "ch"))
	q := u.Query()
	if u.Host != "accounts.google.com" || q.Get("state") != "st" || q.Get("nonce") != "no" || q.Get("code_challenge") != "ch" ||
		q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || !strings.Contains(q.Get("scope"), "openid") {
		t.Errorf("google url %s", u)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	a, err := NewApple(AppleKey{ClientID: "c", TeamID: "t", KeyID: "k", PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}, "https://x.example/auth/apple/callback")
	if err != nil {
		t.Fatal(err)
	}
	au, _ := url.Parse(a.AuthCodeURL("st", "no", "ch"))
	if au.Query().Get("response_mode") != "form_post" || !strings.Contains(au.Query().Get("scope"), "name") {
		t.Errorf("apple url %s", au)
	}
}

// fakeIDP is a minimal OIDC provider: token endpoint + JWKS.
type fakeIDP struct {
	srv                *httptest.Server
	key                *rsa.PrivateKey
	claim              map[string]any
	gotPKCE, gotSecret string
}

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	f := &fakeIDP{}
	f.key, _ = rsa.GenerateKey(rand.Reader, 2048)
	mux := http.NewServeMux()
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.gotPKCE, f.gotSecret = r.Form.Get("code_verifier"), r.Form.Get("client_secret")
		sig, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: f.key, KeyID: "k1"}}, (&jose.SignerOptions{}).WithType("JWT"))
		raw, _ := jwt.Signed(sig).Claims(f.claim).Serialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": raw})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIDP) verifier(secretFn func(time.Time) (string, error)) *OIDC {
	return newOIDC(oidcConfig{
		name: "google", issuer: f.srv.URL, clientID: "cid", clientSecret: "static", redirectURL: "https://x.example/cb",
		authURL: f.srv.URL + "/auth", tokenURL: f.srv.URL + "/token", jwksURL: f.srv.URL + "/jwks", secretFn: secretFn, client: f.srv.Client(),
	})
}

func (f *fakeIDP) setClaims(nonce, aud string, verified any) {
	f.claim = map[string]any{
		"iss": f.srv.URL, "sub": "sub-1", "aud": aud, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
		"nonce": nonce, "email": "ada@example.com", "email_verified": verified, "name": "Ada",
	}
}

func TestExchangeVerifiesIDToken(t *testing.T) {
	f := newFakeIDP(t)
	v := f.verifier(nil)
	r := httptest.NewRequest("GET", "/auth/google/callback", nil)

	f.setClaims("n1", "cid", true)
	c, err := v.Exchange(r, "code", "verifier-abc", "n1")
	if err != nil || c.Subject != "sub-1" || c.Email != "ada@example.com" || !c.EmailVerified || c.Name != "Ada" {
		t.Fatalf("happy path: %+v %v", c, err)
	}
	if f.gotPKCE != "verifier-abc" {
		t.Errorf("PKCE verifier not sent: %q", f.gotPKCE)
	}

	f.setClaims("n1", "cid", "false") // string form, as Apple sends it
	if c, err = v.Exchange(r, "code", "v", "n1"); err != nil || c.EmailVerified {
		t.Errorf(`"false" must be unverified: %+v %v`, c, err)
	}
	f.setClaims("other", "cid", true)
	if _, err = v.Exchange(r, "code", "v", "n1"); err == nil {
		t.Error("nonce mismatch accepted")
	}
	f.setClaims("n1", "someone-else", true)
	if _, err = v.Exchange(r, "code", "v", "n1"); err == nil {
		t.Error("wrong audience accepted")
	}
	f.setClaims("n1", "cid", true)
	f.claim["iss"] = "https://evil.example"
	if _, err = v.Exchange(r, "code", "v", "n1"); err == nil {
		t.Error("wrong issuer accepted")
	}
	f.setClaims("n1", "cid", true)
	f.claim["exp"] = time.Now().Add(-time.Hour).Unix()
	if _, err = v.Exchange(r, "code", "v", "n1"); err == nil {
		t.Error("expired token accepted")
	}
	if _, err = v.Exchange(r, "", "v", "n1"); err == nil {
		t.Error("empty code accepted")
	}
}

func TestExchangeUsesPerRequestClientSecret(t *testing.T) {
	f := newFakeIDP(t)
	f.setClaims("n", "cid", true)
	v := f.verifier(func(time.Time) (string, error) { return "minted-secret", nil })
	if _, err := v.Exchange(httptest.NewRequest("POST", "/cb", nil), "code", "v", "n"); err != nil {
		t.Fatal(err)
	}
	if f.gotSecret != "minted-secret" {
		t.Errorf("client_secret %q", f.gotSecret)
	}
}
