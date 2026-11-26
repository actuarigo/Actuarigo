package gui

// The handlers' one prologue and epilogue: a handler returns the value to
// write as JSON, or an error that writeErr writes with its status.

import (
	"errors"
	"net/http"
)

// httpError carries the status a handler wants; any other error is 400.
type httpError struct {
	code int
	err  error
}

func (e httpError) Error() string { return e.err.Error() }

func conflict(err error) error { return httpError{http.StatusConflict, err} }
func notFound(err error) error { return httpError{http.StatusNotFound, err} }
func internal(err error) error { return httpError{http.StatusInternalServerError, err} }

// handle adapts a handler returning a value to write as JSON, or an error
// written by writeErr with its status.
func handle(fn func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		if err != nil {
			code := http.StatusBadRequest
			var he httpError
			if errors.As(err, &he) {
				code = he.code
			}
			writeErr(w, err, code)
			return
		}
		writeJSON(w, v)
	}
}

// decode reads the JSON body as T, with readJSON's error text.
func decode[T any](r *http.Request) (T, error) {
	var v T
	err := readJSON(r, &v)
	return v, err
}

// failed is the 200 answer with an error list that the page reads as a
// validation result.
func failed(err error) map[string]any {
	return map[string]any{"ok": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
}

// pathReq is a request naming one path.
type pathReq struct {
	Path string `json:"path"`
}
