package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"uuid"
)

type ctxKeyRequestID struct{}
type ctxKeyLogger struct{}

// RequestID reads or generates an X-Request-ID header (UUIDv7), echoes it on the response,
// and attaches the request ID and a request-scoped *slog.Logger to r.Context().
func RequestID(baseLogger *slog.Logger) func(http.Handler) http.Handler {
	if baseLogger == nil {
		baseLogger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-ID")
			if id == "" {
				id = uuid.NewV7().String()
			}
			w.Header().Set("X-Request-ID", id)

			ctx := context.WithValue(r.Context(), ctxKeyRequestID{}, id)
			ctx = context.WithValue(ctx, ctxKeyLogger{}, baseLogger.With("request_id", id))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequestIDFrom returns the request ID stored in ctx, if any.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeyRequestID{}).(string)
	return id
}

// LoggerFrom retrieves the request-scoped *slog.Logger from ctx, falling back to slog.Default().
func LoggerFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKeyLogger{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}
