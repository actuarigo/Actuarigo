// Package projection runs monthly cash flow projections of model points:
// traditional life (preneed, whole life and term: traditional.go;
// endowments: endowment.go), payout
// annuities (SPIA: annuity.go), fixed deferred annuities (FDA: fda.go) and
// universal life (UL: ul.go).
// Each line of business has one product type, which decides how its
// policies are projected and what they take (products.go). Every product
// writes the same CashFlows, so lines add up into company and statement
// totals.
//
// Common to every product, for projection month t = 0, 1, ..., H-1:
//   - The projection starts the day after the valuation date. Month t runs from
//     start + t months to the day before start + t+1 months.
//   - Duration at the start is the number of whole months from the issue date to
//     the projection start; policy years and select durations count from there.
//   - InForce[t] is the number of policies in force at the start of month t.
package projection

import (
	"fmt"
	"sort"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Result is the projection of one model point.
type Result struct {
	ModelPointID string
	ModelPoint   ModelPoint // as projected, with DurationMonths filled in
	Flows        CashFlows
	PV           PresentValues
	EndInForce   float64 // policies still in force after the last month
	Summary      Summary
}

// Project runs a single model point and returns its full monthly detail.
func Project(mp ModelPoint, b *assumptions.Basis, cfg Config) (Result, error) {
	e, err := NewEngine(b, cfg)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", mp.ID, err)
	}
	return e.Project(mp)
}

// Project runs a single model point into a new buffer.
func (e *Engine) Project(mp ModelPoint) (Result, error) {
	cf := e.NewCashFlows()
	s, err := e.ProjectInto(mp, cf)
	if err != nil {
		return Result{}, err
	}
	return Result{ModelPointID: s.ModelPoint.ID, ModelPoint: s.ModelPoint, Flows: *cf, PV: s.PV, EndInForce: s.EndInForce, Summary: s}, nil
}

// Summary is what is kept per policy once its cash flows have been aggregated.
type Summary struct {
	ModelPoint ModelPoint // as projected, with DurationMonths filled in
	// MortalityTable, MortalityScalar and MortalityAdditive are the table,
	// scalar and additive the policy was projected with (they can vary by policy).
	MortalityTable    string
	MortalityScalar   float64
	MortalityAdditive float64
	// Lapse scalars and additives, premium-paying and extended term
	// (paid_up_lapse).
	LapseScalar, LapseAdditive             float64
	PaidUpLapseScalar, PaidUpLapseAdditive float64
	PV                                     PresentValues
	EndInForce                             float64
	// Horizon is the policy's state at the end of the projection, before
	// any lapse at the horizon, and that lapse (horizon.go).
	Horizon HorizonTotals

	// Reserve at the valuation date, and the reserve basis' name. Zero and
	// empty when no reserve basis is set.
	OpeningReserve float64
	ReserveMethod  string
	// Endowment is an endowment line's terms for the policy (maturity and
	// survival benefits), for a reserve basis that values them (us_stat);
	// nil on any other line.
	Endowment *assumptions.PolicyEndowment
	// Deferred is a fixed deferred annuity's contract terms and the run's
	// timing, for a reserve basis that values its guarantees (us_stat
	// CARVM; deferredvaluation.go); zero for every other product.
	Deferred DeferredValuation
	// UniversalLife is a UL policy's resolved terms (its guarantees and
	// secondary guarantees), for a reserve basis that values them (us_stat,
	// Model 585 and Model 830 §7); nil on every other product.
	UniversalLife *assumptions.PolicyUniversalLife

	// Nonforfeiture: cash value per policy at the valuation date, adjusted
	// premium, and extended term policies in force at the end (eti.go).
	OpeningCashValue float64
	AdjustedPremium  float64
	EndETIInForce    float64

	// OpeningMinimumCashValue is a deferred annuity's guaranteed minimum
	// cash value at the valuation date, given or rebuilt, for all its
	// policies (fda.go); 0 without one.
	OpeningMinimumCashValue float64

	// Reinsurance: the treaties ceding the policy at the projection start
	// (";"-separated) and the shares ceded then, coinsurance and modco
	// together and YRT. Empty and zero without treaties.
	Treaties                       string
	CededShareCoins, CededShareYRT float64

	// Post-level term: the jump ratio (first ART annual premium ÷ level
	// annual premium) and the shock lapse rate. Zero without post-level term.
	PLTJumpRatio  float64
	PLTShockLapse float64

	// PVOptionBudget is an FIA's option budget discounted to the
	// projection start (fia.go); zero for other products.
	PVOptionBudget float64

	// PVDividendsPaid is a participating policy's PV of the dividends paid to
	// it: cash, premium reductions, accumulation payouts and post-mortem
	// dividends. Zero otherwise.
	PVDividendsPaid float64

	// SG is a universal life policy's secondary guarantee summary (ulsg.go);
	// nil without secondary guarantees.
	SG *SGSummary

	// EarlyNCVLapses is a UL or IUL policy's lapses by the net cash value
	// trigger in its first 12 policy months with an account value above 0
	// (AccountValueResult.EarlyNCVLapses), for the run's warning; 0 otherwise.
	EarlyNCVLapses float64
	// MinimumUnguaranteed is, for a UL or IUL policy paying its guarantee's
	// minimum premium (premium_pattern: minimum), the policies in force in
	// the first month a premium fell due with no premium-based guarantee
	// left alive for it to pay, so it paid none (minimumPayer, ulsg.go), for
	// the run log; 0 otherwise.
	MinimumUnguaranteed float64
	// ETIEndowmentAboveFace is a traditional policy's lapses electing
	// extended term that bought a pure endowment above the face (eti.go),
	// for the run's warning; 0 otherwise.
	ETIEndowmentAboveFace float64
	// ETIEndowmentCapped is a traditional policy's lapses electing extended
	// term whose pure endowment the basis' cap cut to the face, and
	// ETIEndowmentUnused the value the cap left unused (eti.go), for the
	// run's warning; 0 otherwise.
	ETIEndowmentCapped, ETIEndowmentUnused float64
	// Capped is a UL or IUL policy's charges cut to their guaranteed
	// maximums (AccountValueResult.Capped), for the run's warning; nil when
	// none were.
	Capped *CapTally
	// RateClamped is the policies whose crediting rate set at the projection
	// start from an input (a specified stub or issue rate, or the record's
	// credited_rate) the floor or ceiling moved, for the run's warning; 0
	// when none was.
	RateClamped float64
	// GLWBRollUpYearsIgnored is the policies whose record gives
	// glwb_roll_up_years for a GLWB rider counting its roll-up from issue,
	// which reads the policy years instead, for the run's note; 0 when none.
	GLWBRollUpYearsIgnored float64
	// Model 805 (model805.go): Section6Shortfall is the policies of a
	// deferred annuity whose guaranteed cash value schedule falls below the
	// Section 6 minimum, first at policy month Section6Month, for the run's
	// warning (0: passes, or no test); MaturityIncome is the minimum annual
	// paid-up income per policy at the deemed maturity, when
	// HasMaturityIncome (the basis has maturity_income and the maturity is
	// after the valuation date).
	Section6Shortfall float64
	Section6Month     int
	MaturityIncome    float64
	HasMaturityIncome bool
	// ReserveIncludesAccumulations declares whether the method values dividend deposits.
	ReserveIncludesAccumulations bool
}

// basisSummary is a Summary holding the mortality and lapse a policy is
// projected with.
func basisSummary(pb *assumptions.PolicyBasis) Summary {
	return Summary{MortalityTable: pb.Mortality.Table.Name, MortalityScalar: pb.Mortality.Scalar, MortalityAdditive: pb.Mortality.Additive,
		LapseScalar: pb.Lapse.Scalar, LapseAdditive: pb.Lapse.Additive,
		PaidUpLapseScalar: pb.PaidUpLapse.Scalar, PaidUpLapseAdditive: pb.PaidUpLapse.Additive}
}

// ProjectInto runs a single model point, overwriting every month of cf,
// then calculates its reserves if a reserve basis is set, then its ceded
// flows if the line has reinsurance treaties.
//
// A policy issued after the projection start (a new issue, DurationMonths
// < 0) is projected on the engine as seen from its issue month
// (futureissue.go).
//
// A check that stops it on a value that is not a finite number
// (notFiniteOperand) stops it on the record's NonFiniteError
// (overflowError, nonfinite.go).
func (e *Engine) ProjectInto(mp ModelPoint, cf *CashFlows) (sum Summary, err error) {
	defer func() {
		if err != nil {
			err = e.overflowError(&mp, cf, err)
		}
	}()
	if err := e.prepare(&mp); err != nil {
		return Summary{}, err
	}
	if mp.DurationMonths < 0 {
		return e.projectFutureIssue(mp, cf)
	}
	sum, err = e.projectCashFlows(mp, cf)
	if err != nil {
		return sum, err
	}
	cf.PUAReserve = nil      // written only by a reserve basis valuing additions
	cf.DeferredPremium = nil // written only by a reserve basis that has one
	cf.ULStat = nil          // likewise
	cf.NPR = nil             // likewise (ReserveCreditBasis)
	if e.reserves != nil {
		sum.ReserveMethod = e.reserves.Name()
		cf.mark(grpReserves)
		if r, ok := e.reserves.(IssueCashValueReserve); ok {
			sum.OpeningReserve, err = r.PolicyReservesWith(&sum, cf, IssueCashValues{e: e})
		} else {
			sum.OpeningReserve, err = e.reserves.PolicyReserves(&sum, cf)
		}
		if err != nil {
			return Summary{}, fmt.Errorf("%s: reserves: %w", sum.ModelPoint.ID, err)
		}
	}
	if cf.Par != nil {
		cf.Par.ReserveIncludesAccumulations = sum.ReserveIncludesAccumulations
	}
	if sum.ModelPoint.NewIssue { // nothing of it is in force at the valuation date
		sum.OpeningReserve, sum.OpeningCashValue = 0, 0
	}
	if e.treaties != nil {
		if err := e.reinsure(&sum, cf); err != nil {
			return Summary{}, err
		}
	}
	if r, ok := e.reserves.(ReserveCreditBasis); ok && !sum.ModelPoint.NewIssue {
		if err := r.ReserveCredit(&sum, cf); err != nil {
			return Summary{}, fmt.Errorf("%s: reserves: %w", sum.ModelPoint.ID, err)
		}
	}
	if verifyWritten.Load() {
		if err := cf.checkWritten(); err != nil {
			return Summary{}, fmt.Errorf("%s: %w", sum.ModelPoint.ID, err)
		}
	}
	return sum, nil
}

// prepare sets mp.DurationMonths from its issue date, when it has one: for
// a new issue (an engine that allows them, and an issue date after the
// valuation date) −m for an issue on the first day of projection month m.
// A new sale (PaidMonths 0) has paid nothing before the start, so it may
// not give premiums_paid.
//
// policyOf is the record's policy with its clock's start, the engine's
// projection start (for a list read from a table by calendar year,
// ListIndexFor): the engine's, never held on the record, so the model
// point stays its size.
func (e *Engine) policyOf(mp *ModelPoint) assumptions.Policy {
	p := mp.Policy()
	if e.hasDates {
		p.Clock.Start = e.calStart.Year()*12 + int(e.calStart.Month()) - 1
	}
	return p
}

func (e *Engine) prepare(mp *ModelPoint) error {
	if err := e.setDurations(mp); err != nil {
		return err
	}
	if mp.PremiumsPaid != nil && mp.PaidMonths <= 0 {
		return fieldErr(fmt.Errorf("%s: premiums_paid is given, but the record is a new sale (issued after the valuation date, or undated at duration 0), which has paid nothing before the projection start: leave it blank", mp.ID), "premiums_paid", "issue_date")
	}
	return nil
}

// setDurations sets mp.DurationMonths and mp.PaidMonths (prepare).
func (e *Engine) setDurations(mp *ModelPoint) error {
	if mp.IssueDate.IsZero() {
		mp.PaidMonths = mp.DurationMonths
		if !e.hasDates {
			return nil // an undated engine: the record's DurationMonths as given, unchecked
		}
		return mp.checkNewSaleAV(e.cfg.Product, mp.PaidMonths)
	}
	if !e.hasDates {
		return fmt.Errorf("%s: model point has an issue date but no valuation date is set", mp.ID)
	}
	if mp.IssueDate.After(e.cfg.ValuationDate) {
		if !e.allowFutureIssue {
			return fmt.Errorf("%s: issue date %s is after the valuation date %s",
				mp.ID, mp.IssueDate.Format(yamlx.DateLayout), e.cfg.ValuationDate.Format(yamlx.DateLayout))
		}
		m, err := e.issueMonth(mp.IssueDate)
		if err != nil {
			return fmt.Errorf("%s: %w", mp.ID, err)
		}
		mp.DurationMonths, mp.NewIssue = -m, true
		mp.PaidMonths = mp.DurationMonths
		return mp.checkNewSaleAV(e.cfg.Product, 0) // a new sale in its issue month
	}
	mp.DurationMonths = ValuationDuration(mp.IssueDate, e.cfg.ValuationDate)
	mp.PaidMonths = ValuationPaidMonths(mp.IssueDate, e.cfg.ValuationDate) // in force: at least 1
	return nil
}

// issueMonth is the projection month a new issue dated d falls in: d must be
// the first day of a projection month within the horizon (issue_day: first;
// an issue part-way through a month is a hook).
func (e *Engine) issueMonth(d time.Time) (int, error) {
	m := sort.Search(e.n, func(k int) bool { return !e.periodStart[k].Before(d) })
	switch {
	case m == e.n && !d.Before(e.monthStart(e.n)):
		return 0, fmt.Errorf("issue date %s is past the projection horizon", d.Format(yamlx.DateLayout))
	case m == e.n || !e.periodStart[m].Equal(d):
		return 0, fmt.Errorf("issue date %s is not the first day of a projection month (new issues are issued on the first day of a projection month)", d.Format(yamlx.DateLayout))
	}
	return m, nil
}

// projectCashFlows is ProjectInto before reserves: the preamble every
// product shares, then the product's own projection. mp is prepared
// (ProjectInto).
func (e *Engine) projectCashFlows(mp ModelPoint, cf *CashFlows) (Summary, error) {
	pb, err := e.basis.For(e.policyOf(&mp))
	if err != nil {
		return Summary{}, fmt.Errorf("%s: %w", mp.ID, err)
	}
	if err := checkIssueAgeTables(mp.ID, mp.IssueAge, &pb); err != nil {
		return Summary{}, err
	}
	if mp.Premium == nil && pb.Premium != nil {
		mp.Premium = premiumPatternFromBasis(pb.Premium)
	}
	face, err := e.facePattern(pb.DeathBenefit) // the basis' face pattern, as projectTraditional sets it
	if err != nil {
		return Summary{}, fmt.Errorf("%s: %w", mp.ID, err)
	}
	mp.setRatePremium(face)
	if err := mp.Validate(); err != nil {
		return Summary{}, err
	}
	if err := mp.checkRatedMortality(&pb.Mortality); err != nil {
		return Summary{}, err
	}
	if err := mp.checkPremiumFace(e.cfg.Product); err != nil {
		return Summary{}, err
	}
	// The product's own inputs, as the in-force reader checks them, for a
	// model point built in code too.
	if err := mp.validateProduct(e.cfg.Product); err != nil {
		return Summary{}, err
	}
	if err := e.checkModifiedNonforfeiture(&mp, &pb); err != nil {
		return Summary{}, err
	}
	if e.basis.Dividends == nil && !productConvertsFund(e.cfg.Product) {
		cf.Par = nil // dividend columns only for a participating line (or an ISWL's increased sum assured)
	}
	var sum Summary
	cf.horizon = horizonPayment{} // set by the product's projection and atHorizon
	cf.Annuity = nil              // set by projectAnnuity
	cf.SG = nil                   // set by projectUL and projectIUL
	cf.GLWB = nil                 // set by projectDeferred, for a contract with a GLWB rider
	if !productTakesEndowment(e.cfg.Product) {
		cf.Endowment = nil // endowment columns only for an endowment line
	}
	if !productConvertsFund(e.cfg.Product) {
		cf.ISWL = nil // set by projectISWL
	}
	rp, err := e.newRiderPolicy(&mp, &pb)
	if err != nil {
		return Summary{}, err
	}
	cf.Riders = nil // riders' columns only for a policy with riders
	if rp != nil {
		cf.Riders = newRiderFlows(e.n, rp)
	}
	if pb.PolicyLoans == nil {
		cf.Loans = nil // loan columns only for a line with policy loans (loans.go)
	}
	cf.Grace = nil // set by a UL or IUL projection with a grace period (writeGrace)
	cf.Bonus = nil // and with an account value bonus (writeBonus)
	cf.Caps = nil  // and with guaranteed maximum charges (writeCaps)
	cf.CARVM = nil // set by a us_stat CARVM reserve (CARVMColumns)
	if err := checkLoanRecord(&mp, pb.PolicyLoans); err != nil {
		return Summary{}, err
	}
	switch e.cfg.Product {
	case ProductUL:
		sum, err = e.projectUL(mp, &pb, cf)
	case ProductFDA:
		sum, err = e.projectFDA(mp, &pb, cf)
	case ProductFIA:
		sum, err = e.projectFIA(mp, &pb, cf)
	case ProductISWL:
		sum, err = e.projectISWL(mp, &pb, cf)
	case ProductIUL:
		sum, err = e.projectIUL(mp, &pb, cf)
	case ProductSPIA:
		sum, err = e.projectAnnuity(mp, &pb, cf)
	default:
		sum, err = e.projectTraditional(mp, &pb, cf)
	}
	if err != nil {
		return Summary{}, err
	}
	if cf.Riders != nil {
		if err := e.applyRiders(cf, &sum.ModelPoint, &pb); err != nil {
			return Summary{}, err
		}
	}
	e.atHorizon(cf, &sum)
	cf.clearGone()
	if err := cf.Timing.Validate(); err != nil {
		return Summary{}, fmt.Errorf("%s: %w", mp.ID, err)
	}
	sum.PV = cf.presentValues()
	sum.PVDividendsPaid = cf.pvDividendsPaid()
	return sum, nil
}
