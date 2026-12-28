package projection

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// PVNet discounts month t's net cash flow to the projection start, each
// column at its own timing: premiums less commissions, premium expense,
// premium tax and acquisition; death benefits and maintenance expenses;
// surrenders; annuity payments; annuitization benefits (MonthFlows.PV), and
// the lapse at the horizon at the month-end.
func (c *CashFlows) PVNet(t int) float64 {
	d := func(tau float64) float64 { return c.discountAt(tau)[t] }
	f := c.monthFlows(t)
	pv := f.PV(c.Timing, d)
	if h := &c.horizon; (h.paid != 0 || h.cash != 0) && t == c.Len()-1 { // the lapse at the horizon, at the month-end (horizon.go)
		pv += (h.paid - h.netting + h.cash) * (d(c.Timing.Surrenders) - h.v)
	}
	return pv
}

// MonthFlows are one month's cash flows as PVNet values them, each paid at
// its column's τ (Timing): read from one policy's cash flows (monthFlows)
// or from an aggregate's (Aggregate.MonthFlows), so the PV of the net cash
// flow and any split of it read the same columns. CashDividends,
// RiderClaims, LoanCash and Hedge count where Par, Riders, Loans and an
// indexed contract's hedge are present (HasPar, HasRiders, HasLoans,
// HasHedge).
type MonthFlows struct {
	Premiums, NetCommissions, PremiumExpenses, PremiumTax, Acquisition float64
	DeathBenefits, Maintenance                                         float64
	Surrenders, AnnuityPayments, Annuitizations                        float64
	// CashDividends are paid with surrenders, RiderClaims (living rider
	// claims) with death benefits, LoanCash (the netting less new loans)
	// with surrenders and Hedge (an indexed contract's hedge payoff less
	// its cost) with premiums.
	CashDividends, RiderClaims, LoanCash, Hedge float64
	HasPar, HasRiders, HasLoans, HasHedge       bool
}

// monthFlows are month t's flows of the policy.
func (c *CashFlows) monthFlows(t int) MonthFlows {
	f := MonthFlows{Premiums: c.Premiums[t], NetCommissions: c.NetCommissions(t), PremiumExpenses: c.PremiumExpenses[t], PremiumTax: c.PremiumTax[t],
		Acquisition: c.AcquisitionExpenses[t], DeathBenefits: c.DeathBenefits[t], Maintenance: c.MaintenanceExpenses[t],
		Surrenders: c.Surrenders[t], AnnuityPayments: c.AnnuityPayments[t], Annuitizations: c.AnnuitizationAV[t]}
	if c.Par != nil {
		f.HasPar, f.CashDividends = true, c.Par.DividendsCash[t]
	}
	if c.Riders != nil {
		f.HasRiders, f.RiderClaims = true, c.Riders.Claims[t]
	}
	if c.Loans != nil {
		f.HasLoans, f.LoanCash = true, c.loanCash(t)
	}
	if h := c.hedge(); h != nil {
		f.HasHedge, f.Hedge = true, h.cash(t)
	}
	return f
}

// PV is the flows' present value, each column valued at its τ in tm by
// d(τ), the discount factor of a flow paid at τ: income positive (PVNet).
func (f *MonthFlows) PV(tm Timing, d func(tau float64) float64) float64 {
	withPremium := [...]TimedFlow{{f.Premiums, tm.Premiums}, {-f.NetCommissions, tm.Commissions}, {-f.PremiumExpenses, tm.PremiumExpenses},
		{-f.PremiumTax, tm.PremiumTax}, {-f.Acquisition, tm.Acquisition}}
	perPolicy := [...]TimedFlow{{-f.DeathBenefits, tm.DeathBenefits}, {-f.Maintenance, tm.Maintenance}}
	pv := AtTiming(withPremium[:], d) + AtTiming(perPolicy[:], d) -
		f.Surrenders*d(tm.Surrenders) - f.AnnuityPayments*d(tm.AnnuityPayments) - f.Annuitizations*d(tm.Annuitizations)
	if f.HasPar { // cash dividends are paid with surrenders
		pv -= f.CashDividends * d(tm.Surrenders)
	}
	if f.HasRiders { // living rider claims are paid with death benefits
		pv -= f.RiderClaims * d(tm.DeathBenefits)
	}
	if f.HasLoans { // policy loans, with surrenders
		pv += f.LoanCash * d(tm.Surrenders)
	}
	if f.HasHedge { // an indexed contract's hedge, with premiums (hedge.go)
		pv += f.Hedge * d(tm.Premiums)
	}
	return pv
}

// MonthFlows are month t's flows of the aggregate's policies (as
// CashFlows' monthFlows): its maintenance and premium expenses are one
// total (Maintenance: Expenses less acquisition and premium tax, valued at
// the maintenance τ), PremiumExpenses 0.
func (a *Aggregate) MonthFlows(t int) MonthFlows {
	f := MonthFlows{Premiums: a.Premiums[t], NetCommissions: a.NetCommissions(t), PremiumTax: a.PremiumTax[t], Acquisition: a.AcqExpenses[t],
		DeathBenefits: a.DeathBenefits[t], Maintenance: a.Expenses[t] - a.AcqExpenses[t] - a.PremiumTax[t],
		Surrenders: a.Surrenders[t], AnnuityPayments: a.AnnuityPayments[t], Annuitizations: a.AnnuitizationAV[t]}
	if a.Par != nil {
		f.HasPar, f.CashDividends = true, a.Par.DividendsCash[t]
	}
	if a.Riders != nil {
		f.HasRiders, f.RiderClaims = true, a.Riders.Claims[t]
	}
	if a.Loans != nil {
		f.HasLoans, f.LoanCash = true, a.LoanCash(t)
	}
	if a.FIA != nil && a.FIA.Hedge != nil {
		f.HasHedge, f.Hedge = true, a.FIA.Hedge.cash(t)
	}
	return f
}

// ColumnTiming is the Timing the aggregate's columns are paid at, for its
// MonthFlows: an error when its policies were paid at different timings,
// or its premium expenses at another τ than its maintenance expenses
// (which MonthFlows holds as one total). An aggregate with no policy is
// paid at no particular Timing: the zero Timing.
func (a *Aggregate) ColumnTiming() (Timing, error) {
	switch {
	case a.MixedTiming:
		return Timing{}, fmt.Errorf("projection: the aggregate's policies are paid at different timings")
	case a.Timing.PremiumExpenses != a.Timing.Maintenance:
		return Timing{}, fmt.Errorf("projection: the aggregate's premium expenses are paid at %v, its maintenance expenses at %v", a.Timing.PremiumExpenses, a.Timing.Maintenance)
	}
	return a.Timing, nil
}

// PVNetAt is the PV of the aggregate's net cash flow at the discount d(t,
// τ), the factor to the projection start of a flow paid at τ in month t:
// PVNet's columns and timings (MonthFlows.PV) summed over the months, the
// lapse at the horizon at the end of the last month (d(n−1, 1)).
func (a *Aggregate) PVNetAt(d func(t int, tau float64) float64) (float64, error) {
	tm, err := a.ColumnTiming()
	if err != nil {
		return 0, err
	}
	pv := 0.0
	for t := range a.Len() {
		f := a.MonthFlows(t)
		pv += f.PV(tm, func(tau float64) float64 { return d(t, tau) })
	}
	if h := &a.Horizon; a.Len() > 0 && (h.Paid != 0 || h.Cash != 0) {
		last := a.Len() - 1
		pv += (h.Paid - h.LoanNetting + h.Cash) * (d(last, tm.Surrenders) - d(last, 1))
	}
	return pv, nil
}

// ValueNetOutgo is month t's net outgo (death benefits, surrenders, annuity
// payments, annuitization benefits, expenses and commissions less premiums)
// valued at the start of
// the month with the monthly discount factor v, each column at its own
// timing τ (v^τ). When every column is paid at the same τ, the net outgo is
// valued at once.
func (c *CashFlows) ValueNetOutgo(t int, v float64) float64 {
	outgo := c.valueNetOutgo(t, v)
	if h := &c.horizon; (h.paid != 0 || h.cash != 0) && t == c.Len()-1 { // the lapse at the horizon, at the month-end (horizon.go)
		outgo += (h.paid - h.netting + h.cash) * (v - math.Pow(v, c.Timing.Surrenders))
	}
	return outgo
}

// valueNetOutgo is ValueNetOutgo with every surrender at its timing.
func (c *CashFlows) valueNetOutgo(t int, v float64) float64 {
	if tau, ok := c.Timing.uniform(); ok {
		return -c.Net(t) * math.Pow(v, tau)
	}
	tm := c.Timing
	cashDividends := 0.0
	if c.Par != nil {
		cashDividends = c.Par.DividendsCash[t]
	}
	net := [...]TimedFlow{{c.Premiums[t], tm.Premiums}, {-c.NetCommissions(t), tm.Commissions}, {-c.PremiumExpenses[t], tm.PremiumExpenses},
		{-c.PremiumTax[t], tm.PremiumTax}, {-c.AcquisitionExpenses[t], tm.Acquisition}, {-c.DeathBenefits[t], tm.DeathBenefits},
		{-c.MaintenanceExpenses[t], tm.Maintenance}, {-c.Surrenders[t], tm.Surrenders}, {-c.AnnuityPayments[t], tm.AnnuityPayments},
		{-cashDividends, tm.Surrenders}, {c.loanCash(t), tm.Surrenders}, {-c.AnnuitizationAV[t], tm.Annuitizations}}
	outgo := -AtTiming(net[:], func(tau float64) float64 { return math.Pow(v, tau) })
	if c.Riders != nil { // living rider claims are paid with death benefits
		outgo += c.Riders.Claims[t] * math.Pow(v, tm.DeathBenefits)
	}
	if h := c.hedge(); h != nil { // an indexed contract's hedge, with premiums (hedge.go)
		outgo -= h.cash(t) * math.Pow(v, tm.Premiums)
	}
	return outgo
}

// PVBenefitsAt is the present value at the projection start of the
// benefits net of ceded benefits (BenefitsNetOfCeded), month t's discounted
// by d[t], the discount factor to the end of month t from the projection
// start: the path a solve discounts its asset values at, so the benefits are
// taken as the solve's asset projection receives the liability cash flows,
// at the end of their month (US3b: VM-20 6.A.2.a.iii's c, "the same path of
// discount rates as used for a"). Months past d's end are not valued; it is
// an error for d to be shorter than the projection.
func (a *Aggregate) PVBenefitsAt(d []float64) (float64, error) {
	return a.pvAt(d, a.BenefitsNetOfCeded)
}

// PVGrossBenefitsAt is PVBenefitsAt of the benefits before what is ceded
// (GrossBenefits): the size the net amount's rounding is judged against.
func (a *Aggregate) PVGrossBenefitsAt(d []float64) (float64, error) {
	return a.pvAt(d, a.GrossBenefits)
}

// pvAt is the sum of month t's amount(t) × d[t] over the projection.
func (a *Aggregate) pvAt(d []float64, amount func(t int) float64) (float64, error) {
	n := a.Len()
	if len(d) < n {
		return 0, fmt.Errorf("projection: %d months of discount factors for a %d-month projection", len(d), n)
	}
	pv := 0.0
	for t := range n {
		pv += amount(t) * d[t]
	}
	return pv, nil
}

// presentValues discounts every cash flow column to the projection start at
// its own timing: the one place every product's PVs are worked out.
func (c *CashFlows) presentValues() PresentValues {
	var pv PresentValues
	tm := c.Timing
	dPrem, dDeath, dComm := c.discountAt(tm.Premiums), c.discountAt(tm.DeathBenefits), c.discountAt(tm.Commissions)
	dSurr, dAnn, dAnz := c.discountAt(tm.Surrenders), c.discountAt(tm.AnnuityPayments), c.discountAt(tm.Annuitizations)
	// The four expense columns grouped by τ, in the order each τ first
	// appears (atTiming's order, without its closure): each month, each
	// group's columns are added up in order and valued at its τ.
	expCols := [4][]float64{c.MaintenanceExpenses, c.PremiumExpenses, c.AcquisitionExpenses, c.PremiumTax}
	expTau := [4]float64{tm.Maintenance, tm.PremiumExpenses, tm.Acquisition, tm.PremiumTax}
	var groups [4]struct {
		cols [4][]float64
		n    int
		disc []float64
	}
	nGroups := 0
	var grouped [4]bool
	for i := range expTau {
		if grouped[i] {
			continue
		}
		g := &groups[nGroups]
		nGroups++
		g.disc = c.discountAt(expTau[i])
		for j := i; j < len(expTau); j++ {
			if !grouped[j] && expTau[j] == expTau[i] {
				g.cols[g.n] = expCols[j]
				g.n++
				grouped[j] = true
			}
		}
	}
	var full, partial, matured float64
	for t := range c.InForce {
		pv.Premiums += c.Premiums[t] * dPrem[t]
		pv.DeathBenefits += c.DeathBenefits[t] * dDeath[t]
		expenses := 0.0
		for k := 0; k < nGroups; k++ {
			g := &groups[k]
			run := 0.0
			for j := 0; j < g.n; j++ {
				run += g.cols[j][t]
			}
			expenses += run * g.disc[t]
		}
		pv.Expenses += expenses
		pv.Commissions += c.Commissions[t] * dComm[t]
		pv.CommissionChargebacks += c.CommissionChargebacks[t] * dComm[t]
		full += c.fullSurrenders[t] * dSurr[t]
		partial += c.PartialWithdrawals[t] * dSurr[t]
		matured += c.Maturities[t] * dSurr[t]
		pv.AnnuityPayments += c.AnnuityPayments[t] * dAnn[t]
		pv.Annuitizations += c.AnnuitizationAV[t] * dAnz[t]
	}
	full += c.atHorizonEnd(c.horizon.paid, dSurr) // paid at the month-end (horizon.go)
	pv.Surrenders = full + partial + matured
	if c.Par != nil {
		for t, x := range c.Par.DividendsCash {
			pv.CashDividends += x * dSurr[t]
		}
		pv.CashDividends += c.atHorizonEnd(c.horizon.cash, dSurr) // paid at the month-end (horizon.go)
	}
	if c.Riders != nil {
		for t, x := range c.Riders.Claims {
			pv.RiderClaims += x * dDeath[t]
		}
	}
	if l := c.Loans; l != nil { // discounted with the columns (LoanFlows.finish, horizon.go)
		pv.NewLoans, pv.LoanNetting, pv.LoanWriteOff = l.PVNewLoans, l.PVNetting, l.PVWriteOff
	}
	if f := c.FIA; f != nil && f.Hedge != nil { // discounted with the columns (fiaFlows)
		pv.Hedge = f.PVHedgeCost - f.PVHedgePayoff
	}
	return pv
}

// cededPresentValues discounts the ceded flows of every treaty to the
// projection start, each column at the τ of its gross column (as
// presentValues does the gross): the ceded PVs, with the allowances as
// ceded expenses, and the PVs of the YRT premiums and of the modco
// adjustment, which have no gross counterpart.
//
// Each treaty's own PVs go in its CededFlows.PV (VB01_13a), summed
// alongside the totals, never instead of them: the totals keep their
// order of addition, so they move by no bit.
func (c *CashFlows) cededPresentValues() (ceded FlowPVs, yrt, modco, settlements float64) {
	tm := c.Timing
	dPrem, dDeath := c.discountAt(tm.Premiums), c.discountAt(tm.DeathBenefits)
	dSurr, dAnn, dAnz := c.discountAt(tm.Surrenders), c.discountAt(tm.AnnuityPayments), c.discountAt(tm.Annuitizations)
	for k := range c.Ceded {
		f := &c.Ceded[k]
		f.PV = TreatyPVs{}
		tp := &f.PV
		var full, partial, matured float64
		for t := range c.InForce {
			ceded.Premiums += f.Premiums[t] * dPrem[t]
			tp.Ceded.Premiums += f.Premiums[t] * dPrem[t]
			ceded.Expenses += f.Allowances[t] * dPrem[t]
			tp.Ceded.Expenses += f.Allowances[t] * dPrem[t]
			ceded.DeathBenefits += f.DeathBenefits[t] * dDeath[t]
			tp.Ceded.DeathBenefits += f.DeathBenefits[t] * dDeath[t]
			full += f.fullSurrenders[t] * dSurr[t]
			partial += f.PartialWithdrawals[t] * dSurr[t]
			matured += f.Maturities[t] * dSurr[t]
			ceded.AnnuityPayments += f.AnnuityPayments[t] * dAnn[t]
			tp.Ceded.AnnuityPayments += f.AnnuityPayments[t] * dAnn[t]
			ceded.Annuitizations += f.Annuitizations[t] * dAnz[t]
			tp.Ceded.Annuitizations += f.Annuitizations[t] * dAnz[t]
			ceded.RiderClaims += f.RiderClaims[t] * dDeath[t] // the claims' timing (addRiders)
			tp.Ceded.RiderClaims += f.RiderClaims[t] * dDeath[t]
			yrt += f.YRTPremiums[t] * dPrem[t]
			tp.YRTPremiums += f.YRTPremiums[t] * dPrem[t]
			modco += f.ModcoAdjustment[t] * c.DiscountEOM[t]
			tp.ModcoAdjustment += f.ModcoAdjustment[t] * c.DiscountEOM[t]
			if inception := f.CedingCommission[t] - f.InitialPremium[t]; inception != 0 {
				settlements += inception * c.DiscountBOM[t] // at the start of month t
				tp.ReinsuranceSettlements += inception * c.DiscountBOM[t]
			}
			if t == 0 && f.recapturedAtStart { // replaces the opening reserve credit: at the start of month 0
				settlements += f.RecapturePayment[0] * c.DiscountBOM[0]
				tp.ReinsuranceSettlements += f.RecapturePayment[0] * c.DiscountBOM[0]
			} else {
				settlements += f.RecapturePayment[t] * c.DiscountEOM[t]
				tp.ReinsuranceSettlements += f.RecapturePayment[t] * c.DiscountEOM[t]
			}
		}
		if f.Form != reinsurance.YRT && len(f.Share) > 0 { // the lapse at the horizon's ceded share, at the month-end (horizon.go)
			full += c.atHorizonEnd(f.Share[len(f.Share)-1]*c.horizon.paid, dSurr)
		}
		ceded.Surrenders += full + partial + matured
		tp.Ceded.Surrenders = full + partial + matured
	}
	return ceded, yrt, modco, settlements
}

// TreatyPVs are one treaty's present values (VB01_13a): its ceded flows,
// its YRT premiums, the modco adjustment and its settlements, as
// PresentValues holds them over every treaty.
type TreatyPVs struct {
	Ceded                                                FlowPVs
	YRTPremiums, ModcoAdjustment, ReinsuranceSettlements float64
}

func (p *TreatyPVs) add(o TreatyPVs) {
	p.Ceded.add(o.Ceded)
	p.YRTPremiums += o.YRTPremiums
	p.ModcoAdjustment += o.ModcoAdjustment
	p.ReinsuranceSettlements += o.ReinsuranceSettlements
}

// Add adds o into p.
func (p *TreatyPVs) Add(o TreatyPVs) { p.add(o) }

// FlowPVs are the PVs of the cash flow columns, discounted to the
// projection start.
type FlowPVs struct {
	Premiums, DeathBenefits, Expenses, Commissions, Surrenders float64
	AnnuityPayments                                            float64
	// Annuitizations are the annuitization benefits: the account value of
	// the contracts annuitizing (CashFlows.AnnuitizationAV), paid out to buy
	// the payout. Coinsurance and modco cede them as they cede surrenders.
	Annuitizations float64
	// CashDividends are a participating policy's dividends paid in cash
	// (ParFlows.DividendsCash); 0 for any other. No treaty cedes them, so
	// the net PVs hold them as they are.
	CashDividends float64
	// RiderClaims are the living rider claims (RiderFlows.Claims); 0
	// without riders. Coinsurance and modco cede their share of them, as
	// they cede death benefits; YRT cedes none.
	RiderClaims float64
	// CommissionChargebacks are the commissions charged back on early
	// deaths and lapses (expenses.go); Commissions are gross of them. No
	// treaty cedes them (direct only), so the net PVs hold them as they
	// are.
	CommissionChargebacks float64
	// NewLoans and LoanNetting are the policy loans taken (outgo) and the
	// balance netted from the benefits of the policies leaving (income),
	// at the surrender timing (LoanFlows); LoanWriteOff, the balance closed
	// with no cash, is a memo outside Total. 0 without loans. No treaty
	// cedes them, so the net PVs hold them as they are.
	NewLoans, LoanNetting, LoanWriteOff float64
	// Hedge is an indexed contract's hedge: the PV of the options bought at
	// each term's start (outgo) less their payoff at its end (income), at
	// the premiums' τ (hedge.go; each apart in FIAFlows.PVHedgeCost and
	// PVHedgePayoff). 0 without the hedge. No treaty cedes it, so the net
	// PVs hold it as it is.
	Hedge float64
}

// NetCommissions is the PV of commissions net of chargebacks.
func (p FlowPVs) NetCommissions() float64 { return p.Commissions - p.CommissionChargebacks }

// Total is the PV of future outgo: death benefits, expenses, commissions
// net of chargebacks, surrenders, annuity payments, cash dividends, living
// rider claims, annuitization benefits and new policy loans less the loan
// balance netted from the benefits, and an indexed contract's hedge cost
// less its payoff (added only when there is a hedge, so a total without one
// is the sum as it was to the last bit).
func (p FlowPVs) Total() float64 {
	total := p.DeathBenefits + p.Expenses + p.Commissions - p.CommissionChargebacks + p.Surrenders + p.AnnuityPayments + p.CashDividends + p.RiderClaims +
		p.Annuitizations + p.NewLoans - p.LoanNetting
	if p.Hedge != 0 {
		total += p.Hedge
	}
	return total
}

// OutgoLessPremiums is PV outgo less PV premiums (a gross premium valuation).
func (p FlowPVs) OutgoLessPremiums() float64 { return p.Total() - p.Premiums }

func (p *FlowPVs) add(o FlowPVs) {
	p.Premiums += o.Premiums
	p.DeathBenefits += o.DeathBenefits
	p.Expenses += o.Expenses
	p.Commissions += o.Commissions
	p.Surrenders += o.Surrenders
	p.AnnuityPayments += o.AnnuityPayments
	p.Annuitizations += o.Annuitizations
	p.CashDividends += o.CashDividends
	p.RiderClaims += o.RiderClaims
	p.CommissionChargebacks += o.CommissionChargebacks
	p.NewLoans += o.NewLoans
	p.LoanNetting += o.LoanNetting
	p.LoanWriteOff += o.LoanWriteOff
	p.Hedge += o.Hedge
}

// PresentValues are discounted to the projection start: the gross PVs
// (FlowPVs, and so Total and OutgoLessPremiums are gross), and the PVs of
// what the line's reinsurance treaties cede (zero without treaties).
type PresentValues struct {
	FlowPVs
	// Ceded are the PVs ceded under every treaty: premiums, death
	// benefits, surrenders, annuity payments, annuitization benefits and
	// living rider claims recovered, and the allowances as ceded expenses (no commissions are
	// ceded).
	Ceded FlowPVs
	// YRTPremiums and ModcoAdjustment are the PVs of the YRT premiums paid
	// and of the modco adjustment received, which have no gross
	// counterpart.
	YRTPremiums, ModcoAdjustment float64
	// ReinsuranceSettlements is the PV of the settlements received:
	// recapture payments and ceding commissions less initial premiums.
	ReinsuranceSettlements float64
}

// ReinsurancePremiums is the PV of the reinsurance flows with no gross
// counterpart, as outgo: YRT premiums less the modco adjustment and the
// settlements received.
func (p PresentValues) ReinsurancePremiums() float64 {
	return p.YRTPremiums - p.ModcoAdjustment - p.ReinsuranceSettlements
}

// Net is the PVs net of reinsurance: gross less ceded, column by column.
func (p PresentValues) Net() FlowPVs {
	return FlowPVs{Premiums: p.Premiums - p.Ceded.Premiums, DeathBenefits: p.DeathBenefits - p.Ceded.DeathBenefits,
		Expenses: p.Expenses - p.Ceded.Expenses, Commissions: p.Commissions - p.Ceded.Commissions,
		Surrenders: p.Surrenders - p.Ceded.Surrenders, AnnuityPayments: p.AnnuityPayments - p.Ceded.AnnuityPayments,
		Annuitizations: p.Annuitizations - p.Ceded.Annuitizations, CashDividends: p.CashDividends, RiderClaims: p.RiderClaims - p.Ceded.RiderClaims, CommissionChargebacks: p.CommissionChargebacks,
		NewLoans: p.NewLoans, LoanNetting: p.LoanNetting, LoanWriteOff: p.LoanWriteOff, Hedge: p.Hedge}
}

// NetOutgoLessPremiums is PV outgo less PV premiums after reinsurance:
// gross less ceded, plus the reinsurance premiums.
func (p PresentValues) NetOutgoLessPremiums() float64 {
	return p.OutgoLessPremiums() - p.Ceded.OutgoLessPremiums() + p.ReinsurancePremiums()
}

// add adds another set of PVs.
func (p *PresentValues) add(o PresentValues) {
	p.FlowPVs.add(o.FlowPVs)
	p.Ceded.add(o.Ceded)
	p.YRTPremiums += o.YRTPremiums
	p.ModcoAdjustment += o.ModcoAdjustment
	p.ReinsuranceSettlements += o.ReinsuranceSettlements
}
