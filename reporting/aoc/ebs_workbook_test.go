package aoc

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// workbookModel is EB3 §3's model (testdata/reporting/ebs_workbook): the
// BMA's Simplified Example's bond as one valuation's only holding, in an SBA
// block whose liability is a single payment at year 10, on a flat 4%
// risk-free curve. The SPIA and asset formats and the financials are the
// EBS fixture's; the test writes the projection file (see the fixture's
// README).
func workbookModel(t *testing.T) period.Model {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "testdata/reporting/ebs_workbook")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/ebs_workbook"))); err != nil {
		t.Fatal(err)
	}
	ebs := filepath.Join(repo, "testdata/reporting/ebs")
	for _, f := range []string{"spia.yaml", "inforce/spia.yaml", "assets/layout.yaml", "assets/assumptions.yaml", "assets/class_assumptions.yaml", "financials.yaml"} {
		copyFile(t, filepath.Join(ebs, f), filepath.Join(dir, f))
	}
	copyFile(t, filepath.Join(repo, "tables/USA_Mortality/2015_preneed_basic_alb.csv"), filepath.Join(root, "tables/USA_Mortality/2015_preneed_basic_alb.csv"))
	proj := write(t, filepath.Join(dir, "projection.yaml"), `# Synthetic (EB3 §3): the BMA's Simplified Example through a valuation.
valuation_date: 2026-01-31
horizon_years: 11
time_step: monthly
cash_flow_timing: 0.5
valuations: [{name: workbook_ebs, file: reporting/valuation.yaml}]
structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}
lines_of_business:
  - {name: payment, product: spia, inforce: inforce/payment.csv, inforce_layout: inforce/spia.yaml, assumptions: spia.yaml}
asset_portfolios:
  - name: bond
    assumptions: assets/assumptions.yaml
    classes:
      - {name: bond, file: assets/holdings.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}
asset_strategies:
  - {name: hold, file: assets/strategy.yaml}
`)
	return period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml")}
}

// EB3 §3: the workbook's example through a valuation. The binding
// scenario's asset projection for the block holds the bond's outstanding
// nominal at each year end and its coupons as EB1b §5's first table gives
// them (workbook rows 46 to 49), per 1,000 of the nominal the solve opens
// with, to 0.00001: the shipped tables, their conversion to a rate a
// year, the projection-year index and the write-down survive the path from
// a valuation's settings to a solved block.
func TestEBSWorkbookThroughAValuation(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	m := workbookModel(t)
	f := twoFolder(t, m, "workbook_ebs")
	p, res := twoClose(t, f, m, "2026-01-31", "")
	// The block's only line is a SPIA, which takes no lapse rate: the
	// program's lapse stresses change nothing, so they run as the base and
	// the lapse cost is zero; nothing is held open and the close signs.
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	for _, n := range []string{"ebs/loss_up/block=example", "ebs/loss_down/block=example", "ebs/lapc/block=example"} {
		if r := ebsResult(t, res.Report, n); len(r.Scalars) != 1 || r.Scalars[0].Value != 0 {
			t.Errorf("%s: %+v, want 0", n, r.Scalars)
		}
	}
	if info := strings.Join(closeInformation(t, p), "\n"); !strings.Contains(info, "the BMA's Sr. Unsecured tables, method 1.B; phase-in 100% for example") {
		t.Errorf("information:\n%s", info)
	}
	solved := ebsResult(t, res.Report, "ebs/bel_sba/block=example")
	if solved.Solve == nil || !solved.Solve.Settled || len(solved.Solve.Results) != 9 {
		t.Fatalf("solve %+v", solved.Solve)
	}
	binding := solved.Solve.Binding.Scenario
	r := solved.Solve.Results[binding]
	// The solve scales the holding (par 100,000,000: the example's 1,000
	// scaled with its payment so a 1,000 solve tolerance is small beside the
	// block, PF3): per unit of the nominal it opens with.
	opening := 100_000_000 * solved.Solve.Scale
	if opening <= 0 {
		t.Fatalf("the solve opens with %v of nominal", opening)
	}
	per := 1000 / opening
	nominal := []float64{997.200000, 993.809610, 989.834641, 985.281938, 980.651508, 975.650776, 971.650608, 966.113291, 961.089852, 956.861056}
	cash := []float64{49.860000, 49.690480, 49.491732, 49.264097, 49.032575, 48.782539, 48.582530, 48.305665, 48.054493, 1004.704109}
	for y := 1; y <= 10; y++ {
		coupons, principal := 0.0, 0.0
		for month := 12 * (y - 1); month < 12*y; month++ {
			coupons += r.Coupons[month]
			principal += r.Principal[month]
		}
		if y < 10 {
			if got := r.Par[12*y-1] * per; math.Abs(got-nominal[y-1]) > 1e-5 {
				t.Errorf("year %d: outstanding nominal %.6f per 1,000, want %.6f", y, got, nominal[y-1])
			}
			if got := coupons * per; math.Abs(got-cash[y-1]) > 1e-5 || principal != 0 {
				t.Errorf("year %d: coupon %.6f per 1,000 (principal %v), want %.6f", y, got, principal, cash[y-1])
			}
		} else if got := (coupons + principal) * per; math.Abs(got-cash[9]) > 1e-5 || math.Abs(principal*per-nominal[9]) > 1e-5 {
			t.Errorf("year 10: coupon and redemption %.6f per 1,000 (redemption %.6f), want %.6f (%.6f)", got, principal*per, cash[9], nominal[9])
		}
		t.Logf("year %2d: nominal %.6f, cash flow %.6f per 1,000", y, r.Par[12*y-1]*per, (coupons+principal)*per)
	}
	t.Logf("binding scenario %d, opening nominal %.6f, BEL %.6f", solved.Solve.Scenarios[binding], opening, solved.Scalars[0].Value)
	if err := p.Sign("EB3 tester"); err != nil {
		t.Fatalf("sign-off: %v", err)
	}
}
