package compile

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// runOffDriver is a 2.5-year (30-month) driver path, falling linearly from
// 100 at valuation to 0 at month 30: 60 at month 12, 20 at month 24.
func runOffDriver() []float64 {
	monthly := make([]float64, 31)
	for m := range monthly {
		monthly[m] = float64(100*(30-m)) / 30
	}
	monthly[30] = 0
	return monthly
}

// The risk margin on the Rules' annual grid (Schedule XXVI para 36(4)), by
// hand: ECR0 50, CoC 6%, flat 4% curve. ModECR at year ends t = 0, 1, 2 is
// 50, 30 and 10 (the stub final half year counted as a full year), each
// discounted for t+1 years: RM = 0.06 · (50/1.04 + 30/1.04² + 10/1.04³).
func TestAnnualGridCostOfCapitalByHand(t *testing.T) {
	driver := &Result{}
	setMonthlyPath(driver, runOffDriver())
	floor := 0.0
	out, err := annualGridCostOfCapital(driver, 0.06, 50, []float64{0.04}, &floor, true)
	if err != nil {
		t.Fatal(err)
	}
	// 50/1.04 = 48.076923076923077, 30/1.0816 = 27.736686390532544,
	// 10/1.124864 = 8.889963586709149, sum 84.70357305416476, × 0.06 (exact
	// rational arithmetic, rounded):
	const want = 5.0822143832498865
	if len(out.Scalars) != 1 || math.Abs(out.Scalars[0].Value-want) > 1e-12 {
		t.Fatalf("RM %+v, want %.17g", out.Scalars, want)
	}
	if !slices.Equal(out.Path, []float64{50, 30, 10}) || out.PathMonths != nil || out.MonthlyPath != nil {
		t.Fatalf("ModECR %v (months %v), want the annual path 50, 30, 10", out.Path, out.PathMonths)
	}
	meta := out.CostOfCapitalReadback
	if meta == nil || !slices.Equal(meta.PaymentMonths, []int{12, 24, 36}) || meta.RunoffYears != 3 {
		t.Fatalf("readback %+v", meta)
	}
	for i, d := range meta.DiscountFactors {
		if math.Abs(d-math.Pow(1.04, -float64(i+1))) > 1e-15 {
			t.Fatalf("discount %d: %g, want 1.04^-%d", i, d, i+1)
		}
	}
	// The actual-maturity option, kept for other plans, differs: it charges
	// the final stub at month 30 (exponent 2.5).
	actual, err := timedCostOfCapital(driver, 0.06, 50, []float64{0.04}, &floor, true)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(actual.Scalars[0].Value-want) < 1e-6 {
		t.Fatal("annual grid and actual maturities agree on a stub year")
	}
}

type monthlyDriverBalances struct{ monthly []float64 }

func (d monthlyDriverBalances) Read(read BalancesRead) (store.Hash, RunFunc, string) {
	return hashText("monthly driver "+read.Member, fmtPath(d.monthly)), func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		level, owner := MemberOwner(read.Member)
		r := &Result{Scalars: []runner.Scalar{{Name: "bel", Level: level, Owner: owner, Value: d.monthly[0]}}}
		setMonthlyPath(r, d.monthly)
		return r, nil
	}, ""
}
func (d monthlyDriverBalances) Write(read BalancesWrite) RunFunc { return driverBalances{}.Write(read) }

// A cost_of_capital step with no path_timing over a driver with monthly
// coverage charges on the annual grid.
func TestCostOfCapitalNodeAnnualGrid(t *testing.T) {
	m, reg := fixture(t), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: capital
steps:
  - {id: driver, kind: balances, per: entity, read: [bel]}
  - {id: rm, kind: derived, per: entity, fn: cost_of_capital, of: [driver], args: {rate: 0.06, capital: 50, curve: flat, floor: 0, positive_driver: true}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: monthlyDriverBalances{monthly: runOffDriver()}, Curves: map[string][]float64{"flat": {0.04}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := rep.Output("capital/rm/entity=re_bm")
	got := out.(*Result)
	want := 0.06 * (50/1.04 + 30/(1.04*1.04) + 10/(1.04*1.04*1.04))
	if got.NotComputed != "" || len(got.Scalars) != 1 || math.Abs(got.Scalars[0].Value-want) > 1e-12 {
		t.Fatalf("RM %+v, want %.17g", got, want)
	}
}
