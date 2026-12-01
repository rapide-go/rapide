package rapide

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const defaultMaxBodyBytes int64 = 1 << 20 // 1 MiB

// DecodeJSON reads and decodes a JSON request body into T using Go 1.27's encoding/json/v2.
// Rejects unknown object members by default and caps body reads at 1 MiB.
func DecodeJSON[T any](r *http.Request, opts ...json.Options) (T, error) {
	var out T
	if r.Body == nil {
		return out, Abort(http.StatusBadRequest, "empty request body")
	}

	limited := io.LimitReader(r.Body, defaultMaxBodyBytes+1)
	allOpts := append([]json.Options{json.RejectUnknownMembers(true)}, opts...)
	if err := json.UnmarshalRead(limited, &out, allOpts...); err != nil {
		return out, WrapError(http.StatusBadRequest, "invalid JSON payload", err)
	}
	return out, nil
}

// JSON writes v as a JSON response with the given HTTP status code.
func JSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.MarshalWrite(w, v)
}

// Text writes a plain text response with the given HTTP status code.
func Text(w http.ResponseWriter, status int, s string) error {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, err := io.WriteString(w, s)
	return err
}

// HTML writes an HTML response with the given HTTP status code.
func HTML(w http.ResponseWriter, status int, html string) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := io.WriteString(w, html)
	return err
}

// NoContent writes a 204 No Content response.
func NoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Redirect sends an HTTP redirect (defaults to 302 Found).
func Redirect(w http.ResponseWriter, r *http.Request, url string, status ...int) error {
	code := http.StatusFound
	if len(status) > 0 && status[0] >= 300 && status[0] < 400 {
		code = status[0]
	}
	http.Redirect(w, r, url, code)
	return nil
}

// Param returns a Go 1.22+ ServeMux path parameter.
func Param(r *http.Request, name string) string {
	return r.PathValue(name)
}

// ParamInt parses a path parameter as an int, returning a 400 HTTPError if invalid.
func ParamInt(r *http.Request, name string) (int, error) {
	raw := r.PathValue(name)
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, Abort(http.StatusBadRequest, fmt.Sprintf("invalid path parameter %q", name))
	}
	return n, nil
}

// ParamInt64 parses a path parameter as an int64, returning a 400 HTTPError if invalid.
func ParamInt64(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, Abort(http.StatusBadRequest, fmt.Sprintf("invalid path parameter %q", name))
	}
	return n, nil
}

// Query returns a URL query parameter or an optional fallback.
func Query(r *http.Request, name string, fallback ...string) string {
	if v := r.URL.Query().Get(name); v != "" {
		return v
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return ""
}

// QueryInt parses a URL query parameter as an int or returns fallback (default 0).
func QueryInt(r *http.Request, name string, fallback ...int) int {
	if raw := r.URL.Query().Get(name); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			return n
		}
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return 0
}

// QueryBool parses a URL query parameter as a bool ("1", "true", "yes", "on").
func QueryBool(r *http.Request, name string, fallback ...bool) bool {
	switch strings.TrimSpace(strings.ToLower(r.URL.Query().Get(name))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		if len(fallback) > 0 {
			return fallback[0]
		}
		return false
	}
}
