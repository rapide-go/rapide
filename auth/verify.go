package auth

import (
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	crypt "github.com/rapide-go/rapide/encryption"
)

// Verifiable is implemented by user models supporting email verification.
type Verifiable interface {
	HasVerifiedEmail() bool
}

// EmailHash returns the deterministic SHA-1 hash of a normalized email address.
func EmailHash(email string) string {
	sum := sha1.Sum([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])
}

// VerificationURL builds a temporary signed email verification URL for userID + email.
func VerificationURL(baseURL string, userID any, email, secret string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	raw := fmt.Sprintf("%s/email/verify/%v/%s", strings.TrimRight(baseURL, "/"), userID, EmailHash(email))
	return crypt.SignURL(raw, secret, ttl)
}

// VerifyEmailLink validates both the signed URL signature/expiration and the expected email hash.
func VerifyEmailLink(rawURL, expectedEmail, secret string) error {
	if err := crypt.VerifyURL(rawURL, secret); err != nil {
		return err
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 1 {
		return errors.New("auth: invalid verification path")
	}
	gotHash := parts[len(parts)-1]
	wantHash := EmailHash(expectedEmail)
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(wantHash)) != 1 {
		return errors.New("auth: verification email hash mismatch")
	}
	return nil
}

// Verified creates a middleware ensuring the authenticated user implements Verifiable
// and has verified their email.
func Verified() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := r.Context().Value(ctxKeyUser{})
			if raw == nil {
				writeJSONError(w, http.StatusUnauthorized, "unauthenticated")
				return
			}
			u, ok := raw.(Verifiable)
			if !ok || !u.HasVerifiedEmail() {
				writeJSONError(w, http.StatusForbidden, "email address is not verified")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
