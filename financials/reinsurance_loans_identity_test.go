package financials

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// pvLoanReserves is pvReserves valuing the policy loans, as pv_cash_flows
// does (reserves.PVCashFlows.ValuesLoans).
type pvLoanReserves struct{ pvReserves }

func (pvLoanReserves) ValuesLoans() bool { return true }

// closedBlockRate is the closed blocks' NIER, discount rate and modco rate.
const closedBlockRate = 0.045

// closedBlockTreaties are the 40% quota shares the closed blocks cede: one
// coinsurance, one modco at the closed block's rate, no allowance.
func closedBlockTreaties() []*reinsurance.Treaty {
	none := assumptions.Flat([]float64{})
	return []*reinsurance.Treaty{
		{Name: "coins_40", Form: reinsurance.Coinsurance, QuotaShare: assumptions.Flat(0.4), Allowance: none},
		{Name: "modco_40", Form: reinsurance.Modco, QuotaShare: assumptions.Flat(0.4), Allowance: none,
			ModcoRate: scenarios.RateSource{Rate: closedBlockRate, Scalar: 1}},
	}
}

// closedBlock projects mp on b (discounting at the closed block's rate, on
// a pv_cash_flows reserve that values the loans), gross and under treaty,
// and builds each one's statement at the NIER of the same rate.
func closedBlock(t *testing.T, b *assumptions.Basis, cfg projection.Config, mp projection.ModelPoint, treaty *reinsurance.Treaty, lapse bool) (gross, net *Statement, cf *projection.CashFlows, horizonPaid float64) {
	t.Helper()
	b.DiscountRate, b.LapseAtHorizon = closedBlockRate, lapse
	statement := func(ts *reinsurance.Treaties) (*Statement, *projection.CashFlows) {
		e, err := projection.NewEngine(b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(pvLoanReserves{pvReserves{closedBlockRate}})
		if ts != nil {
			if err := e.SetTreaties(ts); err != nil {
				t.Fatal(err)
			}
		}
		a := projection.NewAggregate(e.Months())
		cf := e.NewCashFlows()
		sum, err := e.ProjectInto(mp, cf)
		if err != nil {
			t.Fatal(err)
		}
		if cf.Loans == nil || !cf.Loans.InReserve || cf.Loans.OpeningBalance == 0 {
			t.Fatal("no opening loan the reserve values: the test tests nothing")
		}
		a.AddPolicy(cf, sum)
		if lapse && a.Horizon.Paid == 0 {
			t.Fatal("no lapse at the horizon: the test tests nothing")
		}
		if ts != nil && !relNear(a.Horizon.CededPaid, 0.4*a.Horizon.Paid, 1e-12) {
			t.Fatalf("ceded horizon payout %v, want 0.4 × %v", a.Horizon.CededPaid, a.Horizon.Paid)
		}
		horizonPaid = a.Horizon.Paid
		st, err := Build(projection.TotalGroup, a, e.PeriodStarts(), &Config{NIER: closedBlockRate}, 0, *cfg.CashFlowTiming)
		if err != nil {
			t.Fatal(err)
		}
		return st, cf
	}
	gross, _ = statement(nil)
	net, cf = statement(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{treaty}, SourceFile: "test.yaml"})
	return gross, net, cf, horizonPaid
}

// checkClosedBlock checks a closed block's statements: the gross block and
// the block net of the treaty each earn nothing in every month, and the
// treaty's ceded reserve at every month-end is the share of the PV there of
// the gross flows it cedes (benefits less premiums, at τ; the lapse at the
// horizon, horizonPaid, at the month-end), worked out here from the gross
// columns.
func checkClosedBlock(t *testing.T, gross, net *Statement, cf *projection.CashFlows, tau, horizonPaid float64) {
	t.Helper()
	scale := 0.0 // the largest month's gross benefits
	for k := range cf.InForce {
		scale = math.Max(scale, cf.DeathBenefits[k]+cf.Surrenders[k])
	}
	for k := 0; k < net.Len(); k++ {
		if math.Abs(gross.PreTaxIncome[k]) > 1e-6*scale {
			t.Fatalf("month %d: gross pre-tax income %v, want 0", k+1, gross.PreTaxIncome[k])
		}
		if math.Abs(net.PreTaxIncome[k]) > 1e-6*scale {
			t.Fatalf("month %d: pre-tax income net of the treaty %v, want 0 (gross %v)", k+1, net.PreTaxIncome[k], gross.PreTaxIncome[k])
		}
	}
	v := math.Pow(1+closedBlockRate, -1.0/12)
	vTau := math.Pow(v, tau)
	c := &cf.Ceded[0]
	pv := 0.0 // at the end of month k: the gross flows ceded from month k+1 on
	for k := cf.Len() - 1; k >= 0; k-- {
		if !relNear(c.ReserveEOM[k], 0.4*pv, 1e-9) {
			t.Fatalf("month %d: ceded reserve %v, want 0.4 × %v", k+1, c.ReserveEOM[k], pv)
		}
		pv = (cf.DeathBenefits[k]+cf.Surrenders[k]+cf.AnnuityPayments[k]+cf.AnnuitizationAV[k]-cf.Premiums[k])*vTau + v*pv
		if k == cf.Len()-1 {
			pv += horizonPaid * (v - vTau)
		}
	}
	if !relNear(c.ReserveBOM[0], 0.4*pv, 1e-9) {
		t.Fatalf("opening ceded reserve %v, want 0.4 × %v", c.ReserveBOM[0], pv)
	}
}

func relNear(a, b, tol float64) bool { return math.Abs(a-b) <= tol*math.Max(1, math.Abs(b)) }

// newLoansHook sets new loans on a basis through the engine's Go hook (the
// loader takes none): utilisation u by policy year, up to 90% of the
// available value.
func newLoansHook(b *assumptions.Basis, u []float64) {
	b.PolicyLoans.Utilisation, b.PolicyLoans.MaxLoanPct = assumptions.Flat(u), assumptions.Flat(0.9)
}

// SPEC_40c: a universal life closed block with policy loans (charged 6%,
// the collateral credited 4%, new loans from policy year 4 through the Go
// hook), the NIER, the
// discount rate and the modco rate all 4.5%, on a pv_cash_flows reserve,
// 40% coinsured or 40% modco with no allowance, earns nothing in every
// month: the reserve the treaty cedes is the PV of the gross flows it
// cedes, not the share of the reserve with the loan balance added back.
func TestReinsuredLoanClosedBlockUL(t *testing.T) {
	s, err := projection.LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	layout, err := projection.LoadInforceLayout("../testdata/inforce/actuarigo_ul_loans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open("../testdata/modelpoints_ul_loans.csv")
	if err != nil {
		t.Fatal(err)
	}
	mps, err := projection.ReadInforce(in, layout, projection.ProductUL)
	in.Close()
	if err != nil {
		t.Fatal(err)
	}
	var mp projection.ModelPoint
	for _, m := range mps {
		if m.ID == "UL_A_M55_PREF" { // an opening loan, premiums, and new loans
			mp = m
		}
	}
	for _, tau := range []float64{0, 0.5, 1} {
		for _, treaty := range closedBlockTreaties() {
			t.Run(fmt.Sprintf("tau=%v/%s", tau, treaty.Name), func(t *testing.T) {
				b, err := assumptions.LoadBasis("../testdata/ul_loans.yaml")
				if err != nil {
					t.Fatal(err)
				}
				newLoansHook(b, []float64{0, 0, 0, 0.02, 0.03})
				cfg := s.Config(projection.Line{Product: projection.ProductUL})
				cfg.CashFlowTiming = &tau
				gross, net, cf, paid := closedBlock(t, b, cfg, mp, treaty, false)
				newLoans := 0.0
				for _, x := range cf.Loans.NewLoans {
					newLoans += x
				}
				if newLoans == 0 {
					t.Fatal("no new loans: the test tests nothing")
				}
				checkClosedBlock(t, gross, net, cf, tau, paid)
			})
		}
	}
}

// SPEC_40c: the same identity on a whole life closed block (the golden
// whole life record, with cash values) holding an opening loan of 8,000
// per policy charged at 6%, with and without the lapse at the horizon,
// whose ceded share the reinsurer recovers at the month-end with the gross
// payout (Horizon.CededPaid).
func TestReinsuredLoanClosedBlockWL(t *testing.T) {
	s, err := projection.LoadSettings("../testdata/golden/inputs/projection_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l := s.Lines[0]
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
	mp := mps[0]
	mp.Loans.Balance = 8000
	base, err := filepath.Abs("../testdata/golden/inputs/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	basis := filepath.Join(t.TempDir(), "wl_loans.yaml")
	body := "format_version: 2\nextends: " + base + "\ncash_values:\n  pct_of_face: {by_policy_year: [0, 0.05, 0.10, 0.15, 0.20, 0.25, 0.30, 0.35, 0.40, 0.45, 0.50], interpolate: true}\n" +
		"policy_loans:\n  charged_rate: 0.06\n"
	if err := os.WriteFile(basis, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tau := range []float64{0, 0.5, 1} {
		for _, lapse := range []bool{false, true} {
			for _, treaty := range closedBlockTreaties() {
				t.Run(fmt.Sprintf("tau=%v/lapse_at_horizon=%v/%s", tau, lapse, treaty.Name), func(t *testing.T) {
					b, err := assumptions.LoadBasis(basis)
					if err != nil {
						t.Fatal(err)
					}
					newLoansHook(b, []float64{0, 0.02})
					cfg := s.Config(l)
					cfg.CashFlowTiming = &tau
					gross, net, cf, paid := closedBlock(t, b, cfg, mp, treaty, lapse)
					checkClosedBlock(t, gross, net, cf, tau, paid)
				})
			}
		}
	}
}
