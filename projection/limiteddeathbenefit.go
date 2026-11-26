package projection

// Limited death benefit (preneed and whole life, limited_death_benefit):
// guaranteed issue and final expense policies limit the death benefit in
// their first policy months. In policy month m (1-based, from the
// effective issue date), the first period with m at or below its to_month
// applies:
//   - share side = the face × face_share, the face being the current face
//     (the face pattern's, with growth) or the face at issue (face:
//     initial, FaceAt(0));
//   - premium side = premiums paid to date × premiums_multiple: the gross
//     base premiums paid before the projection start (PremiumsPaidBefore:
//     the record's premiums_paid, or rebuilt from the premium module) plus
//     every premium projected through month m, month m's included; no
//     interest, no loan offset;
//   - the death benefit is the share side when premiums_multiple is 0, else
//     the greater (or, pays: lesser, the lesser) of the two;
//   - with accidental_deaths: full_face, the benefit per death is share ×
//     the full current face + (1 − share) × the limited benefit, share being
//     accidental_death_share at the attained age (one death count; the
//     blend is the benefit per death).
//
// After the last period, the full current face. No rounding. An extended
// term policy whose death falls in a period pays its amount × face_share
// (the premium side does not apply: premiums have stopped), blended for
// accidental deaths as above; after the last period, its full amount. The
// US SNFL nonforfeiture stream values the same benefit, on premiums paid
// on schedule from issue (us_snfl_nonforfeiture.go).

import (
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// limitedBenefit is the death benefit per policy of period p on the
// current face, the face at issue and the premiums paid to date, before
// the accidental deaths' blend.
func limitedBenefit(l *assumptions.LimitedDeathBenefit, p *assumptions.LimitPeriod, face, issueFace, paid float64) float64 {
	f := face
	if l.InitialFace {
		f = issueFace
	}
	share := f * p.FaceShare
	if p.PremiumsMultiple == 0 {
		return share
	}
	prem := paid * p.PremiumsMultiple
	if p.Lesser {
		return math.Min(share, prem)
	}
	return math.Max(share, prem)
}

// accidentalBlend is the benefit per death with accidental deaths paid the
// full face: share × full + (1 − share) × limited.
func accidentalBlend(share, full, limited float64) float64 {
	return share*full + (1-share)*limited
}

// LimitedDeathBenefit is the death benefit per policy in policy month k
// (0 at issue) of a policy with a death benefit limit (Traditional.Limit),
// on the month's face and the premiums paid through month k: the limited
// benefit (with the accidental deaths' blend at attained age IssueAge +
// k/12) in a period, the face after the last. The nonforfeiture basis'
// stream reads it.
func (mp *ModelPoint) LimitedDeathBenefit(k int, face, paid float64) float64 {
	l := mp.Traditional.Limit
	p := l.Period(k + 1)
	if p == nil {
		return face
	}
	b := limitedBenefit(l, p, face, mp.FaceAt(0), paid)
	if l.AccidentalFullFace {
		b = accidentalBlend(mp.Traditional.AccidentalShare.At(mp.IssueAge+k/12), face, b)
	}
	return b
}

// limitStep is a policy's limited death benefit, a step of tradSteps: nil
// when its basis gives no limit. It keeps the premiums paid to date, when
// a period reads them.
type limitStep struct {
	l          *assumptions.LimitedDeathBenefit
	accidental assumptions.AccidentalDeathShare
	issueFace  float64
	issueAge   int
	// premiums is set when a period has a premium side; paid is then the
	// premiums paid to date, through the month last projected, and
	// paidStart the same at the start of that month, before its premium.
	premiums        bool
	paid, paidStart float64
	// skipFirst is set when the record's premiums_paid already holds the
	// premium of the policy month in progress at the start (paid before
	// it: PaidMonths above DurationMonths).
	skipFirst bool
}

// start sets the step up for mp, whose limit is set: the premiums paid
// before the projection start, the record's premiums_paid or rebuilt from
// the premium module, as the return of premium is (traditional.go).
func (s *limitStep) start(mp *ModelPoint) {
	*s = limitStep{l: mp.Traditional.Limit, accidental: mp.Traditional.AccidentalShare, issueFace: mp.FaceAt(0), issueAge: mp.IssueAge,
		premiums: mp.Traditional.Limit.PremiumSide()}
	if !s.premiums {
		return
	}
	for m := 0; m < mp.DurationMonths; m++ {
		s.paid += mp.PremiumAt(m, 0)
	}
	if p := mp.PremiumsPaid; p != nil {
		s.paid = *p
		s.skipFirst = mp.PaidMonths > mp.DurationMonths
	}
}

// month adds projection month t's premium per policy, modal (the premium
// falling due in it, 0 in a month with none), to the premiums paid.
func (s *limitStep) month(t int, modal float64) {
	if s == nil || !s.premiums {
		return
	}
	s.paidStart = s.paid
	if t > 0 || !s.skipFirst {
		s.paid += modal
	}
}

// benefits are the death benefit per policy in policy month dur on the
// month's face, mid-month and at the start of the month (on the premiums
// paid before the month's premium).
func (s *limitStep) benefits(dur int, face float64) (float64, float64) {
	p := s.l.Period(dur + 1)
	if p == nil {
		return face, face
	}
	b, bStart := limitedBenefit(s.l, p, face, s.issueFace, s.paid), limitedBenefit(s.l, p, face, s.issueFace, s.paidStart)
	if s.l.AccidentalFullFace {
		share := s.accidental.At(s.issueAge + dur/12)
		b, bStart = accidentalBlend(share, face, b), accidentalBlend(share, face, bStart)
	}
	return b, bStart
}

// grade is the share of the face paid on death in policy month dur: the
// period's face_share, 1 after the last.
func (s *limitStep) grade(dur int) float64 {
	if p := s.l.Period(dur + 1); p != nil {
		return p.FaceShare
	}
	return 1
}

// premiumsPaid is the return of premium column (ROPAmount) for a policy
// with a limit: the premiums paid to date when a period reads them, else
// rop (0) as it is; rop on a nil step.
func (s *limitStep) premiumsPaid(rop float64) float64 {
	if s == nil || !s.premiums {
		return rop
	}
	return s.paid
}

// paidUp is the death benefits of the extended term policies in policy
// month dur, from what they pay at their full amount: × face_share in a
// period (with the accidental deaths' blend), as they are; as they are on
// a nil step.
func (s *limitStep) paidUp(dur int, full float64) float64 {
	if s == nil {
		return full
	}
	p := s.l.Period(dur + 1)
	if p == nil {
		return full
	}
	b := full * p.FaceShare
	if s.l.AccidentalFullFace {
		b = accidentalBlend(s.accidental.At(s.issueAge+dur/12), full, b)
	}
	return b
}
