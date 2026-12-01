package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/rapide-go/rapide"
	"github.com/rapide-go/rapide/auth"
)

type rbacUser struct {
	ID          int64
	Role        string
	Permissions []string
}

func (u rbacUser) Can(_ context.Context, perm string) bool {
	return u.Role == "admin" || slices.Contains(u.Permissions, perm)
}

func TestRequireMiddlewareAndPermissions(t *testing.T) {
	t.Parallel()

	r := rapide.NewRouter()

	// Helper middleware to inject user from test header
	withActor := func(u *rbacUser) rapide.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if u != nil {
					req = req.WithContext(auth.WithUser(req.Context(), *u))
				}
				next.ServeHTTP(w, req)
			})
		}
	}

	r.Get("/admin", func(w http.ResponseWriter, _ *http.Request) error {
		return rapide.Text(w, http.StatusOK, "admin-ok")
	}, withActor(&rbacUser{ID: 2, Role: "member"}), auth.Require(func(_ context.Context, u rbacUser) bool {
		return u.Role == "admin"
	}))

	// Member denied -> 403
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for member, got %d", rec1.Code)
	}

	// Unauthenticated -> 401
	r.Get("/anon", func(w http.ResponseWriter, _ *http.Request) error {
		return rapide.Text(w, http.StatusOK, "ok")
	}, auth.Require(func(_ context.Context, u rbacUser) bool { return true }))
	recAnon := httptest.NewRecorder()
	r.ServeHTTP(recAnon, httptest.NewRequest(http.MethodGet, "/anon", nil))
	if recAnon.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated, got %d", recAnon.Code)
	}

	// RequirePermission -> 200 when granted, 403 when missing
	r.Post("/publish", func(w http.ResponseWriter, _ *http.Request) error {
		return rapide.Text(w, http.StatusOK, "published")
	}, withActor(&rbacUser{ID: 3, Role: "editor", Permissions: []string{"posts.publish"}}), auth.RequirePermission("posts.publish"))

	recPub := httptest.NewRecorder()
	r.ServeHTTP(recPub, httptest.NewRequest(http.MethodPost, "/publish", nil))
	if recPub.Code != http.StatusOK {
		t.Fatalf("expected 200 for editor with permission, got %d", recPub.Code)
	}

	// Context helpers
	ctx := auth.WithUser(t.Context(), rbacUser{ID: 1, Role: "editor", Permissions: []string{"posts.edit"}})
	if !auth.HasPermission(ctx, "posts.edit") || auth.HasPermission(ctx, "posts.delete") {
		t.Fatal("unexpected HasPermission result")
	}
	if !auth.Can(ctx, func(_ context.Context, u rbacUser) bool { return u.ID == 1 }) {
		t.Fatal("expected auth.Can to return true")
	}
}
