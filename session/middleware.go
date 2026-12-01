package session

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"time"
)

// Config holds HTTP session settings.
type Config struct {
	Cookie   string        `env:"SESSION_COOKIE" default:"rapide_session"`
	Lifetime time.Duration `env:"SESSION_LIFETIME" default:"2h"`
}

// Middleware attaches a cookie-backed in-memory Session with TTL expiration.
func Middleware(cookieName string, ttl time.Duration) func(http.Handler) http.Handler {
	return MiddlewareWithStore(cookieName, ttl, NewMemoryStore())
}

// MiddlewareWithStore attaches a Store-backed Session to r.Context(),
// persisting mutations automatically when the handler completes.
func MiddlewareWithStore(cookieName string, ttl time.Duration, store Store) func(http.Handler) http.Handler {
	if cookieName == "" {
		cookieName = "rapide_session"
	}
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	if store == nil {
		store = NewMemoryStore()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqCtx := r.Context()
			var sess *Session
			isNew := false

			if ck, err := r.Cookie(cookieName); err == nil && ck.Value != "" {
				if data, exp, ok, lerr := store.Load(reqCtx, ck.Value); lerr == nil && ok {
					sess = &Session{ID: ck.Value, data: data, expiresAt: exp}
					sess.touch(ttl)
				}
			}

			if sess == nil {
				sess = newSession(randomHex(32), ttl)
				isNew = true
			}

			setSessionCookie := func(id string) {
				isHTTPS := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
				http.SetCookie(w, &http.Cookie{
					Name:     cookieName,
					Value:    id,
					Path:     "/",
					HttpOnly: true,
					Secure:   isHTTPS,
					SameSite: http.SameSiteLaxMode,
					MaxAge:   int(ttl.Seconds()),
				})
			}

			sess.onRotate = setSessionCookie
			if isNew {
				setSessionCookie(sess.ID)
			}

			next.ServeHTTP(w, r.WithContext(WithContext(reqCtx, sess)))

			if oldID, _, rotated := sess.takeRotation(); rotated {
				_ = store.Delete(reqCtx, oldID)
			}

			data, exp := sess.snapshot()
			_ = store.Save(reqCtx, sess.ID, data, exp)
		})
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = io.ReadFull(rand.Reader, b)
	return hex.EncodeToString(b)
}
