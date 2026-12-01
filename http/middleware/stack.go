package middleware

import (
	"log/slog"
	"net/http"
)

// WebDefaults returns Rapide's hardened default HTTP middleware stack
// (RequestID, Recover, SecurityHeaders, Logger, CORS, CrossOriginProtection CSRF).
func WebDefaults(logger *slog.Logger, extra ...func(http.Handler) http.Handler) []func(http.Handler) http.Handler {
	stack := []func(http.Handler) http.Handler{
		RequestID(logger),
		Recover(logger),
		SecurityHeaders(),
		Logger(logger),
		CORS(),
		CSRF(nil),
	}
	return append(stack, extra...)
}
