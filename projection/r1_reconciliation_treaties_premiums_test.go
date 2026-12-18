//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// Nonoverlapping cessions must be evaluated per policy and month.
func TestR1AuditSuccessiveCoinsurance(t *testing.T) {
	old := coinsurance("old", 0.8, 0.1)
	old.RecaptureDate = date(2026, 6, 30)
	nw := coinsurance("new", 0.8, 0.1)
	nw.Effective = &reinsurance.Effective{Date: date(2026, 7, 1)}
	e := datedTreatyEngine(t, 36, old, nw) // passes the load-time band check
	if _, err := e.Project(wlPoint()); err != nil {
		t.Errorf("successive treaties (old recaptured 2026-06-30, new effective 2026-07-01): %v", err)
	}
}

func TestR1AuditScopedCoinsurance(t *testing.T) {
	inf := coinsurance("inforce", 0.8, 0.1)
	inf.AppliesTo = reinsurance.ScopeInforceOnly
	nb := coinsurance("nb", 0.8, 0.1)
	nb.AppliesTo = reinsurance.ScopeNewBusinessOnly
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 36, inf, nb) // passes the load-time band check
	if _, err := e.Project(wlPoint()); err != nil {
		t.Errorf("inforce_only 80%% and new_business_only 80%%, in-force policy: %v", err)
	}
}

func TestR1AuditRateSchedule(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Monthly: 0.0875})
	mp := rateTerm() // ModalPremium 999 on the record
	mp.PremiumByPolicyYear = []float64{999, 500}
	_, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 24})
	t.Logf("err: %v", err)
	if err == nil || !strings.Contains(err.Error(), "premium type is rate_per_1000") {
		t.Fatalf("want the premium-type refusal, got %v", err)
	}
}
