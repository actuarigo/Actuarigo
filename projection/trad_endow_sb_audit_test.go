package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// endowSBInForceVsIssue projects a money-back endowment (a 40% survival
// benefit at the end of policy year 5, a return of premium on death of 700
// a year for 15 years) from issue and from 7 years in, with the face in
// force then (policy month 83), and returns the death benefit in policy
// month 84 both ways.
func endowSBInForceVsIssue(t *testing.T, growth float64, pattern *FacePattern) (inForce, fromIssue float64) {
	t.Helper()
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	e := engineFor(t, withEndowment(b, endowmentBlock(0, []assumptions.SurvivalBenefit{{PolicyYear: 5, PctOfFace: 0.4}}, false, false)), ProductEndowment)
	mp := newborn("N", 15, Annual, 15, 700)
	mp.FaceGrowth = growth
	mp.Traditional.FacePattern = pattern
	mp.Traditional.ROP, mp.Traditional.ROPYears = true, 15
	fresh := project(t, e, mp).Flows

	old := mp
	old.ID = "OLD"
	old.IssueDate = endowValDate.AddDate(-7, 0, 1) // 84 months at the start
	old.Face = mp.FaceAt(83)                       // the face in policy month 83, in force at the valuation date
	r := project(t, e, old)
	if r.ModelPoint.DurationMonths != 84 {
		t.Fatalf("duration %d, want 84", r.ModelPoint.DurationMonths)
	}
	return r.Flows.DeathBenefit[0], fresh.DeathBenefit[84]
}

// A money-back endowment with a growing face and a return of premium on
// death: the ROP death benefit is the ROP amount less the survival
// benefits paid (pending note 30a). A survival benefit paid before the
// projection start counts at the face it was paid on, as the projection
// pays it (Face[t] at the start of its month, policy month 12y − 1): 5,600
// − 0.4 × 10,000 × 1.06^(59/12) = 273.027.
func TestAuditEndowmentSBPaidBeforeStartFace(t *testing.T) {
	got, want := endowSBInForceVsIssue(t, 0.06, nil)
	if math.Abs(want-273.027) > 0.0005 {
		t.Errorf("death benefit in policy month 84 from issue %.6f, want 273.027", want)
	}
	if math.Abs(got-want) > 1e-6*math.Abs(want) {
		t.Errorf("death benefit in policy month 84: in force %.6f, from issue %.6f", got, want)
	}
}

// The same with a face pattern that doubles at the sixth anniversary: the
// year 5 benefit is paid on the year 5 face (4,000), not the doubled face,
// so the death benefit is 5,600 − 4,000 = 1,600 both ways.
func TestAuditEndowmentSBPaidBeforeStartFaceStep(t *testing.T) {
	got, want := endowSBInForceVsIssue(t, 0, &FacePattern{ByPolicyYear: assumptions.RepeatingVector{1, 1, 1, 1, 1, 2}})
	if math.Abs(want-1600) > 1e-9 {
		t.Errorf("death benefit in policy month 84 from issue %.6f, want 1600", want)
	}
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("death benefit in policy month 84: in force %.6f, from issue %.6f", got, want)
	}
}
