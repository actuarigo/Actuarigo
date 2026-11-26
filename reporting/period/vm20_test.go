package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// vm20Fixture is testdata/reporting/vm20 in a temporary model folder (the
// rest of testdata and the tables linked beside it), with the valuation
// file body as given.
func vm20Fixture(t *testing.T, valuation string) (Model, string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, d := range []string{"ebs", "market"} {
		if err := os.Symlink(filepath.Join(repo, "testdata/reporting", d), filepath.Join(root, "testdata/reporting", d)); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/vm20")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/vm20"))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "valuation.yaml"), valuation)
	return Model{Projection: filepath.Join(dir, "projection.yaml"), Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Files: map[string][]string{"market": {filepath.Join(root, "testdata/reporting/market/goes_sets.yaml")}}}, dir
}

// US4 §6.9, and the US stat fixture's VM-20 records valued and signed: a
// close of the VM-20 fixture as built (15 years, every election blank:
// every group's exclusion tests and the reserves they call for solved for
// real) runs with nothing open, writes vm20_reserves.csv and
// the VM-20 balances, every output carries the unvetted notice, and it
// signs; the entity's US stat reserve is its VM-20 reserve (no legacy
// records), the policies' sum.
func TestVM20CloseSigns(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	model, _ := vm20Fixture(t, `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
`)
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(ctx)
	if err != nil || len(run.Failed) > 0 || len(run.Open) > 0 {
		t.Fatalf("open %v failed %v %v\n%s", run.Open, run.Failed, err, readText(t, filepath.Join(p.Dir, "requirements.yaml")))
	}
	const notice = yamlx.UnvettedNote
	req := readText(t, filepath.Join(p.Dir, "requirements.yaml"))
	if !strings.Contains(req, notice) || strings.Contains(req, "no prudent-estimate margins") {
		t.Errorf("the close's information:\n%s", req)
	}
	// The overlay and the files it names are the close's own inputs, and
	// the term DR is projected under it (its lapse margin): the DR moves
	// from the run on the line's own assumptions.
	inputs := readText(t, filepath.Join(p.Dir, "inputs.csv"))
	for _, f := range []string{"pe.yaml", "pe_term.yaml", "whole_life_lapse_down_20.yaml", "vm20_rules.yaml", "table_a.csv", "alternative.yaml"} {
		if !strings.Contains(inputs, f) {
			t.Errorf("inputs.csv has no %s", f)
		}
	}
	if names, _ := filepath.Glob(filepath.Join(p.Dir, ResultsFolder, "*vm20_term*overlay*")); len(names) == 0 {
		t.Error("no projection of the term line under the prudent-estimate overlay")
	}
	if s := strings.Join(nodeOut(t, p.Dir, "us_stat/vm20.dr/unit=tb/term").Notes, "\n"); strings.Contains(s, "not computed") {
		t.Errorf("term DR: %s", s)
	}
	for _, node := range []string{"us_stat/vm20.minimum", "us_stat/vm20.allocation", "us_stat/vm20.dr/unit=tb/term", "us_stat/vm20.npr/unit=wb/all_other", "us_stat/vm20.reserve/block=tb", "us_stat/reserve_entity/entity=co"} {
		if !strings.Contains(strings.Join(nodeOut(t, p.Dir, node).Notes, "\n"), notice) {
			t.Errorf("%s: no unvetted notice", node)
		}
	}
	csv := readText(t, filepath.Join(p.Dir, "vm20_reserves.csv"))
	if !strings.Contains(csv, notice) || !strings.Contains(csv, "line,policy,block,group,category,minimum_npr,allocated_excess,reserve") || strings.Count(csv, "\n") < 13 {
		t.Errorf("vm20_reserves.csv:\n%s", csv)
	}
	entity := scalar(t, p.Dir, "us_stat/reserve_entity/entity=co")
	blocks := 0.0
	for _, b := range []string{"tb", "ub", "wb"} {
		blocks += scalar(t, p.Dir, "us_stat/vm20.reserve/block="+b)
	}
	if entity <= 0 || entity != blocks {
		t.Errorf("entity reserve %v, the blocks' VM-20 reserves %v", entity, blocks)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("the close does not sign: %v", err)
	}
	bal := readText(t, filepath.Join(p.Dir, "balances.csv"))
	if !strings.Contains(bal, "# us_stat: "+notice) {
		t.Errorf("balances.csv carries no unvetted notice:\n%s", bal)
	}
	for _, name := range []string{"vm20_reserve_pre", "vm20_credit", "vm20_term", "vm20_ulsg_pre", "vm20_all_other"} {
		if !strings.Contains(bal, ","+name+",") {
			t.Errorf("balances.csv has no %s:\n%s", name, bal)
		}
	}
}

// OT2b (US4 question 10), UC1a, UC2a: an interest-sensitive whole life line
// beside the fixture's whole life, in the same block, its 2020-on records
// sent to VM-20 by the rule table. Since UC2a the chapter's net premium
// reserve values the product. The specified amount plus fund record is
// also valued (UF1d);
// the close finishes with nothing failed or waited for on its account, the
// other blocks' VM-20 reserves are the fixture's to the last digit, and the
// block's and the entity's now hold the line's.
func TestVM20NPRISWL(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const valuation = `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
`
	closeOf := func(model Model) (*Period, *RunResult) {
		t.Helper()
		settings, err := projection.LoadSettings(model.Projection)
		if err != nil {
			t.Fatal(err)
		}
		setup, err := LoadValuation(settings, "")
		if err != nil {
			t.Fatal(err)
		}
		p, err := open(t, setup, model).New(model, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		run, err := p.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return p, run
	}
	baseModel, _ := vm20Fixture(t, valuation)
	base, _ := closeOf(baseModel)
	model, dir := vm20Fixture(t, valuation)
	// The ISWL fixture's assumptions without their own scenario file (the
	// projection's is read), their tables beside the testdata folder.
	var basis []string
	for _, l := range strings.Split(readText(t, "../../testdata/liability_assumptions_iswl.yaml"), "\n") {
		if !strings.Contains(l, "interest_scenarios:") {
			basis = append(basis, strings.ReplaceAll(l, "table: ", "table: ../../"))
		}
	}
	write(t, filepath.Join(dir, "iswl.yaml"), strings.Join(basis, "\n"))
	write(t, model.Projection, strings.Replace(readText(t, model.Projection), "asset_portfolios:", `  - name: vm20_iswl
    product: iswl
    inforce: ../../modelpoints_iswl.csv
    inforce_layout: ../../inforce/actuarigo_iswl.yaml
    assumptions: iswl.yaml
asset_portfolios:`, 1))
	blocks := filepath.Join(dir, "blocks.yaml")
	write(t, blocks, strings.Replace(readText(t, blocks), "lines: [vm20_wl]", "lines: [vm20_wl, vm20_iswl]", 1))
	p, run := closeOf(model)
	for _, f := range run.Failed {
		t.Errorf("a failed node: %s", f)
	}
	for _, s := range run.Open {
		if strings.Contains(s, "vm20_iswl") || strings.Contains(s, "iswl") {
			t.Errorf("a requirement waits on the ISWL line: %s", s)
		}
	}
	found := false
	for _, row := range vm20Rows(t, p) {
		if row["policy"] == "ISWL_RESET_M50" {
			found = number(t, row["npr_pre_reinsurance"]) > 0
		}
	}
	if !found {
		t.Error("the ISWL specified amount plus fund record has no NPR")
	}
	for _, node := range []string{"us_stat/vm20.reserve/block=ub", "us_stat/vm20.reserve/block=tb"} {
		if got, want := scalar(t, p.Dir, node), scalar(t, base.Dir, node); got != want {
			t.Errorf("%s %v, the fixture's without the line %v", node, got, want)
		}
	}
	for _, node := range []string{"us_stat/vm20.reserve/block=wb", "us_stat/reserve_entity/entity=co"} {
		if got, without := scalar(t, p.Dir, node), scalar(t, base.Dir, node); !(got > without) {
			t.Errorf("%s %v, not above the fixture's without the line %v", node, got, without)
		}
	}
}
