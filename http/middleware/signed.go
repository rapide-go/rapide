package middleware

import (
	"net/http"
	"strings"

	crypt "github.com/rapide-go/rapide/encryption"
)

// Signed verifies that the incoming request URL carries a valid, non-expired HMAC-SHA256
// signature produced by crypt.SignURL.
func Signed(secret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme := "http"
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				scheme = "https"
			}
			host := r.Host
			if host == "" {
				host = "localhost"
			}
			fullURL := scheme + "://" + host + r.URL.RequestURI()
			if err := crypt.VerifyURL(fullURL, secret); err != nil {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"status":403,"error":"invalid or expired signature"}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
