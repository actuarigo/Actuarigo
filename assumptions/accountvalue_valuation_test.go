package assumptions

import (
	"path/filepath"
	"strings"
	"testing"
)

// The FDA's statutory valuation terms (USL01_3d, read by the us_stat CARVM
// method): the guaranteed annuity purchase basis and the rate guarantee on
// future premiums load, and their errors name the keys.
func TestLoadFDAValuationTerms(t *testing.T) {
	iam, _ := filepath.Abs("../tables/USA_Mortality/2012_iam_period_anb.csv")
	b, err := loadFixture(t, fdaWithMinimum(t, "    annuitization_purchase: {mortality: "+iam+", rate: 0.015}\n    future_premium_rate_guarantee: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := b.AccountValue.AnnuitizationPurchase
	if p == nil || flatOf(p.Rate) != 0.015 || p.Mortality == nil || b.AccountValue.FuturePremiumRateGuarantee == nil || *b.AccountValue.FuturePremiumRateGuarantee {
		t.Fatalf("loaded %+v, guarantee %v", p, b.AccountValue.FuturePremiumRateGuarantee)
	}
	pp, _ := p.For(Policy{})
	if a, err := pp.AnnuityDue(70, Male); err != nil || a < 16.09 || a > 16.10 { // Appendix A D1: 16.093093
		t.Errorf("annuity-due at 70: %v %v", a, err)
	}
	b, err = loadFixture(t, fdaWithMinimum(t, ""))
	if err != nil || b.AccountValue.AnnuitizationPurchase != nil || b.AccountValue.FuturePremiumRateGuarantee != nil {
		t.Errorf("left out: %v %+v", err, b.AccountValue)
	}
	for _, tc := range []struct{ body, want string }{
		{"    annuitization_purchase: {mortality: " + iam + ", rate: 0.015, maturity_years: 10}\n", "maturity_years"},
		{"    future_premium_rate_guarantee: maybe\n", "must be true or false"},
	} {
		if _, err := loadFixture(t, fdaWithMinimum(t, tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: error %v, want one naming %q", tc.body, err, tc.want)
		}
	}
}
