package lang

import (
	"context"
	"net/http"
	"strings"
)

type ctxKeyLocale struct{}

// WithLocale stores a normalized locale in ctx.
func WithLocale(ctx context.Context, locale string) context.Context {
	return context.WithValue(ctx, ctxKeyLocale{}, normalizeLocale(locale))
}

// Locale returns the active locale stored in ctx (default "en").
func Locale(ctx context.Context) string {
	if ctx == nil {
		return "en"
	}
	if loc, ok := ctx.Value(ctxKeyLocale{}).(string); ok && loc != "" {
		return loc
	}
	return "en"
}

// Middleware detects the request locale from `?lang=`, `X-Locale`, or `Accept-Language`
// and stores it in r.Context().
func Middleware(defaultLocale string) func(http.Handler) http.Handler {
	if defaultLocale == "" {
		defaultLocale = "en"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			loc := r.URL.Query().Get("lang")
			if loc == "" {
				loc = r.Header.Get("X-Locale")
			}
			if loc == "" {
				if al := r.Header.Get("Accept-Language"); al != "" {
					first, _, _ := strings.Cut(al, ",")
					first, _, _ = strings.Cut(first, ";")
					loc = first
				}
			}
			if loc == "" {
				loc = defaultLocale
			}
			next.ServeHTTP(w, r.WithContext(WithLocale(r.Context(), loc)))
		})
	}
}

// T translates key for the locale in ctx using tr.
func (tr *Translator) T(ctx context.Context, key string, params ...map[string]any) string {
	return tr.Get(Locale(ctx), key, params...)
}
