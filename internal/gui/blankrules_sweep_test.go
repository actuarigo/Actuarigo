package gui

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// refusedRuleWith are the settings a field's range is checked under, set
// with it on a product that gives nothing else.
var refusedRuleWith = map[string]map[string]any{
	"post_level_term.flat_multiple":                  {"post_level_term.deterioration_method": "flat_multiple"},
	"post_level_term.excess_lapse_reference":         {"post_level_term.deterioration_method": "cohort"},
	"mortality.rated_age_grade_off.start_age":        {"mortality.rated_age_grade_off.end_age": everyone(90)},
	"mortality.rated_age_grade_off.end_age":          {"mortality.rated_age_grade_off.start_age": everyone(60)},
	"premium.policy_fee_annual":                      {"premium.type": "rate_per_1000"},
	"dividends.bonus.rate_on_bonuses_by_policy_year": {"dividends.bonus.kind": "super_compound"},
	"universal_life.deficit_interest_rate":           {"universal_life.zero_av_charges": "deficit"},
	"indexed_universal_life.deficit_interest_rate":   {"indexed_universal_life.zero_av_charges": "deficit"},
}

func init() { // the Model 805 options need a minimum cash value
	for _, b := range []string{"account_value", "fixed_indexed_annuity"} {
		m := b + ".contract.minimum_cash_value."
		for _, k := range []string{"maturity_income.rate", "maturity_income.maturity_years", "present_value_test.maturity_years", "present_value_test.max_rate_over_contract", "redetermination.every_years"} {
			refusedRuleWith[m+k] = map[string]any{m + "premium_pct": everyone(0.875)}
		}
	}
}

// sweepItemWith is what a list item's number goes with: set in the item with
// it.
var sweepItemWith = func() map[string]map[string]any {
	out := map[string]map[string]any{
		"roll_up.multiplier":       {"roll_up.type": "credited_interest_multiple"},
		"interest_bonus":           {"interest_bonus_from_year": everyone(11)},
		"interest_bonus_from_year": {"interest_bonus": everyone(0.005)},
		"interest_rate":            {"kind": "cumulative_premium"},
		"premiums_paid":            {"kind": "cumulative_premium"},
		"minimum_due":              {"kind": "cumulative_premium"},
		"specified_premium_annual": {"kind": "specified_premium"},
	}
	for _, k := range []string{"premium_load_excess_by_policy_year", "premium_load_up_to_target_by_policy_year"} {
		o := "premium_load_excess_by_policy_year"
		if k == o {
			o = "premium_load_up_to_target_by_policy_year"
		}
		out[k] = map[string]any{o: []any{map[string]any{"when": map[string]any{}, "value": []any{0.05}}}}
	}
	for _, k := range []string{"guaranteed", "limit", "pricing.dividend_yield", "pricing.volatility"} {
		out["renewal."+k] = map[string]any{"method": "cap", "term_months": everyone(12), "renewal.solve": "cap", "cap_by_policy_year": []any{map[string]any{"when": map[string]any{}, "value": []any{0.08}}}, "renewal.budget": []any{map[string]any{"when": map[string]any{}, "value": map[string]any{"rate": map[string]any{"rate": 0.03}}}}, "renewal.pricing.risk_free": map[string]any{"rate": 0.03}, "renewal.pricing.volatility": everyone(0.17)}
	}
	return out
}()

// keyWord is an engine key or an item's place left in a message.
var keyWord = regexp.MustCompile(`[a-z]+_[a-z]|[a-z]\.[a-z]|\[\d+\]|<nil>`)

// The walk of ACT-419: every number and list of numbers that varies by
// policy, on every product type and in every list's items, is given a value
// its loader refuses in one rule while the other rule is blank. The save is
// refused naming the rule that holds the value and the value, in plain
// labels, the file kept; the blank rule is never blamed. (Some items' numbers
// are checked only as one value for every policy: by rules they save, and are
// counted apart.)
func TestRefusedRuleSweep(t *testing.T) {
	dir := t.TempDir()
	r := &replayRun{}
	seen := map[string]bool{}
	var mu sync.Mutex
	named, unchecked := 0, []string{}
	t.Run("walk", func(t *testing.T) {
		for _, p := range productIDs() {
			cases := r.productCases(p, seen, false)
			t.Run(p, func(t *testing.T) {
				t.Parallel()
				d := &replayDoc{s: noMemory(&Server{}), kind: docLiability, product: p, path: filepath.Join(dir, p+".yaml")}
				if err := os.WriteFile(d.path, []byte("# Sweep.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				d.canonical(t)
				opened := d.open(t)
				done := map[string]bool{}
				for _, c := range cases {
					kind := c.field.path[len(c.field.path)-1].Kind
					id := strings.TrimPrefix(c.id, "liability/")
					if done[id] || !slices.Contains([]string{kindVNumber, kindVRate, kindVVector, kindVVectorEnding}, kind) {
						continue
					}
					done[id] = true
					ok, other := sweepRefusedRule(t, d, opened, c, id, kind)
					mu.Lock()
					if ok {
						named++
					} else {
						unchecked = append(unchecked, id)
						if len(other) > 0 { // never refused for a value: the walk's product is not one the input goes on
							t.Errorf("%s: refused only for another reason (give it what it goes with in sweepItemWith or refusedRuleWith): %s", id, other[0])
						}
					}
					mu.Unlock()
				}
			})
		}
	})
	slices.Sort(unchecked)
	t.Logf("%d inputs name the refused rule; %d take every value tried; %d tried for a gap in their range", named, len(unchecked), sweepGaps.Load())
	if sweepGaps.Load() < 30 {
		t.Error("the walk no longer reaches the numbers inside list items")
	}
	if want := strings.Fields(sweepTakesAny); !slices.Equal(unchecked, want) {
		for _, id := range unchecked {
			if !slices.Contains(want, id) {
				t.Errorf("%s: no value refused at its rule any more: the loader's check or the walk changed", id)
			}
		}
		for _, id := range want {
			if !slices.Contains(unchecked, id) {
				t.Errorf("%s now names the refused rule: take it out of sweepTakesAny", id)
			}
		}
	}
}

// sweepTakesAny are the inputs no value of the walk is refused on, on a
// product that holds nothing else: they have no range, or the walk's
// product lacks what their check goes with (TestItemValuesCheckedAtLoad).
const sweepTakesAny = `
account_value.contract.minimum_cash_value.redetermination.every_years
fixed_indexed_annuity.contract.minimum_cash_value.redetermination.every_years
fixed_indexed_annuity.strategies/trigger_level
indexed_universal_life.coi.additive
indexed_universal_life.secondary_guarantees/coi.additive
indexed_universal_life.secondary_guarantees/interest_bonus
indexed_universal_life.secondary_guarantees/minimum_due
indexed_universal_life.secondary_guarantees/opening_value
indexed_universal_life.secondary_guarantees/premiums_paid
indexed_universal_life.strategies/trigger_level
interest_sensitive_whole_life.coi.additive
universal_life.coi.additive
universal_life.secondary_guarantees/coi.additive
universal_life.secondary_guarantees/interest_bonus
universal_life.secondary_guarantees/minimum_due
universal_life.secondary_guarantees/opening_value
universal_life.secondary_guarantees/premiums_paid
`

// sweepRefusedRule tries values out of range on one field; ok when one was
// refused at its rule.
func sweepRefusedRule(t *testing.T, d *replayDoc, opened docResp, c replayCase, id, kind string) (ok bool, other []string) {
	top := c.field.path[0]
	list := kind == kindVVector || kind == kindVVectorEnding
	save := func(rules ...any) map[string]any {
		if err := os.WriteFile(d.path, d.original, 0o644); err != nil {
			t.Fatal(err)
		}
		req := reqFrom(opened, d.product)
		req.Values, req.On = maps.Clone(opened.Values), slices.Clone(opened.On)
		if top.Feature != "" && !slices.Contains(req.On, top.Feature) {
			req.On = append(req.On, top.Feature)
		}
		if top.Method != "" {
			req.Values["dividends.method"] = top.Method
		}
		maps.Copy(req.Values, refusedRuleWith[id])
		var cur any
		if len(c.field.path) > 1 {
			item := map[string]any{"name": "sweep"}
			if strings.HasSuffix(top.Key, ".strategies") {
				first, _, _ := strings.Cut(c.field.path[1].Key, ".")
				methods := strategyMethodKeys()
				for _, m := range slices.Sorted(maps.Keys(methods)) {
					if m != "fixed" && slices.Contains(methods[m], first) {
						item["method"] = m
						break
					}
				}
			}
			maps.Copy(item, sweepItemWith[c.field.path[1].Key])
			if strings.HasSuffix(top.Key, ".secondary_guarantees") {
				if !strings.HasPrefix(c.field.path[1].Key, "to_") { // its own end
					item["lifetime"] = true
				}
				if item["kind"] == nil {
					item["kind"] = "shadow_account"
				}
			}
			switch roundTripShape(top) {
			case kindList:
				cur = []any{item}
			case kindVList:
				cur = []any{map[string]any{"when": map[string]any{}, "value": []any{item}}}
			default: // one block (an income rider)
				delete(item, "name")
				cur = item
			}
		}
		req.Values[top.Key] = c.field.setIn(cur, rules)
		return apiSaveDoc(t, d.s, req)
	}
	row := func(when map[string]any, v any) any { return map[string]any{"when": when, "value": v} }
	male, rest := map[string]any{"sex": "male"}, map[string]any{}
	// (An assumption of its own is checked row by row, Varying.Validate.)
	if !list && !slices.ContainsFunc(assumptions.VariedNumbers(), func(d assumptions.VariedNumber) bool { return d.Key == id }) {
		sweepGaps.Add(1)
		if gap := rangeGap(func(x float64) string { return joinedErrors(save(row(rest, x))) }); gap != "" {
			t.Errorf("%s: %s: the load check of a table's values (assumptions, checkLeaves) tries the smallest and the largest only", id, gap)
		}
	}
	for _, x := range []float64{-5, 5, 2.5, 20000.5} {
		var bad any = x
		if list {
			bad = []any{0.5, x}
		}
		alone := joinedErrors(save(row(rest, bad)))
		for _, at := range []struct {
			rules []any
			want  string
		}{
			{[]any{row(male, bad), row(rest, nil)}, fmt.Sprintf(": rule 1 of 2 (male): %v ", x)},
			{[]any{row(male, nil), row(rest, bad)}, fmt.Sprintf(": rule 2 of 2 (everyone else): %v ", x)},
		} {
			out := save(at.rules...)
			got := joinedErrors(out)
			if out["ok"] == true {
				continue
			}
			if strings.Contains(got, "has no value") {
				t.Errorf("%s: %v refused, the blank rule blamed: %s", id, x, got)
			}
			if !strings.Contains(strings.ReplaceAll(alone+" ", ",", " "), fmt.Sprintf(" %v ", x)) {
				other = append(other, fmt.Sprintf("%v: %s", x, got)) // refused for another reason than the value, in the loader's words
				continue
			}
			if !strings.Contains(got, at.want) || strings.Contains(got, "\n") || keyWord.MatchString(got) {
				t.Errorf("%s: %v refused as %q, want one message with %q (alone: %q)", id, x, got, at.want, alone)
				continue
			}
			if after, _ := os.ReadFile(d.path); out["saved"] != false || out["refused"] != true || !bytes.Equal(after, d.original) {
				t.Errorf("%s: %v: the file was written (saved %v)", id, x, out["saved"])
			}
			ok = true
		}
	}
	return ok, other
}

// sweepGaps counts the inputs tried by rangeGap.
var sweepGaps atomic.Int32

// rangeGap names a value an input refuses between two it takes, "" for
// none: refused gives an input's refusal of a value. Whole numbers are held
// against those that leave the same over 12, as the load check tries them.
func rangeGap(refused func(float64) string) string {
	grid := []float64{-25, -13, -12, -5, -1, -0.5, 0, 0.3, 0.5, 0.95, 1, 2, 3, 5, 6, 12, 13, 18, 24, 30, 36, 60, 119, 120, 121, 150, 1000, 20000}
	whole := strings.Contains(refused(0.3), "whole number")
	classes := map[int][]float64{}
	for _, x := range grid {
		k := 0
		if whole {
			if x != math.Trunc(x) {
				continue
			}
			k = (int(x)%12 + 12) % 12
		}
		classes[k] = append(classes[k], x)
	}
	for _, xs := range classes {
		var out []bool
		for _, x := range xs {
			// Refused for its own value: the message says it.
			out = append(out, strings.Contains(strings.ReplaceAll(refused(x)+" ", ",", " "), fmt.Sprintf(" %v ", x)))
		}
		lo, hi := slices.Index(out, false), len(out)-1
		for hi > lo && out[hi] {
			hi--
		}
		if lo < 0 {
			continue
		}
		if i := slices.Index(out[lo:hi+1], true); i >= 0 {
			return fmt.Sprintf("takes %v and %v and refuses %v", xs[lo], xs[hi], xs[lo+i])
		}
	}
	return ""
}
