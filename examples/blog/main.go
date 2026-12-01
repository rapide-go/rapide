package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/rapide-go/rapide"
	"github.com/rapide-go/rapide/cache"
	"github.com/rapide-go/rapide/config"
	"github.com/rapide-go/rapide/http/middleware"
	"github.com/rapide-go/rapide/queue"
	"github.com/rapide-go/rapide/validation"
)

type AppConfig struct {
	Name   string `env:"APP_NAME" default:"Rapide Blog"`
	Server rapide.ServerConfig
}

type Post struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type CreatePostRequest struct {
	Title string `json:"title" validate:"required,min=3,max=140"`
	Body  string `json:"body" validate:"required,min=10"`
}

type blogHandler struct {
	mu     sync.RWMutex
	posts  []Post
	nextID int64
	cache  *cache.Cache
	jobs   *queue.Pool
	logger *slog.Logger
}

func (h *blogHandler) list(w http.ResponseWriter, r *http.Request) error {
	posts, err := h.cache.Remember[[]Post](r.Context(), "posts:all", 10*time.Second, func(_ context.Context) ([]Post, error) {
		h.mu.RLock()
		defer h.mu.RUnlock()
		cp := make([]Post, len(h.posts))
		copy(cp, h.posts)
		return cp, nil
	})
	if err != nil {
		return err
	}
	return rapide.JSON(w, http.StatusOK, posts)
}

func (h *blogHandler) create(w http.ResponseWriter, r *http.Request) error {
	req, err := rapide.DecodeJSON[CreatePostRequest](r)
	if err != nil {
		return err
	}
	if err := validation.Validate(&req); err != nil {
		if verrs, ok := err.(validation.Errors); ok {
			flat := make(map[string]string, len(verrs))
			for k, v := range verrs {
				if len(v) > 0 {
					flat[k] = v[0]
				}
			}
			return rapide.ValidationError(flat)
		}
		return err
	}

	h.mu.Lock()
	post := Post{
		ID:        h.nextID,
		Title:     req.Title,
		Body:      req.Body,
		CreatedAt: time.Now().UTC(),
	}
	h.nextID++
	h.posts = append(h.posts, post)
	h.mu.Unlock()

	_ = h.cache.Delete(r.Context(), "posts:all")
	_ = h.jobs.Push(queue.JobFunc(func(ctx context.Context) error {
		h.logger.InfoContext(ctx, "notifying subscribers", "post_id", post.ID, "title", post.Title)
		return nil
	}))

	return rapide.JSON(w, http.StatusCreated, post)
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load[AppConfig](config.WithEnvFile(".env"))
	if err != nil {
		logger.Error("config load failed", "error", err)
		os.Exit(1)
	}

	pool := queue.NewPool(2, 64)
	h := &blogHandler{
		nextID: 1,
		cache:  cache.New(cache.NewMemory()),
		jobs:   pool,
		logger: logger,
	}

	r := rapide.NewRouter(rapide.WithRouterLogger(logger))
	r.Use(middleware.WebDefaults(logger)...)
	r.Get("/{$}", func(w http.ResponseWriter, _ *http.Request) error {
		return rapide.Text(w, http.StatusOK, fmt.Sprintf("Welcome to %s", cfg.Name))
	})
	r.Get("/posts", h.list).Name("posts.index")
	r.Post("/posts", h.create).Name("posts.store")

	srv := rapide.NewServer(cfg.Server, r,
		rapide.WithLogger(logger),
		rapide.WithBackground("queue", func(ctx context.Context) error {
			pool.Start(ctx)
			<-ctx.Done()
			return pool.Stop(context.Background())
		}),
	)

	if err := srv.RunUntilSignal(); err != nil {
		logger.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}
