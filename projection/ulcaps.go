package projection

// UL and IUL guaranteed maximum charges (universal_life.coi.guaranteed_table
// and universal_life.charges.guaranteed; indexed_universal_life's too). A
// contract guarantees a maximum COI table and maximum charges, and the
// charges taken are never above them, after the current charges' scalars,
// additives, rules and any sensitivity:
//
//   - COI, each month: the lesser of the current COI and the guaranteed
//     COI on the same net amount at risk (COITable.capped): the guaranteed
//     table at its own rate basis, with no scalar or additive. Comparing the
//     month's charges, not the tables' rates, makes mixed rate bases exact.
//   - The policy fee, the charge per premium and the % of account value
//     charge: the lesser of the current and the maximum, per policy; the
//     premium load (each part of a load split at target) and the charge per
//     1,000 of face by policy year: the lesser in each policy year
//     (RepeatingVector.Min). Each is a rate on the same base as its maximum,
//     so these are capped once, when the policy's bases are built (ulBases,
//     ulPremium), and the month loop is unchanged. The rider fee is not
//     capped.
//
// Grace period arrears, the guarantee cost and a guarantee deficit see the
// charges as taken (capped), as they see the current ones.
//
// The step (capStep, in the account value month loop) reports, for a policy
// with any maximum, what each maximum would have charged that month on the
// same base as the charge taken (the same net amount at risk, account
// value, face, premiums paid and policies in force), before any cut when
// the account value runs out and without arrears: static amounts, with no
// lapse or premium response (ChargeCapFlows). A charge without a maximum
// has no column; a front-end load part without one counts at its current
// rate in FrontEndLoads, which is the sum of the parts' maximums: the load
// (each part of a split one) and the charge per premium. It also flags the
// months a charge was cut to its maximum, for the policy and the run's
// warning (CapTally), testing each part on its own, on the base it is
// charged on: the load, or each part of a load split at target against the
// maximum that caps it (cappedLoads: a single maximum caps each part, the
// contract's reading), the charge per premium, the policy fee, the charge
// per 1,000, the % of account value charge and the COI. A part is cut when
// its current amount is strictly above its maximum's; headroom on one part
// never hides a cut on another.

import (
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ChargeCaps are a UL or IUL policy's guaranteed maximum charges, for the
// month loop's capStep (AccountValueBasis.ChargeCaps; nil without any).
// Set says which charges have a maximum; for each, the current charge
// before the cap and the maximum. The bases' own charges are already
// capped (ulBases); these give the step what it reports.
type ChargeCaps struct {
	Set assumptions.ChargeMaximum
	// The policy fee a month and the % of account value charge a year.
	PolicyFee, MaxPolicyFee float64
	PctOfAV, MaxPctOfAV     float64
	// The charge per 1,000 of face a month, by policy year.
	Per1000, MaxPer1000 assumptions.RepeatingVector
	// With a premium load or per premium charge maximum: the current and
	// the maximum front-end loads, as patterns (their FrontEndLoad,
	// LoadSplit and PerPremiumCharge; ulCaps), on the policy's premiums.
	Loads, MaxLoads *PremiumPattern
	// The parts the cut test compares (capStep.premium), each current rate
	// with the maximum that caps it, as cappedLoads applies them: with a
	// load maximum, the single load (Load, MaxLoad), or with a load split at
	// target (Split) each part (UpTo, MaxUpTo; Excess, MaxExcess), a single
	// maximum capping each; with a per premium charge maximum, the charge.
	Split                            bool
	Load, MaxLoad                    assumptions.RepeatingVector
	UpTo, MaxUpTo, Excess, MaxExcess assumptions.RepeatingVector
	PerPremium, MaxPerPremium        float64
}

// ulCaps are the guaranteed maximum charges for a UL or IUL policy's
// bases; nil without any. pattern is the policy's premium pattern, its
// loads already capped (ulPremium): the current loads are ul's.
func ulCaps(ul *assumptions.PolicyUniversalLife, mp *ModelPoint, pattern *PremiumPattern) *ChargeCaps {
	g := &ul.Guaranteed
	if g.Set == 0 {
		return nil
	}
	c := &ChargeCaps{Set: g.Set, PolicyFee: ul.PolicyFeeMonthly, MaxPolicyFee: g.PolicyFeeMonthly, PctOfAV: ul.PctOfAVAnnual, MaxPctOfAV: g.PctOfAVAnnual,
		Per1000: ul.Per1000FaceMonthly, MaxPer1000: g.Per1000FaceMonthly}
	if g.Set&(assumptions.MaxPremiumLoad|assumptions.MaxPerPremiumCharge) != 0 {
		cur := *pattern
		cur.FrontEndLoad, cur.PerPremiumCharge = ul.PremiumLoad, ul.PerPremiumCharge
		cur.FrontEndLoadIndex = assumptions.ListIndex{} // the UL load reads by policy year
		if ul.HasLoadSplit {
			cur.LoadSplit = &TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: ul.PremiumLoadUpToTarget, Excess: ul.PremiumLoadExcess}
		}
		max := cur
		if g.Set&assumptions.MaxPremiumLoad != 0 { // the maximum load: single, or split at the target
			max.FrontEndLoad, max.LoadSplit = g.PremiumLoad, nil
			if g.Split {
				max.FrontEndLoad = assumptions.RepeatingVector{}
				max.LoadSplit = &TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: g.PremiumLoadUpToTarget, Excess: g.PremiumLoadExcess}
			}
		}
		if g.Set&assumptions.MaxPerPremiumCharge != 0 {
			max.PerPremiumCharge = g.PerPremiumCharge
		}
		c.Loads, c.MaxLoads = &cur, &max
		c.PerPremium, c.MaxPerPremium = ul.PerPremiumCharge, g.PerPremiumCharge
		c.Split, c.Load, c.MaxLoad = ul.HasLoadSplit, ul.PremiumLoad, g.PremiumLoad
		if ul.HasLoadSplit {
			c.UpTo, c.Excess, c.MaxUpTo, c.MaxExcess = ul.PremiumLoadUpToTarget, ul.PremiumLoadExcess, g.PremiumLoad, g.PremiumLoad
			if g.Split {
				c.MaxUpTo, c.MaxExcess = g.PremiumLoadUpToTarget, g.PremiumLoadExcess
			}
		}
	}
	return c
}

// loadsCut are the front-end load parts cut to their maximum on a premium
// per policy paid in a policy year, premium (above 0): planned each payer
// pays, upTo of it up to the target (with a split load). A split part is
// tested only when the premium has some of it.
func (c *ChargeCaps) loadsCut(policyYear int, planned, upTo, premium float64) assumptions.ChargeMaximum {
	var cut assumptions.ChargeMaximum
	if c.Set&assumptions.MaxPremiumLoad != 0 {
		if c.Split {
			if upTo > 0 && c.UpTo.At(policyYear) > c.MaxUpTo.At(policyYear) || planned > upTo && c.Excess.At(policyYear) > c.MaxExcess.At(policyYear) {
				cut |= assumptions.MaxPremiumLoad
			}
		} else if c.Load.At(policyYear) > c.MaxLoad.At(policyYear) {
			cut |= assumptions.MaxPremiumLoad
		}
	}
	if c.Set&assumptions.MaxPerPremiumCharge != 0 {
		if p, m := c.MaxLoads, 12*(policyYear-1); p.perPremium(c.PerPremium, m, premium) > p.perPremium(c.MaxPerPremium, m, premium) {
			cut |= assumptions.MaxPerPremiumCharge
		}
	}
	return cut
}

// cappedLoads are a premium pattern's front-end load, its load split at
// target and its charge per premium, each capped at its maximum: a single
// maximum load caps the single load, or both parts of a split one; a split
// maximum caps each part by its own.
func cappedLoads(ul *assumptions.PolicyUniversalLife, p *PremiumPattern) (assumptions.RepeatingVector, *TargetCommissions, float64) {
	g := &ul.Guaranteed
	load, split, perPremium := p.FrontEndLoad, p.LoadSplit, p.PerPremiumCharge
	if g.Set&assumptions.MaxPremiumLoad != 0 {
		upTo, excess := g.PremiumLoad, g.PremiumLoad
		if g.Split {
			upTo, excess = g.PremiumLoadUpToTarget, g.PremiumLoadExcess
		} else {
			load = load.Min(g.PremiumLoad)
		}
		if split != nil {
			split = &TargetCommissions{Target: split.Target, UpToTarget: split.UpToTarget.Min(upTo), Excess: split.Excess.Min(excess)}
		}
	}
	if g.Set&assumptions.MaxPerPremiumCharge != 0 {
		perPremium = math.Min(perPremium, g.PerPremiumCharge)
	}
	return load, split, perPremium
}

// capCharges is how many charges a ChargeMaximum has bits for, charge k
// at bit 1 << k.
const capCharges = 6

// capChargeNames name each ChargeMaximum bit's charge, for the run's
// warning, in bit order.
var capChargeNames = [capCharges]string{"COI", "premium load", "per premium charge", "policy fee", "per 1,000 charge", "% of account value charge"}

// CapChargeName is the name of charge k (bit 1 << k of a ChargeMaximum).
func CapChargeName(k int) string { return capChargeNames[k] }

// capStep is a UL or IUL policy's guaranteed maximums (ChargeCaps) in the
// account value month loop (accountvalue.go): what each maximum would
// charge on the month's bases, per policy, and which charges were cut to
// their maximum. Nil without any maximum: every method then does nothing.
// The ulStep calls it where it computes each charge (per1000, charges, the
// COI); the loop where it computes the front-end loads (premium) and writes
// the month (write).
type capStep struct {
	c   *ChargeCaps
	max *premiumLoads // with a load maximum: the maximum loads
	// split counts the premiums paid in the policy year against the target,
	// with a load split at target, for the cut test.
	split *targetSplit
	// The month's, per policy: the maximums' amounts, and the charges cut.
	coi, fee, per1000, me, loads float64
	cut                          assumptions.ChargeMaximum
	// first[k] is the first policy year charge k was cut (0: never), and
	// lives[k] the policies in force then, for the run's warning.
	first [capCharges]int
	lives [capCharges]float64
}

// start readies the step for a policy.
func (c *capStep) start(caps *ChargeCaps, mp *ModelPoint) {
	*c = capStep{c: caps}
	if caps.Loads != nil {
		c.max = newPremiumLoadsOn(mp, caps.MaxLoads)
		if s := caps.Loads.LoadSplit; s != nil {
			c.split = newTargetSplit(*s, mp.DurationMonths, paidInPolicyYear(mp))
		}
	}
}

// premium starts the month: the maximum front-end loads on the premium per
// policy paid in policy month dur (planned × share), and the policy fee.
func (c *capStep) premium(dur int, planned, share float64) {
	if c == nil {
		return
	}
	c.coi, c.fee, c.per1000, c.me, c.loads, c.cut = 0, 0, 0, 0, 0, 0
	if c.max != nil {
		max, _ := c.max.charges(dur, planned, share)
		if premium := planned * share; premium > 0 { // as charges, the split counts only a premium paid
			policyYear, upTo := dur/12+1, 0.0
			if c.split != nil {
				upTo = c.split.take(policyYear, planned)
			}
			c.loads = premium * max
			c.cut |= c.c.loadsCut(policyYear, planned, upTo, premium)
		}
	}
	if c.c.Set&assumptions.MaxPolicyFee != 0 {
		c.fee = c.c.MaxPolicyFee
		if c.c.PolicyFee > c.fee {
			c.cut |= assumptions.MaxPolicyFee
		}
	}
}

// per1000Charge records the maximum charge per 1,000 of face on the face
// the charge is on, in a policy year.
func (c *capStep) per1000Charge(on float64, policyYear int) {
	if c == nil || c.c.Set&assumptions.MaxPer1000 == 0 {
		return
	}
	max := c.c.MaxPer1000.At(policyYear)
	c.per1000 = on * max / 1000
	if on > 0 && c.c.Per1000.At(policyYear) > max {
		c.cut |= assumptions.MaxPer1000
	}
}

// meFee records the maximum % of account value charge on the value the
// charge is taken on (u's PctOfAVOn).
func (c *capStep) meFee(u *ulStep, avStart, afterPremium, perPolicyFee, per1000, coi float64) {
	if c == nil || c.c.Set&assumptions.MaxPctOfAV == 0 {
		return
	}
	cur := 0.0
	if u.meAfterCOI != nil {
		c.me, cur = u.meAfterCOI(afterPremium, perPolicyFee, per1000, coi, c.c.MaxPctOfAV), u.meAfterCOI(afterPremium, perPolicyFee, per1000, coi, c.c.PctOfAV)
	} else {
		on := u.meOn(avStart, afterPremium)
		c.me, cur = on*c.c.MaxPctOfAV/12, on*c.c.PctOfAV/12
	}
	if cur > c.me {
		c.cut |= assumptions.MaxPctOfAV
	}
}

// coiCharge records the month's guaranteed COI, and whether the current one
// was cut to it; it returns the COI charged.
func (c *capStep) coiCharge(charged, guaranteed float64, cut bool) float64 {
	if c == nil {
		return charged
	}
	c.coi = guaranteed
	if cut {
		c.cut |= assumptions.MaxCOI
	}
	return charged
}

// write writes month t: the maximums' amounts for the lives in force at the
// start of the month, and the policies whose charges were cut.
func (c *capStep) write(f *AccountValueFlows, t, policyYear int, lives float64) {
	if c == nil {
		return
	}
	f.COIMax[t], f.PolicyFeesMax[t], f.Per1000Max[t] = lives*c.coi, lives*c.fee, lives*c.per1000
	f.MEFeesMax[t], f.FrontEndLoadsMax[t] = lives*c.me, lives*c.loads
	f.CappedInForce[t] = 0
	if c.cut != 0 && lives > 0 {
		f.CappedInForce[t] = lives
		for k := range capCharges {
			if c.cut&(1<<k) != 0 && c.first[k] == 0 {
				c.first[k], c.lives[k] = policyYear, lives
			}
		}
	}
}

// ChargeCapFlows are a UL or IUL policy's guaranteed maximum columns, or a
// group's, on a line with maximums (capStep): what each maximum would have
// charged, all policies (COI, PolicyFees, Per1000, MEFees, the % of
// account value part, and FrontEndLoads, the premium load and per premium
// charge), and the policies in force at the start of the month with a
// charge cut to its maximum (CappedInForce). Set is the charges with a
// maximum (a group's: any of its policies'); a column without one is 0.
type ChargeCapFlows struct {
	Set                                             assumptions.ChargeMaximum
	COI, PolicyFees, Per1000, MEFees, FrontEndLoads []float64
	CappedInForce                                   []float64
}

// chargeCapCols are ChargeCapFlows' monthly columns, a policy's or a
// group's.
var chargeCapCols = colSet[ChargeCapFlows]{
	{"COI", func(c *ChargeCapFlows) *[]float64 { return &c.COI }, nil},
	{"PolicyFees", func(c *ChargeCapFlows) *[]float64 { return &c.PolicyFees }, nil},
	{"Per1000", func(c *ChargeCapFlows) *[]float64 { return &c.Per1000 }, nil},
	{"MEFees", func(c *ChargeCapFlows) *[]float64 { return &c.MEFees }, nil},
	{"FrontEndLoads", func(c *ChargeCapFlows) *[]float64 { return &c.FrontEndLoads }, nil},
	{"CappedInForce", func(c *ChargeCapFlows) *[]float64 { return &c.CappedInForce }, nil},
}

func (c *ChargeCapFlows) clone() *ChargeCapFlows { return cloneFlows(c, chargeCapCols) }

// writeCaps sets cf's guaranteed maximum columns from the account value
// projection f: nil without maximums.
func writeCaps(cf *CashFlows, f *AccountValueFlows, avb *AccountValueBasis) {
	c := avb.ChargeCaps
	if c == nil {
		cf.Caps = nil
		return
	}
	cf.Caps = &ChargeCapFlows{Set: c.Set, COI: append([]float64(nil), f.COIMax...), PolicyFees: append([]float64(nil), f.PolicyFeesMax...),
		Per1000: append([]float64(nil), f.Per1000Max...), MEFees: append([]float64(nil), f.MEFeesMax...),
		FrontEndLoads: append([]float64(nil), f.FrontEndLoadsMax...), CappedInForce: append([]float64(nil), f.CappedInForce...)}
}

// addCaps adds a policy's (or another group's) guaranteed maximum columns;
// nothing without them.
func (a *Aggregate) addCaps(c *ChargeCapFlows) {
	if c == nil {
		return
	}
	g := orNew(&a.Caps, a.Len(), chargeCapCols)
	chargeCapCols.add(g, c)
	g.Set |= c.Set
}

// CapTally is a group's policies with a current charge cut to its
// guaranteed maximum, for the run's warning, by charge (bit 1 << k of a
// ChargeMaximum; CapChargeName): the cells (model points) with one, the
// policies in force when it was first cut, and the first cell's issue age
// and the policy year it was first cut in, in input order.
type CapTally struct {
	Charges [capCharges]CapCharge
}

// CapCharge is one charge's count in a CapTally; Cells 0 is none.
type CapCharge struct {
	Cells                    int
	Policies                 float64
	FirstIssueAge, FirstYear int
}

// tally is the policy's tally of its cut charges (nil: none).
func (c *capStep) tally(issueAge int) *CapTally {
	if c == nil {
		return nil
	}
	var out *CapTally
	for k, y := range c.first {
		if y == 0 {
			continue
		}
		if out == nil {
			out = &CapTally{}
		}
		out.Charges[k] = CapCharge{Cells: 1, Policies: c.lives[k], FirstIssueAge: issueAge, FirstYear: y}
	}
	return out
}

// mergeCaps adds another group's (or a policy's) tally to *t.
func mergeCaps(t **CapTally, o *CapTally) {
	if o == nil {
		return
	}
	if *t == nil {
		*t = &CapTally{}
	}
	for k := range o.Charges {
		e, x := &(*t).Charges[k], o.Charges[k]
		if x.Cells == 0 {
			continue
		}
		if e.Cells == 0 {
			e.FirstIssueAge, e.FirstYear = x.FirstIssueAge, x.FirstYear
		}
		e.Cells += x.Cells
		e.Policies += x.Policies
	}
}
