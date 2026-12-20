//go:build devauth

package web

import (
	"html/template"
	"net/http"
	"net/url"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
)

var devPage = template.Must(template.New("dev").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Test provider</title></head>
<body><main><h1>Test provider</h1>
<form method="post" action="/auth/dev/authorize">
<input type="hidden" name="state" value="{{.State}}"><input type="hidden" name="nonce" value="{{.Nonce}}"><input type="hidden" name="challenge" value="{{.Challenge}}">
<p><label for="email">Email</label> <input id="email" name="email" type="email" required autocomplete="off"></p>
<p><button type="submit">Authorize</button></p>
</form></main></body></html>`))

// devRoutes adds the fake provider's consent screen. It exists only in
// devauth builds, which are never deployed.
func (s *server) devRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/dev/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		noStore(w)
		_ = devPage.Execute(w, map[string]string{"State": q.Get("state"), "Nonce": q.Get("nonce"), "Challenge": q.Get("challenge")})
	})
	mux.HandleFunc("POST /auth/dev/authorize", func(w http.ResponseWriter, r *http.Request) {
		code := auth.DevCode(r.PostFormValue("email"), r.PostFormValue("challenge"), r.PostFormValue("nonce"))
		noStore(w)
		http.Redirect(w, r, "/auth/dev/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(r.PostFormValue("state")), http.StatusSeeOther)
	})
}
