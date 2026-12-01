package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rapide-go/rapide/session"
)

const sessionUserIDKey = "rapide.auth.user_id"

// Login regenerates the session ID (preventing session fixation) and stores userID.
func Login(ctx context.Context, userID any) error {
	sess := session.FromContext(ctx)
	if sess == nil {
		return errors.New("auth: session middleware is required for Login")
	}
	sess.Regenerate()
	sess.Set(sessionUserIDKey, userID)
	return nil
}

// Logout invalidates the active session and rotates its ID.
func Logout(ctx context.Context) {
	if sess := session.FromContext(ctx); sess != nil {
		sess.Invalidate()
	}
}

// SessionUserID returns the raw user ID stored in the active session, if any.
func SessionUserID(ctx context.Context) (any, bool) {
	sess := session.FromContext(ctx)
	if sess == nil {
		return nil, false
	}
	id, ok := sess.Get(sessionUserIDKey)
	if !ok || id == nil {
		return nil, false
	}
	return id, true
}

// ResolveSession returns the authenticated user U from ctx or loads it from the session via loader.
func ResolveSession[U any](ctx context.Context, loader func(ctx context.Context, userID any) (U, error)) (U, context.Context, bool) {
	if u, ok := FromContext[U](ctx); ok {
		return u, ctx, true
	}
	var zero U
	id, ok := SessionUserID(ctx)
	if !ok {
		return zero, ctx, false
	}
	user, err := loader(ctx, id)
	if err != nil {
		return zero, ctx, false
	}
	return user, WithUser(ctx, user), true
}

// Session creates a stateful web authentication middleware backed by session.
func Session[U any](loader func(ctx context.Context, userID any) (U, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if session.FromContext(r.Context()) == nil {
				writeJSONError(w, http.StatusUnauthorized, "session required")
				return
			}
			_, nextCtx, ok := ResolveSession(r.Context(), loader)
			if !ok {
				writeJSONError(w, http.StatusUnauthorized, "unauthenticated")
				return
			}
			next.ServeHTTP(w, r.WithContext(nextCtx))
		})
	}
}

// SessionRedirect enforces stateful session auth, redirecting unauthenticated browser requests
// to loginURL (or returning 401 when the client expects JSON).
func SessionRedirect[U any](loginURL string, loader func(ctx context.Context, userID any) (U, error)) func(http.Handler) http.Handler {
	if loginURL == "" {
		loginURL = "/login"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, nextCtx, ok := ResolveSession(r.Context(), loader)
			if !ok {
				if wantsJSON(r) {
					writeJSONError(w, http.StatusUnauthorized, "unauthenticated")
					return
				}
				http.Redirect(w, r, loginURL, http.StatusFound)
				return
			}
			next.ServeHTTP(w, r.WithContext(nextCtx))
		})
	}
}

// APIKey creates a middleware that authenticates requests via an API key header (e.g. "X-API-Key").
func APIKey[U any](headerName string, resolver func(ctx context.Context, apiKey string) (U, error)) func(http.Handler) http.Handler {
	if headerName == "" {
		headerName = "X-API-Key"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get(headerName)
			if key == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing API key")
				return
			}
			principal, err := resolver(r.Context(), key)
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid API key")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), principal)))
		})
	}
}

func wantsJSON(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/json") || r.Header.Get("X-Inertia") == "true"
}
