package middleware

import (
	"net/http"
	"time"

	"github.com/rapide-go/rapide/http/ratelimit"
)

// Throttle enforces a fixed-window rate limit per client IP.
func Throttle(limit int, window time.Duration) func(http.Handler) http.Handler {
	return ratelimit.New().EnforceLimit("throttle", ratelimit.Limit{
		MaxAttempts: limit,
		Decay:       window,
	})
}

// ThrottleNamed enforces a named rate limiter registered on ratelimit.Default.
func ThrottleNamed(name string) func(http.Handler) http.Handler {
	return ratelimit.Middleware(name)
}
