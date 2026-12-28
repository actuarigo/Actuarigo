package drift

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// checkedInRun are the numbers whose value given by rules or a table is
// checked as each policy is read, in the run, and not when the file loads
// (ACT-425), by the block that holds them. The reason is one: the block is
// an assumption read whole for each policy (a rate, the crediting rules, the
// modal factors), and only a list item, a treaty and a GLWB design try their
// own numbers at load (assumptions.CheckItems). The run stops with the
// check's message, naming the policy.
var checkedInRun = map[string]string{
	"account_value.contract.market_value_adjustment":                             "floor market_rate.rate market_rate.scalar period_months",
	"account_value.crediting":                                                    "ceiling floor guarantee_months issue.rate issue.scalar renewal.rate renewal.scalar stub.rate stub.scalar",
	"cash_values":                                                                "pct_of_face.by_policy_year",
	"death_benefit":                                                              "face_by_policy_year face_growth.max_multiple face_growth.to_policy_year",
	"dividends.accumulation_rate":                                                "floor rate scalar",
	"dividends.interest_adjustment.dividend_rate":                                "floor rate scalar",
	"fixed_indexed_annuity.contract.market_value_adjustment":                     "floor market_rate.rate market_rate.scalar period_months reference_rate",
	"fixed_indexed_annuity.default_premium_allocation":                           "SP500_CAP",
	"fixed_indexed_annuity.strategies[].declared_rate_by_policy_year":            "rate scalar",
	"indexed_universal_life.default_premium_allocation":                          "SP500_CAP",
	"indexed_universal_life.secondary_guarantees[].coi_by_attained_age":          "rates start_age",
	"indexed_universal_life.secondary_guarantees[].credited_rate_by_policy_year": "rate scalar",
	"indexed_universal_life.strategies[].declared_rate_by_policy_year":           "rate scalar",
	"interest_sensitive_whole_life.accumulation_rate":                            "ceiling floor guarantee_months issue.rate issue.scalar renewal.rate renewal.scalar stub.rate stub.scalar",
	"interest_sensitive_whole_life.market_value_adjustment":                      "floor market_rate.rate market_rate.scalar period_months",
	"lapse.dynamic":                                                      "floor market_rate.rate market_rate.scalar",
	"mortality.improvement":                                              "base_year last_year rate years",
	"policy_loans.charged_rate":                                          "rate scalar",
	"post_level_term.art_modal_factors":                                  "annual monthly quarterly semiannual",
	"post_level_term.art_premium_per_1000":                               "rates start_age",
	"post_level_term.guaranteed_art_premium_per_1000":                    "rates start_age",
	"premium.modal_factors":                                              "annual monthly quarterly semiannual",
	"riders[].claim_cost_per_1000":                                       "scalar",
	"riders[].claim_rate":                                                "scalar",
	"riders[].incidence":                                                 "scalar",
	"riders[].mortality":                                                 "scalar",
	"riders[].premium_per_1000":                                          "scalar",
	"universal_life.crediting":                                           "ceiling floor guarantee_months issue.rate issue.scalar renewal.rate renewal.scalar stub.rate stub.scalar",
	"universal_life.secondary_guarantees[].coi_by_attained_age":          "rates start_age",
	"universal_life.secondary_guarantees[].credited_rate_by_policy_year": "rate scalar",
}

// zeroIsLeftOut are the numbers a rule or a table gives 0 to say the item
// has none for its policies (ItemReads.LeaveOut): typed, 0 is refused.
var zeroIsLeftOut = []string{"to_age", "to_policy_year", "interest_bonus_from_year"}

// loadGrid are the values each number is tried at: whole ones of every
// remainder over 12, around the ends the checks have (0, 1, 12, 120, 150).
var loadGrid = []float64{-25, -13, -12, -5, -1, -0.95, -0.5, -0.01, 0, 0.01, 0.3, 0.5, 0.95, 1, 1.5, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 18, 23, 24, 25, 30, 36, 37, 48, 60, 72, 100, 119, 120, 121, 150, 151, 200, 240, 1000, 1999, 2010, 2020, 2100, 2201, 20000.5, 2.5}

// saysNumber reports whether text has x as a number of its own: 1 is not in
// rule 12, check10_bad.csv or [0, 1).
func saysNumber(text string, x float64) bool {
	text = interval.ReplaceAllString(text, "")
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || r == ',' || r == ':' || r == ';' || r == '(' || r == ')' }) {
		if w == fmt.Sprint(x) {
			return true
		}
	}
	return false
}

// interval is a range or a place a check's message names beside the value.
var interval = regexp.MustCompile(`[\[(]-?[\d.]+, -?[\d.]+[\])]|\b(?:rule|line|age|than|least|be|before it) -?[\d.]+`)

// ends are the refused values run: on each side of the values taken the one
// furthest from them and the nearest, and each fraction above them.
func ends(refused, taken []float64) []float64 {
	xs := slices.Sorted(slices.Values(refused))
	var out []float64
	for i, x := range xs {
		below := len(taken) > 0 && x < slices.Min(taken)
		next := i+1 < len(xs) && len(taken) > 0 && xs[i+1] < slices.Min(taken)
		if i == 0 || i == len(xs)-1 || below && !next || !below && (i > 0 && len(taken) > 0 && xs[i-1] < slices.Max(taken)) || x == 2.5 {
			out = append(out, x)
		}
	}
	return out
}

// everyForm are the values of loadGrid tried in every form.
var everyForm = []float64{-25, -5, -1, -0.5, 0, 0.3, 0.5, 1, 1.5, 3, 7, 13, 200, 20000.5, 2.5}

// gapIn names a value refused between two taken, "" for none: whole numbers
// apart by what they leave over 12, as the load check tries them.
func gapIn(taken, refused []float64, whole bool) string {
	class := func(x float64) int {
		if !whole {
			return 0
		}
		return (int(x)%12 + 12) % 12
	}
	for _, x := range refused {
		if whole && x != math.Trunc(x) {
			continue
		}
		below := slices.ContainsFunc(taken, func(y float64) bool { return y < x && class(y) == class(x) })
		above := slices.ContainsFunc(taken, func(y float64) bool { return y > x && class(y) == class(x) })
		if below && above {
			return fmt.Sprintf("refuses %v and takes values on both sides of it", x)
		}
	}
	return ""
}

// refusedOwn reports whether err refuses x for what it is on its own: a
// check of the value (yamlx.ValueError), or a fraction where a whole number
// goes.
func refusedOwn(err error, x float64) (own, whole bool) {
	if err == nil {
		return false, false
	}
	if strings.Contains(err.Error(), fmt.Sprintf("takes a whole number, not %v", x)) {
		return true, true
	}
	for _, ve := range yamlx.ValueErrors(err) {
		if fmt.Sprint(ve.Value) == fmt.Sprint(x) {
			own, whole = true, whole || strings.Contains(ve.Rule, "whole")
		}
	}
	return own, whole
}

// A value refused as one number for its own range is refused when the file
// loads however the file gives it: by a rule, from a table, from a rule's
// table, or as a column's fallback. Every number a liability file can vary
// (policyNumbers), but those of checkedInRun, whose run stops: none runs on
// another number, a fraction cut down to a whole one the least.
func TestValueRefusedHoweverGiven(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	rates, err := scenarios.LoadInterestRates(filepath.Join(v.dir, "interest_scenarios_3.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	levels, err := scenarios.LoadIndexLevels(filepath.Join(v.dir, "index_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	v.write(t, cmtSeries, "year,cmt_5y\n2015,0.02\n2024,0.03\n2027,0.04\n2029,0.05\n2031,0.03\n")
	var mu sync.Mutex
	atLoad, inRun, wholes := 0, map[string][]string{}, 0
	numbers := policyNumbers(t)
	t.Run("walk", func(t *testing.T) {
		for i, n := range numbers {
			if n.c.value != nil {
				continue // no plain number or list
			}
			name := strings.TrimPrefix(strings.ReplaceAll(n.key, "|", "."), ".")
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				tag := fmt.Sprintf("check%d", i)
				p := n.reader(t, v, tag)
				load := func(x any) error {
					_, err := assumptions.LoadBasisWith(filepath.Join(p.v.dir, p.file(t, "load", x)), assumptions.LoadOptions{InterestRates: &rates, IndexLevels: &levels})
					return err
				}
				one := func(x float64) any {
					if n.list { // the first year's or age's, the rest the case's own
						xs := []any{x}
						for len(xs) < n.c.long {
							xs = append(xs, n.c.n)
						}
						return xs
					}
					return x
				}
				// forms are the ways the file gives women x and men the
				// case's own number.
				forms := func(x float64) map[string]any {
					table := fmt.Sprintf("sex,value\nM,%v\nF,%v\n", n.c.n, x)
					if n.list {
						table = "sex," + cmp.Or(n.c.years, "policy_year") + ",rate\n"
						for i, y := range one(x).([]any) {
							table += fmt.Sprintf("M,%d,%v\nF,%d,%v\n", i+1, n.c.n, i+1, y)
						}
					}
					p.v.write(t, filepath.Join(p.dir, tag+"_bad.csv"), table)
					read := map[string]any{"from_table": tag + "_bad.csv"}
					out := map[string]any{"a table": read}
					if !n.list {
						out["a column's fallback"] = map[string]any{"from_inforce": "some_cells", "default": x}
					}
					if n.rule {
						rest := map[string]any{"value": one(n.c.n)}
						out["a rule"] = []any{map[string]any{"sex": "female", "value": one(x)}, rest}
						out["a rule's table"] = []any{map[string]any{"sex": "female", "from_table": tag + "_bad.csv"}, rest}
					}
					return out
				}
				leaf := name[strings.LastIndex(name, ".")+1:]
				block := strings.TrimPrefix(n.key[:strings.Index(n.key, "|")], ".")
				for form, y := range forms(n.c.n) { // a form that loads: what is refused below is refused for its value
					if err := load(y); err != nil {
						t.Fatalf("%v from %s: %v, want loaded", n.c.n, form, err)
					}
				}
				refused, whole := 0, false
				missed := map[string][]float64{} // by form: the values it lets by
				var taken, not []float64
				for _, x := range loadGrid {
					own, frac := refusedOwn(load(one(x)), x)
					if own {
						not = append(not, x)
					} else {
						taken = append(taken, x)
					}
					if !own || x == 0 && strings.HasSuffix(block, "secondary_guarantees[]") && slices.Contains(zeroIsLeftOut, leaf) {
						continue
					}
					if !slices.Contains(everyForm, x) {
						continue
					}
					refused++
					whole = whole || frac
					for form, y := range forms(x) {
						switch err := load(y); {
						case err == nil:
							missed[form] = append(missed[form], x)
						case !saysNumber(err.Error(), x):
							t.Errorf("%v from %s: refused as %v, want the value named", x, form, err)
						}
					}
				}
				listed := slices.Contains(strings.Fields(checkedInRun[block]), strings.TrimPrefix(name, block+"."))
				switch {
				case len(missed) > 0 && !listed:
					t.Errorf("refused typed, and loads from %v", missed)
				case len(missed) == 0 && listed:
					t.Error("refused in every form when the file loads: take it off checkedInRun")
				}
				// What the load lets by stops the run.
				for form, xs := range missed {
					if _, err := p.run(t, "run", forms(n.c.n)[form]); err != nil {
						t.Errorf("%v from %s: %v, want a run", n.c.n, form, err)
					}
					for _, x := range ends(xs, taken) {
						_, err := p.run(t, "run", forms(x)[form])
						if err == nil {
							t.Errorf("%v from %s: the file loads and the run ends well", x, form)
						} else if m := err.Error(); !saysNumber(m, x) || !strings.Contains(m, leaf) && !strings.Contains(m, strings.ReplaceAll(leaf, "_", " ")) {
							t.Errorf("%v from %s stops the run as %q, want the number and its value named", x, form, m)
						}
					}
				}
				if gap := gapIn(taken, not, whole); gap != "" && !n.own { // an assumption of its own is checked value by value (Varying)
					t.Errorf("%s: the load check of a table's values (assumptions, checkLeaves) tries the smallest and the largest only", gap)
				}
				if whole { // and a fraction in the in-force file
					c := n
					c.c.n = 2.5
					q := c.reader(t, p.v, tag+"_cells")
					if _, err := q.run(t, "cells", map[string]any{"from_inforce": "every_cell"}); err == nil || !strings.Contains(err.Error(), "2.5") {
						t.Errorf("2.5 in the in-force file: %v, want refused", err)
					}
				}
				mu.Lock()
				defer mu.Unlock()
				switch {
				case len(missed) > 0:
					inRun[block] = append(inRun[block], strings.TrimPrefix(name, block+"."))
				case refused > 0:
					atLoad++
				}
				if whole {
					wholes++
				}
			})
		}
	})
	count := 0
	for block, keys := range checkedInRun {
		for _, k := range strings.Fields(keys) {
			if count++; !slices.Contains(inRun[block], k) && !t.Failed() {
				t.Errorf("checkedInRun names %s of %s, no number of the walk", k, block)
			}
		}
	}
	if atLoad < 200 || wholes < 50 {
		t.Error("the walk no longer reaches the numbers")
	}
	t.Logf("%d numbers: %d have a range checked when the file loads in every form, %d checked in the run; %d take whole numbers only", len(numbers), atLoad, count, wholes)
}
