package middleware

import (
	"net/http"
	"slices"
	"strconv"
)

// CORSOptions configures Cross-Origin Resource Sharing headers.
type CORSOptions struct {
	AllowOrigin      string
	AllowOrigins     []string
	AllowMethods     string
	AllowHeaders     string
	AllowCredentials bool
	MaxAge           int
}

func WithAllowOrigin(origin string) func(*CORSOptions) {
	return func(c *CORSOptions) { c.AllowOrigin = origin }
}

func WithAllowOrigins(origins ...string) func(*CORSOptions) {
	return func(c *CORSOptions) { c.AllowOrigins = origins }
}

func WithAllowMethods(methods string) func(*CORSOptions) {
	return func(c *CORSOptions) { c.AllowMethods = methods }
}

func WithAllowHeaders(headers string) func(*CORSOptions) {
	return func(c *CORSOptions) { c.AllowHeaders = headers }
}

func WithAllowCredentials(allow bool) func(*CORSOptions) {
	return func(c *CORSOptions) { c.AllowCredentials = allow }
}

func WithCORSMaxAge(seconds int) func(*CORSOptions) {
	return func(c *CORSOptions) { c.MaxAge = seconds }
}

// CORS attaches hardened CORS headers and short-circuits OPTIONS preflight requests.
// Refuses to emit Access-Control-Allow-Credentials alongside a wildcard "*" origin.
func CORS(opts ...func(*CORSOptions)) func(http.Handler) http.Handler {
	cfg := CORSOptions{
		AllowOrigin:  "*",
		AllowMethods: "GET, POST, PUT, PATCH, DELETE, OPTIONS",
		AllowHeaders: "Accept, Authorization, Content-Type, X-Requested-With",
		MaxAge:       600,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			allowedOrigin := ""
			if len(cfg.AllowOrigins) > 0 {
				if origin != "" && slices.Contains(cfg.AllowOrigins, origin) {
					allowedOrigin = origin
					w.Header().Add("Vary", "Origin")
				}
			} else if cfg.AllowOrigin != "" {
				allowedOrigin = cfg.AllowOrigin
				if allowedOrigin != "*" {
					w.Header().Add("Vary", "Origin")
				}
			}

			if allowedOrigin != "" {
				w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
				w.Header().Set("Access-Control-Allow-Methods", cfg.AllowMethods)
				w.Header().Set("Access-Control-Allow-Headers", cfg.AllowHeaders)
				if cfg.AllowCredentials && allowedOrigin != "*" {
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
				if cfg.MaxAge > 0 {
					w.Header().Set("Access-Control-Max-Age", strconv.Itoa(cfg.MaxAge))
				}
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
