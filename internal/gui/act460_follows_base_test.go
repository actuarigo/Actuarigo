package gui

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A file over a base with one setting of an income rider of its own: that
// setting changed on the page, the file sets it alone still, and a later
// change to the base's rider reaches it, as it does the same file edited by
// hand. (Before, the save copied every setting of the base's rider into the
// file, which then no longer followed it: ACT-460.)
func TestIncomeRiderFollowsBase(t *testing.T) {
	td := copyTree(t)
	child, hand := filepath.Join(td, "act460_child.yaml"), filepath.Join(td, "act460_hand.yaml")
	const text = "format_version: 2\nextends: fia_glwb.yaml\nfixed_indexed_annuity:\n  contract:\n    glwb:\n      fee_pct: 0.0120   # ours\n"
	writeTestFile(t, child, text)
	writeTestFile(t, hand, strings.Replace(text, "0.0120", "0.013", 1))
	s := fixtureRun(t, filepath.Join(td, "fia_glwb.yaml"))
	d := apiGetDoc(t, s, docLiability, child, "fia")
	d.Values["fixed_indexed_annuity.contract.glwb"].(map[string]any)["fee_pct"] = 0.013
	if out := apiSaveDoc(t, s, reqFrom(d, "fia")); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if got, want := string(readFile(t, child)), string(readFile(t, hand)); got != want {
		t.Errorf("the file:\n%swant\n%s", got, want)
	}
	pv := func(file string) (claims, reserve float64) {
		t.Helper()
		proj, out := filepath.Join(td, "act460_projection.yaml"), t.TempDir()
		writeTestFile(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
			"  - {name: fia, product: fia, inforce: modelpoints_fia_glwb.csv, inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: "+filepath.Base(file)+", reserve_method: pv_cash_flows}\n")
		if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Nonforfeiture: "none", Financials: "none", Workers: 2, Log: io.Discard}); err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(strings.NewReader(string(readFile(t, filepath.Join(out, "fia", "aggregate_summary.csv"))))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		last := rows[len(rows)-1]
		for i, h := range rows[0] {
			switch h {
			case "pv_total_outgo":
				claims, _ = strconv.ParseFloat(last[i], 64)
			case "opening_reserve":
				reserve, _ = strconv.ParseFloat(last[i], 64)
			}
		}
		return claims, reserve
	}
	before, _ := pv(child)
	if b, _ := pv(hand); before != b || b == 0 {
		t.Errorf("the saved file runs to %v, the one edited by hand to %v", before, b)
	}
	// The base's roll-up, cut.
	base := filepath.Join(td, "fia_glwb.yaml")
	was := string(readFile(t, base))
	now := strings.Replace(was, "roll_up: {rate: 0.07,", "roll_up: {rate: 0.05,", 1)
	if now == was {
		t.Fatal("the rider's roll-up is not as the test expects")
	}
	writeTestFile(t, base, now)
	a, ra := pv(child)
	b, rb := pv(hand)
	t.Logf("outgo %.0f, reserve %.0f; by hand %.0f, %.0f; before the base's change %.0f", a, ra, b, rb, before)
	if a != b || ra != rb {
		t.Errorf("after the base's change the saved file runs to %v (reserve %v), the one edited by hand to %v (%v)", a, ra, b, rb)
	}
	if b == before {
		t.Error("the base's roll-up moves nothing: the test shows nothing")
	}
}

// Text the file writes as a number (the scenarios to run, run: 1) stays as
// it is where another field changes, and is text on the page.
func TestTextWrittenAsNumberKept(t *testing.T) {
	td := copyTree(t)
	path := filepath.Join(td, "act460_projection.yaml")
	const text = "format_version: 1\nvaluation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nscenarios:\n  interest: interest_scenarios_3.yaml\n  run: 1   # the first\nlines_of_business: []\n"
	writeTestFile(t, path, text)
	s := &Server{}
	d := apiGetDoc(t, s, docProjection, path, "")
	if v := d.Values["scenarios.run"]; v != "1" {
		t.Errorf("the page opens the scenarios to run as %#v", v)
	}
	d.Values["horizon_years"] = 12.0
	if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if got, want := string(readFile(t, path)), strings.Replace(text, "horizon_years: 10", "horizon_years: 12", 1); got != want {
		t.Errorf("the file:\n%swant\n%s", got, want)
	}
}

// A block the file gives as a map where its base gives rules stays a map
// when one of its numbers changes, and loads to what the same block written
// as one rule does: either replaces the base's rules whole.
func TestMapOverRulesStaysMap(t *testing.T) {
	dir := t.TempDir()
	const (
		block = "{market_rate: {tenor: 5y, scalar: 1, spread: -0.01}, sensitivity: 12, floor: 0.5, cap: 3}"
		head  = "format_version: 2\nlapse:\n  dynamic:"
	)
	base := filepath.Join(dir, "base.yaml")
	writeTestFile(t, base, head+"\n    - {plan: A, value: {market_rate: {tenor: 10y}, sensitivity: 5, floor: 0.6, cap: 2}}\n    - {value: {market_rate: {tenor: 7y}, sensitivity: 6, floor: 0.7, cap: 2}}\n")
	doc, _, _, err := yamlx.LoadMergedWith(base, assumptions.Options(nil))
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]any{"market_rate": map[string]any{"tenor": "5y", "scalar": 1.0, "spread": -0.01}, "sensitivity": 12.0, "floor": 0.5, "cap": 3.0}
	got, ok := ownMapText(kindVDynamicLapse, v, doc.At("lapse.dynamic"), firstValue{map[string]any{"sensitivity": 11}, true}, dir)
	if !ok || got != " "+block {
		t.Errorf("%q %v", got, ok)
	}
	merged := func(own string) string {
		p := filepath.Join(dir, "own.yaml")
		writeTestFile(t, p, strings.Replace(head, "lapse:", "extends: base.yaml\nlapse:", 1)+own+"\n")
		doc, _, _, err := yamlx.LoadMergedWith(p, assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		var x any
		if err := doc.At("lapse.dynamic").Decode(&x); err != nil {
			t.Fatal(err)
		}
		if rules, ok := plain(x).([]any); ok {
			if len(rules) != 1 {
				t.Fatalf("%d rules", len(rules))
			}
			x = rules[0].(map[string]any)["value"]
		}
		return flow(jsonRound(plain(x)))
	}
	if a, b := merged(" "+block), merged("\n    - {value: "+block+"}"); a != b {
		t.Errorf("a map over rules reads %s, one rule %s", a, b)
	}
}

// An every-product file holding an input the page shows only under a choice
// the file does not make (a bonus's first year, with no dividend method):
// the choice is each product's own, so another field's save keeps the input.
func TestInputWithoutItsChoiceKept(t *testing.T) {
	for _, own := range []string{
		"dividends:\n  bonus: {first_bonus_year: 3}   # ours\n",
		"dividends:\n  bonus: {rate_by_policy_year: [0.0200, 0.0250]}   # ours\n",
		"dividends:\n  cash_bonus: true   # ours\n",
		"universal_life:\n  deficit_interest_rate: 0.0400   # ours\n",
		"indexed_universal_life:\n  deficit_interest_rate: 0.0400   # ours\n",
		"post_level_term:\n  excess_lapse_reference: [0.10, 0.08]   # ours\n",
	} {
		t.Run(strings.Join(strings.Fields(own)[:3], " "), func(t *testing.T) {
			td := copyTree(t)
			path := filepath.Join(td, "act460_choice.yaml")
			text := "format_version: 2\nlapse:\n  scalar: 1.00\n" + own
			writeTestFile(t, path, text)
			s := fixtureRun(t, filepath.Join(td, "liability_assumptions_wl.yaml"))
			d, err := s.loadAllLinesDoc(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Values = jsonRoundMap(d.Values)
			q := reqFrom(*d, "")
			q.AllLines, q.Overrides, q.Operators = true, d.Overrides, d.Operators
			q.Values["lapse.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1.1}}
			if out := apiSaveDoc(t, s, q); out["saved"] != true {
				t.Fatalf("not saved: %v (overrides %v)", out["errors"], d.Overrides)
			}
			if got, want := string(readFile(t, path)), strings.Replace(text, "1.00", "1.1", 1); got != want {
				t.Errorf("the file (overrides %v):\n%swant\n%s", d.Overrides, got, want)
			}
		})
	}
}

// An issue age that is not whole, in the file already, never refuses a save
// that did not put it there, and stays as it is; one typed is refused.
func TestPartOfAnAgeInTheFile(t *testing.T) {
	const rules = "  scalar:\n    - {issue_age: [0.5, 39], value: 0.120}   # by hand\n    - {value: 0.200}   # the rest\n"
	td := copyTree(t)
	text := string(readFile(t, filepath.Join(td, "liability_assumptions_endowment.yaml")))
	const was = "  scalar:\n    - {issue_age: [0, 39],  value: 0.15}\n    - {value: 0.20}\n"
	if !strings.Contains(text, was) || !strings.Contains(text, "discount_rate: ") {
		t.Fatal("the endowment is not as the test expects")
	}
	text = strings.Replace(text, was, rules, 1)
	path, child := filepath.Join(td, "act460_age.yaml"), filepath.Join(td, "act460_age_child.yaml")
	writeTestFile(t, path, text)
	const own = "format_version: 2\nextends: act460_age.yaml\nmortality:\n" + rules
	s := fixtureRun(t, filepath.Join(td, "liability_assumptions_endowment.yaml"))
	for _, f := range []struct{ path, text string }{{path, text}, {child, own}} {
		writeTestFile(t, f.path, f.text)
		q := reqFrom(apiGetDoc(t, s, docLiability, f.path, "endowment"), "endowment")
		if out := apiSaveDoc(t, s, q); out["saved"] != true || string(readFile(t, f.path)) != f.text {
			t.Errorf("%s untouched: %v\n%s", filepath.Base(f.path), out["errors"], sameLines([]byte(f.text), readFile(t, f.path)))
		}
		// Another field, then another rule of the same one.
		q = reqFrom(apiGetDoc(t, s, docLiability, f.path, "endowment"), "endowment")
		q.Values["discount_rate"] = 0.0345
		if q.Extends != "" {
			q.Overrides = append(q.Overrides, "discount_rate")
		}
		if out := apiSaveDoc(t, s, q); out["saved"] != true || !strings.Contains(string(readFile(t, f.path)), rules) || !strings.Contains(string(readFile(t, f.path)), "discount_rate: 0.0345") {
			t.Errorf("%s, another field: %v\n%s", filepath.Base(f.path), out["errors"], readFile(t, f.path))
		}
		q = reqFrom(apiGetDoc(t, s, docLiability, f.path, "endowment"), "endowment")
		q.Values["mortality.scalar"].([]any)[1].(map[string]any)["value"] = 0.3
		if out := apiSaveDoc(t, s, q); out["saved"] != true || !strings.Contains(string(readFile(t, f.path)), strings.Replace(rules, "0.200", "0.3", 1)) {
			t.Errorf("%s, the other rule: %v\n%s", filepath.Base(f.path), out["errors"], readFile(t, f.path))
		}
		before := readFile(t, f.path)
		for _, ages := range [][]any{{0.25, 39.0}, {0.5, 40.0}, {0.0, 39.5}} {
			q = reqFrom(apiGetDoc(t, s, docLiability, f.path, "endowment"), "endowment")
			q.Values["mortality.scalar"].([]any)[0].(map[string]any)["when"].(map[string]any)["issue_age"] = ages
			if out := apiSaveDoc(t, s, q); out["saved"] == true || !strings.Contains(strings.ToLower(strings.ReplaceAll(fmt.Sprint(out["errors"]), "_", " ")), "issue age must be two whole numbers") {
				t.Errorf("%s, %v typed: saved %v, %v", filepath.Base(f.path), ages, out["saved"], out["errors"])
			}
		}
		if string(readFile(t, f.path)) != string(before) {
			t.Errorf("%s: a refused save changed the file", filepath.Base(f.path))
		}
	}
}

// Two rules that say the same in a sensitivity whose page lists more rules
// than the file (one linked to the product's): the places the page counts
// are not the file's, so the first note stays; where they are, the removed
// rule's goes.
func TestSensitivityTwinRemoved(t *testing.T) {
	const one, two = "    - {sex: male, value: 0.80}   # one\n", "    - {sex: male, value: 0.80}   # two\n"
	for _, c := range []struct {
		name, before, after string
		at                  int // the rule removed, as the page lists them
		want                string
	}{
		{"one for one", "", "    - {value: 0.500}   # rest\n", 0, two},
		{"one for one, the second", "", "    - {value: 0.500}   # rest\n", 1, one},
		{"links first", "    - {from_base: true, issue_age: [0, 39]}   # the product's\n", "    - {value: 0.500}   # rest\n", 1, two},
		{"links last", "", "    - {from_base: true}   # the product's\n", 0, one},
	} {
		t.Run(c.name, func(t *testing.T) {
			td := copyTree(t)
			path := filepath.Join(td, "sens", "act460_twins.yaml")
			head := "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nmortality:\n  scalar:\n" + c.before
			writeTestFile(t, path, head+one+two+c.after)
			writeTestFile(t, filepath.Join(td, "act460_sens.yaml"), "format_version: 2\nsensitivities:\n  - name: twins\n    lines:\n      endowment: sens/act460_twins.yaml\n")
			s := fixtureRun(t, filepath.Join(td, "liability_assumptions_endowment.yaml"))
			d := apiGetDoc(t, s, docLiability, path, "endowment")
			q := reqFrom(d, "endowment")
			rules, _ := q.Values["mortality.scalar"].([]any)
			t.Logf("the page's rules: %v", rules)
			q.Values["mortality.scalar"] = slices.Delete(slices.Clone(rules), c.at, c.at+1)
			q.RemovedRows = yamlx.Removed{"mortality.scalar": {c.at}}
			if out := apiSaveDoc(t, s, q); out["saved"] != true {
				t.Fatalf("not saved: %v", out["errors"])
			}
			got := string(readFile(t, path))
			if strings.Contains(got, "# one") == strings.Contains(got, "# two") || !strings.Contains(got, c.want) {
				t.Errorf("the file:\n%swant %s", got, c.want)
			}
		})
	}
}

// A number a file writes in quotes where the page offers whole numbers (a
// template's coupons a year) keeps them when another field changes.
func TestQuotedChoiceKept(t *testing.T) {
	td := copyTree(t)
	src := filepath.Join(td, "reporting", "vm20", "strategy_bbb.yaml")
	const was, quoted = "{name: middle, term_years: 7, frequency: 2,", `{name: middle, term_years: 7, frequency: "2",`
	text := strings.Replace(string(readFile(t, src)), was, quoted, 1)
	if !strings.Contains(text, quoted) {
		t.Fatal("the strategy's templates are not as the test expects")
	}
	writeTestFile(t, src, text)
	s := &Server{}
	d := apiGetDoc(t, s, docStrategy, src, "")
	d.Values["templates"].([]any)[1].(map[string]any)["term_years"] = 8.0
	if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if got, want := string(readFile(t, src)), strings.Replace(text, "term_years: 7", "term_years: 8", 1); got != want {
		t.Errorf("%s", sameLines([]byte(want), []byte(got)))
	}
}
