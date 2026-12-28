package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

const bonusCVKey = "dividends.bonus.cash_value_rate.table"

// The fields whose loader takes only a table file (no number in place of
// the file) are read from the loader, never listed by hand: today the bonus
// cash value table alone (K56). The PUA cash value table, whose loader
// takes a flat rate, is not one. The flag reaches the page in the schema.
func TestNoFlatRateFieldsFromLoader(t *testing.T) {
	var got []string
	for _, f := range assumptionFields {
		if f.NoFlatRate {
			got = append(got, f.Key)
		}
		si, ok := assumptions.StandardInputOf(f.Key)
		if want := ok && f.Kind == kindVPath && !si.FlatRate; f.NoFlatRate != want {
			t.Errorf("%s: no_flat_rate %v, the loader says %v", f.Key, f.NoFlatRate, want)
		}
	}
	if !slices.Equal(got, []string{bonusCVKey}) {
		t.Errorf("fields taking only a table file: %v, want [%s]", got, bonusCVKey)
	}
	if si, ok := assumptions.StandardInputOf("dividends.pua_cash_value_rate.table"); !ok || !si.FlatRate {
		t.Errorf("the PUA cash value table takes a flat rate: %+v %v", si, ok)
	}
	raw, err := json.Marshal(assumptionFields)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"key":"`+bonusCVKey+`"`) || strings.Count(string(raw), `"no_flat_rate":true`) != 1 {
		t.Errorf("the schema does not carry no_flat_rate on the bonus cash value table alone")
	}
}

// bonusSens is a named sensitivity over the reversionary bonus endowment
// (cash_value_rate: {table: par/bonus_cv_years.csv}) in a folder of its own,
// sens/<name>.yaml, with the two bonus cash value tables copied to par/ so
// a table the sensitivity picks is named relative to its own folder. It
// gives the file, its base and the folder.
func bonusSens(t *testing.T, own string) (file, base, dir string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir = t.TempDir()
	os.MkdirAll(filepath.Join(dir, "par"), 0o755)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	for _, n := range []string{"bonus_cv_years.csv", "bonus_cv_attained.csv"} {
		raw, err := os.ReadFile(filepath.Join(td, "par", n))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "par", n), raw, 0o644)
	}
	base = filepath.Join(td, "bonus_endowment_uk.yaml")
	file = filepath.Join(dir, "sens", "s.yaml")
	if err := os.WriteFile(file, []byte("format_version: 2\n\nextends: "+base+"\n"+own), 0o644); err != nil {
		t.Fatal(err)
	}
	return file, base, dir
}

// saveBonusCV saves the sensitivity as the page does, with the bonus cash
// value table set to v (nil: left at the base) and blanked when blank.
func saveBonusCV(t *testing.T, file string, v any, blank bool, ops map[string]fieldOp) map[string]any {
	t.Helper()
	d := getOverrides(t, file, "endowment")
	values := viaJSON(t, d.Values)
	overrides := slices.Clone(d.Overrides)
	if v != nil || blank {
		values[bonusCVKey] = v
		if !slices.Contains(overrides, bonusCVKey) {
			overrides = append(overrides, bonusCVKey)
		}
	} else {
		overrides = slices.DeleteFunc(overrides, func(k string) bool { return k == bonusCVKey })
	}
	req := docReq{Kind: docLiability, Path: file, Product: "endowment", Values: values, Extends: d.ExtendsPath, Overrides: overrides, Operators: ops}
	if blank {
		req.Blanked = []string{bonusCVKey}
	}
	return apiSaveDoc(t, fixtureRun(t, file), req)
}

// flat is one rule for every policy, as the page sends a value.
func bonusRule(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

func bonusErrs(out map[string]any) string {
	raw, _ := json.Marshal(out["errors"])
	return string(raw)
}

// K56: a number given where only a table file loads (in place of the
// file, as a typed text, as a rule's value or a code's table) or a scale
// is refused before anything is written: the sensitivity and its base stay
// byte for byte, the save says "not saved" (saved false) at the field's
// own label, and the run's files still load.
func TestBonusCashValueRefusesRates(t *testing.T) {
	for name, c := range map[string]struct {
		v    any
		ops  map[string]fieldOp
		want string
	}{
		"number":       {v: bonusRule(0.04), want: "single rate (0.04)"},
		"typed text":   {v: bonusRule("0.04"), want: "single rate (0.04)"},
		"bare number":  {v: 0.04, want: ""},
		"rule's value": {v: []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": 0.04}, map[string]any{"when": map[string]any{}, "value": "../par/bonus_cv_years.csv"}}, want: "rule 1: takes a table file"},
		"code's table": {v: []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_inforce": "cohort_code", "codes": map[string]any{"A": 0.04}, "default": "../par/bonus_cv_years.csv"}}}, want: "code A: takes a table file"},
		"scaled":       {ops: map[string]fieldOp{bonusCVKey: {Op: "times", Operand: 2}}, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			file, base, _ := bonusSens(t, "")
			before, baseBefore := read(t, file), read(t, base)
			if _, err := assumptions.LoadBasis(file); err != nil {
				t.Fatalf("set-up: the sensitivity does not load: %v", err)
			}
			v := c.v
			if c.ops != nil {
				v = bonusRule("../par/bonus_cv_years.csv")
			}
			out := saveBonusCV(t, file, v, false, c.ops)
			if out["saved"] != false || out["ok"] != false {
				t.Fatalf("saved: %v", out)
			}
			if got := read(t, file); got != before {
				t.Errorf("the sensitivity changed:\n%s", got)
			}
			if read(t, base) != baseBefore {
				t.Error("the base changed")
			}
			msg := bonusErrs(out)
			if !strings.Contains(msg, c.want) || !strings.Contains(msg, "Bonus cash value table") || strings.Contains(msg, bonusCVKey) {
				t.Errorf("errors %s: want the field's label and %q, never the key", msg, c.want)
			}
			if _, err := assumptions.LoadBasis(file); err != nil {
				t.Errorf("the sensitivity no longer loads: %v", err)
			}
		})
	}
}

// A table picked (another bonus table, named relative to the sensitivity's
// own folder, or a rule list of tables) saves and loads, reads back as the
// table, and the basis loads that table: the same cash values as the
// table loaded directly, and not the base's.
func TestBonusCashValueTables(t *testing.T) {
	file, _, dir := bonusSens(t, "")
	attained, err := assumptions.LoadBonusCashValuesCSV(filepath.Join(dir, "par", "bonus_cv_attained.csv"))
	if err != nil {
		t.Fatal(err)
	}
	years, err := assumptions.LoadBonusCashValuesCSV(filepath.Join(dir, "par", "bonus_cv_years.csv"))
	if err != nil {
		t.Fatal(err)
	}
	out := saveBonusCV(t, file, bonusRule("../par/bonus_cv_attained.csv"), false, nil)
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	if got := read(t, file); !strings.Contains(got, "table: ../par/bonus_cv_attained.csv") {
		t.Errorf("saved:\n%s", got)
	}
	d := getOverrides(t, file, "endowment")
	if !slices.Contains(d.Overrides, bonusCVKey) || !strings.Contains(toJSONText(d.Values[bonusCVKey]), "bonus_cv_attained.csv") {
		t.Errorf("read back: overrides %v, value %v", d.Overrides, d.Values[bonusCVKey])
	}
	b, err := assumptions.LoadBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := b.Dividends.Bonus.CashValueRate.For(assumptions.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, attained) || reflect.DeepEqual(got, years) {
		t.Error("the sensitivity does not read the table picked")
	}

	// Varies by: a table for each value, each named as picked.
	rules := []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": "../par/bonus_cv_attained.csv"}, map[string]any{"when": map[string]any{}, "value": "../par/bonus_cv_years.csv"}}
	if out := saveBonusCV(t, file, rules, false, nil); out["saved"] != true || out["ok"] != true {
		t.Fatalf("rules: %v", out)
	}
	b, err = assumptions.LoadBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	for sex, want := range map[assumptions.Sex]*assumptions.BonusCashValues{assumptions.Female: attained, assumptions.Male: years} {
		if got, err := b.Dividends.Bonus.CashValueRate.For(assumptions.Policy{Sex: sex}); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: not the table of its rule (%v)", sex, err)
		}
	}
}

// Base and Default: back to the base writes nothing of the key (the base's
// table read), Default writes it blank (attached bonuses have no cash
// value); both load. A number the file already held is not the save's: an
// unrelated edit still saves.
func TestBonusCashValueBaseAndDefault(t *testing.T) {
	file, _, _ := bonusSens(t, "dividends:\n  bonus:\n    cash_value_rate: {table: ../par/bonus_cv_attained.csv}\n")
	if out := saveBonusCV(t, file, nil, false, nil); out["saved"] != true || out["ok"] != true {
		t.Fatalf("base: %v", out)
	}
	if got := read(t, file); strings.Contains(got, "cash_value_rate") {
		t.Errorf("back to the base still writes the key:\n%s", got)
	}
	b, err := assumptions.LoadBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	if cv, _ := b.Dividends.Bonus.CashValueRate.For(assumptions.Policy{}); cv == nil {
		t.Error("back to the base: no bonus cash values (want the base's table)")
	}
	if out := saveBonusCV(t, file, nil, true, nil); out["saved"] != true || out["ok"] != true {
		t.Fatalf("default: %v", out)
	}
	if b, err = assumptions.LoadBasis(file); err != nil {
		t.Fatal(err)
	}
	if cv, _ := b.Dividends.Bonus.CashValueRate.For(assumptions.Policy{}); cv != nil {
		t.Errorf("Default: bonus cash values %v, want none\n%s", cv, read(t, file))
	}

	old, _, _ := bonusSens(t, "dividends:\n  bonus:\n    cash_value_rate: {table: 0.04}\n")
	d := getOverridesLoose(t, old)
	values := viaJSON(t, d.Values)
	values["basis_name"] = "edited"
	out := apiSaveDoc(t, fixtureRun(t, old), docReq{Kind: docLiability, Path: old, Product: "endowment", Values: values, Extends: d.ExtendsPath, Overrides: append(slices.Clone(d.Overrides), "basis_name")})
	if out["saved"] != true || !strings.Contains(read(t, old), "basis_name: edited") {
		t.Errorf("an unrelated edit to a file already holding a rate: %v", out)
	}
}

// A table that cannot be read (missing, or not a bonus cash value table) is
// never reported as saved and loading: as for any table of a product's
// file, the save says the file does not load and why (the missing file by
// name, a malformed one at the field's label).
func TestBonusCashValueUnreadableTables(t *testing.T) {
	for name, c := range map[string][2]string{"missing": {"../par/nope.csv", "nope.csv cannot be found"}, "malformed": {"../par/bad.csv", "Bonus cash value table"}} {
		t.Run(name, func(t *testing.T) {
			file, _, dir := bonusSens(t, "")
			os.WriteFile(filepath.Join(dir, "par", "bad.csv"), []byte("policy_year,rate\n1,abc\n"), 0o644)
			out := saveBonusCV(t, file, bonusRule(c[0]), false, nil)
			if out["ok"] != false || !strings.Contains(bonusErrs(out), c[1]) {
				t.Errorf("save: %v", out)
			}
		})
	}
}

// getOverridesLoose is getOverrides for a file that does not load.
func getOverridesLoose(t *testing.T, path string) docResp {
	t.Helper()
	return apiGetDoc(t, fixtureRun(t, path), docLiability, path, "endowment")
}

func toJSONText(v any) string { raw, _ := json.Marshal(v); return string(raw) }
