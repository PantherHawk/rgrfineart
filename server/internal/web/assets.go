package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
)

//go:embed static
var staticFS embed.FS

// asset is one servable file.
type asset struct {
	body        []byte
	contentType string
	immutable   bool // content-hashed URL: cache forever
}

// assets maps URL path → file, and logical name → hashed URL for templates.
type assets struct {
	byPath map[string]asset
	hashed map[string]string // "site.css" → "/static/site.1a2b3c4d5e6f.css"
}

var cssAssetRef = regexp.MustCompile(`url\(asset:([^)]+)\)`)

// hashedName inserts a 12-hex content hash before the extension.
func hashedName(name string, body []byte) string {
	sum := sha256.Sum256(body)
	ext := path.Ext(name)
	return "/static/" + strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:6]) + ext
}

// stable files keep their plain URL because external systems cache or link
// them (manifest icons, social previews, the service worker's offline copy).
func isStable(name string) bool {
	return name == "sw.js" || name == "og-default.png" || strings.HasPrefix(name, "icon-") || name == "placeholder.svg" || strings.HasPrefix(name, "fonts/OFL")
}

func loadAssets() (*assets, error) {
	a := &assets{byPath: map[string]asset{}, hashed: map[string]string{}}
	raw := map[string][]byte{}
	err := fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := staticFS.ReadFile(p)
		raw[strings.TrimPrefix(p, "static/")] = b
		return err
	})
	if err != nil {
		return nil, err
	}

	// Everything except CSS first, so CSS can reference their hashed URLs.
	for name, body := range raw {
		if strings.HasSuffix(name, ".css") {
			continue
		}
		a.add(name, body)
	}
	for name, body := range raw {
		if !strings.HasSuffix(name, ".css") {
			continue
		}
		css := cssAssetRef.ReplaceAllStringFunc(string(body), func(m string) string {
			ref := cssAssetRef.FindStringSubmatch(m)[1]
			if u, ok := a.hashed[ref]; ok {
				return "url(" + u + ")"
			}
			return m
		})
		a.add(name, []byte(css))
	}
	return a, nil
}

func (a *assets) add(name string, body []byte) {
	ct := mime.TypeByExtension(path.Ext(name))
	switch path.Ext(name) {
	case ".js":
		ct = "text/javascript; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".woff2":
		ct = "font/woff2"
	}
	if isStable(name) {
		a.byPath["/static/"+name] = asset{body: body, contentType: ct}
		return
	}
	u := hashedName(name, body)
	a.hashed[name] = u
	a.byPath[u] = asset{body: body, contentType: ct, immutable: true}
}

// URL returns the hashed URL for a logical name, or the plain one if stable.
func (a *assets) URL(name string) string {
	if u, ok := a.hashed[name]; ok {
		return u
	}
	return "/static/" + name
}

// serve handles GET /static/*.
func (a *assets) serve(w http.ResponseWriter, r *http.Request) {
	f, ok := a.byPath[r.URL.Path]
	if !ok || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	if f.immutable {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "public, max-age=86400")
	}
	if strings.HasSuffix(r.URL.Path, "/sw.js") {
		h.Set("Cache-Control", "no-cache") // browsers must re-check the worker script
	}
	if r.Method == http.MethodGet {
		_, _ = w.Write(f.body)
	}
}
