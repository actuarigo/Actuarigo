package yamlx

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// BlankDefault is the blank contract on an input's existing declaration.
// Value is a number, or words naming the existing fallback order. It is
// deliberately separate from an editor's starting example.
type BlankDefault struct {
	Value string `json:"value"`
	Class string `json:"class"`
	Help  string `json:"help,omitempty"`
	// NoRow is what a policy the input's table has no row for is, where that
	// is not the blank (tag norow): a treaty's share, "not ceded".
	NoRow string `json:"no_row,omitempty"`
	// Beside are the block's keys the number goes with (tag blankbeside): it
	// is read only beside one of them ("tenor,earned_rate"), or only without
	// it ("!scale"). Elsewhere its blank is the key left out, no number an
	// operator may turn into one given.
	Beside string `json:"-"`
	// From is the input whose number the blank is, declared beside Value's
	// words (blankfrom): the loader finds it, and an operator applies to it.
	From string `json:"from,omitempty"`
}

// Applies reports whether the blank stands for its number in a block, where
// beside tells whether the block gives a key.
func (b BlankDefault) Applies(beside func(name string) bool) bool {
	if b.Beside == "" {
		return true
	}
	for _, k := range strings.Split(b.Beside, ",") {
		if without, ok := strings.CutPrefix(k, "!"); ok {
			return !beside(without)
		}
		if beside(k) {
			return true
		}
	}
	return false
}

const (
	Multiplicative = "multiplicative"
	Additive       = "additive"
	ExistingRate   = "rate"
	FeatureOff     = "feature"
	WholeShare     = "split"
)

func (b BlankDefault) Check() error {
	switch b.Class {
	case Multiplicative, Additive, ExistingRate, FeatureOff, WholeShare:
	default:
		return fmt.Errorf("numeric input has no blank class")
	}
	if b.Value == "" {
		return fmt.Errorf("numeric input has no blank default")
	}
	if x, ok := b.Number(); ok {
		if b.Class == Multiplicative && x != 1 {
			return fmt.Errorf("multiplicative blank must preserve its base at 1")
		}
		if b.Class == Additive && x != 0 {
			return fmt.Errorf("additive blank must add 0")
		}
	}
	return nil
}

// Number reports a constant default; a contextual fallback stays with
// the loader that already resolves it.
func (b BlankDefault) Number() (float64, bool) {
	x, err := ParseFinite(b.Value)
	return x, err == nil
}

func (b BlankDefault) Readback() string {
	if b.Help != "" {
		return b.Value + " (" + b.Help + ")"
	}
	return b.Value
}

func BlankOf(f reflect.StructField) BlankDefault {
	return BlankDefault{Value: f.Tag.Get("blank"), Class: f.Tag.Get("blankclass"), Help: f.Tag.Get("blankhelp"), NoRow: f.Tag.Get("norow"), From: f.Tag.Get("blankfrom"), Beside: f.Tag.Get("blankbeside")}
}

type blankFieldKey struct {
	typ   reflect.Type
	field string
}
type blankNumber struct {
	value    float64
	constant bool
}

var blankNumbers sync.Map

// DeclaredValue is the shared loader's optional-value read. Constant
// numeric defaults come from the field declaration; contextual defaults
// retain the caller's existing fallback. Non-numeric fields keep the
// ordinary optional-value behavior. Only metadata is cached, never inputs.
func DeclaredValue[T any](owner any, field string, p *T, contextual ...T) T {
	if p != nil {
		return *p
	}
	var fallback T
	if len(contextual) > 0 {
		fallback = contextual[0]
	}
	t := reflect.TypeOf(owner)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	key := blankFieldKey{t, field}
	entry, ok := blankNumbers.Load(key)
	if !ok {
		var n blankNumber
		if sf, found := t.FieldByName(field); found {
			n.value, n.constant = BlankOf(sf).Number()
		}
		entry, _ = blankNumbers.LoadOrStore(key, n)
	}
	n := entry.(blankNumber)
	if !n.constant {
		return fallback
	}
	switch any(fallback).(type) {
	case float64:
		return any(n.value).(T)
	case float32:
		return any(float32(n.value)).(T)
	case int:
		return any(int(n.value)).(T)
	case int64:
		return any(int64(n.value)).(T)
	}
	return fallback
}

// NumericField is a number in a loader's file shape. Lists and maps of
// numbers are one input; lists of blocks expand to their numbered leaves.
type NumericField struct {
	Key  string
	List bool
	BlankDefault
}

// NumericFields follows the same yaml declarations used by the document
// schemas, including inline blocks and the Values method of varied inputs.
// It does not keep a second registry of inputs.
func NumericFields(shape any) []NumericField {
	var out []NumericField
	var walk func(reflect.Type, string, reflect.StructField, int)
	walk = func(t reflect.Type, key string, sf reflect.StructField, depth int) {
		if depth > 30 {
			return
		}
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if m, ok := t.MethodByName("Values"); ok && m.Type.NumOut() == 1 && m.Type.Out(0).Kind() == reflect.Slice {
			walk(m.Type.Out(0).Elem(), key, sf, depth+1)
			return
		}
		switch t.Kind() {
		case reflect.Float32, reflect.Float64, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint32, reflect.Uint64:
			out = append(out, NumericField{Key: key, BlankDefault: BlankOf(sf)})
		case reflect.Slice, reflect.Array, reflect.Map:
			start := len(out)
			e := t.Elem()
			blocks := e.Kind() == reflect.Struct && !strings.HasPrefix(e.Name(), "Varying[") && !strings.HasPrefix(e.Name(), "HoldingRules[")
			if blocks {
				key += "[]"
			}
			walk(e, key, sf, depth+1)
			if !blocks {
				for i := start; i < len(out); i++ {
					out[i].List = true
				}
			}
		case reflect.Struct:
			for i := range t.NumField() {
				f := t.Field(i)
				if !f.IsExported() {
					continue
				}
				name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
				if name == "-" && f.Tag.Get("form") == "number" { // a block's number form: the key's own value, its blank on the key
					walk(f.Type, key, sf, depth+1)
				} else if strings.Contains(opts, "inline") {
					walk(f.Type, key, f, depth+1)
				} else if name != "" && name != "-" {
					p := name
					if key != "" {
						p = key + "." + name
					}
					walk(f.Type, p, f, depth+1)
				}
			}
		}
	}
	walk(reflect.TypeOf(shape), "", reflect.StructField{}, 0)
	return out
}
