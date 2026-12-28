package assumptions

import (
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The loader and editor read blank contracts from the same file shape.
var numericBlankDefaults = sync.OnceValue(func() map[string]yamlx.BlankDefault {
	out := map[string]yamlx.BlankDefault{}
	for _, f := range yamlx.NumericFields(liabilityFile{}) {
		out[f.Key] = f.BlankDefault
	}
	return out
})

// NumericBlank is a number's declaration, including numbers inside list
// items. An IUL inherits the UL declarations through its inline block.
func NumericBlank(key string) (yamlx.BlankDefault, bool) {
	// Load errors add an item's display name after its index. It is
	// provenance, rather than part of the declaration's key.
	for {
		start := strings.Index(key, " (")
		if start < 0 {
			break
		}
		end := strings.IndexByte(key[start+2:], ')')
		if end < 0 {
			break
		}
		key = key[:start] + key[start+end+3:]
	}
	var p strings.Builder
	inside := false
	for _, c := range key {
		switch c {
		case '[':
			p.WriteString("[]")
			inside = true
		case ']':
			inside = false
		default:
			if !inside {
				p.WriteRune(c)
			}
		}
	}
	b, ok := numericBlankDefaults()[p.String()]
	return b, ok
}

// variedNumbers are the numbers the blanks of the keys that take one number
// per policy stand for, by the fields' declared blanks; not one declared in
// words (no maximum, another input's value).
var variedNumbers = sync.OnceValue(func() map[string]float64 {
	out := map[string]float64{}
	for _, n := range VariedNumbers() {
		if x, ok := n.Number(); ok && !n.List {
			out[n.Key] = x
		}
	}
	for _, n := range yamlx.NumericFields(liabilityFile{}) { // a varied block's own numbers (crediting.ceiling)
		if x, ok := n.Number(); ok && !n.List && !strings.Contains(n.Key, "[]") {
			out[n.Key] = x
		}
	}
	return out
})

// blankIdle is yamlx.Options.BlankIdle: whether a number's blank stands
// for none beside the block's other keys (BlankDefault.Beside).
func blankIdle(key string, beside func(name string) bool) bool {
	b, ok := NumericBlank(key)
	return ok && !b.Applies(beside)
}

// blankNumber is yamlx.Options.BlankNumber: × or + over a base reaches a
// blank that stands for a number. A list by policy year has none: a key of
// one left out is refused too (NumericKey.NeedsBase).
func blankNumber(key string) (float64, bool) {
	x, ok := variedNumbers()[key]
	return x, ok
}

// blankFrom is yamlx.Options.BlankFrom: a blank that is another input's
// number (blankfrom on the field), scaled once the loader has found it.
func blankFrom(key string) bool {
	b, ok := NumericBlank(key)
	return ok && b.From != ""
}

// scalesBlank reports whether an operator reaches a key's blank: one that
// stands for a number, its own or another input's.
func scalesBlank(key string) bool {
	_, number := blankNumber(key)
	return number || blankFrom(key)
}

// operatorBases are the keys an operator needs a base for: the loader
// refuses one over a base that leaves the key out (NumericKey.NeedsBase, those
// of an inline block, an IUL's, too), as it does for a plain number, which has
// no default step to wait for (yamlx.NothingToApplyTo).
var operatorBases = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, n := range yamlx.NumericFields(liabilityFile{}) {
		out[n.Key] = true
	}
	for _, n := range VariedNumbers() {
		out[n.Key] = n.NeedsBase
	}
	return out
})

// OperatorOver says what × or + on a number key does over base (nil: a file
// of nothing), by the key's declared blank. over are the files merged over
// base in order, the operator's own among them: what one gives beside the
// key, or blanks (~), is what the loader reads there. reaches: it
// changes a value, one base gives or a blank that stands for a number, the
// key's own or another input's. stops: the loader refuses it, the key left
// out having no default to apply it to, or not read beside the block's other
// keys (blankIdle). Where neither holds nothing changes: a blank declared in
// words, an empty list, a key inside a block base gives by rules
// (GivenByRules), which an operator does not reach.
func OperatorOver(key string, base *yamlx.Node, over ...*yamlx.Node) (reaches, stops bool) {
	if GivenByRules(key, base) {
		return false, false
	}
	block := ""
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		block = key[:i+1]
	}
	idle := blankIdle(key, func(name string) bool {
		for _, o := range slices.Backward(over) {
			if o != nil && o.At(block+name) != nil {
				return gives(o, block+name)
			}
		}
		return gives(base, block+name)
	})
	number := scalesBlank(key) && !idle
	switch {
	case !gives(base, key):
		stops = operatorBases()[key] || idle
		return number && !stops, stops
	case blankNode(base.At(key)):
		return number, false
	}
	return true, false
}

// GivenByRules reports whether base gives a block above key as a varies-by
// rule list: the key's value, if any, is inside each rule, where the merge
// does not look (a map over the list would replace it whole).
func GivenByRules(key string, base *yamlx.Node) bool { return RulesAbove(key, base) != "" }

// RulesAbove is the block above key that base gives by rules, "" for none.
func RulesAbove(key string, base *yamlx.Node) string {
	for i, c := range key {
		if c != '.' || base == nil {
			continue
		}
		if n := base.At(key[:i]); n != nil && n.Kind == yamlx.SeqNode {
			return key[:i]
		}
	}
	return ""
}

// gives reports whether a file (nil: none) has a key, not as ~.
func gives(doc *yamlx.Node, key string) bool {
	if doc == nil {
		return false
	}
	n := doc.At(key)
	return n != nil && n.Kind != yamlx.NullNode
}

// blankNode reports whether a value gives nothing: an empty list, or rules
// that each have no value and read none.
func blankNode(n *yamlx.Node) bool {
	if n.Kind != yamlx.SeqNode {
		return false
	}
	return !slices.ContainsFunc(n.Items, func(r *yamlx.Node) bool {
		if r.Kind != yamlx.MapNode || yamlx.IsOperator(r) {
			return true // a list's number
		}
		if r.Get(fromTableKey) != nil || r.Get("from_inforce") != nil {
			return true
		}
		v := r.Get("value")
		return v != nil && v.Kind != yamlx.NullNode && !(v.Kind == yamlx.SeqNode && len(v.Items) == 0)
	})
}

// declaredNumericDefault replaces the old helper argument with the
// declaration's constant. Contextual defaults still use the loader's
// established fallback order. Empty additive vectors retain their compact
// representation; empty multiplicative vectors become the identity.
func declaredNumericDefault[T any](key string, fallback T) T {
	b, ok := NumericBlank(key)
	if !ok {
		return fallback
	}
	x, constant := b.Number()
	if !constant {
		return fallback
	}
	switch any(fallback).(type) {
	case float64:
		return any(x).(T)
	case []float64:
		if b.Class == yamlx.Multiplicative {
			return any([]float64{x}).(T)
		}
	}
	return fallback
}

// blankDefault runs once while loading, before rules are mapped into the
// engine's policy basis. Explicit zeroes remain zero. A source's explicit
// default wins; an omitted source default takes this field's declaration.
func (v *Varying[T]) blankDefault(def T) {
	switch any(def).(type) {
	case float64, []float64:
	default:
		return
	}
	for i := range v.rules {
		r := &v.rules[i]
		if r.blankValue || r.from != "" && !r.hasDefault {
			x := def
			if n, ok := any(def).(float64); ok && r.from != "" && v.conv != nil {
				if scalesBlank(v.path) { // the read's operators (setApply), all conv holds so far
					if y, err := v.conv(n); err == nil {
						x = y
					}
				}
			}
			r.value, r.hasDefault, r.blankValue, r.blankMeant = x, r.from != "", false, true
		} else if xs, ok := any(r.value).([]float64); ok && len(xs) == 0 && r.read == nil {
			r.value = def
		}
	}
}

// VariedNumber is a number, or a list of numbers by year, of a liability
// file that can vary by policy: its key and its declared blank.
type VariedNumber struct {
	Key       string
	List      bool
	NeedsBase bool // NumericKey.NeedsBase, for the keys of an inline block too
	yamlx.BlankDefault
}

// VariedNumbers are the numbers a rule can leave blank, from the file's
// shape: not one inside an item of a list or inside a varied value.
func VariedNumbers() []VariedNumber {
	var out []VariedNumber
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for i := range t.NumField() {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if !f.IsExported() || name == "-" || name == "" && !strings.Contains(opts, "inline") {
				continue
			}
			switch {
			case ft == reflect.TypeFor[Varying[float64]](), ft == reflect.TypeFor[Varying[[]float64]]():
				out = append(out, VariedNumber{Key: prefix + name, List: ft != reflect.TypeFor[Varying[float64]](), NeedsBase: ft != reflect.TypeFor[Varying[float64]]() || f.Tag.Get("operator") == "base", BlankDefault: yamlx.BlankOf(f)})
			case ft.Kind() == reflect.Struct && name == "":
				walk(ft, prefix)
			case ft.Kind() == reflect.Struct && !strings.HasPrefix(ft.Name(), "Varying["):
				if numberForm(ft, []reflect.Type{reflect.TypeFor[Varying[float64]]()}) { // a decimal, or a block ({model805: ...})
					out = append(out, VariedNumber{Key: prefix + name, NeedsBase: f.Tag.Get("operator") == "base", BlankDefault: yamlx.BlankOf(f)})
				}
				walk(ft, prefix+name+".")
			}
		}
	}
	walk(reflect.TypeFor[liabilityFile](), "")
	return out
}
