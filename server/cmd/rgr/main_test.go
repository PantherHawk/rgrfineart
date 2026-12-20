package main

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

func TestSessionKey(t *testing.T) {
	good := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	if k, err := sessionKey(good, seo.EnvProd); err != nil || len(k) != 32 {
		t.Errorf("good key: %v", err)
	}
	for _, bad := range []string{"%%%", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := sessionKey(bad, seo.EnvProd); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, e := range []seo.Env{seo.EnvProd, seo.EnvStaging} {
		if _, err := sessionKey("", e); err == nil {
			t.Errorf("%s must require SESSION_KEY", e)
		}
	}
	a, err1 := sessionKey("", seo.EnvDev)
	b, err2 := sessionKey("", seo.EnvTest)
	if err1 != nil || err2 != nil || len(a) != 32 || string(a) == string(b) {
		t.Error("dev/test should get a random per-process key")
	}
}

func TestProvidersFromEnv(t *testing.T) {
	for _, k := range []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "APPLE_CLIENT_ID", "APPLE_TEAM_ID", "APPLE_KEY_ID", "APPLE_PRIVATE_KEY"} {
		t.Setenv(k, "")
	}
	if p, err := providersFromEnv("https://x.example", seo.EnvProd); err != nil || len(p) != 0 {
		t.Errorf("nothing configured → no providers, got %v %v", p, err)
	}
	t.Setenv("GOOGLE_CLIENT_ID", "id")
	if p, _ := providersFromEnv("https://x.example", seo.EnvProd); len(p) != 0 {
		t.Error("google needs both id and secret")
	}
	t.Setenv("GOOGLE_CLIENT_SECRET", "s")
	if p, _ := providersFromEnv("https://x.example", seo.EnvProd); p["google"] == nil {
		t.Error("google should be enabled")
	}
	if p, _ := providersFromEnv("https://x.example", seo.EnvProd); p["dev"] != nil {
		t.Error("the fake provider must never be enabled in production")
	}
	t.Setenv("APPLE_CLIENT_ID", "c")
	t.Setenv("APPLE_TEAM_ID", "t")
	t.Setenv("APPLE_KEY_ID", "k")
	t.Setenv("APPLE_PRIVATE_KEY", "garbage")
	if _, err := providersFromEnv("https://x.example", seo.EnvProd); err == nil {
		t.Error("a bad Apple key must fail loudly at startup")
	}
}
