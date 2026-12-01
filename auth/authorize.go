package auth

import (
	"context"
	"net/http"
)

// Authorizer is optionally implemented by authenticated principals that support
// string-based RBAC / permission checks (e.g. "posts.publish", "users.delete").
type Authorizer interface {
	Can(ctx context.Context, permission string) bool
}

// Can reports whether an authenticated user of type U is present in ctx and satisfies pred.
func Can[U any](ctx context.Context, pred func(ctx context.Context, user U) bool) bool {
	if pred == nil {
		return false
	}
	u, ok := FromContext[U](ctx)
	if !ok {
		return false
	}
	return pred(ctx, u)
}

// HasPermission reports whether the authenticated principal in ctx implements Authorizer
// and is granted permission.
func HasPermission(ctx context.Context, permission string) bool {
	if ctx == nil || permission == "" {
		return false
	}
	raw := ctx.Value(ctxKeyUser{})
	a, ok := raw.(Authorizer)
	if !ok || a == nil {
		return false
	}
	return a.Can(ctx, permission)
}

// Require returns an http.Handler middleware that extracts user U from r.Context()
// and verifies pred(r.Context(), user). Responds with 401 if unauthenticated or 403 if denied.
func Require[U any](pred func(ctx context.Context, user U) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := FromContext[U](r.Context())
			if !ok {
				writeJSONError(w, http.StatusUnauthorized, "unauthenticated")
				return
			}
			if pred == nil || !pred(r.Context(), u) {
				writeJSONError(w, http.StatusForbidden, "forbidden")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequirePermission returns an http.Handler middleware verifying that the authenticated
// principal implements Authorizer and satisfies all given permissions.
func RequirePermission(permissions ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := r.Context().Value(ctxKeyUser{})
			if raw == nil {
				writeJSONError(w, http.StatusUnauthorized, "unauthenticated")
				return
			}
			a, ok := raw.(Authorizer)
			if !ok || a == nil {
				writeJSONError(w, http.StatusForbidden, "forbidden")
				return
			}
			for _, perm := range permissions {
				if !a.Can(r.Context(), perm) {
					writeJSONError(w, http.StatusForbidden, "missing permission: "+perm)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
