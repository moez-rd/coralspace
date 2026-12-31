package api

import (
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"
)

const sessionCookie = "coralspace_session"

// A browser adds the cookie to every request to this host, also to one that a page on another port of it, or on a
// sibling domain, makes it send. SameSite does not stop those.
func refuseOtherOrigins(publicURL *url.URL, next http.Handler) http.Handler {
	origin := publicURL.Scheme + "://" + publicURL.Host
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie(sessionCookie); err == nil && !isSafe(r.Method) && r.Header.Get("Origin") != origin {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(huma.Error403Forbidden("the request does not come from the console at " + origin))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isSafe(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}
