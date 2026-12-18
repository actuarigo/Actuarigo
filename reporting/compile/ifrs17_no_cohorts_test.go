package compile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// ifrs17TwoLines is a model in a temporary tree (testdata linked) of a
// universal life in IFRS 17's scope and a fixed indexed annuity left out
// of it, one block, whose projection names three interest and three index
// paths, the valuation naming the same three index paths; the close's
// discount curve is one path. Its valuation file.
func ifrs17TwoLines(t *testing.T) (proj, valuation, market string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	td := filepath.Join(root, "testdata")
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(td, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(td, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	m := filepath.Join(td, "ifrs17_two")
	put := func(name, body string) string {
		path := filepath.Join(m, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	proj = put("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
		"scenarios: {interest: ../interest_scenarios_3.yaml, index: ../index_scenarios.yaml, run: 1}\n"+
		"valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n"+
		"lines_of_business:\n"+
		"  - {name: ec_ul, product: ul, inforce: ../modelpoints_ec_ul.csv, inforce_layout: ../inforce/actuarigo_ul.yaml, assumptions: ../ec_expenses_ul.yaml}\n"+
		"  - {name: ec_fia, product: fia, inforce: ../modelpoints_ec_fia.csv, inforce_layout: ../inforce/actuarigo_fia.yaml, assumptions: ../ec_expenses_fia.yaml}\n")
	put("entities.yaml", "format_version: 1\nentities:\n  - {name: co, year_end: 12-31}\n")
	put("blocks.yaml", "format_version: 1\nblocks:\n  - {name: blk, entity: co, fungibility: pooled, lines: [ec_ul, ec_fia]}\n")
	valuation = put("valuations/ifrs17.yaml", "format_version: 1\nbasis: ifrs17\nhorizon_years: 50\ncloses: closes\nsettings:\n  current_curve: ifrs_rf\n"+
		"at_close:\n  2026-01-31: {market: ../../reporting/ifrs17/market/2026-01-31.yaml, index_scenarios: ../../index_scenarios.yaml}\nifrs17:\n  lines:\n    ec_ul: {}\n    ec_fia: {in_scope: false}\n")
	return proj, valuation, filepath.Join(td, "reporting", "ifrs17", "market", "2026-01-31.yaml")
}

// ifrs17TwoLinesCompile compiles the built-in IFRS 17 basis on the model.
func ifrs17TwoLinesCompile(t *testing.T) (*rungraph.Graph, Requirements, error) {
	t.Helper()
	proj, valuation, market := ifrs17TwoLines(t)
	setup, err := reporting.LoadSetup(valuation, reporting.IFRS17Regime)
	if err != nil {
		t.Fatal(err)
	}
	plans, err := LoadPlans(setup, StoreBuiltins(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if setup, _, err = ForClose(setup, plans, "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	m, err := runner.LoadModel(runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir(),
		Valuation: true, CommissionYear1: true, ValuationIndex: ValuationIndex(setup, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	return Compile(setup, plans, m, Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir(), Balances: openings{}})
}

// TestIFRS17PathsOutOfScopeNotRead: a fixed indexed annuity left out of
// IFRS 17 beside a universal life in it: no product the close values
// credits from an index, so the valuation's index set of three paths, the
// close's discount curve one, is not read and stops nothing (owner,
// 2026-12-14).
func TestIFRS17PathsOutOfScopeNotRead(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	if _, _, err := ifrs17TwoLinesCompile(t); err != nil {
		t.Fatalf("the compile: %v, want no stop", err)
	}
}

// TestGroupingFailureWords: the reason a grouping that cannot be set up
// gives, by case.
func TestGroupingFailureWords(t *testing.T) {
	c := &compiler{}
	ifrs := &fstep{b: &basis{plan: &plan.Plan{Regime: reporting.IFRS17Regime}}}
	other := &fstep{b: &basis{plan: &plan.Plan{Regime: "us_stat"}}}
	engine := errors.New("interest scenarios x.yaml: 1 scenarios, and the projection's index file y.yaml has 3")
	for _, tc := range []struct {
		fs   *fstep
		err  error
		want string
	}{
		{ifrs, engine, IFRS17NoCohortsText},
		{ifrs, reserveRefused{"term's reserve method refuses it"}, "term's reserve method refuses it"},
		{other, engine, engine.Error()},
		{&fstep{b: ifrs.b, missing: "unit rules groups.yaml: bad"}, engine, "unit rules groups.yaml: bad"},
	} {
		if got := c.groupingFailure(tc.fs, tc.err); got != tc.want {
			t.Errorf("%v (%s): %q, want %q", tc.err, tc.fs.b.plan.Regime, got, tc.want)
		}
	}
}
