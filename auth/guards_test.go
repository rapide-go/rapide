package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rapide-go/rapide/auth"
	"github.com/rapide-go/rapide/session"
)

type testUser struct {
	ID   int
	Name string
}

func TestSessionRedirectAndResolve(t *testing.T) {
	t.Parallel()

	loader := func(_ context.Context, id any) (testUser, error) {
		return testUser{ID: id.(int), Name: "Ada"}, nil
	}

	mw := session.Middleware("rapide_session", time.Hour)(
		auth.SessionRedirect("/login", loader)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})),
	)

	// Unauthenticated browser request -> 302 redirect to /login
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login" {
		t.Fatalf("expected 302 -> /login, got %d (%q)", rec.Code, rec.Header().Get("Location"))
	}

	// Unauthenticated JSON request -> 401
	reqJSON := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	reqJSON.Header.Set("Accept", "application/json")
	recJSON := httptest.NewRecorder()
	mw.ServeHTTP(recJSON, reqJSON)
	if recJSON.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for JSON request, got %d", recJSON.Code)
	}

	// Check / Guest helpers
	ctx := t.Context()
	if auth.Check[testUser](ctx) || !auth.Guest[testUser](ctx) {
		t.Fatal("expected Guest=true and Check=false before WithUser")
	}
	ctx = auth.WithUser(ctx, testUser{ID: 1, Name: "Ada"})
	if !auth.Check[testUser](ctx) || auth.Guest[testUser](ctx) {
		t.Fatal("expected Check=true and Guest=false after WithUser")
	}
}
