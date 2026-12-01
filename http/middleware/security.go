package middleware

import "net/http"

// SecurityOptions configures HTTP security response headers.
type SecurityOptions struct {
	FrameOptions      string
	ReferrerPolicy    string
	PermissionsPolicy string
	ContentSecurity   string
	HSTSMaxAge        string
}

func WithFrameOptions(val string) func(*SecurityOptions) {
	return func(o *SecurityOptions) { o.FrameOptions = val }
}

func WithCSP(policy string) func(*SecurityOptions) {
	return func(o *SecurityOptions) { o.ContentSecurity = policy }
}

func WithReferrerPolicy(val string) func(*SecurityOptions) {
	return func(o *SecurityOptions) { o.ReferrerPolicy = val }
}

// SecurityHeaders attaches production-hardened HTTP security headers on every response.
// Automatically adds HSTS when served over TLS or behind an HTTPS reverse proxy.
func SecurityHeaders(opts ...func(*SecurityOptions)) func(http.Handler) http.Handler {
	cfg := SecurityOptions{
		FrameOptions:      "DENY",
		ReferrerPolicy:    "strict-origin-when-cross-origin",
		PermissionsPolicy: "geolocation=(), microphone=(), camera=()",
		HSTSMaxAge:        "max-age=31536000; includeSubDomains",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if cfg.FrameOptions != "" {
				w.Header().Set("X-Frame-Options", cfg.FrameOptions)
			}
			if cfg.ReferrerPolicy != "" {
				w.Header().Set("Referrer-Policy", cfg.ReferrerPolicy)
			}
			if cfg.PermissionsPolicy != "" {
				w.Header().Set("Permissions-Policy", cfg.PermissionsPolicy)
			}
			if cfg.ContentSecurity != "" {
				w.Header().Set("Content-Security-Policy", cfg.ContentSecurity)
			}
			if cfg.HSTSMaxAge != "" && (r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https") {
				w.Header().Set("Strict-Transport-Security", cfg.HSTSMaxAge)
			}
			next.ServeHTTP(w, r)
		})
	}
}
