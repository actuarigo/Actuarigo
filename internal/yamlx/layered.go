package yamlx

import (
	"fmt"
	"strings"
)

// Layer errors: a loader checks a file in layers (its keys, the blocks
// built from them, the checks across blocks, the line's product), runs
// every layer that can still run and reports their errors together,
// grouped by layer (A7 item 4). A layer that depends on an earlier one
// passing is not run when it fails.

// LayerErrors are one layer's errors.
type LayerErrors struct {
	Name string
	Errs []error
}

// LayeredError is a file's errors, by layer.
type LayeredError struct {
	Path   string
	Layers []LayerErrors // only the layers with errors
}

// Layered is the error for a file's layers, nil when none has an error.
// One error in all is "path: error", as a single check reports it; more
// are listed under their layer:
//
//	path: 3 errors
//	  required keys:
//	    missing required key "x"
//	  checks:
//	    ...
func Layered(path string, layers ...LayerErrors) error {
	e := &LayeredError{Path: path}
	for _, l := range layers {
		var errs []error
		for _, err := range l.Errs {
			errs = append(errs, Flatten(err)...)
		}
		if len(errs) > 0 {
			e.Layers = append(e.Layers, LayerErrors{Name: l.Name, Errs: errs})
		}
	}
	if len(e.Layers) == 0 {
		return nil
	}
	return e
}

// Flatten lists the errors an errors.Join holds (nil dropped).
func Flatten(err error) []error {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, Flatten(e)...)
		}
		return out
	}
	return []error{err}
}

func (e *LayeredError) count() int {
	n := 0
	for _, l := range e.Layers {
		n += len(l.Errs)
	}
	return n
}

func (e *LayeredError) Error() string {
	if e.count() == 1 {
		return fmt.Sprintf("%s: %v", e.Path, e.Layers[0].Errs[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d errors", e.Path, e.count())
	for _, l := range e.Layers {
		fmt.Fprintf(&b, "\n  %s:", l.Name)
		for _, err := range l.Errs {
			fmt.Fprintf(&b, "\n    %s", strings.ReplaceAll(err.Error(), "\n", "\n    "))
		}
	}
	return b.String()
}

// Unwrap gives the errors, for errors.Is and errors.As.
func (e *LayeredError) Unwrap() []error {
	var out []error
	for _, l := range e.Layers {
		out = append(out, l.Errs...)
	}
	return out
}
