package financials

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// auditWL is the golden whole life line's first record (WL20_M35_A, issued
// 2015-04-01, 85 policies) and its basis, on a valuation date.
func auditWL(t *testing.T, valuation time.Time) (*assumptions.Basis, projection.Config, projection.ModelPoint) {
	t.Helper()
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
	b, err := assumptions.LoadBasis("../testdata/golden/inputs/liability_assumptions_wl.yaml") // the base of wl.yaml, without extended term
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config(l)
	cfg.ValuationDate = valuation
	return b, cfg, mps[0]
}

// auditStatement projects mp under ts (nil: gross) at a pv_cash_flows
// reserve at rate, and builds its statement at a NIER of the same rate.
func auditStatement(t *testing.T, b *assumptions.Basis, cfg projection.Config, mp projection.ModelPoint, ts *reinsurance.Treaties) (*Statement, *projection.Aggregate) {
	t.Helper()
	const rate = 0.045
	b.DiscountRate = rate
	e, err := projection.NewEngine(b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(pvReserves{rate})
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
	a.AddPolicy(cf, sum)
	st, err := Build(projection.TotalGroup, a, e.PeriodStarts(), &Config{NIER: rate}, 0, *cfg.CashFlowTiming)
	if err != nil {
		t.Fatal(err)
	}
	return st, a
}

func auditCoins(recaptureDate time.Time, afterYear int) *reinsurance.Treaties {
	c := &reinsurance.Treaty{Name: "c", Form: reinsurance.Coinsurance, QuotaShare: assumptions.Flat(0.5), Allowance: assumptions.Flat([]float64{}),
		RecaptureDate: recaptureDate, RecaptureAfterPolicyYear: afterYear}
	return &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{c}, SourceFile: "test.yaml"}
}

// R2 reins-01: a coinsurance treaty in force at the valuation date (no
// effective) recaptured in projection month 0 pays the cedant the ceded
// reserve at the valuation date (SPEC_F2d), but the opening reserve credit
// (ReserveBOM[0]) is 0, so the statements open with the full gross reserve
// and then book the payment as income: a surplus gain of s × V that a
// recapture one month later does not make.
func TestAuditRecaptureMonth0SurplusGain(t *testing.T) {
	for _, c := range []struct {
		name string
		date time.Time
	}{{"recapture_date in month 0 (2026-02-15)", time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC)},
		{"control: recapture_date in month 1 (2026-03-15)", time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)}} {
		b, cfg, mp := auditWL(t, time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
		gross, ga := auditStatement(t, b, cfg, mp, nil)
		b, cfg, mp = auditWL(t, time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
		net, na := auditStatement(t, b, cfg, mp, auditCoins(c.date, 0))
		end := net.Len() - 1
		t.Logf("%s: opening gross reserve %.2f, opening reserve credit %.2f, recapture payment month 1 %.2f month 2 %.2f; surplus end of month 1 net %.2f gross %.2f; end of horizon net %.2f gross %.2f",
			c.name, ga.OpeningReserve, na.OpeningReserveCredit, na.RecapturePayments[0], na.RecapturePayments[1], net.Surplus[0], gross.Surplus[0], net.Surplus[end], gross.Surplus[end])
		// Recaptured from month 0, the treaty cedes nothing in any projected
		// month: the cash settlement only replaces the reserve credit held at
		// the valuation date, so the net statements are the gross ones.
		if d := net.Surplus[end] - gross.Surplus[end]; c.date.Month() == 2 && math.Abs(d) > 0.005 {
			t.Errorf("%s: end surplus net - gross = %.2f, want 0 (nothing ceded in any projected month; the settlement replaces the credit)", c.name, d)
		}
	}
}

// Closed form (SPEC_G3): the sample group (opening gross reserve 1,020,
// initial surplus 100, NIER 5%) under a 50% coinsurance treaty recaptured
// from month 0. It opens with the reserve credit 0.5 × 1,020 = 510: opening
// reserves carried 1,020 − 510 = 510, opening assets 510 + 100 = 610. The
// recapture payment, 510 in month 0, is received at the start of the month
// (OpeningRecapturePayments), so month 0's investment income is earned on
// 510 + 510 = 1,020, the gross reserve, and the credit then 0: from the end
// of month 0 every line of the balance sheet is the gross statement's.
func TestRecaptureMonth0StatementClosedForm(t *testing.T) {
	gross, starts := sample()
	net, _ := sample()
	net.ByTreaty = []*projection.TreatyAggregate{{Name: "c"}} // marks the group reinsured
	net.OpeningCededReserve, net.OpeningReserveCredit = 510, 510
	net.RecapturePayments[0], net.OpeningRecapturePayments = 510, 510
	cfg := &Config{NIER: 0.05}
	g := mustBuild(t, projection.TotalGroup, gross, starts, cfg, 100)
	s := mustBuild(t, projection.TotalGroup, net, starts, cfg, 100)
	if s.OpeningReserves != 510 || s.OpeningAssets != 610 || s.OpeningSurplus != g.OpeningSurplus {
		t.Fatalf("opening reserves %v, assets %v, surplus %v; want 510, 610, %v", s.OpeningReserves, s.OpeningAssets, s.OpeningSurplus, g.OpeningSurplus)
	}
	if m := math.Pow(1.05, 1.0/12) - 1; !near(s.InvestmentIncome[0], g.InvestmentIncome[0], 1e-9) || !near(s.InvestmentIncome[0]-g.InvestmentIncome[0], (510+510-1020)*m, 1e-9) {
		t.Errorf("month 0 investment income %v, gross %v", s.InvestmentIncome[0], g.InvestmentIncome[0])
	}
	for k := 0; k < s.Len(); k++ {
		if !near(s.Assets[k], g.Assets[k], 1e-9) || !near(s.Reserves[k], g.Reserves[k], 1e-9) || !near(s.Surplus[k], g.Surplus[k], 1e-9) {
			t.Fatalf("month %d: assets %v, reserves %v, surplus %v; gross %v, %v, %v", k, s.Assets[k], s.Reserves[k], s.Surplus[k], g.Assets[k], g.Reserves[k], g.Surplus[k])
		}
	}
	if !near(s.PreTaxIncome[0], g.PreTaxIncome[0], 1e-9) {
		t.Errorf("month 0 pre-tax income %v, gross %v: the settlement replaces the credit, no gain or loss", s.PreTaxIncome[0], g.PreTaxIncome[0])
	}
}
