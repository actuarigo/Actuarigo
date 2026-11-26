// The SNFL nonforfeiture basis' change-in-benefit allowance
// (us_snfl_nonforfeiture.go; PRODUCT, VALUATION BASIS and REGULATORY REGIME
// as its header): benefit_change: allowance, with a change marked in the
// in-force record (face_change_policy_year, face_before_change; the
// decision of 2026-11-02, option 1), never inferred from the face pattern.
// ARS 20-1231.01 A.4–A.6, as Appendix A L15 reads it.
//
// For a record with an increase at the anniversary c = 12 × (face_change_policy_year − 1),
// before that year's premium, from face_before_change F0 to the face F1:
//
//   - Up to c the policy is valued from issue on F0 (A0, ä0, NFNLP0 = A0 / ä0,
//     E0, AP0), and CV(c) is its cash value at c.
//   - At c, with ä(c) the premium annuity from c and A(c) the PV at c of the
//     benefits (on F0 and on F1): NFNLP1 = (NFNLP0 × ä(c) + A1(c) − A0(c)) /
//     ä(c); the additional allowance = pct_of_average_amount × (Avg1 − Avg0)
//   - pct_of_nonforfeiture_premium × (min(NFNLP1, cap × Avg1) − min(NFNLP0,
//     cap × Avg0)); AP1 = (A1(c) + allowance − CV(c)) / ä(c).
//   - From c the cash values are A1 − AP1 × ä on F1.
//
// A decrease (face_before_change above the face) takes no additional
// allowance: AP1 = (A1(c) − CV(c)) / ä(c), the values recomputed from the
// cash value at the change. On a basis without benefit_change: allowance a
// record with the change fields is valued from issue on its face, as a
// record without them (PolicyValues does not come here; the runner's run
// log counts the records, internal/runner/facechange.go).
//
// Simplifications to review:
//   - A decrease's treatment is PROVISIONAL (decided 2026-11-13: implemented
//     meanwhile, to revisit after the beta; the open questions list,
//     USL01_2b). It is one reading, not checked against statute or industry
//     practice. Nothing limits the cash value carried over the change to the
//     benefits after it: where it exceeds their value, the adjusted premium
//     after the change is negative.
//   - One change per record, at an anniversary, before that year's premium.
//   - The average amount after the change is the new face (level): Appendix
//     A L15's reading. Its increase is F1 − Avg0.
//   - The nonforfeiture premium cap (4% of the average amount) is applied to
//     NFNLP before and after: the allowance's 125% part is 125% of the
//     increase in the capped NFNLP. L15's figures do not reach the cap, so
//     the reading is not tested against a published figure.
//   - Level face only: a record with face growth, a face schedule, grading,
//     return of premium or a limited death benefit is refused with the
//     change fields, as is a change after the premium-paying period (no
//     premium left to recompute), single premium, and premium_pattern:
//     uniform_percentage.
//   - Extended term values are on the face after the change throughout.
package reserves

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/projection"
)

// faceChange is a change in benefits valued with the additional allowance.
type faceChange struct {
	c                    int     // policy month of the change (an anniversary)
	ap0, nlp0            float64 // before: adjusted premium and NFNLP, from issue on the face before
	cv0                  float64 // the cash value at c on the face before
	ann                  float64 // premium annuity from c
	nlp1, allowance, ap1 float64 // after
	mp0                  projection.ModelPoint
	st0                  *stream
}

// ValuesBenefitChange reports benefit_change: allowance: whether a record's
// change fields (face_change_policy_year, face_before_change) are valued.
// Without it such a record is valued from issue on its face.
func (r *USSNFL) ValuesBenefitChange() bool { return r.benefitAllowance }

// checkFaceChange refuses the change fields where their treatment is not
// built.
func (r *USSNFL) checkFaceChange(mp *projection.ModelPoint, st *stream, payYears int) error {
	tr := &mp.Traditional
	switch {
	case mp.FaceIncreases() || hasSchedule(mp) || tr.Graded || tr.ROP || tr.Limit != nil:
		return fmt.Errorf("%s: benefit_change: allowance takes a level face only: no face growth, face schedule, grading, return of premium or limited death benefit with face_change_policy_year", mp.ID)
	case st.single || r.uniformPct:
		return fmt.Errorf("%s: benefit_change: allowance takes level periodic premiums only (not single premium or premium_pattern: uniform_percentage)", mp.ID)
	case 12*(tr.FaceChangeYear-1) >= min(payYears*12, st.K):
		return fmt.Errorf("%s: face_change_policy_year %d is after the premiums or the cover end: there is no adjusted premium to recompute", mp.ID, tr.FaceChangeYear)
	}
	return nil
}

// newFaceChange works out the change's values; st is the stream on the face
// after the change (the record's).
func (r *USSNFL) newFaceChange(mp *projection.ModelPoint, b *band, st *stream, payYears int) (*faceChange, error) {
	f := &faceChange{c: 12 * (mp.Traditional.FaceChangeYear - 1), mp0: *mp}
	f.mp0.Face = mp.Traditional.FaceBeforeChange
	f.mp0.Traditional.FaceChangeYear, f.mp0.Traditional.FaceBeforeChange = 0, 0
	st0, err := buildStream(&f.mp0, b, r.issueAgeAdjust, r.includeFaceGrowth, r.deathTiming)
	if err != nil {
		return nil, err
	}
	f.st0 = st0
	A0 := st0.pvBenefits(st0.K)
	an0 := st0.premiumAnnuity(&f.mp0, payYears, r.annualAnnuity)
	avg0 := averageAmount(st0)
	f.nlp0 = A0 / an0
	f.ap0 = (A0 + r.pctAvgAmount*avg0 + r.pctNFPremium*math.Min(f.nlp0, r.nfPremiumCap*avg0)) / an0

	a0c, ann := r.pvAt(&f.mp0, st0, payYears, f.c)
	a1c, _ := r.pvAt(mp, st, payYears, f.c)
	f.ann = ann
	if f.c >= r.cashFromMonth {
		f.cv0 = math.Max(0, a0c-f.ap0*ann)
	}
	avg1 := averageAmount(st)
	f.nlp1 = (f.nlp0*ann + a1c - a0c) / ann
	if mp.Traditional.FaceBeforeChange <= mp.Face { // a decrease takes no additional allowance (provisional; the header)
		f.allowance = r.pctAvgAmount*(avg1-avg0) + r.pctNFPremium*(math.Min(f.nlp1, r.nfPremiumCap*avg1)-math.Min(f.nlp0, r.nfPremiumCap*avg0))
	}
	f.ap1 = (a1c + f.allowance - f.cv0) / ann
	return f, nil
}

// pvAt is the PV at policy month c of the stream's benefits from c and of 1
// a year of adjusted premium from c (writeValues' recursion).
func (r *USSNFL) pvAt(mp *projection.ModelPoint, st *stream, payYears, c int) (pvb, ann float64) {
	pvb = st.endow + st.ropEndow
	unit := adjusted{ap: 1}
	for k := st.K - 1; k >= c; k-- {
		prem := 0.0
		if !st.single && k < payYears*12 && st.premiumIn(mp, k, r.annualAnnuity) {
			prem = unit.due(st, k, r.annualAnnuity)
		}
		pvb = st.q[k]*st.db[k]*st.vDeath[k%12] + (1-st.q[k])*st.v*pvb
		ann = prem + (1-st.q[k])*st.v*ann
	}
	return pvb, ann
}

// writeChangeValues fills the schedule: from issue on the face before the
// change for months before it, from the new adjusted premium on the face
// after it from the change on; the adjusted premium is the one in force at
// the valuation date.
func (r *USSNFL) writeChangeValues(mp *projection.ModelPoint, st *stream, s *projection.NonforfeitureSchedule, after []float64, payYears int, f *faceChange) {
	r.writeValues(mp, st, s, after, payYears, adjusted{ap: f.ap1})
	dur0 := mp.DurationMonths
	s.AdjustedPremium = f.ap1
	if dur0 >= f.c {
		return
	}
	s.AdjustedPremium = f.ap0
	n := len(s.CashValue) - 1
	before := projection.NonforfeitureSchedule{CashValue: make([]float64, n+1)}
	beforeAfter := make([]float64, n+1)
	r.writeValues(&f.mp0, f.st0, &before, beforeAfter, payYears, adjusted{ap: f.ap0})
	for i := 0; i <= n && dur0+i < f.c; i++ {
		s.CashValue[i], after[i] = before.CashValue[i], beforeAfter[i]
	}
}
