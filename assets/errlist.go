package assets

import (
	"errors"
	"fmt"
)

// errList collects a loader's errors, in the order found.
type errList []error

// addf adds an error, formatted as fmt.Errorf formats it.
func (e *errList) addf(format string, a ...any) { *e = append(*e, fmt.Errorf(format, a...)) }

// joined is the errors joined, each message starting prefix; nil when
// there are none.
func (e errList) joined(prefix string) error {
	out := make([]error, len(e))
	for i, err := range e {
		out[i] = fmt.Errorf("%s%w", prefix, err)
	}
	return errors.Join(out...)
}
