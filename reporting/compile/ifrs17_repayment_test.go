package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A line's investment components nothing forecast go to its sole cohort
// recognized before the close, a new cohort beside it or not, less the
// joining contracts' share of the claims they are in; where a cohort did
// forecast some, by the gross claims each expected; with several cohorts and no forecast to
// none of them.
func TestIFRS17RepaymentWithoutForecast(t *testing.T) {
	line := func(item string, v float64) runner.Scalar {
		return runner.Scalar{Name: "actuals." + item, Level: runner.LevelLine, Owner: "life", Value: v}
	}
	own := func(item string, v float64) runner.Scalar {
		return runner.Scalar{Name: "actuals." + item, Owner: "a", Value: v}
	}
	principal := line("investment_components", 1000)
	joined := []runner.Scalar{line("premiums", 500), line("claims", 1000), principal}
	before := map[string]map[string][]float64{"b": {IFRS17InvestmentComponent: {0, 0}}}
	forecast := map[string]map[string][]float64{"b": {IFRS17InvestmentComponent: {0, 100}}}
	for _, c := range []struct {
		name    string
		rows    []runner.Scalar
		cohorts []string
		opening map[string]map[string][]float64
		paid    float64 // by the line's contracts issued in the period
		want    float64
	}{
		{"sole cohort", []runner.Scalar{principal}, []string{"a"}, nil, 0, 1000},
		{"beside a new cohort", []runner.Scalar{principal}, []string{"a", "new"}, nil, 0, 1000},
		{"another forecast some", []runner.Scalar{principal}, []string{"a", "b"}, forecast, 0, 0},
		{"two and no forecast", []runner.Scalar{principal}, []string{"a", "b"}, before, 0, 0},
		{"contracts joining take a tenth", joined, []string{"a"}, nil, 50, 900},
		// Claims left blank are the investment components given.
		{"claims not given", []runner.Scalar{line("premiums", 500), principal}, []string{"a"}, nil, 50, 900},
		// The joining contracts take no claims, so no principal in them.
		{"claims by cohort", []runner.Scalar{line("premiums", 500), own("claims", 1000), principal}, []string{"a"}, nil, 50, 1000},
		{"by cohort", []runner.Scalar{line("premiums", 500), own("claims", 1000), own("investment_components", 1000)}, []string{"a"}, nil, 50, 1000},
	} {
		in := csmInputs{
			unit: "a", lines: []string{"life"}, unitLines: map[string][]string{"life": c.cohorts}, opening: c.opening,
			recs:  csmRecords{paid: map[string]float64{"life": c.paid}, linePaid: map[string]float64{"life": c.paid}},
			reads: map[string]*Result{"actuals": {Scalars: c.rows}},
		}
		if expected, actual, _ := in.investmentExperience(3); expected != 0 || actual != c.want {
			t.Errorf("%s: forecast %v, repaid %v, want 0 and %v", c.name, expected, actual, c.want)
		}
	}
}

// A line's claims and investment components are shared by one weight, the
// gross claims each cohort expected, whatever part of them is components.
func TestIFRS17RepaymentOneWeight(t *testing.T) {
	opening := map[string]map[string][]float64{
		"a": {IFRS17Claims: {0, 100}, IFRS17InvestmentComponent: {0, 200}},
		"b": {IFRS17Claims: {0, 100}},
	}
	for unit, want := range map[string][2]float64{"a": {200, 750}, "b": {0, 250}} {
		in := csmInputs{unit: unit, fcf: "fcf", lines: []string{"life"}, unitLines: map[string][]string{"life": {"a", "b"}}, opening: opening,
			reads: map[string]*Result{"actuals": {Scalars: []runner.Scalar{{Name: "actuals.investment_components", Level: runner.LevelLine, Owner: "life", Value: 1000}}}}}
		for part, path := range opening[unit] { // the cohort's own are read from its node
			in.reads["fcf."+part+"@"+plan.RungOpening] = &Result{MonthlyPath: path}
		}
		if expected, actual, _ := in.investmentExperience(3); expected != want[0] || actual != want[1] {
			t.Errorf("%s: expected %v, repaid %v, want %v", unit, expected, actual, want)
		}
	}
}
