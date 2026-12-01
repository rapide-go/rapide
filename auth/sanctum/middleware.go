package sanctum

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/rapide-go/rapide/auth"
)

type ctxKeyToken struct{}

// Middleware authenticates `Authorization: Bearer <token>` requests via Manager,
// loads typed user U, and attaches both U and *AccessToken to r.Context().
func Middleware[U any](m *Manager, loader func(ctx context.Context, userID string) (U, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hdr := r.Header.Get("Authorization")
			raw, ok := strings.CutPrefix(hdr, "Bearer ")
			if !ok || strings.TrimSpace(raw) == "" {
				writeError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}
			tok, err := m.Verify(r.Context(), raw)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid or expired token")
				return
			}
			user, err := loader(r.Context(), tok.UserID)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "unauthenticated")
				return
			}
			ctx := auth.WithUser(r.Context(), user)
			ctx = context.WithValue(ctx, ctxKeyToken{}, tok)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// TokenFromContext returns the authenticated *AccessToken from ctx.
func TokenFromContext(ctx context.Context) *AccessToken {
	if ctx == nil {
		return nil
	}
	tok, _ := ctx.Value(ctxKeyToken{}).(*AccessToken)
	return tok
}

// TokenCan reports whether the request's Sanctum token has ability.
func TokenCan(ctx context.Context, ability string) bool {
	return TokenFromContext(ctx).Can(ability)
}

// RequireAbility rejects requests whose Sanctum token lacks any of the given abilities.
func RequireAbility(abilities ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tok := TokenFromContext(r.Context())
			for _, ab := range abilities {
				if !tok.Can(ab) {
					writeError(w, http.StatusForbidden, "token missing ability: "+ab)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"status":` + strconv.Itoa(status) + `,"error":` + strconv.Quote(msg) + `}`))
}
