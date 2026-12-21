//go:build !devauth

package web

import "net/http"

// devRoutes is a no-op in every build except UAT's (see devauth.go).
func (s *server) devRoutes(*http.ServeMux) {}
