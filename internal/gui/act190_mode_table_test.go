package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ACT-190: the check of a table picked for the premium mode reads words, as
// a run does: the modes in any case; a word that is no mode, or a number,
// is the table's error; a number input's table of words is one still.
func TestModeTableCheck(t *testing.T) {
	s := rateTableModel(t, map[string]string{
		"modes.csv":   "plan_code,value\nA,monthly\nB,Annual\n",
		"weekly.csv":  "plan_code,value\nA,monthly\nB,weekly\nC,weekly\n",
		"numbers.csv": "plan_code,value\nA,12\n",
	})
	for _, c := range []struct {
		key, shape, file string
		errs             int
		words            string
	}{
		{premiumModeKey, "", "modes.csv", 0, ""},
		{premiumModeKey, "text", "modes.csv", 0, ""}, // the field's own check, on a saved pick
		{premiumModeKey, "", "weekly.csv", 1, `"weekly" must be annual, semiannual, quarterly, monthly or single`},
		{premiumModeKey, "", "numbers.csv", 1, `"12" must be annual`},
		{"mortality.scalar", "", "modes.csv", 2, `"monthly" is not a number`},
	} {
		got := postRateTableCheck(t, s, rateTableCheckReq{Line: "no_file", Key: c.key, File: c.file, Shape: c.shape})
		if len(got.Errors) != c.errs || !strings.Contains(strings.Join(got.Errors, "\n"), c.words) {
			t.Errorf("%s on %s: %q, want %d with %q", c.key, c.file, got.Errors, c.errs, c.words)
		}
	}
}

// The same check of a Varies by rule's own table: a word that is no mode is
// the table's error, unless the rule's conditions leave its row out, as a
// run does; a table of modes has none.
func TestModeRuleTableCheck(t *testing.T) {
	s := rateTableModel(t, map[string]string{
		"modes.csv":   "plan_code,value\nA,monthly\nB,Annual\n",
		"weekly.csv":  "plan_code,value\nA,monthly\nB,weekly\n",
		"numbers.csv": "plan_code,value\nA,12\n",
	})
	for _, c := range []struct {
		file  string
		rule  map[string]any
		errs  int
		words string
	}{
		{"modes.csv", map[string]any{"sex": "F"}, 0, ""},
		{"weekly.csv", map[string]any{"sex": "F"}, 1, `"weekly" must be annual, semiannual, quarterly, monthly or single`},
		{"weekly.csv", map[string]any{"plan": "A"}, 0, ""},
		{"numbers.csv", map[string]any{"sex": "F"}, 1, `"12" must be annual`},
	} {
		got := postRateTableCheck(t, s, rateTableCheckReq{Line: "no_file", Key: premiumModeKey, File: c.file, Rule: c.rule})
		if len(got.Errors) != c.errs || !strings.Contains(strings.Join(got.Errors, "\n"), c.words) {
			t.Errorf("%s for %v: %q, want %d with %q", c.file, c.rule, got.Errors, c.errs, c.words)
		}
	}
}

// A mode the product does not take (single on a preneed), given by a table
// or typed, is refused as any value its field cannot take is (ACT-258): the
// file as it was. A table of modes it takes saves.
func TestModeRefusedFileKept(t *testing.T) {
	path := fieldCopy(t, "liability_assumptions.yaml")
	for name, text := range map[string]string{"single.csv": "plan_code,value\nSP,single\nMP3,monthly\n", "modes.csv": "plan_code,value\nSP,annual\nMP3,monthly\n"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := fixtureRun(t, path)
	save := func(rule map[string]any) map[string]any {
		return act258Save(t, s, act258Case{product: "preneed", key: premiumModeKey}, path, []any{rule}, false)
	}
	table := func(f string) map[string]any {
		return map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": f}}
	}
	before, _ := os.ReadFile(path)
	for name, rule := range map[string]map[string]any{"a table": table("single.csv"), "a value": act258Rule(nil, "single")} {
		r := save(rule)
		after, _ := os.ReadFile(path)
		if r["saved"] != false || r["refused"] != true || !bytes.Equal(before, after) {
			t.Errorf("single from %s: saved %v refused %v, file kept %v", name, r["saved"], r["refused"], bytes.Equal(before, after))
		}
		if got := joinedErrors(r); !strings.Contains(got, "single applies to a deferred annuity (FDA, FIA) only") {
			t.Errorf("single from %s: %q", name, got)
		}
		os.WriteFile(path, before, 0o644)
	}
	if r := save(table("modes.csv")); r["saved"] != true || r["ok"] != true {
		t.Fatalf("a table of modes: %v", joinedErrors(r))
	}
	d := apiGetDoc(t, s, docLiability, path, "preneed")
	got, _ := viaJSON(t, d.Values)[premiumModeKey].([]any)
	if len(got) != 1 || !reflect.DeepEqual(got[0].(map[string]any)["raw"], table("modes.csv")["raw"]) {
		t.Errorf("reopened as %v", got)
	}
}
