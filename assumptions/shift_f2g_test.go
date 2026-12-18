package assumptions

import (
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// A policy issued in projection month m reads its scenario rates at the true
// projection month m+t (ShiftScenarios). A whole life basis whose only
// scenario reader is its policy loans' charged rate keeps reading month t.
// The audit's repro (assump-01).
func TestAuditShiftScenariosPolicyLoans(t *testing.T) {
	b, err := loadFixture(t, filepath.Join("..", "testdata", "wl_loans_variable.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const m, n = 24, 60
	rates, _ := b.InterestScenarios()
	const scen = 3 // the falling path, the scenario the run picks (scenarios.run: 3)
	if rates == nil || rates != b.PolicyLoans.InterestRates {
		t.Fatalf("expected the loans' file to be the basis' scenario file")
	}
	full, err := b.PolicyLoans.ChargedRate.Values()[0].Path(rates, scen, m+n)
	if err != nil {
		t.Fatal(err)
	}
	sb := b.ShiftScenarios(m)
	srates, _ := sb.InterestScenarios()
	got, err := sb.PolicyLoans.ChargedRate.Values()[0].Path(srates, scen, n)
	if err != nil {
		t.Fatal(err)
	}
	for k := 0; k < n; k++ {
		if got[k] != full[m+k] {
			t.Fatalf("shifted month %d charged rate %v, want projection month %d's %v (unshifted month %d is %v)", k, got[k], m+k, full[m+k], k, full[k])
		}
	}
	if got[0] != 0.05 {
		t.Errorf("shifted month 0 charged rate %v, want 0.05", got[0])
	}
}

var (
	ratesType  = reflect.TypeOf((*scenarios.InterestRates)(nil))
	levelsType = reflect.TypeOf((*scenarios.IndexLevels)(nil))
)

// shiftedFields are the scenario files ShiftScenarios shifts, by their path
// in Basis; unshiftedFields the ones it leaves as they are, with why.
// TestShiftScenariosCoversBasis fails when Basis can hold a scenario file
// that neither lists.
var (
	shiftedFields = []string{
		"AccountValue.ContractTerms.InterestRates",
		"UniversalLife.InterestRates",
		"FixedIndexedAnnuity.ContractTerms.InterestRates",
		"FixedIndexedAnnuity.IndexLevels",
		"ISWL.InterestRates",
		"IndexedUniversalLife.UL.InterestRates",
		"IndexedUniversalLife.Indexed.ContractTerms.InterestRates",
		"IndexedUniversalLife.Indexed.IndexLevels",
		"Dividends.InterestRates",
		"PolicyLoans.InterestRates",
	}
	unshiftedFields = map[string]string{
		"ProjectionInterestRates": "read without a month (modco); Engine.from shifts the modco paths itself",
	}
)

// scenarioPaths lists the paths of every scenario file field a value of
// type t can hold, through struct fields and pointers to structs, and, in
// bad, every one it can hold where a field copy can't reach (inside a
// slice, map, array, interface or func, or an unexported field).
func scenarioPaths(t reflect.Type) (paths, bad []string) {
	holds := map[reflect.Type]bool{} // memo: does a type hold a scenario file at any depth
	var hold func(reflect.Type, map[reflect.Type]bool) bool
	hold = func(t reflect.Type, seen map[reflect.Type]bool) bool {
		if t == ratesType || t == levelsType {
			return true
		}
		if h, ok := holds[t]; ok {
			return h
		}
		if seen[t] {
			return false
		}
		seen[t] = true
		h := false
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			h = hold(t.Elem(), seen) || (t.Kind() == reflect.Map && hold(t.Key(), seen))
		case reflect.Struct:
			for i := 0; i < t.NumField() && !h; i++ {
				h = hold(t.Field(i).Type, seen)
			}
		case reflect.Func:
			for i := 0; i < t.NumIn() && !h; i++ {
				h = hold(t.In(i), seen)
			}
			for i := 0; i < t.NumOut() && !h; i++ {
				h = hold(t.Out(i), seen)
			}
		}
		holds[t] = h
		return h
	}
	var walk func(t reflect.Type, path string, stack map[reflect.Type]bool)
	walk = func(t reflect.Type, path string, stack map[reflect.Type]bool) {
		if stack[t] {
			bad = append(bad, path+" (a cycle)")
			return
		}
		stack[t] = true
		defer delete(stack, t)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			p := strings.TrimPrefix(path+"."+f.Name, ".")
			ft := f.Type
			switch {
			case !hold(ft, map[reflect.Type]bool{}):
			case !f.IsExported():
				bad = append(bad, p+" (unexported)")
			case ft == ratesType || ft == levelsType:
				paths = append(paths, p)
			case ft.Kind() == reflect.Struct:
				walk(ft, p, stack)
			case ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct:
				walk(ft.Elem(), p, stack)
			default:
				bad = append(bad, p+" ("+ft.String()+")")
			}
		}
	}
	walk(t, "", map[reflect.Type]bool{})
	sort.Strings(paths)
	return paths, bad
}

// fieldAt is the field at path in v (a struct), allocating the nil
// pointers on the way when alloc is set; the zero Value when a pointer on
// the way is nil and alloc is not.
func fieldAt(v reflect.Value, path string, alloc bool) reflect.Value {
	for _, name := range strings.Split(path, ".") {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !alloc {
					return reflect.Value{}
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.FieldByName(name)
	}
	return v
}

// stepFile is a one-scenario, one-tenor (or one-index) file whose month t
// value is base + t.
func stepFile(typ reflect.Type, base float64, months int) reflect.Value {
	rows := make([][]float64, months)
	for t := range rows {
		rows[t] = []float64{base + float64(t)}
	}
	if typ == ratesType {
		return reflect.ValueOf(&scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}}, Scenarios: []scenarios.Scenario{{Number: 1, Rates: rows}}})
	}
	return reflect.ValueOf(&scenarios.IndexLevels{Indices: []string{"X"}, Scenarios: []scenarios.IndexScenario{{Number: 1, Levels: rows}}})
}

// fileAt0 is a scenario file's month 0 value.
func fileAt0(v reflect.Value) float64 {
	switch f := v.Interface().(type) {
	case *scenarios.InterestRates:
		return f.Scenarios[0].Rate(0, 0)
	case *scenarios.IndexLevels:
		return f.Scenarios[0].Level(0, 0)
	}
	panic("not a scenario file")
}

// Every scenario file a Basis can hold is listed, and ShiftScenarios(m)
// shifts each listed one: on a basis holding a distinct file at every path
// (file i's month t is 1000i + t), each shifted path reads 1000i + m at
// month 0, each unshifted one 1000i; two blocks sharing a file still share
// the shifted one, and the basis itself is unchanged.
func TestShiftScenariosCoversBasis(t *testing.T) {
	paths, bad := scenarioPaths(reflect.TypeOf(Basis{}))
	for _, p := range bad {
		t.Errorf("Basis holds a scenario file at %s, which ShiftScenarios can't reach by copying fields: extend ShiftScenarios and this test", p)
	}
	listed := map[string]bool{}
	for _, p := range shiftedFields {
		listed[p] = true
	}
	for p := range unshiftedFields {
		listed[p] = true
	}
	found := map[string]bool{}
	for _, p := range paths {
		found[p] = true
		if !listed[p] {
			t.Errorf("Basis holds a scenario file at %s: shift it in ShiftScenarios and add it to shiftedFields (or to unshiftedFields, saying why)", p)
		}
	}
	for p := range listed {
		if !found[p] {
			t.Errorf("%s is listed but Basis holds no scenario file there", p)
		}
	}

	const m, months = 5, 20
	var b Basis
	bv := reflect.ValueOf(&b).Elem()
	for i, p := range paths {
		f := fieldAt(bv, p, true)
		f.Set(stepFile(f.Type(), 1000*float64(i+1), months))
	}
	// The dividends and the loans share one file, as two blocks reading the
	// projection's file do.
	b.PolicyLoans.InterestRates = b.Dividends.InterestRates
	sb := b.ShiftScenarios(m)
	sv := reflect.ValueOf(sb).Elem()
	for _, p := range paths {
		orig, got := fileAt0(fieldAt(bv, p, false)), fileAt0(fieldAt(sv, p, false))
		want := orig + m
		if _, ok := unshiftedFields[p]; ok {
			want = orig
		}
		if got != want {
			t.Errorf("ShiftScenarios(%d): %s month 0 = %v, want %v", m, p, got, want)
		}
	}
	if sb.PolicyLoans.InterestRates != sb.Dividends.InterestRates {
		t.Errorf("ShiftScenarios: a file the dividends and loans share became two files")
	}
}
