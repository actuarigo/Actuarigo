//go:build audit

package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A rate_per_1000 premium on a record with face growth, 10 years in force:
// The premium uses the face amount at issue, not the face after growth.
func TestAuditRatePremiumFaceAtIssue(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Monthly: 0.0875})
	mp := rateTerm()        // face 250,000 per policy on the record (at the valuation date), issue age 40
	mp.FaceGrowth = 0.03    // the face has grown 3% a year since issue
	mp.DurationMonths = 120 // 10 years in force (undated record)
	r, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	issueFace := r.Summary.ModelPoint.FaceAt(0)
	want := (1.20*issueFace/1000 + 60) * 0.0875
	t.Logf("record face %.2f, face at issue %.2f, premium %.6f, want %.6f", mp.Face, issueFace, r.Flows.Premiums[0], want)
	if !near(r.Flows.Premiums[0], want, 1e-9) {
		t.Fatalf("premium %v, want %v (rate x face at issue / 1000 + fee) x factor", r.Flows.Premiums[0], want)
	}
}
