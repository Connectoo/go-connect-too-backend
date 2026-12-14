package middleware

import (
	"net/http"
	"strings"
)

// CORS returns a middleware that sets permissive CORS headers for all origins.
// It reflects the request Origin when present (so credentialed browser requests
// work) and otherwise falls back to "*".
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}

		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-Request-ID")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Max-Age", "86400")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// originAllowed reports whether origin matches any entry in allowed. Matching is
// scheme- and host-sensitive; a single trailing slash on either side is ignored
// so that "https://example.com" and "https://example.com/" are treated as equal.
// An empty origin never matches.
func originAllowed(allowed []string, origin string) bool {
	if origin == "" {
		return false
	}

	normalized := strings.TrimSuffix(origin, "/")
	for _, a := range allowed {
		if strings.TrimSuffix(a, "/") == normalized {
			return true
		}
	}
	return false
}
