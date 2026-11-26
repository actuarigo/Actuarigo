package projection

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_40d: whole life, participating and nonforfeiture fixes. The worked
// example's participating line (testdata/wl_par_example, a frozen copy of
// the old whole life document's worked example) is 20-pay whole life
// maturing at 100.

// exampleCell reads the worked example's PAR_PUA record, at duration 0, and an engine on its par basis (edit, when given, changes the basis
// first) for months of projection.
func exampleCell(t *testing.T, months int, edit func(*assumptions.Basis)) (*Engine, ModelPoint, *assumptions.Basis) {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/wl_par_example/par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(b)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: months, ValuationDate: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout("../testdata/wl_par_example/layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../testdata/wl_par_example/inforce_par_pua.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, ProductWholeLife)
	if err != nil || len(mps) != 1 {
		t.Fatalf("records %v: %v", len(mps), err)
	}
	// At duration 0, undated: issued on the valuation date, the record is
	// in force with its first policy month paid.
	mps[0].IssueDate, mps[0].DurationMonths = time.Time{}, 0
	return e, mps[0], b
}

// WL E5: the PUA cash value per 1 of PUA face rises linearly within policy
// year 3 between the rates at attained ages 37 and 38, and a lapse in
// policy month 30 is paid the value interpolated at τ; at the anniversaries
// the rate is the table's.
func TestWLE5PUACashValueWithinTheYear(t *testing.T) {
	e, mp, b := exampleCell(t, 60, nil)
	c := project(t, e, mp).Flows
	p := c.Par
	rates := b.Dividends.PUACashValueRate.Values()[0]
	r := func(age int) float64 {
		v, err := rates.Rate(age)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	at := func(s int) float64 { return float64(12-s%12)/12*r(35+s/12) + float64(s%12)/12*r(35+s/12+1) }
	face := p.PUAFace[24] / c.InForce[24] // bought at the end of year 2, held through year 3
	if !(face > 0) {
		t.Fatal("test setup: no PUAs in year 3")
	}
	for m := 24; m < 36; m++ { // policy months 25 to 36
		s := m + 1 // months from issue at the month-end
		want := face * at(s)
		if m == 35 {
			want = (face + p.PUAPurchased[35]/(c.InForce[35]-c.Deaths[35]-c.Lapses[35])) * r(38) // the anniversary, after its purchase
		}
		if !relNear(p.PUACashValue[m], want, 1e-12) {
			t.Fatalf("policy month %d: PUA cash value %v, want %v", m+1, p.PUACashValue[m], want)
		}
	}
	if want := c.Lapses[29] * face * (0.5*at(29) + 0.5*at(30)); !relNear(p.PUASurrenders[29], want, 1e-12) || want <= c.Lapses[29]*face*r(37) {
		t.Errorf("policy month 30: PUA surrenders %v, want %v", p.PUASurrenders[29], want)
	}
	if got := p.PUACashValue[23] / (p.PUAFace[24] / c.InForce[24]); !relNear(got, r(37), 1e-12) {
		t.Errorf("anniversary at 37: rate %v, want the table's %v", got, r(37))
	}
}

// WL B12 and B1: a PUA purchase table ending at 99 serves a policy maturing
// at 100 (its maturity anniversary's dividend is paid in cash), also with a
// horizon past maturity; a purchase table ending at 98 does not.
func TestWLB12PurchaseTableToTheLastAnniversary(t *testing.T) {
	cut := func(last int) func(*assumptions.Basis) {
		return func(b *assumptions.Basis) {
			r := *b.Dividends.PUAPurchaseRate.Values()[0]
			r.Rates = r.Rates[:last-r.StartAge+1]
			b.Dividends.PUAPurchaseRate = assumptions.Flat(&r)
			cv := *b.Dividends.PUACashValueRate.Values()[0] // the cash value table keeps its ages
			b.Dividends.PUACashValueRate = assumptions.Flat(&cv)
		}
	}
	for _, months := range []int{65 * 12, 70 * 12} {
		e, mp, _ := exampleCell(t, months, cut(99))
		r, err := e.Project(mp)
		if err != nil {
			t.Fatalf("%d months: %v", months, err)
		}
		c := r.Flows
		if c.MaturityCount[65*12-1] <= 0 {
			t.Fatalf("%d months: no maturity at 100", months)
		}
		if p := c.Par; p.DividendsCash[65*12-1] != p.Dividends[65*12-1] || p.Dividends[65*12-1] <= 0 {
			t.Errorf("%d months: maturity dividend %v, paid in cash %v", months, p.Dividends[65*12-1], p.DividendsCash[65*12-1])
		}
	}
	e, mp, _ := exampleCell(t, 65*12, cut(98))
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "PUA purchase rate table") || !strings.Contains(err.Error(), "no attained age 99") {
		t.Errorf("a table ending at 98: error %v, want attained age 99 named", err)
	}
}

// WL B9: under premium reduction, a policy year whose premium scale is 0
// has no premium to reduce: with premium_reduction_without_premiums cash,
// the dividend at the end of policy year 2 (the year 3 premium scaled to 0)
// is paid in cash at the anniversary, and nothing reduces year 3's
// premium; year 3's dividend is a credit against year 4's.
func TestWLB9ZeroPremiumYear(t *testing.T) {
	e, mp, _ := exampleCell(t, 60, func(b *assumptions.Basis) {
		b.Premium = &assumptions.Premium{Type: assumptions.FixedAmount, ScaleByPolicyYear: assumptions.Flat([]float64{1, 1, 0, 1}),
			PctByPolicyYear: assumptions.Flat([]float64{}), FrontEndLoad: assumptions.Flat([]float64{}), Bonus: assumptions.Flat([]float64{})}
		b.Dividends.ReductionWithoutPremiums = "cash"
	})
	mp.Participating.DividendOption = DividendPremiumReduction
	c := project(t, e, mp).Flows
	p := c.Par
	if p.Dividends[23] <= 0 || !relNear(p.DividendsCash[23], p.Dividends[23], 1e-12) {
		t.Errorf("month 24: dividend %v, paid in cash %v", p.Dividends[23], p.DividendsCash[23])
	}
	for m := 24; m < 36; m++ {
		if p.PremiumReductions[m] != 0 || c.Premiums[m] != 0 {
			t.Fatalf("month %d (premium scaled to 0): premium reductions %v, premiums %v", m+1, p.PremiumReductions[m], c.Premiums[m])
		}
	}
	if p.DividendsCash[35] != 0 || !relNear(p.PremiumReductions[36], p.Dividends[35], 1e-12) {
		t.Errorf("month 36: dividend %v, cash %v; month 37 reduction %v", p.Dividends[35], p.DividendsCash[35], p.PremiumReductions[36])
	}
}

// WL B4 as SPEC_42 corrected it: max_loan_pct limits new loans, and an
// existing balance grows past it with capitalised interest. A balance
// above max_loan_pct × the opening cash value but within the cash value
// (as the roll-forward's 2,822.74 on 3,131.06 at 0.9) loads and takes no
// new loan in month 1, though the policies would otherwise borrow; a
// balance above the cash value (the review's 50,000 on about 11,300: the
// policy overloaned at valuation) is an error naming both; at it, the
// policy loads.
func TestWLB4OpeningLoanAboveLoanable(t *testing.T) {
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, 470 // the opening cash value is 500, the loanable value 450
	e := tradLoanEngine(t, 12, []float64{0.5}, 0.05, 0.9)
	r, err := e.Project(mp)
	if err != nil {
		t.Fatalf("a balance between max_loan_pct and the cash value: %v", err)
	}
	if r.Flows.Loans.NewLoans[0] != 0 || r.Flows.Loans.BalanceBOM[0] != 100*470 {
		t.Errorf("month 1: new loans %v, opening balance %v; want 0 and 47,000", r.Flows.Loans.NewLoans[0], r.Flows.Loans.BalanceBOM[0])
	}
	mp.Loans.Balance = 300 // below the loanable value: the same policies borrow
	if r := projectTrad(t, e, mp); r.Flows.Loans.NewLoans[0] <= 0 {
		t.Errorf("below the loanable value: new loans %v, want above 0", r.Flows.Loans.NewLoans[0])
	}
	mp.Loans.Balance = 501
	_, err = e.Project(mp)
	if err == nil || !strings.Contains(err.Error(), "loan_balance 501 is above the opening cash value 500") {
		t.Errorf("error %v, want the balance and the cash value named", err)
	}
	mp.Loans.Balance = 500
	if _, err := e.Project(mp); err != nil {
		t.Errorf("at the cash value: %v", err)
	}
}

// WL B7: pay_years past the maturity age, the record's or the basis', is an
// error; paying to it is not.
func TestWLB7PayYearsPastMaturity(t *testing.T) {
	e := maturityEngine(t, 60)
	mp := ModelPoint{ID: "p", IssueAge: 45, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 16, ModalPremium: 50}
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "p: pay_years 16 runs past maturity_age 60 (15 years from issue)") {
		t.Errorf("basis' maturity age: error %v", err)
	}
	mp.PayYears = 15
	if _, err := e.Project(mp); err != nil {
		t.Errorf("paying to maturity: %v", err)
	}
	mp.Traditional.MaturityAge, mp.PayYears = 55, 11
	if _, err := maturityEngine(t, 0).Project(mp); err == nil || !strings.Contains(err.Error(), "pay_years 11 runs past maturity_age 55") {
		t.Errorf("record's maturity age: error %v", err)
	}
}

// WL B8: a fixed_pct of face premium stepping by policy year is a modified
// premium, refused on the SNFL basis's minimum cash values at the line's
// load and per policy; a level one is not.
func TestWLB8SteppedPctOnNonforfeiture(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.Premium = pctOfFace(0.007, 0.007, 0.014)
	if err := CheckModifiedPremiums(ProductWholeLife, b); err == nil || !strings.Contains(err.Error(), "premium.pct_by_policy_year: the SNFL nonforfeiture basis does not take modified premiums") {
		t.Errorf("line load: error %v", err)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(fixedNF{cash: 100})
	mp := ModelPoint{ID: "s", IssueAge: 40, Face: 100000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20}
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "s: premium pct_by_policy_year steps") {
		t.Errorf("per policy: error %v", err)
	}
	b.Premium = pctOfFace(0.007, 0.007)
	if err := CheckModifiedPremiums(ProductWholeLife, b); err != nil {
		t.Errorf("level fixed_pct: %v", err)
	}
}

// WL L3: an extended term election whose cash value buys a pure endowment
// above the face is counted for the run's warning; one below it is not.
func TestWLL3ETIEndowmentAboveFace(t *testing.T) {
	big := etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0001, endow: 0.2, end: 1000}}
	r := project(t, etiEngine(t, 0.5, 1, big), etiPolicyMP)
	if r.Summary.ETIEndowmentAboveFace <= 0 {
		t.Errorf("no elections counted with a pure endowment above the face")
	}
	small := etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}}
	if r := project(t, etiEngine(t, 0.5, 1, small), etiPolicyMP); r.Summary.ETIEndowmentAboveFace != 0 {
		t.Errorf("counted %v with no pure endowment above the face", r.Summary.ETIEndowmentAboveFace)
	}
}
