package projection

// Endowments: traditional life (traditional.go) that pays a maturity
// benefit to the policies in force at the end of the term and, optionally,
// survival benefits at scheduled anniversaries on the way (a money-back or
// anticipated endowment). A line of product endowment has an endowment block
// in its liability basis (assumptions.Endowment). For month t, with τ the
// cash flow timing:
//
//   - Term. coverage_years or coverage_to_age (one is needed) is the term;
//     premiums are payable for pay_years ≤ the term (level, limited or single
//     pay).
//   - Survival benefit. At the end of each policy year y of the schedule
//     (y before the end of the term), after that month's deaths and lapses,
//     every policy still in force is paid pct_of_face(y) × the face (Face[t],
//     the face at the start of the month). Survival benefits due before the
//     valuation date are taken as paid.
//   - Maturity. At the end of the term's last month, after that month's
//     deaths, every policy still in force is paid maturity_pct_of_face × the
//     face and leaves. No policy lapses in the maturity month: the ones that
//     would have are paid the maturity benefit with the rest, never a part
//     of the cash value (which is 0 from the end of the term). Nothing is counted in
//     Expiries: the policies maturing are EndowmentFlows.Matured.
//   - Both are paid at τ through the Maturities column (UL's), which is part
//     of Surrenders (not of the full surrenders), so PVs, reserves,
//     reinsurance and statements take them as they take UL maturities.
//     EndowmentFlows.SurvivalBenefits is the part of Maturities that is
//     survival benefits.
//   - Death benefit. The face, with the death benefit module's growth,
//     grading and return of premium (ModelPoint.DeathBenefit). With
//     face_after_survival_benefit: reduced, the face the death benefit is
//     worked out from is the face × (1 − the shares of face paid as survival
//     benefits so far), from the month after each, so growth and grading
//     still apply; unchanged keeps the full face. With death_benefit: none (a
//     pure endowment) the death benefit is 0 and deaths still decrement; it
//     takes no return of premium or grading.
//   - Cash values and lapses: the traditional modules, unchanged, but for no
//     lapses in the maturity month. A nonforfeiture (SNFL) basis applies
//     when the line names its own (the run's is not used): its stream has
//     the death benefit (none for a pure endowment) and the maturity benefit
//     at the end of the term (TraditionalTerms.Endowment), and the cash
//     value at maturity is that benefit. Survival benefits are not valued
//     on it: a record with one above 0% of the face, on a line with a
//     nonforfeiture basis, is an error. Reduced paid-up and post-level term are not supported
//     (products.go).
//   - Participating (a dividends block): dividends.go runs as for whole
//     life. At maturity the policies maturing are paid, with the maturity
//     benefit, their paid-up additions (PUA) face, their dividend
//     accumulations (at τ) and, with terminal_dividend_on_maturity, the
//     terminal dividend. The dividend declared at the maturity anniversary
//     is paid in cash (DividendsCash), whatever the option: it buys no
//     additions and goes into no accumulation. Every premium credit, held
//     ones included, is paid in cash, premium_credit_on_exit notwithstanding
//     (parPolicy.exitSettle).
//     Survival benefits leave a dividend scale's dividends unchanged (on
//     the full face). On reversionary bonuses (dividends.method
//     reversionary_bonus), the bonus base is the face less the survival
//     benefits paid under face_after_survival_benefit: reduced
//     (parPolicy.bonusBase), and maturity pays every bonus attached, the
//     one declared then included, and the terminal bonus (dividends.go).
//
// Not modeled: survival benefits on the SNFL nonforfeiture basis.

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// EndowmentFlows are an endowment's own columns, one value per projection
// month, all policies: the survival benefits paid (part of Maturities) and
// the policies maturing at the end of the term.
type EndowmentFlows struct {
	SurvivalBenefits []float64
	Matured          []float64
}

// endowmentFlowCols are EndowmentFlows' monthly columns.
var endowmentFlowCols = colSet[EndowmentFlows]{
	{"SurvivalBenefits", func(e *EndowmentFlows) *[]float64 { return &e.SurvivalBenefits }, nil},
	{"Matured", func(e *EndowmentFlows) *[]float64 { return &e.Matured }, nil},
}

func (f *EndowmentFlows) clone() *EndowmentFlows { return cloneFlows(f, endowmentFlowCols) }

// endowmentPolicy is one endowment policy's maturity and survival benefit
// state through its projection.
type endowmentPolicy struct {
	pe        *assumptions.PolicyEndowment
	endMonths int // policy months to the end of the term
	next      int // the next survival benefit due (index into pe.SurvivalBenefits)
	// faceShare is the share of the face the death benefit is on: 1, less
	// the survival benefits paid so far with reduced.
	faceShare float64
	// paid is the survival benefit per policy paid at the end of the month
	// last projected (0 when none fell due), which repays a policy loan.
	paid float64
	// sbPaid is the survival benefits paid per policy to date (those
	// before the projection start on the face they were paid on, that of
	// policy month 12y − 1), which a return of premium on death is reduced
	// by.
	sbPaid float64
	out    *EndowmentFlows
}

// newEndowmentPolicy sets up an endowment policy and checks its record
// against its basis: a term, survival benefits before its end, and no
// return of premium or grading on a pure endowment. Survival benefits due
// before the projection start (duration dur0) are taken as paid.
func (e *Engine) newEndowmentPolicy(mp *ModelPoint, pe *assumptions.PolicyEndowment, out *EndowmentFlows) (*endowmentPolicy, error) {
	if pe == nil {
		return nil, fmt.Errorf("%s: product endowment needs the endowment block", mp.ID)
	}
	if e.nonforf != nil && pe.PaysSurvival() {
		return nil, fmt.Errorf("%s: the nonforfeiture basis does not value survival benefits (endowment.survival_benefits): give the line nonforfeiture: none", mp.ID)
	}
	end := mp.CoverageMonths()
	if end < 0 {
		return nil, fmt.Errorf("%s: product endowment needs coverage_years or coverage_to_age (the endowment term)", mp.ID)
	}
	if pe.NoDeathBenefit && (mp.Traditional.ROP || mp.Traditional.Graded) {
		return nil, fmt.Errorf("%s: a pure endowment (endowment.death_benefit: none) takes no rop or graded death benefit", mp.ID)
	}
	p := &endowmentPolicy{pe: pe, endMonths: end, faceShare: 1, out: out}
	for i, sb := range pe.SurvivalBenefits {
		if sb.Pays() && 12*sb.PolicyYear >= end {
			return nil, fmt.Errorf("%s: endowment.survival_benefits: policy year %d is not before the end of the term (%d years); pay it as the maturity benefit", mp.ID, sb.PolicyYear, end/12)
		}
		if 12*sb.PolicyYear <= mp.DurationMonths { // paid before the projection start
			p.next = i + 1
			if pe.Reduced {
				p.faceShare -= sb.PctOfFace
			}
			p.sbPaid += sb.PctOfFace * mp.FaceAt(12*sb.PolicyYear-1) // the face survivalBenefit pays on
		}
	}
	return p, nil
}

// deathFace is the face the death benefit is worked out from: none for a
// pure endowment, else the face reduced by the survival benefits paid
// (reduced) or the face.
func (p *endowmentPolicy) deathFace(face float64) float64 {
	if p.pe.NoDeathBenefit {
		return 0
	}
	if p.pe.Reduced {
		return math.Max(0, p.faceShare) * face
	}
	return face
}

// survivalBenefit is the survival benefit paid in policy month dur (at its
// end) to lives policies of face face: 0 unless one falls due then.
func (p *endowmentPolicy) survivalBenefit(dur int, face, lives float64) float64 {
	p.paid = 0
	if p.next >= len(p.pe.SurvivalBenefits) || dur+1 != 12*p.pe.SurvivalBenefits[p.next].PolicyYear {
		return 0
	}
	sb := p.pe.SurvivalBenefits[p.next]
	p.next++
	if p.pe.Reduced {
		p.faceShare -= sb.PctOfFace
	}
	p.paid = sb.PctOfFace * face
	p.sbPaid += p.paid
	return lives * sb.PctOfFace * face
}

// survivalPaid is the survival benefit per policy paid at the end of the
// month last projected: 0 when none fell due, or on a nil policy.
func (p *endowmentPolicy) survivalPaid() float64 {
	if p == nil {
		return 0
	}
	return p.paid
}

// matures reports whether the term ends at the end of policy month dur.
func (p *endowmentPolicy) matures(dur int) bool { return dur+1 == p.endMonths }

// deathBenefit is the death benefit per policy in a policy year on the
// month's face (and ROP amount): the base's on the endowment's death face,
// a return of premium less the survival benefits paid to date (at least
// 0), or 0 with no death benefit. On a nil policy (not an endowment), the
// base's on the face.
func (p *endowmentPolicy) deathBenefit(mp *ModelPoint, policyYear int, face, ropAmount float64) float64 {
	switch {
	case p == nil:
		return mp.DeathBenefit(policyYear, face, ropAmount)
	case !p.pe.NoDeathBenefit:
		return mp.DeathBenefit(policyYear, p.deathFace(face), math.Max(0, ropAmount-p.sbPaid))
	}
	return 0
}

// monthEnd pays, at the end of month t, the survival benefits to the
// policies in force at their anniversaries and the maturity benefit (with a
// participating policy's dividend values, parMaturity) to those in force at
// the end of the term, through Maturities, the residual group of an
// accelerated CI rider on its residual face (ci). It returns the policies
// in force after it, and false on a nil policy (not an endowment), which
// does nothing.
func (p *endowmentPolicy) monthEnd(cf *CashFlows, ci *ciStep, t, dur int, face, lives, parMaturity float64) (float64, bool) {
	if p == nil {
		return lives, false
	}
	paid, count := ci.endowed(lives)
	sb := p.survivalBenefit(dur, face, paid)
	matured, maturity := 0.0, 0.0
	if p.matures(dur) {
		matured, maturity = count, paid*p.pe.MaturityPct*face+parMaturity
		cf.MaturityCount[t] = count
		lives = 0
		ci.end()
	}
	cf.Maturities[t] += sb + maturity
	cf.Surrenders[t] += sb + maturity
	p.out.SurvivalBenefits[t], p.out.Matured[t] = sb, matured
	return lives, true
}

// mature settles a participating policy's dividend values at maturity (an
// endowment's term end, or a maturity age), for the survivors policies
// maturing in month t of policy year y (face face), after the dividend
// module ran the month with no expiry: it returns their PUA face (the
// attached bonus), accumulations at τ and terminal dividend
// (terminal_dividend_on_maturity), paid with the maturity
// benefit, and pays the dividend declared at the maturity anniversary and
// every premium credit in cash (exitSettle). Every par value of the policy
// is then 0, so no flow follows.
//
// Under reversionary bonuses the bonus declared at maturity is attached, not
// paid in cash, and the terminal bonus (terminal_bonus.on maturity) is paid
// on SA + every bonus attached.
//
// It reads and resets parPolicy's state (pua, acc, credit, creditHeld,
// accRate) and rewrites the month's ParFlows columns
// (DividendsToPUA, PUAPurchased, DividendsCash, Accumulations,
// AccumulationInterest, AccumulationPayouts, TerminalDividends,
// PUACashValue), with the dividend module's own exit unwind (exitUnwind)
// and terminal amounts (scaleTerminal, bonusTerminal). The accumulations paid here are inside
// Maturities, so Surrenders, and in AccumulationPayouts too (not
// AccumulationDeathPayouts): the statements take them out of surrenders, as
// a draw on the dividend accumulation liability, so the payout is counted
// once.
func (p *parPolicy) mature(t, y int, face, survivors float64) float64 {
	o, pd := p.out, p.pd
	// This month's dividend and every premium credit are paid in cash
	// (exitSettle): its additions unwound, its accumulations taken back
	// out, with the interest to the month-end the module added. A
	// reversionary bonus declared at maturity stays attached and is paid
	// with the rest (so no interim bonus at maturity).
	fromTau := math.Pow(1+p.accRate[t], (1-p.tau)/12)
	cash, _, _ := p.exitUnwind(t, survivors)
	o.DividendsCash[t] += cash
	puaFace := survivors * p.pua
	// The accumulations are paid at τ: none of the
	// interest from τ to the month-end the module added.
	accEnd := o.Accumulations[t]
	acc := accEnd / fromTau
	o.AccumulationInterest[t] -= acc * (fromTau - 1)
	td, tdOrig := 0.0, 0.0 // tdOrig per original policy
	if pd.TerminalOnMaturity {
		tdOrig = p.scaleTerminal(t, y, face)
		td = survivors * tdOrig
	}
	if p.bonus && pd.Bonus.TerminalOnMaturity {
		// Terminal bonus: its share of SA + the bonuses attached, the one
		// declared at maturity included.
		td, tdOrig = p.bonusTerminal(t, y, p.bonusFace, survivors)
	}
	o.Accumulations[t], o.PUACashValue[t] = 0, 0
	o.AccumulationPayouts[t] += acc
	o.TerminalDividends[t] += td
	p.exitEnd = p.pua + p.acc/fromTau + tdOrig // what an original policy maturing is paid on top of the base's
	p.pua, p.acc = 0, 0
	return puaFace + acc + td
}

// EndowmentAggregate holds a group's endowment totals by month (the
// Maturities column, survival benefits, policies maturing) and the PVs of
// the maturities (maturity and survival benefits) and of the survival
// benefits, at the timing of surrenders. Only endowment policies are in it.
type EndowmentAggregate struct {
	Maturities, SurvivalBenefits, Matured []float64
	PVMaturities, PVSurvivalBenefits      float64
}

// endowmentAggCols are EndowmentAggregate's monthly columns.
var endowmentAggCols = colSet[EndowmentAggregate]{
	{"Maturities", func(e *EndowmentAggregate) *[]float64 { return &e.Maturities }, nil},
	{"SurvivalBenefits", func(e *EndowmentAggregate) *[]float64 { return &e.SurvivalBenefits }, nil},
	{"Matured", func(e *EndowmentAggregate) *[]float64 { return &e.Matured }, nil},
}

// endowmentPairs add an endowment policy's columns into the group's.
var endowmentPairs = pairs[EndowmentAggregate, CashFlows]{
	{func(a *EndowmentAggregate) *[]float64 { return &a.Maturities }, func(c *CashFlows) *[]float64 { return &c.Maturities }},
	{func(a *EndowmentAggregate) *[]float64 { return &a.SurvivalBenefits }, func(c *CashFlows) *[]float64 { return &c.Endowment.SurvivalBenefits }},
	{func(a *EndowmentAggregate) *[]float64 { return &a.Matured }, func(c *CashFlows) *[]float64 { return &c.Endowment.Matured }},
}

// addEndowment adds an endowment policy's columns; nothing for any other.
func (a *Aggregate) addEndowment(cf *CashFlows) {
	f := cf.Endowment
	if f == nil {
		return
	}
	e := orNew(&a.Endowment, a.Len(), endowmentAggCols)
	endowmentPairs.add(e, cf)
	d := cf.discountAt(cf.Timing.Surrenders)
	for t := range e.Maturities { // the PVs, by hand
		e.PVMaturities += cf.Maturities[t] * d[t]
		e.PVSurvivalBenefits += f.SurvivalBenefits[t] * d[t]
	}
}

// mergeEndowment adds another aggregate's endowment totals.
func (a *Aggregate) mergeEndowment(o *EndowmentAggregate) {
	if o == nil {
		return
	}
	endowmentAggCols.add(orNew(&a.Endowment, a.Len(), endowmentAggCols), o)
	a.Endowment.PVMaturities += o.PVMaturities
	a.Endowment.PVSurvivalBenefits += o.PVSurvivalBenefits
}
