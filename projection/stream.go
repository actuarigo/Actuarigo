package projection

import (
	"context"
	"errors"
	"fmt"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"io"
	"math"
	"runtime"
	"runtime/debug"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Aggregate holds monthly totals for a group of policies: the building
// blocks of the income statement. Only aggregates are kept in memory;
// per-policy monthly detail is discarded once added in.
//
// An aggregate is part of a line's result as the LCF store encodes it (gob,
// internal/runner/lineresult_codec.go): a field gob cannot carry (a func, a
// channel, an unexported field) fails TestLineResultRoundTrip
// (internal/runner/lineresult_test.go).
type Aggregate struct {
	Records     int     // in-force records (a grouped model point counts every record in it)
	Policies    float64 // policy count at the projection start
	InForce     []float64
	Deaths      []float64
	Lapses      []float64 // including shock lapses
	ShockLapses []float64 // post-level-term shock lapses
	Expiries    []float64
	// Maturities is what the group's policies are paid on maturity (in
	// Surrenders), MaturityCount the policies maturing, CIClaimants those
	// leaving on an accelerated CI claim (CashFlows').
	Maturities, MaturityCount, CIClaimants []float64
	Premiums                               []float64
	DeathBenefits                          []float64
	Expenses                               []float64 // maintenance + premium + premium tax + acquisition
	AcqExpenses                            []float64
	PremiumTax                             []float64
	Commissions                            []float64 // gross of chargebacks
	// CommissionChargebacks are the commissions charged back on early
	// deaths and lapses (expenses.go); zero without chargebacks.
	// MinimumAtExits is set when a policy added paid at least its
	// guaranteed minimum cash value at every exit (CashFlows.MinimumAtExits):
	// AV.MCVTopUp holds the top-ups.
	MinimumAtExits bool
	// Chargebacks is set when a policy added had a chargebacks block.
	CommissionChargebacks []float64
	Chargebacks           bool
	Surrenders            []float64
	AnnuityPayments       []float64
	CertainInForce        []float64 // annuities paid to the end of the certain period after the annuitant's death
	PartialWithdrawals    []float64 // partial withdrawals (account value products; par accumulation withdrawals), included in Surrenders
	AccountValue          []float64 // account value at the end of the month (account value products)
	Annuitizations        []float64 // contracts annuitizing (account value products)
	AnnuitizationAV       []float64 // account value of the contracts annuitizing: the annuitization benefits, in Net
	// AV is the account value roll-forward of the group's account value
	// policies (AVAggregate); nil when the group has none.
	AV         *AVAggregate
	PV         PresentValues
	EndInForce float64
	// Horizon is the group's state at the end of the projection, before
	// any lapse at the horizon, and that lapse (horizon.go).
	Horizon HorizonTotals
	// Timing is when in the month the group's columns are paid
	// (CashFlows.Timing), the first policy's: Timed says a policy has been
	// added, MixedTiming that a policy or an aggregate added was paid at
	// another Timing (then no one Timing values the columns).
	Timing             Timing
	Timed, MixedTiming bool
	OpeningCashValue   float64
	// HighMinimum is the deferred annuity records whose minimum cash value
	// at the valuation date is above HighMinimumRatio × their account value
	// (a run log warning).
	HighMinimum HighMinimum

	// Balance sheet: reserves at the valuation date and at each month-end.
	OpeningReserve float64
	Reserves       []float64

	// Par holds the participating policies' dividend totals (dividends.go);
	// nil when the group has none.
	Par *ParAggregate

	// Reinsurance, summed over every treaty (zero without treaties):
	// ceded premiums, allowances, recoveries (ceded death benefits,
	// surrenders, annuity payments and annuitization benefits), YRT
	// premiums, the modco adjustment
	// received, and the ceded reserves at each month-end (coinsurance and
	// modco) and at the valuation date. ReserveCredit is the part of the
	// ceded reserves the balance sheet deducts: coinsurance only (under
	// modco the cedant keeps the assets and the gross reserve).
	CededPremiums, Allowances, CededDeathBenefits, CededSurrenders []float64
	CededAnnuityPayments, YRTPremiums, ModcoAdjustment             []float64
	CededAnnuitizations, CededRiderClaims                          []float64
	CededReserves, ReserveCredit                                   []float64
	OpeningCededReserve, OpeningReserveCredit                      float64
	// OpeningYRTCredit is the reserve basis's credit for YRT reinsurance
	// ceded at the valuation date (CededFlows.OpeningYRTCredit: a legacy
	// US statutory formula reserve's, OT2a), summed over the YRT
	// treaties; 0 unless the basis writes one. The statements do not
	// deduct it; the reporting layer's US stat legacy chapter does.
	OpeningYRTCredit float64
	// The settlements: recapture payments and ceding commissions
	// received, initial premiums paid (CededFlows). Recaptures and
	// Inception report whether a treaty added can have them.
	RecapturePayments, InitialPremiums, CedingCommissions []float64
	Recaptures, Inception                                 bool
	// OpeningRecapturePayments is the part of RecapturePayments[0] paid at
	// the start of month 0: the recapture of policies ceded at the
	// valuation date and recaptured from month 0, which replaces their
	// opening reserve credit (CededFlows.recapturedAtStart).
	OpeningRecapturePayments float64
	// ByTreaty holds the same per treaty, in the order first met (a line's
	// file order); nil without treaties.
	ByTreaty []*TreatyAggregate

	// Annuity totals the payout annuities' states, deaths per life, refunds
	// and deferral death benefits (annuity.go); nil when no payout annuity
	// was added.
	Annuity *AnnuityAggregate

	// FIA holds fixed indexed annuity totals (fia.go); nil when the group
	// has no FIA.
	FIA *FIAAggregate

	// SG holds universal life secondary guarantee totals (ulsg.go); nil
	// when the group has none.
	SG *SGAggregate

	// GLWB holds GLWB rider totals (glwb.go); nil when the group has none.
	GLWB *GLWBAggregate
	// ETI holds extended term insurance totals (eti.go); nil when the group
	// has no policy electing it.
	ETI *ETIAggregate
	// DeferredPremium holds the US statutory deferred premium asset
	// (columns.go); nil when no policy of the group has one.
	DeferredPremium *DeferredPremiumAggregate
	// PUAReserve holds additions and attached bonus reserves inside Reserves.
	PUAReserve *PUAReserveFlows
	// ULStat holds a US statutory UL reserve's parts (columns.go); nil when
	// no policy of the group has them.
	ULStat *ULStatAggregate
	// NPR holds a VM-20 net premium reserve's reinsurance credit and policy
	// minimum NPR (columns.go); nil when no policy of the group has them.
	NPR *NPRAggregate
	// Endowment holds endowment totals (endowment.go); nil when the group
	// has no endowment.
	Endowment *EndowmentAggregate
	// USStat holds a US statutory reserve's adjustments (columns.go); nil
	// when no policy of the group wrote them.
	USStat *USStatAggregate
	// ISWL holds interest-sensitive whole life totals (iswl.go); nil when
	// the group has no ISWL.
	ISWL *ISWLAggregate
	// Riders holds rider totals (riders.go); nil when the group has no
	// policy with riders.
	Riders *RiderAggregate
	// NewBusiness holds the new issues' totals (futureissue.go); nil when
	// the group has none.
	NewBusiness *NewBusinessAggregate
	// Loans holds policy loan totals (loans.go); nil when the group has no
	// line with policy loans.
	Loans *LoanAggregate
	// Year1 holds the commissions of policy year 1 (commissionyear1.go);
	// nil unless the engine is asked for them (SetCommissionYear1).
	Year1 *Year1Aggregate
	// DeathCash holds the cash value at death (deathcash.go); nil unless
	// the engine is asked for it (SetDeathCashValue).
	DeathCash *DeathCashAggregate
	// DBInForce holds the death benefit in force (deathbenefitinforce.go);
	// nil unless the engine is asked for it (SetDeathBenefitInForce).
	DBInForce *DeathBenefitInForceAggregate
	// Grace is the grace period totals of the group's UL and IUL policies
	// on a line with a grace period (ul.go); nil when it has none.
	Grace *GraceFlows
	// Bonus is the account value bonus totals of the group's UL and IUL
	// policies on a line with a bonus (ul.go); nil when it has none.
	Bonus *BonusFlows
	// Caps is the guaranteed maximum charge totals of the group's UL and
	// IUL policies with maximums (ulcaps.go); nil when it has none. Capped
	// is their charges cut to a maximum, for the run's warning; nil when
	// none were.
	Caps   *ChargeCapFlows
	Capped *CapTally
	// EarlyNCV is the group's UL and IUL policies lapsed by the net cash
	// value trigger in their first 12 policy months with an account value
	// above 0 (ul.go); nil when none were.
	EarlyNCV *EarlyNCVLapses
	// MinimumUnguaranteed is the group's UL and IUL policies paying their
	// guarantee's minimum premium left with no premium-based guarantee to
	// pay (Summary.MinimumUnguaranteed); nil when none were.
	MinimumUnguaranteed *CellTally
	// RateClamped is the group's account value policies whose input
	// crediting rate at the projection start the floor or ceiling moved
	// (Summary.RateClamped); nil when none was.
	RateClamped *CellTally
	// GLWBRollUpYearsIgnored is the group's GLWB policies whose record's
	// glwb_roll_up_years their issue-based roll-up does not read
	// (Summary.GLWBRollUpYearsIgnored); nil when none.
	GLWBRollUpYearsIgnored *CellTally
	// ETIEndowmentAboveFace is the group's traditional policies electing
	// extended term that bought a pure endowment above the face
	// (Summary.ETIEndowmentAboveFace); nil when none did.
	ETIEndowmentAboveFace *CellTally
	// Items is the expense and commission items' amounts, one column per
	// item (expenseitems.go), in the order first met; nil when no policy
	// added had items.
	Items []CostItemColumn
	// ETIEndowmentCapped is the group's traditional policies electing
	// extended term whose pure endowment the basis capped at the face, and
	// ETIEndowmentUnused the value the cap left unused
	// (Summary.ETIEndowmentCapped); nil and 0 when none was.
	ETIEndowmentCapped *CellTally
	ETIEndowmentUnused float64
	// Section6Shortfall is the group's deferred annuities whose guaranteed
	// cash value schedule falls below the Model 805 Section 6 minimum, each
	// named with its first policy month (Summary.Section6Shortfall); nil
	// when none does.
	Section6Shortfall *CellTally
}

// aggregateCols are Aggregate's monthly columns: the gross totals and the reinsurance totals over every treaty.
var aggregateCols = colSet[Aggregate]{
	{"InForce", func(a *Aggregate) *[]float64 { return &a.InForce }, nil},
	{"Deaths", func(a *Aggregate) *[]float64 { return &a.Deaths }, nil},
	{"Lapses", func(a *Aggregate) *[]float64 { return &a.Lapses }, nil},
	{"ShockLapses", func(a *Aggregate) *[]float64 { return &a.ShockLapses }, nil},
	{"Expiries", func(a *Aggregate) *[]float64 { return &a.Expiries }, nil},
	{"Maturities", func(a *Aggregate) *[]float64 { return &a.Maturities }, nil},
	{"MaturityCount", func(a *Aggregate) *[]float64 { return &a.MaturityCount }, nil},
	{"CIClaimants", func(a *Aggregate) *[]float64 { return &a.CIClaimants }, nil},
	{"Premiums", func(a *Aggregate) *[]float64 { return &a.Premiums }, nil},
	{"DeathBenefits", func(a *Aggregate) *[]float64 { return &a.DeathBenefits }, nil},
	{"Expenses", func(a *Aggregate) *[]float64 { return &a.Expenses }, nil},
	{"AcqExpenses", func(a *Aggregate) *[]float64 { return &a.AcqExpenses }, nil},
	{"PremiumTax", func(a *Aggregate) *[]float64 { return &a.PremiumTax }, nil},
	{"Commissions", func(a *Aggregate) *[]float64 { return &a.Commissions }, nil},
	{"CommissionChargebacks", func(a *Aggregate) *[]float64 { return &a.CommissionChargebacks }, nil},
	{"Surrenders", func(a *Aggregate) *[]float64 { return &a.Surrenders }, nil},
	{"AnnuityPayments", func(a *Aggregate) *[]float64 { return &a.AnnuityPayments }, nil},
	{"CertainInForce", func(a *Aggregate) *[]float64 { return &a.CertainInForce }, nil},
	{"PartialWithdrawals", func(a *Aggregate) *[]float64 { return &a.PartialWithdrawals }, nil},
	{"AccountValue", func(a *Aggregate) *[]float64 { return &a.AccountValue }, nil},
	{"Annuitizations", func(a *Aggregate) *[]float64 { return &a.Annuitizations }, nil},
	{"AnnuitizationAV", func(a *Aggregate) *[]float64 { return &a.AnnuitizationAV }, nil},
	{"Reserves", func(a *Aggregate) *[]float64 { return &a.Reserves }, nil},
	{"CededPremiums", func(a *Aggregate) *[]float64 { return &a.CededPremiums }, nil},
	{"Allowances", func(a *Aggregate) *[]float64 { return &a.Allowances }, nil},
	{"CededDeathBenefits", func(a *Aggregate) *[]float64 { return &a.CededDeathBenefits }, nil},
	{"CededSurrenders", func(a *Aggregate) *[]float64 { return &a.CededSurrenders }, nil},
	{"CededAnnuityPayments", func(a *Aggregate) *[]float64 { return &a.CededAnnuityPayments }, nil},
	{"CededAnnuitizations", func(a *Aggregate) *[]float64 { return &a.CededAnnuitizations }, nil},
	{"CededRiderClaims", func(a *Aggregate) *[]float64 { return &a.CededRiderClaims }, nil},
	{"YRTPremiums", func(a *Aggregate) *[]float64 { return &a.YRTPremiums }, nil},
	{"ModcoAdjustment", func(a *Aggregate) *[]float64 { return &a.ModcoAdjustment }, nil},
	{"CededReserves", func(a *Aggregate) *[]float64 { return &a.CededReserves }, nil},
	{"ReserveCredit", func(a *Aggregate) *[]float64 { return &a.ReserveCredit }, nil},
	{"RecapturePayments", func(a *Aggregate) *[]float64 { return &a.RecapturePayments }, nil},
	{"InitialPremiums", func(a *Aggregate) *[]float64 { return &a.InitialPremiums }, nil},
	{"CedingCommissions", func(a *Aggregate) *[]float64 { return &a.CedingCommissions }, nil},
}

// cededTotalPairs add a treaty's ceded flows into the aggregate's totals over every treaty (ReserveCredit by hand: coinsurance only).
var cededTotalPairs = pairs[Aggregate, CededFlows]{
	{func(a *Aggregate) *[]float64 { return &a.CededPremiums }, func(f *CededFlows) *[]float64 { return &f.Premiums }},
	{func(a *Aggregate) *[]float64 { return &a.Allowances }, func(f *CededFlows) *[]float64 { return &f.Allowances }},
	{func(a *Aggregate) *[]float64 { return &a.CededDeathBenefits }, func(f *CededFlows) *[]float64 { return &f.DeathBenefits }},
	{func(a *Aggregate) *[]float64 { return &a.CededSurrenders }, func(f *CededFlows) *[]float64 { return &f.Surrenders }},
	{func(a *Aggregate) *[]float64 { return &a.CededAnnuityPayments }, func(f *CededFlows) *[]float64 { return &f.AnnuityPayments }},
	{func(a *Aggregate) *[]float64 { return &a.CededAnnuitizations }, func(f *CededFlows) *[]float64 { return &f.Annuitizations }},
	{func(a *Aggregate) *[]float64 { return &a.CededRiderClaims }, func(f *CededFlows) *[]float64 { return &f.RiderClaims }},
	{func(a *Aggregate) *[]float64 { return &a.YRTPremiums }, func(f *CededFlows) *[]float64 { return &f.YRTPremiums }},
	{func(a *Aggregate) *[]float64 { return &a.ModcoAdjustment }, func(f *CededFlows) *[]float64 { return &f.ModcoAdjustment }},
	{func(a *Aggregate) *[]float64 { return &a.CededReserves }, func(f *CededFlows) *[]float64 { return &f.ReserveEOM }},
	{func(a *Aggregate) *[]float64 { return &a.RecapturePayments }, func(f *CededFlows) *[]float64 { return &f.RecapturePayment }},
	{func(a *Aggregate) *[]float64 { return &a.InitialPremiums }, func(f *CededFlows) *[]float64 { return &f.InitialPremium }},
	{func(a *Aggregate) *[]float64 { return &a.CedingCommissions }, func(f *CededFlows) *[]float64 { return &f.CedingCommission }},
}

// policyPairsByGroup add a policy's columns into the aggregate's gross
// totals, by the group of their CashFlows column: AddPolicy adds a group's
// only when the policy wrote it (cashFlowGroups).
var policyPairsByGroup = [...]struct {
	group colGroup
	pairs pairs[Aggregate, CashFlows]
}{
	{grpCore, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.InForce }, func(f *CashFlows) *[]float64 { return &f.InForce }},
		{func(a *Aggregate) *[]float64 { return &a.Deaths }, func(f *CashFlows) *[]float64 { return &f.Deaths }},
		{func(a *Aggregate) *[]float64 { return &a.Premiums }, func(f *CashFlows) *[]float64 { return &f.Premiums }},
		{func(a *Aggregate) *[]float64 { return &a.DeathBenefits }, func(f *CashFlows) *[]float64 { return &f.DeathBenefits }},
		{func(a *Aggregate) *[]float64 { return &a.Expenses }, func(f *CashFlows) *[]float64 { return &f.Expenses }},
		{func(a *Aggregate) *[]float64 { return &a.AcqExpenses }, func(f *CashFlows) *[]float64 { return &f.AcquisitionExpenses }},
		{func(a *Aggregate) *[]float64 { return &a.PremiumTax }, func(f *CashFlows) *[]float64 { return &f.PremiumTax }},
		{func(a *Aggregate) *[]float64 { return &a.Commissions }, func(f *CashFlows) *[]float64 { return &f.Commissions }},
		{func(a *Aggregate) *[]float64 { return &a.CommissionChargebacks }, func(f *CashFlows) *[]float64 { return &f.CommissionChargebacks }},
	}},
	{grpDecrements, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.Lapses }, func(f *CashFlows) *[]float64 { return &f.Lapses }},
	}},
	{grpPLT, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.ShockLapses }, func(f *CashFlows) *[]float64 { return &f.ShockLapses }},
	}},
	{grpExits, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.Expiries }, func(f *CashFlows) *[]float64 { return &f.Expiries }},
		{func(a *Aggregate) *[]float64 { return &a.Maturities }, func(f *CashFlows) *[]float64 { return &f.Maturities }},
		{func(a *Aggregate) *[]float64 { return &a.MaturityCount }, func(f *CashFlows) *[]float64 { return &f.MaturityCount }},
		{func(a *Aggregate) *[]float64 { return &a.CIClaimants }, func(f *CashFlows) *[]float64 { return &f.CIClaimants }},
	}},
	{grpCashValues, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.Surrenders }, func(f *CashFlows) *[]float64 { return &f.Surrenders }},
	}},
	{grpAnnuity, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.AnnuityPayments }, func(f *CashFlows) *[]float64 { return &f.AnnuityPayments }},
		{func(a *Aggregate) *[]float64 { return &a.CertainInForce }, func(f *CashFlows) *[]float64 { return &f.CertainInForce }},
	}},
	{grpPartialWithdrawals, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.PartialWithdrawals }, func(f *CashFlows) *[]float64 { return &f.PartialWithdrawals }},
	}},
	{grpAccountValue, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.Annuitizations }, func(f *CashFlows) *[]float64 { return &f.Annuitizations }},
		{func(a *Aggregate) *[]float64 { return &a.AnnuitizationAV }, func(f *CashFlows) *[]float64 { return &f.AnnuitizationAV }},
		{func(a *Aggregate) *[]float64 { return &a.AccountValue }, func(f *CashFlows) *[]float64 { return &f.AccountValue }},
	}},
	{grpReserves, pairs[Aggregate, CashFlows]{
		{func(a *Aggregate) *[]float64 { return &a.Reserves }, func(f *CashFlows) *[]float64 { return &f.Reserves }},
	}},
}

// policyPairs are every group's pairs.
var policyPairs = func() pairs[Aggregate, CashFlows] {
	var all pairs[Aggregate, CashFlows]
	for _, g := range policyPairsByGroup {
		all = append(all, g.pairs...)
	}
	return all
}()

// TreatyAggregate is one treaty's ceded flows summed over a group of
// policies (CededFlows, but for the per-policy share).
type TreatyAggregate struct {
	// DatedCoverage totals benefits ceded while a dated coinsurance
	// treaty is in force, only for runs requesting coverage units.
	DatedCoverage       *TreatyCoverage
	Name                string
	Form                reinsurance.Form
	Premiums            []float64
	Allowances          []float64
	DeathBenefits       []float64
	Surrenders          []float64 // including PartialWithdrawals and Maturities
	PartialWithdrawals  []float64
	AnnuityPayments     []float64
	Annuitizations      []float64
	Maturities          []float64
	RiderClaims         []float64 // living rider claims (coinsurance and modco)
	NAR                 []float64
	AmountAtRisk        []float64 // CededFlows.AmountAtRisk, summed
	YRTPremiums         []float64
	ReserveBOM          []float64
	ReserveEOM          []float64
	ModcoAdjustment     []float64
	RecapturePayment    []float64
	InitialPremium      []float64
	CedingCommission    []float64
	OpeningCededReserve float64
	OpeningYRTCredit    float64 // CededFlows.OpeningYRTCredit, summed over the treaty's policies
	YRTReserveCreditEOM []float64
	LegacyYRTValued     bool
	// SettlesRecapture and Inception are the treaty's (CededFlows).
	SettlesRecapture, Inception bool
	// PV is the treaty's present values, summed over its policies
	// (CededFlows.PV), so a consolidation can take out one treaty's
	// (VB01_13a).
	PV TreatyPVs
}

// IsYRT reports whether the treaty is yearly renewable term (CededFlows.IsYRT).
func (t *TreatyAggregate) IsYRT() bool { return t.Form == reinsurance.YRT }

// treatyAggCols are TreatyAggregate's monthly columns.
var treatyAggCols = colSet[TreatyAggregate]{
	{"Premiums", func(t *TreatyAggregate) *[]float64 { return &t.Premiums }, nil},
	{"Allowances", func(t *TreatyAggregate) *[]float64 { return &t.Allowances }, nil},
	{"DeathBenefits", func(t *TreatyAggregate) *[]float64 { return &t.DeathBenefits }, nil},
	{"Surrenders", func(t *TreatyAggregate) *[]float64 { return &t.Surrenders }, nil},
	{"PartialWithdrawals", func(t *TreatyAggregate) *[]float64 { return &t.PartialWithdrawals }, nil},
	{"AnnuityPayments", func(t *TreatyAggregate) *[]float64 { return &t.AnnuityPayments }, nil},
	{"Annuitizations", func(t *TreatyAggregate) *[]float64 { return &t.Annuitizations }, nil},
	{"Maturities", func(t *TreatyAggregate) *[]float64 { return &t.Maturities }, nil},
	{"RiderClaims", func(t *TreatyAggregate) *[]float64 { return &t.RiderClaims }, nil},
	{"NAR", func(t *TreatyAggregate) *[]float64 { return &t.NAR }, nil},
	{"AmountAtRisk", func(t *TreatyAggregate) *[]float64 { return &t.AmountAtRisk }, nil},
	{"YRTPremiums", func(t *TreatyAggregate) *[]float64 { return &t.YRTPremiums }, nil},
	{"YRTReserveCreditEOM", func(t *TreatyAggregate) *[]float64 { return &t.YRTReserveCreditEOM }, nil},
	{"ReserveBOM", func(t *TreatyAggregate) *[]float64 { return &t.ReserveBOM }, nil},
	{"ReserveEOM", func(t *TreatyAggregate) *[]float64 { return &t.ReserveEOM }, nil},
	{"ModcoAdjustment", func(t *TreatyAggregate) *[]float64 { return &t.ModcoAdjustment }, nil},
	{"RecapturePayment", func(t *TreatyAggregate) *[]float64 { return &t.RecapturePayment }, nil},
	{"InitialPremium", func(t *TreatyAggregate) *[]float64 { return &t.InitialPremium }, nil},
	{"CedingCommission", func(t *TreatyAggregate) *[]float64 { return &t.CedingCommission }, nil},
}

// treatyPairs add a policy's ceded flows into its treaty's totals: every column but the share and the full surrenders.
var treatyPairs = pairsByName(treatyAggCols, cededCols)

func newTreatyAggregate(name string, form reinsurance.Form, n int) *TreatyAggregate {
	ta := &TreatyAggregate{Name: name, Form: form}
	treatyAggCols.alloc(ta, n)
	return ta
}

// NewTreatyAggregate returns an empty treaty aggregate for n months.
func NewTreatyAggregate(name string, form reinsurance.Form, n int) *TreatyAggregate {
	return newTreatyAggregate(name, form, n)
}

// Add adds o's totals into ta: its monthly columns, its opening ceded
// reserve, its PVs and its settlement flags (a group's into a total, Merge; a
// line's into a deal's, internal/runner).
func (ta *TreatyAggregate) Add(o *TreatyAggregate) {
	ta.SettlesRecapture, ta.Inception = ta.SettlesRecapture || o.SettlesRecapture, ta.Inception || o.Inception
	treatyAggCols.add(ta, o)
	if o.DatedCoverage != nil {
		treatyCoverageCols.add(orNew(&ta.DatedCoverage, len(ta.Premiums), treatyCoverageCols), o.DatedCoverage)
	}
	ta.OpeningCededReserve += o.OpeningCededReserve
	ta.OpeningYRTCredit += o.OpeningYRTCredit
	ta.LegacyYRTValued = ta.LegacyYRTValued || o.LegacyYRTValued
	ta.PV.add(o.PV)
}

// CededBenefits is month t's recoveries: ceded death benefits, surrenders,
// annuity payments, annuitization benefits and living rider claims.
func (ta *TreatyAggregate) CededBenefits(t int) float64 {
	return ta.DeathBenefits[t] + ta.Surrenders[t] + ta.AnnuityPayments[t] + ta.Annuitizations[t] + ta.RiderClaims[t]
}

// NetEffect is month t's effect of the treaty on the cedant's net cash flow
// (CededFlows.NetEffect).
func (ta *TreatyAggregate) NetEffect(t int) float64 {
	return -ta.Premiums[t] + ta.Allowances[t] + ta.CededBenefits(t) - ta.YRTPremiums[t] + ta.ModcoAdjustment[t] +
		ta.RecapturePayment[t] + ta.CedingCommission[t] - ta.InitialPremium[t]
}

// treaty returns the aggregate's treaty with a name, adding an empty one
// when it has none.
func (a *Aggregate) treaty(name string, form reinsurance.Form) *TreatyAggregate {
	for _, ta := range a.ByTreaty {
		if ta.Name == name {
			return ta
		}
	}
	ta := newTreatyAggregate(name, form, a.Len())
	a.ByTreaty = append(a.ByTreaty, ta)
	return ta
}

// NewAggregate returns an empty aggregate for n months.
func NewAggregate(n int) *Aggregate {
	a := &Aggregate{}
	aggregateCols.allocBlock(a, n)
	return a
}

// Clone is a new aggregate holding a's totals: added into zeros, as Merge
// does, not copied (a -0 becomes 0, as in any total).
func (a *Aggregate) Clone() *Aggregate {
	c := NewAggregate(a.Len())
	c.Merge(a)
	return c
}

// NetCashFlowAfterReinsurance is month t's net cash flow after
// reinsurance: Net less ceded and YRT premiums, plus allowances,
// recoveries and the modco adjustment received.
func (a *Aggregate) NetCashFlowAfterReinsurance(t int) float64 {
	return a.Net(t) + a.ReinsuranceEffect(t)
}

// ReinsuranceEffect is month t's effect of every treaty on the net cash
// flow (zero without treaties).
func (a *Aggregate) ReinsuranceEffect(t int) float64 {
	return -a.CededPremiums[t] + a.Allowances[t] + a.CededDeathBenefits[t] + a.CededSurrenders[t] + a.CededAnnuityPayments[t] +
		a.CededAnnuitizations[t] + a.CededRiderClaims[t] - a.YRTPremiums[t] + a.ModcoAdjustment[t] + a.Settlements(t)
}

// Settlements is month t's reinsurance settlements received: recapture
// payments and ceding commissions less initial premiums.
func (a *Aggregate) Settlements(t int) float64 {
	return a.RecapturePayments[t] + a.CedingCommissions[t] - a.InitialPremiums[t]
}

// ReservesNetOfCeded is the gross reserve at the end of month t less the
// ceded reserves (coinsurance and modco); with ModcoReserveHeld, the reserve
// less the coinsurance reserve credit, which the statements carry.
func (a *Aggregate) ReservesNetOfCeded(t int) float64 { return a.Reserves[t] - a.CededReserves[t] }

// ModcoReserveHeld is the modco ceded reserve at the end of month t, which
// the cedant still carries (the ceded reserves less the coinsurance reserve
// credit).
func (a *Aggregate) ModcoReserveHeld(t int) float64 { return a.CededReserves[t] - a.ReserveCredit[t] }

// OpeningNetReserve is the opening reserve less the ceded reserves.
func (a *Aggregate) OpeningNetReserve() float64 { return a.OpeningReserve - a.OpeningCededReserve }

// ReserveNetOfCoinsurance is the gross reserve at the end of month t less
// the coinsurance reserve credit (a modco ceded reserve stays with the
// cedant); ReservesNetOfCeded is it net of all reinsurance.
func (a *Aggregate) ReserveNetOfCoinsurance(t int) float64 { return a.Reserves[t] - a.ReserveCredit[t] }

// OpeningReserveNetOfCoinsurance is the opening reserve less the
// coinsurance reserve credit.
func (a *Aggregate) OpeningReserveNetOfCoinsurance() float64 {
	return a.OpeningReserve - a.OpeningReserveCredit
}

// Len is the number of months.
func (a *Aggregate) Len() int { return len(a.InForce) }

// NetCommissions is month t's commissions less the chargebacks (the
// commissions when the aggregate has no chargeback column, as built in
// code rather than by NewAggregate).
func (a *Aggregate) NetCommissions(t int) float64 {
	if a.CommissionChargebacks == nil {
		return a.Commissions[t]
	}
	return a.Commissions[t] - a.CommissionChargebacks[t]
}

// Net is premiums less death benefits, surrenders, annuity payments,
// expenses, commissions net of chargebacks and living rider claims (RiderClaims) for month t,
// plus the policy loan netting less new loans (LoanCash), and with an
// indexed contract's hedge the hedge payoff less its cost (hedge.go). It leaves out
// participating policies' cash dividends (CashDividends), which the
// statements take through their policyholder dividends line and
// aggregate_cashflows.csv subtracts.
func (a *Aggregate) Net(t int) float64 {
	net := a.Premiums[t] - a.DeathBenefits[t] - a.Expenses[t] - a.NetCommissions(t) - a.Surrenders[t] - a.AnnuityPayments[t] - a.AnnuitizationAV[t]
	if a.Riders != nil {
		net -= a.Riders.Claims[t]
	}
	if a.Loans != nil {
		net += a.LoanCash(t)
	}
	if a.FIA != nil && a.FIA.Hedge != nil {
		net += a.FIA.Hedge.cash(t)
	}
	return net
}

// HighMinimumRatio is the multiple of the account value above which a
// deferred annuity's minimum cash value at the valuation date is counted in
// Aggregate.HighMinimum.
const HighMinimumRatio = 1.5

// HighMinimum counts records whose minimum cash value at the valuation date
// is above HighMinimumRatio × their account value: the records, their
// policies, and their minimum cash value and account value in total.
type HighMinimum struct {
	Records                                  int
	Policies, MinimumCashValue, AccountValue float64
}

func (h *HighMinimum) add(o HighMinimum) {
	h.Records += o.Records
	h.Policies += o.Policies
	h.MinimumCashValue += o.MinimumCashValue
	h.AccountValue += o.AccountValue
}

// addHighMinimum counts a policy's minimum cash value when it is high.
func (a *Aggregate) addHighMinimum(s *Summary) {
	mp := &s.ModelPoint
	if av := mp.PolicyCount * mp.AccountValue.Value; s.OpeningMinimumCashValue > HighMinimumRatio*av {
		a.HighMinimum.add(HighMinimum{Records: max(mp.Records, 1), Policies: mp.PolicyCount, MinimumCashValue: s.OpeningMinimumCashValue, AccountValue: av})
	}
}

// AddPolicy adds one policy's projection.
func (a *Aggregate) AddPolicy(cf *CashFlows, s Summary) {
	a.addTiming(cf.Timing, false)
	a.Records += max(s.ModelPoint.Records, 1)
	a.Policies += s.ModelPoint.PolicyCount
	a.Chargebacks = a.Chargebacks || cf.Chargebacks
	a.MinimumAtExits = a.MinimumAtExits || cf.MinimumAtExits()
	written := cf.written
	if written == 0 { // flows not from a projection (built in code): every group
		written = grpAll
	}
	if written&grpAccountValue != 0 && productTakesAccountValue(cf.Product) {
		avPairs.add(orNew(&a.AV, a.Len(), avAggCols), cf)
	}
	for i := range policyPairsByGroup {
		if g := &policyPairsByGroup[i]; written&g.group != 0 {
			g.pairs.add(a, cf)
		}
	}
	a.OpeningReserve += s.OpeningReserve
	a.OpeningCashValue += s.OpeningCashValue
	a.addHighMinimum(&s)
	a.Horizon.add(s.Horizon)
	a.addSummary(s.PV, s.EndInForce)
	for k := range cf.Ceded {
		c := &cf.Ceded[k]
		ta := a.treaty(c.Name, c.Form)
		ta.SettlesRecapture, ta.Inception = ta.SettlesRecapture || c.SettlesRecapture, ta.Inception || c.Inception
		a.Recaptures, a.Inception = a.Recaptures || c.SettlesRecapture, a.Inception || c.Inception
		treatyPairs.add(ta, c)
		opening := 0.0
		if len(c.ReserveBOM) > 0 {
			opening = c.ReserveBOM[0]
		}
		ta.OpeningCededReserve += opening
		ta.OpeningYRTCredit += c.OpeningYRTCredit
		ta.LegacyYRTValued = ta.LegacyYRTValued || c.LegacyYRTValued
		ta.PV.add(c.PV)
		a.OpeningCededReserve += opening
		a.OpeningYRTCredit += c.OpeningYRTCredit
		if c.recapturedAtStart {
			a.OpeningRecapturePayments += c.RecapturePayment[0]
		}
		cededTotalPairs.add(a, c)
		if c.Form == reinsurance.Coinsurance { // by hand: the balance sheet deducts the coinsurance reserve only
			a.OpeningReserveCredit += opening
			for t, x := range c.ReserveEOM {
				a.ReserveCredit[t] += x
			}
		}
	}
	a.Annuity = a.Annuity.addPolicy(cf.Annuity, a.Len())
	a.addFIA(cf)
	if cf.Par != nil {
		orNew(&a.Par, a.Len(), parAggCols).addPolicy(cf.Par, s)
		if cf.Product != ProductISWL {
			a.Par.Participating = true
			if cf.Par.Bonus {
				a.Par.Bonus = true
				declared, terminal := cf.pvBonuses()
				a.Par.PVBonusesDeclared += declared
				a.Par.PVTerminalBonuses += terminal
			} else {
				a.Par.Scale = true
			}
		}
	}
	a.addSG(cf.SG)
	a.addGLWB(cf.GLWB)
	a.addEndowment(cf)
	a.addUSStat(cf)
	a.addETI(cf, s)
	a.addDeferredPremium(cf.DeferredPremium)
	a.addPUAReserve(cf.PUAReserve)
	a.addULStat(cf.ULStat)
	a.addNPR(cf.NPR)
	a.addISWL(cf.ISWL)
	a.addRiders(cf)
	a.addNewIssue(cf, s)
	a.addLoans(cf.Loans)
	if len(cf.Items) > 0 {
		a.Items = addItems(a.Items, cf.Items, a.Len())
	}
	a.addGrace(cf.Grace)
	a.addBonus(cf.Bonus)
	a.addCaps(cf.Caps)
	mergeCaps(&a.Capped, s.Capped)
	a.addEarlyNCV(s.ModelPoint.ID, s.EarlyNCVLapses)
	addTally(&a.MinimumUnguaranteed, s.ModelPoint.ID, s.MinimumUnguaranteed)
	addTally(&a.RateClamped, s.ModelPoint.ID, s.RateClamped)
	addTally(&a.GLWBRollUpYearsIgnored, s.ModelPoint.ID, s.GLWBRollUpYearsIgnored)
	addTally(&a.ETIEndowmentAboveFace, s.ModelPoint.ID, s.ETIEndowmentAboveFace)
	addTally(&a.ETIEndowmentCapped, s.ModelPoint.ID, s.ETIEndowmentCapped)
	a.ETIEndowmentUnused += s.ETIEndowmentUnused
	if s.Section6Shortfall > 0 {
		addTally(&a.Section6Shortfall, fmt.Sprintf("%s at policy month %d", s.ModelPoint.ID, s.Section6Month), s.Section6Shortfall)
	}
}

// Merge adds another aggregate into this one.
func (a *Aggregate) Merge(o *Aggregate) {
	if o.Timed {
		a.addTiming(o.Timing, o.MixedTiming)
	}
	a.Records += o.Records
	a.Policies += o.Policies
	a.Chargebacks = a.Chargebacks || o.Chargebacks
	a.MinimumAtExits = a.MinimumAtExits || o.MinimumAtExits
	aggregateCols.add(a, o)
	if o.AV != nil {
		avAggCols.add(orNew(&a.AV, a.Len(), avAggCols), o.AV)
	}
	a.OpeningReserve += o.OpeningReserve
	a.OpeningCashValue += o.OpeningCashValue
	a.HighMinimum.add(o.HighMinimum)
	a.Horizon.add(o.Horizon)
	a.addSummary(o.PV, o.EndInForce)
	a.Recaptures, a.Inception = a.Recaptures || o.Recaptures, a.Inception || o.Inception
	a.OpeningCededReserve += o.OpeningCededReserve
	a.OpeningReserveCredit += o.OpeningReserveCredit
	a.OpeningYRTCredit += o.OpeningYRTCredit
	a.OpeningRecapturePayments += o.OpeningRecapturePayments
	for _, ot := range o.ByTreaty {
		a.treaty(ot.Name, ot.Form).Add(ot)
	}
	a.Annuity = a.Annuity.merge(o.Annuity, a.Len())
	a.mergeFIA(o)
	if o.Par != nil {
		orNew(&a.Par, a.Len(), parAggCols).merge(o.Par)
	}
	a.mergeSG(o.SG)
	a.mergeGLWB(o.GLWB)
	a.mergeEndowment(o.Endowment)
	a.mergeUSStat(o.USStat)
	a.mergeETI(o.ETI)
	a.mergeDeferredPremium(o.DeferredPremium)
	a.addPUAReserve(o.PUAReserve)
	a.mergeULStat(o.ULStat)
	a.mergeNPR(o.NPR)
	a.mergeISWL(o.ISWL)
	a.mergeRiders(o.Riders)
	a.mergeNewBusiness(o.NewBusiness)
	a.mergeLoans(o.Loans)
	a.mergeYear1(o.Year1)
	a.mergeDeathCash(o.DeathCash)
	a.mergeDBInForce(o.DBInForce)
	if len(o.Items) > 0 {
		a.Items = addItems(a.Items, o.Items, a.Len())
	}
	a.addGrace(o.Grace)
	a.addBonus(o.Bonus)
	a.addCaps(o.Caps)
	mergeCaps(&a.Capped, o.Capped)
	a.mergeEarlyNCV(o.EarlyNCV)
	mergeTally(&a.MinimumUnguaranteed, o.MinimumUnguaranteed)
	mergeTally(&a.RateClamped, o.RateClamped)
	mergeTally(&a.GLWBRollUpYearsIgnored, o.GLWBRollUpYearsIgnored)
	mergeTally(&a.ETIEndowmentAboveFace, o.ETIEndowmentAboveFace)
	mergeTally(&a.ETIEndowmentCapped, o.ETIEndowmentCapped)
	a.ETIEndowmentUnused += o.ETIEndowmentUnused
	mergeTally(&a.Section6Shortfall, o.Section6Shortfall)
}

// addTiming adds the Timing of a policy or an aggregate (mixed: itself of
// several).
func (a *Aggregate) addTiming(tm Timing, mixed bool) {
	if !a.Timed {
		a.Timing, a.Timed = tm, true
	} else if a.Timing != tm {
		a.MixedTiming = true
	}
	a.MixedTiming = a.MixedTiming || mixed
}

func (a *Aggregate) addSummary(pv PresentValues, end float64) {
	a.PV.add(pv)
	a.EndInForce += end
}

// Source yields model points one at a time; Next returns io.EOF at the end.
type Source interface {
	Next() (ModelPoint, error)
}

// SliceSource serves model points from memory (for tests and small runs).
type SliceSource struct {
	mps []ModelPoint
	i   int
}

// NewSliceSource wraps a slice as a Source.
func NewSliceSource(mps []ModelPoint) *SliceSource { return &SliceSource{mps: mps} }

// Next returns the next model point or io.EOF.
func (s *SliceSource) Next() (ModelPoint, error) {
	if s.i >= len(s.mps) {
		return ModelPoint{}, io.EOF
	}
	s.i++
	return s.mps[s.i-1], nil
}

// RunOptions controls a streamed run.
type RunOptions struct {
	Workers   int                     // 0 = runtime.NumCPU()
	BatchSize int                     // policies per batch; 0 = 1000
	GroupBy   func(ModelPoint) string // aggregate key; nil = everything in one group
	OnPolicy  func(Summary) error     // called for every policy, in input order (may be nil)
	Detail    func(ModelPoint) bool   // policies whose monthly detail is wanted (may be nil)
	OnDetail  func(Result) error      // receives that detail, in input order
	// DetailValues hands each policy Detail wants to OnValues, in input
	// order, as its RecordValues (its summary and the few numbers a
	// per-record reserve reads) in place of its whole monthly output to
	// OnDetail: such a policy stops once nothing is in force, as one with
	// no detail does, and CheckInFlight counts the small value.
	DetailValues bool
	OnValues     func(RecordValues) error
	// RecordMeasure, with DetailValues, measures each such policy's own
	// cash flows after its projection, in the worker: called with an
	// aggregate of the one policy and its model point as projected (its
	// durations and premiums paid months set), its numbers are the
	// RecordValues' Measures. It must not keep the aggregate and must be
	// safe to call from several workers at once. Nil: none.
	RecordMeasure func(*Aggregate, *ModelPoint) ([]float64, error)
	OnBatch       func(records int) // called as each batch is merged, with its in-force records (may be nil)

	// OnProjectionError observes the model point and its projection error.
	OnProjectionError func(ModelPoint, error)
	// DeferProjectionError lets the run collect more record errors before
	// returning its failure when it returns true.
	DeferProjectionError func(ModelPoint, error) bool

	// For the in-flight limits (CheckInFlight, and the groups' count as the
	// run goes): GroupByName names what GroupBy reads ("plan_code"), for
	// the error; Records is the records src holds, 0 when not known;
	// DetailMax is the most policies Detail can want, 0 for any number.
	GroupByName string
	Records     int
	DetailMax   int
}

// DefaultBatchSize is the number of policies per batch.
const DefaultBatchSize = 1000

// TotalGroup is the key of the aggregate over all policies: a control
// character first, so no plan code (buildModelPoint refuses them) or line
// name can take it. It is never printed: TotalLabel is.
const TotalGroup = "\x00total"

// TotalLabel is the total's name in the output files, the run log, the
// GUI and the statements. A plan coded TotalLabel prints the same; the
// total is always the last row (GroupKeys).
const TotalLabel = "ALL"

// GroupLabel is the name printed for the group keyed k: TotalLabel for the
// total, k otherwise.
func GroupLabel(k string) string {
	if k == TotalGroup {
		return TotalLabel
	}
	return k
}

// GroupKeyOf is the group key a name read back from a user file (a ledger)
// or an earlier output means: the total for TotalLabel, even when a plan is
// coded TotalLabel, the name otherwise.
func GroupKeyOf(name string) string {
	if name == TotalLabel {
		return TotalGroup
	}
	return name
}

// RunResult holds the aggregates of a streamed run.
type RunResult struct {
	Groups map[string]*Aggregate // by GroupBy key, plus TotalGroup
}

// GroupKeys returns the group keys sorted, with TotalGroup last.
func (r RunResult) GroupKeys() []string {
	keys := make([]string, 0, len(r.Groups))
	for k := range r.Groups {
		if k != TotalGroup {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return append(keys, TotalGroup)
}

type batch struct {
	seq       int
	mps       []ModelPoint
	sums      []Summary
	details   []Result
	values    []RecordValues
	groups    map[string]*Aggregate
	err       error
	recordErr error // first error deferred to the end of the run
	// gapKeys counts by table key the records not projected once a
	// policy's keyed table had no block for it (TableGapError): the
	// failing policy and the batch's rest, or a whole batch after it.
	gapKeys map[assumptions.TableKey]int
}

// Run streams model points from src through the engine. Memory use depends
// on the batch size, worker count and number of groups, not on the number
// of policies.
//
// Totals are deterministic: each batch is summed in input order by one
// worker, and batch totals are merged in batch order, so results are
// bit-for-bit identical for any worker count. The batch size is part of
// the run definition: changing it changes the order of floating-point
// additions, which can move totals at the level of rounding (~1e-12).
func (e *Engine) Run(ctx context.Context, src Source, opt RunOptions) (RunResult, error) {
	if err := CheckRunSizes(opt.Workers, opt.BatchSize); err != nil {
		return RunResult{}, err
	}
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	size := opt.BatchSize
	if size <= 0 {
		size = DefaultBatchSize
	}
	if err := e.CheckInFlight(workers, size, opt); err != nil {
		return RunResult{}, err
	}
	groups := &groupLimit{each: e.AggregateBytes()}
	inFlight := 2 * workers * size // the batches in flight hold up to this many groups' aggregates
	detailHeld := e.detailHeld(workers, size, opt)
	groupOf := opt.GroupBy
	if groupOf == nil {
		groupOf = func(ModelPoint) string { return TotalGroup }
	}
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan *batch)
	done := make(chan *batch)
	slots := make(chan struct{}, 2*workers) // bounds batches in flight
	// gapAt is the first batch (by seq) a policy failed in on a keyed
	// table's missing block: the batches after it are only counted.
	var gapAt atomic.Int64
	gapAt.Store(math.MaxInt64)

	// Workers: project each batch into batch-local aggregates.
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cf := e.NewCashFlows()
			for bt := range jobs {
				if e.projectBatch(bt, cf, groupOf, opt, &gapAt, detailHeld) {
					cf = e.NewCashFlows() // a panic may have left the buffer half-written
				}
				done <- bt
			}
		}()
	}

	// Reader: read batches from src.
	var readErr error
	go func() {
		defer close(jobs)
		defer func() { // before close(jobs), so the collector sees readErr
			if r := recover(); r != nil {
				readErr = fmt.Errorf("reading the in-force: internal error: %v\n%s", r, debug.Stack())
				cancel()
			}
		}()
		for seq := 0; ; seq++ {
			mps := make([]ModelPoint, 0, size)
			for len(mps) < size {
				mp, err := src.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					readErr = err
					cancel()
					return
				}
				mps = append(mps, mp)
			}
			if len(mps) == 0 {
				return
			}
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			select {
			case jobs <- &batch{seq: seq, mps: mps}:
			case <-ctx.Done():
				return
			}
			if len(mps) < size {
				return
			}
		}
	}()
	go func() { wg.Wait(); close(done) }() // cannot panic: no recover (the archtest's allowlist)

	// Collector: merge batches in order. A policy failing on a keyed
	// table's missing block is the run's error, but the reader goes on,
	// so the batches after it count the policies with its combination
	// (gap); any other error stops the run.
	res := RunResult{Groups: map[string]*Aggregate{TotalGroup: NewAggregate(e.n)}}
	pending := map[int]*batch{}
	next := 0
	var runErr, recordErr error
	var gap *TableGapError
	for bt := range done {
		if runErr != nil && gap == nil {
			continue // drain
		}
		pending[bt.seq] = bt
		for {
			cur, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			next++
			<-slots
			if gap != nil {
				gap.countSame(cur.gapKeys)
				continue
			}
			if runErr = cur.err; runErr != nil {
				if gap = tableGap(runErr, ""); gap != nil {
					runErr = gap
					gap.countSame(cur.gapKeys)
					gap.More-- // the failing policy itself
					continue
				}
				cancel()
				break
			}
			if recordErr == nil {
				recordErr = cur.recordErr
			}
			if recordErr != nil {
				continue
			}
			if runErr = safeMerge(res, cur, opt, e.n, groups, inFlight); runErr != nil {
				cancel()
				break
			}
		}
	}
	if readErr != nil && gap == nil { // a read error is after the gap's policy in the file
		return RunResult{}, readErr
	}
	if gap != nil {
		gap.More = max(gap.More, 0) // a policy failing on another life's key (a rider's, a second life's) is not counted
	}
	if runErr != nil {
		return RunResult{}, runErr
	}
	if err := parent.Err(); err != nil { // stopped by the caller: the result is incomplete
		return RunResult{}, err
	}
	if recordErr != nil {
		return RunResult{}, recordErr
	}
	return res, nil
}

// CheckRunSizes checks a run's workers and batch size against their limits
// (yamlx.MaxWorkers, yamlx.MaxBatch) before anything is allocated for them,
// and refuses a negative worker count (0 is every CPU).
func CheckRunSizes(workers, batch int) error {
	if err := yamlx.AtLeastInt("workers", workers, 0); err != nil {
		return fmt.Errorf("%w (-workers, or workers in the run file); 0 uses every CPU", err)
	}
	if workers > yamlx.MaxWorkers {
		return yamlx.OverLimit("workers", workers, yamlx.MaxWorkers, "use fewer workers (-workers, or workers in the run file); 0 uses every CPU")
	}
	if batch > yamlx.MaxBatch {
		return yamlx.OverLimit("batch", batch, yamlx.MaxBatch, fmt.Sprintf("use a smaller batch (-batch); the default is %d", DefaultBatchSize))
	}
	return nil
}

// projectBatch projects one batch into its batch-local aggregates. A panic
// while projecting a policy becomes the batch's error, naming the policy,
// and the batch still goes to the collector: recovering at the worker's top
// would drop the batch, and the collector, merging in sequence, would wait
// for it forever. It reports whether it recovered from a panic.
//
// A batch after the first batch with a policy whose keyed table has no
// block for it (gapAt) is not projected: its records are counted by table
// key (gapKeys). In a batch, that policy and the ones after it are counted
// so too.
//
// A result that is not a finite number is the batch's error, naming the
// record (nonfinite.go): its summary as each record is projected, the
// detail kept, and once the batch is projected, its group aggregates.
func (e *Engine) projectBatch(bt *batch, cf *CashFlows, groupOf func(ModelPoint) string, opt RunOptions, gapAt *atomic.Int64, detailHeld int) (panicked bool) {
	var id string
	defer func() {
		if r := recover(); r != nil {
			bt.err = fmt.Errorf("%s: internal error: %v\n%s", id, r, debug.Stack())
			panicked = true
		}
		bt.mps = nil
	}()
	bt.groups = map[string]*Aggregate{}
	if int64(bt.seq) > gapAt.Load() {
		bt.gapKeys = addGapKeys(nil, bt.mps)
		return false
	}
	check := !skipFiniteCheck.Load() // SetNonFiniteCheckForTest
	for i, mp := range bt.mps {
		id = mp.ID
		if p := panicOn.Load(); p != nil && *p == id {
			panic("test panic (SetPanicForTest)")
		}
		cf.mayStop = opt.Detail == nil || opt.DetailValues || !opt.Detail(mp) // a policy's monthly detail has every month as projected
		cf.lazy = true                                                        // its item columns are read by addItems and cloneItems only
		s, err := e.ProjectInto(mp, cf)
		cf.lazy = false
		if err != nil {
			if opt.OnProjectionError != nil {
				opt.OnProjectionError(mp, err)
			}
			if opt.DeferProjectionError != nil && opt.DeferProjectionError(mp, err) {
				if bt.recordErr == nil {
					bt.recordErr = err
				}
				continue
			}
			if g := tableGap(err, mp.ID); g != nil {
				err = g
				bt.gapKeys = addGapKeys(nil, bt.mps[i:])
				for at := gapAt.Load(); int64(bt.seq) < at && !gapAt.CompareAndSwap(at, int64(bt.seq)); at = gapAt.Load() {
				}
			}
			bt.err = err
			return false
		}
		if name, _ := summaryNonFinite(&s); check && name != "" { // a value no aggregate adds up (nonfinite.go)
			bt.err = e.recordNonFinite(&mp, cf, &s)
			return false
		}
		key := groupOf(s.ModelPoint)
		g := bt.groups[key]
		if g == nil {
			g = NewAggregate(e.n)
			bt.groups[key] = g
		}
		g.AddPolicy(cf, s)
		if e.commissionYear1 {
			if err = e.addYear1(g, cf, &mp); err != nil {
				bt.err = fmt.Errorf("%s: %w", mp.ID, err)
				return false
			}
		}
		if e.deathCashValue {
			addDeathCash(g, cf)
		}
		if e.deathBenefitInForce {
			if err = e.addDBInForce(g, cf, &mp); err != nil {
				bt.err = fmt.Errorf("%s: %w", mp.ID, err)
				return false
			}
		}
		if opt.OnPolicy != nil {
			bt.sums = append(bt.sums, s)
		}
		if opt.Detail != nil && opt.DetailValues && opt.Detail(s.ModelPoint) {
			bt.values = append(bt.values, RecordValues{ModelPointID: mp.ID, Summary: s})
			v := &bt.values[len(bt.values)-1]
			v.copyFrom(cf)
			if opt.RecordMeasure != nil {
				one := NewAggregate(e.n)
				one.AddPolicy(cf, s)
				if e.commissionYear1 {
					if err = e.addYear1(one, cf, &mp); err != nil {
						bt.err = fmt.Errorf("%s: %w", mp.ID, err)
						return false
					}
				}
				if e.deathCashValue {
					addDeathCash(one, cf)
				}
				if e.deathBenefitInForce {
					if err = e.addDBInForce(one, cf, &mp); err != nil {
						bt.err = fmt.Errorf("%s: %w", mp.ID, err)
						return false
					}
				}
				pm := mp // as projected: its durations set (ProjectInto prepares its own copy)
				if err = e.prepare(&pm); err == nil {
					v.Measures, err = opt.RecordMeasure(one, &pm)
				}
				if err != nil {
					bt.err = fmt.Errorf("%s: %w", mp.ID, err)
					return false
				}
			}
			if name, x := valuesNonFinite(v); check && name != "" {
				bt.err = e.nonFiniteError(&mp, name, -1, x)
				return false
			}
		} else if opt.Detail != nil && opt.Detail(s.ModelPoint) {
			if ne := e.recordNonFinite(&mp, cf, nil); check && ne != nil { // its monthly detail is written as it is
				bt.err = ne
				return false
			}
			d := Result{ModelPointID: mp.ID, ModelPoint: s.ModelPoint, PV: s.PV, EndInForce: s.EndInForce, Summary: s}
			d.Flows = cloneCashFlows(cf)
			if err := e.checkDetail(&d.Flows, detailHeld); err != nil { // before it is queued
				bt.err = fmt.Errorf("%s: %w", mp.ID, err)
				return false
			}
			bt.details = append(bt.details, d)
		}
	}
	if !check {
		return false
	}
	if err := e.checkBatchFinite(bt, cf, opt); err != nil { // the columns added up, once a batch
		bt.err = err
	}
	return false
}

// panicOn is the policy ID a run panics on, for tests (SetPanicForTest).
var panicOn atomic.Pointer[string]

// SetPanicForTest makes Run panic inside a worker when it reaches the policy
// id, as an internal error would; "" turns it off. It returns a function that
// restores the previous setting. For tests only: the panic recovery tests here
// and in the GUI.
func SetPanicForTest(id string) (restore func()) {
	prev := panicOn.Load()
	if id == "" {
		panicOn.Store(nil)
	} else {
		panicOn.Store(&id)
	}
	return func() { panicOn.Store(prev) }
}

// safeMerge is mergeBatch with a panic in it (in OnPolicy, OnDetail or
// OnValues, the caller's writers) turned into the run's error, so the run
// stops and drains its workers instead of leaving them blocked.
func safeMerge(res RunResult, bt *batch, opt RunOptions, n int, groups *groupLimit, inFlight int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v\n%s", r, debug.Stack())
		}
	}()
	return mergeBatch(res, bt, opt, n, groups, inFlight)
}

func mergeBatch(res RunResult, bt *batch, opt RunOptions, n int, groups *groupLimit, inFlight int) error {
	keys := make([]string, 0, len(bt.groups))
	for k := range bt.groups {
		keys = append(keys, k)
	}
	sort.Strings(keys) // fixed merge order
	if err := checkGroups(res, keys, opt, groups.max(), inFlight); err != nil {
		return err
	}
	for _, k := range keys {
		g := res.Groups[k]
		if g == nil {
			g = NewAggregate(n)
			res.Groups[k] = g
		}
		g.Merge(bt.groups[k])
		if k != TotalGroup {
			res.Groups[TotalGroup].Merge(bt.groups[k])
		}
	}
	if groups.grew(res.Groups[TotalGroup]) { // a feature's storage the groups now hold: count it
		if err := checkGroups(res, nil, opt, groups.max(), inFlight); err != nil {
			return err
		}
	}
	if opt.OnBatch != nil {
		records := 0
		for _, g := range bt.groups {
			records += g.Records
		}
		opt.OnBatch(records)
	}
	if opt.OnPolicy != nil {
		for _, s := range bt.sums {
			if err := opt.OnPolicy(s); err != nil {
				return err
			}
		}
	}
	if opt.OnDetail != nil {
		for _, d := range bt.details {
			if err := opt.OnDetail(d); err != nil {
				return fmt.Errorf("%s: %w", d.ModelPointID, err)
			}
		}
	}
	if opt.OnValues != nil {
		for i := range bt.values {
			if err := opt.OnValues(bt.values[i]); err != nil {
				return fmt.Errorf("%s: %w", bt.values[i].ModelPointID, err)
			}
		}
	}
	return nil
}

// cloneCashFlows is a deep copy of c, but for its working space.
func cloneCashFlows(c *CashFlows) CashFlows {
	out := CashFlows{Product: c.Product, Timing: c.Timing, RolledPremiumsPaid: c.RolledPremiumsPaid, RolledPremiumsMonth: c.RolledPremiumsMonth, Ceded: cloneCeded(c.Ceded), Annuity: c.Annuity.clone(), FIA: c.FIA.clone(), Par: c.Par.clone(),
		SG: c.SG.clone(), GLWB: c.GLWB.clone(), Endowment: c.Endowment.clone(), ETI: c.ETI.clone(), DeferredPremium: c.DeferredPremium.clone(), PUAReserve: c.PUAReserve.clone(), ULStat: c.ULStat.clone(), NPR: c.NPR.clone(), ISWL: c.ISWL.clone(), Riders: c.Riders.clone(),
		Loans: c.Loans.clone(), Grace: c.Grace.clone(), Bonus: c.Bonus.clone(), Caps: c.Caps.clone(), RolledAV: c.RolledAV.clone(),
		CARVM: c.CARVM.clone()}
	out.Chargebacks, out.written, out.horizon = c.Chargebacks, c.written, c.horizon
	cashFlowCols.clone(&out, c)
	out.Items, out.items = cloneItems(c.Items), nil
	return out
}

func cloneCeded(c []CededFlows) []CededFlows {
	if c == nil {
		return nil
	}
	out := make([]CededFlows, len(c))
	for i := range c {
		out[i] = c[i].clone()
	}
	return out
}

// AVAggregate is the account value roll-forward of a group's account value
// policies, by month (CashFlows' columns, added up): AccountValue =
// AccountValueBOM + AVPremiums − FrontEndLoads + PremiumBonuses −
// AVDeficitRepaid + InterestCredited − COICharges − PolicyFees −
// Per1000Charges − MEFees − RiderFees − AssetFees − LivingBenefitFees −
// ArrearsFees − AVPartialWithdrawals + MCVTopUp − DeathAV − SurrenderAV −
// MaturityAV − AnnuitizationAV − LapseAV + AVTransfers (+
// ISWL.IncreasedFaceCVChange),
// with the Aggregate's AccountValue and AnnuitizationAV, which only these
// policies have. AVPremiums are the premiums the accounts receive
// (Premiums hold riders' and other products' too), AVPartialWithdrawals
// the accounts' (PartialWithdrawals hold a par policy's accumulation
// withdrawals too). On surrender, SurrenderAV = the cash value paid on full
// surrender + SurrenderCharges − MVA.
type AVAggregate struct {
	AccountValueBOM, AVPremiums, FrontEndLoads, PremiumBonuses, AVDeficitRepaid, InterestCredited []float64
	COICharges, PolicyFees, Per1000Charges, MEFees, RiderFees, AssetFees, LivingBenefitFees       []float64
	ArrearsFees, AVPartialWithdrawals, DeathAV, SurrenderAV, MaturityAV, LapseAV, AVTransfers     []float64
	SurrenderCharges, MVA                                                                         []float64
	// MCVTopUp is what an FDA's or FIA's guaranteed minimum cash value adds to the
	// account value of the contracts leaving (CashFlows.MCVTopUp); 0 for
	// other products.
	MCVTopUp []float64
}

// avAggCols are AVAggregate's monthly columns.
var avAggCols = colSet[AVAggregate]{
	{"AccountValueBOM", func(a *AVAggregate) *[]float64 { return &a.AccountValueBOM }, nil},
	{"AVPremiums", func(a *AVAggregate) *[]float64 { return &a.AVPremiums }, nil},
	{"FrontEndLoads", func(a *AVAggregate) *[]float64 { return &a.FrontEndLoads }, nil},
	{"PremiumBonuses", func(a *AVAggregate) *[]float64 { return &a.PremiumBonuses }, nil},
	{"AVDeficitRepaid", func(a *AVAggregate) *[]float64 { return &a.AVDeficitRepaid }, nil},
	{"InterestCredited", func(a *AVAggregate) *[]float64 { return &a.InterestCredited }, nil},
	{"COICharges", func(a *AVAggregate) *[]float64 { return &a.COICharges }, nil},
	{"PolicyFees", func(a *AVAggregate) *[]float64 { return &a.PolicyFees }, nil},
	{"Per1000Charges", func(a *AVAggregate) *[]float64 { return &a.Per1000Charges }, nil},
	{"MEFees", func(a *AVAggregate) *[]float64 { return &a.MEFees }, nil},
	{"RiderFees", func(a *AVAggregate) *[]float64 { return &a.RiderFees }, nil},
	{"AssetFees", func(a *AVAggregate) *[]float64 { return &a.AssetFees }, nil},
	{"LivingBenefitFees", func(a *AVAggregate) *[]float64 { return &a.LivingBenefitFees }, nil},
	{"ArrearsFees", func(a *AVAggregate) *[]float64 { return &a.ArrearsFees }, nil},
	{"AVPartialWithdrawals", func(a *AVAggregate) *[]float64 { return &a.AVPartialWithdrawals }, nil},
	{"DeathAV", func(a *AVAggregate) *[]float64 { return &a.DeathAV }, nil},
	{"SurrenderAV", func(a *AVAggregate) *[]float64 { return &a.SurrenderAV }, nil},
	{"MaturityAV", func(a *AVAggregate) *[]float64 { return &a.MaturityAV }, nil},
	{"LapseAV", func(a *AVAggregate) *[]float64 { return &a.LapseAV }, nil},
	{"AVTransfers", func(a *AVAggregate) *[]float64 { return &a.AVTransfers }, nil},
	{"SurrenderCharges", func(a *AVAggregate) *[]float64 { return &a.SurrenderCharges }, nil},
	{"MVA", func(a *AVAggregate) *[]float64 { return &a.MVA }, nil},
	{"MCVTopUp", func(a *AVAggregate) *[]float64 { return &a.MCVTopUp }, nil},
}

// avPairs add an account value policy's roll-forward columns into the
// group's: every one is CashFlows' of the same name, in the account value
// group but SurrenderCharges and MVA (grpUL, which every account value
// product writes with its surrenders) and MCVTopUp (grpMinimum, an FDA's or FIA's:
// +0 for a policy that does not write it, as reset clears it).
var avPairs = pairsByName(avAggCols, cashFlowCols)
