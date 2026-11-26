package projection

import (
	"bufio"
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// fdaTestBasis is an FDA basis on a flat q and lapse rate, crediting a
// specified rate in every period.
func fdaTestBasis(t *testing.T, q, w, rate float64, sc []float64, minCV assumptions.AVMinimumCashValue) *assumptions.Basis {
	b := basisWith(flatTable(t, q))
	b.DiscountRate = 0.04
	if w > 0 {
		b.LapseByPolicyYear = assumptions.Flat([]float64{w})
	}
	src := scenarios.RateSource{Rate: rate, Scalar: 1}
	b.AccountValue = &assumptions.AccountValue{
		ContractTerms: assumptions.ContractTerms{Scenario: 1, SurrenderCharge: assumptions.Flat(sc), MinimumCashValue: *assumptions.MinimumTerms(minCV)},
		Crediting:     assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: src, Issue: src, Renewal: src})}
	return b
}

func fdaPoint(dur int, av float64) ModelPoint {
	return ModelPoint{ID: "fda", IssueAge: 60, PolicyCount: 10, PremiumMode: Single, PayYears: 1, ModalPremium: 1000, DurationMonths: dur, AccountValue: AccountValueTerms{Value: av}}
}

// With no decrements, the account value accumulates at the credited rate:
// AV(n) = count × AV(0) × (1 + i)^(n/12), and nothing is paid out.
func TestFDAAccumulates(t *testing.T) {
	r, err := Project(fdaPoint(24, 1100), fdaTestBasis(t, 0, 0, 0.04, nil, assumptions.AVMinimumCashValue{}), Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if want := 10 * 1100 * math.Pow(1.04, 10); !near(f.AccountValue[119], want, 1e-6) {
		t.Fatalf("account value %v, want %v", f.AccountValue[119], want)
	}
	for m := 0; m < 120; m++ {
		if f.Premiums[m] != 0 || f.Deaths[m] != 0 || f.Surrenders[m] != 0 || f.CreditedRate[m] != 0.04 {
			t.Fatalf("month %d: premiums %v, deaths %v, surrenders %v, rate %v", m, f.Premiums[m], f.Deaths[m], f.Surrenders[m], f.CreditedRate[m])
		}
	}
	if r.Summary.ReserveMethod != "" || f.Reserves[0] != 0 {
		t.Fatal("no reserve basis, so no reserves")
	}
}

// A contract issued at the projection start pays its premium in month 0.
// Credited at 0%, its account value stays at the premium; a surrender takes
// the greater of the account value less the surrender charge and the
// minimum cash value, 87.5% of the premium at 3%, which overtakes it in year
// 5. Deaths take the account value, at least the minimum (SPEC_41). The
// minimum over the account value is a top-up (MCVTopUp), not a negative
// surrender charge.
func TestFDASurrenderValue(t *testing.T) {
	sc := []float64{0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01}
	b := fdaTestBasis(t, 0.01, 0.10, 0, sc, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.03})
	r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if f.Premiums[0] != 10000 || f.Premiums[1] != 0 {
		t.Fatalf("premiums %v, %v", f.Premiums[0], f.Premiums[1])
	}
	sawAV, sawMin := false, false
	for m := 0; m < 120; m++ {
		av := 1000 * (1 - assumptions.RepeatingVector(append(sc, 0)).At(m/12+1))
		minimum := 875 * math.Pow(1.03, float64(m)/12)
		if want := math.Max(av, minimum); !near(f.CashValue[m], want, 1e-9) {
			t.Fatalf("month %d: cash value %v, want %v", m, f.CashValue[m], want)
		}
		sawAV, sawMin = sawAV || av > minimum, sawMin || minimum > av
		if !near(f.Surrenders[m], f.Lapses[m]*f.CashValue[m], 1e-9) || !near(f.SurrenderCharges[m], f.Lapses[m]*math.Max(1000-f.CashValue[m], 0), 1e-9) {
			t.Fatalf("month %d: surrenders %v, charges %v for %v lapses at %v", m, f.Surrenders[m], f.SurrenderCharges[m], f.Lapses[m], f.CashValue[m])
		}
		if !near(f.DeathBenefits[m], f.Deaths[m]*math.Max(1000, minimum), 1e-9) {
			t.Fatalf("month %d: death benefits %v for %v deaths", m, f.DeathBenefits[m], f.Deaths[m])
		}
		if want := f.Lapses[m]*math.Max(f.CashValue[m]-1000, 0) + f.Deaths[m]*math.Max(minimum-1000, 0); !near(f.MCVTopUp[m], want, 1e-9) {
			t.Fatalf("month %d: minimum cash value top-up %v, want %v", m, f.MCVTopUp[m], want)
		}
	}
	if !sawAV || !sawMin {
		t.Fatalf("both the surrender value (%v) and the minimum (%v) should bind at some point", sawAV, sawMin)
	}
}

// The FDA's cash flows are the account value and cash value modules'
// results, and their PVs add up the same way as every product's.
func TestFDAMatchesModules(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.035, []float64{0.05, 0.03}, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	b.AccountValue.PremiumType = assumptions.FlexiblePremium
	b.AccountValue.PartialWithdrawal = assumptions.Flat([]float64{0, 0.02})
	b.ExpensePerPolicyPA, b.ExpensePctAV = assumptions.Flat(50.0), assumptions.Flat(0.001)
	b.CommissionUpfront, b.CommissionTrailPctAV = assumptions.Flat(0.05), assumptions.Flat([]float64{0.0025})
	mp := fdaPoint(0, 0)
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Monthly, 5, 100
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := b.For(mp.Policy())
	avb, cvb := fdaBases(pb.AccountValue, nil, pb.MaturityAge, DefaultCashFlowTiming)
	want, err := e.ProjectCashValue(CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp,
		AccountValues: map[string]float64{fdaAccount: 0}, DBOption: DBLevel}}, avb, cvb)
	if err != nil {
		t.Fatal(err)
	}
	pv := want.AccountValue.PV
	if r.PV.Premiums != pv.Premiums || r.PV.DeathBenefits != pv.DeathBenefits || r.PV.Expenses != pv.Expenses ||
		r.PV.Commissions != pv.Commissions || r.PV.Surrenders != want.PVSurrenderPaid+pv.PartialWithdrawals {
		t.Fatalf("PVs %+v, want those of %+v", r.PV, pv)
	}
	if pv.PartialWithdrawals <= 0 || pv.Commissions <= 0 {
		t.Fatalf("the test should have withdrawals and commissions: %+v", pv)
	}
	// The rate columns are the rates the account value projection used, from
	// the mortality and lapse modules.
	af := want.AccountValue.Flows
	for m := 0; m < 240; m++ {
		if r.Flows.QxTable[m] != af.QxTable[m] || r.Flows.QxAnnual[m] != af.QxAnnual[m] || r.Flows.QxMonthly[m] != af.QxMonthly[m] ||
			r.Flows.WxAnnual[m] != af.WxAnnual[m] || r.Flows.WxMonthly[m] != af.WxMonthly[m] || af.QxMonthly[m] == 0 || af.WxMonthly[m] == 0 {
			t.Fatalf("month %d: rates %v %v / %v %v, used %v %v / %v %v", m, r.Flows.QxAnnual[m], r.Flows.QxMonthly[m], r.Flows.WxAnnual[m],
				r.Flows.WxMonthly[m], af.QxAnnual[m], af.QxMonthly[m], af.WxAnnual[m], af.WxMonthly[m])
		}
	}
	if q := assumptions.Monthly(0.01); af.QxMonthly[0] != q {
		t.Fatalf("monthly q %v, want %v", af.QxMonthly[0], q)
	}
	sum := 0.0
	for m := 0; m < 240; m++ {
		sum += r.Flows.PVNet(m)
	}
	if want := r.PV.Premiums - r.PV.Total(); !near(sum, want, 1e-6) {
		t.Fatalf("PVNet adds to %v, want %v", sum, want)
	}
	if !near(r.Flows.AccountValue[239], want.AccountValue.EndAV, 1e-9) || r.EndInForce != want.AccountValue.EndInForce {
		t.Fatalf("end AV %v, in force %v; want %v, %v", r.Flows.AccountValue[239], r.EndInForce, want.AccountValue.EndAV, want.AccountValue.EndInForce)
	}
}

// The reserve basis sees an FDA's flows after the projection: the account
// value, the cash value in force at the month-end, and net outgo at τ.
func TestFDAReserveInputs(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, nil, assumptions.AVMinimumCashValue{})
	b.DiscountRate = 0.05
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(cashValueReserve{})
	r, err := e.Project(fdaPoint(12, 1050))
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if !f.AccountValueContract() || f.Reserves[5] != f.CashValueInForce[5] || f.Reserves[5] == 0 {
		t.Fatalf("reserve %v, cash value in force %v", f.Reserves[5], f.CashValueInForce[5])
	}
	if want := f.InForce[6] * f.CashValueEOM[5]; !near(f.CashValueInForce[5], want, 1e-9) || f.CashValueEOM[5] == f.CashValue[6] {
		t.Fatalf("cash value in force %v, want %v", f.CashValueInForce[5], want)
	}
	checkValueNetOutgo(t, f, 0.05)
}

func TestFDAValidation(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0, 0.04, nil, assumptions.AVMinimumCashValue{})
	cases := map[string]func(*ModelPoint){
		"the product is single premium": func(mp *ModelPoint) { mp.PremiumMode, mp.PayYears, mp.ModalPremium = Monthly, 5, 100 },
		"minimum_cash_value":            func(mp *ModelPoint) { v := 900.0; mp.AccountValue.MinimumCashValue = &v },
	}
	for want, change := range cases {
		mp := fdaPoint(12, 1000)
		change(&mp)
		if _, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	// A flexible premium product takes no single premium contracts.
	b.AccountValue.PremiumType = assumptions.FlexiblePremium
	if _, err := Project(fdaPoint(12, 1000), b, Config{Product: ProductFDA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "the product is flexible premium") {
		t.Errorf("single premium contract in a flexible product: got %v", err)
	}
	// An FDA has no face, and traditional life no account value (products.go).
	mp := fdaPoint(12, 1000)
	mp.Face = 1000
	if err := mp.CheckProduct(ProductFDA); err == nil || !strings.Contains(err.Error(), "product fda does not take face") {
		t.Errorf("FDA with a face: got %v", err)
	}
	mp = ModelPoint{ID: "wl", IssueAge: 50, Face: 1000, PolicyCount: 1, AccountValue: AccountValueTerms{Value: 500}}
	if err := mp.CheckProduct(ProductWholeLife); err == nil || !strings.Contains(err.Error(), "product whole_life does not take account_value") {
		t.Errorf("traditional with an account value: got %v", err)
	}
}

// The shipped FDA files: the layout reads the FDA fields, renewal rates
// come from the scenario (5% less 1%), and a streamed run adds up to the
// policies projected one by one.
func TestFDAFiles(t *testing.T) {
	mps := readFile(t, ProductFDA, "../testdata/inforce/actuarigo_fda.yaml", "../testdata/modelpoints_fda.csv")
	if len(mps) != 4 {
		t.Fatalf("%d model points", len(mps))
	}
	if sp := mps[0]; sp.AccountValue.Value != 111450 || sp.Face != 0 || sp.PremiumMode != Single {
		t.Fatalf("single premium record %+v", sp)
	}
	if mps[0].AccountValue.MinimumCashValue != nil {
		t.Fatal("a blank minimum_cash_value should be nil")
	}
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(Line{Product: ProductFDA}))
	if err != nil {
		t.Fatal(err)
	}
	// SP7_M60_A, issued 2023-03-15 (effective 2023-03-01), is 35 months in
	// at 2026-02-01: the stub rate holds for 1 month, then the first renewal
	// is 5y − 1%.
	r, err := e.Project(mps[0])
	if err != nil {
		t.Fatal(err)
	}
	if c := r.Flows.CreditedRate; c[0] != 0.0425 || !near(c[1], 0.04, 1e-12) || !near(c[2], 0.04, 1e-12) {
		t.Fatalf("credited rates %v", c[:3])
	}
	total := NewAggregate(e.Months())
	for _, mp := range mps {
		cf := e.NewCashFlows()
		sum, err := e.ProjectInto(mp, cf)
		if err != nil {
			t.Fatal(err)
		}
		total.AddPolicy(cf, sum)
	}
	f, err := os.Open("../testdata/modelpoints_fda.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	layout, err := LoadInforceLayout("../testdata/inforce/actuarigo_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	src, err := NewInforceReader(bufio.NewReader(f), layout)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.Run(context.Background(), src, RunOptions{Workers: 3, BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Groups[TotalGroup]
	if got.Records != 4 || !near(got.PV.Surrenders, total.PV.Surrenders, 1e-6) || !near(got.AccountValue[100], total.AccountValue[100], 1e-6) {
		t.Fatalf("streamed run: %d records, PV surrenders %v, AV %v; want %v, %v", got.Records, got.PV.Surrenders, got.AccountValue[100], total.PV.Surrenders, total.AccountValue[100])
	}
	if got.PartialWithdrawals[30] <= 0 || got.AccountValue[0] <= 0 {
		t.Fatal("the block should have partial withdrawals and an account value")
	}
}

// A flexible premium product: its contracts project, and a contract with no
// minimum_cash_value rebuilds it from every premium since issue, each at τ
// of its month: here 24 monthly premiums of 100, 87.5% of each at 3%.
func TestFDAFlexiblePremium(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_fda_flex.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(Line{Product: ProductFDA}))
	if err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductFDA, "../testdata/inforce/actuarigo_fda.yaml", "../testdata/modelpoints_fda_flex.csv")
	if len(mps) != 2 || mps[0].AccountValue.MinimumCashValue == nil || *mps[0].AccountValue.MinimumCashValue != 21900 || mps[1].AccountValue.MinimumCashValue != nil {
		t.Fatalf("flexible premium records %+v", mps)
	}
	for _, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		if r.PV.Premiums <= 0 || r.PV.Commissions <= 0 {
			t.Fatalf("%s: PVs %+v", mp.ID, r.PV)
		}
	}

	minCV := assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.03}
	fb := fdaTestBasis(t, 0, 0.05, 0, []float64{0.5}, minCV) // a 50% charge, so the minimum binds
	fb.AccountValue.PremiumType = assumptions.FlexiblePremium
	mp := fdaPoint(24, 2400)
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Monthly, 5, 100
	rebuilt, err := Project(mp, fb, Config{Product: ProductFDA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	g := math.Pow(1.03, 1.0/12)
	v := 0.0
	for m := 0; m < 24; m++ {
		v = (v*math.Sqrt(g) + 0.875*100) * math.Sqrt(g)
	}
	mp.AccountValue.MinimumCashValue = &v
	given, err := Project(mp, fb, Config{Product: ProductFDA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 12; m++ {
		if !near(rebuilt.Flows.CashValue[m], given.Flows.CashValue[m], 1e-9) {
			t.Fatalf("month %d: rebuilt minimum gives %v, given %v", m, rebuilt.Flows.CashValue[m], given.Flows.CashValue[m])
		}
	}
	if rebuilt.Flows.CashValue[0] <= 2400*0.5*1.01 {
		t.Fatalf("the minimum should bind: cash value %v", rebuilt.Flows.CashValue[0])
	}
}

// Reusing one buffer from contract to contract, as a worker does, gives
// exactly the results of a fresh buffer for each.
// With one account, the total shares its arrays; it matches the total added
// up month by month (here with a second account that stays empty).
func TestOneAccountTotal(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.PartialWithdrawal = assumptions.Flat([]float64{0.02})
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := b.For(policyOfPoint(fdaPoint(30, 5000)))
	one, _ := fdaBases(pb.AccountValue, nil, pb.MaturityAge, DefaultCashFlowTiming)
	two := one
	two.Accounts = append([]Account{}, one.Accounts...)
	two.Accounts = append(two.Accounts, Account{Name: "empty", Kind: FixedAccount, Crediting: FixedRate{ByPolicyYear: []float64{0.03}}})
	c := AccountValueContract{ModelPoint: fdaPoint(30, 5000), AccountValues: map[string]float64{fdaAccount: 5000}, DBOption: DBLevel}
	r1, err := e.ProjectAccountValue(c, one)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := e.ProjectAccountValue(c, two)
	if err != nil {
		t.Fatal(err)
	}
	t1, t2 := columnsOf(accountCols, &r1.Flows.Total), columnsOf(accountCols, &r2.Flows.Total)
	for i := range t1 {
		for m := range t1[i] {
			if t1[i][m] != t2[i][m] {
				t.Fatalf("total column %d month %d: %v with one account, %v added up", i, m, t1[i][m], t2[i][m])
			}
		}
	}
	if r1.Flows.Total.Name != "total" || r1.Flows.Total.CreditedRate[5] != 0 || r1.Flows.Accounts[0].CreditedRate[5] != 0.04 || r1.EndAV != r2.EndAV {
		t.Fatalf("total %q, credited %v / %v, end AV %v / %v", r1.Flows.Total.Name, r1.Flows.Total.CreditedRate[5],
			r1.Flows.Accounts[0].CreditedRate[5], r1.EndAV, r2.EndAV)
	}
}

// Both engines take their monthly lapse rates from the lapse module, so a
// skew front-loads a shock the same way for traditional life and an FDA.
func TestLapseSkewInEveryEngine(t *testing.T) {
	w8 := 1 - 0.3*math.Pow(0.98, 11.0/12)
	rates := []float64{0.02, 0.02, 0.02, 0.02, 0.02, 0.02, 0.02, w8, 0.02}
	skew := []float64{0, 0, 0, 0, 0, 0, 0, 0.70 / w8}
	check := func(name string, f CashFlows, dur int) {
		t.Helper()
		for m := 0; m < f.Len(); m++ {
			want := assumptions.Monthly(0.02)
			if dur+m == 84 {
				want = 0.70
			}
			if math.Abs(f.WxMonthly[m]-want) > 1e-15 {
				t.Fatalf("%s month %d (policy month %d): w %v, want %v", name, m, dur+m, f.WxMonthly[m], want)
			}
			if wantLapses := (f.InForce[m] - f.Deaths[m]) * want; math.Abs(f.Lapses[m]-wantLapses) > 1e-9 {
				t.Fatalf("%s month %d: lapses %v, want %v", name, m, f.Lapses[m], wantLapses)
			}
		}
	}
	b := fdaTestBasis(t, 0.01, 0, 0.04, nil, assumptions.AVMinimumCashValue{})
	b.LapseByPolicyYear, b.LapseSkew = assumptions.Flat(rates), assumptions.Flat(skew)
	r, err := Project(fdaPoint(60, 1000), b, Config{Product: ProductFDA, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	check("fda", r.Flows, 60)

	trad := basisWith(flatTable(t, 0.01))
	trad.DiscountRate, trad.LapseByPolicyYear, trad.LapseSkew = 0.05, assumptions.Flat(rates), assumptions.Flat(skew)
	wl := ModelPoint{ID: "wl", IssueAge: 50, Face: 10000, PolicyCount: 10, PremiumMode: Annual, PayYears: 20, ModalPremium: 300, DurationMonths: 60}
	r, err = Project(wl, trad, Config{Product: ProductWholeLife, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	check("whole life", r.Flows, 60)
}

// The surrender charge applies only to the account value above the free
// withdrawal allowance: CV = AV × (1 − SC × (1 − free)).
func TestFDAFreeWithdrawal(t *testing.T) {
	sc := []float64{0.07, 0.06, 0.05}
	for _, free := range []float64{0, 0.10, 1} {
		b := fdaTestBasis(t, 0.01, 0.10, 0, sc, assumptions.AVMinimumCashValue{})
		b.AccountValue.FreeWithdrawal = assumptions.Flat(free)
		r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 48})
		if err != nil {
			t.Fatal(err)
		}
		for m := 0; m < 48; m++ {
			want := 1000 * (1 - assumptions.RepeatingVector(append(sc, 0)).At(m/12+1)*(1-free))
			if !near(r.Flows.CashValue[m], want, 1e-9) {
				t.Fatalf("free %v, month %d: cash value %v, want %v", free, m, r.Flows.CashValue[m], want)
			}
		}
	}
}

// With free_withdrawal_on_full_surrender false, the free amount is a
// partial withdrawal only: 100,000 with a 9% charge and 10% free pays
// 91,900 on a full surrender, and 91,000 without the free amount.
func TestFDAFreeWithdrawalOnFullSurrender(t *testing.T) {
	for _, c := range []struct {
		partialOnly bool
		want        float64
	}{{false, 91900}, {true, 91000}} {
		b := fdaTestBasis(t, 0, 0, 0, []float64{0.09}, assumptions.AVMinimumCashValue{})
		b.AccountValue.FreeWithdrawal = assumptions.Flat(0.10)
		b.AccountValue.FreeWithdrawalPartialOnly = c.partialOnly
		r, err := Project(fdaPoint(6, 100000), b, Config{Product: ProductFDA, HorizonMonths: 6})
		if err != nil {
			t.Fatal(err)
		}
		if !near(r.Flows.CashValue[0], c.want, 1e-9) {
			t.Errorf("partial only %v: cash value %v, want %v", c.partialOnly, r.Flows.CashValue[0], c.want)
		}
	}
}

// Annuitization is a decrement: with no deaths or surrenders, a constant
// annual rate of 12% leaves 10 × 0.88^(n/12) contracts after n months, each
// with the account value accumulated at the credited rate. The account value
// of those that annuitize leaves the rollforward and is paid out as their
// annuitization benefit (AnnuitizationAV, in the net cash flow: SPEC_8 A5);
// no death benefit or surrender is paid.
func TestFDAAnnuitization(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0.04, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.AnnuitizationRate = assumptions.Flat(0.12)
	r, err := Project(fdaPoint(24, 1100), b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	for m := 0; m < 120; m++ {
		n := float64(m + 1)
		want := 10 * math.Pow(0.88, n/12) * 1100 * math.Pow(1.04, n/12)
		if !near(f.AccountValue[m], want, 1e-9) {
			t.Fatalf("month %d: account value %v, want %v", m, f.AccountValue[m], want)
		}
		if f.Deaths[m] != 0 || f.Surrenders[m] != 0 || f.DeathBenefits[m] != 0 {
			t.Fatalf("month %d: annuitization paid something", m)
		}
		// the month's annuitizations at τ take that month's account value
		lives := 10 * math.Pow(0.88, float64(m)/12)
		if want := lives * (1 - math.Pow(0.88, 1.0/12)); !near(f.Annuitizations[m], want, 1e-9) {
			t.Fatalf("month %d: annuitizations %v, want %v", m, f.Annuitizations[m], want)
		}
		if f.AnnuitizationAV[m] <= 0 {
			t.Fatalf("month %d: no annuitization account value", m)
		}
	}
}

// Published examples, through the engine on in-memory bases. The sources
// are those of the FDA illustration review (specs/fda_review_fixes.md, its
// benchmark table): a 5-year MYGA illustration; the surrender charge on the
// amount above a 10% free withdrawal; an in-force contract part-way
// through its guarantee; the standard nonforfeiture law minimum (87.5% of
// premium at 1%); and a published MVA example (the Interstate Compact's
// ordering: the free amount, then the MVA and the charge on the rest). Cash
// flows are at the start of the month (τ = 0), so each point falls on a
// month or an anniversary exactly; no deaths or lapses.
func TestFDAPublishedExamples(t *testing.T) {
	zero := 0.0
	cfg := Config{Product: ProductFDA, HorizonMonths: 72, CashFlowTiming: &zero}
	basis := func(guarantee int, first, renewal float64, sc []float64, minCV assumptions.AVMinimumCashValue) *assumptions.Basis {
		b := fdaTestBasis(t, 0, 0, 0, sc, minCV)
		b.AccountValue.FreeWithdrawal = assumptions.Flat(0.10)
		b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: guarantee,
			Stub: scenarios.RateSource{Rate: first, Scalar: 1}, Issue: scenarios.RateSource{Rate: first, Scalar: 1}, Renewal: scenarios.RateSource{Rate: renewal, Scalar: 1}})
		return b
	}
	contract := func(dur int, premium, av float64) ModelPoint {
		return ModelPoint{ID: "fda", IssueAge: 60, PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: premium, DurationMonths: dur,
			AccountValue: AccountValueTerms{Value: av}}
	}
	project := func(name string, mp ModelPoint, b *assumptions.Basis) CashFlows {
		t.Helper()
		r, err := Project(mp, b, cfg)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return r.Flows
	}
	cents := func(x float64) float64 { return math.Round(x*100) / 100 }

	// A 5-year MYGA: 100,000 at 5.25% guaranteed for 5 years is 105,250 at
	// the end of year 1 and 129,154.79 at the end of year 5; the renewal rate
	// from month 61, and no surrender charge after year 5.
	sc5 := []float64{0.07, 0.06, 0.05, 0.04, 0.03}
	f := project("MYGA", contract(0, 100000, 0), basis(60, 0.0525, 0.03, sc5, assumptions.AVMinimumCashValue{}))
	if got := cents(f.AccountValue[11]); got != 105250 {
		t.Errorf("MYGA: account value at year 1 %v, want 105,250", got)
	}
	if got := cents(f.AccountValue[59]); got != 129154.79 {
		t.Errorf("MYGA: account value at year 5 %v, want 129,154.79", got)
	}
	if f.CreditedRate[59] != 0.0525 || f.CreditedRate[60] != 0.03 {
		t.Errorf("MYGA: credited rate in months 60 and 61 %v, %v, want 5.25%% then the renewal 3%%", f.CreditedRate[59], f.CreditedRate[60])
	}
	if !near(f.CashValue[59], f.AccountValue[58]*(1-0.03*0.9), 1e-9) || !near(f.CashValue[60], f.AccountValue[59], 1e-9) {
		t.Errorf("MYGA: cash value in months 60 and 61 %v, %v: a 3%% charge in year 5, none after", f.CashValue[59], f.CashValue[60])
	}

	// A 9% charge on the 90% above the free amount: 100,000 pays 91,900.
	f = project("free", contract(6, 100000, 100000), basis(12, 0, 0, []float64{0.09}, assumptions.AVMinimumCashValue{}))
	if got := cents(f.CashValue[0]); got != 91900 {
		t.Errorf("free withdrawal: cash value %v, want 91,900", got)
	}

	// An in-force contract 30 months into a 60-month guarantee at 5%: the
	// rate holds to month 30 of the projection, and the year-3 charge of 7%
	// on 110,000 pays 103,070.
	f = project("in force", contract(30, 100000, 110000), basis(60, 0.05, 0.03, []float64{0.09, 0.08, 0.07, 0.06, 0.05}, assumptions.AVMinimumCashValue{}))
	if got := cents(f.CashValue[0]); got != 103070 {
		t.Errorf("in force: cash value %v, want 103,070", got)
	}
	if f.CreditedRate[29] != 0.05 || f.CreditedRate[30] != 0.03 {
		t.Errorf("in force: credited rate in months 30 and 31 %v, %v, want 5%% then the renewal", f.CreditedRate[29], f.CreditedRate[30])
	}

	// The SNFL minimum, 87.5% of the premium at 1%: 88,375 at the first
	// anniversary, above the account value less a 15% charge (86,500).
	f = project("SNFL", contract(0, 100000, 0), basis(12, 0, 0, []float64{0.15, 0.15}, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01}))
	if got := cents(f.CashValue[12]); got != 88375 {
		t.Errorf("SNFL minimum: cash value at the first anniversary %v, want 88,375", got)
	}

	// The published MVA example: AV 111,617, starting rate 0.17% (the guarantee period's
	// credited rate), market rate 0.75%, 12 months left in the MVA period, a
	// 7% charge and 10% free: 104,007.
	b := basis(60, 0, 0, []float64{0.09, 0.09, 0.08, 0.08, 0.07}, assumptions.AVMinimumCashValue{})
	b.AccountValue.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: 60, Market: scenarios.RateSource{Rate: 0.0075, Scalar: 1}})
	mp := contract(48, 100000, 111617)
	ref := 0.0017
	mp.AccountValue.CreditedRate = &ref
	f = project("published MVA", mp, b)
	if got := math.Round(f.CashValue[0]); got != 104007 {
		t.Errorf("published MVA: cash value %v, want 104,007", f.CashValue[0])
	}
}

// A reported FDA test: hold_stub keeps a policy's in-force 4.5% from month
// 1 to year 20; without it the policy moves to the renewal rate after its
// first period.
func TestFDAHoldStub(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0.03, nil, assumptions.AVMinimumCashValue{})
	cr := assumptions.AVCrediting{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.03}, Issue: scenarios.RateSource{Rate: 0.03}, Renewal: scenarios.RateSource{Rate: 0.025}, Floor: 0.01}
	cur := 0.045
	mp := fdaPoint(5, 1000)
	mp.AccountValue.CreditedRate = &cur
	for _, hold := range []bool{false, true} {
		cr.HoldStub = hold
		b.AccountValue.Crediting = assumptions.Flat(cr)
		r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 240})
		if err != nil {
			t.Fatal(err)
		}
		c := r.Flows.CreditedRate
		want := 0.025
		if hold {
			want = 0.045
		}
		if c[0] != 0.045 || c[6] != 0.045 || c[7] != want || c[239] != want {
			t.Errorf("hold_stub %v: credited %v in month 1, %v in month 8, %v in year 20; want 0.045, then %v", hold, c[0], c[7], c[239], want)
		}
	}
}

// A basis without crediting.issue gives a new contract (issued at the
// valuation date, duration 0, as a new business cell is) the renewal rate in
// its first period; one with neither issue nor renewal is refused.
func TestFDAIssueRateDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "basis.yaml")
	var table strings.Builder
	table.WriteString(selectTestHeader)
	for a := 0; a <= 120; a++ {
		addSelectTestRates(&table, a, "0", "0")
	}
	if err := os.WriteFile(filepath.Join(dir, "q.csv"), []byte(table.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(crediting string) *assumptions.Basis {
		t.Helper()
		yml := "basis_name: t\ndiscount_rate: 0.04\nmortality:\n  table: q.csv\n  scalar: 1\nexpenses: {per_policy_annual: 0, pct_of_premium: 0, inflation: 0, acquisition: {per_policy: 0, per_1000_face: 0, pct_of_first_year_premium: 0}}\ncommissions: {upfront_pct_of_premium: 0, trail_pct_of_premium_by_policy_year: []}" + "\nlapse:\n  rates_by_policy_year: []\naccount_value:\n  crediting: " + crediting +
			"\n  contract:\n    surrender_charge_by_policy_year: []\n"
		if err := os.WriteFile(path, []byte(yml), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := write("{guarantee_months: 12, stub: {rate: 0.05}, renewal: {rate: 0.03}, floor: 0.01}")
	r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	if c := r.Flows.CreditedRate; c[0] != 0.03 || c[12] != 0.03 {
		t.Errorf("new contract credited %v in month 1, %v in year 2; want the renewal rate 0.03", c[0], c[12])
	}
	b = write("{guarantee_months: 12, stub: {rate: 0.05}, hold_stub: true, floor: 0.01}")
	if _, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 24}); err == nil || !strings.Contains(err.Error(), "fda: ") || !strings.Contains(err.Error(), "crediting.issue") {
		t.Errorf("held stub, no issue or renewal: %v", err)
	}
}
