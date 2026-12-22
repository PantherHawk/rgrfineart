package web

import (
	"regexp"
	"strings"
	"testing"

	"github.com/pantherhawk/rgrfineart/server/internal/seo"
)

// DESIGN §13 (installable app): content pages load one tiny same-origin script
// whose only job is to register the service worker. Approved by the owner.
func TestContentPagesRegisterTheServiceWorker(t *testing.T) {
	h := newServer(t, seo.EnvProd)
	src := regexp.MustCompile(`<script[^>]*src="(/static/register-sw\.[^"]+\.js)"[^>]*>`)
	for _, p := range []string{"/", "/artworks/close-quarters", "/artists/bacon-peggy"} {
		m := src.FindStringSubmatch(do(t, h, "GET", p, "", nil).body)
		if m == nil {
			t.Fatalf("%s does not load the registration script", p)
		}
		js := do(t, h, "GET", m[1], "", nil)
		if js.code != 200 || len(js.body) > 300 || !strings.Contains(js.body, `register("/sw.js")`) {
			t.Errorf("registration script: %d, %d bytes", js.code, len(js.body))
		}
	}
}
