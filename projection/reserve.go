package projection

import (
	"fmt"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ReserveLabel identifies a valuation basis (nonforfeiture values, financial
// statements): what it covers, on what valuation basis, under which
// regulatory regime.
type ReserveLabel struct {
	Product        string
	ValuationBasis string
	Regime         string
}

func (l ReserveLabel) String() string {
	return l.Product + " | " + l.ValuationBasis + " | " + l.Regime
}

// ReserveBasis calculates a policy's reserves from its projected cash flows.
// Implementations live in the reserves package, one method per file; the
// engine calls only this interface, so a new method is a new
// implementation (registered in the reserves package's methods table) and
// nothing here changes.
type ReserveBasis interface {
	// Name describes the method for logs and outputs, e.g.
	// "PV of future net cash flows at 4.00%".
	Name() string
	// PolicyReserves fills cf.Reserves (the reserve held for the policies in
	// force at the end of each projection month) once the projection has
	// filled every other column of cf, and returns the reserve at the
	// valuation date. s is the policy's summary as projected.
	// Set s.ReserveIncludesAccumulations to true if these reserves already
	// value participating dividend deposits. Its default, false, means
	// statements add the separately held deposits and reserve-based YRT
	// net amount at risk uses the reserve as returned.
	PolicyReserves(s *Summary, cf *CashFlows) (opening float64, err error)
}

// NonforfeitureSchedule receives one policy's nonforfeiture values per
// policy in force. Index 0 is the valuation date; index t+1 is the end of
// projection month t.
type NonforfeitureSchedule struct {
	CashValue []float64 // cash surrender value per policy
	// CashValueAfterPremium is the cash surrender value per policy just
	// after the premium due at the start of the month (index t, the start
	// of projection month t; t = 0 the valuation date), equal to CashValue
	// where none is due: what a lapse at τ in a premium month blends from.
	// A basis that gives it takes its array from AfterPremium; nil when it
	// gives none, and the engine then reads CashValue for it.
	CashValueAfterPremium []float64
	AdjustedPremium       float64 // annualized adjusted premium
	Rate                  float64 // nonforfeiture interest rate used
	Table                 string  // nonforfeiture mortality table used
	// WantETI asks the basis for extended term insurance values (a line
	// with eti_election); ETI is what it gives, nil when not asked or
	// when it offers none.
	WantETI bool
	ETI     ETIValues

	afterPremium []float64 // CashValueAfterPremium's array, kept with the schedule
}

// AfterPremium sets CashValueAfterPremium to the schedule's own array, the
// length of CashValue, and returns it for the basis to fill.
func (s *NonforfeitureSchedule) AfterPremium() []float64 {
	if len(s.afterPremium) != len(s.CashValue) {
		s.afterPremium = make([]float64, len(s.CashValue))
	}
	s.CashValueAfterPremium = s.afterPremium
	return s.afterPremium
}

// ETIValues are the net single premiums extended term insurance (ETI) buys
// at, on the nonforfeiture basis (its ETI mortality), at policy months
// counted from issue. A unit of term insurance follows the policy's face
// pattern: on death in policy month j it pays the face then ÷ the face at
// the projection start (ModelPoint.Face), 1 throughout on a level face.
type ETIValues interface {
	// End is the policy month the values end at: the end of cover, of the
	// table, or the maturity age's anniversary.
	End() int
	// TermNSP is the NSP at policy month k of a unit of term insurance for
	// the next n months (k + n at most End).
	TermNSP(k, n int) float64
	// EndowmentNSP is the NSP at policy month k of a pure endowment paid at
	// End.
	EndowmentNSP(k int) float64
}

// NonforfeitureBasis calculates cash surrender values (and extended term
// values) for one policy. Implementations live in the reserves package.
type NonforfeitureBasis interface {
	Label() ReserveLabel
	PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error
}

func newNonforfeitureSchedule(n int) NonforfeitureSchedule {
	return NonforfeitureSchedule{CashValue: make([]float64, n+1), afterPremium: make([]float64, n+1)}
}

// IssueCashValueReserve is a ReserveBasis that can also read the line's
// cash values from issue (USL01_3a's 1985 endowment test,
// reserves/us_stat_life_adjust.go): the engine calls PolicyReservesWith in
// place of PolicyReserves, with the source of those values.
type IssueCashValueReserve interface {
	ReserveBasis
	PolicyReservesWith(s *Summary, cf *CashFlows, cv IssueCashValues) (opening float64, err error)
}

// ReserveCreditBasis is a ReserveBasis that, once the reinsurance overlay
// has written the ceded flows (cf.Ceded, none on a line without treaties),
// writes a credit for reinsurance ceded against its reserves and the
// reserve after it (VM-20's policy minimum NPR, 3.E and 8.B;
// reserves/us_stat_vm20_npr.go) through cf.NPRColumns. cf.Reserves stays
// the gross reserve. The engine calls it for every policy of the line but
// a new issue's.
type ReserveCreditBasis interface {
	ReserveBasis
	ReserveCredit(s *Summary, cf *CashFlows) error
}

// IssueCashValues values a traditional life policy's cash values from
// issue, on its line's cash value basis (the contract's cash_values) or
// nonforfeiture basis (the minimum), as the projection values them. The
// zero value has none.
type IssueCashValues struct {
	e *Engine
}

// PrepareTermIssueCashValues gives reserve preflight the same term contract
// and issue cash-value provider as a projection. It changes only the
// caller's copy of the model point and projects no monthly cash flows.
func (e *Engine) PrepareTermIssueCashValues(mp *ModelPoint, pb *assumptions.PolicyBasis) (IssueCashValues, bool) {
	if e.cashValues == nil && e.nonforf == nil && pb.CashValues == nil {
		return IssueCashValues{}, false
	}
	if err := e.prepare(mp); err != nil {
		return IssueCashValues{}, false
	}
	if mp.Premium == nil && pb.Premium != nil {
		mp.Premium = premiumPatternFromBasis(pb.Premium)
	}
	face, err := e.facePattern(pb.DeathBenefit)
	if err != nil {
		return IssueCashValues{}, false
	}
	mp.setRatePremium(face)
	if err := e.prepareTraditionalContract(mp, pb); err != nil {
		return IssueCashValues{}, false
	}
	return IssueCashValues{e: e}, true
}

// HasAttachedTermRider checks for term coverage at the start of the
// projection, using the resolved riders and the projection's own dates.
func (e *Engine) HasAttachedTermRider(mp *ModelPoint, pb *assumptions.PolicyBasis) bool {
	if len(mp.Riders.Attached) == 0 {
		return false
	}
	policy := *mp
	if e.setDurations(&policy) != nil || policy.PolicyCount <= 0 {
		return false
	}
	policy.DurationMonths = max(policy.DurationMonths, 0) // a future issue starts at issue
	riders, err := e.newRiderPolicy(&policy, pb)
	if err != nil {
		return false
	}
	for _, rider := range riders.riders {
		if rider.Kind != assumptions.RiderTerm {
			continue
		}
		issueAge := policy.IssueAge
		if rider.Life == assumptions.LifeSecondary {
			issueAge = riders.life.IssueAge
		}
		dur := policy.DurationMonths
		if riderCoversMonth(rider.Rider, dur, issueAge+dur/12) {
			return true
		}
	}
	return false
}

// Values is the cash value per policy at the end of policy months
// 0..months of mp, counted from issue whatever the valuation date (index k
// is the end of policy month k; 0 the issue date), as CashValueEOM holds
// them from the valuation date on; nil when the line has none. It
// allocates: a reserve method calls it only where a band asks for it.
func (v IssueCashValues) Values(mp *ModelPoint, months int) ([]float64, error) {
	e := v.e
	if e == nil {
		return nil, nil
	}
	pb, err := e.basis.For(e.policyOf(mp))
	if err != nil {
		return nil, err
	}
	cvb, err := e.cashValueBasis(pb.CashValues)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", mp.ID, err)
	}
	m := *mp
	m.DurationMonths = 0
	var nf *NonforfeitureSchedule
	if e.nonforf != nil {
		sch := newNonforfeitureSchedule(months)
		if err := e.nonforf.PolicyValues(&m, &sch); err != nil {
			return nil, err
		}
		nf = &sch
	}
	switch {
	case cvb != nil:
		return traditionalCashValuesN(&m, cvb, nf, false, false, months+1)
	case nf != nil:
		return endOfCover(&m, nf.CashValue), nil
	}
	return nil, nil
}

// StatAdjustments marks a US statutory reserve's adjustment columns
// written and returns them for the reserve method to fill, for the policies
// in force at each month-end: the deficiency reserve and the cash value
// floor's excess (CashFlows.DeficiencyReserves, CashValueFloorExcess).
func (c *CashFlows) StatAdjustments() (deficiency, floorExcess []float64) {
	c.mark(grpStatAdjust)
	return c.DeficiencyReserves, c.CashValueFloorExcess
}

// HasStatAdjustments reports whether the reserve method wrote the US
// statutory adjustment columns (StatAdjustments).
func (c *CashFlows) HasStatAdjustments() bool { return c.written&grpStatAdjust != 0 }
