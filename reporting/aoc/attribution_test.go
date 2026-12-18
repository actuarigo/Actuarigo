package aoc

import (
	"math"
	"strings"
	"testing"
)

// CL6: each step moves by the effect of the inputs it swaps and by nothing
// else; a step whose inputs are the rung before's moves by exactly 0. The
// chains below are made as the app makes a close: the projection file is
// the earlier close's (the close's date comes from the period), and the
// current period changes only what each test names.

// stepMoves are a chain's movements of the entity's total by row, and the
// opening and closing amounts; each step's movement is the amount after it
// less the amount before it, and the steps add up to the change.
func stepMoves(t *testing.T, co chainOpts) map[string]float64 {
	t.Helper()
	co.keepProjection, co.only = true, true
	_, rungs, m := totalsOf(t, newChainWith(t, co))
	out := map[string]float64{}
	sum := 0.0
	for _, r := range m.Rows {
		if r.Component != "total" {
			continue
		}
		out[r.Row] = r.Value
		if r.Row != Opening && r.Row != Closing {
			sum += r.Value
		}
	}
	if len(out) != len(rungs) {
		t.Fatalf("rows %v for %d rungs", out, len(rungs))
	}
	if d := out[Opening] + sum - out[Closing]; math.Abs(d) > 1e-6 {
		t.Errorf("the steps add up to %.17g, not the change %.17g", sum, out[Closing]-out[Opening])
	}
	return out
}

func zero(t *testing.T, moves map[string]float64, rows ...string) {
	t.Helper()
	for _, r := range rows {
		if moves[r] != 0 {
			t.Errorf("%s moved %.17g, want 0 (every step: %v)", r, moves[r], moves)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

// The same inputs a quarter later: model set-up and the two economic
// steps move by exactly 0 (the curves are the earlier close's, read at the
// new date); expected run-off and liability experience carry the change.
func TestAttributionDateOnly(t *testing.T) {
	v := stepMoves(t, chainOpts{plan: splitPlan, settings: splitSettings})
	zero(t, v, ModelSetup, NewBusiness, ExperienceAsset, NonEconomic, EconomicRiskFree, EconomicSpreads)
	if v[Expected] == 0 || v[ExperienceLiability] == 0 {
		t.Errorf("time passed, yet expected run-off or experience moved nothing: %v", v)
	}
}

// Only the risk-free curve changes: model set-up and the spread update move
// by 0; expected run-off and experience move as on the date-only chain; the
// risk-free rate update carries the whole economic change. In one step, the
// economic row is the two rows' sum.
func TestAttributionRiskFreeOnly(t *testing.T) {
	market := func(s string) string {
		return strings.Replace(s, "values: {1y: 0.04, 10y: 0.04}", "values: {1y: 0.05, 10y: 0.05}", 1)
	}
	base := stepMoves(t, chainOpts{plan: splitPlan, settings: splitSettings})
	v := stepMoves(t, chainOpts{plan: splitPlan, settings: splitSettings, market: market})
	zero(t, v, ModelSetup, NewBusiness, ExperienceAsset, NonEconomic, EconomicSpreads)
	for _, r := range []string{Expected, ExperienceLiability} {
		if v[r] != base[r] {
			t.Errorf("%s moved %.17g, %.17g with the curves unchanged", r, v[r], base[r])
		}
	}
	if want := v[Closing] - base[Closing]; v[EconomicRiskFree] == 0 || !near(v[EconomicRiskFree], want) {
		t.Errorf("the risk-free rate update moved %.17g, the curve's whole change is %.17g", v[EconomicRiskFree], want)
	}
	one := stepMoves(t, chainOpts{plan: onePlan, settings: splitSettings, market: market})
	if !near(one[Economic], v[EconomicRiskFree]+v[EconomicSpreads]) {
		t.Errorf("economic in one step %.17g, the two steps %.17g + %.17g", one[Economic], v[EconomicRiskFree], v[EconomicSpreads])
	}
}

// Only the spread curve changes: the risk-free rate update moves by 0 and
// the spread update carries the change.
func TestAttributionSpreadOnly(t *testing.T) {
	market := func(s string) string {
		return strings.Replace(s, "values: {1y: 0.02, 5y: 0.03, 10y: 0.04}", "values: {1y: 0.03, 5y: 0.04, 10y: 0.05}", 1)
	}
	base := stepMoves(t, chainOpts{plan: splitPlan, settings: splitSettings})
	v := stepMoves(t, chainOpts{plan: splitPlan, settings: splitSettings, market: market})
	zero(t, v, ModelSetup, NewBusiness, ExperienceAsset, NonEconomic, EconomicRiskFree)
	if want := v[Closing] - base[Closing]; v[EconomicSpreads] == 0 || !near(v[EconomicSpreads], want) {
		t.Errorf("the spread update moved %.17g, the curve's whole change is %.17g", v[EconomicSpreads], want)
	}
}

// Only a model setting changes (the valuation file's risk-free curve, a
// setup key): model set-up moves, valued at the earlier close's date, and
// the economic steps move by 0. Expected run-off and experience move by
// time passing, on the new setting.
func TestAttributionSettingOnly(t *testing.T) {
	v := stepMoves(t, chainOpts{plan: splitPlan, settings: splitSettings,
		replace: map[string][2]string{"reporting.yaml": {"rf_curve: flat_test", "rf_curve: upward_test"}}})
	zero(t, v, NewBusiness, ExperienceAsset, NonEconomic, EconomicRiskFree, EconomicSpreads)
	if v[ModelSetup] == 0 {
		t.Errorf("the setting changed, yet model set-up moved nothing: %v", v)
	}
	// The same setting at both closes: model set-up is the date-only
	// chain's 0, and the rest of the ladder is valued on the new setting.
	both := stepMoves(t, chainOpts{plan: splitPlan, settings: "settings:\n  rf_curve: upward_test\n"})
	zero(t, both, ModelSetup)
	for _, r := range []string{Expected, ExperienceLiability} {
		if !near(v[r], both[r]) {
			t.Errorf("%s moved %.17g, %.17g with the setting at both closes", r, v[r], both[r])
		}
	}
}
