package auth

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

type ctxKeyUser struct{}

// TokenResolver validates a bearer token and returns the authenticated user value of type U.
type TokenResolver[U any] func(ctx context.Context, token string) (U, error)

// WithUser attaches an authenticated user to a context.Context.
func WithUser(parent context.Context, user any) context.Context {
	return context.WithValue(parent, ctxKeyUser{}, user)
}

// FromContext retrieves the authenticated user of type U from ctx.
func FromContext[U any](ctx context.Context) (U, bool) {
	var zero U
	if ctx == nil {
		return zero, false
	}
	raw := ctx.Value(ctxKeyUser{})
	if raw == nil {
		return zero, false
	}
	u, ok := raw.(U)
	return u, ok
}

// Check reports whether an authenticated user of type U is present in ctx.
func Check[U any](ctx context.Context) bool {
	_, ok := FromContext[U](ctx)
	return ok
}

// Guest reports whether no authenticated user of type U is present in ctx.
func Guest[U any](ctx context.Context) bool {
	return !Check[U](ctx)
}

// Bearer creates an http.Handler middleware that extracts `Authorization: Bearer <token>`,
// resolves it via resolver, and stores the typed user U in r.Context().
func Bearer[U any](resolver TokenResolver[U]) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")
			token, ok := strings.CutPrefix(header, "Bearer ")
			if !ok || strings.TrimSpace(token) == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}

			user, err := resolver(r.Context(), strings.TrimSpace(token))
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid token")
				return
			}

			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
		})
	}
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"status":` + strconv.Itoa(status) + `,"error":` + strconv.Quote(msg) + `}`))
}
