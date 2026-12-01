package auth

import (
	"context"
	"net/http"

	"github.com/rapide-go/rapide/auth/jwt"
)

// JWT returns a stateless Bearer authentication middleware that verifies an HS256 JWT
// into typed claims C and stores it in r.Context().
func JWT[C any](secret string) func(http.Handler) http.Handler {
	return Bearer(func(_ context.Context, token string) (C, error) {
		return jwt.Verify[C](token, secret)
	})
}
