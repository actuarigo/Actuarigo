package projection

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ulCOITable is a COI table per 1,000 with a 2-year select period: 2 in
// year 1, 3 in year 2, then 5 + (attained age − 40) / 10 ultimate.
func ulCOITable(t *testing.T) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := 0; a <= 110; a++ {
		ult := 5 + float64(a+2-40)/10
		addSelectTestRates(&sb, a, "2", "3", strconv.FormatFloat(math.Max(ult, 0), 'g', -1, 64))
	}
	tbl, err := assumptions.ReadCOITableCSV("coi", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// ulSCTable is a surrender charge of 30, 20 and 10 per 1,000 in policy
// years 1 to 3, for issue ages 0 to 99.
func ulSCTable(t *testing.T) *assumptions.SurrenderChargeTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("issue_age,policy_year,rate\n")
	for a := 0; a <= 99; a++ {
		for y, x := range []string{"30", "20", "10"} {
			sb.WriteString(strconv.Itoa(a) + "," + strconv.Itoa(y+1) + "," + x + "\n")
		}
	}
	p := t.TempDir() + "/sc.csv"
	writeFile(t, p, sb.String())
	tbl, err := assumptions.LoadSurrenderChargeCSV(p)
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ulTestBasis is a UL basis on a flat q and lapse rate, crediting 4%, with
// a 6% premium load, a 10 a month policy fee, 0.08 per 1,000 of face a month
// in year 1, the GPT corridor, and commissions of 90% to target and 3% on
// the excess in year 1 (5% to target after).
func ulTestBasis(t *testing.T, q, w float64) *assumptions.Basis {
	b := basisWith(flatTable(t, q))
	b.DiscountRate = 0.04
	if w > 0 {
		b.LapseByPolicyYear = assumptions.Flat([]float64{w})
	}
	src := scenarios.RateSource{Rate: 0.04, Scalar: 1}
	b.UniversalLife = &assumptions.UniversalLife{Scenario: 1,
		Crediting:            assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: src, Issue: src, Renewal: src}),
		COITable:             assumptions.Flat(ulCOITable(t)),
		COIScalar:            assumptions.Flat(1.0),
		PremiumLoad:          assumptions.Flat([]float64{0.06}),
		PolicyFeeMonthly:     assumptions.Flat(10.0),
		Per1000FaceMonthly:   assumptions.Flat([]float64{0.08, 0}),
		SurrenderCharge:      assumptions.Flat(ulSCTable(t)),
		PremiumPersistency:   assumptions.Flat([]float64{1}),
		Corridor:             assumptions.Corridor{Kind: assumptions.CorridorGPT},
		CommissionUpToTarget: assumptions.Flat([]float64{0.9, 0.05}),
		CommissionExcess:     assumptions.Flat([]float64{0.03}),
	}
	return b
}

func ulPoint(dur int, av float64) ModelPoint {
	return ModelPoint{ID: "ul", IssueAge: 45, PolicyCount: 10, Face: 100000, PremiumMode: Annual, PayYears: 55, ModalPremium: 1200,
		DurationMonths: dur, AccountValue: AccountValueTerms{Value: av}, UniversalLife: UniversalLifeTerms{DBOption: DBLevel, TargetPremium: 1000}}
}

func projectUL(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The first month of a new policy, by hand: the premium less its load goes
// in at the monthiversary, less the policy fee, the per-1,000 charge and COI
// on a NAR of the whole face (no account value at the start of the month, no
// NAR discount), at the select rate for (45, year 1); what is left is
// credited a whole month's interest.
func TestULOneMonth(t *testing.T) {
	r := projectUL(t, ulPoint(0, 0), ulTestBasis(t, 0, 0), 24)
	f := r.Flows
	coi := 100000 * 2.0 / 1000 / 12
	avTau := 1200*(1-0.06) - 10 - 100000*0.08/1000 - coi
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"premiums", f.Premiums[0], 12000},
		{"premium loads", f.FrontEndLoads[0], 720},
		{"COI", f.COICharges[0], 10 * coi},
		{"policy fees", f.PolicyFees[0], 100},
		{"per 1,000 charges", f.Per1000Charges[0], 80},
		{"NAR", f.NetAmountAtRisk[0], 100000},
		{"account value", f.AccountValue[0], 10 * avTau * math.Pow(1.04, 1.0/12)},
		{"cash value", f.CashValue[0], 0}, // the 30 per 1,000 charge is above the account value
		{"death benefit", f.DeathBenefit[0], 100000},
		{"commissions", f.CommissionsUpfront[0], 10 * (1000*0.9 + 200*0.03)},
		{"year 2 commissions", f.CommissionsTrail[12], 10 * (1000*0.05 + 200*0.03)},
		{"year 2 per 1,000", f.Per1000Charges[12], 0},
		{"year 2 COI rate", f.COICharges[12] / (10 * f.NetAmountAtRisk[12] / 1000 / 12), 3},
		{"end of year 2 COI rate", f.COICharges[23] / (10 * f.NetAmountAtRisk[24-1] / 1000 / 12), 3},
	} {
		if !near(c.got, c.want, 1e-9*math.Max(1, math.Abs(c.want))) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if f.CorridorBinding[0] != 0 || !f.PremiumDue[0] || f.PremiumDue[1] || !f.PremiumDue[12] {
		t.Fatalf("corridor binding %v, premium due %v %v %v", f.CorridorBinding[0], f.PremiumDue[0], f.PremiumDue[1], f.PremiumDue[12])
	}
	// The ultimate rate from year 3: attained age 47 → 5 + 7/10.
	r = projectUL(t, ulPoint(24, 5000), ulTestBasis(t, 0, 0), 1)
	if got := r.Flows.COICharges[0] / (10 * r.Flows.NetAmountAtRisk[0] / 1000 / 12); !near(got, 5.7, 1e-12) {
		t.Fatalf("year 3 COI rate %v, want 5.7", got)
	}
}

// Every month: the account value rolls forward from its components, the
// policies in force from the decrements, and PVNet adds up.
func TestULIdentities(t *testing.T) {
	b := ulTestBasis(t, 0.01, 0.05)
	b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0, 0.02})
	b.UniversalLife.PctOfAVAnnual = assumptions.Flat(0.005)
	b.UniversalLife.MaturityAge = assumptions.Flat(60.0)
	r := projectUL(t, ulPoint(30, 4000), b, 240)
	f := r.Flows
	if r.Summary.PV.Surrenders == 0 {
		t.Fatal("no surrenders")
	}
	pv := 0.0
	for m := 0; m < f.Len(); m++ {
		if m+1 < f.Len() {
			if want := f.InForce[m] - f.Deaths[m] - f.Lapses[m] - f.Expiries[m] - f.MaturityCount[m]; !near(f.InForce[m+1], want, 1e-9) {
				t.Fatalf("month %d: in force %v, want %v", m+1, f.InForce[m+1], want)
			}
		}
		pv += f.PVNet(m)
	}
	if want := r.PV.Premiums - r.PV.Total(); !near(pv, want, 1e-6) {
		t.Fatalf("sum of PVNet %v, PV premiums less outgo %v", pv, want)
	}
}

// Premium persistency pays a share of each planned premium, and premiums
// stop at the anniversary at the stop age.
func TestULPremiumPersistencyAndStop(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{1, 0.5})
	b.UniversalLife.PremiumStopAge = assumptions.Flat(48.0)
	f := projectUL(t, ulPoint(0, 0), b, 60).Flows
	for _, c := range []struct {
		m    int
		want float64
	}{{0, 12000}, {12, 6000}, {24, 6000}, {36, 0}, {48, 0}} {
		if f.Premiums[c.m] != c.want {
			t.Errorf("month %d: premiums %v, want %v", c.m, f.Premiums[c.m], c.want)
		}
	}
	if f.PremiumDue[36] || !f.PremiumDue[24] {
		t.Fatal("premiums should stop at age 48")
	}
	if want := 6000 * 0.06; f.FrontEndLoads[12] != want {
		t.Fatalf("load on the premium paid %v, want %v", f.FrontEndLoads[12], want)
	}
}

// Commissions split at the target premium count the premiums already paid
// in the policy year in progress at the projection start.
func TestULCommissionSplitMidYear(t *testing.T) {
	mp := ulPoint(5, 1000)
	mp.PremiumMode, mp.ModalPremium = Monthly, 100
	f := projectUL(t, mp, ulTestBasis(t, 0, 0), 8).Flows
	for m, want := range []float64{90, 90, 90, 90, 90, 3, 3, 5} { // 500 paid before; target 1,000
		if got := f.Commissions[m] / 10; !near(got, want, 1e-9) {
			t.Errorf("month %d: commission per policy %v, want %v", m, got, want)
		}
	}
}

// Option B pays the face plus the account value, so its NAR is the face;
// option A's is the face less the account value.
func TestULOptions(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	mp := ulPoint(36, 20000)
	a := projectUL(t, mp, b, 1).Flows
	mp.UniversalLife.DBOption = DBIncreasing
	bb := projectUL(t, mp, b, 1).Flows
	if a.NetAmountAtRisk[0] != 80000 || bb.NetAmountAtRisk[0] != 100000 {
		t.Fatalf("NAR: option A %v, option B %v", a.NetAmountAtRisk[0], bb.NetAmountAtRisk[0])
	}
	avTau := bb.AccountValue[0] / 10 / math.Pow(1.04, 0.5/12)
	if !near(bb.DeathBenefit[0], 100000+avTau, 1e-6) {
		t.Fatalf("option B death benefit %v, want %v", bb.DeathBenefit[0], 100000+avTau)
	}
	mp.UniversalLife.DBOption = DBReturnOfPremium
	if _, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 1}); err == nil || !strings.Contains(err.Error(), "option C is not yet supported") {
		t.Fatalf("option C: %v", err)
	}
}

// With an account value well above the face at an old age, the corridor
// sets the death benefit and the NAR.
func TestULCorridorBinding(t *testing.T) {
	mp := ulPoint(0, 0)
	mp.IssueAge, mp.DurationMonths, mp.Face, mp.AccountValue.Value = 80, 120, 10000, 100000
	f := projectUL(t, mp, ulTestBasis(t, 0, 0), 1).Flows
	corridor := GPTCorridor().Rates[90] // 1.05
	avTau := f.AccountValue[0] / 10 / math.Pow(1.04, 0.5/12)
	if f.CorridorBinding[0] != 1 || !near(f.DeathBenefit[0], corridor*avTau, 1e-6) || !near(f.NetAmountAtRisk[0], corridor*100000-100000, 1e-6) {
		t.Fatalf("binding %v, death benefit %v (want %v), NAR %v", f.CorridorBinding[0], f.DeathBenefit[0], corridor*avTau, f.NetAmountAtRisk[0])
	}
}

// Under option A partial withdrawals reduce the face dollar for dollar;
// under B they do not.
func TestULWithdrawalsReduceFace(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.12})
	mp := ulPoint(36, 50000)
	f := projectUL(t, mp, b, 2).Flows
	if want := 100000 - 50000*0.01; !near(f.Face[1], want, 1e-9) || f.PartialWithdrawals[0] != 10*500 {
		t.Fatalf("option A face %v, want %v (withdrawals %v)", f.Face[1], want, f.PartialWithdrawals[0])
	}
	mp.UniversalLife.DBOption = DBIncreasing
	if f := projectUL(t, mp, b, 2).Flows; f.Face[1] != 100000 {
		t.Fatalf("option B face %v, want 100000", f.Face[1])
	}
}

// A policy whose charges exhaust its account value lapses with nothing
// paid.
func TestULExhaustion(t *testing.T) {
	mp := ulPoint(36, 200)
	mp.ModalPremium = 0
	f := projectUL(t, mp, ulTestBasis(t, 0, 0), 24).Flows
	gone := -1
	for m := 0; m < f.Len(); m++ {
		if f.Lapses[m] > 0 {
			gone = m
			break
		}
	}
	if gone < 0 || f.Lapses[gone] != 10 || f.Surrenders[gone] != 0 || f.AccountValue[gone] != 0 || f.InForce[gone+1] != 0 {
		t.Fatalf("lapse month %d: lapses %v, surrenders %v, AV %v", gone, f.Lapses[gone], f.Surrenders[gone], f.AccountValue[gone])
	}
}

// At the maturity age the contracts left are paid their account value and
// leave; a contract already past it is an error. The default maturity age
// is the one after the COI table's last.
func TestULMaturity(t *testing.T) {
	b := ulTestBasis(t, 0.01, 0)
	b.UniversalLife.MaturityAge = assumptions.Flat(50.0)
	f := projectUL(t, ulPoint(0, 0), b, 72).Flows
	m := 59 // the last month before the anniversary at 50
	stay := f.InForce[m] - f.Deaths[m]
	if !near(f.MaturityCount[m], stay, 1e-9) || f.Expiries[m] != 0 || f.Maturities[m] <= 0 || f.InForce[m+1] != 0 || f.AccountValue[m] != 0 {
		t.Fatalf("month %d: maturing %v (want %v), expiries %v, maturities %v, next in force %v", m, f.MaturityCount[m], stay, f.Expiries[m], f.Maturities[m], f.InForce[m+1])
	}
	if !near(f.Surrenders[m], f.Maturities[m], 1e-9) { // no lapses or withdrawals
		t.Fatalf("surrenders %v should be the maturity value %v", f.Surrenders[m], f.Maturities[m])
	}
	if _, err := Project(ulPoint(60, 100), b, Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "at or past the maturity age 50") {
		t.Fatalf("past maturity: %v", err)
	}
	pb, _ := b.For(policyOfPoint(ulPoint(0, 0)))
	if got := pb.UniversalLife.MaturityAge(); got != 50 {
		t.Fatalf("set maturity age %d", got)
	}
	b.UniversalLife.MaturityAge = assumptions.Flat(0.0)
	pb, _ = b.For(policyOfPoint(ulPoint(0, 0)))
	if got := pb.UniversalLife.MaturityAge(); got != 113 { // last age 0 + 2 + 110
		t.Fatalf("default maturity age %d, want 113", got)
	}
}

// The cash value is the account value less the surrender charge per 1,000
// of the surrender charge face, never below 0, and the full account value
// after the charge period.
func TestULSurrenderCharge(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	mp := ulPoint(12, 10000)
	scFace := 50000.0
	mp.UniversalLife.SurrenderChargeFace = &scFace
	f := projectUL(t, mp, b, 36).Flows
	for m := 0; m < 36; m++ {
		// The contract's value after the monthiversary's premium and
		// deductions, grown to τ (0.5), where surrenders take it.
		avTau := (f.AccountValueBOM[m]/10 + f.Premiums[m]/10*(1-0.06) - (f.PolicyFees[m]+f.Per1000Charges[m]+f.COICharges[m])/10) * math.Pow(1.04, 0.5/12)
		rate := []float64{20, 10, 0}[m/12]
		if want := math.Max(avTau-rate*scFace/1000, 0); !near(f.CashValue[m], want, 1e-6) {
			t.Fatalf("month %d: cash value %v, want %v", m, f.CashValue[m], want)
		}
	}
	mp.IssueAge = 100 // no row in the table
	if _, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "no row for issue age 100") {
		t.Fatalf("issue age outside the table: %v", err)
	}
}

func TestULRejectsSinglePremium(t *testing.T) {
	mp := ulPoint(0, 0)
	mp.PremiumMode, mp.PayYears = Single, 1
	if _, err := Project(mp, ulTestBasis(t, 0, 0), Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "planned premium by a mode") {
		t.Fatalf("single premium: %v", err)
	}
}

// zeroLoans is a loan model that never lends.
type zeroLoans struct{}

func (zeroLoans) Available(_ int, av float64) float64       { return av }
func (zeroLoans) Gross(_ int, av float64) float64           { return av }
func (zeroLoans) Utilisation(int, float64, float64) float64 { return 0 }
func (zeroLoans) ChargedRate(int) float64                   { return 0.08 }
func (zeroLoans) CreditedRate(int) float64                  { return 0.06 }
func (zeroLoans) Repayment(int, float64) float64            { return 0 }
func (zeroLoans) OverloanLapse() bool                       { return false }

// fixedLoan lends 1,000 per policy in policy month 40 and never repays.
type fixedLoan struct{ zeroLoans }

func (fixedLoan) Utilisation(m int, _, _ float64) float64 {
	if m == 40 {
		return 1000
	}
	return 0
}

// With no loan model (nil, the default) or one that never lends, the
// projection is the same; with no collateral account, a loan model's
// balance accrues at its charged rate and the account value is unchanged
// (the loan is settled beside the gross benefits: TestULPolicyLoans).
func TestULLoanHook(t *testing.T) {
	b := ulTestBasis(t, 0.01, 0.05)
	e, err := NewEngine(b, Config{Product: ProductUL, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	mp := ulPoint(36, 20000)
	pb, _ := b.For(mp.Policy())
	if mp.Premium, err = ulPremium(pb.UniversalLife, &mp); err != nil {
		t.Fatal(err)
	}
	avb, _ := ulBases(pb.UniversalLife, &mp, DefaultCashFlowTiming)
	c := AccountValueContract{ModelPoint: mp, AccountValues: map[string]float64{ulAccount: 20000}, DBOption: DBLevel}
	base, err := e.ProjectAccountValue(c, avb)
	if err != nil {
		t.Fatal(err)
	}
	for _, loans := range []LoanModel{zeroLoans{}, fixedLoan{}} {
		avb.Loans = loans
		r, err := e.ProjectAccountValue(c, avb)
		if err != nil {
			t.Fatal(err)
		}
		if !reflectEqual(r.Flows.Total.AVEnd, base.Flows.Total.AVEnd) || !reflectEqual(r.Flows.DeathBenefits, base.Flows.DeathBenefits) ||
			r.PV != base.PV || r.EndInForce != base.EndInForce {
			t.Fatalf("%T changed the projection", loans)
		}
	}
	for _, x := range [][]float64{base.Flows.NewLoans, base.Flows.LoanBalance, base.Flows.LoanInterestCharged} {
		for _, v := range x {
			if v != 0 {
				t.Fatal("no loan model, but loan flows")
			}
		}
	}
	avb.Loans = fixedLoan{}
	r, _ := e.ProjectAccountValue(c, avb)
	f := r.Flows
	if f.NewLoans[4] != 1000*f.InForce[4] {
		t.Fatalf("new loans %v", f.NewLoans[4])
	}
	stay := func(m int) float64 { return f.InForce[m+1] }
	if got, want := f.LoanBalance[5]/stay(5), 1000*math.Pow(1.08, 2.0/12); !near(got, want, 1e-9) { // lent at the monthiversary of month 5
		t.Fatalf("balance per policy %v, want %v", got, want)
	}
}

func reflectEqual(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Hook: with no secondary guarantee (nil, as every loaded basis has) a UL
// policy has one account and no guarantee, and lapses when its account
// value runs out; with one, its shadow account keeps it in force.
func TestULSecondaryGuaranteeHook(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	mp := ulPoint(36, 200)
	mp.ModalPremium = 50
	pb, _ := b.For(mp.Policy())
	avb, _ := ulBases(pb.UniversalLife, &mp, DefaultCashFlowTiming)
	if len(avb.Accounts) != 1 || avb.Guarantee != nil {
		t.Fatalf("accounts %d, guarantee %v", len(avb.Accounts), avb.Guarantee)
	}
	without := projectUL(t, mp, b, 24).Flows
	if without.InForce[23] != 0 {
		t.Fatal("without a guarantee the policy should lapse")
	}
	b.UniversalLife.SecondaryGuarantees = []assumptions.SecondaryGuarantee{{Name: "sg", Kind: assumptions.SGShadowAccount, Lifetime: true, CatchUp: true,
		CreditedRate: assumptions.Flat(assumptions.SGRate{ByPolicyYear: []float64{0.04}}), COIByAge: assumptions.Flat(assumptions.AgeRates{Rates: make([]float64, 121)})}}
	with := projectUL(t, mp, b, 24).Flows
	if with.InForce[23] != 10 || with.Lapses[23] != 0 {
		t.Fatalf("with a guarantee: in force %v, lapses %v", with.InForce[23], with.Lapses[23])
	}
}

// Hook: option C is rejected for UL (TestCheckProductUL, TestULOptions),
// and the account value module's return of premium option is unchanged.
func TestULOptionCEnginePath(t *testing.T) {
	e := avEngine(t, 0, 0)
	c := avContract()
	c.DBOption = DBReturnOfPremium
	if _, err := e.ProjectAccountValue(c, avBasis()); err != nil {
		t.Fatalf("return of premium in the account value module: %v", err)
	}
}

// The secondary guarantee in-force fields, read with the ULSG layout.
func TestReadSecondaryGuaranteeFields(t *testing.T) {
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_ulsg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	head := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,target_premium,surrender_charge_face,uw_class,smoker,cohort," +
		"sg_status,shadow_account_value,sg_premiums_paid,sg_minimum_due,sg_specified_premium,premium_pattern\n"
	row := "A,UL,M,45,2020-01-15,100000,1,annual,55,1200,5000,,A,1000,,,,,"
	mps, err := ReadInforce(strings.NewReader(head+row+"lost,100||-5,2400,1800|900,3000,minimum\n"+"B"+row[1:]+",,,,,\n"), l, ProductUL)
	if err != nil {
		t.Fatal(err)
	}
	a, b := mps[0].UniversalLife, mps[1].UniversalLife
	if a.SGStatus != SGLost || a.PremiumPattern != PayMinimum || len(a.ShadowAccountValues) != 3 || *a.ShadowAccountValues[0] != 100 ||
		a.ShadowAccountValues[1] != nil || *a.ShadowAccountValues[2] != -5 || len(a.SGPremiumsPaid) != 1 || *a.SGPremiumsPaid[0] != 2400 ||
		len(a.SGMinimumDue) != 2 || *a.SGSpecifiedPremium != 3000 || !a.HasSecondaryGuaranteeFields() {
		t.Fatalf("record A: %+v", a)
	}
	if b.HasSecondaryGuaranteeFields() {
		t.Fatalf("record B has blank fields: %+v", b)
	}
	for bad, want := range map[string]string{"x,,,,,": "sg_status", ",1|a,,,,": "must be a list of numbers separated by |", ",,,,,maximum": "premium_pattern", ",,,,-1,": "sg_specified_premium"} {
		if _, err := ReadInforce(strings.NewReader(head+row+bad+"\n"), l, ProductUL); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", bad, err, want)
		}
	}
	// A line with no secondary guarantees takes none of them.
	b0 := ulTestBasis(t, 0, 0)
	mp := ulPoint(0, 0)
	mp.UniversalLife.PremiumPattern = PayMinimum
	if _, err := Project(mp, b0, Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "has none") {
		t.Fatalf("error %v", err)
	}
	// Another product does not take them.
	if err := (&ModelPoint{ID: "x", UniversalLife: UniversalLifeTerms{SGStatus: SGLost}}).CheckProduct(ProductFDA); err == nil || !strings.Contains(err.Error(), "sg_status") {
		t.Fatalf("FDA: %v", err)
	}
}
