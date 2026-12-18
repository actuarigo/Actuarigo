package projection

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The behavioral companion of TestGroupKeyCoversModelPoint, which proves
// each field exists in the key type, not that groupBy fills it: for every
// ModelPoint field, two records that differ only in it get different group
// keys, so they never merge. A field whose change should not split a group
// is in groupKeyFields with its reason ("not compared", "summed", "set by
// the engine"); a field groupKeyFields says is compared some other way
// ("compared by value", "compared as text") is changed like any other.
//
// The engine is a whole life line with a nonforfeiture basis, so issue
// dates are compared as dates (TestGroupTraditional). The term-only expiry
// provenance flag has a dedicated check on both products.
func TestGroupBySplitsOnEveryField(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate, b.LapseByPolicyYear = 0.05, assumptions.Flat([]float64{0.03})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 120, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(fixedNF{cash: 100})
	base := ModelPoint{ID: "a", PlanCode: "WL", Sex: assumptions.Male, IssueAge: 50, IssueDate: time.Date(2020, 6, 15, 0, 0, 0, 0, time.UTC),
		Face: 10000, PolicyCount: 2, PremiumMode: Annual, PayYears: 10, ModalPremium: 400}
	key, err := e.keyOf(&base)
	if err != nil {
		t.Fatal(err)
	}
	tested := 0
	var walk func(typ reflect.Type, index []int, prefix string)
	walk = func(typ reflect.Type, index []int, prefix string) {
		for _, f := range reflect.VisibleFields(typ) {
			if len(f.Index) > 1 {
				continue // promoted from an embedded field: reached through it
			}
			name := prefix + f.Name
			if name == "Traditional.coverEndDefaulted" {
				t.Run(name, func(t *testing.T) { checkGroupExpiryProvenance(t, e, base) })
				continue
			}
			if reason, ok := groupKeyFields[name]; ok && !strings.HasPrefix(reason, "compared") {
				continue
			}
			idx := append(append([]int(nil), index...), f.Index...)
			if f.Type.Kind() == reflect.Struct && f.Type != reflect.TypeOf(time.Time{}) {
				walk(f.Type, idx, name+".")
				continue
			}
			if !f.IsExported() {
				t.Errorf("ModelPoint.%s is unexported: put it in groupKeyFields with its reason", name)
				continue
			}
			mp := base
			v := reflect.ValueOf(&mp).Elem().FieldByIndex(idx)
			if !change(v) {
				t.Errorf("ModelPoint.%s: no way to change a %s here; extend change", name, f.Type)
				continue
			}
			tested++
			k, err := e.keyOf(&mp)
			switch {
			case err != nil:
				t.Errorf("ModelPoint.%s changed: %v", name, err)
			case k == key:
				t.Errorf("ModelPoint.%s: two records that differ only in it merge: fill it in groupBy, or put it in groupKeyFields with why it should not split a group", name)
			}
		}
	}
	walk(reflect.TypeOf(ModelPoint{}), nil, "")
	t.Logf("%d fields changed one at a time", tested)
}

// Expiry provenance affects Model 830 term valuation only. The policy
// months are identical when the loader inferred the same age the other
// record explicitly declared, so only the provenance flag should differ.
func checkGroupExpiryProvenance(t *testing.T, wholeLife *Engine, explicit ModelPoint) {
	t.Helper()
	explicit.Traditional.CoverageToAge = blankCoverAge
	inferred := explicit
	inferred.Traditional.coverEndDefaulted = true
	cfg := wholeLife.cfg
	cfg.Product = ProductTerm
	term, err := NewEngine(wholeLife.basis, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		engine *Engine
		split  bool
	}{{wholeLife, false}, {term, true}} {
		a, err := tc.engine.keyOf(&explicit)
		if err != nil {
			t.Fatal(err)
		}
		b, err := tc.engine.keyOf(&inferred)
		if err != nil {
			t.Fatal(err)
		}
		if (a != b) != tc.split || (a.hash() != b.hash()) != tc.split {
			t.Errorf("%s: expiry provenance changes key = %t, changes hash = %t, want %t for both",
				tc.engine.cfg.Product, a != b, a.hash() != b.hash(), tc.split)
		}
	}
}

// enumAlternates are values the basis accepts for the typed strings a
// record's basis lookup reads, where appending to the value would not be
// one.
var enumAlternates = map[reflect.Type]any{
	reflect.TypeOf(assumptions.Male):             assumptions.Female,
	reflect.TypeOf(assumptions.UWClass("")):      assumptions.UWClass("preferred"),
	reflect.TypeOf(assumptions.SmokerStatus("")): assumptions.SmokerStatus("smoker"),
	reflect.TypeOf(Annual):                       Monthly,
}

// change changes a field from the base record's value: a number + 1, a
// string + "x" (or another valid value of a typed string the basis lookup
// reads), a date + 1 day, a list one longer, a bool flipped, a nil
// pointer set (to a zero value), a set one's value changed.
func change(v reflect.Value) bool {
	if alt, ok := enumAlternates[v.Type()]; ok {
		v.Set(reflect.ValueOf(alt))
		return true
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int64:
		v.SetInt(v.Int() + 1)
	case reflect.Float64:
		v.SetFloat(v.Float() + 1)
	case reflect.String:
		v.SetString(v.String() + "x")
	case reflect.Bool:
		v.SetBool(!v.Bool())
	case reflect.Slice:
		v.Set(reflect.Append(v, reflect.Zero(v.Type().Elem())))
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
			return true
		}
		return change(v.Elem())
	case reflect.Struct:
		if v.Type() != reflect.TypeOf(time.Time{}) {
			return false
		}
		v.Set(reflect.ValueOf(v.Interface().(time.Time).AddDate(0, 0, 1)))
	default:
		return false
	}
	return true
}
