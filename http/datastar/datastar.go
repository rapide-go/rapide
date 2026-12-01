package datastar

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"github.com/rapide-go/rapide"
	"github.com/rapide-go/rapide/http/html"
	"github.com/rapide-go/rapide/validation"
)

// ReadSignals decodes Datastar reactive signals into a typed struct T
// (from the `datastar` query parameter on GET/DELETE, or JSON body on POST/PUT/PATCH).
func ReadSignals[T any](r *http.Request) (T, error) {
	var signals T
	switch r.Method {
	case http.MethodGet, http.MethodDelete:
		raw := r.URL.Query().Get("datastar")
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &signals); err != nil {
				return signals, rapide.Abort(http.StatusBadRequest, "invalid datastar signals: "+err.Error())
			}
		}
		if err := validation.Validate(&signals); err != nil {
			return signals, err
		}
		return signals, nil
	default:
		signals, err := rapide.DecodeJSON[T](r)
		if err != nil {
			return signals, err
		}
		if err := validation.Validate(&signals); err != nil {
			return signals, err
		}
		return signals, nil
	}
}

// PatchOptions configures how Datastar morphs/patches DOM elements.
type PatchOptions struct {
	Selector string // CSS selector target (optional; defaults to element ID morphing)
	Mode     string // outer, inner, replace, prepend, append, before, after, remove
}

func WithSelector(sel string) func(*PatchOptions) {
	return func(o *PatchOptions) { o.Selector = sel }
}

func WithMode(mode string) func(*PatchOptions) {
	return func(o *PatchOptions) { o.Mode = mode }
}

// SSE wraps a standard http.ResponseWriter with Datastar v1 DOM-morphing and signal-patching helpers.
type SSE struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// NewSSE initializes a Datastar SSE stream.
func NewSSE(w http.ResponseWriter) (*SSE, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, rapide.Abort(http.StatusInternalServerError, "streaming unsupported")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &SSE{w: w, flusher: flusher}, nil
}

func (s *SSE) Send(event, data string) error {
	if event != "" {
		if _, err := fmt.Fprintf(s.w, "event: %s\n", event); err != nil {
			return err
		}
	}
	for line := range strings.SplitSeq(data, "\n") {
		if _, err := fmt.Fprintf(s.w, "data: %s\n", line); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprint(s.w, "\n"); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// PatchElements renders an html.Node and streams a `datastar-patch-elements` SSE event.
func (s *SSE) PatchElements(node html.Node, opts ...func(*PatchOptions)) error {
	markup, err := html.RenderString(node)
	if err != nil {
		return err
	}
	return s.PatchHTML(markup, opts...)
}

// PatchHTML streams a raw HTML string as a `datastar-patch-elements` SSE event.
func (s *SSE) PatchHTML(markup string, opts ...func(*PatchOptions)) error {
	var cfg PatchOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	var lines []string
	if cfg.Mode != "" {
		lines = append(lines, "mode "+cfg.Mode)
	}
	if cfg.Selector != "" {
		lines = append(lines, "selector "+cfg.Selector)
	}
	for line := range strings.SplitSeq(markup, "\n") {
		lines = append(lines, "elements "+line)
	}
	return s.Send("datastar-patch-elements", strings.Join(lines, "\n"))
}

// RemoveElements removes all DOM elements matching selector on the client.
func (s *SSE) RemoveElements(selector string) error {
	return s.Send("datastar-patch-elements", fmt.Sprintf("mode remove\nselector %s", selector))
}

// PatchSignals updates reactive client-side Datastar signals.
func (s *SSE) PatchSignals(signals any, onlyIfMissing ...bool) error {
	raw, err := json.Marshal(signals)
	if err != nil {
		return err
	}
	var lines []string
	if len(onlyIfMissing) > 0 && onlyIfMissing[0] {
		lines = append(lines, "onlyIfMissing true")
	}
	lines = append(lines, "signals "+string(raw))
	return s.Send("datastar-patch-signals", strings.Join(lines, "\n"))
}

// Action adapts a strongly-typed Datastar handler into a rapide.HandlerFunc.
func Action[S any](fn func(w http.ResponseWriter, r *http.Request, sse *SSE, signals S) error) rapide.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		signals, err := ReadSignals[S](r)
		if err != nil {
			return err
		}
		sse, err := NewSSE(w)
		if err != nil {
			return err
		}
		return fn(w, r, sse, signals)
	}
}
