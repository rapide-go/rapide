package inertia

import (
	"net/http"

	igo "github.com/rapide-go/inertia-go"
	"github.com/rapide-go/rapide"
)

// TypedPage binds an Inertia component name to a strongly-typed Go props struct P.
type TypedPage[P any] struct {
	Component string
}

// DefinePage declares a compile-time typed Inertia page.
func DefinePage[P any](component string) TypedPage[P] {
	return TypedPage[P]{Component: component}
}

// Render builds and sends the TypedPage with strongly-typed props P.
func (tp TypedPage[P]) Render(w http.ResponseWriter, r *http.Request, props P) error {
	return RenderStruct(w, r, tp.Component, props)
}

// Response converts typed props P into a fluent *igo.Response.
func (tp TypedPage[P]) Response(r *http.Request, props P) (*igo.Response, error) {
	m, err := igo.StructToProps(props)
	if err != nil {
		return nil, err
	}
	return From(r.Context()).Render(tp.Component, m), nil
}

// FormAction adapts a typed JSON form handler into a rapide.HandlerFunc.
func FormAction[In any](fn func(w http.ResponseWriter, r *http.Request, in *igo.Inertia, form In) error) rapide.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		form, err := rapide.DecodeJSON[In](r)
		if err != nil {
			return err
		}
		return fn(w, r, From(r.Context()), form)
	}
}
