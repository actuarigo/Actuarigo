package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// deficitModel is the thin slice's two lines, each a standalone block on
// its own asset segment (the starter pool's holdings for term, one small
// bond for whole life), with a regime package whose plan solves each
// block's run-off and composes them by sum_no_offset.
func deficitModel(t *testing.T) (Model, reporting.Setup) {
	t.Helper()
	model, _, m := thinSlice(t)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ep := filepath.Join(repo, "testdata", "earned_portfolio")
	for _, d := range []string{"assets", "formats", "strategies"} {
		if err := os.CopyFS(filepath.Join(m, d), os.DirFS(filepath.Join(ep, d))); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(m, "assets", "small.csv"), "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n"+
		"S1,fixed,1000,1000,1000,0.0400,2,2030-01-31,,,AA,\n")
	proj, err := os.ReadFile(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(proj), "valuations: [{name: ebs, file: reporting/setup.yaml}]", "valuations: [{name: ebs, file: reporting/setup_deficit.yaml}]", 1) + `
scenarios:
  interest: assets/interest_scenarios.yaml
  run: 1

asset_portfolios:
  - name: big
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - {name: big, file: assets/holdings.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}
  - name: small
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - {name: small, file: assets/small.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}

asset_strategies:
  - name: starter_fixed
    file: strategies/starter_fixed.yaml

structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}
`
	write(t, model.Projection, body)
	write(t, filepath.Join(m, "entities.yaml"), "format_version: 1\nentities:\n  - {name: re}\n")
	write(t, filepath.Join(m, "blocks.yaml"), "format_version: 1\nblocks:\n"+
		"  - {name: term_blk, entity: re, fungibility: standalone, segment: s_big, strategy: starter_fixed, lines: [term]}\n"+
		"  - {name: wl_blk, entity: re, fungibility: standalone, segment: s_small, strategy: starter_fixed, lines: [wl]}\n")
	write(t, filepath.Join(m, "segments.yaml"), "format_version: 1\nsegments:\n"+
		"  - {name: s_big, entity: re, portfolios: [big]}\n  - {name: s_small, entity: re, portfolios: [small]}\n")
	root := filepath.Dir(filepath.Dir(filepath.Dir(m)))
	write(t, filepath.Join(root, "regimes", "deficit", "plan.yaml"), `format_version: 1
regime: deficit
steps:
  - {id: bel, kind: run, per: block, solve: {target: run_off}}
  - {id: req, kind: compose, level: entity, fn: sum_no_offset, of: [bel]}
`)
	write(t, filepath.Join(m, "reporting", "setup_deficit.yaml"), "format_version: 1\nbasis: ../../../../regimes/deficit\nhorizon_years: 15\ncloses: periods\n")
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	// A dry load of a model with no financials records no asset file, so
	// the period is given them as a source (flagged in VB01_11d's report).
	var files []string
	for _, d := range []string{"assets", "formats", "strategies"} {
		err := filepath.WalkDir(filepath.Join(m, d), func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				files = append(files, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	model.Files = map[string][]string{"holdings": files}
	return model, setup
}

// A period whose sum_no_offset has a block short of its own account: the
// block solves (solveRun) give each block's held amount, the deficit node
// writes the short block's <compose>.deficit, requirements.yaml lists it
// under information: and sign-off does not wait for it.
func TestDeficitsInAPeriod(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup := deficitModel(t)
	f := open(t, setup, model)
	ctx := context.Background()
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	for _, n := range []string{"deficit/bel/block=term_blk", "deficit/bel/block=wl_blk"} {
		t.Logf("%s = %v", n, scalar(t, p.Dir, n))
	}
	d := nodeOut(t, p.Dir, "deficit/req/deficit")
	var short []string
	for _, s := range d.Scalars {
		if s.Name != "req.deficit" || s.Value <= 0 {
			t.Errorf("deficit scalar %+v", s)
		}
		short = append(short, s.Owner)
	}
	if len(short) != 1 || short[0] != "wl_blk" {
		t.Errorf("short blocks %v, want [wl_blk]", short)
	}
	var rf requirementsFile
	if _, err := yamlx.Load(filepath.Join(p.Dir, RequirementsFile), &rf); err != nil {
		t.Fatal(err)
	}
	if info := withoutHorizon(withoutNotice(rf.Information)); len(rf.Open) != 0 || len(info) != 1 || !strings.HasPrefix(info[0], "deficit · req: block wl_blk needs ") || !strings.HasSuffix(info[0], " more than its account holds") {
		t.Errorf("requirements.yaml %+v", rf)
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatalf("sign waits on information: %v", err)
	}
}
