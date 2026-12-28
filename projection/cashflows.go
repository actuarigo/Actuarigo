package projection

import (
	"fmt"
	"math"
	"sync/atomic"
	"time"
)

// CashFlows holds one value per projection month.
type CashFlows struct {
	PeriodStart   []time.Time // zero if no valuation date was given
	PolicyYear    []int
	AttainedAge   []int
	QxTable       []float64 // rate read from the table
	ImproveFactor []float64 // mortality improvement factor
	QxAnnual      []float64 // table × scalar × improvement + additive (× deterioration in post-level term), within [0, 1]
	QxMonthly     []float64
	Deterioration []float64 // post-level-term mortality deterioration factor (1 otherwise)
	InForce       []float64 // start of month
	Deaths        []float64
	Lapses        []float64
	Expiries      []float64 // policies whose cover ends at the end of month t (term)
	// MaturityCount is the policies maturing at the end of month t (an
	// endowment's term end, a maturity age, a universal life's maturity),
	// paid Maturities; CIClaimants the policies leaving the base on an
	// accelerated CI claim (riders.go). With Deaths, Lapses (status moves
	// to ETI in it), Expiries and Annuitizations they roll InForce
	// forward.
	MaturityCount, CIClaimants []float64
	WxBase                     []float64 // premium-paying lapse rate for the policy year, before scalar and additive
	WxAnnual                   []float64 // base × scalar + additive, within [0, 1]
	WxMonthly                  []float64
	JumpRatio                  []float64 // ART premium jump ratio at the anniversary at the end of month t (0 otherwise)
	ShockLapses                []float64 // post-level-term shock lapses at the end of month t (included in Lapses)
	ARTRate                    []float64 // ART premium rate per 1,000 in the post-level-term period (0 otherwise)
	Face                       []float64 // full face per policy
	GradeFactor                []float64 // share of face paid on death (1 when not graded)
	ROPAmount                  []float64 // accumulated premiums per policy at mid-month (0 when ROP is off)
	DeathBenefit               []float64 // benefit per policy on death in the month
	DeathBenefitBOM            []float64 // the same at the start of the month, before projected premiums and withdrawals
	PremiumDue                 []bool
	Premiums                   []float64
	// RolledPremiumsPaid is the unaccumulated base premium history per
	// surviving original policy at the start of RolledPremiumsMonth.
	// Traditional projections capture it only for Engine.ForRoll.
	RolledPremiumsPaid  float64
	RolledPremiumsMonth int
	// FrontEndLoads and PremiumBonuses are an account value contract's
	// front-end load kept from its premiums and the bonus credited on them
	// (premium.go); zero for other products. Premiums are gross of both.
	FrontEndLoads  []float64
	PremiumBonuses []float64
	// CashValue is the cash surrender value per policy: for traditional life
	// at the end of month t (surrenders are paid at τ, linear between the
	// values at the start and the end of the month); for account value
	// contracts at τ, what a surrender in month t is paid.
	CashValue []float64
	// CashValueEOM is the cash value per policy at the end of month t (the
	// cash_value_per_policy_eom column): for traditional life CashValue; for
	// account value contracts the value at the month-end
	// (CashValueResult.PaidEnd), holding no flow of month t+1.
	CashValueEOM []float64
	// CashValueBOM is the cash value per policy at the start of month t,
	// what a YRT net amount at risk less the cash value deducts: for
	// traditional life the base cash value with the PUA (attached bonus)
	// cash value, not the dividend accumulations (the end of month t−1's,
	// or the valuation date's); for account value contracts the cash value
	// at the end of month t−1 (CashValueResult.PaidEnd, before month t's
	// premium), the opening one in month 0.
	CashValueBOM []float64
	// CashValueInForce is the cash value of every policy in force at the end
	// of month t: the policies × CashValue, with extended term's and a
	// participating policy's values (account value contracts: the policies
	// staying × CashValueEOM).
	CashValueInForce []float64
	Surrenders       []float64 // cash paid on surrender in month t
	DeathBenefits    []float64

	// Payout annuities (zero for life policies).
	AnnuityDue      []bool    // a payment falls due on the 1st of month t (paid at τ of it, annuityschedule.go)
	AnnuityPayments []float64 // paid in month t
	CertainInForce  []float64 // contracts whose annuitant has died, paid to the end of the certain period, at the start of month t
	// Annuity holds the payout annuity's states, deaths per life, refunds
	// and deferral death benefits (annuity.go); nil for other products.
	Annuity *AnnuityFlows

	// Account value products (FDA, FIA, UL, ISWL, IUL; zero for other
	// products, except PartialWithdrawals, which a par policy's accumulation
	// withdrawals fill), all policies. Surrenders include PartialWithdrawals.
	CreditedRate       []float64 // annual rate credited in month t
	AccountValueBOM    []float64 // start of month t
	InterestCredited   []float64
	PartialWithdrawals []float64
	// Annuitizations are the contracts that annuitize in month t and
	// AnnuitizationAV their account value, paid out that month as an
	// annuitization benefit (the amount that buys the payout; no payout is
	// projected): a cash flow at Timing.Annuitizations, in Net.
	Annuitizations   []float64
	AnnuitizationAV  []float64
	SurrenderCharges []float64 // account value released on surrender less the cash value paid before any MVA
	// MVA is the market value adjustment paid on surrender and, for an
	// FIA, partial withdrawals. It is the amount paid less the amount
	// that would be paid at an adjustment of 0. A negative adjustment
	// reduces the payment.
	MVA          []float64
	AccountValue []float64 // end of month t
	// The account value roll-forward, all policies (account value
	// products; 0 for others): AccountValue = AccountValueBOM + AVPremiums −
	// FrontEndLoads + PremiumBonuses − AVDeficitRepaid + InterestCredited
	// − COICharges − PolicyFees − Per1000Charges − MEFees − RiderFees −
	// AssetFees − LivingBenefitFees − ArrearsFees − PartialWithdrawals +
	// MCVTopUp − DeathAV − SurrenderAV − MaturityAV − AnnuitizationAV −
	// LapseAV + AVTransfers (+ an ISWL's increased sum assured's cash value,
	// ISWLFlows.IncreasedFaceCVChange). MCVTopUp is what an FDA's or FIA's
	// guaranteed minimum cash value adds at τ to the account value of the
	// contracts leaving (writeMinimumAtExits, fda.go): with it, DeathAV,
	// SurrenderAV, MaturityAV, AnnuitizationAV and LapseAV are what those
	// exits are paid out of, and surrender charges are never negative for
	// the minimum; 0 for every other product. AVDeficitRepaid is what the
	// accounts pay toward a guarantee deficit; the fees are as deducted
	// (AccountValueFlows); DeathAV, SurrenderAV, MaturityAV and LapseAV the
	// account value released by the policies dying, surrendering, maturing
	// and lapsing at a zero account value or in default; AVPremiums the
	// premiums the accounts receive (Premiums but riders'), and
	// AVPartialWithdrawals the accounts' PartialWithdrawals; AVTransfers the
	// value moved out of the accounts other than by those (an ISWL's
	// conversion, negative; policy loan collateral moves are inside the
	// account value and net to 0).
	AVPremiums, AVPartialWithdrawals, AVDeficitRepaid, MEFees, RiderFees, AssetFees, LivingBenefitFees, ArrearsFees []float64
	DeathAV, SurrenderAV, MaturityAV, LapseAV, AVTransfers                                                          []float64
	MCVTopUp                                                                                                        []float64

	// Account value products (zero for other products), all policies: the
	// account value's COI, per-policy fee and charge per 1,000 of face.
	// Universal life (zero for other products): the net amount
	// at risk per policy at the start of the month and whether the corridor
	// sets the death benefit (1 or 0). Every product: Maturities, what is
	// paid on maturity, inside Surrenders (a universal life's account value,
	// an endowment's maturity and survival benefits, a participating
	// policy's dividend values then, a term policy's return of premium at
	// expiry, ETI pure endowments; the policies maturing are
	// MaturityCount).
	COICharges      []float64
	PolicyFees      []float64
	Per1000Charges  []float64
	NetAmountAtRisk []float64
	CorridorBinding []float64
	Maturities      []float64

	// Commissions and expenses (expenses.go), each paid at its Timing.
	ExpenseFlows
	// Discount factors to the projection start: Discount v^((t+τ)/12) at
	// the timing (τ) of death benefits, every flow's on every product (the
	// run's cash_flow_timing); DiscountBOM v^(t/12) at the start of month t
	// and DiscountEOM v^((t+1)/12) at its end, which the reinsurance
	// settlements and the modco adjustment are discounted at.
	Discount    []float64
	DiscountBOM []float64
	DiscountEOM []float64

	// FIA is a fixed indexed annuity's own results (fia.go); nil for other
	// products.
	FIA *FIAFlows

	// Reserves held for the policies in force at the end of month t, from
	// the reserve basis (zero when none is set).
	Reserves []float64
	// CARVM is the binding stream of a us_stat CARVM reserve
	// (deferredvaluation.go): made by the reserve basis that writes it
	// (CashFlows.CARVMColumns), nil on every other line.
	CARVM *CARVMFlows
	// DeficiencyReserves and CashValueFloorExcess are a US statutory
	// reserve's adjustments for the policies in force at the end of month t,
	// both inside Reserves (reserves/us_stat_life_adjust.go): the deficiency
	// reserve and what the floor at the cash value adds. Written (group
	// grpStatAdjust) only for a policy whose us_stat band sets them
	// (StatAdjustments).
	DeficiencyReserves, CashValueFloorExcess []float64
	// DeferredPremium is the reserve basis' deferred premium asset (the US
	// statutory mean reserve's, columns.go); nil unless the basis writes
	// it.
	DeferredPremium *DeferredPremiumFlows
	// ULStat is a US statutory UL reserve's parts (the Model 585 reserve
	// and the Model 830 §7 secondary guarantee reserve, columns.go); nil
	// unless the basis writes them.
	ULStat *ULStatFlows
	// NPR is a VM-20 net premium reserve's reinsurance credit and policy
	// minimum NPR (columns.go); nil unless the basis writes them
	// (ReserveCreditBasis).
	NPR *NPRFlows

	// SG is a universal life policy's secondary guarantee results (ulsg.go);
	// nil without secondary guarantees.
	SG *SGFlows
	// GLWB is an FDA's or FIA's GLWB rider results (glwb.go); nil for a
	// contract without one.
	GLWB *GLWBFlows

	// ETI is a traditional policy's extended term insurance columns
	// (eti.go); nil unless it elects ETI.
	ETI *ETIFlows
	// Endowment is an endowment's survival benefits and policies maturing
	// (endowment.go); nil for other products.
	Endowment *EndowmentFlows

	// ISWL is an interest-sensitive whole life policy's own results
	// (iswl.go); nil for other products.
	ISWL *ISWLFlows

	// Loans is a policy's loan columns (loans.go); nil for a line without a
	// policy_loans block. New loans are outgo and the netting income, both
	// beside the gross benefit columns.
	Loans *LoanFlows
	// Grace is a UL or IUL policy's grace period columns (ul.go); nil for
	// a line without universal_life.grace_period_months above 0.
	Grace *GraceFlows
	// Bonus is a UL or IUL policy's account value bonus column (ul.go);
	// nil for a line without account_value_bonus_pct_by_policy_year.
	Bonus *BonusFlows
	// Caps is a UL or IUL policy's guaranteed maximum charge columns
	// (ulcaps.go); nil for a policy whose basis sets no maximum.
	Caps *ChargeCapFlows

	// Par holds a participating policy's dividend columns (dividends.go);
	// nil for a line without a dividends block. Its PUA death benefits,
	// accumulation payouts and terminal dividends are inside DeathBenefits
	// and Surrenders, and its premium reductions are netted from Premiums;
	// only its cash dividends (DividendsCash) are outgo of their own.
	Par *ParFlows

	// RolledAV is an account value contract's state at the start of the
	// month a rolled snapshot asks for (Engine.ForRoll, rolled.go): written
	// only on a roll; nil without one.
	RolledAV *RolledAccountValue

	// Riders holds the riders' columns (riders.go); nil for a policy with
	// none. Their premiums, death claims, commissions and expenses are
	// inside the base's columns; their living claims (Riders.Claims) are
	// outgo of their own.
	Riders *RiderFlows

	// Product is the product type the flows are for (one of ProductTypes),
	// set by the product's projection.
	Product string
	// Timing is when in the month each column is paid, set by the
	// product's projection.
	Timing Timing
	// Ceded holds the flows ceded under each of the line's reinsurance
	// treaties (reinsurance.go), in file order; nil when the line has none.
	Ceded []CededFlows

	// horizon is the lapse at the horizon's payment (horizon.go); zero
	// without one.
	horizon horizonPayment

	// fullSurrenders is the part of Surrenders paid on full surrender (all
	// of it but for partial withdrawals and maturities), kept apart so the
	// PV of each part is added up on its own.
	fullSurrenders []float64

	// deathCash is the cash value at death of an account value contract's
	// deaths in each month (setDeathCash, deathcash.go), an amount: written
	// in full with its surrender charges (grpUL) and only when the engine
	// totals it (SetDeathCashValue). Not a column: made only then, so no
	// other run allocates it; read by addDeathCash, added by mergePool.
	deathCash []float64
	// surrenderMVAGains is the positive MVA paid on full surrender in each
	// month, made and read with deathCash.
	surrenderMVAGains []float64

	// written is the column groups written since the last reset: the
	// written-set flags (cashFlowGroups); full those reset named, written
	// in every month.
	written, full colGroup

	// mayStop lets the traditional and account value month loops stop
	// once nothing is in force, writing the months left as none
	// (endTraditional, endAccountValue in avstop.go): every column a total
	// over the policies is as projected, the per-policy values (rates,
	// face, cash or account value per policy) are 0 there. SPIA does not
	// stop. Engine.Run sets it on a policy whose monthly detail is not
	// wanted; off, every month is as projected. reset keeps it, and a GLWB
	// cell's withdrawing pools take the cell's.
	mayStop bool

	nf    NonforfeitureSchedule // working space for the nonforfeiture basis
	cvs   *cashValueScratch     // working space for fixed deferred annuities; nil until one is projected
	pools *CashFlows            // working space for a GLWB cell's withdrawing pool (glwbpools.go); nil until one is projected
	ann   *annuityScratch       // working space for payout annuities; nil until one is projected
	steps *tradSteps            // working space: the traditional loop's steps; nil until one is projected
	items []itemStep            // working space: an account value pass's expense and commission items' steps (expenseitems.go)

	// PUAReserve is the paid-up additions reserve inside Reserves; nil without additions.
	PUAReserve *PUAReserveFlows
}

// colGroup is one of CashFlows' column groups (cashFlowGroups), a bit in
// CashFlows.written: the written-set flags.
type colGroup uint16

// The column groups. Each column is in exactly one (TestColumnSets).
const (
	grpCore               colGroup = 1 << iota // every product's month loop writes them in every month
	grpDecrements                              // the surrender decrement: traditional life and account value products
	grpTraditional                             // traditional life: the ART rate
	grpPLT                                     // post-level term: the jump ratio and shock lapses (pltPolicy)
	grpROP                                     // the return of premium amount: traditional life and payout annuities
	grpFace                                    // the face: life products
	grpCashValues                              // cash values and surrenders
	grpExits                                   // expiries and maturities, in some months
	grpPartialWithdrawals                      // partial withdrawals: account value products, participating accumulation withdrawals
	grpAnnuity                                 // annuity payments: payout annuities, GLWB riders
	grpAccountValue                            // the account value roll-forward: account value products (copyShared)
	grpUL                                      // the universal life charges and surrender charges
	grpReserves                                // the reserves, from the reserve method
	grpMinimum                                 // the guaranteed minimum cash value's top-up at exits: an FDA's or FIA's (writeMinimumAtExits)
	grpStatAdjust                              // a US statutory reserve's deficiency reserve and cash value floor (StatAdjustments)

	grpAll = 1<<iota - 1
)

// cashFlowGroups are CashFlows' monthly columns, in groups. A projection
// resets the buffer naming the groups it writes in every month (reset),
// and marks any other group it writes (mark): reset clears only the groups
// the last policy wrote that this one does not write in full, and AddPolicy
// adds only the groups this policy wrote. A group not written is exactly
// +0 (checkWritten, run on the golden lines), so skipping it moves no
// total: an aggregate cell is never −0. The optional sub-structs (Annuity,
// Par, Riders and the others) and Ceded are each handled by their own set,
// where the buffer keeps or drops them.
var cashFlowGroups = [...]struct {
	group colGroup
	cols  colSet[CashFlows]
}{
	{grpCore, colSet[CashFlows]{
		sliceCol("PeriodStart", func(c *CashFlows) *[]time.Time { return &c.PeriodStart }),
		sliceCol("PolicyYear", func(c *CashFlows) *[]int { return &c.PolicyYear }),
		sliceCol("AttainedAge", func(c *CashFlows) *[]int { return &c.AttainedAge }),
		sliceCol("PremiumDue", func(c *CashFlows) *[]bool { return &c.PremiumDue }),
		{"QxTable", func(c *CashFlows) *[]float64 { return &c.QxTable }, nil},
		{"ImproveFactor", func(c *CashFlows) *[]float64 { return &c.ImproveFactor }, nil},
		{"QxAnnual", func(c *CashFlows) *[]float64 { return &c.QxAnnual }, nil},
		{"QxMonthly", func(c *CashFlows) *[]float64 { return &c.QxMonthly }, nil},
		{"Deterioration", func(c *CashFlows) *[]float64 { return &c.Deterioration }, nil},
		{"InForce", func(c *CashFlows) *[]float64 { return &c.InForce }, nil},
		{"Deaths", func(c *CashFlows) *[]float64 { return &c.Deaths }, nil},
		{"DeathBenefit", func(c *CashFlows) *[]float64 { return &c.DeathBenefit }, nil},
		{"DeathBenefitBOM", func(c *CashFlows) *[]float64 { return &c.DeathBenefitBOM }, nil},
		{"Premiums", func(c *CashFlows) *[]float64 { return &c.Premiums }, nil},
		{"DeathBenefits", func(c *CashFlows) *[]float64 { return &c.DeathBenefits }, nil},
		{"Discount", func(c *CashFlows) *[]float64 { return &c.Discount }, nil},
		{"DiscountBOM", func(c *CashFlows) *[]float64 { return &c.DiscountBOM }, nil},
		{"DiscountEOM", func(c *CashFlows) *[]float64 { return &c.DiscountEOM }, nil},
		embed("ExpenseFlows", func(c *CashFlows) *ExpenseFlows { return &c.ExpenseFlows }, expenseCols),
	}},
	{grpDecrements, colSet[CashFlows]{
		{"WxBase", func(c *CashFlows) *[]float64 { return &c.WxBase }, nil},
		{"WxAnnual", func(c *CashFlows) *[]float64 { return &c.WxAnnual }, nil},
		{"WxMonthly", func(c *CashFlows) *[]float64 { return &c.WxMonthly }, nil},
		{"Lapses", func(c *CashFlows) *[]float64 { return &c.Lapses }, nil},
		{"GradeFactor", func(c *CashFlows) *[]float64 { return &c.GradeFactor }, nil},
	}},
	{grpTraditional, colSet[CashFlows]{
		{"ARTRate", func(c *CashFlows) *[]float64 { return &c.ARTRate }, nil},
	}},
	{grpPLT, colSet[CashFlows]{
		{"JumpRatio", func(c *CashFlows) *[]float64 { return &c.JumpRatio }, nil},
		{"ShockLapses", func(c *CashFlows) *[]float64 { return &c.ShockLapses }, nil},
	}},
	{grpROP, colSet[CashFlows]{
		{"ROPAmount", func(c *CashFlows) *[]float64 { return &c.ROPAmount }, nil},
	}},
	{grpFace, colSet[CashFlows]{
		{"Face", func(c *CashFlows) *[]float64 { return &c.Face }, nil},
	}},
	{grpCashValues, colSet[CashFlows]{
		{"CashValue", func(c *CashFlows) *[]float64 { return &c.CashValue }, nil},
		{"CashValueEOM", func(c *CashFlows) *[]float64 { return &c.CashValueEOM }, nil},
		{"CashValueBOM", func(c *CashFlows) *[]float64 { return &c.CashValueBOM }, nil},
		{"CashValueInForce", func(c *CashFlows) *[]float64 { return &c.CashValueInForce }, nil},
		{"Surrenders", func(c *CashFlows) *[]float64 { return &c.Surrenders }, nil},
		{"fullSurrenders", func(c *CashFlows) *[]float64 { return &c.fullSurrenders }, nil},
	}},
	{grpExits, colSet[CashFlows]{
		{"Expiries", func(c *CashFlows) *[]float64 { return &c.Expiries }, nil},
		{"Maturities", func(c *CashFlows) *[]float64 { return &c.Maturities }, nil},
		{"MaturityCount", func(c *CashFlows) *[]float64 { return &c.MaturityCount }, nil},
		{"CIClaimants", func(c *CashFlows) *[]float64 { return &c.CIClaimants }, nil},
	}},
	{grpPartialWithdrawals, colSet[CashFlows]{
		{"PartialWithdrawals", func(c *CashFlows) *[]float64 { return &c.PartialWithdrawals }, nil},
	}},
	{grpAnnuity, colSet[CashFlows]{
		sliceCol("AnnuityDue", func(c *CashFlows) *[]bool { return &c.AnnuityDue }),
		{"AnnuityPayments", func(c *CashFlows) *[]float64 { return &c.AnnuityPayments }, nil},
		{"CertainInForce", func(c *CashFlows) *[]float64 { return &c.CertainInForce }, nil},
	}},
	{grpAccountValue, colSet[CashFlows]{
		{"CreditedRate", func(c *CashFlows) *[]float64 { return &c.CreditedRate }, nil},
		{"AccountValueBOM", func(c *CashFlows) *[]float64 { return &c.AccountValueBOM }, nil},
		{"InterestCredited", func(c *CashFlows) *[]float64 { return &c.InterestCredited }, nil},
		{"Annuitizations", func(c *CashFlows) *[]float64 { return &c.Annuitizations }, nil},
		{"AnnuitizationAV", func(c *CashFlows) *[]float64 { return &c.AnnuitizationAV }, nil},
		{"AccountValue", func(c *CashFlows) *[]float64 { return &c.AccountValue }, nil},
		{"FrontEndLoads", func(c *CashFlows) *[]float64 { return &c.FrontEndLoads }, nil},
		{"PremiumBonuses", func(c *CashFlows) *[]float64 { return &c.PremiumBonuses }, nil},
		{"COICharges", func(c *CashFlows) *[]float64 { return &c.COICharges }, nil},
		{"PolicyFees", func(c *CashFlows) *[]float64 { return &c.PolicyFees }, nil},
		{"Per1000Charges", func(c *CashFlows) *[]float64 { return &c.Per1000Charges }, nil},
		{"AVPremiums", func(c *CashFlows) *[]float64 { return &c.AVPremiums }, nil},
		{"AVPartialWithdrawals", func(c *CashFlows) *[]float64 { return &c.AVPartialWithdrawals }, nil},
		{"AVDeficitRepaid", func(c *CashFlows) *[]float64 { return &c.AVDeficitRepaid }, nil},
		{"MEFees", func(c *CashFlows) *[]float64 { return &c.MEFees }, nil},
		{"RiderFees", func(c *CashFlows) *[]float64 { return &c.RiderFees }, nil},
		{"AssetFees", func(c *CashFlows) *[]float64 { return &c.AssetFees }, nil},
		{"LivingBenefitFees", func(c *CashFlows) *[]float64 { return &c.LivingBenefitFees }, nil},
		{"ArrearsFees", func(c *CashFlows) *[]float64 { return &c.ArrearsFees }, nil},
		{"DeathAV", func(c *CashFlows) *[]float64 { return &c.DeathAV }, nil},
		{"SurrenderAV", func(c *CashFlows) *[]float64 { return &c.SurrenderAV }, nil},
		{"MaturityAV", func(c *CashFlows) *[]float64 { return &c.MaturityAV }, nil},
		{"LapseAV", func(c *CashFlows) *[]float64 { return &c.LapseAV }, nil},
		{"AVTransfers", func(c *CashFlows) *[]float64 { return &c.AVTransfers }, nil},
	}},
	{grpUL, colSet[CashFlows]{
		{"SurrenderCharges", func(c *CashFlows) *[]float64 { return &c.SurrenderCharges }, nil},
		{"MVA", func(c *CashFlows) *[]float64 { return &c.MVA }, nil},
		{"NetAmountAtRisk", func(c *CashFlows) *[]float64 { return &c.NetAmountAtRisk }, nil},
		{"CorridorBinding", func(c *CashFlows) *[]float64 { return &c.CorridorBinding }, nil},
	}},
	{grpReserves, colSet[CashFlows]{
		{"Reserves", func(c *CashFlows) *[]float64 { return &c.Reserves }, nil},
	}},
	{grpMinimum, colSet[CashFlows]{
		{"MCVTopUp", func(c *CashFlows) *[]float64 { return &c.MCVTopUp }, nil},
	}},
	{grpStatAdjust, colSet[CashFlows]{
		{"DeficiencyReserves", func(c *CashFlows) *[]float64 { return &c.DeficiencyReserves }, nil},
		{"CashValueFloorExcess", func(c *CashFlows) *[]float64 { return &c.CashValueFloorExcess }, nil},
	}},
}

// cashFlowCols are CashFlows' monthly columns: every group's.
var cashFlowCols = func() colSet[CashFlows] {
	var all colSet[CashFlows]
	for _, g := range cashFlowGroups {
		all = append(all, g.cols...)
	}
	return all
}()

func newCashFlows(n int) CashFlows {
	var c CashFlows
	cashFlowCols.alloc(&c, n)
	c.nf = newNonforfeitureSchedule(n)
	return c
}

// clear zeroes the column groups the last projection wrote that the next
// writes in full (every month), and Ceded's columns.
//
// Of the optional sub-structs it resets only Annuity: the others (Par,
// Endowment, ISWL, Loans, Riders, SG, GLWB, Grace, Bonus, Caps) are kept or
// dropped in projectCashFlows, which sees the engine and the basis that
// decide it, and builds Riders before the product's projection calls this.
func (c *CashFlows) clear(full colGroup) {
	if dirty := c.written &^ full; dirty != 0 {
		for i := range cashFlowGroups {
			if g := &cashFlowGroups[i]; dirty&g.group != 0 {
				g.cols.clear(c)
			}
		}
	}
	for i := range c.Ceded {
		cededCols.clear(&c.Ceded[i])
	}
	c.Product, c.Timing, c.Annuity = "", Timing{}, nil
}

// reset readies the buffer for a projection of n months that writes the
// column groups full in every month: clear when it has n months, else new
// columns. Either way it keeps Ceded and the sub-structs projectCashFlows
// sets before the product's projection (Riders, and Par, Endowment, ISWL
// and Loans when it keeps them), with new columns when the length changes.
// The projection marks any other group it writes (mark).
//
// In verify mode (SetVerifyWrittenSets) it fills the groups written in full
// with NaN, and checkWritten finds any month the projection left.
func (c *CashFlows) reset(n int, full colGroup) {
	c.RolledPremiumsPaid, c.RolledPremiumsMonth = 0, 0
	defer func() {
		c.written, c.full = full, full
		if verifyWritten.Load() {
			c.fillGroups(full)
		}
	}()
	if c.Len() == n {
		c.clear(full)
		return
	}
	keep := *c
	*c = newCashFlows(n)
	c.Ceded, c.mayStop = keep.Ceded, keep.mayStop
	for i := range c.Ceded {
		cededCols.alloc(&c.Ceded[i], n)
	}
	if c.Riders = keep.Riders; c.Riders != nil {
		riderFlowCols.alloc(c.Riders, n)
		for i := range c.Riders.ByRider {
			riderColumnCols.alloc(&c.Riders.ByRider[i], n)
		}
	}
	if c.Par = keep.Par; c.Par != nil {
		parFlowCols.alloc(c.Par, n)
	}
	if c.Endowment = keep.Endowment; c.Endowment != nil {
		endowmentFlowCols.alloc(c.Endowment, n)
	}
	if c.ISWL = keep.ISWL; c.ISWL != nil {
		iswlFlowCols.alloc(c.ISWL, n)
	}
	if c.Loans = keep.Loans; c.Loans != nil {
		loanFlowCols.alloc(c.Loans, n)
	}
}

// mark records that the projection writes column group g (beyond those
// reset named).
func (c *CashFlows) mark(g colGroup) { c.written |= g }

// namedCol is a float column and its name, for verify mode's messages.
type namedCol struct {
	name string
	xs   []float64
}

// floatCols are a group's float columns, ExpenseFlows' included.
func (c *CashFlows) floatCols(g colSet[CashFlows]) []namedCol {
	var out []namedCol
	for _, col := range g {
		if col.ops == nil {
			out = append(out, namedCol{col.name, *col.get(c)})
		} else if x, ok := col.ops.field(c).(*ExpenseFlows); ok {
			for _, ec := range expenseCols {
				out = append(out, namedCol{col.name + "." + ec.name, *ec.get(x)})
			}
		}
	}
	return out
}

// fillGroups sets the float columns of groups g to NaN (verify mode).
func (c *CashFlows) fillGroups(g colGroup) {
	for i := range cashFlowGroups {
		if cg := &cashFlowGroups[i]; g&cg.group != 0 {
			for _, col := range c.floatCols(cg.cols) {
				fillNaN(col.xs)
			}
		}
	}
}

// fillNaN sets every month to NaN.
func fillNaN(xs []float64) {
	for t := range xs {
		xs[t] = math.NaN()
	}
}

// firstNaN is the first month holding NaN, or -1.
func firstNaN(xs []float64) int {
	for t, x := range xs {
		if math.IsNaN(x) {
			return t
		}
	}
	return -1
}

// checkWritten reports, in verify mode, a column not exactly +0 in a group
// the projection did not write (a writer that does not mark its group), or
// a month left unwritten (NaN) in a group reset named as written in full.
func (c *CashFlows) checkWritten() error {
	for i := range cashFlowGroups {
		g := &cashFlowGroups[i]
		if c.full&g.group != 0 {
			for _, col := range c.floatCols(g.cols) {
				if t := firstNaN(col.xs); t >= 0 {
					return fmt.Errorf("column %s, in a group written in full, is not written in month %d", col.name, t)
				}
			}
		}
		if c.written&g.group != 0 {
			continue
		}
		for _, col := range g.cols {
			if col.ops != nil {
				if x, ok := col.ops.field(c).(*ExpenseFlows); ok {
					for _, ec := range expenseCols {
						if t := nonZero(*ec.get(x)); t >= 0 {
							return fmt.Errorf("column %s.%s is written in month %d, but its group is not marked", col.name, ec.name, t)
						}
					}
				}
				continue // time, int and bool columns are not added up
			}
			if t := nonZero(*col.get(c)); t >= 0 {
				return fmt.Errorf("column %s is written in month %d, but its group is not marked", col.name, t)
			}
		}
	}
	return nil
}

// nonZero is the first month whose value is not exactly +0, or -1.
func nonZero(xs []float64) int {
	for t, x := range xs {
		if math.Float64bits(x) != 0 {
			return t
		}
	}
	return -1
}

// verifyWritten turns on checkWritten after every policy (SetVerifyWrittenSets).
var verifyWritten atomic.Bool

// SetVerifyWrittenSets turns on, for tests, a check after every policy
// that every column of a group the projection did not mark written is
// exactly +0: the condition under which AddPolicy and reset skip those
// groups. A projection that fails it returns an error.
func SetVerifyWrittenSets(on bool) { verifyWritten.Store(on) }

// Len is the number of months projected.
func (c *CashFlows) Len() int { return len(c.InForce) }

// Net is the company's net cash flow for month t: premiums less death
// benefits, surrenders, annuity payments, expenses and commissions net of
// chargebacks (NetCommissions), cash
// dividends for a participating policy, living rider claims for a policy
// with riders, and new policy loans less the loan balance netted from the
// benefits; with an indexed contract's hedge (hedge.go), less the hedge cost
// plus the hedge payoff.
func (c *CashFlows) Net(t int) float64 {
	net := c.Premiums[t] - c.DeathBenefits[t] - c.Expenses[t] - c.NetCommissions(t) - c.Surrenders[t] - c.AnnuityPayments[t] - c.AnnuitizationAV[t]
	if c.Par != nil {
		net -= c.Par.DividendsCash[t]
	}
	if c.Riders != nil {
		net -= c.Riders.Claims[t]
	}
	if c.Loans != nil {
		net += c.loanCash(t)
	}
	if h := c.hedge(); h != nil {
		net += h.cash(t)
	}
	return net
}

// hedge is an indexed contract's hedge cash flows (hedge.go); nil without
// the hedge.
func (c *CashFlows) hedge() *HedgeFlows {
	if c.FIA == nil {
		return nil
	}
	return c.FIA.Hedge
}

// AccountValueContract reports whether the cash flows are an account value
// contract's (AccountValue holds its account value at each month-end).
func (c *CashFlows) AccountValueContract() bool { return productTakesAccountValue(c.Product) }

// MinimumAtExits reports whether the cash flows are a contract's whose
// every exit pays at least its guaranteed minimum cash value (an FDA or FIA with
// one): its MCVTopUp column is written.
func (c *CashFlows) MinimumAtExits() bool { return c.written&grpMinimum != 0 }

// CARVMWritten reports whether a us_stat CARVM reserve wrote its binding
// stream columns (CashFlows.CARVM, CARVMColumns).
func (c *CashFlows) CARVMWritten() bool { return c.CARVM != nil }

// UniversalLifeContract reports whether the cash flows are a universal life
// contract's, indexed or not, or an interest-sensitive whole life one's
// (the universal life columns are set).
func (c *CashFlows) UniversalLifeContract() bool {
	return productTakesUniversalLife(c.Product)
}

// InForceEpsilon is the in force below which a policy has gone: its
// per-policy values are not reported from then on (CashFlows.clearGone),
// and no guarantee cost or deficit is recorded for it (ulsg.go).
const InForceEpsilon = 1e-9

// policiesInForce is the policies of the record in force at the start of
// month t on every status: premium paying or paid up, ETI, an
// accelerated CI rider's residual group, a payout annuity's certain-only and
// refund contracts.
func (c *CashFlows) policiesInForce(t int) float64 {
	n := c.InForce[t] + c.CertainInForce[t]
	if a := c.Annuity; a != nil {
		n += a.RefundInForce[t]
	}
	if e := c.ETI; e != nil {
		n += e.InForce[t]
	}
	if r := c.Riders; r != nil && len(r.ResidualInForce) > t {
		n += r.ResidualInForce[t]
	}
	return n
}

// clearGone sets the per-policy columns to 0 from the month the policy has
// gone (no policy in force on any status, below InForceEpsilon, after some
// were): the face, return of premium amount, death benefit, cash values, net
// amount at risk, corridor flag and surrender rate per policy, the
// commission base per policy (chargebacks) and a participating policy's PUA
// cash value per policy. Amounts for all policies are unchanged (they are 0
// then, but for rounding). A policy issued in the projection has none in
// force before its issue month, which is not gone.
func (c *CashFlows) clearGone() {
	seen, from := false, -1
	for t := range c.InForce {
		n := c.policiesInForce(t)
		if n >= InForceEpsilon {
			seen = true
		} else if seen {
			from = t
			break
		}
	}
	if from < 0 {
		return
	}
	cols := [...][]float64{c.Face, c.ROPAmount, c.DeathBenefit, c.DeathBenefitBOM, c.CashValue, c.CashValueEOM, c.CashValueBOM, c.NetAmountAtRisk, c.CorridorBinding, c.WxMonthly}
	for _, x := range cols {
		clear(x[from:])
	}
	if c.Chargebacks {
		clear(c.CommissionBasePerPolicy[from:])
	}
	if p := c.Par; p != nil {
		clear(p.PUACashValue[from:])
	}
}
