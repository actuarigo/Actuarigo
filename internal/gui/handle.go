package gui

// The handlers' one prologue and epilogue: a handler returns the value to
// write as JSON, or an error that writeErr writes with its status.

import (
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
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
		readQueryPaths(r)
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

// pageQueries are the query keys whose value is a file or a folder the
// request names whole. TestRequestPathsDeclared holds every key a handler
// reads to be here or among its words.
var pageQueries = []string{"path", "projection", "dir", "folder", "cur", "inforce", "layout", "reference_dir", "run"}

// readQueryPaths reads the query's paths as pagePath does.
func readQueryPaths(r *http.Request) {
	if !strings.Contains(r.URL.RawQuery, "%5") && !strings.Contains(r.URL.RawQuery, `\`) {
		return // no \ in any value
	}
	q, changed := r.URL.Query(), false
	for _, key := range pageQueries {
		if v := q.Get(key); strings.Contains(v, `\`) {
			q.Set(key, pagePath(v))
			changed = true
		}
	}
	if changed {
		r.URL.RawQuery = q.Encode()
	}
}

// readBodyPaths reads the paths in v, a request's body, as pagePath does:
// the fields tagged path:"file", at any depth. A document's own values are
// not a request's paths: they stay as the page sent them, so a save writes
// what the file had. TestRequestPathsDeclared holds every text field of a
// request to be tagged or among its words.
func readBodyPaths(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			readBodyPaths(v.Elem())
		}
	case reflect.Slice:
		if k := v.Type().Elem().Kind(); k == reflect.Struct || k == reflect.Pointer {
			for i := range v.Len() {
				readBodyPaths(v.Index(i))
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f, t := v.Field(i), v.Type().Field(i)
			switch {
			case !t.IsExported():
			case t.Tag.Get("path") != "file":
				readBodyPaths(f)
			case f.Kind() == reflect.String:
				f.SetString(pagePath(f.String()))
			default: // []string
				for i := range f.Len() {
					f.Index(i).SetString(pagePath(f.Index(i).String()))
				}
			}
		}
	}
}

// pagePath is the file or folder a request's path names. A page joins a
// path to its document's folder without looking at the disk (ui.js
// resolvePath), so a saved sub\t.csv comes whole, as /m/sub\t.csv. Outside
// Windows, when nothing has that very name, each part of it is read with \
// a separator unless the part exists as sent, as the loaders read the saved
// path (yamlx.Rel); a path that names nothing either way is as sent.
func pagePath(p string) string {
	if filepath.Separator == '\\' || !filepath.IsAbs(p) || !strings.Contains(p, `\`) || disk.Exists(p) {
		return p
	}
	at := "/"
	for _, part := range strings.Split(p, "/") {
		if strings.Contains(part, `\`) {
			at = yamlx.Resolve(at, part)
		} else {
			at = filepath.Join(at, part)
		}
	}
	if disk.Exists(at) {
		return at
	}
	return p
}

// failed is the 200 answer with an error list that the page reads as a
// validation result, with the files kept from an earlier set-up when they
// are why (keptfiles.go).
func failed(err error) map[string]any {
	out := map[string]any{"ok": false, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}
	var kept *keptFiles
	if errors.As(err, &kept) {
		out["kept"] = kept
	}
	return out
}

// pathReq is a request naming one path.
type pathReq struct {
	Path string `json:"path" path:"file"`
}
