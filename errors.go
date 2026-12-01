package rapide

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

// Common sentinel HTTP errors.
var (
	ErrBadRequest   = &HTTPError{Status: http.StatusBadRequest, Message: "bad request"}
	ErrUnauthorized = &HTTPError{Status: http.StatusUnauthorized, Message: "unauthorized"}
	ErrForbidden    = &HTTPError{Status: http.StatusForbidden, Message: "forbidden"}
	ErrNotFound     = &HTTPError{Status: http.StatusNotFound, Message: "not found"}
)

// HTTPError represents an HTTP-level error with a status code, message, and optional field errors.
type HTTPError struct {
	Status  int               `json:"status"`
	Message string            `json:"error"`
	Code    string            `json:"code,omitempty"`
	Fields  map[string]string `json:"fields,omitempty"`
	Err     error             `json:"-"`
}

func (e *HTTPError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("http %d: %s: %v", e.Status, e.Message, e.Err)
	}
	return fmt.Sprintf("http %d: %s", e.Status, e.Message)
}

func (e *HTTPError) Unwrap() error {
	return e.Err
}

// Abort creates an HTTPError with the given HTTP status and message.
func Abort(status int, message string) *HTTPError {
	if message == "" {
		message = http.StatusText(status)
	}
	return &HTTPError{Status: status, Message: message}
}

// WrapError wraps an underlying error with an HTTP status code and public message.
func WrapError(status int, message string, err error) *HTTPError {
	return &HTTPError{Status: status, Message: message, Err: err}
}

// ValidationError creates a 422 Unprocessable Entity error with field-level messages.
func ValidationError(fields map[string]string) *HTTPError {
	return &HTTPError{
		Status:  http.StatusUnprocessableEntity,
		Message: "validation failed",
		Code:    "validation_error",
		Fields:  fields,
	}
}

// ErrorHandler writes an error returned by a HandlerFunc to the HTTP response.
type ErrorHandler func(w http.ResponseWriter, r *http.Request, err error)

// DefaultErrorHandler maps *HTTPError (via errors.As) to structured JSON responses
// and logs 5xx errors using logger (if non-nil).
func DefaultErrorHandler(logger *slog.Logger) ErrorHandler {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		var httpErr *HTTPError
		if !errors.As(err, &httpErr) {
			httpErr = &HTTPError{
				Status:  http.StatusInternalServerError,
				Message: "internal server error",
				Err:     err,
			}
		}

		if httpErr.Status >= 500 && logger != nil {
			logger.ErrorContext(r.Context(), "http handler error",
				"method", r.Method,
				"path", r.URL.Path,
				"status", httpErr.Status,
				"error", err,
			)
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(httpErr.Status)
		_ = json.MarshalWrite(w, httpErr)
	}
}
