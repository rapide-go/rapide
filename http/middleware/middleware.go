package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	n, err := r.ResponseWriter.Write(p)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Logger logs every incoming HTTP request with method, path, route pattern, status, bytes, and latency.
func Logger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			l := logger
			if l == nil {
				l = LoggerFrom(r.Context())
			}
			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"pattern", r.Pattern,
				"status", rec.status,
				"bytes", rec.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
			}
			if rec.status >= 500 {
				l.ErrorContext(r.Context(), "http request", attrs...)
			} else {
				l.InfoContext(r.Context(), "http request", attrs...)
			}
		})
	}
}

// Recover catches panics inside handlers, logs the stack trace, and responds with 500 JSON.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					l := logger
					if l == nil {
						l = LoggerFrom(r.Context())
					}
					l.ErrorContext(r.Context(), "panic recovered",
						"panic", fmt.Sprint(rec),
						"stack", string(debug.Stack()),
					)
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"status":500,"error":"internal server error"}`))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// CSRF protects against Cross-Site Request Forgery using Go 1.25+ stdlib CrossOriginProtection
// (Sec-Fetch-Site & Origin validation).
func CSRF(cop *http.CrossOriginProtection) func(http.Handler) http.Handler {
	if cop == nil {
		cop = http.NewCrossOriginProtection()
	}
	return cop.Handler
}
