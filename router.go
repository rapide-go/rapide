package rapide

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

// HandlerFunc is an idiomatic net/http handler that returns an error.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Middleware is the standard Go HTTP middleware signature.
type Middleware = func(http.Handler) http.Handler

// RouteInfo describes a registered route for inspection, OpenAPI, and TypeGen.
type RouteInfo struct {
	Method  string
	Path    string
	Name    string
	InType  reflect.Type
	OutType reflect.Type
}

// RouterOption configures a Router.
type RouterOption func(*Router)

// WithErrorHandler sets a custom ErrorHandler on the Router.
func WithErrorHandler(fn ErrorHandler) RouterOption {
	return func(r *Router) {
		if fn != nil {
			r.errorHandler = fn
		}
	}
}

// WithRouterLogger sets the logger used by the default error handler.
func WithRouterLogger(logger *slog.Logger) RouterOption {
	return func(r *Router) {
		r.errorHandler = DefaultErrorHandler(logger)
	}
}

// Router wraps Go's net/http.ServeMux with route groups, standard http.Handler middleware,
// error-returning handlers, and named-route URL generation.
type Router struct {
	mux          *http.ServeMux
	prefix       string
	middlewares  []Middleware
	errorHandler ErrorHandler
	routes       *[]*RouteInfo
	named        map[string]*RouteInfo
}

// NewRouter creates a root Router backed by Go's enhanced net/http.ServeMux.
func NewRouter(opts ...RouterOption) *Router {
	routes := make([]*RouteInfo, 0, 32)
	r := &Router{
		mux:          http.NewServeMux(),
		errorHandler: DefaultErrorHandler(nil),
		routes:       &routes,
		named:        make(map[string]*RouteInfo),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mux.ServeHTTP(w, req)
}

// Use appends standard http.Handler middleware to this router or group.
func (r *Router) Use(mw ...Middleware) *Router {
	r.middlewares = append(r.middlewares, mw...)
	return r
}

// Group creates a sub-router sharing the same ServeMux with an added URL prefix and middleware.
func (r *Router) Group(prefix string, fn func(g *Router), mw ...Middleware) {
	combined := make([]Middleware, 0, len(r.middlewares)+len(mw))
	combined = append(combined, r.middlewares...)
	combined = append(combined, mw...)

	sub := &Router{
		mux:          r.mux,
		prefix:       joinPath(r.prefix, prefix),
		middlewares:  combined,
		errorHandler: r.errorHandler,
		routes:       r.routes,
		named:        r.named,
	}
	fn(sub)
}

// Route represents a registered route that can be named.
type Route struct {
	info  *RouteInfo
	named map[string]*RouteInfo
}

// Name assigns a lookup name to the route for reverse URL generation.
func (rt *Route) Name(name string) *Route {
	rt.info.Name = name
	rt.named[name] = rt.info
	return rt
}

// Types attaches request/response Go types to the route for OpenAPI and TypeGen.
func (rt *Route) Types(inType, outType reflect.Type) *Route {
	rt.info.InType = inType
	rt.info.OutType = outType
	return rt
}

// RegisterJSON registers a typed JSON handler on r, recording Req and Res types on RouteInfo.
func RegisterJSON[Req, Res any](r *Router, method, path string, fn func(context.Context, Req) (Res, error), mw ...Middleware) *Route {
	rt := r.Handle(method, path, HandleJSON(fn), mw...)
	return rt.Types(reflect.TypeFor[Req](), reflect.TypeFor[Res]())
}

// Handle registers a HandlerFunc for a Go 1.22+ ServeMux pattern (e.g. "GET /posts/{slug}").
func (r *Router) Handle(method, path string, h HandlerFunc, mw ...Middleware) *Route {
	fullPath := joinPath(r.prefix, path)
	pattern := fullPath
	if method != "" {
		pattern = method + " " + fullPath
	}

	base := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := h(w, req); err != nil {
			r.errorHandler(w, req, err)
		}
	})

	wrapped := chainMiddleware(base, r.middlewares, mw)
	r.mux.Handle(pattern, wrapped)

	info := &RouteInfo{Method: method, Path: fullPath}
	*r.routes = append(*r.routes, info)
	return &Route{info: info, named: r.named}
}

// HandleHTTP mounts any standard http.Handler at method + path.
func (r *Router) HandleHTTP(method, path string, h http.Handler, mw ...Middleware) *Route {
	fullPath := joinPath(r.prefix, path)
	pattern := fullPath
	if method != "" {
		pattern = method + " " + fullPath
	}
	wrapped := chainMiddleware(h, r.middlewares, mw)
	r.mux.Handle(pattern, wrapped)

	info := &RouteInfo{Method: method, Path: fullPath}
	*r.routes = append(*r.routes, info)
	return &Route{info: info, named: r.named}
}

func (r *Router) Get(path string, h HandlerFunc, mw ...Middleware) *Route {
	return r.Handle(http.MethodGet, path, h, mw...)
}

func (r *Router) Post(path string, h HandlerFunc, mw ...Middleware) *Route {
	return r.Handle(http.MethodPost, path, h, mw...)
}

func (r *Router) Put(path string, h HandlerFunc, mw ...Middleware) *Route {
	return r.Handle(http.MethodPut, path, h, mw...)
}

func (r *Router) Patch(path string, h HandlerFunc, mw ...Middleware) *Route {
	return r.Handle(http.MethodPatch, path, h, mw...)
}

func (r *Router) Delete(path string, h HandlerFunc, mw ...Middleware) *Route {
	return r.Handle(http.MethodDelete, path, h, mw...)
}

// Static serves files from fsys under prefix (e.g. "/assets/").
func (r *Router) Static(prefix string, fsys fs.FS) {
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	full := joinPath(r.prefix, prefix)
	if !strings.HasSuffix(full, "/") {
		full += "/"
	}
	r.mux.Handle("GET "+full, http.StripPrefix(full, http.FileServerFS(fsys)))
}

// Routes returns a copy of all registered routes.
func (r *Router) Routes() []RouteInfo {
	out := make([]RouteInfo, len(*r.routes))
	for i, rt := range *r.routes {
		out[i] = *rt
	}
	return out
}

// URL builds a path for a named route, substituting key/value pairs (e.g. r.URL("blog.show", "slug", "hi")).
func (r *Router) URL(name string, pairs ...string) (string, bool) {
	rt, ok := r.named[name]
	if !ok {
		return "", false
	}
	p := strings.TrimSuffix(rt.Path, "{$}")
	for i := 0; i+1 < len(pairs); i += 2 {
		p = strings.ReplaceAll(p, "{"+pairs[i]+"}", url.PathEscape(pairs[i+1]))
	}
	return p, true
}

// HandleJSON wraps a pure typed function into a HandlerFunc that decodes JSON Req,
// calls fn(r.Context(), req), and encodes Res as 200 JSON.
func HandleJSON[Req, Res any](fn func(context.Context, Req) (Res, error)) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		req, err := DecodeJSON[Req](r)
		if err != nil {
			return err
		}
		res, err := fn(r.Context(), req)
		if err != nil {
			return err
		}
		return JSON(w, http.StatusOK, res)
	}
}

func chainMiddleware(h http.Handler, groupMW, routeMW []Middleware) http.Handler {
	for i := len(routeMW) - 1; i >= 0; i-- {
		if routeMW[i] != nil {
			h = routeMW[i](h)
		}
	}
	for i := len(groupMW) - 1; i >= 0; i-- {
		if groupMW[i] != nil {
			h = groupMW[i](h)
		}
	}
	return h
}

func joinPath(prefix, path string) string {
	if prefix == "" {
		if path == "" {
			return "/"
		}
		return path
	}
	p := strings.TrimRight(prefix, "/")
	if path == "" || path == "/" {
		return p + "/"
	}
	if path == "/{$}" {
		return p + "/{$}"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return p + path
}
