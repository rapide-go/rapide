package inertia

import (
	"context"
	"net/http"

	igo "github.com/rapide-go/inertia-go"
	"github.com/rapide-go/rapide/session"
)

type ctxKeyInertia struct{}

const (
	sessionFlashKey  = "inertia.flash"
	sessionErrorsKey = "inertia.errors"
)

type writeTracker struct {
	http.ResponseWriter
	written bool
}

func (w *writeTracker) WriteHeader(code int) {
	w.written = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *writeTracker) Write(p []byte) (int, error) {
	w.written = true
	return w.ResponseWriter.Write(p)
}

func (w *writeTracker) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Middleware adapts github.com/rapide-go/inertia-go as standard http.Handler middleware.
func Middleware(cfg *igo.Config) func(http.Handler) http.Handler {
	return MiddlewareWith(cfg, nil)
}

// MiddlewareWith works like Middleware and invokes shareFn on every request so apps can
// attach shared props (e.g. auth.user, app.name) in one place.
func MiddlewareWith(cfg *igo.Config, shareFn func(r *http.Request, in *igo.Inertia)) func(http.Handler) http.Handler {
	if cfg == nil {
		cfg = igo.NewConfig()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			req := igo.WrapRequest(r)

			if igo.ApplyBefore(w, req, cfg) {
				return
			}

			in := igo.New(cfg, req)
			syncXSRFCookie(w, r)
			pullSessionState(r.Context(), in)
			if shareFn != nil {
				shareFn(r, in)
			}

			tracker := &writeTracker{ResponseWriter: w}
			ctx := context.WithValue(r.Context(), ctxKeyInertia{}, in)
			next.ServeHTTP(tracker, r.WithContext(ctx))

			igo.EnsureVary(w.Header())
			if req.IsInertia() && !tracker.written {
				in.Back(w)
			}
		})
	}
}

func syncXSRFCookie(w http.ResponseWriter, r *http.Request) {
	sess := session.FromContext(r.Context())
	if sess == nil {
		return
	}
	token := sess.CSRFToken()
	if token == "" {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "XSRF-TOKEN",
		Value:    token,
		Path:     "/",
		HttpOnly: false, // readable by Inertia / Axios
		SameSite: http.SameSiteLaxMode,
	})
}

// BackWithErrors flashes field-level validation errors into the session and redirects
// back with 303 See Other so Inertia's useForm() populates form.errors automatically.
func BackWithErrors(w http.ResponseWriter, r *http.Request, errs map[string]string) error {
	if sess := session.FromContext(r.Context()); sess != nil && len(errs) > 0 {
		req := igo.WrapRequest(r)
		if bag := req.ErrorBag(); bag != "" {
			sess.Flash(sessionErrorsKey, map[string]any{bag: errs})
		} else {
			sess.Flash(sessionErrorsKey, errs)
		}
	}
	From(r.Context()).Back(w)
	return nil
}

// Redirect issues a 303 See Other redirect (required by Inertia after POST/PUT/PATCH/DELETE).
func Redirect(w http.ResponseWriter, r *http.Request, location string) error {
	http.Redirect(w, r, location, http.StatusSeeOther)
	return nil
}

func pullSessionState(ctx context.Context, in *igo.Inertia) {
	sess := session.FromContext(ctx)
	if sess == nil {
		return
	}
	if v, ok := sess.Pull(sessionFlashKey); ok {
		if m, ok := v.(map[string]any); ok {
			for k, val := range m {
				in.Flash(k, val)
			}
		}
	}
	if errs, ok := sess.Pull(sessionErrorsKey); ok {
		in.Share("errors", igo.Always(errs))
	}
}

// FlashSession persists one-time flash data into the session so it survives a redirect.
func FlashSession(ctx context.Context, key string, value any) {
	sess := session.FromContext(ctx)
	if sess == nil {
		return
	}
	m := map[string]any{key: value}
	if prev, ok := sess.Get("_flash." + sessionFlashKey); ok {
		if existing, ok := prev.(map[string]any); ok {
			existing[key] = value
			m = existing
		}
	}
	sess.Flash(sessionFlashKey, m)
}

// From retrieves the active *igo.Inertia handle from ctx, or creates a default one.
func From(ctx context.Context) *igo.Inertia {
	if ctx != nil {
		if in, ok := ctx.Value(ctxKeyInertia{}).(*igo.Inertia); ok && in != nil {
			return in
		}
	}
	return igo.New(igo.NewConfig(), nil)
}

// Render sends an Inertia page directly.
func Render(w http.ResponseWriter, r *http.Request, component string, props igo.Props) error {
	return From(r.Context()).Render(component, props).Send(w)
}

// RenderStruct renders a strongly-typed Go struct T as an Inertia page's props.
func RenderStruct[T any](w http.ResponseWriter, r *http.Request, component string, props T) error {
	m, err := igo.StructToProps(props)
	if err != nil {
		return err
	}
	return From(r.Context()).Render(component, m).Send(w)
}
