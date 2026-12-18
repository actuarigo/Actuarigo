package assumptions

import (
	"reflect"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/scenarios"
)

// NamedRateSource is a rate source of a basis that reads a tenor of the
// interest rate scenarios, named by its key in the assumptions file.
type NamedRateSource struct {
	Name   string
	Source scenarios.RateSource
}

// ScenarioRateSources lists every rate source the basis gives that reads a
// tenor of the interest rate scenarios (crediting, MVA and dynamic lapse
// market rates, declared and shadow account rates, option pricing
// risk-free rates and budgets, dividend and loan rates), each once, named
// by its key: the rates a run can build before it projects (IV1e).
//
// The sources are found where the basis holds them, every
// scenarios.RateSource in it, so a new key reading a tenor is listed with
// nothing added here: each is named by the key of the assumption it is in
// (a Varying's name), and a source that is a field of that assumption's
// value by its key under it (rateSourceKeys). TestScenarioRateSourcesNamed
// checks every rate source the basis can hold is named.
func (b *Basis) ScenarioRateSources() []NamedRateSource {
	if b == nil {
		return nil
	}
	w := rateSourceWalk{}
	w.walk(reflect.ValueOf(b).Elem(), "")
	return w.out
}

// rateSourceKeys are the keys of the rate sources that are fields of an
// assumption's value; a field not here (a FlooredRate's or YearRates'
// Source, a renewal budget's Rate) is the assumption's own key.
var rateSourceKeys = map[string]string{
	"Stub":    "stub",
	"Issue":   "issue",
	"Renewal": "renewal",
	"Market":  "market_rate",
}

var (
	rateSourceType = reflect.TypeOf(scenarios.RateSource{})
	// holdsRateSource memoizes whether a type can hold a rate source, so
	// the walk passes over tables and schedules.
	holdsRateSource = map[reflect.Type]bool{}
	holdsMu         sync.Mutex
)

// holds reports whether a value of type t can hold a scenarios.RateSource.
func holds(t reflect.Type) bool {
	holdsMu.Lock()
	defer holdsMu.Unlock()
	return holdsLocked(t)
}

func holdsLocked(t reflect.Type) bool {
	if h, ok := holdsRateSource[t]; ok {
		return h
	}
	holdsRateSource[t] = false // a type that holds itself: false until a field says otherwise
	h := false
	switch t.Kind() {
	case reflect.Struct:
		if t == rateSourceType {
			h = true
			break
		}
		for i := 0; i < t.NumField() && !h; i++ {
			h = holdsLocked(t.Field(i).Type)
		}
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		h = holdsLocked(t.Elem())
	}
	holdsRateSource[t] = h
	return h
}

// isVarying reports whether t is an assumption that varies by policy
// (Varying[T]), which carries its key.
func isVarying(t reflect.Type) bool {
	return t.PkgPath() == rateSourceWalkPkg && strings.HasPrefix(t.Name(), "Varying[")
}

var rateSourceWalkPkg = reflect.TypeOf(Basis{}).PkgPath()

// rateSourceWalk collects the rate sources reading a tenor, each (name,
// source) once.
type rateSourceWalk struct {
	out []NamedRateSource
}

func (w *rateSourceWalk) walk(v reflect.Value, name string) {
	t := v.Type()
	if !holds(t) {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			w.walk(v.Elem(), name)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			w.walk(v.Index(i), name)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			w.walk(it.Value(), name)
		}
	case reflect.Struct:
		if t == rateSourceType {
			w.add(name, readRateSource(v))
			return
		}
		if isVarying(t) {
			if n := v.FieldByName("name").String(); n != "" {
				name = n
			} else if p := v.FieldByName("path").String(); p != "" {
				name = p
			}
			for i := 0; i < v.NumField(); i++ {
				w.walk(v.Field(i), name)
			}
			return
		}
		for i := 0; i < v.NumField(); i++ {
			n := name
			if k := rateSourceKeys[t.Field(i).Name]; k != "" && t.Field(i).Type == rateSourceType {
				n += "." + k
			}
			w.walk(v.Field(i), n)
		}
	}
}

// readRateSource reads a rate source held in an unexported field, which
// reflection reads field by field.
func readRateSource(v reflect.Value) scenarios.RateSource {
	return scenarios.RateSource{
		Rate:      v.FieldByName("Rate").Float(),
		Tenor:     v.FieldByName("Tenor").String(),
		Scalar:    v.FieldByName("Scalar").Float(),
		Spread:    v.FieldByName("Spread").Float(),
		Portfolio: v.FieldByName("Portfolio").Bool(),
		Gross:     v.FieldByName("Gross").Bool(),
	}
}

// add lists s under name when it reads a tenor. A source listed already
// under the same key, or under another key of the same assumption (an
// issue rate left out is the renewal rate), is listed once, under the
// later key.
func (w *rateSourceWalk) add(name string, s scenarios.RateSource) {
	if !s.ReadsScenario() || s.Portfolio {
		return
	}
	parent := func(n string) string { return n[:max(strings.LastIndexByte(n, '.'), 0)] }
	for i, o := range w.out {
		if o.Source == s && (o.Name == name || parent(o.Name) == parent(name)) {
			w.out[i].Name = name
			return
		}
	}
	w.out = append(w.out, NamedRateSource{Name: name, Source: s})
}
