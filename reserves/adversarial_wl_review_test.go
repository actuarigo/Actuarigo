//go:build audit

package reserves

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

func adversarialWLStat(t *testing.T, opts string) *USStat {
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", opts))
	if err != nil {
		t.Fatal(err)
	}
	return &USStat{basis: b, product: projection.ProductWholeLife}
}

func TestAdversarialWLStatPar(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(adversarialWLStat(t, "timing: terminal_interpolated"))
	mp := projection.ModelPoint{ID: "parstat", IssueAge: 45, Sex: assumptions.Male, IssueDate: date(t, "2016-02-01"), Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 55, ModalPremium: 2000,
		Participating: projection.ParTerms{DividendOption: projection.DividendAccumulate}}
	r0, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	mp.Participating.PUAFace = 10000
	mp.Participating.DividendAccumulations = 2000
	r1, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("opening_without_additions=%.9f with_PUA10000_acc2000=%.9f opening_CV=%.9f month1_death_without=%.9f with=%.9f", r0.Summary.OpeningReserve, r1.Summary.OpeningReserve, r1.Summary.OpeningCashValue, r0.Flows.DeathBenefits[0], r1.Flows.DeathBenefits[0])
	a := projection.NewAggregate(12)
	a.AddPolicy(&r1.Flows, r1.Summary)
	s, err := financials.Build("parstat", a, r1.Flows.PeriodStart, &financials.Config{}, 0, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("statement_opening_base_reserve=%.9f accumulation_liability=%.9f total_liabilities=%.9f expected_base_plus_deposit=%.9f", s.OpeningReserves, s.OpeningDividendAccumulations, s.OpeningLiabilities(), r1.Summary.OpeningReserve+2000)
	if s.OpeningLiabilities() < r1.Summary.OpeningReserve+2000-1e-7 {
		t.Errorf("deposit liability offset against a reserve that excludes it")
	}
	if r1.Summary.OpeningReserve == r0.Summary.OpeningReserve {
		t.Errorf("guaranteed paid-up additions do not increase reserve")
	}
}

func TestAdversarialWLStatETI(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.ETIElection = assumptions.Flat(1.0)
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(loadNF(t))
	e.SetReserveBasis(adversarialWLStat(t, "cash_value_floor: true"))
	mp := projection.ModelPoint{ID: "etistat", IssueAge: 45, Sex: assumptions.Male, IssueDate: date(t, "2016-02-01"), Face: 1000, PolicyCount: 1,
		Traditional: projection.TraditionalTerms{ETI: &projection.ETIStatus{Amount: 1000, ExpiryMonth: 180}}}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("opening_reserve=%.9f month1_reserve=%.9f ETI_inforce=%.9f ETI_CV=%.9f month1_deathbenefit=%.9f", r.Summary.OpeningReserve, r.Flows.Reserves[0], r.Flows.ETI.InForce[0], r.Flows.CashValueInForce[0], r.Flows.DeathBenefits[0])
	if r.Flows.Reserves[0] <= 0 {
		t.Errorf("positive ETI cover and cash value have zero statutory reserve")
	}
}

func TestAdversarialWLMidTerminal(t *testing.T) {
	mp := wl45(55, 0)
	r := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: mid_terminal", mp)
	m := 126
	y := 11
	p := r.lv.net(y)
	t.Logf("policy_month126_midterminal=%.9f unearned_net_premium=%.9f expected_total=%.9f", r.v[m], 0.5*p, r.v[m]+0.5*p)
	if p > 0 {
		t.Errorf("mid-terminal liability omits unearned premium required by SSAP 51R paragraph 28")
	}
}

func TestAdversarialWLYRTStatTiming(t *testing.T) {
	mp := projection.ModelPoint{ID: "yrtstat", IssueAge: 65, Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueDate: date(t, "2010-06-01"), Face: 100000, PolicyCount: 1, PremiumMode: projection.Monthly, PayYears: 30, ModalPremium: 500}
	treaty := "format_version: 2\ntreaties:\n  - name: yrt\n    form: yrt\n    quota_share: 0.5\n    nar_basis: death_benefit\n    rates: {table: " + mustAbs(t, "../testdata/yrt_rates_made_up.csv") + ", scalar: 1}\n"
	for _, opts := range []string{"", "timing: mean"} {
		r := statEngine(t, projection.ProductWholeLife, "0.04", methodCRVM, opts, treaty, mp)
		t.Logf("options=%q duration=%d ceded_NAR=%.9f opening_YRT_credit=%.9f", opts, r.Summary.ModelPoint.DurationMonths, r.Flows.Ceded[0].NAR[0], r.Flows.Ceded[0].OpeningYRTCredit)
		if opts == "" && r.Flows.Ceded[0].OpeningYRTCredit == 0 {
			t.Errorf("default YRT credit zero instead of positive one-year mean reserve")
		}
	}
}

func TestAuditWLStatAttachedAccidentalDeathReserve(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	riders, err := assumptions.LoadBasis("../testdata/riders_preneed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, rider := range riders.Riders {
		if rider.Name == "ADB" {
			rider.PremiumYears = 1 // run starts in year 11: rider is paid up
			b.Riders = append(b.Riders, rider)
		}
	}
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	rb := (&Basis{ReserveBasis: parStat(t, projection.ProductWholeLife, methodCRVM, "timing: terminal_interpolated")}).ForLineAssumptions(b)
	e.SetReserveBasis(rb)
	mp := projection.ModelPoint{ID: "paid-up-adb", IssueAge: 45, Sex: assumptions.Male, IssueDate: date(t, "2016-02-01"), Face: 100000, PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 30000}
	plain, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	amount := 10000.
	mp.Riders.Attached = []projection.RiderAttachment{{Name: "ADB", Amount: &amount}}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	cost := 0.
	for i, d := range r.Flows.DeathBenefits {
		cost += d - plain.Flows.DeathBenefits[i]
		if r.Flows.Premiums[i] != plain.Flows.Premiums[i] {
			t.Fatalf("month %d had incremental rider premium on paid-up cover", i+1)
		}
	}
	if cost <= 0 {
		t.Fatalf("no positive incremental accidental-death outgo (got %g)", cost)
	}
	if r.Summary.OpeningReserve <= plain.Summary.OpeningReserve {
		t.Fatalf("incremental first-year death outgo %g; no increment to opening reserve %g; run notes %v", cost, r.Summary.OpeningReserve, rb.RecordNotes())
	}
}
