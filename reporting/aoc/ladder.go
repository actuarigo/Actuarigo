// Package aoc is the analysis of change's ladder (VB01_8a; handoff 01 §9):
// a chain of full valuations, each on the previous rung's inputs with one
// input set changed, ending at the period's own valuation. Every rung is
// compiled into the period's one graph, so a rung's node whose key another
// rung (or the base) already has is that node: a rung that changes nothing a
// node reads costs nothing for that node. The last rung is the base itself,
// so the ladder reconciles with no residual by construction: no plug.
//
// The canonical rows, regime names, endpoints with unwind, the entity
// ladder and the binding-scenario switch are VB01_9a's (movements.go).
// Nothing here runs with the model's valuations: list absent.
package aoc

import (
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// InputRole is a period input's role (inputs.csv's role column): the
// runner's roles (inforce, layout, assumptions, table, scenarios,
// holdings, ...), the period's (model, setup, plan) and a snapshot source
// the model does not name (input:<source>, e.g. input:market).
type InputRole string

// Rung is one valuation of the ladder: the input roles it changes from the
// rung before.
type Rung struct {
	Name    string
	Changes []InputRole
}

// Ladder is a basis's rungs in order: opening first, closing last.
type Ladder struct {
	Basis string
	Rungs []Rung
	// RiskFree are the settings naming the risk-free curves, when the
	// basis values the economic change in two steps (CL1c): the
	// economic_risk_free movement's curves:.
	RiskFree []string
}

// ActualsRole is the role of a close's actuals file in its inputs (IF1c).
const ActualsRole InputRole = "input:actuals"

// The canonical rungs' names.
const (
	Opening             = "opening"
	ModelSetup          = "model_setup"
	Expected            = "expected"
	NewBusiness         = "new_business"
	ExperienceLiability = "experience_liability"
	ExperienceAsset     = "experience_asset"
	NonEconomic         = "non_economic"
	Economic            = "economic"
	EconomicRiskFree    = "economic_risk_free"
	EconomicSpreads     = "economic_spreads"
	Closing             = "closing"
)

// The ladder's settings in a basis's settings: (reporting setup settings:
// <regime>: aoc_order: [...]). The compiler leaves them to the ladder
// (compile.LadderSettings).
const (
	SettingOrder          = "aoc_order"
	SettingFullComponents = "aoc_full_components" // read by BuildMovements (VB01_9a)
)

// Canonical is the canonical order with each rung's input roles. opening
// reads the prior's results and changes nothing; expected and new_business
// are built from the rolled snapshot of the prior's base run (inputs.go:
// expected rolls the in-force, the holdings and the portfolios' default
// scalars, VB01_12b, which non_economic, the assumption change, takes back
// to the period's, and keeps the prior's scenarios and market snapshot as
// they are, read at the period's date, CL6: the economic rungs move them);
// closing is the period's own valuation (every input). The period's actuals
// (ActualsRole, IF1c) come in on experience_liability: no rung before it
// reads any (the prior's are a different period's, CompileLadder drops
// them after opening), every rung from it on reads the period's.
var Canonical = []Rung{
	{Name: Opening},
	{Name: ModelSetup, Changes: []InputRole{"setup", "plan"}},
	{Name: Expected, Changes: []InputRole{"model", "inforce", "layout", "scenarios", "input:market", "holdings"}},
	{Name: NewBusiness, Changes: []InputRole{"inforce"}},
	{Name: ExperienceLiability, Changes: []InputRole{"inforce", "layout", ActualsRole}},
	{Name: ExperienceAsset, Changes: []InputRole{"holdings"}},
	{Name: NonEconomic, Changes: []InputRole{"assumptions", "table", "reinsurance", "portfolio"}},
	{Name: Economic, Changes: []InputRole{"scenarios", "input:market"}},
	{Name: Closing},
}

// EconomicSplit is the economic rung as two, for a basis whose plan names
// them in place of economic (CL1c: EBS, "that's how the BMA wants it"):
// the risk-free rate update changes the scenarios and, in the market
// snapshot, the risk-free curves and what is built from or read with them
// (riskFreeMarket, economic.go); the spread update changes the rest of the
// market snapshot. Together they change what economic changes, so the
// amount after the spread update is the amount after economic.
var EconomicSplit = []Rung{
	{Name: EconomicRiskFree, Changes: []InputRole{"scenarios", "input:market"}},
	{Name: EconomicSpreads, Changes: []InputRole{"input:market"}},
}

// canonicalOrder is the canonical rungs, economic as two when split.
func canonicalOrder(split bool) []Rung {
	if !split {
		return Canonical
	}
	var out []Rung
	for _, r := range Canonical {
		if r.Name == Economic {
			out = append(out, EconomicSplit...)
			continue
		}
		out = append(out, r)
	}
	return out
}

// splitForm reports which form of the economic step names takes: split
// when it names economic_risk_free or economic_spreads; an error, in
// words, when it names those and economic too.
func splitForm(names []string) (bool, error) {
	one := slices.Contains(names, Economic)
	split := slices.Contains(names, EconomicRiskFree) || slices.Contains(names, EconomicSpreads)
	if one && split {
		return false, fmt.Errorf("the economic change is one step (%s) or two (%s, then %s), not both", Economic, EconomicRiskFree, EconomicSpreads)
	}
	return split, nil
}

// rowRung maps a plan's movement row onto its rung: the rung's own name,
// or the handoff's row names (expected_movement, model_and_setup).
func rowRung(row string) (string, bool) {
	switch row {
	case "expected_movement":
		return Expected, true
	case "model_and_setup":
		return ModelSetup, true
	}
	if _, ok := canonical(row); ok {
		return row, true
	}
	return "", false
}

func canonical(name string) (Rung, bool) {
	for _, r := range slices.Concat(Canonical, EconomicSplit) {
		if r.Name == name {
			return Rung{Name: r.Name, Changes: slices.Clone(r.Changes)}, true
		}
	}
	return Rung{}, false
}

// LadderOf is a basis's ladder: the package's order (its movements' rows
// mapped onto rungs, in the order the plan lists them; a rung no movement
// names keeps its canonical place after the rung before it), then the
// setup's aoc_order in its place when given (settings are the basis's
// settings as the reporting setup gives them). Either order is checked:
// every canonical rung once, opening first, closing last; a wrong order is
// an error naming what is missing, repeated or unknown.
//
// A plan names economic, or economic_risk_free and economic_spreads in
// its place (CL1c), never both; the economic_risk_free movement names the
// risk-free curves (curves:), and aoc_order takes the plan's form.
func LadderOf(p *plan.Plan, settings map[string]any) (Ladder, error) {
	order, err := packageOrder(p)
	if err != nil {
		return Ladder{}, fmt.Errorf("%s: movements: %w", p.File, err)
	}
	split := slices.Contains(order, EconomicRiskFree)
	riskFree, err := riskFreeCurves(p, split)
	if err != nil {
		return Ladder{}, fmt.Errorf("%s: movements: %w", p.File, err)
	}
	if v, ok := settings[SettingOrder]; ok {
		list, ok := v.([]any)
		if !ok {
			return Ladder{}, fmt.Errorf("reporting setup: settings: %s: %s: a list of rung names", p.Regime, SettingOrder)
		}
		order = order[:0:0]
		for _, x := range list {
			s, ok := x.(string)
			if !ok {
				return Ladder{}, fmt.Errorf("reporting setup: settings: %s: %s: %v is not a rung name", p.Regime, SettingOrder, x)
			}
			order = append(order, s)
		}
		if err := CheckOrder(order); err != nil {
			return Ladder{}, fmt.Errorf("reporting setup: settings: %s: %s: %w", p.Regime, SettingOrder, err)
		}
		if given := slices.Contains(order, EconomicRiskFree); given != split {
			if split {
				return Ladder{}, fmt.Errorf("reporting setup: settings: %s: %s: this basis values the economic change in two steps: name %s and %s in place of %s", p.Regime, SettingOrder, EconomicRiskFree, EconomicSpreads, Economic)
			}
			return Ladder{}, fmt.Errorf("reporting setup: settings: %s: %s: this basis values the economic change in one step: name %s in place of %s and %s", p.Regime, SettingOrder, Economic, EconomicRiskFree, EconomicSpreads)
		}
	}
	l := Ladder{Basis: p.Regime, RiskFree: riskFree}
	for _, n := range order {
		r, _ := canonical(n)
		l.Rungs = append(l.Rungs, r)
	}
	return l, nil
}

// packageOrder is the plan's order (LadderOf).
func packageOrder(p *plan.Plan) ([]string, error) {
	var named []string
	for _, m := range p.Movements {
		for _, row := range m.Rows {
			if r, ok := rowRung(row); ok && !slices.Contains(named, r) {
				named = append(named, r)
			}
		}
	}
	split, err := splitForm(named)
	if err != nil {
		return nil, err
	}
	all := canonicalOrder(split)
	order := slices.Clone(named)
	for i, r := range all {
		if slices.Contains(order, r.Name) {
			continue
		}
		at := 0 // after the nearest canonical rung before it already placed
		for j := i - 1; j >= 0; j-- {
			if k := slices.Index(order, all[j].Name); k >= 0 {
				at = k + 1
				break
			}
		}
		if r.Name == Closing {
			at = len(order)
		}
		order = slices.Insert(order, at, r.Name)
	}
	if err := CheckOrder(order); err != nil {
		return nil, err
	}
	return order, nil
}

// riskFreeCurves are the settings the economic_risk_free movement names
// as the risk-free curves (its curves:); curves: on any other movement, or
// a split ladder whose risk-free movement names none, is an error.
func riskFreeCurves(p *plan.Plan, split bool) ([]string, error) {
	var out []string
	named := false
	for _, m := range p.Movements {
		if len(m.Curves) == 0 {
			continue
		}
		if !slices.Equal(m.Rows, []string{EconomicRiskFree}) {
			return nil, fmt.Errorf("movement %q: curves: names the risk-free curves of the %s row only", m.Name, EconomicRiskFree)
		}
		named = true
		for _, c := range m.Curves {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	if split && !named {
		return nil, fmt.Errorf("%s: name the settings of the risk-free curves on its movement (curves: [setting.<name>, ...])", EconomicRiskFree)
	}
	return out, nil
}

// CheckOrder checks a ladder order: every canonical rung once, opening
// first and closing last, the economic change as one step or as two (the
// risk-free rate update before the spread update), never both; the error
// lists every fault.
func CheckOrder(order []string) error {
	var faults []string
	split, err := splitForm(order)
	if err != nil {
		faults = append(faults, err.Error())
	}
	all := canonicalOrder(split)
	seen := map[string]bool{}
	for _, n := range order {
		if _, ok := canonical(n); !ok {
			faults = append(faults, fmt.Sprintf("%q is not a rung", n))
			continue
		}
		if seen[n] {
			faults = append(faults, fmt.Sprintf("%s is named twice", n))
		}
		seen[n] = true
	}
	var missing []string
	for _, r := range all {
		if !seen[r.Name] && (err == nil || !strings.HasPrefix(r.Name, Economic)) {
			missing = append(missing, r.Name)
		}
	}
	if i, j := slices.Index(order, EconomicRiskFree), slices.Index(order, EconomicSpreads); i >= 0 && j >= 0 && j < i {
		faults = append(faults, fmt.Sprintf("%s must come before %s", EconomicRiskFree, EconomicSpreads))
	}
	if len(missing) > 0 {
		faults = append(faults, "missing "+strings.Join(missing, ", "))
	}
	if len(order) > 0 && order[0] != Opening {
		faults = append(faults, "opening must be first")
	}
	if len(order) > 0 && order[len(order)-1] != Closing {
		faults = append(faults, "closing must be last")
	}
	if len(faults) > 0 {
		var names []string
		for _, r := range all {
			names = append(names, r.Name)
		}
		return fmt.Errorf("%s (the rungs: %s)", strings.Join(faults, "; "), strings.Join(names, ", "))
	}
	return nil
}
