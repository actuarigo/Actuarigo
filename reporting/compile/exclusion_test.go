package compile

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// US3b: the exclusion tests. The block solves are a stub (the fixtures have
// no asset segment): solveHook gives each solve a reserve from a rule of
// the test and the PV of its block's benefits net of ceded benefits on a
// made-up discount path, D(t) = 1.003^−(t+1) to the end of month t, from
// the solve's own line values (projection.Aggregate.PVBenefitsAt; the
// runner's own on a collar's path is TestBlockPVBenefits).

var vm20Categories, _ = filepath.Abs("../../regimes/us_stat/vm20/categories.yaml")

func excDiscount(n int) []float64 {
	d := make([]float64, n)
	for t := range d {
		d[t] = math.Pow(1.003, -float64(t+1))
	}
	return d
}

// solveCall is one call of the stub: the solve asked for, its lines and
// the PV of their benefits.
type solveCall struct {
	bs     runner.BlockSolve // the first block's
	blocks []string          // every block solved, in order
	shares []float64         // the split shares, nil for none
	lines  []string          // the lines solved
	on     [][]string        // the lines asked for (solveBlocksOnHook), nil for every block whole
	pv     float64
	gross  float64 // the same before what is ceded
}

// solveHook stubs the block solves (one block, several, some lines) with
// reserve(call) as the reserve: one call across every block solved.
func solveHook(t *testing.T, reserve func(solveCall) float64) *[]solveCall {
	t.Helper()
	var calls []solveCall
	old, oldBlocks, oldOn := solveBlockHook, solveBlocksHook, solveBlocksOnHook
	t.Cleanup(func() { solveBlockHook, solveBlocksHook, solveBlocksOnHook = old, oldBlocks, oldOn })
	solve := func(bss []runner.BlockSolve, shares []float64, on [][]string) (runner.SolveOutcome, error) {
		call := solveCall{bs: bss[0], shares: shares, on: on}
		for _, bs := range bss {
			call.blocks = append(call.blocks, bs.Block)
			for _, byLine := range bs.Results[:1] {
				for name, v := range byLine {
					call.lines = append(call.lines, name)
					pv, err := v.Total().PVBenefitsAt(excDiscount(v.Total().Len()))
					if err != nil {
						return runner.SolveOutcome{}, err
					}
					gross, err := v.Total().PVGrossBenefitsAt(excDiscount(v.Total().Len()))
					if err != nil {
						return runner.SolveOutcome{}, err
					}
					call.pv += pv
					call.gross += gross
				}
			}
		}
		slices.Sort(call.lines)
		r := reserve(call)
		bs := bss[0]
		out := runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true, StartMarketValue: r}, Reserve: r, PerScenario: []float64{r}}, Scenarios: bs.Scenarios}
		if len(bss) > 1 {
			for range bss {
				out.SegmentReserves = append(out.SegmentReserves, []assets.ScenarioReserve{{Reserve: r / float64(len(bss))}})
			}
		}
		if _, collar := bs.Target.(*assets.Collar); collar && bs.PVBenefits { // as the runner: a collar's alone
			out.PVBenefits, out.PVGrossBenefits = []float64{call.pv}, []float64{call.gross}
		}
		calls = append(calls, call)
		return out, nil
	}
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		return solve([]runner.BlockSolve{bs}, nil, nil)
	}
	solveBlocksHook = func(_ context.Context, _ *runner.Model, bss []runner.BlockSolve, shares []float64) (runner.SolveOutcome, error) {
		return solve(bss, shares, nil)
	}
	solveBlocksOnHook = func(_ context.Context, _ *runner.Model, bss []runner.BlockSolve, shares []float64, lines [][]string) (runner.SolveOutcome, error) {
		return solve(bss, shares, lines)
	}
	return &calls
}

// excModel is a made-up model of three blocks, one entity: tb a term line
// (term, coinsured 40% when ceded), mix a term line and a whole life line
// (term_m, whole_life), wb nothing else.
func excModel(t *testing.T, ceded bool) *runner.Model {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i := 1; i < len(rows); i++ {
		rows[i] = "M_" + rows[i] // the mixed block's term records: their own ids
	}
	termM := write(t, dir, "modelpoints_term_m.csv", strings.Join(rows, "\n")+"\n")
	line := func(name, product, inforce, basis, extra string) string {
		if !filepath.IsAbs(inforce) {
			inforce = filepath.Join(td, inforce)
		}
		return "  - name: " + name + "\n    product: " + product + "\n    inforce: " + inforce +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, basis) +
			"\n    reserve_method: pv_cash_flows\n" + extra
	}
	re := ""
	if ceded {
		re = "    reinsurance: " + filepath.Join(td, "reinsurance_term_nb.yaml") + "\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		line("term", "term", "modelpoints_term.csv", "liability_assumptions_term.yaml", re) +
		line("term_m", "term", termM, "liability_assumptions_term.yaml", "") +
		line("whole_life", "whole_life", "modelpoints_wl.csv", "liability_assumptions_wl.yaml", "") +
		"structure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	write(t, dir, "entities.yaml", "format_version: 1\nentities:\n  - {name: co}\n")
	write(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n"+
		"  - {name: tb, entity: co, fungibility: pooled, lines: [term]}\n"+
		"  - {name: mix, entity: co, fungibility: pooled, lines: [term_m, whole_life]}\n")
	p := write(t, dir, "projection.yaml", body)
	m, err := runner.LoadModel(runner.Options{Projection: p, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func excInputs(t *testing.T) Inputs {
	return Inputs{Files: map[string][]string{"market": {goesSetsMarket}}, ScenarioSets: t.TempDir()}
}

func excRun(t *testing.T, setup reporting.Setup, body string, m *runner.Model, in Inputs) (*rungraph.Graph, Requirements, *rungraph.Report) {
	t.Helper()
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", body))
	g, req, err := Compile(setup, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g, req, rep
}

func excResult(t *testing.T, rep *rungraph.Report, id string) *Result {
	t.Helper()
	out, ok := rep.Output(id)
	if !ok {
		t.Fatalf("no node %s", id)
	}
	r, isResult := out.(*Result)
	if !isResult {
		t.Fatalf("%s: %#v", id, out)
	}
	return r
}

func scalarOf(r *Result, name string) (float64, bool) {
	for _, s := range r.Scalars {
		if s.Name == name {
			return s.Value, true
		}
	}
	return 0, false
}

const excCollar = "solve: {target: collar, args: {width: 0.02, discount: earned_rate}}"

// §7.1: the 16 × 1 and 16 × 3 fan-outs. On the GOES fixture's 16
// exclusion scenarios (the FDA line reads them, whole life reads none), a
// run step with assumption_cells [base] is one LCF node per scenario for
// the FDA and one for whole life, and one solve per scenario, each kept,
// its scalar the scenario's with the cell in its name. With three cells,
// mi_minus_1 changing whole life alone and mi_plus_1 changing no line (an
// asset-only stress): the FDA's 16 nodes are the base cell's under every
// cell, whole life has one more node, mi_minus_1's 16 solves are new
// keys and mi_plus_1's 16 are the base's (aliases).
func TestAssumptionCellsFanOut(t *testing.T) {
	m := setsModel(t, "", 0)
	solveHook(t, func(c solveCall) float64 { return 100 + float64(c.bs.Scenarios[0]) })
	in := excInputs(t)
	in.Stresses = map[string]map[string]string{"s": {"mi_minus_1": filepath.Join(stressDir, "whole_life_lapse_down.yaml"), "mi_plus_1": filepath.Join(stressDir, "assets_only.yaml")}}
	count := func(g *rungraph.Graph) (lcf, wlLCF, solves, aliases int) {
		for _, n := range g.Nodes() {
			switch {
			case strings.HasPrefix(n.ID, "lcf/fda/"):
				lcf++
			case strings.HasPrefix(n.ID, "lcf/whole_life/"):
				wlLCF++
			case strings.Contains(n.ID, "/scenario="):
				solves++
				if !n.Keep {
					t.Errorf("%s is not kept", n.ID)
				}
			}
		}
		for id := range g.Aliases() {
			if strings.Contains(id, "/scenario=") {
				aliases++
			}
		}
		return
	}
	one := "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n" +
		"  - {id: sert, kind: run, scenarios: market.vm20_exclusion, assumption_cells: [base], " + excCollar + "}\n"
	g, req, rep := excRun(t, reporting.Setup{}, one, m, in)
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	if lcf, wl, solves, aliases := count(g); lcf != 16 || wl != 1 || solves != 16 || aliases != 0 {
		t.Errorf("16 × 1: %d FDA and %d whole life LCF nodes, %d solves, %d aliases; want 16, 1, 16, 0", lcf, wl, solves, aliases)
	}
	r := excResult(t, rep, "s/sert")
	if len(r.ScenarioReserves) != 16 || len(r.Scalars) != 16 {
		t.Fatalf("%d scenario reserves, %d scalars", len(r.ScenarioReserves), len(r.Scalars))
	}
	for i, s := range r.Scalars {
		sr := r.ScenarioReserves[i]
		if s.Name != "sert.base" || s.Scenario != sr.Scenario || sr.Published != sr.Scenario || s.Value != 100+float64(sr.Scenario) || s.Owner != "main" {
			t.Errorf("scalar %+v, solve %+v", s, sr)
		}
	}
	solve := excResult(t, rep, "s/sert/stress=base/block=main/scenario=9")
	if len(solve.ScenarioNames) != 1 || solve.ScenarioNames[0] != "GOES scenario 9 of the 16 exclusion-test scenarios" {
		t.Errorf("scenario 9's solve names %q", solve.ScenarioNames)
	}

	three := strings.Replace(one, "[base]", "[mi_minus_1, base, mi_plus_1]", 1)
	g3, req3, rep3 := excRun(t, reporting.Setup{}, three, m, in)
	if !req3.Empty() {
		t.Fatalf("requirements %v", req3.Sentences())
	}
	if lcf, wl, solves, aliases := count(g3); lcf != 16 || wl != 2 || solves != 32 || aliases != 16 {
		t.Errorf("16 × 3: %d FDA and %d whole life LCF nodes, %d solves, %d aliases; want 16, 2, 32, 16", lcf, wl, solves, aliases)
	}
	for k := 1; k <= 16; k++ {
		plus, base := "s/sert/stress=mi_plus_1/block=main/scenario="+strconv.Itoa(k), "s/sert/stress=base/block=main/scenario="+strconv.Itoa(k)
		if g3.Aliases()[plus] != base {
			t.Errorf("%s is not the base cell's solve (alias %q)", plus, g3.Aliases()[plus])
		}
	}
	if r3 := excResult(t, rep3, "s/sert"); len(r3.ScenarioReserves) != 48 {
		t.Errorf("16 × 3: %d scenario reserves", len(r3.ScenarioReserves))
	}

	// A cell that is no stress of the plan is a requirement naming it.
	_, reqBad, _ := excRun(t, reporting.Setup{}, strings.Replace(one, "[base]", "[base, nowhere]", 1), m, in)
	if !slices.ContainsFunc(reqBad.Inputs, func(x MissingInput) bool {
		return strings.Contains(x.What, "the assumption cell nowhere is not a stress of s") && slices.Contains(x.Nodes, "s/sert/stress=nowhere")
	}) {
		t.Errorf("requirements %v", reqBad.Sentences())
	}
}

// typedBenefits is the PV of a line value's benefits net of ceded benefits
// on excDiscount, typed a second time from its total's columns.
func typedBenefits(v *runner.LineValue) float64 {
	a := v.Total()
	d := excDiscount(a.Len())
	pv := 0.0
	for m := range a.Len() {
		b := a.DeathBenefits[m] + a.Surrenders[m] + a.AnnuityPayments[m] + a.AnnuitizationAV[m] + a.CashDividends(m) -
			a.CededDeathBenefits[m] - a.CededSurrenders[m] - a.CededAnnuityPayments[m] - a.CededAnnuitizations[m] - a.CededRiderClaims[m]
		if a.Riders != nil {
			b += a.Riders.Claims[m]
		}
		pv += b * d[m]
	}
	return pv
}

// §7.2: exclusion_ratio against a hand computation on the made-up term
// block tb over the GOES fixture's 16 exclusion scenarios: the stub's
// reserve is 5,000 in the baseline scenario 9 and 5,000 + x c k/16 in
// scenario k (x the ratio aimed at, c the block's PV of benefits), so a is
// 5,000, b scenario 16's and the ratio x: 5.9% passes, 6.1% fails, against
// a threshold of 6%; c is the term line's benefits' PV, typed a second
// time from its LCF node's columns.
func TestExclusionRatio(t *testing.T) {
	m := excModel(t, false)
	for _, x := range []float64{0.059, 0.061} {
		solveHook(t, func(c solveCall) float64 {
			if k := c.bs.Scenarios[0]; k != 9 {
				return 5000 + x*c.pv*float64(k)/16
			}
			return 5000
		})
		body := "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n" +
			"  - {id: sert, kind: run, per: block, scope: {line: [term]}, scenarios: market.vm20_exclusion, assumption_cells: [base], " + excCollar + "}\n" +
			"  - {id: set_ratio, kind: derived, per: block, scope: {line: [term]}, fn: exclusion_ratio, of: [sert], args: {baseline: 9, threshold: 0.06, benefits: pv_benefits}}\n"
		_, req, rep := excRun(t, reporting.Setup{}, body, m, excInputs(t))
		if !req.Empty() {
			t.Fatalf("requirements %v", req.Sentences())
		}
		lcf := excResult(t, rep, "lcf/term/scenario=0")
		c := typedBenefits(lcf.Line)
		a, b := 5000.0, 5000+x*c
		r := excResult(t, rep, "s/set_ratio/block=tb")
		want := map[string]float64{"set_ratio": (b - a) / c, "set_ratio.a": a, "set_ratio.b": b, "set_ratio.c": c, "set_ratio.threshold": 0.06, "set_ratio.b_scenario": 16, "set_ratio.b_cell": 1}
		for name, w := range want {
			if got, ok := scalarOf(r, name); !ok || math.Abs(got-w) > 1e-9*math.Max(1, math.Abs(w)) {
				t.Errorf("x %v: %s %v, hand-built %v", x, name, got, w)
			}
		}
		pass := x < 0.06
		if r.Bool == nil || *r.Bool != pass {
			t.Errorf("x %v: pass %v, want %v", x, r.Bool, pass)
		}
		if p, _ := scalarOf(r, "set_ratio.pass"); (p == 1) != pass {
			t.Errorf("x %v: pass scalar %v", x, p)
		}
		if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "scenario 16, cell base") {
			t.Errorf("notes %q", r.Notes)
		}
	}
}

// ACT-349: with c, the baseline's PV of benefits after reinsurance, only
// the rounding of the amount before it, or negative, the test is not
// computed whatever c's sign; one part in a million retained is a real c,
// and the test is computed. b is above a throughout, so before the fix a
// negative c passed.
func TestExclusionRatioZeroOrNegativeBenefits(t *testing.T) {
	m := excModel(t, false)
	const zero = "not computed: the benefits of group tb are ceded in full, or all but a rounding amount, so its stochastic exclusion ratio test cannot be computed"
	const negative = "not computed: the benefits of group tb after reinsurance have a negative present value on the baseline scenario 9, so its stochastic exclusion ratio test cannot be computed"
	for _, c := range []struct {
		net  float64 // c as a share of the amount before reinsurance
		want string
	}{{0, zero}, {3e-17, zero}, {-3e-17, zero}, {1e-10, zero}, {-1e-10, zero}, {-1e-6, negative}, {-0.05, negative}, {1e-6, ""}, {0.01, ""}, {1, ""}} {
		solveHook(t, func(call solveCall) float64 {
			if call.bs.Scenarios[0] == 9 {
				return 5000
			}
			return 5001
		})
		solve := solveBlockHook
		solveBlockHook = func(ctx context.Context, m *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
			out, err := solve(ctx, m, bs)
			if len(out.PVBenefits) == 1 {
				out.PVBenefits = []float64{c.net * out.PVGrossBenefits[0]}
			}
			return out, err
		}
		body := "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n" +
			"  - {id: sert, kind: run, per: block, scope: {line: [term]}, scenarios: market.vm20_exclusion, assumption_cells: [base], " + excCollar + "}\n" +
			"  - {id: set_ratio, kind: derived, per: block, scope: {line: [term]}, fn: exclusion_ratio, of: [sert]}\n"
		_, _, rep := excRun(t, reporting.Setup{}, body, m, excInputs(t))
		r := excResult(t, rep, "s/set_ratio/block=tb")
		if r.NotComputed != c.want || (r.Bool == nil) != (c.want != "") {
			t.Errorf("c %v of the amount before reinsurance: %q, pass %v; want %q", c.net, r.NotComputed, r.Bool, c.want)
		}
		if waits := strings.HasPrefix(r.Awaited, "the stochastic exclusion test of group tb, whose benefits "); waits != (c.want != "") {
			t.Errorf("c %v: what its gates wait for %q", c.net, r.Awaited)
		}
	}
}

// The threshold as the lesser of 6% and a setting (VM-22 7.C.1), and a
// threshold setting not set: a requirement, the test not computed.
func TestExclusionThreshold(t *testing.T) {
	m := excModel(t, false)
	solveHook(t, func(c solveCall) float64 {
		if c.bs.Scenarios[0] == 9 {
			return 5000
		}
		return 5000 + 0.05*c.pv
	})
	body := "format_version: 1\nregime: s\nsettings:\n  - {name: materiality, kind: rate}\nsteps:\n  - {id: market, kind: snapshot, source: market}\n" +
		"  - {id: sert, kind: run, per: block, scope: {line: [term]}, scenarios: market.vm20_exclusion, assumption_cells: [base], " + excCollar + "}\n" +
		"  - {id: set_ratio, kind: derived, per: block, scope: {line: [term]}, fn: exclusion_ratio, of: [sert], args: {threshold: {min: [0.06, setting.materiality]}}}\n"
	for _, c := range []struct {
		materiality any
		pass        bool
	}{{0.04, false}, {0.10, true}} {
		_, req, rep := excRun(t, reporting.Setup{Settings: map[string]map[string]any{"s": {"materiality": c.materiality}}}, body, m, excInputs(t))
		if !req.Empty() {
			t.Fatalf("requirements %v", req.Sentences())
		}
		r := excResult(t, rep, "s/set_ratio/block=tb")
		th, _ := scalarOf(r, "set_ratio.threshold")
		if r.Bool == nil || *r.Bool != c.pass || th != math.Min(0.06, c.materiality.(float64)) {
			t.Errorf("materiality %v: pass %v, threshold %v", c.materiality, r.Bool, th)
		}
	}
	_, req, _ := excRun(t, reporting.Setup{}, body, m, excInputs(t))
	if !slices.ContainsFunc(req.Inputs, func(x MissingInput) bool { return strings.Contains(x.What, "setting materiality of s is not set") }) {
		t.Errorf("requirements %v", req.Sentences())
	}
}

// excGroupsPlan is a made-up plan over the exclusion test groups (blank:
// each category within each block): the SERT per group, the SR of a group
// failing it, and, for a group passing, the legacy formula reserve of its
// records (formula_reserve method: line: a gate sending a group to another
// chapter's step, as VM-22 3.G does), summed.
const excGroupsPlan = `format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories], args: {chapter: vm20}}
  - {id: sert, kind: run, per: "unit:groups", scenarios: market.vm20_exclusion, assumption_cells: [base], COLLAR}
  - {id: set_ok, kind: derived, per: "unit:groups", fn: exclusion_ratio, of: [sert], args: {chapter: vm20}}
  - {id: sr, kind: run, per: "unit:groups", COLLAR, when: "not set_ok"}
  - {id: legacy, kind: derived, per: "unit:groups", fn: formula_reserve, of: [groups], args: {method: line}, when: "set_ok"}
  - {id: total, kind: compose, fn: sum, of: [sr, legacy]}
`

func groupsPlan() string {
	return strings.NewReplacer("CATEGORIES", vm20Categories, "COLLAR", excCollar).Replace(excGroupsPlan)
}

// excRule is the stub's reserves for the groups tests: an SERT solve fails
// (ratio 10%) on a term line's records and passes (1%) on the others; an
// SR solve is 700 on the whole life line, 600 on a term line.
func excRule(c solveCall) float64 {
	if c.bs.PVBenefits {
		x := 0.01
		if slices.ContainsFunc(c.lines, func(l string) bool { return strings.HasPrefix(l, "term") }) {
			x = 0.10
		}
		if c.bs.Scenarios[0] == 9 {
			return 5000
		}
		return 5000 + x*c.pv
	}
	if slices.Contains(c.lines, "whole_life") {
		return 700
	}
	return 600
}

// §7.4 and §5: gates per group. Blank groups are each category within each
// block: tb/term, mix/term and mix/all_other. In the one block mix, the term
// group fails the SERT and runs its SR (solved on its line alone), the all
// other group passes, skips the SR and its records go to the legacy
// formula reserve; each group's gate is its own. With the term group of
// mix certified (set_certified) it passes untested; with run_set: false
// every group runs the SR.
func TestGatesPerGroup(t *testing.T) {
	m := excModel(t, false)
	calls := solveHook(t, excRule)
	g, req, rep := excRun(t, reporting.Setup{}, groupsPlan(), m, excInputs(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}

	if _, ok := nodeByID(g, "s/sr/gate"); ok {
		t.Error("a static gate for a step gated per group")
	}
	state := func(rep *rungraph.Report, id string) rungraph.State {
		n, ok := rep.Node(id)
		if !ok {
			t.Fatalf("no node %s", id)
		}
		return n.State
	}
	for group, fails := range map[string]bool{"tb/term": true, "mix/term": true, "mix/all_other": false} {
		ok := excResult(t, rep, "s/set_ok/unit="+group)
		if ok.Bool == nil || *ok.Bool == fails {
			t.Errorf("%s: set_ok %v", group, ok.Bool)
		}
		block, _, _ := strings.Cut(group, "/")
		sr, legacy := state(rep, "s/sr/unit="+group+"/block="+block), state(rep, "s/legacy/unit="+group)
		if fails && (sr != rungraph.Done || legacy != rungraph.NotNeeded) || !fails && (sr != rungraph.NotNeeded || legacy != rungraph.Done) {
			t.Errorf("%s: SR %s, legacy %s", group, sr, legacy)
		}
	}
	srLines := map[string]bool{}
	for _, c := range *calls {
		if !c.bs.PVBenefits {
			on := ""
			if c.on != nil {
				on = strings.Join(c.on[0], ",")
			}
			srLines[on] = true
			if _, isCollar := c.bs.Target.(*assets.Collar); !isCollar {
				t.Errorf("SR target %T", c.bs.Target)
			}
		}
	}
	if !srLines["term_m"] || !srLines[""] || len(srLines) != 2 {
		t.Errorf("SR solves over lines %v: want mix's term_m alone and tb whole", srLines)
	}
	legacy := excResult(t, rep, "s/legacy/unit=mix/all_other")
	if len(legacy.Lines["whole_life"]) != 1 || len(legacy.Lines) != 1 {
		t.Errorf("legacy reserve lines %v", legacy.Lines)
	}
	total := excResult(t, rep, "s/total")
	wl, _ := scalarOf(legacy, "legacy")
	if s, _ := scalarOf(total, "total"); math.Abs(s-(600+600+wl)) > 1e-6 {
		t.Errorf("total %v, want two term SRs of 600 and the whole life legacy reserve %v", s, wl)
	}

	certified := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {SetCertified: []string{"mix/term"}}}}}
	_, _, rep = excRun(t, certified, groupsPlan(), m, excInputs(t))
	if ok := excResult(t, rep, "s/set_ok/unit=mix/term"); ok.Bool == nil || !*ok.Bool || !strings.Contains(ok.Notes[0], "certified") {
		t.Errorf("certified group: %v %q", ok.Bool, ok.Notes)
	}
	if state(rep, "s/sr/unit=mix/term/block=mix") != rungraph.NotNeeded || state(rep, "s/sr/unit=tb/term/block=tb") != rungraph.Done {
		t.Error("the certified group runs its SR, or its neighbor does not")
	}
	off := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {Tests: map[string]bool{"run_set": false}}}}}
	_, _, rep = excRun(t, off, groupsPlan(), m, excInputs(t))
	for _, group := range []string{"tb/term", "mix/term", "mix/all_other"} {
		block, _, _ := strings.Cut(group, "/")
		if state(rep, "s/sr/unit="+group+"/block="+block) != rungraph.Done {
			t.Errorf("run_set false: %s does not run its SR", group)
		}
	}
}

// grossPlan is a made-up plan over the term lines' exclusion test groups,
// net and gross (VM-20 8.D): each its SERT and SR, the gross SR gated by
// grossWhen; the floor 100 a stand-in for the reserves the SR is the
// greater of; post and pre the post- and pre-reinsurance-ceded reserves;
// the credit their difference. Its setting single_basis is VM-22 7.C.2.e's
// election (both, pre or post; default both).
func grossPlan(grossWhen string) string {
	return strings.NewReplacer("CATEGORIES", vm20Categories, "COLLAR", excCollar, "GROSS_WHEN", grossWhen).Replace(`format_version: 1
regime: s
settings:
  - {name: single_basis, kind: choice, values: [both, pre, post], default: both}
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories]}
  - {id: sert, kind: run, per: "unit:groups", scope: {line: [term]}, scenarios: market.vm20_exclusion, assumption_cells: [base], COLLAR}
  - {id: sert_gross, kind: run, per: "unit:groups", scope: {line: [term]}, reinsurance: gross, scenarios: market.vm20_exclusion, assumption_cells: [base], COLLAR}
  - {id: set_ok, kind: derived, per: "unit:groups", scope: {line: [term]}, fn: exclusion_ratio, of: [sert]}
  - {id: set_ok_gross, kind: derived, per: "unit:groups", scope: {line: [term]}, fn: exclusion_ratio, of: [sert_gross]}
  - {id: sr, kind: run, per: "unit:groups", scope: {line: [term]}, COLLAR, when: "not set_ok"}
  - {id: sr_gross, kind: run, per: "unit:groups", scope: {line: [term]}, reinsurance: gross, COLLAR, when: "GROSS_WHEN"}
  - {id: floor, kind: derived, per: "unit:groups", scope: {line: [term]}, fn: scale, args: {by: 100}}
  - {id: post, kind: compose, per: "unit:groups", scope: {line: [term]}, fn: max, of: [sr, floor]}
  - {id: pre, kind: compose, per: "unit:groups", scope: {line: [term]}, fn: max, of: [sr_gross, floor]}
  - {id: credit, kind: derived, per: "unit:groups", scope: {line: [term]}, fn: difference, of: [pre, post]}
`)
}

// grossRule is the stub's reserves for the gross and net tests: an SERT
// solve fails (10%) gross and passes (1%) net; an SR solve is 900 gross,
// 600 net.
func grossRule(c solveCall) float64 {
	if c.bs.PVBenefits {
		x := 0.01
		if c.bs.Gross {
			x = 0.10
		}
		if c.bs.Scenarios[0] == 9 {
			return 5000
		}
		return 5000 + x*c.pv
	}
	if c.bs.Gross {
		return 900
	}
	return 600
}

// §7.5 and §6: gross and net. The coinsured term group tb/term passes the
// SERT net and fails it gross (its own test on the pre-reinsurance-ceded
// run, VM-20 8.D.2.a), so its gross SR runs (a collar, 8.D.2.c) and its
// net SR does not; the credit for reinsurance is the pre-reinsurance-ceded
// reserve less the post (8.D.1), here the gross SR less the floor the net
// reserve is held at.
func TestGrossAndNet(t *testing.T) {
	m := excModel(t, true)
	calls := solveHook(t, grossRule)
	body := grossPlan("not set_ok_gross")
	_, req, rep := excRun(t, reporting.Setup{}, body, m, excInputs(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	net, gross := excResult(t, rep, "s/set_ok/unit=tb/term"), excResult(t, rep, "s/set_ok_gross/unit=tb/term")
	if net.Bool == nil || !*net.Bool || gross.Bool == nil || *gross.Bool {
		t.Fatalf("SERT net %v, gross %v: want pass net, fail gross", net.Bool, gross.Bool)
	}
	cn, _ := scalarOf(net, "set_ok.c")
	cg, _ := scalarOf(gross, "set_ok_gross.c")
	if !(cg > cn) {
		t.Errorf("c gross %v not above c net %v: the gross run cedes nothing", cg, cn)
	}
	if n, _ := rep.Node("s/sr/unit=tb/term/block=tb"); n.State != rungraph.NotNeeded {
		t.Errorf("net SR %s", n.State)
	}
	if r := excResult(t, rep, "s/sr_gross/unit=tb/term/block=tb"); len(r.Scalars) != 1 || r.Scalars[0].Value != 900 {
		t.Errorf("gross SR %+v", r.Scalars)
	}
	srCalls := 0
	for _, c := range *calls {
		if !c.bs.PVBenefits {
			srCalls++
			if _, isCollar := c.bs.Target.(*assets.Collar); !c.bs.Gross || !isCollar {
				t.Errorf("SR solve gross %v, target %T: want the gross run's collar alone", c.bs.Gross, c.bs.Target)
			}
		}
	}
	if srCalls != 1 {
		t.Errorf("%d SR solves, want the gross one", srCalls)
	}
	credit := excResult(t, rep, "s/credit/unit=tb/term")
	if v, _ := scalarOf(credit, "credit"); v != 900-100 {
		t.Errorf("credit %v, want 900 − 100", v)
	}
}

// detModel is the VM-20 NPR fixture lines (testdata/us_stat: Term, ULSG,
// whole life on vm20_npr bands), each its own block of one entity; the ULSG
// line holds the fixture's record paying 9,000 a year for 50 years
// (USG_AHEAD_M45), whose specified premiums are its guaranteed gross
// premiums (6.B.6.a).
func detModel(t *testing.T) *runner.Model {
	t.Helper()
	us, _ := filepath.Abs("../../testdata/us_stat")
	return detModelWith(t, filepath.Join(us, "fixture_ulsg.yaml"))
}

// detModelWith is detModel with the ULSG line on the assumptions file ulsg.
func detModelWith(t *testing.T, ulsg string) *runner.Model {
	t.Helper()
	us, _ := filepath.Abs("../../testdata/us_stat")
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(us, "fixture_vm20_ulsg.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for i, row := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if i == 0 || strings.HasPrefix(row, "USG_AHEAD_M45,") {
			keep = append(keep, row)
		}
	}
	ulsgInforce := write(t, dir, "ulsg.csv", strings.Join(keep, "\n")+"\n")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nscenarios: {interest: " + filepath.Join(td, "interest_scenarios.yaml") + ", run: 1}\nlines_of_business:\n" +
		"  - {name: us_vm20_term, product: term, inforce: " + filepath.Join(us, "fixture_vm20_term.csv") + ", inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_term_plt.yaml") +
		", assumptions: " + filepath.Join(us, "fixture_vm20_assumptions.yaml") + ", reserve_method: us_stat, statutory_basis: " + filepath.Join(us, "fixture_vm20_basis.yaml") + "}\n" +
		"  - {name: us_vm20_ulsg, product: ul, inforce: " + ulsgInforce + ", inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_ul.yaml") +
		", assumptions: " + ulsg + ", reserve_method: us_stat, statutory_basis: " + filepath.Join(us, "fixture_vm20_other_basis.yaml") + "}\n" +
		"  - {name: us_vm20_wl, product: whole_life, inforce: " + filepath.Join(us, "fixture_vm20_wl.csv") + ", inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") +
		", assumptions: " + filepath.Join(td, "liability_assumptions_wl.yaml") + ", reserve_method: us_stat, statutory_basis: " + filepath.Join(us, "fixture_vm20_other_basis.yaml") + "}\n" +
		"structure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	write(t, dir, "entities.yaml", "format_version: 1\nentities:\n  - {name: co}\n")
	write(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n"+
		"  - {name: tb, entity: co, fungibility: pooled, lines: [us_vm20_term]}\n"+
		"  - {name: ub, entity: co, fungibility: pooled, lines: [us_vm20_ulsg]}\n"+
		"  - {name: wb, entity: co, fungibility: pooled, lines: [us_vm20_wl]}\n")
	p := write(t, dir, "projection.yaml", body)
	m, err := runner.LoadModel(runner.Options{Projection: p, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// §7.3: the DET per group. The ULSG group, its guarantee elected
// non-material, compares the sum of its future valuation net premiums with
// its guaranteed gross premiums' (the NPR's DET columns, summed here a
// second time from the NPR run's line) and passes; the whole life group is
// tested likewise; the Term group is refused with its line (VM-20 6.B.1.b)
// and its DR runs; the ULSG group not elected non-material does not pass
// (6.B.1.a); certification passes only with the non-material election.
func TestDETNetPremiumTest(t *testing.T) {
	m := detModel(t)
	body := strings.ReplaceAll(`format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories], args: {chapter: vm20}}
  - {id: npr, kind: run, per: "unit:groups"}
  - {id: det_ok, kind: derived, per: "unit:groups", fn: det_net_premium_test, of: [npr], args: {chapter: vm20}}
  - {id: dr, kind: run, per: "unit:groups", when: "not det_ok"}
`, "CATEGORIES", vm20Categories)
	nonMaterial := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {NonMaterialSG: []string{"ub/ulsg"}}}}}
	_, req, rep := excRun(t, nonMaterial, body, m, Inputs{})
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	sums := func(line string) (net, gross float64) {
		r := excResult(t, rep, "lcf/"+line+"/scenario="+map[string]string{"us_vm20_ulsg": "1/unit=ub/ulsg", "us_vm20_wl": "0/unit=wb/all_other"}[line])
		a := r.Line.Total().NPR
		for m := range a.DETNetPremiums {
			net, gross = net+a.DETNetPremiums[m], gross+a.DETGrossPremiums[m]
		}
		return net, gross
	}
	for group, line := range map[string]string{"ub/ulsg": "us_vm20_ulsg", "wb/all_other": "us_vm20_wl"} {
		net, gross := sums(line)
		r := excResult(t, rep, "s/det_ok/unit="+group)
		gotNet, _ := scalarOf(r, "det_ok")
		gotGross, _ := scalarOf(r, "det_ok.gross")
		if !(net > 0 && gross > 0) || math.Abs(gotNet-net) > 1e-6 || math.Abs(gotGross-gross) > 1e-6 || r.Bool == nil || *r.Bool != (net <= gross) {
			t.Errorf("%s: net %v gross %v pass %v; summed %v %v", group, gotNet, gotGross, r.Bool, net, gross)
		}
		t.Logf("%s: future valuation net premiums %.2f, guaranteed gross premiums %.2f", group, net, gross)
	}
	if r := excResult(t, rep, "s/det_ok/unit=ub/ulsg"); r.Bool == nil || !*r.Bool {
		t.Errorf("the ULSG group with a non-material guarantee does not pass: %v %q", r.Bool, r.Notes)
	}
	term := excResult(t, rep, "s/det_ok/unit=tb/term")
	if term.Bool == nil || *term.Bool || len(term.Notes) != 1 || term.Notes[0] != detTermRefused || term.NotComputed != "" {
		t.Errorf("term group: %v %q", term.Bool, term.Notes)
	}
	state := func(rep *rungraph.Report, id string) rungraph.State {
		n, _ := rep.Node(id)
		return n.State
	}
	if state(rep, "s/dr/unit=tb/term") != rungraph.Done || state(rep, "s/dr/unit=ub/ulsg") != rungraph.NotNeeded {
		t.Errorf("DR: term %s, ULSG %s", state(rep, "s/dr/unit=tb/term"), state(rep, "s/dr/unit=ub/ulsg"))
	}

	_, _, rep = excRun(t, reporting.Setup{}, body, m, Inputs{})
	if r := excResult(t, rep, "s/det_ok/unit=ub/ulsg"); r.Bool == nil || *r.Bool || !strings.Contains(r.Notes[0], "not elected non-material (VM-20 6.B.1.a)") {
		t.Errorf("ULSG not elected non-material: %v %q", r.Bool, r.Notes)
	}
	certified := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {DetCertified: []string{"ub/ulsg", "tb/term"}}}}}
	_, _, rep = excRun(t, certified, body, m, Inputs{})
	const termInformation = "VM-20 does not exclude Term from the deterministic reserve (6.B.1.b): the deterministic exclusion test's election is not taken for a group holding term, and its deterministic reserve is calculated."
	if got := excResult(t, rep, "s/det_ok/unit=tb/term"); !reflect.DeepEqual(got.Notes, term.Notes) || !slices.Equal(got.Information, []string{termInformation}) {
		t.Errorf("certified term: notes %q, information %q", got.Notes, got.Information)
	}
	refused := excResult(t, rep, "s/det_ok/unit=ub/ulsg")
	if refused.Bool == nil || *refused.Bool || refused.Exclusion != ExclusionMaterialGuarantee || len(refused.Notes) != 1 || !strings.Contains(refused.Notes[0], "not elected non-material (VM-20 6.B.1.a)") ||
		len(refused.Information) != 1 || !strings.Contains(refused.Information[0], "its deterministic reserve is calculated.") {
		t.Errorf("certified material guarantee: %+v", refused)
	}
	certified.USStat.Chapters["vm20"] = reporting.ChapterChoices{DetCertified: []string{"ub/ulsg"}, NonMaterialSG: []string{"ub/ulsg"}}
	_, _, rep = excRun(t, certified, body, m, Inputs{})
	if r := excResult(t, rep, "s/det_ok/unit=ub/ulsg"); r.Bool == nil || !*r.Bool || r.Exclusion != ExclusionCertified {
		t.Errorf("certified non-material guarantee: %+v", r)
	}
}

// OT2b (US3b question 5): a step before reinsurance (reinsurance: gross)
// over a group none of whose lines has a treaty takes its run after
// reinsurance: the untreated groups' results are the net step's, to the
// byte, with no projection of their own; the coinsured group is projected
// without its treaty, as before, and its results differ from the net's.
func TestGrossRunWhereNothingCeded(t *testing.T) {
	body := strings.ReplaceAll(`format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories]}
  - {id: net, kind: run, per: "unit:groups"}
`, "CATEGORIES", vm20Categories)
	projections := func(body string) (int64, *rungraph.Report) {
		m := excModel(t, true)
		before := runner.EngineRuns()
		_, req, rep := excRun(t, reporting.Setup{}, body, m, Inputs{})
		if !req.Empty() {
			t.Fatalf("requirements %v", req.Sentences())
		}
		return runner.EngineRuns() - before, rep
	}
	netOnly, _ := projections(body)
	both, rep := projections(body + `  - {id: gross, kind: run, per: "unit:groups", reinsurance: gross}` + "\n")
	groups := map[string][]string{"tb/term": {"term"}, "mix/term": {"term_m"}, "mix/all_other": {"whole_life"}}
	if netOnly != 3 || both != netOnly+1 {
		t.Errorf("projections: %d net alone, %d with the gross step; want 3 and one more (the coinsured line's)", netOnly, both)
	}
	for group, lines := range groups {
		net, gross := excResult(t, rep, "s/net/unit="+group), excResult(t, rep, "s/gross/unit="+group)
		for _, line := range lines {
			n, g := net.Lines[line], gross.Lines[line]
			if len(n) != 1 || len(g) != 1 {
				t.Fatalf("%s %s: %d net values, %d gross", group, line, len(n), len(g))
			}
			same := reflect.DeepEqual(n[0].Total(), g[0].Total())
			if same != (group != "tb/term") {
				t.Errorf("%s %s: gross equal to net %v", group, line, same)
			}
		}
	}
}

// OT2b, P5: the interim 6.B.5.d rule. The ULSG group (its guarantee
// elected non-material, so it passes the DET on the CSO) on a
// prudent-estimate mortality (mortality.toward: the 2017 CSO itself as the
// industry table, weight 0 on the company's) scaled above the CSO does not
// pass, and the close's information says why in one line; scaled below it,
// it passes as with no toward: block, its sums and note unchanged; with
// none, the measure is not taken.
func TestDETPrudentMortality(t *testing.T) {
	us, _ := filepath.Abs("../../testdata/us_stat")
	cso, _ := filepath.Abs("../../tables/USA_Mortality/2017_cso_loaded_anb.csv")
	dir := t.TempDir()
	write(t, dir, "w.csv", "policy_year,rate\n1,0\n")
	pe := func(scalar string) string {
		return write(t, dir, "ulsg_pe_"+scalar+".yaml", "format_version: 2\nextends: "+filepath.Join(us, "fixture_ulsg.yaml")+
			"\nmortality:\n  scalar: "+scalar+"\n  toward:\n    table: "+cso+"\n    weights: w.csv\n    margins: none\n")
	}
	body := strings.ReplaceAll(`format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories], args: {chapter: vm20}}
  - {id: npr, kind: run, per: "unit:groups"}
  - {id: det_ok, kind: derived, per: "unit:groups", fn: det_net_premium_test, of: [npr], args: {chapter: vm20}}
`, "CATEGORIES", vm20Categories)
	nonMaterial := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {NonMaterialSG: []string{"ub/ulsg"}}}}}
	run := func(m *runner.Model) (*Result, *projection.NPRAggregate) {
		_, req, rep := excRun(t, nonMaterial, body, m, Inputs{})
		if !req.Empty() {
			t.Fatalf("requirements %v", req.Sentences())
		}
		return excResult(t, rep, "s/det_ok/unit=ub/ulsg"), excResult(t, rep, "lcf/us_vm20_ulsg/scenario=1/unit=ub/ulsg").Line.Total().NPR
	}
	base, baseNPR := run(detModel(t))
	if base.Bool == nil || !*base.Bool || len(base.Information) != 0 || baseNPR.DETDeathsPE != 0 || baseNPR.DETDeathsCSO != 0 {
		t.Fatalf("no toward: pass %v information %q, measure %v %v", base.Bool, base.Information, baseNPR.DETDeathsPE, baseNPR.DETDeathsCSO)
	}
	above, aboveNPR := run(detModelWith(t, pe("2.0")))
	if !(aboveNPR.DETDeathsPE > aboveNPR.DETDeathsCSO && aboveNPR.DETDeathsCSO > 0) {
		t.Errorf("above the CSO: measure %v against %v", aboveNPR.DETDeathsPE, aboveNPR.DETDeathsCSO)
	}
	if above.Bool == nil || *above.Bool || len(above.Information) != 1 || !strings.Contains(above.Information[0], "prudent-estimate mortality is above the CSO") {
		t.Errorf("above the CSO: pass %v information %q", above.Bool, above.Information)
	}
	if v, _ := scalarOf(above, "det_ok.pass"); v != 0 {
		t.Errorf("above the CSO: det_ok.pass %v", v)
	}
	below, belowNPR := run(detModelWith(t, pe("0.5")))
	if !(belowNPR.DETDeathsPE < belowNPR.DETDeathsCSO && belowNPR.DETDeathsPE > 0) {
		t.Errorf("below the CSO: measure %v against %v", belowNPR.DETDeathsPE, belowNPR.DETDeathsCSO)
	}
	if below.Bool == nil || !*below.Bool || len(below.Information) != 0 || !slices.Equal(below.Notes, base.Notes) || !reflect.DeepEqual(below.Scalars, base.Scalars) {
		t.Errorf("below the CSO: pass %v information %q notes %q scalars %v, base %q %v", below.Bool, below.Information, below.Notes, below.Scalars, base.Notes, base.Scalars)
	}
	t.Logf("measure: above %.2f against %.2f, below %.2f against %.2f", aboveNPR.DETDeathsPE, aboveNPR.DETDeathsCSO, belowNPR.DETDeathsPE, belowNPR.DETDeathsCSO)
}

// §6.3: VM-22 7.C.2.e's single-basis election for pro-rata coinsurance, on
// a made-up plan: a setting the gross SR's when reads. Elected post (the
// SERT on the post-reinsurance-ceded basis alone), the coinsured group
// passing net is excluded gross too: its gross SR does not run, and the
// credit is the floors' difference, 0; both bases (the setting's default),
// it runs.
func TestSingleBasisElection(t *testing.T) {
	m := excModel(t, true)
	solveHook(t, grossRule)
	body := grossPlan("(setting.single_basis == post and not set_ok) or (not setting.single_basis == post and not set_ok_gross)")
	for basis, runs := range map[string]bool{"post": false, "both": true} {
		setup := reporting.Setup{Settings: map[string]map[string]any{"s": {"single_basis": basis}}}
		_, req, rep := excRun(t, setup, body, m, excInputs(t))
		if !req.Empty() {
			t.Fatalf("requirements %v", req.Sentences())
		}
		n, _ := rep.Node("s/sr_gross/unit=tb/term/block=tb")
		if (n.State == rungraph.Done) != runs {
			t.Errorf("single basis %s: gross SR %s", basis, n.State)
		}
		want := 0.0
		if runs {
			want = 800
		}
		if v, _ := scalarOf(excResult(t, rep, "s/credit/unit=tb/term"), "credit"); v != want {
			t.Errorf("single basis %s: credit %v, want %v", basis, v, want)
		}
	}
}

// US3a's solve choices on an exclusion test's per-scenario solves: with
// stated starting assets and kept scenarios the target is still the collar,
// so c is computed; each kept scenario value carries the cell in its name
// (<step>.<cell>.scenario_reserve) and its own scenario. A run-off solve
// gives no PV of benefits: the ratio is not computed, saying so.
func TestExclusionWithSolveChoices(t *testing.T) {
	m := excModel(t, false)
	calls := solveHook(t, func(c solveCall) float64 {
		if c.bs.Scenarios[0] == 9 {
			return 5000
		}
		return 5000 + 0.03*c.pv
	})
	body := "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n" +
		"  - {id: sert, kind: run, per: block, scope: {line: [term]}, scenarios: market.vm20_exclusion, assumption_cells: [base], solve: {target: collar, starting_assets: {amount: 4000}, keep: scenarios}}\n" +
		"  - {id: set_ratio, kind: derived, per: block, scope: {line: [term]}, fn: exclusion_ratio, of: [sert]}\n"
	_, req, rep := excRun(t, reporting.Setup{}, body, m, excInputs(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	for _, c := range *calls {
		if col, ok := c.bs.Target.(*assets.Collar); !ok || col.Amount == nil || *col.Amount != 4000 || !c.bs.PVBenefits {
			t.Fatalf("solve target %+v, PV asked %v", c.bs.Target, c.bs.PVBenefits)
		}
	}
	r := excResult(t, rep, "s/set_ratio/block=tb")
	if v, _ := scalarOf(r, "set_ratio"); r.Bool == nil || !*r.Bool || math.Abs(v-0.03) > 1e-9 {
		t.Errorf("ratio %v pass %v, want 0.03", v, r.Bool)
	}
	solve := excResult(t, rep, "s/sert/stress=base/block=tb/scenario=7")
	found := false
	for _, k := range solve.ScenarioScalars {
		if k.Name == "sert.base.scenario_reserve" && k.Scenario == 7 {
			found = true
		}
		if !strings.HasPrefix(k.Name, "sert.base.") {
			t.Errorf("kept scalar %s without its cell", k.Name)
		}
	}
	if !found {
		t.Errorf("kept scalars %+v", solve.ScenarioScalars)
	}

	runOff := strings.Replace(body, "solve: {target: collar, starting_assets: {amount: 4000}, keep: scenarios}", "solve: {target: run_off}", 1)
	_, _, rep = excRun(t, reporting.Setup{}, runOff, m, excInputs(t))
	if r := excResult(t, rep, "s/set_ratio/block=tb"); !strings.Contains(r.NotComputed, "gives no present value of benefits on its discount (a collar does)") {
		t.Errorf("run-off: %+v", r)
	}
}

// An exclusion test group elected over two blocks is solved as one (US3a's
// solve across blocks, the collar on the total), scenario by scenario: one
// solve of both blocks per scenario, its reserve and its c the group's, not
// a sum of the blocks' own.
func TestExclusionGroupOverBlocks(t *testing.T) {
	m := excModel(t, false)
	calls := solveHook(t, func(c solveCall) float64 {
		if c.bs.Scenarios[0] == 9 {
			return 5000
		}
		return 5000 + 0.04*c.pv
	})
	setup := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {ExclusionGroups: []reporting.BlockGroup{{Name: "life", Blocks: []string{"tb", "mix"}}}}}}}
	body := strings.NewReplacer("CATEGORIES", vm20Categories, "COLLAR", excCollar).Replace(`format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories], args: {chapter: vm20}}
  - {id: sert, kind: run, per: "unit:groups", scenarios: market.vm20_exclusion, assumption_cells: [base], COLLAR}
  - {id: set_ok, kind: derived, per: "unit:groups", fn: exclusion_ratio, of: [sert], args: {chapter: vm20}}
`)
	_, req, rep := excRun(t, setup, body, m, excInputs(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	if len(*calls) != 16 {
		t.Fatalf("%d solves, want one per scenario", len(*calls))
	}
	pv := 0.0
	for _, c := range *calls {
		if !slices.Equal(c.blocks, []string{"tb", "mix"}) {
			t.Fatalf("solve over blocks %v, want the group's tb and mix as one", c.blocks)
		}
		if c.bs.Scenarios[0] == 9 {
			pv = c.pv
		}
	}
	r := excResult(t, rep, "s/set_ok/unit=life")
	a, _ := scalarOf(r, "set_ok.a")
	cv, _ := scalarOf(r, "set_ok.c")
	ratio, _ := scalarOf(r, "set_ok")
	if a != 5000 || math.Abs(cv-pv) > 1e-9*pv || math.Abs(ratio-0.04) > 1e-9 || r.Bool == nil || !*r.Bool {
		t.Errorf("group a %v c %v (the group's %v) ratio %v pass %v", a, cv, pv, ratio, r.Bool)
	}
}

func TestMaterialGuaranteeCertificationKeepsDeterministicReserve(t *testing.T) {
	const group = "ub/ulsg"
	const dr = 4_000_000.0
	solveHook(t, func(c solveCall) float64 {
		if vm20CallOf(t, c).set == "dr" {
			return dr
		}
		return 1000
	})
	m := vm20Model(t)
	for _, certified := range []bool{false, true} {
		setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
			c.SetCertified = []string{group}
			if certified {
				c.DetCertified = []string{group}
			}
		})
		_, _, rep := vm20Run(t, setup, m)
		for _, step := range []string{"minimum", "minimum_gross"} {
			got, _ := vm20GroupOf(t, rep, step, group)
			if got != dr {
				t.Errorf("%s with DET certification %t: reserve %.2f, want %.2f", step, certified, got, dr)
			}
		}
	}
}

func TestMixedMaterialGuaranteeCertification(t *testing.T) {
	const group = "g_ub"
	const dr = 4_000_000.0
	const ulsgDR = 750_000.0
	const wholeLifeDR = 250_000.0
	solveHook(t, func(c solveCall) float64 {
		if vm20CallOf(t, c).set != "dr" {
			return 1000
		}
		switch strings.Join(c.lines, ",") {
		case "vm20_ulsg":
			return ulsgDR
		case "vm20_wl_u":
			return wholeLifeDR
		default:
			return dr
		}
	})
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: group, Blocks: []string{"ub"}}}
		c.SetCertified, c.DetCertified = []string{group}, []string{group}
	})
	_, _, rep := vm20Run(t, setup, vm20Model(t))
	det := vm20Out(t, rep, "us_stat/vm20.det_ok/unit="+group)
	if det.Bool == nil || *det.Bool || det.Exclusion != ExclusionMaterialGuarantee || len(det.Information) != 1 {
		t.Errorf("mixed group DET: %+v", det)
	}
	standalone := map[string]float64{"ulsg": ulsgDR, "all_other": wholeLifeDR}
	for category := range standalone {
		gate := vm20Out(t, rep, "us_stat/vm20.category_dr_skipped/unit="+group+"/"+category)
		if gate.Bool == nil || *gate.Bool {
			t.Errorf("%s: category DR skipped: %+v", category, gate)
		}
		for _, step := range []string{"dr_category", "dr_category_gross"} {
			if !vm20Ran(t, rep, "us_stat/vm20."+step+"/unit="+group+"/"+category) {
				t.Errorf("%s: %s did not run", category, step)
			}
		}
	}
	for _, step := range []string{"minimum", "minimum_gross"} {
		got, parts := vm20GroupOf(t, rep, step, group)
		if math.Abs(got-dr) > 1e-6 || len(parts) != len(standalone) {
			t.Errorf("%s: reserve %.2f across %d categories, want %.2f across %d", step, got, len(parts), dr, len(standalone))
		}
		for _, part := range parts {
			// With both allocated DRs above the category NPRs and no SR,
			// VM-20 4.C and 2.A give DR × standalone DR / sum of standalone DRs.
			want := dr * standalone[part.Category] / (ulsgDR + wholeLifeDR)
			if !part.HasDR || part.NPR >= want || math.Abs(part.Reserve-want) > 1e-6 {
				t.Errorf("%s category %s: %+v, want DR-led reserve %.2f", step, part.Category, part, want)
			}
		}
	}
}

func TestIndexedLifeCertificationUsesNetPremiumTest(t *testing.T) {
	us, _ := filepath.Abs("../../testdata/us_stat")
	m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(us, "fixture_iul_reserve.yaml"), Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	const line = "us_iul_reserve"
	if sg, err := m.SecondaryGuarantees(line); err != nil || sg {
		t.Fatalf("want an indexed life line without a secondary guarantee, got %t, %v", sg, err)
	}
	const group = "indexed"
	fs := &fstep{
		b:  &basis{name: "s"},
		s:  &plan.Step{Of: []string{"npr"}, Derived: &plan.DerivedStep{Args: map[string]any{"chapter": "vm20"}}},
		id: "det_ok",
	}
	for _, net := range []float64{90, 110} {
		const gross = 100.0
		for _, certified := range []bool{false, true} {
			ch := reporting.ChapterChoices{}
			if certified {
				ch.DetCertified = []string{group}
			}
			c := &compiler{model: m, setup: reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": ch}}}}
			in := rungraph.Inputs{"npr": &Result{Records: []RecordValue{{Line: line, HasDET: true, DETNet: net, DETGross: gross}}}}
			var n rungraph.Node
			emit := func(node rungraph.Node) (string, error) { n = node; return node.ID, nil }
			if _, err := c.detNode(fs, "unit="+group, &unitCtx{name: group}, "s/det_ok", [][]string{{"npr"}}, []string{"npr"}, emit); err != nil {
				t.Fatal(err)
			}
			o, err := n.Run(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			r := o.(*Result)
			want := net <= gross
			if r.Bool == nil || *r.Bool != want || r.Exclusion != exclusionOutcome(want) {
				t.Errorf("net %g, gross %g, certified %t: %+v, want net premium test pass %t", net, gross, certified, r, want)
			}
			if certified && (len(r.Information) != 1 || !strings.Contains(r.Information[0], "indexed life")) {
				t.Errorf("net %g: no indexed life certification note: %q", net, r.Information)
			}
		}
	}
}
