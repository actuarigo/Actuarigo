package assumptions

import (
	"reflect"
	"slices"
	"testing"
)

// ScenarioRateSources lists each rate source reading a tenor once, under
// the key the file gives it (an issue rate left out is the renewal rate).
func TestScenarioRateSources(t *testing.T) {
	for _, c := range []struct {
		file string
		want []string
	}{
		{"fda_three_scenarios.yaml", []string{"account_value.crediting.renewal"}},
		{"iswl_mva.yaml", []string{"interest_sensitive_whole_life.accumulation_rate.renewal", "interest_sensitive_whole_life.market_value_adjustment.market_rate"}},
		{"liability_assumptions_ulsg.yaml", []string{"universal_life.crediting.renewal", "universal_life.secondary_guarantees[0] (nlg).credited_rate_by_policy_year"}},
		{"liability_assumptions_fda.yaml", []string{"account_value.crediting.renewal"}},
		{"liability_assumptions.yaml", nil}, // preneed: none
	} {
		b, err := loadOverride(t, c.file, "")
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		var got []string
		for _, s := range b.ScenarioRateSources() {
			if !s.Source.ReadsScenario() {
				t.Errorf("%s: %s reads no tenor", c.file, s.Name)
			}
			got = append(got, s.Name)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.file, got, c.want)
		}
	}
}

// Every rate source a basis can hold is named: it is in an assumption
// (a Varying, which carries its key), and a rate source that is a field of
// the assumption's value is a key of rateSourceKeys, or the assumption's
// own (ownKey). A new rate source field fails here until it is named.
func TestScenarioRateSourcesNamed(t *testing.T) {
	ownKey := map[string]bool{"Source": true, "Rate": true, "value": true} // a FlooredRate's or YearRates' source, a renewal budget's rate, a rule's value
	seen := map[reflect.Type]bool{}
	found := 0
	var walk func(tp reflect.Type, path string, inVarying bool)
	walk = func(tp reflect.Type, path string, inVarying bool) {
		switch tp.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			walk(tp.Elem(), path+"[]", inVarying)
			return
		case reflect.Struct:
		default:
			return
		}
		if tp == rateSourceType {
			found++
			if !inVarying {
				t.Errorf("%s: a rate source outside an assumption has no key", path)
			}
			return
		}
		if seen[tp] {
			return
		}
		seen[tp] = true
		defer delete(seen, tp)
		in := inVarying || isVarying(tp)
		for i := 0; i < tp.NumField(); i++ {
			f := tp.Field(i)
			if f.Type == rateSourceType && !isVarying(tp) && rateSourceKeys[f.Name] == "" && !ownKey[f.Name] {
				t.Errorf("%s.%s: a rate source field with no key in rateSourceKeys", path, f.Name)
			}
			walk(f.Type, path+"."+f.Name, in)
		}
	}
	walk(reflect.TypeOf(Basis{}), "Basis", false)
	if found < 20 {
		t.Errorf("only %d rate sources found in the basis", found)
	}
}
