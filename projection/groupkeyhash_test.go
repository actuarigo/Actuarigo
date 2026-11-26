package projection

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/actuarigo/actuarigo/assumptions"
)

// keyOf is a record's grouping key, for tests (groupBy without a memo).
func (e *Engine) keyOf(mp *ModelPoint) (groupKey, error) {
	var k groupKey
	err := e.groupBy(mp, nil, &k)
	return k, err
}

// groupKeyLeaves calls f with every leaf field of the groupKey at v
// (exported or not, through sub-structs; time.Time is a leaf), by path.
func groupKeyLeaves(v reflect.Value, path string, f func(path string, leaf reflect.Value)) {
	t := v.Type()
	if t.Kind() != reflect.Struct || t == reflect.TypeFor[time.Time]() {
		f(path, v)
		return
	}
	for i := range t.NumField() {
		fv := v.Field(i)
		// Unexported fields (averaged) are set through their address.
		fv = reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem()
		groupKeyLeaves(fv, path+"."+t.Field(i).Name, f)
	}
}

// perturb sets leaf to a value other than its zero value: variant 1 or 2,
// which differ from each other.
func perturb(t *testing.T, path string, leaf reflect.Value, variant int) {
	switch leaf.Kind() {
	case reflect.String:
		leaf.SetString("x" + strconv.Itoa(variant))
	case reflect.Int, reflect.Int64, reflect.Int32, reflect.Int8, reflect.Int16:
		leaf.SetInt(int64(2 + variant))
	case reflect.Uint8, reflect.Uint, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		leaf.SetUint(uint64(2 + variant))
	case reflect.Float64:
		leaf.SetFloat(0.5 + float64(variant))
	case reflect.Bool:
		leaf.SetBool(variant == 1)
	case reflect.Pointer:
		leaf.Set(reflect.New(leaf.Type().Elem())) // a new address each time
	case reflect.Struct: // time.Time
		leaf.Set(reflect.ValueOf(time.Date(2020, time.Month(variant), 1, 0, 0, 0, 0, time.UTC)))
	default:
		t.Fatalf("groupKey%s: a %s leaf; teach perturb and keyHash about it", path, leaf.Kind())
	}
}

// leafOf is k's leaf at path.
func leafOf(k *groupKey, path string) reflect.Value {
	var leaf reflect.Value
	groupKeyLeaves(reflect.ValueOf(k).Elem(), "", func(p string, l reflect.Value) {
		if p == path {
			leaf = l
		}
	})
	return leaf
}

// Every field of the group key is in its hash: changing any one field
// alone changes the hash, whether the rest of the key is empty or every
// other field is set (a part of the key left empty is hashed as one value,
// so a field missing from the hash would hide behind it). Keys that are
// equal (==) hash equal: 0 and −0, a time by its instant, an empty part.
func TestGroupKeyHash(t *testing.T) {
	var zero, full groupKey
	var paths []string
	groupKeyLeaves(reflect.ValueOf(&zero).Elem(), "", func(path string, _ reflect.Value) { paths = append(paths, path) })
	if len(paths) < 100 {
		t.Fatalf("only %d leaves walked", len(paths))
	}
	for _, path := range paths {
		perturb(t, path, leafOf(&full, path), 1)
	}
	for variant, base := range []groupKey{zero, full} {
		h0 := base.hash()
		for _, path := range paths {
			k := base
			perturb(t, path, leafOf(&k, path), variant+1) // from empty, variant 1; from full (variant 1), variant 2
			if k == base {
				t.Fatalf("groupKey%s: perturbing it left the key equal", path)
			}
			if k.hash() == h0 {
				t.Errorf("groupKey%s is not in groupKey.hash (groupkeyhash.go), or not when the rest of its part is %s", path, map[bool]string{true: "empty", false: "set"}[base == zero])
			}
		}
	}
	a, b := groupKey{Face: 0}, groupKey{Face: math.Copysign(0, -1)}
	if a != b || a.hash() != b.hash() {
		t.Error("0 and −0 keys are equal but hash differently")
	}
	a.Annuity.Payment, b.Annuity.Payment = 0, math.Copysign(0, -1) // an empty part either way
	if a != b || a.hash() != b.hash() {
		t.Error("parts empty but for a −0 hash differently")
	}
	d := time.Date(2020, 5, 1, 0, 0, 0, 0, time.UTC)
	c1, c2 := groupKey{IssueDate: d}, groupKey{IssueDate: d.Add(0)}
	if c1 != c2 || c1.hash() != c2.hash() {
		t.Error("equal dates hash differently")
	}
}

// Two records that differ only in a field late in the key (in the hash's
// order and the struct's) still go to different model points, and a third
// equal to the first joins it: grouping compares the whole key.
func TestGroupSplitsOnLateKeyField(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, []float64{0.07, 0.05}, assumptions.AVMinimumCashValue{})
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 120, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	base := ModelPoint{ID: "A", PlanCode: "SPDA", Sex: assumptions.Male, IssueAge: 60, IssueDate: time.Date(2020, 3, 15, 0, 0, 0, 0, time.UTC),
		PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: 10000}
	base.AccountValue.Value = 11000
	for _, c := range []struct {
		name string
		set  func(mp *ModelPoint)
	}{
		{"premiums_paid", func(mp *ModelPoint) { x := 10000.0; mp.PremiumsPaid = &x }},
		{"premium_face", func(mp *ModelPoint) { x := 5000.0; mp.PremiumFace = &x }},
		{"loan_collateral", func(mp *ModelPoint) { x := 1.0; mp.Loans.Collateral = &x }},
		{"commission_paid", func(mp *ModelPoint) { x := 100.0; mp.CommissionPaid = &x }},
	} {
		other := base
		other.ID = "B"
		c.set(&other)
		third := base
		third.ID = "C"
		pairs := map[string]string{}
		src, err := e.Group(NewSliceSource([]ModelPoint{base, other, third}), nil, func(r, mp string) error { pairs[r] = mp; return nil })
		if err != nil {
			t.Fatal(err)
		}
		if st := src.Stats(); st.ModelPoints != 2 || pairs["A"] != "A" || pairs["B"] != "B" || pairs["C"] != "A" {
			t.Errorf("%s: records differing only in it grouped %v (%d model points), want A, B apart and C with A", c.name, pairs, st.ModelPoints)
		}
	}
}

// The key texts written without a builder for a record with nothing to
// write are the texts the builder writes: secondary guarantee values,
// FIA averages, riders.
func TestBlankKeyTexts(t *testing.T) {
	negZero := math.Copysign(0, -1)
	for i, u := range []UniversalLifeTerms{
		{},
		{ShadowAccountValues: []*float64{}},
		{SGPremiumsPaid: []*float64{nil}},
		{Grace: GraceTerms{ArrearsFees: negZero}},
		{Grace: GraceTerms{ArrearsCOI: negZero}},
		{SGLostGuarantees: []string{}},
		{SGFailedLastTest: []string{"a"}},
	} {
		if got, want := sgValuesText(&u), writeSGValues(&u); got != want {
			t.Errorf("secondary guarantee values %d: %q, want %q", i, got, want)
		}
	}
	for i, f := range []FIATerms{{}, {AverageSum: []*float64{}}, {AverageMonths: []*float64{nil}}} {
		var b strings.Builder
		for _, xs := range [][]*float64{f.AverageSum, f.AverageMonths, f.AverageStart} {
			for _, r := range xs {
				if r != nil {
					b.WriteString(strconv.FormatFloat(*r, 'g', -1, 64))
				}
				b.WriteString("|")
			}
			b.WriteString(";")
		}
		if got := fiaKeyOf(&f).Average; got != b.String() {
			t.Errorf("FIA averages %d: %q, want %q", i, got, b.String())
		}
	}
	if got := (RiderTerms{Attached: []RiderAttachment{}}).text(); got != "" {
		t.Errorf("no riders: %q", got)
	}
}
