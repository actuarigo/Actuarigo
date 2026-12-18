//go:build audit

package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestAuditIFRS17UnexpectedInvestmentComponent(t *testing.T) {
	const unit = "ul/ul/2026/other/co"
	const line = "life"
	actual := func(item string, amount float64) runner.Scalar {
		return runner.Scalar{Name: "actuals." + item, Level: runner.LevelLine, Owner: line, Value: amount}
	}
	open := func(name string, value float64) *Result {
		return &Result{Scalars: []runner.Scalar{{Name: name, Value: value}}}
	}
	in := csmInputs{
		unit: unit, lines: []string{line}, unitLines: map[string][]string{line: {unit}},
		fcf: "locked", self: "csm", ladder: true, period: 3,
		reads: map[string]*Result{
			"locked@opening":                      open("locked", 0),
			"locked.premiums@opening":             {MonthlyPath: []float64{0, 0, 0, 0}},
			"locked.claims@opening":               {MonthlyPath: []float64{0, 100, 100, 100}},
			"locked.investment_component@opening": {MonthlyPath: []float64{0, 0, 0, 0}},
			"actuals":                             {Scalars: []runner.Scalar{actual("claims", 1300), actual("investment_components", 1000)}},
		},
	}
	v := &IFRS17CSMValues{Items: map[string]float64{}, Months: 3}
	ifrs17Statement(in, v)
	// There is one cohort, so the complete product actual belongs to it even
	// though the forecast contains no repayment. IFRS 17 84–85 excludes
	// the 1,000 of principal from actual claims of 1,300, leaving 300.
	if got := v.Statement.Claims; got != 300 {
		t.Errorf("claims excluding investment components = %.2f, want 300.00", got)
	}
}
