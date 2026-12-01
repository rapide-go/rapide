package rapide_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/rapide-go/rapide"
)

func TestRouterGroupsParamsAndErrors(t *testing.T) {
	t.Parallel()

	r := rapide.NewRouter()
	var order []string

	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			order = append(order, "root")
			next.ServeHTTP(w, req)
		})
	})

	r.Group("/api", func(g *rapide.Router) {
		g.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				order = append(order, "api")
				next.ServeHTTP(w, req)
			})
		})

		g.Get("/posts/{id}", func(w http.ResponseWriter, req *http.Request) error {
			id, err := rapide.ParamInt(req, "id")
			if err != nil {
				return err
			}
			return rapide.JSON(w, http.StatusOK, map[string]int{"id": id})
		}).Name("posts.show")
	})

	// Named route URL generation
	u, ok := r.URL("posts.show", "id", "42")
	if !ok || u != "/api/posts/42" {
		t.Fatalf("unexpected URL: %q (ok=%v)", u, ok)
	}

	// Valid request
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/posts/42", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !slices.Equal(order, []string{"root", "api"}) {
		t.Fatalf("unexpected middleware order: %v", order)
	}

	// Invalid int param -> 400 HTTPError
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/posts/abc", nil))
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec2.Code)
	}
}

func TestHandleJSONStrictV2(t *testing.T) {
	t.Parallel()

	type createReq struct {
		Title string `json:"title"`
	}
	type createRes struct {
		OK    bool   `json:"ok"`
		Title string `json:"title"`
	}

	r := rapide.NewRouter()
	r.Post("/items", rapide.HandleJSON(func(_ context.Context, req createReq) (createRes, error) {
		if req.Title == "" {
			return createRes{}, rapide.ValidationError(map[string]string{"title": "required"})
		}
		return createRes{OK: true, Title: req.Title}, nil
	}))

	// Valid payload
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/items", bytes.NewBufferString(`{"title":"hello"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Unknown member rejected by json/v2
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, httptest.NewRequest(http.MethodPost, "/items", bytes.NewBufferString(`{"title":"hi","extra":1}`)))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown JSON member, got %d", recBad.Code)
	}

	// Validation error -> 422
	recVal := httptest.NewRecorder()
	r.ServeHTTP(recVal, httptest.NewRequest(http.MethodPost, "/items", bytes.NewBufferString(`{"title":""}`)))
	if recVal.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", recVal.Code)
	}
}

func TestServerLifecycleAndCleanupOrder(t *testing.T) {
	t.Parallel()

	var events []string
	workerStarted := make(chan struct{})

	srv := rapide.NewServer(
		rapide.ServerConfig{Addr: "127.0.0.1:0", ShutdownTimeout: 2 * time.Second},
		rapide.NewRouter(),
		rapide.WithBackground("worker", func(ctx context.Context) error {
			close(workerStarted)
			<-ctx.Done()
			events = append(events, "worker_stopped")
			return ctx.Err()
		}),
		rapide.WithCleanup("first", func() error {
			events = append(events, "cleanup_first")
			return nil
		}),
		rapide.WithCleanup("second", func() error {
			events = append(events, "cleanup_second")
			return nil
		}),
	)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- srv.Run(ctx)
	}()

	<-workerStarted
	cancel()

	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected server error: %v", err)
	}

	want := []string{"worker_stopped", "cleanup_second", "cleanup_first"}
	if !slices.Equal(events, want) {
		t.Fatalf("expected lifecycle order %v, got %v", want, events)
	}
}
