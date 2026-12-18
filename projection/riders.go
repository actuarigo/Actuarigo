package projection

// Riders: benefits attached to a base policy. A rider is defined once in the
// line's liability basis (assumptions.Rider, the riders list) and attached
// per record by the in-force riders field, its amounts in rider_amounts
// (read one column per rider, or in code and amount pairs; the legacy
// form is one cell, NAME or NAME=amount separated by |). The products that take riders are in the feature table
// (products.go): preneed, whole life, term, endowment, UL (with or without
// secondary guarantees), IUL and ISWL.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RiderTerms are the riders a record attaches and its secondary life.
type RiderTerms struct {
	Attached []RiderAttachment
	// Life is the secondary life a term rider on life: secondary covers
	// (rider_life_sex, rider_life_issue_age); nil when the record gives
	// none. One secondary life per policy.
	Life *SecondaryLife
}

// RiderAttachment is one rider a record attaches: its name in the basis and
// its amount (nil when the record gives none). The amount is the rider's:
// a face for accidental death and term riders, the share of the face
// accelerated for accelerated CI, the benefit for a fixed claim cost rider.
type RiderAttachment struct {
	Name   string
	Amount *float64
}

// SecondaryLife is a term rider's second life.
type SecondaryLife struct {
	Sex      assumptions.Sex
	IssueAge int
}

// text is the terms as text, for the grouping key: each rider as written
// (NAME or NAME=amount), then the secondary life.
func (r RiderTerms) text() string {
	if len(r.Attached) == 0 && r.Life == nil {
		return "" // no builder: it would be allocated for every record
	}
	var b strings.Builder
	for _, a := range r.Attached {
		b.WriteString(a.Name)
		if a.Amount != nil {
			b.WriteString("=" + strconv.FormatFloat(*a.Amount, 'g', -1, 64))
		}
		b.WriteString("|")
	}
	if r.Life != nil {
		fmt.Fprintf(&b, ";%s%d", r.Life.Sex, r.Life.IssueAge)
	}
	return b.String()
}

// attachedRider is a rider attached to one policy: its basis resolved for
// the policy, and its amount (0 when the record gives none).
type attachedRider struct {
	*assumptions.PolicyRider
	amount float64
}

// riderCoversMonth tests the rider's term and coverage age in a policy month.
func riderCoversMonth(r *assumptions.Rider, dur, age int) bool {
	return (r.TermYears <= 0 || dur < 12*r.TermYears) && (r.ToAge <= 0 || age < r.ToAge)
}

// riderPolicy is one policy's riders: the overlay riders, in the order the
// record attaches them, and its accelerated CI rider (a decrement, at most
// one), also in riders.
type riderPolicy struct {
	riders []attachedRider
	ci     *attachedRider
	life   *SecondaryLife
}

// newRiderPolicy resolves a record's riders against the line's basis and
// checks them: every rider named is defined, its amount is given or left
// blank as its kind needs, a term rider on a secondary life has one (and a
// secondary life is given only for one), and accelerated CI is on a
// traditional line that is not participating, once. nil when the record
// attaches none.
func (e *Engine) newRiderPolicy(mp *ModelPoint, pb *assumptions.PolicyBasis) (*riderPolicy, error) {
	rt := &mp.Riders
	if len(rt.Attached) == 0 {
		if rt.Life != nil {
			return nil, fmt.Errorf("%s: rider_life_sex and rider_life_issue_age are for a term rider on life: secondary, and the record attaches no rider", mp.ID)
		}
		return nil, nil
	}
	rp := &riderPolicy{life: rt.Life}
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: riders: "+format, append([]any{mp.ID}, args...)...))
	}
	secondary, ciName := false, ""
	for _, a := range rt.Attached {
		r := e.basis.Rider(a.Name)
		if r == nil {
			names := make([]string, len(e.basis.Riders))
			for i, x := range e.basis.Riders {
				names[i] = x.Name
			}
			if len(names) == 0 {
				fail("%s is not defined: the line's liability assumptions have no riders list", a.Name)
			} else {
				fail("%s is not in the line's riders (%s)", a.Name, strings.Join(names, ", "))
			}
			continue
		}
		amount, has := 0.0, a.Amount != nil
		if has {
			amount = *a.Amount
		}
		needs := func(what string) {
			if !has || amount <= 0 {
				fail("%s (%s) needs an amount above 0 (%s=%s)", a.Name, r.Kind, a.Name, what)
			}
		}
		switch r.Kind {
		case assumptions.RiderAccidentalDeath, assumptions.RiderTerm:
			needs("face")
		case assumptions.RiderClaimCost:
			if r.BenefitBasis == assumptions.BenefitFixed {
				needs("benefit")
			} else if has {
				fail("%s's benefit is the base's %s (benefit_basis), so attach it with no amount", a.Name, strings.ReplaceAll(string(r.BenefitBasis), "_", " "))
			}
		case assumptions.RiderAcceleratedCI:
			switch {
			case !has || amount <= 0 || amount > 1:
				fail("%s (accelerated_ci) needs the share of the face accelerated, above 0 and at most 1 (%s=0.5)", a.Name, a.Name)
			case !productTakesAcceleratedCI(e.cfg.Product):
				fail("%s: accelerated CI is on preneed, whole life, term and endowment lines only in this version (an account value product's acceleration is a hook)", a.Name)
			case pb.Dividends != nil:
				fail("%s: accelerated CI on a participating line is not supported in this version (a hook)", a.Name)
			case ciName != "":
				fail("%s: a policy takes one accelerated CI rider (it already has %s)", a.Name, ciName)
			}
			ciName = a.Name
		}
		if r.Kind == assumptions.RiderTerm && r.Life == assumptions.LifeSecondary {
			secondary = true
			if rt.Life == nil {
				fail("%s is on a secondary life: give rider_life_sex and rider_life_issue_age", a.Name)
			}
		}
		pr, err := r.For(mp.Policy())
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", mp.ID, err))
			continue
		}
		rp.riders = append(rp.riders, attachedRider{PolicyRider: pr, amount: amount})
	}
	if rt.Life != nil && !secondary {
		fail("rider_life_sex and rider_life_issue_age are for a term rider on life: secondary, and the record attaches none")
	}
	if len(errs) == 0 {
		errs = append(errs, mp.checkSecondaryLife(e.basis))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for i := range rp.riders {
		if rp.riders[i].Kind.Decrement() {
			rp.ci = &rp.riders[i]
		}
	}
	return rp, nil
}

// checkSecondaryLife checks the record's secondary life against the tables
// its term riders on life: secondary read at its issue age: the rider's
// mortality table, else the base's for the secondary life's sex and issue
// age. rider_life_issue_age must be among the table's issue ages, as the
// insured's issue age must be among the base's (checkIssueAgeTables), not
// read its nearest row. The in-force reader checks it when the record
// loads, and newRiderPolicy again; a rider or table that does not resolve
// is left to newRiderPolicy and the projection, which report it.
func (mp *ModelPoint) checkSecondaryLife(b *assumptions.Basis) error {
	life := mp.Riders.Life
	if life == nil {
		return nil
	}
	p := mp.Policy()
	for _, a := range mp.Riders.Attached {
		r := b.Rider(a.Name)
		if r == nil || r.Kind != assumptions.RiderTerm || r.Life != assumptions.LifeSecondary {
			continue
		}
		var t *assumptions.SelectUltimateTable
		if r.Mortality.IsSet() {
			rate, err := r.Mortality.For(p)
			if err != nil || rate == nil {
				continue
			}
			t = rate.Table
		} else {
			p2 := p
			p2.Sex, p2.IssueAge = life.Sex, life.IssueAge
			m, err := b.MortalityFor(p2)
			if err != nil {
				continue
			}
			t = m.Table
		}
		if t == nil {
			continue
		}
		if _, err := t.QxStrict(life.IssueAge, 1); err != nil {
			return fieldErr(fmt.Errorf("%s: riders %s: rider_life_issue_age: the secondary life's mortality, %s: %w", mp.ID, a.Name, t.Name, err), "rider_life_issue_age")
		}
	}
	return nil
}

// RiderFlows are a policy's rider results, one value per projection month,
// all policies. Their totals are inside the base's columns, so reserves,
// reinsurance and statements need nothing of their own: Premiums inside
// CashFlows.Premiums, DeathClaims inside DeathBenefits; Claims (the living
// claims, rider_claims) is the one outgo with no base column, which Net,
// PVNet, ValueNetOutgo and the PVs add (at the death benefits' timing).
type RiderFlows struct {
	Premiums    []float64 // every rider's premiums
	DeathClaims []float64 // accidental death and term riders' claims
	Claims      []float64 // living claims: claim cost riders' and accelerated CI's
	// Accelerated CI (traditional.go): the claims paid (inside Claims), the
	// policies claiming, the claimants continuing on the residual face at
	// the start of the month, and their death benefits (inside
	// DeathBenefits).
	CIClaims, CIIncidence, ResidualInForce, ResidualDeathBenefits []float64
	// ByRider holds each rider's own columns, in the order the record
	// attaches them.
	ByRider []RiderColumns

	policy *riderPolicy // the policy's riders, for the projection
	// before is working space: the base's lapses leaving before a due
	// premium (lapse.on_due_date: before_premium) by month, written by
	// the traditional projection; nil when there are none.
	before []float64
	// exits is working space for commission chargebacks (expenses.go):
	// the base's exits charged back by month, written by the base
	// projection, and the rider commissions on the chargeback base, added
	// by applyRiders; nil without chargebacks.
	exits []chargebackExits
}

// chargebackExits are one month's base exits charged back, as the base's
// chargeback takes them (expenseMonth.onBase, onLast), the policies that
// paid the month's commission, and the rider commissions paid that month
// on the chargeback base (all policies).
type chargebackExits struct {
	onBase, onLast, payers, paid float64
}

// chargebackExits records month t's exits charged back and its payers,
// from the base's expense month x (nothing on a nil RiderFlows: a policy
// without riders).
func (f *RiderFlows) chargebackExits(t int, payers float64, x *expenseMonth) {
	if f == nil {
		return
	}
	if f.exits == nil {
		f.exits = make([]chargebackExits, len(f.Premiums))
	}
	f.exits[t] = chargebackExits{onBase: x.onBase, onLast: x.onLast, payers: payers}
}

// chargeBack adds the rider commissions on the chargeback base to the base
// commission per policy (B) and charges them back on the base's exits, on
// the base's schedule: with R(t) the rider commission paid per policy to
// the end of month t (each month's divided by the policies that paid it),
// B(t) gains R(t) and the chargeback onBase × R(t) + onLast × R(t − 1).
// Nothing without chargebacks.
func (f *RiderFlows) chargeBack(cf *CashFlows) {
	r := 0.0
	for t := range f.exits {
		x := &f.exits[t]
		last := r
		if x.payers > 0 {
			r += x.paid / x.payers
		}
		cf.CommissionBasePerPolicy[t] += r
		cf.CommissionChargebacks[t] += x.onBase*r + x.onLast*last
	}
}

// lapsedBefore records month t's lapses leaving before the due premium
// (nothing on a nil RiderFlows: a policy without riders).
func (f *RiderFlows) lapsedBefore(t int, lapses float64) {
	if f == nil {
		return
	}
	if f.before == nil {
		f.before = make([]float64, len(f.Premiums))
	}
	f.before[t] = lapses
}

// payers is the base's policies in force at the start of month t that pay
// its premium, if one is due: n less the lapses leaving before it.
func (f *RiderFlows) payers(t int, n float64) float64 {
	if f.before == nil || f.before[t] == 0 {
		return n
	}
	return n - f.before[t]
}

// riderFlowCols are RiderFlows' monthly columns (each of ByRider has riderColumnCols).
var riderFlowCols = colSet[RiderFlows]{
	{"Premiums", func(r *RiderFlows) *[]float64 { return &r.Premiums }, nil},
	{"DeathClaims", func(r *RiderFlows) *[]float64 { return &r.DeathClaims }, nil},
	{"Claims", func(r *RiderFlows) *[]float64 { return &r.Claims }, nil},
	{"CIClaims", func(r *RiderFlows) *[]float64 { return &r.CIClaims }, nil},
	{"CIIncidence", func(r *RiderFlows) *[]float64 { return &r.CIIncidence }, nil},
	{"ResidualInForce", func(r *RiderFlows) *[]float64 { return &r.ResidualInForce }, nil},
	{"ResidualDeathBenefits", func(r *RiderFlows) *[]float64 { return &r.ResidualDeathBenefits }, nil},
}

// RiderColumns are one rider's columns: its premiums, its claims (death or
// living, by its kind), the policies it is in force on at the start of the
// month, and (a term rider on a secondary life, Secondary) the policies
// whose secondary life is alive and covered then (also InForce).
type RiderColumns struct {
	Name                                      string
	Kind                                      assumptions.RiderKind
	Secondary                                 bool
	Premiums, Claims, InForce, SecondaryLives []float64
}

// HasActiveTermRider reports whether any attached term rider is in force
// in the projected months, including a rider on a future issue.
func (f *RiderFlows) HasActiveTermRider() bool {
	if f == nil {
		return false
	}
	for _, r := range f.ByRider {
		if r.Kind == assumptions.RiderTerm && slices.ContainsFunc(r.InForce, func(lives float64) bool { return lives > 0 }) {
			return true
		}
	}
	return false
}

// riderColumnCols are one rider's monthly columns.
var riderColumnCols = colSet[RiderColumns]{
	{"Premiums", func(r *RiderColumns) *[]float64 { return &r.Premiums }, nil},
	{"Claims", func(r *RiderColumns) *[]float64 { return &r.Claims }, nil},
	{"InForce", func(r *RiderColumns) *[]float64 { return &r.InForce }, nil},
	{"SecondaryLives", func(r *RiderColumns) *[]float64 { return &r.SecondaryLives }, nil},
}

func newRiderFlows(n int, rp *riderPolicy) *RiderFlows {
	out := &RiderFlows{policy: rp}
	riderFlowCols.alloc(out, n)
	for _, r := range rp.riders {
		c := RiderColumns{Name: r.Name, Kind: r.Kind, Secondary: r.Kind == assumptions.RiderTerm && r.Life == assumptions.LifeSecondary}
		riderColumnCols.alloc(&c, n)
		out.ByRider = append(out.ByRider, c)
	}
	return out
}

func (f *RiderFlows) clone() *RiderFlows {
	if f == nil {
		return nil
	}
	out := &RiderFlows{policy: f.policy}
	riderFlowCols.clone(out, f)
	for i := range f.ByRider {
		r := &f.ByRider[i]
		c := RiderColumns{Name: r.Name, Kind: r.Kind, Secondary: r.Secondary}
		riderColumnCols.clone(&c, r)
		out.ByRider = append(out.ByRider, c)
	}
	return out
}

// basePremiums is the base's gross premium per policy in each projection
// month, before any rider premium is added: the premium module's (with the
// month's face; none paid before the start) for traditional life, and an
// account value contract's premiums over its policies in force.
func basePremiums(cf *CashFlows, mp *ModelPoint) []float64 {
	out := make([]float64, cf.Len())
	av := cf.AccountValueContract()
	for t := range out {
		switch {
		case av && cf.InForce[t] > 0:
			out[t] = cf.Premiums[t] / cf.InForce[t]
		case !av:
			out[t] = mp.projectedPremiumOn(mp.DurationMonths+t, cf.Face[t], 0)
		}
	}
	return out
}

// applyRiders writes the overlay riders' flows, after the base projection
// (and its accelerated CI decrement) and before reserves, into cf.Riders and
// the base's columns. It reads the base's in-force, deaths, faces, premiums
// and premium due dates, and never changes them but to add the riders'
// premiums, death claims, commissions and expenses.
//
// For month t, with N the base's policies in force at its start (reduced
// paid-up policies take no riders), A the rider's amount, y the policy year
// and x the attained age of the rider's life:
//
//	in force     while N > 0, the policy month is below term_years × 12 and
//	             x is below to_age
//	premium      on the base's due dates: P × rate(x) / 1,000 × B / payments
//	             a year (premium_per_1000; level: the rate at the issue age),
//	             or P × pct × the base's premium per policy
//	             (premium_pct_of_base_premium); P is N but, under
//	             lapse.on_due_date: before_premium, the lapses leaving
//	             before the base's premium (the payers). With premium_years
//	             the premiums stop that many years after issue, and a
//	             premium_per_1000 premium carries on past the base's
//	             premiums on the rider's own mode (premium_mode, else the
//	             base's), its payments a year in the division; on a single
//	             premium base it is on the rider's own mode (else annual,
//	             in advance at each anniversary) from issue, to the end of
//	             the rider's cover unless premium_years ends it sooner
//	             (riderSchedule)
//	ADB          N × q_m × A, q_m the claim rate made monthly as the base's
//	             mortality is: a subset of the base's deaths in expectation,
//	             so lives are not decremented again
//	term         insured life: the base's deaths × A; secondary life: N × S
//	             × q2_m × A, S the secondary life's survival from the
//	             projection start (independent of the insured's)
//	claim cost   P × B × cost(x) / 1,000 / 12 (a waiver of premium's
//	             included): the lapses leaving before the premium are gone
//
// B is the rider's benefit: A for accidental death, term and fixed claim
// cost riders; the base's face for benefit_basis: face; the base's annual
// premium per policy in the policy year for annual_premium; the share
// accelerated × the face for accelerated CI (whose claims traditional.go
// writes). A secondary life term rider's premium is paid on N × S. The
// commissions on rider premiums are commission_pct_of_premium, else the
// base's commission items on premium for the policy year (none for UL and
// IUL, whose commissions are split at the target premium); the premium
// expense expense_pct_of_premium, else the base's maintenance items on
// premium; premium tax the base's; and the acquisition expense on policy
// year 1 premiums the base's acquisition items on premium
// (expenseBasis.onPremium). With commission chargebacks, the rider
// commissions on the chargeback base join the base commission per policy
// and are charged back on the base policy's deaths and lapses, on its
// schedule (chargeBack); a rider ending while the base stays in force is
// not an exit.
func (e *Engine) applyRiders(cf *CashFlows, mp *ModelPoint, pb *assumptions.PolicyBasis) error {
	rf := cf.Riders
	rp := rf.policy
	// The riders add to the legacy totals below: an item column reading
	// months from a total (segments, lazy flows) takes them now, as they
	// were before the riders, as a copy.
	cf.ExpenseFlows.fixSegments()
	n, dur0 := cf.Len(), mp.DurationMonths
	base := basePremiums(cf, mp)
	annual := map[int]float64{}
	annualPremium := func(y int) float64 {
		if x, ok := annual[y]; ok {
			return x
		}
		x := 0.0
		for m := 12 * (y - 1); m < 12*y; m++ {
			if s := m - dur0; m >= mp.PaidMonths && s < n { // projected; else paid before the start, or past the horizon
				x += base[s]
			} else {
				x += mp.PremiumAt(m, 0)
			}
		}
		annual[y] = x
		return x
	}
	atTarget := !productTakesCommissionsOnPremium(e.cfg.Product)                       // UL and IUL: commissions split at the target premium
	var inflation riderInflation                                                       // an item's inflation index not the line's (riderItems)
	cbAll := pb.Chargebacks != nil && pb.Chargebacks.Base == assumptions.ChargebackAll // trail commissions on the chargeback base too
	for i := range rp.riders {
		r := &rp.riders[i]
		col := &rf.ByRider[i]
		secondary := r.Kind == assumptions.RiderTerm && r.Life == assumptions.LifeSecondary
		issueAge := mp.IssueAge
		var sched *assumptions.MortalitySchedule
		if secondary {
			issueAge = rp.life.IssueAge
			if r.Mortality == nil {
				p := mp.Policy()
				p.Sex, p.IssueAge = rp.life.Sex, rp.life.IssueAge
				mortality, err := e.basis.MortalityFor(p)
				if err != nil {
					return fmt.Errorf("%s: riders %s: the secondary life's mortality: %w", mp.ID, r.Name, err)
				}
				s := mortality.Schedule(issueAge, e.valYear)
				sched = &s
			}
		}
		dueOn, err := newRiderSchedule(mp, r.Rider)
		if err != nil {
			return fmt.Errorf("%s: riders %s: %w", mp.ID, r.Name, err)
		}
		// The rider's premium charges: the base's (onPremium), at its own
		// premium expense if it gives one.
		exp := newExpenseBasis(pb)
		if r.Expense != nil {
			exp.premiumExpense = r.Expense
		}
		comm := 0.0
		monthly := func(q float64, dur int) float64 { return pb.Mortality.MonthlyQ(math.Max(0, math.Min(1, q)), dur%12) }
		survival := 1.0 // the secondary life's, from the projection start
		for t := 0; t < n; t++ {
			dur, y := dur0+t, cf.PolicyYear[t]
			age := issueAge + y - 1
			lives := cf.InForce[t]
			payers := rf.payers(t, lives)
			q2 := 0.0
			if secondary {
				if sched != nil {
					_, q2 = sched.Month(dur, e.calYear[t])
				} else {
					q2 = monthly(r.Mortality.DecrementQ(issueAge, y), dur)
				}
				lives *= survival
				payers *= survival
				survival *= 1 - q2
			}
			if lives <= 0 || !riderCoversMonth(r.Rider, dur, age) {
				continue
			}
			benefit := r.amount
			switch {
			case r.Kind.Decrement():
				benefit = r.amount * cf.Face[t]
			case r.Kind == assumptions.RiderClaimCost && r.BenefitBasis == assumptions.BenefitFace:
				benefit = cf.Face[t]
			case r.Kind == assumptions.RiderClaimCost && r.BenefitBasis == assumptions.BenefitAnnualPremium:
				benefit = annualPremium(y)
			}
			premium := 0.0
			switch due, perYear := dueOn.due(dur, cf.PremiumDue[t]); {
			case r.Premium != nil && due:
				premium = payers * r.Premium.Rate(issueAge, y) / 1000 * benefit / perYear
			case r.Premium == nil && dueOn.paying(dur):
				premium = payers * r.PremiumPctOfBase * base[t]
			}
			claim := 0.0
			switch r.Kind {
			case assumptions.RiderAccidentalDeath:
				claim = lives * monthly(r.ClaimRate.Rate(issueAge, y), dur) * benefit
			case assumptions.RiderTerm:
				if secondary {
					claim = lives * q2 * benefit
				} else {
					claim = cf.Deaths[t] * benefit
				}
			case assumptions.RiderClaimCost:
				claim = payers * benefit * r.ClaimCost.Rate(issueAge, y) / 1000 / 12
			}
			col.InForce[t] = lives
			if secondary {
				col.SecondaryLives[t] = lives
			}
			col.Premiums[t] = premium
			if !r.Kind.Decrement() {
				col.Claims[t] = claim
			}
			if r.Kind.DeathClaims() {
				cf.DeathBenefits[t] += claim
				rf.DeathClaims[t] += claim
			} else {
				rf.Claims[t] += claim
			}
			if premium == 0 {
				continue
			}
			rf.Premiums[t] += premium
			cf.Premiums[t] += premium
			switch {
			case r.Commission != nil:
				comm = *r.Commission
			case atTarget:
				comm = 0
			default:
				comm = exp.commissionRate(y)
			}
			ch := exp.onPremium(premium, y, comm)
			// Each item's amount on the premium in its column, and the
			// items outside the legacy rates (riderItems).
			extraComm, extraPrem, extraAcq := exp.riderItems(e, &inflation, premium, t, y, r.Commission != nil || atTarget, r.Expense != nil, cf.Items)
			ch.premium += extraPrem
			ch.acquisition += extraAcq
			if y <= 1 {
				ch.upfront += extraComm
			} else {
				ch.trail += extraComm
			}
			if y <= 1 {
				cf.Commissions[t] += ch.upfront
				cf.CommissionsUpfront[t] += ch.upfront
			} else {
				cf.Commissions[t] += ch.trail
				cf.CommissionsTrail[t] += ch.trail
			}
			cf.PremiumExpenses[t] += ch.premium
			cf.PremiumTax[t] += ch.premiumTax
			cf.AcquisitionExpenses[t] += ch.acquisition
			cf.Expenses[t] += ch.premium + ch.premiumTax + ch.acquisition
			if rf.exits != nil && (y <= 1 || cbAll) {
				rf.exits[t].paid += ch.upfront + ch.trail
			}
		}
		if r.Kind.Decrement() {
			copy(col.Claims, rf.CIClaims)
		}
	}
	rf.chargeBack(cf)
	return nil
}

// riderSchedule is when a rider's premiums fall due (applyRiders). By
// default, on a base paying periodic premiums, they are due with the base's
// (its due dates, its mode): own is false. With premium_years, and on a
// single premium base, the rider has a schedule of its own: its premiums
// stop years × 12 policy months after issue (0: at the end of its cover),
// fall due on the base's due dates while the base pays (before policy
// month baseEnd), and after that at the start of every every-th policy
// month (premium_mode, else the base's mode; annual on a single premium
// base) from the projection's first unpaid month.
type riderSchedule struct {
	own                     bool
	years, baseEnd, every   int
	paidMonths              int
	basePerYear, ownPerYear float64
}

// newRiderSchedule is r's premium schedule on mp's base.
func newRiderSchedule(mp *ModelPoint, r *assumptions.Rider) (riderSchedule, error) {
	s := riderSchedule{years: r.PremiumYears, paidMonths: mp.PaidMonths, basePerYear: float64(mp.PremiumMode.PaymentsPerYear())}
	periodic := mp.PremiumMode != "" && mp.PremiumMode != Single
	s.own = r.PremiumYears > 0 || mp.PremiumMode == Single
	if !s.own {
		return s, nil
	}
	if periodic {
		s.baseEnd = mp.PayYears * 12
		if p := mp.premiumPattern(); p != nil && p.StopAge > 0 {
			s.baseEnd = min(s.baseEnd, max(0, (p.StopAge-mp.IssueAge)*12))
		}
		if mp.HasPLT() {
			s.baseEnd = mp.EndMonths()
		}
	}
	mode := Annual
	switch {
	case r.PremiumMode != "":
		m, err := ParsePremiumMode(r.PremiumMode)
		if err != nil {
			return s, err
		}
		mode = m
	case periodic:
		mode = mp.PremiumMode
	}
	s.every = mode.MonthsBetweenPayments()
	s.ownPerYear = float64(mode.PaymentsPerYear())
	return s, nil
}

// paying reports whether the rider's premium period runs in policy month
// dur (premium_years).
func (s riderSchedule) paying(dur int) bool { return s.years == 0 || dur < 12*s.years }

// due reports whether a rider premium falls due in policy month dur, and
// the payments a year it is one of; baseDue is whether the base's premium
// is due (and projected) then.
func (s riderSchedule) due(dur int, baseDue bool) (bool, float64) {
	switch {
	case !s.own:
		return baseDue, s.basePerYear
	case !s.paying(dur):
		return false, 0
	case dur < s.baseEnd:
		return baseDue, s.basePerYear
	}
	return dur >= s.paidMonths && dur%s.every == 0, s.ownPerYear
}

// RiderAggregate holds a group's rider totals by month (RiderFlows', but
// for the riders' own columns) and the PVs, to the projection start, of the
// rider premiums (at the premiums' timing) and of the living rider claims
// (at the death benefits'). Only policies with riders are in it.
type RiderAggregate struct {
	Premiums, DeathClaims, Claims, CIClaims, ResidualInForce, ResidualDeathBenefits []float64
	PVPremiums, PVDeathClaims, PVClaims                                             float64
}

// riderAggCols are RiderAggregate's monthly columns.
var riderAggCols = colSet[RiderAggregate]{
	{"Premiums", func(r *RiderAggregate) *[]float64 { return &r.Premiums }, nil},
	{"DeathClaims", func(r *RiderAggregate) *[]float64 { return &r.DeathClaims }, nil},
	{"Claims", func(r *RiderAggregate) *[]float64 { return &r.Claims }, nil},
	{"CIClaims", func(r *RiderAggregate) *[]float64 { return &r.CIClaims }, nil},
	{"ResidualInForce", func(r *RiderAggregate) *[]float64 { return &r.ResidualInForce }, nil},
	{"ResidualDeathBenefits", func(r *RiderAggregate) *[]float64 { return &r.ResidualDeathBenefits }, nil},
}

// riderPairs add a policy's rider columns into the group's.
var riderPairs = pairsByName(riderAggCols, riderFlowCols)

// addRiders adds a policy's rider columns; nothing for one without riders.
func (a *Aggregate) addRiders(cf *CashFlows) {
	f := cf.Riders
	if f == nil {
		return
	}
	r := orNew(&a.Riders, a.Len(), riderAggCols)
	riderPairs.add(r, f)
	dPrem, dDeath := cf.discountAt(cf.Timing.Premiums), cf.discountAt(cf.Timing.DeathBenefits)
	for t := range f.Premiums { // the PVs, by hand
		r.PVPremiums += f.Premiums[t] * dPrem[t]
		r.PVDeathClaims += f.DeathClaims[t] * dDeath[t]
		r.PVClaims += f.Claims[t] * dDeath[t]
	}
}

// mergeRiders adds another aggregate's rider totals.
func (a *Aggregate) mergeRiders(o *RiderAggregate) {
	if o == nil {
		return
	}
	riderAggCols.add(orNew(&a.Riders, a.Len(), riderAggCols), o)
	a.Riders.PVPremiums += o.PVPremiums
	a.Riders.PVDeathClaims += o.PVDeathClaims
	a.Riders.PVClaims += o.PVClaims
}

// RiderClaims is month t's living rider claims (rider_claims): 0 when the
// group has no riders.
func (a *Aggregate) RiderClaims(t int) float64 {
	if a.Riders == nil {
		return 0
	}
	return a.Riders.Claims[t]
}

// ciStep is a policy's accelerated critical illness rider through
// its traditional projection (traditional.go), a decrement of the base:
//
//   - Incidence. A third decrement, after deaths and before lapses: of the
//     N policies in force at the start of month t, N × i_m claim, i_m the
//     incidence rate at the attained age (times its scalar) made monthly
//     as the base's mortality is, while the rider is in force (to_age,
//     term_years). Lapses are then (N − deaths − claims) × w_m, and a
//     post-level-term shock lapse is on the policies left after both.
//   - Claim. Each claimant is paid share × the policy's death benefit that
//     month (DeathBenefit[t]: graded, the return of premium on death, an
//     endowment's reduced or no death benefit), the share being the
//     record's amount, at the death benefits' timing, into the rider claims
//     (CIClaims, inside Claims). The rider's premium stays on share × the
//     face.
//   - Residual group (residual_death_benefit: true). The claimants continue
//     as their own group, R, on the face (1 − share) × the face, at the
//     base's mortality, with no further CI and no lapses: R × q_m die, with
//     a death benefit of (1 − share) × the base's death benefit per policy
//     (ResidualDeathBenefits, inside DeathBenefits). Their premiums are
//     waived, or (premiums_after_claim: continue) they pay (1 − share) × the
//     base premium on its due dates, with its commissions and expenses. They
//     are charged the per-policy maintenance expense, hold (1 − share) × the
//     base's cash value per policy (in CashValueInForce), take no riders,
//     and leave at the end of the base's cover (in Expiries); an endowment's
//     are paid (1 − share) × its survival and maturity benefits. Without a
//     residual death benefit, or with a share of 1 (no face left), the
//     claimants leave at the claim.
//
// The insured's other riders end at the claim. The residual group is not
// in the base's in-force, deaths or lapses (a YRT treaty, on the base's
// deaths, does not cede its death benefits; coinsurance and modco cede them
// with every death benefit).
//
// In the traditional month loop it is a step of tradSteps, holding the
// residual group: nil without the rider, when every method returns its
// input unchanged (or 0 claimants, exactly).
type ciStep struct {
	*attachedRider
	out *RiderFlows
	// resLives is the residual group in force at the start of the month
	// (per the model point); resDeaths this month's deaths in it.
	resLives, resDeaths float64
	// The month's claimants, the residual group at its start, the
	// claimants joining it and those whose cover ended with the base's
	// (end), for a policy loan's settlement (loanExits).
	claimed, resStart, joined, ended float64
}

// start readies the step for a policy with the rider r.
func (c *ciStep) start(r *attachedRider, out *RiderFlows) {
	*c = ciStep{attachedRider: r, out: out}
}

// claimants are the month's claims among lives policies in force in policy
// month dur (policy year policyYear), of a policy issued at issueAge: the
// incidence rate is 0 once the rider has ended. With the residual group's
// deaths at the base's monthly rate qm. At a qm of 1 (the end of the
// mortality table) every life dies: no claims.
func (c *ciStep) claimants(pb *assumptions.PolicyBasis, lives, qm float64, dur, issueAge, policyYear int) float64 {
	if c == nil {
		return 0
	}
	c.resDeaths = c.resLives * qm
	c.resStart, c.joined, c.ended, c.claimed = c.resLives, 0, 0, 0
	if qm >= 1 {
		return 0
	}
	c.claimed = (lives - lives*qm) * c.incidence(pb, dur, issueAge, policyYear)
	return c.claimed
}

// incidence is the monthly incidence rate in policy month dur (policy year
// policyYear) of a policy issued at issueAge: 0 once the rider has ended.
func (c *ciStep) incidence(pb *assumptions.PolicyBasis, dur, issueAge, policyYear int) float64 {
	if c.TermYears > 0 && dur >= 12*c.TermYears || c.ToAge > 0 && issueAge+policyYear-1 >= c.ToAge {
		return 0
	}
	return pb.Mortality.MonthlyQ(math.Max(0, math.Min(1, c.Incidence.Rate(issueAge, policyYear))), dur%12)
}

// maintained is the policies charged maintenance, the residual group's
// added; premiums the month's premiums, the residual group's added when
// they continue (a modal premium due).
func (c *ciStep) maintained(maintained, premiums float64, due bool, modal float64) (float64, float64) {
	if c == nil {
		return maintained, premiums
	}
	maintained += c.resLives
	if due && c.PremiumsContinue {
		premiums += c.resLives * (1 - c.amount) * modal
	}
	return maintained, premiums
}

// month writes month t's claims (claimants on the base's death benefit per
// policy benefit) and the residual group's (its deaths, on the same
// benefit), adding the residual group's death benefits to the base's.
func (c *ciStep) month(cf *CashFlows, t int, claimants, benefit float64) {
	if c == nil {
		return
	}
	o := c.out
	claim := claimants * c.amount * benefit
	o.CIIncidence[t], o.CIClaims[t] = claimants, claim
	o.Claims[t] += claim
	o.ResidualInForce[t] = c.resLives
	db := c.resDeaths * (1 - c.amount) * benefit
	o.ResidualDeathBenefits[t] = db
	cf.DeathBenefits[t] += db
}

// leave is the base's in-force after the claimants leave it, the residual
// group taking its deaths and, with a residual death benefit, the
// claimants.
func (c *ciStep) leave(lives, claimants float64) float64 {
	if c == nil {
		return lives
	}
	lives -= claimants
	c.resLives -= c.resDeaths
	if c.residualFace() {
		c.resLives += claimants
		c.joined = claimants
	}
	return lives
}

// residualFace reports whether claimants continue on a residual face: a
// residual death benefit with a share accelerated below 1 (at 1 there is no
// face left, so they leave at the claim).
func (c *ciStep) residualFace() bool { return c.ResidualDeathBenefit && c.amount < 1 }

// endowed are an endowment's policies paid (the residual group on its
// residual face) and counted, from the base's lives.
func (c *ciStep) endowed(lives float64) (paid, count float64) {
	if c == nil {
		return lives, lives
	}
	return lives + (1-c.amount)*c.resLives, lives + c.resLives
}

// expired is the policies paid a return of premium at the end of cover:
// the base's lives, with the residual group on its residual share.
func (c *ciStep) expired(lives float64) float64 {
	if c == nil {
		return lives
	}
	return lives + (1-c.amount)*c.resLives
}

// residual is the residual group in force (0 without the rider).
func (c *ciStep) residual() float64 {
	if c == nil {
		return 0
	}
	return c.resLives
}

// end ends the residual group's cover with the base's.
func (c *ciStep) end() {
	if c != nil {
		c.ended, c.resLives = c.resLives, 0
	}
}

// loanExits fills a policy loan's month (x) with the rider's: the
// claimants and the claim each is paid (share × the base's death benefit
// per policy, x.death), and the residual group's start, deaths, joiners
// and end of cover with what each is paid (its residual share of the
// base's death benefit and of end, what a base policy whose cover ends is
// paid). Nothing on a nil step.
func (c *ciStep) loanExits(x *tradExits, end float64) {
	if c == nil {
		return
	}
	x.claimants, x.claim, x.carry = c.claimed, c.amount*x.death, c.residualFace()
	x.resLives, x.resDeaths, x.resJoined, x.resEnded = c.resStart, c.resDeaths, c.joined, c.ended
	x.resDeath, x.resEnd = (1-c.amount)*x.death, (1-c.amount)*end
}

// residualSurvival is the survival benefit each member of the residual
// group is paid at the month-end, its residual share of paid, the base's
// per policy (endowed); 0 on a nil step.
func (c *ciStep) residualSurvival(paid float64) float64 {
	if c == nil {
		return 0
	}
	return (1 - c.amount) * paid
}

// cashValueInForce is the cash value held at the month-end with the
// residual group's (its residual face's cash value per policy cashValue)
// added.
func (c *ciStep) cashValueInForce(cvif, cashValue float64) float64 {
	if c == nil {
		return cvif
	}
	return cvif + c.resLives*(1-c.amount)*cashValue
}

// riderItem is one rider entry of a record as read: its name (NAME=amount
// in the legacy form, paired false) and, paired, its amount from
// rider_amounts ("" for none).
type riderItem struct {
	name, amount string
	paired       bool
}

// riderAmount reads one rider_amounts entry: held reports whether the
// rider is held (N: not), and amount is its amount, "" for none (blank,
// Y or 0).
func riderAmount(v string) (amount string, held bool) {
	v = strings.TrimSpace(v)
	switch {
	case strings.EqualFold(v, "N"):
		return "", false
	case v == "" || strings.EqualFold(v, "Y"):
		return "", true
	}
	if x, err := yamlx.ParseFinite(v); err == nil && x == 0 {
		return "", true
	}
	return v, true
}

// heldRiders are a record's rider entries (riders and rider_amounts as
// the engine reads them, separated by |): with no amounts, each riders
// entry as written (NAME or NAME=amount, the legacy form); with amounts,
// one per riders entry, the entries rider_amounts says are not held (N)
// left out. A record giving amounts both ways, or as many amounts as
// riders, is an error.
func heldRiders(riders, amounts string) ([]riderItem, error) {
	names := strings.Split(strings.TrimSpace(riders), "|")
	var out []riderItem
	if strings.Trim(amounts, "| ") == "" {
		for _, n := range names {
			out = append(out, riderItem{name: strings.TrimSpace(n)})
		}
		return out, nil
	}
	amts := strings.Split(amounts, "|")
	if len(amts) != len(names) {
		return nil, fmt.Errorf("rider_amounts has %d entries and riders %d: give one amount per rider (blank for none)", len(amts), len(names))
	}
	if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "=") }) {
		return nil, fmt.Errorf("%q gives amounts as NAME=amount and rider_amounts gives them too: give them in rider_amounts only", strings.TrimSpace(riders))
	}
	for k, n := range names {
		amount, held := riderAmount(amts[k])
		if held {
			out = append(out, riderItem{name: strings.TrimSpace(n), amount: amount, paired: true})
		}
	}
	return out, nil
}

// HeldRiderNames are the names of the riders a record holds, from its
// riders and rider_amounts as the engine reads them (separated by |;
// heldRiders): the in-force summary's held-by counts. Nil when they do not
// read. perItem is a layout reading one column per rider (pairRiders).
func HeldRiderNames(riders, amounts string, perItem bool) []string {
	var col record
	col[fRiders], col[fRiderAmounts] = riders, amounts
	if err := pairRiders(&col, perItem); err != nil || strings.TrimSpace(col[fRiders]) == "" {
		return nil
	}
	items, err := heldRiders(col[fRiders], col[fRiderAmounts])
	if err != nil {
		return nil
	}
	var out []string
	for _, it := range items {
		name := it.name
		if !it.paired {
			name, _, _ = strings.Cut(name, "=")
		}
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// pairRiders applies the pairing rules to a record whose layout reads its
// riders, or their amounts, from several columns (or the riders as a
// constant list), after the code tables and before the record is built:
//
//  1. a position whose rider is blank is skipped, its amount with it; one
//     whose amount is held (not blank, 0 or N) rejects the record ("pair
//     k holds 100 with no rider");
//  2. with one column per rider (perItem: the riders a constant list and
//     rider_amounts mapped), a blank or 0 amount is a rider not held (N),
//     and Y one held with no amount. A constant list with no rider_amounts
//     mapped is not perItem: every record holds its riders with no amount.
//
// Lists of different lengths are left as they are, for readRiders' count
// check.
func pairRiders(col *record, perItem bool) error {
	if strings.TrimSpace(col[fRiders]) == "" {
		return nil
	}
	names := strings.Split(col[fRiders], "|")
	var amts []string
	if col[fRiderAmounts] != "" {
		amts = strings.Split(col[fRiderAmounts], "|")
		if len(amts) != len(names) {
			return nil
		}
	}
	var keptNames, keptAmts []string
	for k, n := range names {
		n = strings.TrimSpace(n)
		a := ""
		if amts != nil {
			a = strings.TrimSpace(amts[k])
		}
		if n == "" {
			if amount, held := riderAmount(a); held && amount != "" {
				return fieldErr(fmt.Errorf("%s: pair %d holds %s with no rider", col[fID], k+1, a), fieldRiders, fieldRiderAmounts)
			}
			continue
		}
		if perItem {
			if amount, _ := riderAmount(a); amount == "" && !strings.EqualFold(a, "Y") {
				a = "N"
			}
		}
		keptNames, keptAmts = append(keptNames, n), append(keptAmts, a)
	}
	col[fRiders] = strings.Join(keptNames, "|")
	if amts != nil || perItem {
		col[fRiderAmounts] = strings.Join(keptAmts, "|")
	}
	return nil
}
