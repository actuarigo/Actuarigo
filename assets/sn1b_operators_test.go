package assets

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SN1b §2.1, §2.3: for every number key of a class file (NumericKeys,
// which a stress takes over each class) and every source form the key can
// be given in (TB1b: a value, rules, a holdings column, its codes, a table
// by a holding key and along each holdings index the key declares; a list
// by year), a base on that form with a stress's {times: 1.5} over it
// either loads to 1.5 × the base's values, or the key's form is in
// assetNoOperator with its reason and the stress is refused. No third
// outcome: an operator that loads and is ignored fails, whatever the list.

// assetNoOperator are the forms a stress cannot scale or add to, each
// with its reason (to be reviewed, as SN1a's sensitivityNoOperator
// is), by "key form". None today: a table read (TB1b) takes the operator
// since SN1a (yamlx keeps it as the read's apply:, the holdings table's
// read applies it to each value, after interpolation).
var assetNoOperator = map[string]string{}

// classValues reads a key's values off a loaded class file for holding h:
// its value (a rule list's, a column's), each value along its table's
// index, or the list.
var classValues = map[string]func(a *ClassAssumptions, h assumptions.Holding) ([]float64, error){
	"investment_expense":                 rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.expense }),
	"defaults.rate":                      rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.rate }),
	"calls.threshold":                    rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.callThreshold }),
	"extension.trigger":                  rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.extension.Trigger }),
	"extension.share":                    rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.extension.Share }),
	"extension.months":                   rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.extension.Months }),
	"extension.refinance_term_years":     rulesValues(func(a *ClassAssumptions) *assumptions.HoldingRules[float64] { return &a.extension.RefinanceTermYears }),
	"defaults.scalar_by_projection_year": func(a *ClassAssumptions, _ assumptions.Holding) ([]float64, error) { return a.scalars, nil },
	"prepayment.cpr": func(a *ClassAssumptions, h assumptions.Holding) ([]float64, error) {
		if s := a.cpr.Schedule(h); s != nil {
			return s.Values, nil
		}
		x, err := a.cpr.ForHolding(h)
		return x, err
	},
}

func rulesValues(r func(a *ClassAssumptions) *assumptions.HoldingRules[float64]) func(a *ClassAssumptions, h assumptions.Holding) ([]float64, error) {
	return func(a *ClassAssumptions, h assumptions.Holding) ([]float64, error) {
		if s := r(a).Schedule(h); s != nil {
			return s.Values, nil
		}
		x, err := r(a).ForHolding(h)
		return []float64{x}, err
	}
}

// classForm is a key's base written in one source form: the YAML of its
// value and the table file's text ("" for none).
type classForm struct{ name, value, table string }

// classForms are the forms a key of the type (a number's rules, a list's
// rules, a plain list) can be given in, with base values x (a number's) or
// list (a list's), and the holdings indexes its tag declares.
func classForms(list bool, rules bool, indexes []string, x float64) []classForm {
	v := yamlx.FormatNumber(x)
	v2 := yamlx.FormatNumber(2 * x)
	if !rules { // a plain list by year
		return []classForm{{"list", "[" + v + ", " + v2 + "]", ""}}
	}
	one := v
	if list {
		one = "[" + v + ", " + v2 + "]"
	}
	out := []classForm{
		{"value", one, ""},
		{"rules", "[{rating: B, value: " + v2 + "}, {value: " + one + "}]", ""},
		{"table by rating", "{from_table: t.csv}", "rating,value\nA," + v + "\nB," + v2 + "\n"},
	}
	if !list {
		out = append(out,
			classForm{"holdings column", "{from_holdings: x, default: " + v2 + "}", ""},
			classForm{"holdings codes", "{from_holdings: c, codes: {a: " + v + ", b: " + v2 + "}, default: " + v2 + "}", ""},
			classForm{"rules reading a column", "[{rating: B, value: " + v2 + "}, {from_holdings: x}]", ""})
	}
	start := map[string]int{assumptions.IndexLoanAge: 0, assumptions.IndexYearsToMaturity: 0, assumptions.IndexTimeHeld: 0, assumptions.IndexProjectionYear: 1, assumptions.IndexCalendarYear: 2026}
	for _, ix := range indexes {
		out = append(out, classForm{"table by " + ix, "{from_table: t.csv}", fmt.Sprintf("%s,value\n%d,%s\n%d,%s\n", ix, start[ix], v, start[ix]+3, v2)})
		if ix == assumptions.IndexYearsToMaturity {
			out = append(out, classForm{"table by " + ix + ", interpolated", "{from_table: t.csv, between: interpolate}", fmt.Sprintf("%s,value\n0,%s\n3,%s\n", ix, v, v2)})
		}
	}
	return out
}

// base values each key loads with (each within its key's checks, and
// still within them × 1.5).
var classBase = map[string]float64{
	"investment_expense": 0.001, "defaults.rate": 0.002, "calls.threshold": 0.01, "extension.trigger": 0.01, "extension.share": 0.3,
	"extension.months": 24, "extension.refinance_term_years": 10, "defaults.scalar_by_projection_year": 1.2, "prepayment.cpr": 0.02,
}

// fieldOf is the struct field at a dotted key of a shape.
func fieldOf(t reflect.Type, key string) (reflect.StructField, bool) {
	head, rest, nested := strings.Cut(key, ".")
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if name, _, _ := strings.Cut(f.Tag.Get("yaml"), ","); name == head {
			if !nested {
				return f, true
			}
			return fieldOf(f.Type, rest)
		}
	}
	return reflect.StructField{}, false
}

func TestAssetOperatorOnEverySource(t *testing.T) {
	keys := NumericKeys(ClassFileShape())
	var names []string
	for _, k := range keys {
		names = append(names, k.Key)
	}
	var have []string
	for k := range classValues {
		have = append(have, k)
	}
	slices.Sort(have)
	sorted := slices.Sorted(slices.Values(names))
	if !slices.Equal(have, sorted) {
		t.Fatalf("classValues covers %v, the class file's number keys are %v", have, sorted)
	}
	// The stress's shape and the loader's own take the same number keys.
	for _, shape := range []any{PortfolioLayerShape(), classKeys{}} {
		var got []string
		for _, k := range NumericKeys(shape) {
			got = append(got, k.Key)
		}
		if !slices.Equal(got, names) {
			t.Errorf("%T: number keys %v, a class file's %v", shape, got, names)
		}
	}
	used := map[string]bool{}
	for _, k := range keys {
		f, _ := fieldOf(reflect.TypeOf(ClassFileShape()), k.Key)
		rules := f.Type != reflect.TypeFor[[]float64]()
		var indexes []string
		if tag := f.Tag.Get("indexes"); tag != "" {
			indexes = strings.Split(tag, ",")
		}
		// The holding: rated A, its column x the base's value × 3.
		h := assumptions.Holding{ID: "A1", Kind: "bonds", Rating: "A", Attrs: map[string]string{"x": yamlx.FormatNumber(3 * classBase[k.Key]), "c": "a"}}
		if k.Key == "extension.share" {
			h.Attrs["x"] = "0.6" // so 1.5 × it is at most 1
		}
		for _, form := range classForms(k.List, rules, indexes, classBase[k.Key]) {
			name := k.Key + " " + form.name
			t.Run(name, func(t *testing.T) {
				d := newPoolDir(t)
				if form.table != "" {
					d.write("t.csv", form.table)
				}
				body := func(v string) string {
					top, leaf, nested := strings.Cut(k.Key, ".")
					if nested {
						return top + ": {" + leaf + ": " + v + "}\n"
					}
					return top + ": " + v + "\n"
				}
				base, err := LoadClassAssumptions(d.write("base.yaml", body(form.value)), nil)
				if err != nil {
					t.Fatalf("the base does not load: %v", err)
				}
				was, err := classValues[k.Key](base, h)
				if err != nil {
					t.Fatalf("the base's value: %v", err)
				}
				stressed, err := LoadClassAssumptions(d.write("base.yaml", body(form.value)), []yamlx.Layer{{Path: d.write("up.yaml", body("{times: 1.5}"))}})
				reason, listed := assetNoOperator[name]
				used[name] = listed
				switch {
				case err != nil && listed:
					return // refused, and listed with its reason
				case err != nil:
					t.Fatalf("refused, and not in assetNoOperator: %v", err)
				}
				got, err := classValues[k.Key](stressed, h)
				if err != nil {
					t.Fatal(err)
				}
				want := make([]float64, len(was))
				for i, x := range was {
					want[i] = 1.5 * x
				}
				same := len(got) == len(want)
				for i := 0; same && i < len(got); i++ {
					same = near(got[i], want[i], 1e-12)
				}
				if !same {
					t.Fatalf("loads to %v over %v: the operator is ignored or misapplied (want %v)", got, was, want)
				}
				if listed {
					t.Fatalf("loads to 1.5 × the base, and is listed in assetNoOperator (%s): remove it", reason)
				}
			})
		}
	}
	for name := range assetNoOperator {
		if _, ok := used[name]; !ok {
			t.Errorf("assetNoOperator lists %q, which is no key's form", name)
		}
	}
}

// SN1b §5: a table a stress's layer names is read from beside the layer,
// not from the class's file it merges over (a stress's own copy of a
// table is in its folder's tables/).
func TestStressTableBesideTheStress(t *testing.T) {
	d := newPoolDir(t)
	d.write("cls/t.csv", "rating,value\nA,0.001\n")
	d.write("sens/tables/t_up.csv", "rating,value\nA,0.004\n")
	base := d.write("cls/c.yaml", "investment_expense: {from_table: t.csv}\n")
	layer := d.write("sens/up.yaml", "investment_expense: {from_table: tables/t_up.csv}\n")
	a, err := LoadClassAssumptions(base, ClassLayers([]yamlx.Layer{{Path: layer}}))
	if err != nil {
		t.Fatal(err)
	}
	if x, err := a.expense.ForHolding(assumptions.Holding{ID: "A1", Kind: "bonds", Rating: "A"}); err != nil || x != 0.004 {
		t.Errorf("the stress's table: %v %v", x, err)
	}
	if a, err = LoadClassAssumptions(base, nil); err != nil || a.expense.Table() != "t.csv" {
		t.Errorf("the class's own table: %v %v", a.expense.Table(), err)
	}
}
