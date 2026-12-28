package gui

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A save is never refused for a value that was wrong in the file before it
// (ACT-425), wherever the save leaves it: a rule put above it moves its
// place, and the check of one value may hide another's. A wrong value the
// save sets is refused still, also one the file already holds elsewhere.
func TestSaveKeepsWhatWasWrong(t *testing.T) {
	td := t.TempDir()
	raw := read(t, "../../testdata/liability_assumptions_fia.yaml")
	const to = "      to_policy_year: 1\n"
	if strings.Count(raw, to) != 1 {
		t.Fatal("the fixture moved")
	}
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	raw = strings.ReplaceAll(raw, "../tables", filepath.ToSlash(tables))
	const bad = "      to_policy_year: [{sex: male, value: 2}, {value: -3}]\n"
	manyWrong := "" // more than the load check names
	for i := range 25 {
		manyWrong += fmt.Sprintf("{issue_age: %d, value: %d}, ", 30+i, -1-i)
	}
	for _, c := range []struct {
		name, was, is string
		saved         bool
	}{
		{"a rule put above a wrong one", bad, "      to_policy_year: [{sex: male, value: 2}, {sex: female, value: 4}, {value: -3}]\n", true},
		{"a rule above a wrong one removed", bad, "      to_policy_year: [{value: -3}]\n", true},
		{"another number of the item changed", bad, bad + "      from_policy_year: 2\n", true},
		{"the from year put right, the to year wrong too", "      from_policy_year: -2\n      to_policy_year: -3\n", "      from_policy_year: 1\n      to_policy_year: -3\n", true},
		{"the to year put right, the from year wrong too", "      from_policy_year: -2\n      to_policy_year: -3\n", "      from_policy_year: -2\n      to_policy_year: 3\n", true},
		{"a rule whose condition is the wrong value's number", "      to_policy_year: [{issue_age: [0, 40], value: 3}, {value: -3}]\n", "      to_policy_year: [{issue_age: [0, 40], value: 3}, {issue_age: [41, 50], value: 4}, {value: -3}]\n", true},
		{"an item before a wrong one removed", "      to_policy_year: 1\n    - {name: Wrong, charged_on: premium, rate: 0.1, to_policy_year: -3}\n    - {name: Last, charged_on: premium, rate: 0.1, to_policy_year: -4}\n", "      to_policy_year: 1\n    - {name: Last, charged_on: premium, rate: 0.1, to_policy_year: -4}\n", true},
		{"one of many wrong rules put right", "      to_policy_year: [" + manyWrong + "{value: 1}]\n", "      to_policy_year: [" + strings.Replace(manyWrong, "value: -1}", "value: 1}", 1) + "{value: 1}]\n", true},
		{"the wrong value put right in one item and typed in another", "      to_policy_year: -3\n    - {name: Second, charged_on: premium, rate: 0.1, to_policy_year: 2}\n", "      to_policy_year: 3\n    - {name: Second, charged_on: premium, rate: 0.1, to_policy_year: -3}\n", false},
		{"the wrong value moved to another rule", bad, "      to_policy_year: [{sex: male, value: -3}, {value: 2}]\n", false},
		{"two items swapped", "      to_policy_year: -3\n    - {name: Second, charged_on: premium, rate: 0.1, to_policy_year: 2}\n", "      to_policy_year: -3\n    - {name: Second, charged_on: premium, rate: 0.1, to_policy_year: 4}\n", true},
		{"a wrong item renamed", "      to_policy_year: 1\n    - {name: Second, charged_on: premium, rate: 0.1, to_policy_year: -3}\n", "      to_policy_year: 1\n    - {name: Other, charged_on: premium, rate: 0.1, to_policy_year: -3}\n", true},
		{"a wrong rule's condition changed", "      to_policy_year: [{issue_age: [0, 40], value: -3}, {value: 2}]\n", "      to_policy_year: [{issue_age: [0, 45], value: -3}, {value: 2}]\n", true},
		{"one wrong value now by rules", "      to_policy_year: -3\n", "      to_policy_year: [{sex: male, value: 2}, {value: -3}]\n", true},
		{"a second wrong rule", bad, "      to_policy_year: [{sex: male, value: -4}, {value: -3}]\n", false},
		{"the same wrong value in a second rule", bad, "      to_policy_year: [{sex: male, value: -3}, {sex: female, value: 1}, {value: -3}]\n", false},
		{"the same wrong value at the other year", "      to_policy_year: -3\n", "      from_policy_year: -3\n      to_policy_year: -3\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, b := filepath.Join(td, "a.yaml"), filepath.Join(td, "b.yaml")
			was := strings.Replace(raw, to, c.was, 1)
			for file, text := range map[string]string{a: was, b: strings.Replace(raw, to, c.is, 1)} {
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s := noMemory(&Server{})
			typed := (&replayDoc{s: s, kind: docLiability, product: "fia", path: b}).open(t)
			req := reqFrom((&replayDoc{s: s, kind: docLiability, product: "fia", path: a}).open(t), "fia")
			req.Values, req.On = typed.Values, typed.On
			out := apiSaveDoc(t, s, req)
			if out["saved"] != c.saved {
				t.Errorf("saved %v: %s", out["saved"], joinedErrors(out))
			}
			if kept := read(t, a) == was; kept == c.saved {
				t.Errorf("the file kept %v", kept)
			}
		})
	}
}

// What the save set is its own, whatever the check of the old file came to:
// a number first checked for what the save switched on, or for an error put
// right, is not (a blank in a list too), nor is one of the base's.
func TestRefusedValuesByWhatIsSet(t *testing.T) {
	refused := func(key string, v any, text string) error {
		return yamlx.Worded(text, &yamlx.ValueError{Key: key, Value: v, Rule: "is refused"})
	}
	blank := func(line, n int) error {
		return refused("lapse.rates_by_policy_year", "", fmt.Sprintf("/m/basis.yaml:%d: lapse.rates_by_policy_year: number %d in the list is blank", line, n))
	}
	improved := func() error {
		return refused("rate", 5.0, "mortality.improvement: rate = 5 must be between -1 and 1")
	}
	inTable := func() error {
		return refused("lapse.rates_by_policy_year[1]", 1.7, "lapse.rates_by_policy_year[1] = 1.7 is outside [0, 1]")
	}
	other := errors.New("lapse: something else")
	for _, c := range []struct {
		name          string
		was, now      string
		before, after error
		refused       int
	}{
		{"switched on, untouched", "a: {on: false, limit: 5}", "a: {on: true, limit: 5}", other, refused("a.limit", 5.0, "a.limit = 5 is refused"), 0},
		{"made wrong by what the save set beside it", "a: {rate: 1, limit: 5}", "a: {limit: 5}", nil, refused("a.limit", 5.0, "a.limit = 5 goes with a rate"), 1},
		{"switched on, typed", "a: {on: false, limit: 1}", "a: {on: true, limit: 5}", nil, refused("a.limit", 5.0, "a.limit = 5 is refused"), 1},
		{"the same key and number elsewhere", "mortality: {improvement: {rate: 0.01}}\nfee: {rate: 5}", "mortality: {improvement: {rate: 5}}\nfee: {rate: 1}", other, improved(), 1},
		{"a right number of the same key set elsewhere", "mortality: {improvement: {rate: 5}}\nfee: {rate: 1}", "mortality: {improvement: {rate: 5}}\nfee: {rate: 5}", other, improved(), 0},
		{"a blank moved down the file", "lapse: {rates_by_policy_year: [0.1, null]}", "a: 1\nlapse: {rates_by_policy_year: [0.1, null]}", blank(12, 2), blank(15, 2), 0},
		{"a blank moved down its list", "lapse: {rates_by_policy_year: [0.1, null]}", "lapse: {rates_by_policy_year: [0.2, 0.1, null]}", blank(12, 2), blank(12, 3), 0},
		{"a blank more", "lapse: {rates_by_policy_year: [0.1, null]}", "lapse: {rates_by_policy_year: [null, 0.1, null]}", blank(12, 2), errors.Join(blank(12, 1), blank(12, 3)), 1},
		{"the base's, its check hidden before", "a: 1", "a: 2", other, refused("b.limit", 5.0, "b.limit = 5 is refused"), 0},
		{"a key said in other words", "plt: {steps: [[1.5, 0.1]]}", "plt: {steps: [[1.5, 7]]}", nil, refused("shock lapse", 7.0, "plt: shock lapse = 7 is refused"), 1},
		{"wrong in the product's table, now a copy of it", "a: 1", "a: 1\nlapse: {rates_by_policy_year: {from_table: x.csv}}", inTable(), inTable(), 0},
		{"wrong in a table picked", "a: 1", "a: 1\nlapse: {rates_by_policy_year: {from_table: x.csv}}", nil, inTable(), 1},
		{"a file that loaded, no text to compare", "", "", nil, improved(), 1},
	} {
		doc := func(text string) map[string]any {
			if text == "" {
				return nil
			}
			return parsedDoc([]byte(text))
		}
		got := 0
		if err := refusedValues(c.before, c.after, doc(c.was), doc(c.now)); err != nil {
			got = strings.Count(err.Error(), "\n") + 1
		}
		if got != c.refused {
			t.Errorf("%s: %d refused, want %d", c.name, got, c.refused)
		}
	}
}

// The same over other parts of a file: what the save types is refused,
// what it leaves is not, table files included.
func TestSaveKeepsWhatWasWrongAcrossTheFile(t *testing.T) {
	td := t.TempDir()
	base := read(t, "../../testdata/liability_assumptions.yaml")
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	base = strings.ReplaceAll(base, "../tables", filepath.ToSlash(tables))
	for name, text := range map[string]string{"a.csv": "sex,value\nM,2\nF,-3\n", "b.csv": "sex,value\nM,2\nF,-3\n"} {
		if err := os.WriteFile(filepath.Join(td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const paid = "paid_up_lapse:\n  additive: 5\n"
	items := func(a, b string) string {
		return "commissions:\n  items:\n    - {name: One, charged_on: premium, rate: 0.1, to_policy_year: " + a + "}\n    - {name: Two, charged_on: premium, rate: 0.1, to_policy_year: " + b + "}\n"
	}
	for _, c := range []struct {
		name, was, is string
		saved         bool
	}{
		{"a choice changed beside a wrong value", "eti_election: 0\n" + paid, "eti_election: 1\n" + paid, true},
		{"a choice changed beside a wrong rule", "eti_election: 0\npaid_up_lapse:\n  additive: [{sex: male, value: 5}, {value: 0}]\n", "eti_election: 1\npaid_up_lapse:\n  additive: [{sex: male, value: 5}, {value: 0}]\n", true},
		{"a choice changed and the wrong value typed", "eti_election: 0\npaid_up_lapse:\n  additive: 0.01\n", "eti_election: 1\n" + paid, false},
		{"one table put right, another picked", items("{from_table: a.csv}", "2"), items("2", "{from_table: b.csv}"), false},
		{"a wrong table beside a wrong one", items("{from_table: a.csv}", "2"), items("{from_table: a.csv}", "{from_table: b.csv}"), false},
		{"a wrong table left", items("{from_table: a.csv}", "2"), items("{from_table: a.csv}", "3"), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var kept []string
			skip := false
			for _, l := range strings.Split(base, "\n") { // without the keys the case gives
				if l != "" && l[0] != ' ' && l[0] != '#' {
					key := strings.SplitN(l, ":", 2)[0]
					skip = strings.Contains("\n"+c.was, "\n"+key+":")
				}
				if !skip {
					kept = append(kept, l)
				}
			}
			rest := strings.Join(kept, "\n") + "\n"
			a, b := filepath.Join(td, "a.yaml"), filepath.Join(td, "b.yaml")
			for file, text := range map[string]string{a: rest + c.was, b: rest + c.is} {
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s := noMemory(&Server{})
			typed := (&replayDoc{s: s, kind: docLiability, product: "preneed", path: b}).open(t)
			req := reqFrom((&replayDoc{s: s, kind: docLiability, product: "preneed", path: a}).open(t), "preneed")
			req.Values, req.On = typed.Values, typed.On
			out := apiSaveDoc(t, s, req)
			t.Logf("saved %v: %s", out["saved"], joinedErrors(out))
			if out["saved"] != c.saved {
				t.Errorf("want saved %v", c.saved)
			}
		})
	}
}

// A type or a kind decides whether a number is checked, the file keeping the
// number: one wrong before is listed when its check comes with the choice,
// one typed with the choice is refused.
func TestSaveOverAValueFirstChecked(t *testing.T) {
	const fia = "format_version: 2\nfixed_indexed_annuity:\n  contract:\n    glwb: {withdrawal_pct_by_age: [{age: 65, value: 0.05}], roll_up: {type: %s, years: 5, multiplier: %s}}\n"
	const ul = "format_version: 2\nuniversal_life:\n  secondary_guarantees:\n    - {name: a, kind: %s, to_age: 85, specified_premium_annual: %s}\n"
	for _, c := range []struct{ product, was, is, want string }{
		{"fia", fmt.Sprintf(fia, "simple", "-5"), fmt.Sprintf(fia, "credited_interest_multiple", "-5"), "listed"},
		{"fia", fmt.Sprintf(fia, "simple", "2"), fmt.Sprintf(fia, "credited_interest_multiple", "-5"), "refused"},
		{"ul", fmt.Sprintf(ul, "shadow_account", "-5"), fmt.Sprintf(ul, "specified_premium", "-5"), "listed"},
		{"ul", fmt.Sprintf(ul, "shadow_account", "2"), fmt.Sprintf(ul, "specified_premium", "-5"), "refused"},
	} {
		td := t.TempDir()
		a, b := filepath.Join(td, "a.yaml"), filepath.Join(td, "b.yaml")
		for file, text := range map[string]string{a: c.was, b: c.is} {
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		s := noMemory(&Server{})
		typed := (&replayDoc{s: s, kind: docLiability, product: c.product, path: b}).open(t)
		req := reqFrom((&replayDoc{s: s, kind: docLiability, product: c.product, path: a}).open(t), c.product)
		req.Values, req.On = typed.Values, typed.On
		out := apiSaveDoc(t, s, req)
		if got := joinedErrors(out); out["saved"] != (c.want == "listed") || !strings.Contains(got, "= -5 must not be negative") {
			t.Errorf("%s: saved %v, want %s: %s", c.product, out["saved"], c.want, got)
		}
	}
}

// A block switched off is gone from its file: switched on again with the
// wrong value it had, the save sets that value, and is refused.
func TestWrongValueSwitchedBackOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.yaml")
	raw := read(t, "../../testdata/liability_assumptions_term_plt.yaml")
	wrong := strings.Replace(raw, "  shock_lapse_by_jump_ratio: [[1.5, 0.166], [2.5, 0.306], [3.5, 0.42], [4.5, 0.52], [6, 0.62], [8.5, 0.72], [12.5, 0.8]]\n  shock_lapse_basis: total_year\n", "  shock_lapse_per_jump_ratio: 0.1\n  shock_lapse_max: 5\n", 1)
	if wrong == raw {
		t.Fatal("the fixture moved")
	}
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	const base = "liability_assumptions_term.yaml"
	for file, text := range map[string]string{path: wrong, filepath.Join(filepath.Dir(path), base): read(t, "../../testdata/"+base)} {
		if err := os.WriteFile(file, []byte(strings.NewReplacer("../tables", filepath.ToSlash(tables), "value: plt_tables", "value: "+filepath.ToSlash(tables)+"/../testdata/plt_tables").Replace(text)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{} // with its memory of earlier texts
	open := func() docReq {
		return reqFrom((&replayDoc{s: s, kind: docLiability, product: "term", path: path}).open(t), "term")
	}
	was := open()
	off := open()
	off.On = slices.DeleteFunc(slices.Clone(off.On), func(k string) bool { return k == "post_level_term" })
	off.Values = maps.Clone(off.Values)
	maps.DeleteFunc(off.Values, func(k string, _ any) bool { return strings.HasPrefix(k, "post_level_term.") })
	if out := apiSaveDoc(t, s, off); out["saved"] != true || strings.Contains(read(t, path), "shock_lapse_max") {
		t.Fatalf("switched off: %s\n%s", joinedErrors(out), read(t, path))
	}
	left := read(t, path)
	on := open()
	on.Values, on.On, on.Overrides = was.Values, was.On, was.Overrides
	out := apiSaveDoc(t, s, on)
	if out["saved"] != false || !strings.Contains(joinedErrors(out), "5 is outside") || read(t, path) != left {
		t.Errorf("switched on again: saved %v: %s\n%s", out["saved"], joinedErrors(out), read(t, path))
	}
}

// A Model 805 rate is said by its label.
func TestModel805RateWords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(path, []byte("format_version: 2\naccount_value:\n  contract:\n    minimum_cash_value: {premium_pct: 0.875, rate: {model805: {cmt: 0.02755}}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{Blocks: []string{"account_value"}})
	if got, want := strings.Join(uiTexts(err), "\n"), "Minimum cash value rate, Model 805 CMT = 0.02755 is not a whole number of basis points (0.0275 for 2.75%)"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
