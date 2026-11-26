package financials

import (
	"math"
	"os"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// avReserves holds the account value as the reserve, as the account_value
// reserve method does (reserves/), which this package cannot import.
type avReserves struct{}

func (avReserves) Name() string { return "account value" }
func (avReserves) PolicyReserves(s *projection.Summary, cf *projection.CashFlows) (float64, error) {
	copy(cf.Reserves, cf.AccountValue)
	return s.ModelPoint.PolicyCount * s.ModelPoint.AccountValue.Value, nil
}

// SPEC_8 A5: on every FDA and FIA line of the golden main run, with account
// value reserves (not pv_cash_flows, so the reserves do not move), the
// income statement's annuitization benefits are the aggregate's
// AnnuitizationAV month by month, and the pre-tax income is the one before
// (the same statements with no annuitization benefits) less them and the
// investment income they would have earned from τ: the reserve released on
// annuitization is offset by the benefit paid.
func TestAnnuitizationBenefitsInTheStatements(t *testing.T) {
	s, err := projection.LoadSettings("../testdata/golden/inputs/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	opts := assumptions.LoadOptions{InterestRates: s.InterestRates, IndexLevels: s.IndexLevels, ScenarioFromProjection: s.HasScenarios()}
	paid := 0.0
	for _, l := range s.Lines {
		if l.Product != projection.ProductFDA && l.Product != projection.ProductFIA {
			continue
		}
		b, err := assumptions.LoadBasisWith(l.Assumptions, opts)
		if err != nil {
			t.Fatal(err)
		}
		e, err := projection.NewEngine(b, s.Config(l))
		if err != nil {
			t.Fatal(err)
		}
		if len(s.ScenarioNums) > 0 {
			if err := e.SetScenario(s.ScenarioNums[0]); err != nil {
				t.Fatal(err)
			}
		}
		e.SetReserveBasis(avReserves{})
		layout, err := projection.LoadInforceLayout(l.InforceLayout)
		if err != nil {
			t.Fatal(err)
		}
		in, err := os.Open(l.Inforce)
		if err != nil {
			t.Fatal(err)
		}
		mps, err := projection.ReadInforce(in, layout, l.Product)
		in.Close()
		if err != nil {
			t.Fatal(err)
		}
		a := projection.NewAggregate(e.Months())
		cf := e.NewCashFlows()
		for _, mp := range mps {
			sum, err := e.ProjectInto(mp, cf)
			if err != nil {
				t.Fatal(err)
			}
			a.AddPolicy(cf, sum)
		}
		before := a.Clone()
		for t0 := range before.AnnuitizationAV {
			before.AnnuitizationAV[t0] = 0
		}
		cfg := &Config{NIER: 0.05}
		onFlow := math.Pow(1.05, 0.5/12) - 1
		after, err := Build(l.Name, a, e.PeriodStarts(), cfg, 0, 0.5)
		if err != nil {
			t.Fatal(err)
		}
		old, err := Build(l.Name, before, e.PeriodStarts(), cfg, 0, 0.5)
		if err != nil {
			t.Fatal(err)
		}
		for t0 := 0; t0 < a.Len(); t0++ {
			z := a.AnnuitizationAV[t0]
			if after.AnnuitizationBenefits[t0] != z {
				t.Fatalf("%s month %d: annuitization benefits %v, want %v", l.Name, t0+1, after.AnnuitizationBenefits[t0], z)
			}
			// The benefit is outgo at τ: it also costs the investment income
			// on it for the rest of the month.
			if got, want := after.PreTaxIncome[t0], old.PreTaxIncome[t0]-z*(1+onFlow); !near(got, want, 1e-12) {
				t.Fatalf("%s month %d: pre-tax income %v, want %v (before) less %v", l.Name, t0+1, got, old.PreTaxIncome[t0], z)
			}
			paid += z
		}
	}
	if paid == 0 {
		t.Fatal("no annuitization benefits on the golden lines: the test tests nothing")
	}
}
