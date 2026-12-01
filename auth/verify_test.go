package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rapide-go/rapide"
	"github.com/rapide-go/rapide/auth"
)

type verifiableUser struct {
	verified bool
}

func (u verifiableUser) HasVerifiedEmail() bool { return u.verified }

func TestEmailVerificationAndMiddleware(t *testing.T) {
	t.Parallel()

	link, err := auth.VerificationURL("https://rapide.test", 42, "Ada@Example.com", "secret-key", time.Hour)
	if err != nil {
		t.Fatalf("VerificationURL error: %v", err)
	}
	if err := auth.VerifyEmailLink(link, "ada@example.com", "secret-key"); err != nil {
		t.Fatalf("expected valid link: %v", err)
	}
	if err := auth.VerifyEmailLink(link, "other@example.com", "secret-key"); err == nil {
		t.Fatal("expected email hash mismatch error")
	}

	r := rapide.NewRouter()
	r.Get("/secret", func(w http.ResponseWriter, _ *http.Request) error {
		return rapide.Text(w, http.StatusOK, "ok")
	}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := auth.WithUser(req.Context(), verifiableUser{verified: req.URL.Query().Get("v") == "1"})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	}, auth.Verified())

	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/secret?v=0", nil))
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unverified, got %d", rec1.Code)
	}

	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/secret?v=1", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for verified, got %d", rec2.Code)
	}
}
