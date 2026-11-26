package plan

import (
	"strings"
	"testing"
)

// US3a §1: the solve's choices on solve: land in its args under their own
// names, as given in args:; given in both is an error; keep and aggregate
// take their one value; a floor or stated amount naming a step is a read
// of it (Reads), a number, setting or none is not.
func TestSolveChoices(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterSolveTarget("collar"); err != nil {
		t.Fatal(err)
	}
	load := func(solve string) (*Plan, error) {
		dir := t.TempDir()
		return LoadWith(writePlan(t, dir, "format_version: 1\nregime: k\nsettings:\n  - {name: f, kind: number}\nsteps:\n  - {id: held, kind: run}\n  - {id: sr, kind: run, solve: "+solve+"}\n"), reg)
	}
	p, err := load("{target: collar, args: {width: 0.02}, discount: {scenario_column: {tenor: 1y, factor: 1.05}}, floor: held, keep: scenarios, aggregate: subgroups, value: market}")
	if err != nil {
		t.Fatal(err)
	}
	sv := p.Steps[1].Run.Solve
	if sv.Args["width"] != 0.02 || sv.Args[SolveKeep] != SolveKeepScenarios || sv.Args[SolveAggregate] != SolveAggregateSubgroups || sv.Args[SolveValue] != "market" || sv.Args[SolveFloor] != "held" {
		t.Errorf("args %v", sv.Args)
	}
	if d, ok := sv.Args[SolveDiscount].(map[string]any); !ok || d["scenario_column"] == nil {
		t.Errorf("discount %v", sv.Args[SolveDiscount])
	}
	if r := p.Steps[1].ReadsOf(ReadArg); len(r) != 1 || r[0] != "held" {
		t.Errorf("reads %v", r)
	}
	for _, solve := range []string{"{target: collar, floor: none}", "{target: collar, floor: setting.f}", "{target: collar, floor: 3, starting_assets: {amount: 100}}"} {
		p, err := load(solve)
		if err != nil {
			t.Fatalf("%s: %v", solve, err)
		}
		if r := p.Steps[1].ReadsOf(ReadArg); len(r) != 0 {
			t.Errorf("%s: reads %v", solve, r)
		}
	}
	p, err = load("{target: collar, starting_assets: {amount: held}}")
	if err != nil {
		t.Fatal(err)
	}
	if r := p.Steps[1].ReadsOf(ReadArg); len(r) != 1 || r[0] != "held" {
		t.Errorf("amount reads %v", r)
	}
	// OT1a: the collar's upper_at_least naming a step is a read of it; a
	// number or a setting is not.
	p, err = load("{target: collar, starting_assets: {collar: {low: 0.98, high: 1.02, upper_at_least: held}}}")
	if err != nil {
		t.Fatal(err)
	}
	if r := p.Steps[1].ReadsOf(ReadArg); len(r) != 1 || r[0] != "held" {
		t.Errorf("upper_at_least reads %v", r)
	}
	for _, upper := range []string{"3", "setting.f"} {
		p, err = load("{target: collar, starting_assets: {collar: {low: 0.98, high: 1.02, upper_at_least: " + upper + "}}}")
		if err != nil {
			t.Fatal(err)
		}
		if r := p.Steps[1].ReadsOf(ReadArg); len(r) != 0 {
			t.Errorf("upper_at_least %s: reads %v", upper, r)
		}
	}
	for _, solve := range []string{
		"{target: collar, observation: end, no_earned_base: borrowing_rate}",
		"{target: collar, args: {observation: end, no_earned_base: borrowing_rate}}",
	} {
		p, err := load(solve)
		if err != nil {
			t.Fatal(err)
		}
		args := p.Steps[1].Run.Solve.Args
		if args[SolveObservation] != "end" || args[SolveNoEarnedBase] != "borrowing_rate" {
			t.Errorf("%s: choices %v", solve, args)
		}
	}
	for _, solve := range []string{
		`{target: collar, observation: "", no_earned_base: null}`,
		`{target: collar, args: {observation: null, no_earned_base: ""}}`,
	} {
		p, err := load(solve)
		if err != nil {
			t.Fatal(err)
		}
		if args := p.Steps[1].Run.Solve.Args; args != nil {
			t.Errorf("%s: blank choices produced args %v", solve, args)
		}
	}
	for solve, want := range map[string]string{
		"{target: collar, starting_assets: {collar: {low: 0.98, high: 1.02, upper_at_least: nope}}}": "nope",
		"{target: collar, args: {discount: earned_rate}, discount: earned_rate}":                     "discount is given twice",
		"{target: collar, observation: end, args: {observation: end}}":                               "observation is given twice",
		"{target: collar, no_earned_base: borrowing_rate, args: {no_earned_base: borrowing_rate}}":   "no_earned_base is given twice",
		"{target: collar, keep: all}":         "keep: all: the one value is scenarios",
		"{target: collar, aggregate: entity}": "aggregate: entity: the one value is subgroups",
		"{target: collar, floor: nope}":       "nope",
	} {
		if _, err := load(solve); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", solve, err, want)
		}
	}
}
