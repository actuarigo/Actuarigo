package assumptions

import (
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
			r.value, r.hasDefault, r.blankValue, r.blankMeant = def, r.from != "", false, true
		} else if xs, ok := any(r.value).([]float64); ok && len(xs) == 0 && r.read == nil {
			r.value = def
		}
	}
}
