package compile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// keyUse is what the compiler does with a plan key: acts (the test that
// shows its effect: TestPlanKeyEffects with an A/B pair in keyEffects, or a
// test function of the reporting tree), named (a plan using it compiles to
// a Missing entry whose name starts with want, of kind KindPlanKey unless
// kind says otherwise), or display (words for a person: no computation
// reads them, and why). A key that acts in one use and is named in another
// (an overlay off an assumptions snapshot) has both.
type keyUse struct {
	acts    string
	named   string // the plan's steps (YAML list items)
	want    string
	kind    string
	display string
}

// keyUses holds every key plan.AcceptedKeys lists (VB01_11d: named, never
// silent). A key the loader gains fails TestEveryPlanKeyActsOrIsNamed
// until it is added here.
var keyUses = map[string]keyUse{
	"top.regime":         {acts: "TestPlanKeyEffects"},
	"top.label":          {display: "the plan's name for a person"},
	"top.vetting":        {display: "the unvetted notice beside the results (plan.Notice); no number reads it"},
	"top.capabilities":   {acts: "TestPlanKeyEffects"},
	"top.scope":          {acts: "TestPlanKeyEffects"},
	"top.output":         {display: "the result page's shape (02_gui); no number reads it"},
	"top.steps":          {acts: "TestCompilePaperPlans"},
	"top.settings":       {acts: "TestPlanKeyEffects"},
	"top.movements":      {acts: "TestMovementsMapping"},
	"top.format_version": {acts: "TestExtends"},
	"top.extends":        {acts: "TestExtends"},
	"top.remove":         {acts: "TestExtends"},
	"top.methods":        {acts: "TestUSStatRuleTable"},
	"top.ladder":         {acts: "TestPlanKeyEffects"},

	"setting.per":         {acts: "TestPlanKeyEffects"},
	"setting.name":        {acts: "TestPlanKeyEffects"},
	"setting.kind":        {acts: "TestPlanKeyEffects"},
	"setting.label":       {display: "the setup page card's label"},
	"setting.values":      {acts: "TestPlanKeyEffects"},
	"setting.values_from": {acts: "TestPlanKeyEffects"},
	"setting.default":     {acts: "TestPlanSettingDefault"},
	"setting.per_close":   {acts: "TestForClose"},
	"setting.blank":       {display: "the setup page's words for the setting left blank"},
	"setting.min":         {acts: "TestEBSSettingRanges"},
	"setting.max":         {acts: "TestEBSSettingRanges"},
	"movement.name":       {acts: "TestMovementsMapping"},
	"movement.row":        {acts: "TestMovementsMapping"},
	"movement.curves":     {acts: "TestEconomicStepZero"},

	"solve.target":    {acts: "TestPlanKeyEffects"},
	"solve.statistic": {acts: "TestPlanKeyEffects"},
	"solve.args":      {acts: "TestPlanKeyEffects"},
	// The modeled reserve's choices (US3a), folded into the solve's args.
	"solve.starting_assets": {acts: "TestPlanKeyEffects"},
	"solve.discount":        {acts: "TestPlanKeyEffects"},
	"solve.observation":     {acts: "TestPlanKeyEffects"},
	"solve.no_earned_base":  {acts: "TestPlanKeyEffects"},
	"solve.floor":           {acts: "TestPlanKeyEffects"},
	"solve.value":           {acts: "TestPlanKeyEffects"},
	"solve.keep":            {acts: "TestPlanKeyEffects"},
	"solve.aggregate":       {acts: "TestPlanKeyEffects"},
	"solve.strategy":        {acts: "TestPlanKeyEffects"},

	"step.id":    {acts: "TestPlanKeyEffects"},
	"step.kind":  {acts: "TestPlanKeyEffects"},
	"step.of":    {acts: "TestPlanKeyEffects"},
	"step.per":   {acts: "TestPlanKeyEffects"},
	"step.when":  {acts: "TestPlanKeyEffects"},
	"step.scope": {acts: "TestPlanKeyEffects"},
	"step.label": {display: "the step's name for a person"},

	"snapshot.source":     {acts: "TestPlanKeyEffects"},
	"snapshot.filter":     {acts: "TestHoldingsSnapshotFilter"},
	"snapshot.overlay":    {acts: "TestPlanKeyEffects", named: "  - {id: h, kind: snapshot, source: holdings, overlay: rules.yaml}\n", want: "overlay: rules.yaml (an overlay acts on an assumptions snapshot only, not on holdings)"},
	"snapshot.curves":     {acts: "TestPlanKeyEffects", named: "  - {id: h, kind: snapshot, source: holdings, curves: [x]}\n", want: "curves: on a holdings snapshot"},
	"snapshot.shock_sets": {acts: "TestStepShockSets"},
	"snapshot.shocks":     {acts: "TestPlanKeyEffects", named: "  - {id: m, kind: snapshot, source: market, shocks: s9}\n", want: "shocks: s9 (the market snapshot has no shock_sets"},
	"snapshot.set":        {named: "  - {id: f, kind: snapshot, source: tables, set: x}\n", want: "set: x"},
	"snapshot.from":       {acts: "TestRolledSnapshot"},
	"snapshot.month":      {acts: "TestRolledSnapshot"},

	"run.scenarios":         {acts: "TestPlanKeyEffects"},
	"run.discount":          {acts: "TestIFRS17GroupsPayout"},
	"run.flavor":            {named: "  - {id: b, kind: run, flavor: risk_neutral}\n", want: "flavor: risk_neutral (risk-neutral runs are not built yet: b)"},
	"run.liability_overlay": {acts: "TestPlanKeyEffects"},
	"run.assumptions":       {acts: "TestPlanKeyEffects", named: "  - {id: h, kind: snapshot, source: holdings}\n  - {id: b, kind: run, assumptions: h}\n", want: "assumptions: h (not an assumptions snapshot step)"},
	"run.assets":            {acts: "TestHoldingsSnapshotFilter", named: "  - {id: h, kind: snapshot, source: inforce}\n  - {id: b, kind: run, per: block, assets: h, solve: {target: run_off}}\n", want: "assets: h"},
	"run.asset_overlay":     {acts: "TestPlanKeyEffects"},
	"run.solve":             {acts: "TestPlanKeyEffects"},
	"run.reinsurance":       {acts: "TestPlanKeyEffects"},
	"run.stresses":          {acts: "TestPlanKeyEffects"},
	"run.assumption_cells":  {acts: "TestAssumptionCellsFanOut"},

	"derived.fn":     {acts: "TestPlanKeyEffects"},
	"derived.args":   {acts: "TestPlanKeyEffects"},
	"derived.uses":   {acts: "TestPlanKeyEffects"},
	"derived.sticky": {acts: "TestDerivedSticky"},
	"derived.rules":  {acts: "TestDerivedRulesKey"},

	"compose.fn":          {acts: "TestPlanKeyEffects"},
	"compose.level":       {acts: "TestPlanKeyEffects"},
	"compose.matrix":      {acts: "TestPlanKeyEffects"},
	"compose.rules":       {named: "  - {id: b, kind: run}\n  - {id: c, kind: compose, fn: sum, of: [b], rules: rules.yaml}\n", want: "rules: rules.yaml"},
	"compose.reads":       {named: "  - {id: b, kind: run}\n  - {id: c, kind: compose, fn: sum, of: [b], reads: [b]}\n", want: "reads: b"},
	"compose.allocate_to": {named: "  - {id: b, kind: run}\n  - {id: c, kind: compose, fn: allocate, level: entity, of: [b], allocate_to: entity}\n", want: "allocate_to: entity"},
	"compose.by":          {acts: "TestPlanKeyEffects"},
	"compose.args":        {acts: "TestPlanKeyEffects"},

	"balances.read":    {acts: "TestBalancesCloseToOpen"},
	"balances.write":   {acts: "TestBalancesCloseToOpen"},
	"balances.opening": {acts: "TestBalancesMissingOpening"},
	"pack.template":    {named: "  - {id: p, kind: pack, template: rules.yaml}\n", want: "pack", kind: "step kind"},
	"plan.plan":        {acts: "TestPlanKeyEffects"},
	"plan.overrides":   {acts: "TestPlanKeyEffects"},
}

// TestEveryPlanKeyActsOrIsNamed: every key the plan loader accepts
// (plan.AcceptedKeys, the loader's own tables) acts, with a test of its
// effect, or compiles to a requirement naming it, or is words for a
// person.
func TestEveryPlanKeyActsOrIsNamed(t *testing.T) {
	tests := testFuncs(t)
	m := fixture(t)
	reg := registry(t)
	seen := map[string]bool{}
	for _, k := range plan.AcceptedKeys() {
		name := k.String()
		seen[name] = true
		u, ok := keyUses[name]
		if !ok {
			t.Errorf("plan key %s: the compiler neither acts on it with a test of its effect nor names it (add it to keyUses)", name)
			continue
		}
		if u.acts == "" && u.named == "" && u.display == "" {
			t.Errorf("plan key %s: no use given", name)
		}
		if u.acts == "TestPlanKeyEffects" {
			if _, ok := keyEffects[name]; !ok {
				t.Errorf("plan key %s: no pair in keyEffects", name)
			}
		} else if u.acts != "" && !tests[u.acts] {
			t.Errorf("plan key %s: test %s does not exist", name, u.acts)
		}
		if u.named != "" {
			dir := t.TempDir()
			write(t, dir, "rules.yaml", "format_version: 1\n")
			p := load(t, reg, write(t, dir, "plan.yaml", "format_version: 1\nregime: k\nsteps:\n"+u.named))
			_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
			if err != nil {
				t.Errorf("plan key %s: %v", name, err)
				continue
			}
			kind := u.kind
			if kind == "" {
				kind = KindPlanKey
			}
			if !slices.ContainsFunc(req.Missing, func(x Missing) bool {
				return x.Kind == kind && strings.HasPrefix(x.Name, u.want) && len(x.Nodes) > 0
			}) {
				t.Errorf("plan key %s: no %s requirement %q with nodes: %v", name, kind, u.want, req.Sentences())
			}
		}
	}
	for name := range keyUses {
		if !seen[name] {
			t.Errorf("keyUses lists %s, which the loader does not accept", name)
		}
	}
}

// testFuncs are the test functions of the reporting tree, by name.
func testFuncs(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	files, err := filepath.Glob("../*/*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if rest, ok := strings.CutPrefix(line, "func Test"); ok {
				name, _, _ := strings.Cut(rest, "(")
				out["Test"+name] = true
			}
		}
	}
	return out
}

// keyEffect is a pair of plans differing in one key (base and variant:
// the plan file's text after format_version), with the setup settings,
// whose compiled graphs, requirements, errors or executed results differ.
type keyEffect struct {
	base, variant string
	settings      map[string]any
	market        string // the market snapshot file, when not snapshot.yaml
	// ceded runs the pair on a model with a treaty (excModel): a step
	// before reinsurance changes nothing for lines that cede nothing
	// (OT2b).
	ceded bool
}

var mortUp = filepath.Join(stressDir, "preneed_mort_up.yaml")

var keyEffects = map[string]keyEffect{
	"setting.per": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: number, per: entity}\nsteps:\n  - {id: amount, kind: derived, per: entity, fn: scale, args: {by: setting.s}}\n",
		variant:  "regime: k\nsettings:\n  - {name: s, kind: number, per: block}\nsteps:\n  - {id: amount, kind: derived, per: entity, fn: scale, args: {by: setting.s}}\n",
		settings: map[string]any{"s": 1},
	},
	"top.settings": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: text}\nsteps:\n  - {id: b, kind: run}\n",
		variant:  "regime: k\nsteps:\n  - {id: b, kind: run}\n",
		settings: map[string]any{"s": "x"}},
	"setting.name": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: text}\nsteps:\n  - {id: b, kind: run}\n",
		variant:  "regime: k\nsettings:\n  - {name: t, kind: text}\nsteps:\n  - {id: b, kind: run}\n",
		settings: map[string]any{"s": "x"}},
	"setting.values_from": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: choice, values_from: vals}\nsteps:\n  - {id: b, kind: run}\n",
		variant:  "regime: k\nsettings:\n  - {name: s, kind: choice, values_from: vals_a}\nsteps:\n  - {id: b, kind: run}\n",
		settings: map[string]any{"s": "b"}},
	"solve.target":          {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: run_off}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: sufficiency, args: {held: 0}}}\n"},
	"solve.args":            {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: sufficiency, args: {held: 0}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: sufficiency, args: {held: 100}}}\n"},
	"solve.starting_assets": {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, starting_assets: {collar: {low: 0.98, high: 1.03}}}}\n"},
	"solve.discount":        {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, discount: {scenario_column: {tenor: 1y, factor: 1.05}}}}\n"},
	"solve.observation":     {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, observation: end}}\n"},
	"solve.no_earned_base":  {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, no_earned_base: borrowing_rate}}\n"},
	"solve.floor":           {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, floor: 100}}\n"},
	"solve.value":           {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, value: market}}\n"},
	"solve.keep":            {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, keep: scenarios}}\n"},
	"solve.aggregate":       {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, args: {width: 0.02}, aggregate: subgroups}}\n"},
	"compose.args":          {base: "regime: k\nsteps:\n  - {id: a, kind: derived, per: block, fn: scale, args: {by: 10}}\n  - {id: z, kind: derived, per: block, fn: scale, args: {by: 30}}\n  - {id: w, kind: compose, per: block, level: block, fn: weighted, of: [a, z]}\n", variant: "regime: k\nsteps:\n  - {id: a, kind: derived, per: block, fn: scale, args: {by: 10}}\n  - {id: z, kind: derived, per: block, fn: scale, args: {by: 30}}\n  - {id: w, kind: compose, per: block, level: block, fn: weighted, of: [a, z], args: {weight: 0.5}}\n"},
	"run.solve":             {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: run_off}}\n"},
	"run.asset_overlay":     {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, asset_overlay: ov1.yaml, solve: {target: run_off}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, asset_overlay: ov2.yaml, solve: {target: run_off}}\n"},
	"solve.strategy":        {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, asset_overlay: ov1.yaml, solve: {target: collar, args: {width: 0.02}}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, asset_overlay: ov1.yaml, solve: {target: collar, args: {width: 0.02}, strategy: alternative}}\n"},
	"run.stresses":          {base: "regime: k\nsteps:\n  - {id: b, kind: run, per: stress, stresses: [a]}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: stress, stresses: [a, w]}\n"},
	"run.scenarios":         {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, scenarios: x}\n"},
	"snapshot.source":       {base: "regime: k\nsteps:\n  - {id: s, kind: snapshot, source: inforce}\n", variant: "regime: k\nsteps:\n  - {id: s, kind: snapshot, source: holdings}\n"},
	"snapshot.shocks": {market: shockSetsMarket,
		base:    "regime: k\nsteps:\n  - {id: m, kind: snapshot, source: market, shocks: three}\n  - {id: b, kind: run, scenarios: m.shocks}\n",
		variant: "regime: k\nsteps:\n  - {id: m, kind: snapshot, source: market, shocks: three_no_base}\n  - {id: b, kind: run, scenarios: m.shocks}\n"},
	"snapshot.curves": {base: "regime: k\nsteps:\n  - {id: s, kind: snapshot, source: market, curves: [flat_test]}\n", variant: "regime: k\nsteps:\n  - {id: s, kind: snapshot, source: market, curves: [nope]}\n"},
	"derived.fn": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: y, kind: derived, fn: pv_at_curve, of: [b], args: {curve: steep}}\n  - {id: d, kind: derived, fn: difference, of: [x, y]}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: y, kind: derived, fn: pv_at_curve, of: [b], args: {curve: steep}}\n  - {id: d, kind: derived, fn: ratio, of: [x, y]}\n"},
	"derived.args": {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, fn: pv_at_curve, of: [b], args: {curve: flat}}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, fn: pv_at_curve, of: [b], args: {curve: steep}}\n"},
	"step.id":      {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k\nsteps:\n  - {id: c, kind: run}\n"},
	"step.kind":    {base: "regime: k\nsteps:\n  - {id: s, kind: snapshot, source: inforce}\n", variant: "regime: k\nsteps:\n  - {id: s, kind: run}\n"},
	"step.of": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: y, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: steep}}\n  - {id: c, kind: compose, level: entity, fn: sum, of: [x]}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: y, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: steep}}\n  - {id: c, kind: compose, level: entity, fn: sum, of: [x, y]}\n"},
	"step.per":   {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block}\n"},
	"step.scope": {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k\nsteps:\n  - {id: b, kind: run, scope: {product: [term]}}\n"},
	"step.when": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: choice, values: [a, b]}\nsteps:\n  - {id: b, kind: run}\n  - {id: c, kind: run, per: block}\n",
		variant:  "regime: k\nsettings:\n  - {name: s, kind: choice, values: [a, b]}\nsteps:\n  - {id: b, kind: run}\n  - {id: c, kind: run, per: block, when: \"setting.s == a\"}\n",
		settings: map[string]any{"s": "b"}},
	"plan.plan":        {base: "regime: k\nsteps:\n  - {id: in, kind: plan, plan: inner.yaml, overrides: {on: y}}\n", variant: "regime: k\nsteps:\n  - {id: in, kind: plan, plan: inner2.yaml}\n"},
	"top.regime":       {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k2\nsteps:\n  - {id: b, kind: run}\n"},
	"top.capabilities": {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k\ncapabilities: [nested_stochastic]\nsteps:\n  - {id: b, kind: run}\n"},
	"top.scope":        {base: "regime: k\nsteps:\n  - {id: b, kind: run}\n", variant: "regime: k\nscope: {product: [term]}\nsteps:\n  - {id: b, kind: run}\n"},
	"setting.kind": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: text}\nsteps:\n  - {id: b, kind: run}\n",
		variant:  "regime: k\nsettings:\n  - {name: s, kind: rate}\nsteps:\n  - {id: b, kind: run}\n",
		settings: map[string]any{"s": "abc"}},
	"setting.values": {
		base:     "regime: k\nsettings:\n  - {name: s, kind: choice, values: [a, b]}\nsteps:\n  - {id: b, kind: run}\n",
		variant:  "regime: k\nsettings:\n  - {name: s, kind: choice, values: [a]}\nsteps:\n  - {id: b, kind: run}\n",
		settings: map[string]any{"s": "b"}},
	"solve.statistic": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: sufficiency, args: {held: 0}}}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: sufficiency, statistic: {cte: 0.7}, args: {held: 0}}}\n"},
	"run.liability_overlay": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run, liability_overlay: " + mortUp + "}\n"},
	"run.assumptions": {
		base:    "regime: k\nsteps:\n  - {id: pe, kind: snapshot, source: assumptions, overlay: " + mortUp + "}\n  - {id: b, kind: run}\n",
		variant: "regime: k\nsteps:\n  - {id: pe, kind: snapshot, source: assumptions, overlay: " + mortUp + "}\n  - {id: b, kind: run, assumptions: pe}\n"},
	"snapshot.overlay": {
		base:    "regime: k\nsteps:\n  - {id: pe, kind: snapshot, source: assumptions}\n  - {id: b, kind: run, assumptions: pe}\n",
		variant: "regime: k\nsteps:\n  - {id: pe, kind: snapshot, source: assumptions, overlay: " + mortUp + "}\n  - {id: b, kind: run, assumptions: pe}\n"},
	"run.reinsurance": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run, reinsurance: gross}\n", ceded: true},
	"derived.uses": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], uses: [x], args: {curve: flat}}\n"},
	"compose.fn": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: c, kind: compose, level: entity, fn: sum, of: [pv]}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: c, kind: compose, level: entity, fn: max, of: [pv]}\n"},
	"compose.level": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: c, kind: compose, level: entity, fn: sum, of: [pv]}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: c, kind: compose, level: consolidation, fn: sum, of: [pv]}\n"},
	"compose.matrix": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: c, kind: compose, level: entity, fn: correlation, of: [pv], matrix: one.csv}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: c, kind: compose, level: entity, fn: correlation, of: [pv], matrix: half.csv}\n"},
	"compose.by": {
		base:    "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: tot, kind: compose, level: entity, fn: sum, of: [pv]}\n  - {id: c, kind: compose, level: entity, fn: allocate, of: [tot]}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: tot, kind: compose, level: entity, fn: sum, of: [pv]}\n  - {id: c, kind: compose, level: entity, fn: allocate, of: [tot], by: pv}\n"},
	"top.ladder": {
		base:    "regime: k\nladder: in_close\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: y, kind: compose, per: block, level: block, fn: sum, of: [x@expected]}\n",
		variant: "regime: k\nsteps:\n  - {id: b, kind: run}\n  - {id: x, kind: derived, per: block, fn: pv_at_curve, of: [b], args: {curve: flat}}\n  - {id: y, kind: compose, per: block, level: block, fn: sum, of: [x@expected]}\n"},
	"plan.overrides": {
		base:    "regime: k\nsteps:\n  - {id: in, kind: plan, plan: inner.yaml, overrides: {on: y}}\n",
		variant: "regime: k\nsteps:\n  - {id: in, kind: plan, plan: inner.yaml, overrides: {on: n}}\n"},
}

// TestPlanKeyEffects: each pair's plans, one key apart, compile or run to
// something different.
func TestPlanKeyEffects(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	td, _ := filepath.Abs("../../testdata")
	in := Inputs{Curves: map[string][]float64{"flat": {0.03}, "steep": {0.06}},
		Files: map[string][]string{
			"assumptions": {filepath.Join(td, "liability_assumptions_term.yaml")},
			"holdings":    {filepath.Join(td, "golden", "inputs", "financials.yaml")},
			"market":      {filepath.Join(td, "reporting", "market", "snapshot.yaml")},
		},
		Stresses: map[string]map[string]string{"k": {"a": mortUp, "w": filepath.Join(stressDir, "whole_life_lapse_down.yaml")}}}
	names := make([]string, 0, len(keyEffects))
	for k := range keyEffects {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		e := keyEffects[name]
		t.Run(name, func(t *testing.T) {
			m := m
			if e.ceded {
				m = excModel(t, true)
			}
			run := func(text string) string {
				dir := t.TempDir()
				write(t, dir, "one.csv", "1,0\n0,1\n")
				write(t, dir, "half.csv", "1,0.5\n0.5,1\n")
				write(t, dir, "inner2.yaml", "format_version: 1\nregime: inner\nsteps:\n  - {id: c, kind: run, per: block}\n")
				write(t, dir, "ov1.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing]\n")
				write(t, dir, "ov2.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing, external_sales]\n")
				write(t, dir, "vals/a.csv", "x\n")
				write(t, dir, "vals/b.csv", "x\n")
				write(t, dir, "vals_a/a.csv", "x\n")
				write(t, dir, "inner.yaml", "format_version: 1\nregime: inner\nsettings:\n  - {name: on, kind: choice, values: [y, n]}\nsteps:\n  - {id: b, kind: run, when: \"setting.on == y\"}\n  - {id: c, kind: run}\n")
				p, err := plan.LoadWith(write(t, dir, "plan.yaml", "format_version: 1\n"+text), reg)
				if err != nil {
					return "load: " + err.Error()
				}
				setup := reporting.Setup{Settings: map[string]map[string]any{p.Regime: e.settings}}
				in := in
				if e.market != "" {
					in.Files = maps.Clone(in.Files)
					in.Files["market"] = []string{e.market}
					in.ScenarioSets = t.TempDir()
				}
				g, req, err := Compile(setup, []*plan.Plan{p}, m, in)
				if err != nil {
					return "compile: " + err.Error()
				}
				fp := []string{string(GraphHash(g))}
				fp = append(fp, req.Sentences()...)
				rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
				if err != nil {
					return "execute: " + err.Error()
				}
				for _, n := range rep.Nodes {
					fp = append(fp, fmt.Sprintf("%s %v %s", n.ID, n.State, n.Error))
					if out, ok := rep.Output(n.ID); ok {
						if r, ok := out.(*Result); ok {
							fp = append(fp, fmt.Sprintf("%+v %s", r.Scalars, r.NotComputed))
						}
					}
				}
				return strings.Join(fp, "\n")
			}
			a, b := run(e.base), run(e.variant)
			if strings.HasPrefix(a, "load: ") || strings.HasPrefix(a, "compile: ") || strings.HasPrefix(a, "execute: ") {
				t.Fatalf("the base plan does not compile and run: %s", a)
			}
			if a == b {
				t.Errorf("%s has no effect:\n%s", name, a)
			}
		})
	}
}

// TestSnapshotCurves: a market snapshot's curves: each must be in the
// market snapshot (a curve that is not is a requirement); on another
// source, curves: is named.
func TestSnapshotCurves(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	td, _ := filepath.Abs("../../testdata")
	in := Inputs{Files: map[string][]string{"market": {filepath.Join(td, "reporting", "market", "snapshot.yaml")}, "holdings": {filepath.Join(td, "golden", "inputs", "financials.yaml")}}}
	compile := func(step string) Requirements {
		dir := t.TempDir()
		p := load(t, reg, write(t, dir, "plan.yaml", "format_version: 1\nregime: k\nsteps:\n"+step))
		_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	if req := compile("  - {id: market, kind: snapshot, source: market, curves: [flat_test, upward_test]}\n"); !req.Empty() {
		t.Errorf("curves in the snapshot: %v", req.Sentences())
	}
	req := compile("  - {id: market, kind: snapshot, source: market, curves: [flat_test, nope]}\n")
	if len(req.Inputs) != 1 || !strings.HasPrefix(req.Inputs[0].What, "curve nope is not in the market snapshot snapshot.yaml") || !slices.Equal(req.Inputs[0].Nodes, []string{"k/market"}) {
		t.Errorf("a curve not in the snapshot: %+v", req.Inputs)
	}
	req = compile("  - {id: h, kind: snapshot, source: holdings, curves: [flat_test]}\n")
	if len(req.Missing) != 1 || req.Missing[0].Kind != KindPlanKey || !strings.HasPrefix(req.Missing[0].Name, "curves: on a holdings snapshot") {
		t.Errorf("curves on holdings: %+v", req.Missing)
	}
}

// TestRolledSnapshot: source: rolled rolls the model's own run at month:
// (runner.Model.Roll, the analysis of change's call) and outputs the
// rolled files as blobs, whose hashes are those of RollSnapshot run
// directly; outside a period, or from a run that is not the model's own,
// it is a requirement.
func TestRolledSnapshot(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	o := fixtureOptions(t, filepath.Join(td, "modelpoints_term.csv"), false, "")
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	reg := registry(t)
	dir := t.TempDir()
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: base, kind: run}
  - {id: rolled, kind: snapshot, source: rolled, from: base, month: 3}
`))
	blobs, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Blobs: blobs, Work: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := rep.Output("k/rolled")
	r, ok := out.(*Result)
	if !ok || r.NotComputed != "" || r.Snapshot == "" {
		t.Fatalf("rolled output %#v", out)
	}
	direct := t.TempDir()
	if err := runner.RollSnapshot(o, 3, direct); err != nil {
		t.Fatal(err)
	}
	if len(r.Rolled) != 6 {
		t.Errorf("%d rolled files, want 6 (three lines' in-force and layout): %+v", len(r.Rolled), r.Rolled)
	}
	for _, f := range r.Rolled {
		b, err := os.ReadFile(filepath.Join(direct, "rolled", f.Name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != string(f.Hash) || !blobs.Has(f.Hash) {
			t.Errorf("%s: blob %s is not RollSnapshot's file", f.Name, f.Hash)
		}
	}
	// Outside a period (no blob store), and from a run with a scenario set.
	for _, c := range []struct{ plan, want string }{
		{"  - {id: base, kind: run}\n  - {id: rolled, kind: snapshot, source: rolled, from: base, month: 3}\n", "rolled snapshot outside a period"},
		{"  - {id: base, kind: run, scenarios: x}\n  - {id: rolled, kind: snapshot, source: rolled, from: base, month: 3}\n", "from: base (only the model's own run rolls; scenarios not carried)"},
		{"  - {id: base, kind: run}\n  - {id: rolled, kind: snapshot, source: rolled, from: base, month: 0}\n", "month: 0"},
		{"  - {id: base, kind: run, scope: {product: [term]}}\n  - {id: rolled, kind: snapshot, source: rolled, from: base, month: 3}\n", "from: base (only the model's own run rolls; scope not carried)"},
		{"  - {id: base, kind: run, per: block, solve: {target: run_off}}\n  - {id: rolled, kind: snapshot, source: rolled, from: base, month: 3}\n", "from: base (the solve is not carried: the roll carries the liabilities only)"},
	} {
		p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n"+c.plan))
		_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(req.Missing, func(x Missing) bool { return strings.HasPrefix(x.Name, c.want) && slices.Contains(x.Nodes, "k/rolled") }) {
			t.Errorf("want %q: %v", c.want, req.Sentences())
		}
	}
}

// TestRiskNeutralFlavor: flavor: risk_neutral is a requirement naming the
// step, and the run's own node is not computed (never a real-world run);
// its LCF nodes still run.
func TestRiskNeutralFlavor(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: rn, kind: run, flavor: risk_neutral}\n  - {id: rw, kind: run, flavor: real_world}\n"))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Missing) != 1 || req.Missing[0].Name != "flavor: risk_neutral (risk-neutral runs are not built yet: rn)" || !slices.Equal(req.Missing[0].Nodes, []string{"k/rn"}) {
		t.Fatalf("requirements %+v", req.Missing)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := rep.Output("k/rn"); !strings.Contains(out.(*Result).NotComputed, "risk-neutral runs are not built yet") {
		t.Errorf("rn's output %#v", out)
	}
	if out, _ := rep.Output("k/rw"); out.(*Result).NotComputed != "" || len(out.(*Result).Lines) != 3 {
		t.Errorf("rw's output %#v", out)
	}
	if extra := RunNotComputed(rep, req); len(extra) != 0 {
		t.Errorf("not computed and not listed: %+v", extra)
	}
}

// TestDerivedSticky: sticky: true on a grouping step whose rule set is
// sticky acts (the rule set keeps carried units); on a rule set that is
// not sticky, or on another function, it is named.
func TestDerivedSticky(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	for _, c := range []struct {
		rules, step, want string
	}{
		{"units:\n  name: r\n  sticky: true\n  key:\n    - {line: name}\n", "fn: group, of: [inforce], sticky: true, args: {rules: rules.yaml}", ""},
		{"units:\n  name: r\n  key:\n    - {line: name}\n", "fn: group, of: [inforce], sticky: true, args: {rules: rules.yaml}", "sticky: true (the rule set r is not sticky"},
		{"units:\n  name: r\n  key:\n    - {line: name}\n", "fn: pv_at_curve, of: [inforce], sticky: true, args: {curve: flat}", "sticky: true on fn pv_at_curve"},
	} {
		dir := t.TempDir()
		write(t, dir, "rules.yaml", c.rules)
		p := load(t, reg, write(t, dir, "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n  - {id: g, kind: derived, "+c.step+"}\n"))
		_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
		if err != nil {
			t.Fatal(err)
		}
		named := slices.ContainsFunc(req.Missing, func(x Missing) bool {
			return x.Kind == KindPlanKey && strings.HasPrefix(x.Name, "sticky:")
		})
		if c.want == "" && named || c.want != "" && !slices.ContainsFunc(req.Missing, func(x Missing) bool { return strings.HasPrefix(x.Name, c.want) }) {
			t.Errorf("%s: %v", c.step, req.Sentences())
		}
	}
}

// TestFiscalYearEnd: issue_year: fiscal groups on the line's entity's
// year_end (with a 03-31 year end a record issued 2025-02-01 is in FY2025
// and one issued 2025-05-01 in FY2026: named by the year it ends in,
// VB01_12e); with no structure declared, a requirement, never the calendar
// year.
func TestFiscalYearEnd(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	inforce := write(t, t.TempDir(), "term.csv", "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"+
		"FEB,T10,M,30,2025-02-01,250000,0.00,1,annual,10,210.00,N,,,N,,10,,standard,nonsmoker,test\n"+
		"MAY,T10,M,30,2025-05-01,250000,0.00,1,annual,10,210.00,N,,,N,,10,,standard,nonsmoker,test\n")
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "fy.yaml", "units:\n  name: fy\n  key:\n    - {issue_year: fiscal}\n")
	p := load(t, reg, write(t, dir, "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce, scope: {product: [term]}}\n  - {id: g, kind: derived, fn: group, of: [inforce], args: {rules: fy.yaml}, scope: {product: [term]}}\n"))
	o := fixtureOptions(t, inforce, false, "03-31")
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := rep.Output("k/g")
	units := out.(*Result).Units
	if !slices.Equal(units["2025"]["term"], []string{"FEB"}) || !slices.Equal(units["2026"]["term"], []string{"MAY"}) {
		t.Errorf("fiscal units %v", units)
	}

	// An entity whose year_end is only the loader's 12-31 default: a
	// requirement, never the calendar year.
	dflt, err := runner.LoadModel(fixtureOptions(t, inforce, false, ""))
	if err != nil {
		t.Fatal(err)
	}
	_, req, err = Compile(reporting.Setup{}, []*plan.Plan{p}, dflt, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 1 || !strings.HasPrefix(req.Inputs[0].What, "unit rules fy read the fiscal year (issue_year: fiscal), and line term has no entity year end") {
		t.Errorf("default year end: %+v", req.Inputs)
	}

	// No structure declared: a requirement naming the line.
	proj := write(t, t.TempDir(), "projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: term\n    product: term\n    inforce: "+inforce+"\n    inforce_layout: "+filepath.Join(td, "inforce", "actuarigo_standard.yaml")+"\n    assumptions: "+filepath.Join(td, "liability_assumptions_term.yaml")+"\n    reserve_method: pv_cash_flows\n")
	plain, err := runner.LoadModel(runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_, req, err = Compile(reporting.Setup{}, []*plan.Plan{p}, plain, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 1 || !strings.HasPrefix(req.Inputs[0].What, "unit rules fy read the fiscal year (issue_year: fiscal), and line term has no entity year end") || !slices.Equal(req.Inputs[0].Nodes, []string{"k/g"}) {
		t.Errorf("no year end: %+v", req.Inputs)
	}
}

// TestDeficits: a two-block sum_no_offset with one block short: a deficit
// scalar for that block (<compose>.deficit) and a line of information,
// which is not a requirement.
func TestDeficits(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: d
steps:
  - {id: bel, kind: run, per: block, solve: {target: run_off}}
  - {id: req, kind: compose, level: entity, fn: sum_no_offset, of: [bel]}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	dn, ok := nodeByID(g, "d/req/deficit")
	if !ok {
		t.Fatal("no deficit node")
	}
	// The blocks' solves as they would come out: trad requires 5 and its
	// segment holds 3.8 (scale 5/3.8), wl requires 2 of the 4 it holds.
	solved := func(block string, required, held float64) *Result {
		o := runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Scale: required / held, StartMarketValue: required}}}
		h, _ := heldOf("run_off", o)
		return &Result{Solve: &o, Held: map[string]float64{block: h}, Scalars: []runner.Scalar{{Name: "bel", Level: runner.LevelBlock, Owner: block, Value: required}}}
	}
	g2 := &rungraph.Graph{}
	for _, id := range dn.Deps {
		var r *Result
		switch id {
		case "d/bel/block=trad":
			r = solved("trad", 5, 3.8)
		case "d/bel/block=wl":
			r = solved("wl", 2, 4)
		default:
			t.Fatalf("the deficit node reads %s", id)
		}
		if _, err := g2.Add(rungraph.Node{ID: id, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g2.Add(dn); err != nil {
		t.Fatal(err)
	}
	rep, err := g2.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := rep.Output("d/req/deficit")
	r := out.(*Result)
	if len(r.Scalars) != 1 || r.Scalars[0].Name != "req.deficit" || r.Scalars[0].Owner != "trad" || r.Scalars[0].Level != runner.LevelBlock || math.Abs(r.Scalars[0].Value-1.2) > 1e-9 {
		t.Errorf("deficits %+v", r.Scalars)
	}
	info := RunInformation(rep)
	if !slices.Equal(info, []string{"d · req: block trad needs 1.20 more than its account holds"}) {
		t.Errorf("information %q", info)
	}
	if len(RunNotComputed(rep, req)) != 0 || len(RunRequirements(rep)) != 0 {
		t.Error("a deficit is a requirement")
	}

	// Members with no held amount (not solves): a line saying no deficit
	// can be shown, for each.
	q := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: d
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: req, kind: compose, level: entity, fn: sum_no_offset, of: [pv]}
`))
	g3, req3, err := Compile(reporting.Setup{}, []*plan.Plan{q}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil || !req3.Empty() {
		t.Fatalf("%v %v", err, req3.Sentences())
	}
	rep3, err := g3.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"d · req: block trad has no held amount (not a solve): no deficit can be shown", "d · req: block wl has no held amount (not a solve): no deficit can be shown"}
	if got := withoutHorizon(RunInformation(rep3)); !slices.Equal(got, want) {
		t.Errorf("information %q", got)
	}
}

// A nested plan's override of a values_from setting is checked against
// the entries (the loader checks overrides against values: only).
func TestValuesFromOverride(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "vals/a.csv", "x\n")
	write(t, dir, "vals/b.csv", "x\n")
	write(t, dir, "inner.yaml", "format_version: 1\nregime: inner\nsettings:\n  - {name: f, kind: choice, values_from: vals}\nsteps:\n  - {id: b, kind: run}\n")
	p := load(t, reg, write(t, dir, "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: in, kind: plan, plan: inner.yaml, overrides: {f: zz}}\n"))
	_, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err == nil || !strings.Contains(err.Error(), `overrides: f: "zz" is not one of a, b (values_from vals)`) {
		t.Errorf("err = %v", err)
	}
}

// A run whose assumptions: names a snapshot that is not an assumptions
// snapshot takes no overlay from it: its LCF nodes are the base run's
// (sensitivityOf), and the key is named.
func TestAssumptionsNotAnAssumptionsSnapshot(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: h, kind: snapshot, source: holdings, overlay: "+mortUp+"}\n  - {id: b, kind: run}\n  - {id: r, kind: run, assumptions: h}\n"))
	g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	lcf := func(id string) []string {
		n, ok := nodeByID(g, id)
		if !ok {
			t.Fatalf("no node %s", id)
		}
		var out []string
		for _, d := range n.Deps {
			if strings.HasPrefix(d, "lcf/") {
				out = append(out, d)
			}
		}
		sort.Strings(out)
		return out
	}
	if b, r := lcf("k/b"), lcf("k/r"); len(b) != 3 || !slices.Equal(b, r) {
		t.Errorf("r's LCF nodes %v, the base run's %v", r, b)
	}
}
