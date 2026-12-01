package ratelimit

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// LimiterFunc resolves a Limit dynamically for an incoming request.
type LimiterFunc func(r *http.Request) Limit

// Middleware enforces a named rate limiter registered via For(name, fn)
// on the Default limiter.
func Middleware(name string) func(http.Handler) http.Handler {
	return Default.Middleware(name)
}

// PerMinuteMiddleware creates an inline per-IP rate-limiting middleware.
func PerMinuteMiddleware(maxAttempts int) func(http.Handler) http.Handler {
	return Default.EnforceLimit("inline", PerMinute(maxAttempts))
}

// Middleware enforces a named rate limiter on this Limiter instance.
func (l *Limiter) Middleware(name string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			l.mu.Lock()
			fn := l.named[name]
			l.mu.Unlock()
			if fn == nil {
				next.ServeHTTP(w, r)
				return
			}
			l.enforce(w, r, name, fn(r), next)
		})
	}
}

// EnforceLimit returns middleware enforcing a fixed Limit partitioned by client IP (or lim.Key).
func (l *Limiter) EnforceLimit(scope string, lim Limit) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			l.enforce(w, r, scope, lim, next)
		})
	}
}

func (l *Limiter) enforce(w http.ResponseWriter, r *http.Request, name string, lim Limit, next http.Handler) {
	if lim.Unlimited {
		next.ServeHTTP(w, r)
		return
	}
	key := lim.Key
	if key == "" {
		key = clientIP(r)
	}
	res := l.Hit(name+":"+key, lim)

	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))

	if !res.Allowed {
		secs := max(int(math.Ceil(res.RetryAfter.Seconds())), 1)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprintf(w, `{"status":429,"error":"too many requests; retry after %ds"}`, secs)
		return
	}
	next.ServeHTTP(w, r)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}
