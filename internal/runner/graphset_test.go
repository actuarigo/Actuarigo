package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// A coupled line (crediting the asset pool's earned rate) in a block solve
// on another interest file (LineRun.Interest, BlockSolve.Interest: a
// reporting plan's named scenario set, VB01_11c) gives, to the bit, the
// solve of a model whose projection names that file: the earned rate
// fixture's FDA, one block on its starter segment, on two of its scenarios
// written as their own file.
func TestSolveBlockCoupledOnInterestFile(t *testing.T) {
	esf, err := filepath.Abs("../../testdata/earned_strong_feedback")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	// The alternative file: scenarios 3 and 7, numbered 1 and 2.
	raw, err := os.ReadFile(filepath.Join(esf, "assets", "interest_scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	alt := []string{lines[0]}
	for i, keep := range []string{"3", "7"} {
		for _, l := range lines[1:] {
			if sc, rest, _ := strings.Cut(l, ","); sc == keep {
				alt = append(alt, string(rune('1'+i))+","+rest)
			}
		}
	}
	graphFile(t, tmp, "alt.csv", strings.Join(alt, "\n")+"\n")
	layout, err := os.ReadFile(filepath.Join(esf, "assets", "interest_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	altLayout := graphFile(t, tmp, "alt.yaml", strings.Replace(string(layout), "path: interest_scenarios.csv", "path: alt.csv", 1))

	graphFile(t, tmp, "blocks.yaml", "format_version: 1\nblocks:\n  - {name: main, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [fda]}\n")
	graphFile(t, tmp, "segments.yaml", "format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n")
	projection := func(name, interest, run string) string {
		return graphFile(t, tmp, name, "format_version: 2\nvaluation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
			"scenarios: {interest: "+interest+", run: "+run+"}\n"+
			"lines_of_business:\n  - {name: fda, product: fda, inforce: "+filepath.Join(esf, "fda_inforce.csv")+", inforce_layout: "+filepath.Join(esf, "..", "inforce", "actuarigo_fda.yaml")+
			", assumptions: "+filepath.Join(esf, "fda.yaml")+", reserves: "+filepath.Join(esf, "reserves.yaml")+"}\n"+
			"asset_portfolios:\n  - name: starter\n    classes:\n      - {name: starter, file: "+filepath.Join(esf, "assets", "holdings.csv")+", layout: "+filepath.Join(esf, "formats", "assets", "starter_bonds.yaml")+
			", assumptions: "+filepath.Join(esf, "assets", "bonds_assumptions.yaml")+"}\n"+
			"    assumptions: "+filepath.Join(esf, "assets", "portfolio_assumptions.yaml")+"\n"+
			"asset_strategies:\n  - {name: starter_fixed, file: "+filepath.Join(esf, "strategies", "starter_fixed.yaml")+"}\n"+
			"structure: {blocks: blocks.yaml, segments: segments.yaml}\n")
	}
	solve := func(p, interest string) SolveOutcome {
		t.Helper()
		m, err := LoadModel(Options{Projection: p, Financials: filepath.Join(esf, "financials.yaml"), Strategy: "starter_fixed",
			Reserves: "none", Nonforfeiture: "none", Workers: 1, Store: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		pl, err := m.line("fda", variant{interest: interest})
		if err != nil {
			t.Fatal(err)
		}
		if !readsPool(pl.basis, m.sh.finCfg) {
			t.Fatal("the fixture's fda does not read the pool's earned rate")
		}
		bs := BlockSolve{Block: "main", Scenarios: []int{1, 2}, Target: assets.RunOffSet{}, Interest: interest}
		// The coupled line is projected by the solve itself (it reads the
		// pool's earned rate): no line value is given for it.
		for range bs.Scenarios {
			bs.Results = append(bs.Results, map[string]*LineValue{})
		}
		out, err := m.SolveBlock(context.Background(), bs)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := solve(projection("base.yaml", filepath.Join(esf, "assets", "interest_scenarios.yaml"), "1"), altLayout)
	want := solve(projection("named.yaml", altLayout, "1-2"), "")
	if got.StartMarketValue != want.StartMarketValue || got.Scale != want.Scale || !slices.Equal(got.PerScenario, want.PerScenario) ||
		got.Binding.Scenario != want.Binding.Scenario || got.ReadBack != want.ReadBack {
		t.Errorf("on the interest file: %v s=%v %v %q\nnaming it: %v s=%v %v %q",
			got.StartMarketValue, got.Scale, got.PerScenario, got.ReadBack, want.StartMarketValue, want.Scale, want.PerScenario, want.ReadBack)
	}
	if !got.Settled || got.StartMarketValue == 0 || math.IsNaN(got.StartMarketValue) {
		t.Errorf("settled %v, start market value %v (%s)", got.Settled, got.StartMarketValue, got.Reason)
	}
	// The file moves the answer: the solve on the projection's own file differs.
	own := solve(projection("own.yaml", filepath.Join(esf, "assets", "interest_scenarios.yaml"), "1-2"), "")
	if own.StartMarketValue == got.StartMarketValue {
		t.Errorf("the interest file does not move the solve: %v", own.StartMarketValue)
	}
	t.Logf("%s", got.ReadBack)
}
