package assumptions

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SN1a §2 (SN1a_what_a_sensitivity_writes, P8): a
// sensitivity scales or adds to any number, whatever the base's source.
// TestOperatorOnEverySource writes, for every key of NumericKeys and every
// source form the loader takes on that key, a base on that form and a file
// over it with {times: 1.1}; the key, loaded as the run loads it (merged,
// decoded, its tables read), is 1.1 × the base's for every policy, or the
// key and form are in operatorRefused with the reason. No third outcome: an
// operator refused or ignored over a form the key takes fails.

// operatorRefused are the key and form pairs (key + " " + form) an
// operator cannot reach, each with why: to be reviewed. Empty: every
// number key takes × and + over every source it takes.
var operatorRefused = map[string]string{}

// sourceForm is a way a base gives a number key its value: the YAML after
// "key:", and the CSV it reads (named t.csv), for a number key and a list
// key (a vector by policy year).
type sourceForm struct {
	name               string
	number, list       string
	numberCSV, listCSV string
}

var sourceForms = []sourceForm{
	{name: "value", number: "0.02", list: "[0.02, 0.03, 0.04]"},
	{name: "rules", number: "[{plan: A, value: 0.02}, {value: 0.03}]", list: "[{plan: A, value: [0.02, 0.03]}, {value: [0.05]}]"},
	{name: "from_inforce", number: "{from_inforce: my_rate, default: 0.02}"},
	{name: "from_inforce codes", number: "{from_inforce: my_code, codes: {X: 0.02, Y: 0.04}, default: 0.03}"},
	{name: "rule from_inforce", number: "[{plan: A, from_inforce: my_rate, default: 0.02}, {value: 0.03}]"},
	{name: "from_table", number: "{from_table: t.csv}", numberCSV: "plan_code,value\nA,0.02\nB,0.03\n",
		list: "{from_table: t.csv}", listCSV: "plan_code,policy_year,rate\nA,1,0.02\nA,2,0.03\nB,1,0.04\nB,2,0.05\n"},
	{name: "from_table by attained age", list: "{from_table: t.csv}", listCSV: "attained_age,rate\n40,0.02\n41,0.03\n60,0.05\n"},
	{name: "from_table interpolated", list: "{from_table: t.csv, between: interpolate}", listCSV: "attained_age,rate\n40,0.02\n50,0.03\n60,0.05\n"},
	{name: "from_table by calendar year", list: "{from_table: t.csv}", listCSV: "calendar_year,rate\n2026,0.02\n2027,0.03\n2028,0.05\n"},
	{name: "from_table 2-D", list: "{from_table: t.csv}", listCSV: "attained_age,policy_year,rate\n40,1,0.02\n40,2,0.03\n41,1,0.04\n41,2,0.05\n"},
	{name: "rule from_table", number: "[{plan: A, from_table: t.csv}, {value: 0.03}]", numberCSV: "sex,value\nmale,0.02\nfemale,0.04\n",
		list: "[{plan: A, from_table: t.csv}, {value: [0.05]}]", listCSV: "policy_year,rate\n1,0.02\n2,0.03\n"},
}

// formPolicies are the records each form is read for.
var formPolicies = []Policy{
	{Sex: Male, IssueAge: 40, PlanCode: "A", Attrs: map[string]string{"my_rate": "0.05", "my_code": "X"}, Clock: PolicyClock{Start: 2026 * 12, Duration: 0}},
	{Sex: Female, IssueAge: 41, PlanCode: "B", Attrs: map[string]string{"my_rate": "", "my_code": "Y"}, Clock: PolicyClock{Start: 2026 * 12, Duration: 13}},
}

func TestOperatorOnEverySource(t *testing.T) {
	checked, skipped := map[string]int{}, 0
	for _, nk := range NumericKeys() {
		if strings.Contains(nk.Key, "[]") {
			continue // inside a list item: the list is replaced whole
		}
		for _, form := range sourceForms {
			body, csv := form.number, form.numberCSV
			if nk.List {
				body, csv = form.list, form.listCSV
			}
			if body == "" {
				continue
			}
			id := nk.Key + " " + form.name
			base, err := loadKeyForm(t, nk.Key, body, csv, "")
			if err != nil {
				skipped++ // the key does not take this form
				continue
			}
			sens, err := loadKeyForm(t, nk.Key, body, csv, "{times: 1.1}")
			reason, refused := operatorRefused[id]
			if err == nil {
				err = scaledBy(base, sens, 1.1)
			}
			switch {
			case err != nil && !refused:
				t.Errorf("%s: %v", id, err)
			case err == nil && refused:
				t.Errorf("%s takes the operator now: take it off operatorRefused (%s)", id, reason)
			case err == nil:
				checked[form.name]++
			}
		}
	}
	for _, f := range sourceForms {
		t.Logf("%4d keys × %s", checked[f.name], f.name)
	}
	t.Logf("%4d key and form pairs the loader does not take (skipped)", skipped)
	for _, want := range []string{"value", "rules", "from_inforce", "from_table", "rule from_table", "from_table by attained age"} {
		if checked[want] == 0 {
			t.Errorf("no key checked on %s", want)
		}
	}
}

// loadKeyForm writes a file setting key to body (and t.csv), with op over
// it in a file extending it when op is given, and returns the key's value
// for each of formPolicies as the loader reads it.
func loadKeyForm(t *testing.T, key, body, csv, op string) ([]any, error) {
	dir := t.TempDir()
	files := map[string]string{"base.yaml": nest(key, body)}
	if csv != "" {
		files["t.csv"] = csv
	}
	file := "base.yaml"
	if op != "" {
		files["child.yaml"] = "extends: base.yaml\n" + nest(key, op)
		file = "child.yaml"
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(dir, file), Options(nil))
	if err != nil {
		return nil, err
	}
	var f liabilityFile
	if err := doc.Decode(&f); err != nil {
		return nil, err
	}
	for _, err := range resolveTables(&f, filepath.Join(dir, file)) {
		return nil, err
	}
	if errs := PendingTables(&f); len(errs) > 0 {
		return nil, errs[0]
	}
	v, ok := keyField(reflect.ValueOf(&f), strings.Split(key, "."))
	if !ok {
		return nil, fmt.Errorf("%s: not decoded", key)
	}
	var out []any
	for _, p := range formPolicies {
		x, err := valueFor(v, p)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// keyField is the field of a decoded file at a dotted key (by yaml tag),
// through pointers; false when a block above it is nil.
func keyField(v reflect.Value, parts []string) (reflect.Value, bool) {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return v, false
		}
		v = v.Elem()
	}
	if len(parts) == 0 {
		return v, true
	}
	if v.Kind() != reflect.Struct {
		return v, false
	}
	for i := range v.NumField() {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
		if name == parts[0] {
			return keyField(v.Field(i), parts[1:])
		}
	}
	return v, false
}

// valueFor is a number field's value for a policy: a Varying's For, or the
// plain number or list.
func valueFor(v reflect.Value, p Policy) (any, error) {
	if m := v.Addr().MethodByName("For"); m.IsValid() {
		out := m.Call([]reflect.Value{reflect.ValueOf(p)})
		if err, _ := out[1].Interface().(error); err != nil {
			return nil, err
		}
		return out[0].Interface(), nil
	}
	return v.Interface(), nil
}

// scaledBy checks every value of sens is k × base's.
func scaledBy(base, sens []any, k float64) error {
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-12*math.Max(1, math.Abs(b)) }
	for i := range base {
		switch b := base[i].(type) {
		case float64:
			s, _ := sens[i].(float64)
			if !near(s, b*k) {
				return fmt.Errorf("policy %d: %v, want %v × %v", i+1, s, b, k)
			}
		case []float64:
			s, _ := sens[i].([]float64)
			if len(s) != len(b) {
				return fmt.Errorf("policy %d: %v, want %v × %v", i+1, s, b, k)
			}
			for j := range b {
				if !near(s[j], b[j]*k) {
					return fmt.Errorf("policy %d: %v, want %v × %v", i+1, s, b, k)
				}
			}
		default:
			return fmt.Errorf("policy %d: a %T", i+1, base[i])
		}
	}
	return nil
}
