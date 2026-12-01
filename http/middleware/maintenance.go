package middleware

import (
	"crypto/subtle"
	"net/http"
	"strconv"
	"sync"
)

const maintenanceBypassCookie = "rapide_maintenance_bypass"

// MaintenanceMode controls down/up maintenance mode with secret bypass.
type MaintenanceMode struct {
	mu         sync.RWMutex
	down       bool
	secret     string
	retryAfter int
	message    string
}

// NewMaintenanceMode creates a MaintenanceMode controller (initially up).
func NewMaintenanceMode() *MaintenanceMode {
	return &MaintenanceMode{message: "Service Unavailable"}
}

// Down puts the application into maintenance mode (503) with optional bypass secret and Retry-After seconds.
func (m *MaintenanceMode) Down(secret string, retryAfterSeconds int) {
	m.mu.Lock()
	m.down = true
	m.secret = secret
	m.retryAfter = retryAfterSeconds
	m.mu.Unlock()
}

// Up brings the application back online.
func (m *MaintenanceMode) Up() {
	m.mu.Lock()
	m.down = false
	m.secret = ""
	m.retryAfter = 0
	m.mu.Unlock()
}

// IsDown reports whether maintenance mode is currently active.
func (m *MaintenanceMode) IsDown() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.down
}

// Middleware intercepts requests with 503 Service Unavailable while Down(),
// allowing access via `X-Maintenance-Bypass: <secret>`, `?secret=<secret>`, or bypass cookie.
func (m *MaintenanceMode) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m.mu.RLock()
			down := m.down
			secret := m.secret
			retry := m.retryAfter
			msg := m.message
			m.mu.RUnlock()

			if !down {
				next.ServeHTTP(w, r)
				return
			}

			if secret != "" {
				if q := r.URL.Query().Get("secret"); q != "" && subtle.ConstantTimeCompare([]byte(q), []byte(secret)) == 1 {
					http.SetCookie(w, &http.Cookie{
						Name:     maintenanceBypassCookie,
						Value:    secret,
						Path:     "/",
						HttpOnly: true,
						SameSite: http.SameSiteLaxMode,
					})
					next.ServeHTTP(w, r)
					return
				}
				if hdr := r.Header.Get("X-Maintenance-Bypass"); hdr != "" && subtle.ConstantTimeCompare([]byte(hdr), []byte(secret)) == 1 {
					next.ServeHTTP(w, r)
					return
				}
				if ck, err := r.Cookie(maintenanceBypassCookie); err == nil && subtle.ConstantTimeCompare([]byte(ck.Value), []byte(secret)) == 1 {
					next.ServeHTTP(w, r)
					return
				}
			}

			if retry > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retry))
			}
			http.Error(w, msg, http.StatusServiceUnavailable)
		})
	}
}
