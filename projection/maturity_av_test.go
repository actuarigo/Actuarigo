package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// checkMaturity checks a deferred annuity's projection with a maturity age
// of 100 for a contract issued at 80, 24 months in: the contracts in force
// in the last month before the age-100 anniversary (policy month 240, so
// projection month 215) are paid their account value at τ, as a maturity
// benefit (Maturities, inside Surrenders), and nothing follows.
func checkMaturity(t *testing.T, r Result) {
	t.Helper()
	f := r.Flows
	const m = 239 - 24
	if f.MaturityCount[m] <= 0 || !near(f.MaturityCount[m], f.InForce[m]-f.Deaths[m]-f.Lapses[m]-f.Annuitizations[m], 1e-12) {
		t.Errorf("month %d: %v maturing of %v in force", m, f.MaturityCount[m], f.InForce[m])
	}
	if f.Maturities[m] <= 0 || !near(f.Maturities[m], f.MaturityAV[m], 1e-9) {
		t.Errorf("month %d: maturities %v, account value paid at maturity %v", m, f.Maturities[m], f.MaturityAV[m])
	}
	if want := f.fullSurrenders[m] + f.PartialWithdrawals[m] + f.Maturities[m]; !near(f.Surrenders[m], want, 1e-9) {
		t.Errorf("month %d: surrenders %v, want full surrenders, withdrawals and maturities %v", m, f.Surrenders[m], want)
	}
	for k := range f.Maturities {
		if k != m && (f.Maturities[k] != 0 || f.MaturityCount[k] != 0) {
			t.Errorf("month %d: maturities %v (%v) outside the maturity month", k, f.Maturities[k], f.MaturityCount[k])
		}
		if k > m && (f.InForce[k] != 0 || f.Surrenders[k] != 0 || f.DeathBenefits[k] != 0 || f.AccountValue[k] != 0) {
			t.Fatalf("month %d: in force %v, surrenders %v, deaths %v, account value %v after maturity", k, f.InForce[k], f.Surrenders[k], f.DeathBenefits[k], f.AccountValue[k])
		}
	}
	if f.AccountValue[m] != 0 {
		t.Errorf("month %d: account value in force %v at the month-end of the maturity", m, f.AccountValue[m])
	}
}

// An FDA with maturity_age 100 pays its account value at the age-100
// anniversary; without one, it runs on.
func TestFDAMaturityAge(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.02, 0.03, nil, assumptions.AVMinimumCashValue{})
	mp := fdaPoint(24, 1100)
	mp.IssueAge = 80
	r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 300})
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.InForce[220] == 0 || r.Flows.MaturityCount[215] != 0 {
		t.Fatal("without a maturity age the contract runs past age 100")
	}
	b.MaturityAge = assumptions.Flat(100.0)
	if r, err = Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 300}); err != nil {
		t.Fatal(err)
	}
	checkMaturity(t, r)
	// A contract at or past the maturity age at the projection start is an
	// error, as for UL.
	mp.DurationMonths = 240
	if _, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 300}); err == nil || !strings.Contains(err.Error(), "at or past the maturity age 100") {
		t.Errorf("past the maturity age: %v", err)
	}
}

// The same for an FIA.
func TestFIAMaturityAge(t *testing.T) {
	b := fiaTestBasis(t, 0.01, 0.02, fixedStrategy("FIX", 0.03), specifiedStrategy("SPEC", 12, 0.05))
	b.MaturityAge = assumptions.Flat(100.0)
	mp := fiaPoint("fia", 24, []string{"FIX", "SPEC"}, []float64{600, 500})
	mp.IssueAge = 80
	checkMaturity(t, projectFIAPoint(t, b, mp, 300))
}
