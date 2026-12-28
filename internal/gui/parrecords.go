package gui

import (
	"reflect"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// parRecords checks a participating line's in-force records against the
// dividends a basis gives the line, with the projection's own check
// (projection ModelPoint.CheckParTerms): a record holding a dividend
// option, paid-up additions, accumulations or a premium credit needs a
// dividends block, and a reversionary bonus line takes no dividend option,
// accumulations or premium credit. A sensitivity's save reads it, so that
// turning dividends off, or choosing a method its records cannot take, is
// refused before the file is kept, not found when the run stops (ACT-158).
// nil for a line whose product takes no participating fields, or whose
// records cannot be read (the run says why).
func (s *Server) parRecords(lineName, product string, b *assumptions.Basis) error {
	if b == nil || !projection.ProductTakes(product, "dividend_option") {
		return nil
	}
	var first error
	found, _, _ := s.lineRecords(lineName, func(mp *projection.ModelPoint) bool {
		first = mp.CheckParTerms(b.Dividends)
		return first != nil
	})
	if !found || first == nil {
		return nil
	}
	return parRecordsError{first}
}

// parRecordsError is a line's record its dividends cannot run: the
// projection's own words (CheckParTerms).
type parRecordsError struct{ err error }

func (e parRecordsError) Error() string { return e.err.Error() }
func (e parRecordsError) Unwrap() error { return e.err }

// baseRefusesDividends reports whether a sensitivity's base fails the same
// dividends check (dividendsRefusal): then the sensitivity only inherits
// it, and going back to the base (Base) is never refused for it.
func (s *Server) baseRefusesDividends(req docReq) bool {
	if req.Extends == "" {
		return false
	}
	base := req
	base.Path, base.parCheck = req.Extends, true
	return dividendsRefusal(s.saveCheck(base))
}

// dividendsRefusal reports whether a save's check failed on the dividends
// a sensitivity holds it to (ACT-158): a key of the other dividend method
// in force, or a participating record the dividends cannot run.
func dividendsRefusal(err error) bool {
	return anyError(err, func(e error) bool {
		if _, ok := e.(parRecordsError); ok {
			return true
		}
		m, ok := e.(*assumptions.ModeKeyError)
		return ok && m.Field == "method" && strings.HasPrefix(m.Key, "dividends.")
	})
}

// anyError reports whether f holds for err or an error it wraps or joins,
// at any depth.
func anyError(err error, f func(error) bool) bool {
	if err == nil {
		return false
	}
	if f(err) {
		return true
	}
	switch u := err.(type) {
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			if anyError(e, f) {
				return true
			}
		}
	case interface{ Unwrap() error }:
		return anyError(u.Unwrap(), f)
	}
	return false
}

// dividendsChanged reports whether a save's text sets the file's own
// dividends otherwise than the file does (on, off, another method, any key):
// only such a save can leave a sensitivity holding dividends it cannot. A
// text that does not parse counts as changed.
func dividendsChanged(before, after []byte) bool {
	was, err1 := ownMap(before)
	now, err2 := ownMap(after)
	if err1 != nil || err2 != nil {
		return true
	}
	a, inA := was["dividends"]
	b, inB := now["dividends"]
	return inA != inB || !reflect.DeepEqual(a, b)
}
