//go:build audit

package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditIFRS17TerminalDividendOnSurrender(t *testing.T) {
	// One traditional participating whole life surrender pays 2,000 of
	// contractual cash value and a 500 terminal dividend. There is no death,
	// maturity or partial withdrawal. The dividend is contingent on exit
	// and isn't part of the stipulated cash surrender value. At a zero
	// rate, the expected investment component is 2,000, claims are 500,
	// and total outgo is 2,500. The dividend changes the split, not the PV.
	a := projection.NewAggregate(1)
	a.Surrenders[0] = 2500
	a.Par = &projection.ParAggregate{
		DividendsCash:     []float64{0},
		TerminalDividends: []float64{500},
	}
	v, err := IFRS17FCF(a, func(int, float64) float64 { return 1 }, IFRS17Basis{
		InvestmentComponent: "cash_value",
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.InvestmentComponent != 2000 || v.Claims != 500 || v.Outflows() != 2500 {
		t.Fatalf("investment component %.2f, claims %.2f, outgo %.2f; want 2000, 500, 2500",
			v.InvestmentComponent, v.Claims, v.Outflows())
	}
}

func TestAuditIFRS17UnexpectedCashValueActual(t *testing.T) {
	// One existing whole life cohort expected no investment component,
	// but a surrender paid 2,000. Actual gross claims of 3,000 include
	// exactly that 2,000. A single cohort gets the entire line actual:
	// insurance claims = 3,000 - 2,000 = 1,000 (IFRS 17 84-85).
	const group, line = "whole-life/2026", "whole_life"
	in := csmInputs{
		unit: group, lines: []string{line}, unitLines: map[string][]string{line: {group}},
		fcf: "locked", ladder: true, months: 1,
		reads: map[string]*Result{
			"locked@opening":           {Scalars: []runner.Scalar{{Name: "locked"}}},
			"locked.premiums@opening":  {MonthlyPath: []float64{0, 0}},
			"locked.claims@opening":    {MonthlyPath: []float64{0, 1000}},
			"locked.cu_future@opening": {MonthlyPath: []float64{0, 10000}},
			"actuals": {Scalars: []runner.Scalar{
				{Name: "actuals.claims", Level: runner.LevelLine, Owner: line, Value: 3000},
				{Name: "actuals.investment_components", Level: runner.LevelLine, Owner: line, Value: 2000},
			}},
		},
	}
	v := IFRS17CSMValues{Items: map[string]float64{}}
	ifrs17Statement(in, &v)
	if got := v.Statement.Claims; got != 1000 {
		t.Fatalf("insurance claims %.2f; want 1000.00 after excluding actual surrender cash", got)
	}
}
