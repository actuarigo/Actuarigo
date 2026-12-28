package assumptions

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Numeric fields reached through nested varied blocks, inline IUL terms,
// map allocations and list items all retain their own declaration.
func TestBD1NumericDeclarations(t *testing.T) {
	fields := yamlx.NumericFields(FileShape())
	if len(fields) < 250 {
		t.Fatalf("only %d numeric fields", len(fields))
	}
	for _, f := range fields {
		t.Run(f.Key, func(t *testing.T) {
			if err := f.Check(); err != nil {
				t.Fatal(err)
			}
			if got, ok := NumericBlank(f.Key); !ok || got != f.BlankDefault {
				t.Fatalf("declaration lost: %+v", got)
			}
			if _, ok := NumericBlank(f.From); f.From != "" && !ok {
				t.Fatalf("blankfrom names no number: %q", f.From)
			}
		})
	}
	for _, key := range []string{"fixed_indexed_annuity.strategies[0] (cap).participation", "indexed_universal_life.strategies[3] (index).participation_by_policy_year"} {
		b, ok := NumericBlank(key)
		if !ok || b.Value != "1" || b.Class != yamlx.Multiplicative {
			t.Fatalf("named item %s lost declaration: %+v", key, b)
		}
	}
}

// All constant numeric contracts pass through the same default step.
// A blank rule value or source cell equals the explicit declared value;
// an explicit zero (including a source's zero default) stays zero.
func TestBD1DeclaredDefaultStep(t *testing.T) {
	for _, f := range yamlx.NumericFields(FileShape()) {
		x, constant := f.Number()
		if !constant {
			continue
		}
		t.Run(f.Key, func(t *testing.T) {
			b := &block{}
			blank := Varying[float64]{rules: []rule[float64]{{when: matchAll, blankValue: true}}}
			got := optional(b, &blank, f.Key, x)
			want := optional(b, ptrVarying(Flat(x)), f.Key, x)
			a, ae := got.For(Policy{})
			z, ze := want.For(Policy{})
			if ae != nil || ze != nil || a != z {
				t.Fatalf("blank %v %v, explicit %v %v", a, ae, z, ze)
			}
			zero := optional(b, ptrVarying(Flat(0.0)), f.Key, x)
			if z, err := zero.For(Policy{}); err != nil || z != 0 {
				t.Fatalf("explicit zero changed: %v %v", z, err)
			}
			from := Varying[float64]{rules: []rule[float64]{{when: matchAll, from: "amount"}}}
			from = optional(b, &from, f.Key, x)
			if z, err := from.For(Policy{}); err != nil || z != x {
				t.Fatalf("blank source: %v %v", z, err)
			}
			if f.Class == yamlx.Multiplicative {
				v := Flat([]float64{})
				v = optional(b, &v, f.Key, []float64{x})
				z, err := v.For(Policy{})
				if err != nil || !reflect.DeepEqual(z, []float64{x}) {
					t.Fatalf("blank schedule: %v %v", z, err)
				}
			}
		})
	}
}

func ptrVarying[T any](v Varying[T]) *Varying[T] { return &v }
