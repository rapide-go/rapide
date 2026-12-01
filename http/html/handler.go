package html

import (
	"bytes"
	"html/template"
	"net/http"

	"github.com/rapide-go/rapide"
)

// Render renders a Node into a buffer and writes it as a UTF-8 HTML response.
func Render(w http.ResponseWriter, node Node) error {
	var buf bytes.Buffer
	if node != nil {
		if err := node.Render(&buf); err != nil {
			return err
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(buf.Bytes())
	return err
}

// RenderString renders a Node to an HTML string (useful for emails or embedding in templates).
func RenderString(node Node) (string, error) {
	var buf bytes.Buffer
	if node != nil {
		if err := node.Render(&buf); err != nil {
			return "", err
		}
	}
	return buf.String(), nil
}

// RenderHTML renders a Node into a template.HTML value for direct use in html/template FuncMaps.
func RenderHTML(node Node) (template.HTML, error) {
	s, err := RenderString(node)
	return template.HTML(s), err
}

// Page adapts a handler `func(*http.Request) (html.Node, error)` into a rapide.HandlerFunc.
func Page(fn func(*http.Request) (Node, error)) rapide.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		node, err := fn(r)
		if err != nil {
			return err
		}
		return Render(w, node)
	}
}

// FormPage adapts a typed JSON form handler into a rapide.HandlerFunc returning an HTML fragment.
func FormPage[In any](fn func(*http.Request, In) (Node, error)) rapide.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		in, err := rapide.DecodeJSON[In](r)
		if err != nil {
			return err
		}
		node, err := fn(r, in)
		if err != nil {
			return err
		}
		return Render(w, node)
	}
}
