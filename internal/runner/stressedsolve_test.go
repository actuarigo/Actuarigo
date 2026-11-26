package runner

import (
	"context"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// strongFeedback copies the strong feedback fixture (one FDA crediting the
// asset pool's earned rate, 3b's coupled line) into a temporary folder,
// edits[name] replacing a file's text or adding a file, and returns the
// folder.
func strongFeedback(t *testing.T, edits map[string]string) string {
	t.Helper()
	src, _ := filepath.Abs("../../testdata/earned_strong_feedback")
	inforce, _ := filepath.Abs("../../testdata/inforce")
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	tables, _ := filepath.Abs("../../tables")
	for name, rel := range map[string][2]string{"projection.yaml": {"../inforce/", inforce + "/"}, "fda.yaml": {"../../tables/", tables + "/"}} {
		text := strings.ReplaceAll(readFile(t, filepath.Join(dir, name)), rel[0], rel[1])
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range edits {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// stressedModel is the fixture in dir as a graph model on the starter
// strategy (its default block's too), with the stress file of the given
// sensitivity body (its lines after "  - name: s\n"), written in dir.
func stressedModel(t *testing.T, dir, stressBody string) (*Model, string) {
	t.Helper()
	m, stress := stressedModelOn(t, dir, stressBody, "starter_fixed")
	m.sh.structure.Blocks[0].Strategy = "starter_fixed" // the default block names none
	return m, stress
}

// stressedModelOn is stressedModel with the run's strategy given ("" for
// none) and the default block left naming none.
func stressedModelOn(t *testing.T, dir, stressBody, strategy string) (*Model, string) {
	t.Helper()
	m, err := LoadModel(Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"),
		Strategy: strategy, Reserves: "none", Nonforfeiture: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	stress := filepath.Join(dir, "stress.yaml")
	if err := os.WriteFile(stress, []byte("format_version: 2\nsensitivities:\n  - name: s\n"+stressBody), 0o644); err != nil {
		t.Fatal(err)
	}
	return m, stress
}

// lapseUp is a stress raising the FDA's lapses by half (fda_lapse_up.yaml in
// the fixture's folder).
const lapseUp = "    lines:\n      fda: fda_lapse_up.yaml\n"

func lapseEdits() map[string]string {
	return map[string]string{"fda_lapse_up.yaml": "format_version: 2\nextends: fda.yaml\nbasis_name: fda lapse up 50\nlapse:\n  scalar:\n    - {value: 1.5}\n"}
}

// handStressed is the stressed FDA iterated by hand from a sensitivity run
// of the stress file with financials earning the stressed pool: the asset
// pool is the sensitivity run's own (its financials' pool, with the
// stress's portfolio layers and strategy, never the solve's segment
// helpers), the FDA the sensitivity run's line, projected on a path (from
// the pool's starting guess); the pool projected against it (as held, or
// solved for target), the next path read from that projection, until no
// month moves by more than the tolerance. It returns the last pass's line
// and starting assets.
func handStressed(t *testing.T, m *Model, stress string, target assets.SetTarget) (*lineResult, float64) {
	t.Helper()
	v := variant{sensitivity: stress}
	m.mu.Lock()
	lv := m.variantLocked(v)
	m.mu.Unlock()
	if lv.err != nil {
		t.Fatal(lv.err)
	}
	sh := lv.sh
	pl, err := m.line("fda", v)
	if err != nil {
		t.Fatal(err)
	}
	if !readsPool(pl.basis, sh.finCfg) {
		t.Fatal("the stressed fda does not read the pool")
	}
	defer func(saved projection.RunSettings) { pl.engine.RestoreRunSettings(saved) }(pl.engine.RunSettings())
	if err := pl.engine.SetScenario(1); err != nil {
		t.Fatal(err)
	}
	cfg, err := sh.finCfg.Assets.ForScenario(1) // the sensitivity run's pool
	if err != nil {
		t.Fatal(err)
	}
	months := sh.settings.RunConfig().HorizonMonths
	net := earnedGuess(cfg, months)
	gross := net
	o := m.o
	o.Log, o.Progress = io.Discard, nil
	for pass := 1; pass <= maxEarnedPasses; pass++ {
		if err := pl.engine.SetEarnedPath(net, gross); err != nil {
			t.Fatal(err)
		}
		lr, err := pl.projectLogged(context.Background(), o, sh, "", "")
		if err != nil {
			t.Fatal(err)
		}
		liab := financials.LiabilityNetCashFlows(lr.res.Groups[projection.TotalGroup])
		opts := assets.Options{ValuationDate: sh.settings.ValuationDate, Months: len(liab), LiabilityCashFlow: liab}
		var r *assets.Result
		var start float64
		if target == nil {
			opts.Unscaled, opts.MarketValues = true, true
			if r, err = assets.Project(cfg.Scale(1), opts); err != nil {
				t.Fatal(err)
			}
			start = r.OpeningMarketValue + r.OpeningAccruedInterest + r.OpeningCash
		} else {
			res, err := assets.SolveSet([]*assets.Config{cfg}, []assets.Options{opts}, target)
			if err != nil || !res.Settled {
				t.Fatalf("pass %d: %v %s", pass, err, res.Reason)
			}
			r, start = res.Results[0], res.StartMarketValue
		}
		nn, ng := earnedPathOf(r, cfg.BookYield(), months)
		m1, _ := largestMove(net, nn)
		m2, _ := largestMove(gross, ng)
		if math.Max(m1, m2) <= earnedTolerance {
			return lr, start
		}
		net, gross = nn, ng
	}
	t.Fatalf("the hand loop did not settle in %d passes", maxEarnedPasses)
	return nil, 0
}

// checkAgainstHand solves the default block under stress (held, and for
// run-off) and compares the final pass and starting assets with the hand
// loop's to 1e-9 relative; it returns the two outcomes.
func checkAgainstHand(t *testing.T, m *Model, stress string) []SolveOutcome {
	t.Helper()
	block := m.sh.structure.Blocks[0]
	var outs []SolveOutcome
	for _, tc := range []struct {
		name   string
		target assets.SetTarget
	}{{"held", nil}, {"run_off", assets.RunOffSet{}}} {
		want, wantStart := handStressed(t, m, stress, tc.target)
		got, err := m.SolveBlock(context.Background(), BlockSolve{Block: block.Name, Scenarios: []int{1}, Target: tc.target, Sensitivity: stress,
			Results: []map[string]*LineValue{{}}})
		if err != nil {
			t.Fatal(err)
		}
		if !got.Settled || len(got.Lines) != 1 || got.Lines[0]["fda"] == nil {
			t.Fatalf("%s: %+v", tc.name, got)
		}
		close := func(a, b float64) bool {
			return a == b || math.Abs(a-b) <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
		}
		if !close(got.StartMarketValue, wantStart) {
			t.Errorf("%s: starting assets %v, hand loop %v", tc.name, got.StartMarketValue, wantStart)
		}
		g, w := got.Lines[0]["fda"].Total(), want.res.Groups[projection.TotalGroup]
		gn, wn := got.Lines[0]["fda"].NetCashFlows(), (&LineValue{lr: want}).NetCashFlows()
		for mo := 0; mo < w.Len(); mo++ {
			if !close(g.Surrenders[mo], w.Surrenders[mo]) || !close(g.AccountValue[mo], w.AccountValue[mo]) || !close(gn[mo], wn[mo]) {
				t.Fatalf("%s: month %d: surrenders %v / %v, account value %v / %v, net %v / %v", tc.name, mo+1,
					g.Surrenders[mo], w.Surrenders[mo], g.AccountValue[mo], w.AccountValue[mo], gn[mo], wn[mo])
			}
		}
		t.Logf("%s: %s; start %.2f", tc.name, got.ReadBack, got.StartMarketValue)
		outs = append(outs, got)
	}
	return outs
}

// TestSolveBlockUnderStress: the block's solve under a stress (VB01_12a)
// re-projects the stressed coupled line until the earned path settles; its
// final pass (SolveOutcome.Lines) and starting assets equal the hand-driven
// loop's to 1e-9 relative, as held (no solve:) and solved for run-off.
// LineKey names the stressed coupled line; ProjectLine refuses it.
func TestSolveBlockUnderStress(t *testing.T) {
	m, stress := stressedModel(t, strongFeedback(t, lapseEdits()), lapseUp)
	if ok, err := m.ReadsPool(LineRun{Line: "fda", Sensitivity: stress}); err != nil || !ok {
		t.Fatalf("ReadsPool %v %v", ok, err)
	}
	if _, _, err := m.LineKey(LineRun{Line: "fda", Sensitivity: stress, Scenario: 1}); err != nil {
		t.Errorf("LineKey of the stressed coupled line: %v", err)
	}
	if _, err := m.ProjectLine(context.Background(), LineRun{Line: "fda", Sensitivity: stress, Scenario: 1}); err == nil {
		t.Error("ProjectLine projected the stressed coupled line as a line run")
	}
	checkAgainstHand(t, m, stress)
}

// An asset-side stress (the starter portfolio's investment expense raised
// from 10 bps to 2%, a portfolios: override) reaches the stressed block
// solve's segment: the starting assets and the coupled FDA's earned path
// move from the unstressed solve's, and both equal the hand loop's, whose
// pool is the sensitivity run's own.
func TestSolveBlockAssetStress(t *testing.T) {
	dir := strongFeedback(t, map[string]string{"assets/inv_exp_up.yaml": "format_version: 3\nextends: portfolio_assumptions.yaml\ninvestment_expense: 0.02\n"})
	m, stress := stressedModel(t, dir, "    portfolios:\n      starter: assets/inv_exp_up.yaml\n")
	outs := checkAgainstHand(t, m, stress)
	block := m.sh.structure.Blocks[0]
	for i, target := range []assets.SetTarget{nil, assets.RunOffSet{}} {
		base, err := m.SolveBlock(context.Background(), BlockSolve{Block: block.Name, Scenarios: []int{1}, Target: target, Results: []map[string]*LineValue{{}}})
		if err != nil {
			t.Fatal(err)
		}
		s := outs[i]
		if target != nil && s.StartMarketValue == base.StartMarketValue {
			t.Errorf("run_off: the asset stress left the starting assets at %v", base.StartMarketValue)
		}
		b, g := base.Lines[0]["fda"].Total(), s.Lines[0]["fda"].Total()
		if b.AccountValue[23] == g.AccountValue[23] {
			t.Errorf("target %v: the asset stress left the fda's account value in month 24 at %v (the earned path did not move)", target, b.AccountValue[23])
		}
	}
}

// An anchored coupled line (pv_cash_flows anchored to the line's ledger)
// under a lapse stress takes the base held solve's anchoring factors (the
// final pass's, assets as held), never a plain line run's: LineKey works
// (it failed with no earned path before), and the stressed line's factors
// are the base held solve's.
func TestSolveBlockAnchoredUnderStress(t *testing.T) {
	edits := lapseEdits()
	edits["pv_anchored.yaml"] = "method: pv_cash_flows\nanchor: ledger\n"
	edits["ledger_fda.csv"] = "group,policies,face,reserve,cash_value\nSPDA5,1,0,1200000.00,0\nSPDA7,1,0,900000.00,0\n"
	dir := strongFeedback(t, edits)
	proj := readFile(t, filepath.Join(dir, "projection.yaml"))
	proj = strings.Replace(proj, "    reserves: reserves.yaml\n", "    reserves: pv_anchored.yaml\n    ledger: ledger_fda.csv\n", 1)
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	m, stress := stressedModel(t, dir, lapseUp)
	if _, _, err := m.LineKey(LineRun{Line: "fda", Sensitivity: stress, Scenario: 1}); err != nil {
		t.Fatalf("LineKey of the anchored stressed coupled line: %v", err)
	}
	base, err := m.heldBase(context.Background(), LineRun{Line: "fda", Scenario: 1})
	if err != nil {
		t.Fatal(err)
	}
	if base.info == nil || !base.info.anchored || len(base.info.factors) == 0 {
		t.Fatalf("the base held solve's fda is not anchored: %+v", base.info)
	}
	pl, err := m.line("fda", variant{sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(pl.factors, base.info.factors) {
		t.Errorf("stressed factors %v, the base held solve's %v", pl.factors, base.info.factors)
	}
	block := m.sh.structure.Blocks[0]
	out, err := m.SolveBlock(context.Background(), BlockSolve{Block: block.Name, Scenarios: []int{1}, Sensitivity: stress, Results: []map[string]*LineValue{{}}})
	if err != nil || !out.Settled {
		t.Fatalf("%v %+v", err, out)
	}
	if f := out.Lines[0]["fda"].lr.info.factors; !maps.Equal(f, base.info.factors) {
		t.Errorf("the stressed solve's fda applied %v, the base held solve's %v", f, base.info.factors)
	}
}

// A stress naming a strategy (strategy: starter_fixed) on a run with none,
// whose default block names none either: the stressed block solve's
// segment takes the stress's strategy (stressPool.over), so held and
// run-off equal the hand loop on the sensitivity run's own pool to 1e-9,
// and the FDA's account value in month 24 moves from the unstressed
// solve's (which holds every bond to maturity).
func TestSolveBlockStrategyStress(t *testing.T) {
	m, stress := stressedModelOn(t, strongFeedback(t, nil), "    strategy: starter_fixed\n", "")
	if s := m.sh.structure.Blocks[0].Strategy; s != "" {
		t.Fatalf("the default block names strategy %q", s)
	}
	outs := checkAgainstHand(t, m, stress)
	block := m.sh.structure.Blocks[0]
	for i, target := range []assets.SetTarget{nil, assets.RunOffSet{}} {
		base, err := m.SolveBlock(context.Background(), BlockSolve{Block: block.Name, Scenarios: []int{1}, Target: target, Results: []map[string]*LineValue{{}}})
		if err != nil {
			t.Fatal(err)
		}
		b, g := base.Lines[0]["fda"].Total().AccountValue[23], outs[i].Lines[0]["fda"].Total().AccountValue[23]
		if b == g {
			t.Errorf("target %v: the strategy stress left the fda's account value in month 24 at %v", target, b)
		}
		t.Logf("target %v: month 24 account value %.6g unstressed, %.6g under the strategy stress", target, b, g)
	}
}

// SolveBlock under a stress on a fresh model, with no LineKey before it: an
// anchored coupled FDA (pv_cash_flows, anchor: ledger) under the lapse
// stress takes the base held solve's factors in the solve itself
// (SolveBlock's baseFactors), not factors of its own.
func TestSolveBlockAnchoredFresh(t *testing.T) {
	m, stress := stressedModel(t, anchoredFeedback(t), lapseUp)
	block := m.sh.structure.Blocks[0]
	out, err := m.SolveBlock(context.Background(), BlockSolve{Block: block.Name, Scenarios: []int{1}, Sensitivity: stress, Results: []map[string]*LineValue{{}}})
	if err != nil || !out.Settled {
		t.Fatalf("%v %+v", err, out)
	}
	base, err := m.heldBase(context.Background(), LineRun{Line: "fda", Scenario: 1})
	if err != nil {
		t.Fatal(err)
	}
	if base.info == nil || len(base.info.factors) == 0 {
		t.Fatalf("the base held solve's fda is not anchored: %+v", base.info)
	}
	got := out.Lines[0]["fda"].lr.info.factors
	if !maps.Equal(got, base.info.factors) {
		t.Errorf("the stressed solve's fda applied %v, the base held solve's %v", got, base.info.factors)
	}
	t.Logf("factors %v", got)
}

// anchoredFeedback is the strong feedback fixture with the lapse stress's
// override, the FDA's reserves pv_cash_flows anchored to a ledger.
func anchoredFeedback(t *testing.T) string {
	t.Helper()
	edits := lapseEdits()
	edits["pv_anchored.yaml"] = "method: pv_cash_flows\nanchor: ledger\n"
	edits["ledger_fda.csv"] = "group,policies,face,reserve,cash_value\nSPDA5,1,0,1200000.00,0\nSPDA7,1,0,900000.00,0\n"
	dir := strongFeedback(t, edits)
	proj := readFile(t, filepath.Join(dir, "projection.yaml"))
	proj = strings.Replace(proj, "    reserves: reserves.yaml\n", "    reserves: pv_anchored.yaml\n    ledger: ledger_fda.csv\n", 1)
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A block naming no strategy on a run with one (-strategy starter_fixed):
// the block solve's segment takes the run's strategy, as the run's own
// segments do (loadSegments), not none (OT2d; VB01_12a QA).
func TestSegmentHoldingsRunStrategy(t *testing.T) {
	for _, strategy := range []string{"", "starter_fixed"} {
		m, _ := stressedModelOn(t, strongFeedback(t, nil), "", strategy)
		block := m.sh.structure.Blocks[0]
		if block.Strategy != "" {
			t.Fatalf("the default block names strategy %q", block.Strategy)
		}
		cfg, _, err := segmentHoldings(m.sh, &block)
		if err != nil {
			t.Fatal(err)
		}
		want := assets.StrategyNone
		if strategy != "" {
			want = m.sh.pool.Strategy.Name
			if spec, _, err := selectPool(Options{Strategy: strategy}, m.sh.settings); err != nil || spec.Strategy == nil {
				t.Fatalf("%v %+v", err, spec)
			}
		}
		if got := cfg.Strategy.Kind; (strategy == "") != (got == assets.StrategyNone) {
			t.Errorf("run strategy %q: the segment's strategy kind is %q (want the run's, %s)", strategy, got, want)
		}
	}
}
