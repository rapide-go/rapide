# Rapide

**Idiomatic Go 1.27. Batteries Included. Single Binary.**

Rapide is a cohesive, zero-dependency Go 1.27 web framework built directly on `net/http`, `context.Context`, explicit dependency injection, and Go 1.27 generic receiver methods.

Deploy an entire web application — `ServeMux` routing, graceful server lifecycle, `database.DB` generics (with optional `sqlc` support), SQL-backed queues, task scheduler, sessions, Sanctum API tokens, Socialite OAuth2, real-time Live Inertia props, TypeScript route/type codegen, OpenAPI 3.1 docs, and SSE broadcasting — as **one compiled binary** with zero external infrastructure required.

---

## Installation

```bash
go get github.com/rapide-go/rapide@latest
```

Or install the CLI:

```bash
go install github.com/rapide-go/rapide/cmd/rapide@latest
```

---

## Quick Taste

```go
// app/http/handlers/posts.go
type Posts struct {
	DB    *database.DB
	Cache *cache.Cache
}

type CreatePostRequest struct {
	Title string `json:"title" validate:"required,min=3,max=140"`
	Body  string `json:"body" validate:"required,min=10"`
}

func (h *Posts) Index(w http.ResponseWriter, r *http.Request) error {
	posts, err := h.DB.All[models.Post](r.Context(),
		`SELECT id, title, slug, body, created_at FROM posts WHERE deleted_at IS NULL ORDER BY created_at DESC`,
	)
	if err != nil {
		return err
	}
	return rapide.JSON(w, http.StatusOK, posts)
}

func (h *Posts) Store(ctx context.Context, in CreatePostRequest) (models.Post, error) {
	if err := validation.Validate(&in); err != nil {
		return models.Post{}, err
	}

	post, err := h.DB.One[models.Post](ctx,
		`INSERT INTO posts (title, slug, body) VALUES (?, ?, ?) RETURNING *`,
		in.Title, str.Slug(in.Title), in.Body,
	)
	if err != nil {
		return models.Post{}, err
	}

	_ = h.Cache.Delete(ctx, "posts:all")
	return post, nil
}

// routes/routes.go
func Register(r *rapide.Router, d Deps) {
	posts := &handlers.Posts{DB: d.DB, Cache: d.Cache}

	r.Group("/api", func(api *rapide.Router) {
		api.Use(middleware.Throttle(60, time.Minute))
		api.Get("/posts", posts.Index).Name("posts.index")
		rapide.RegisterJSON(api, http.MethodPost, "/posts", posts.Store).Name("posts.store")
	})
}
```

---

## Minimal Bootstrap

```go
logger, closer, _ := applog.New(cfg.Log)
db, _ := database.Open(ctx, cfg.DB)

r := rapide.NewRouter(rapide.WithRouterLogger(logger))
r.Use(middleware.WebDefaults(logger)...)

routes.Register(r, routes.Deps{DB: db, Cache: cache.New(cache.NewMemory())})

srv := rapide.NewServer(cfg.Server, r,
	rapide.WithLogger(logger),
	rapide.WithCleanup("db", db.Close),
)
log.Fatal(srv.RunUntilSignal())
```

---

## Highlights

- **Zero External Dependencies** — 100% Go 1.27 standard library in core (`CGO_ENABLED=0` single-binary deploys).
- **Modern Go 1.27 Stdlib** — `net/http.ServeMux` routing, standard `func(http.Handler) http.Handler` middleware, `encoding/json/v2`, `uuid.NewV7()`, `slog.NewMultiHandler`, `http.NewCrossOriginProtection()` CSRF, `os.Root` confined storage, and `iter.Seq2` streaming.
- **Database Generics + Optional `sqlc`** — `db.All[T]`, `db.One[T]`, `db.Iter[T]`, and `db.Tx`; `*database.DB` and `*database.Tx` implement `sqlc`'s `DBTX` interface directly.
- **Type-Safe Go → TypeScript Codegen (`http/typegen/`)** — Generates `types.ts`, `routes.ts`, and `live.ts` straight from your Go routes and structs.
- **Real-Time Live Inertia Props (`/_inertia/live`)** — `inertia.NotifyLive` triggers targeted browser partial reloads over native SSE (no WebSockets, no Redis).
- **Role & Permission Authorization (`auth.Require`, `auth.Authorizer`)** — Compile-time checked domain methods and `http.Handler` middleware with zero global state.
