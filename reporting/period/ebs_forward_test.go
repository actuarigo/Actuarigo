package period

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// The fixture's standard block's BEL before EB2b (term and whole life,
// whose cash flows read no interest rate): projecting on the forward path
// must not move it.
const ebsGeneralBEL = -80105.992581707658

// ebsForwardFixture is the EBS fixture with an FDA line in a standard
// standalone block of its own, credited at a tenor of the scenario's rates
// (not the pool's earned rate, which a solve values); held makes base_sa
// project on sa_curve held level, as before EB2b (a plan folder, P10).
func ebsForwardFixture(t *testing.T, held bool) (Model, reporting.Setup, string) {
	t.Helper()
	model, _, dir := ebsFixture(t)
	fda := readText(t, filepath.Join(dir, "fda.yaml"))
	const earned = "renewal: {earned_rate: portfolio, spread: -0.01}"
	if !strings.Contains(fda, earned) {
		t.Fatal("the fixture's FDA crediting has changed")
	}
	write(t, filepath.Join(dir, "fda_sa.yaml"), strings.Replace(fda, earned, "renewal: {tenor: 5y, scalar: 1.0, spread: -0.01}", 1))
	write(t, model.Projection, strings.Replace(readText(t, model.Projection), "  - name: term\n",
		"  - name: fdasa\n    product: fda\n    inforce: inforce/fda.csv\n    inforce_layout: inforce/fda.yaml\n    assumptions: fda_sa.yaml\n  - name: term\n", 1))
	blocks := filepath.Join(dir, "blocks.yaml")
	write(t, blocks, readText(t, blocks)+"  - {name: fdastd, entity: reinsurer_a, fungibility: pooled, lines: [fdasa]}\n")
	if held {
		planFile := ebsPlanFolder(t, dir)
		write(t, planFile, strings.Replace(readText(t, planFile), "scenarios: market.forward.setting.sba_curve,", "scenarios: market.setting.sa_curve,", 1))
	}
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	return model, setup, dir
}

func ebsForwardRun(t *testing.T, held bool) (string, Model, string) {
	t.Helper()
	model, setup, dir := ebsForwardFixture(t, held)
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	return p.Dir, model, dir
}

// The standard approach projects on the risk-free curve rolled forward on
// its own forwards and discounts at sa_curve (EB2b §2, D8, P8): an FDA
// credited off a scenario tenor has another BEL than on sa_curve held
// level, and the BEL is a hand-run of the line on a scenario file the
// generators' forward generator writes from the same curve, discounted at
// sa_curve's spots. The fixture's term and whole life block does not move.
func TestEBSStandardOnForwards(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	fwdDir, model, dir := ebsForwardRun(t, false)
	heldDir, _, _ := ebsForwardRun(t, true)
	forward, level := scalar(t, fwdDir, "ebs/bel/block=fdastd"), scalar(t, heldDir, "ebs/bel/block=fdastd")
	if forward == level {
		t.Fatalf("the forward path and the held-level curve give one BEL %.17g", forward)
	}
	for _, d := range []string{fwdDir, heldDir} {
		if g := scalar(t, d, "ebs/bel/block=general"); g != ebsGeneralBEL {
			t.Fatalf("the term and whole life block moved: %.17g, was %.17g", g, ebsGeneralBEL)
		}
	}

	// The hand-run: the generators' forward generator on rf, no shift.
	gen := t.TempDir()
	cfgFile := write(t, filepath.Join(gen, "fwd.yaml"), "format_version: 1\ngenerator: forward\nmonths: 180\nvaluation_date: 2026-01-31\n"+
		"starting_curve: {values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}}\nforward: {shifts: [0]}\noutput: {interest: out/fwd.yaml}\n")
	cfg, err := generate.Load(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := generate.Run(context.Background(), cfg, generate.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	m, err := runner.LoadModel(runner.Options{Projection: model.Projection, Reserves: "none", Nonforfeiture: "none", Financials: model.Financials, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.ProjectLine(context.Background(), runner.LineRun{Line: "fdasa", Interest: sum.Interest, Scenario: 1})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := scenarios.LoadSnapshot(filepath.Join(dir, "reporting/market.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	curve, err := snapshot.Curve("sa")
	if err != nil {
		t.Fatal(err)
	}
	spots, err := curve.SpotsTo(180)
	if err != nil {
		t.Fatal(err)
	}
	pv := 0.0
	for month, flow := range v.NetCashFlows() {
		pv -= flow / math.Pow(1+spots[month+1], float64(month+1)/12)
	}
	if math.Abs(forward-pv) > 1e-9*math.Max(1, math.Abs(pv)) {
		t.Fatalf("standard BEL on the forward path %.17g, hand-run %.17g", forward, pv)
	}
	t.Logf("fdastd BEL: forward path %.17g, sa_curve held level %.17g", forward, level)
}
