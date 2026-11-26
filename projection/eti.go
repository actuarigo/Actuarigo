package projection

// Extended term insurance (ETI): a nonforfeiture option of the traditional
// products (preneed, whole life and term): with eti_election 1, every
// lapse during the premium period takes it (0: every lapse takes the cash
// value; reduced paid-up is not supported). Each month, for the lapses
// electing it (single pay and paid-up policies take none):
//   - Net cash value = the cash value the lapses take (CV at the month-end,
//     or at its start before a due premium) less the loan balance at the
//     month-end. A non-positive net cash value buys nothing:
//     those lapses take cash, 0.
//   - Amount: the face less the loan balance (eti_amount: face_less_debt,
//     the default) or the face. The death benefit follows the policy's face
//     pattern from the lapse date, scaled by the ratio of the amount to the
//     face at lapse (1 under face): amount × face(j) ÷ face(lapse) on death
//     in month j, so on a level face the amount.
//   - Period: the longest whole number of months n with the nonforfeiture
//     basis' NSP of that benefit for n months at the attained age (its
//     ETIValues, on its ETI mortality) at most the net CV (within 10⁻¹² of
//     the NSP to the end of the stream counts as that NSP); the fraction of
//     a month left over is dropped. If the net CV is more than the NSP of
//     term to the end of the basis' stream (the table's end, the end of
//     cover or the maturity age), cover runs to the end and the excess buys
//     a pure endowment, paid then as Maturities (inside Surrenders); a basis
//     that caps it (PureEndowmentCap) caps it at the face, and the value
//     left unused is reported in the run log, not paid. A
//     period of no whole month buys nothing: those lapses take the cash.
//   - ETI policies die at the experience rates × eti_mortality_scalar
//     (deaths × the month's death benefit in DeathBenefits), surrender at
//     the paid-up lapse rates (paid_up_lapse) for their cash value (amount
//     × the NSP of the remaining term, plus any pure endowment's NSP,
//     linear between the start and the end of the month, at τ), and leave
//     at the end of their period as ETI expiries (not in Expiries). They
//     incur per-policy maintenance expenses, and no premiums or
//     commissions.
//   - They are kept in one group per expiry month: every group dies and
//     surrenders at the same rates, so merging the elections of different
//     months with the same expiry month is exact.
//   - The cash value in force holds the ETI cash value at the month-end.

import (
	"fmt"
	"slices"
	"sort"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ETIStatus is a record's policies on extended term insurance at the
// valuation date, per policy: the death benefit then (Amount; it follows
// the face pattern from the record's face), the policy month at whose start
// cover ends (ExpiryMonth) and the pure endowment paid then (Endowment).
// The rolled snapshot writes it (rolled.go): its policies have no premiums,
// loan or riders, and are projected as an ETI group from month 0.
type ETIStatus struct {
	Amount      float64
	ExpiryMonth int
	Endowment   float64
}

// validate checks the status's values and that mp, the record it is on,
// holds nothing an extended term policy does not have (a loan, riders,
// PUAs, dividend accumulations, premium credits): the ETI group projects
// none of them, so a record giving one with eti_amount is refused, naming
// the field, never projected without it. nil on a nil status.
func (s *ETIStatus) validate(mp *ModelPoint) error {
	if s == nil {
		return nil
	}
	id := mp.ID
	par := &mp.Participating
	for _, c := range []struct {
		set   bool
		field string
	}{
		{mp.Loans.Balance != 0, "loan_balance"},
		{len(mp.Riders.Attached) > 0, "riders"},
		{par.PUAFace != 0, "pua_face"},
		{par.DividendAccumulations != 0, "dividend_accumulations"},
		{par.PremiumCredit != 0, "premium_credit"},
		{par.PremiumCreditHeld != 0, "premium_credit_held"},
	} {
		if c.set {
			return fieldErr(fmt.Errorf("%s: %s: a record on extended term (eti_amount) holds no %s: its policies have no premiums, loan, riders or dividend values; leave it blank", id, c.field, c.field), c.field, "eti_amount")
		}
	}
	for _, err := range []error{
		fieldErr(yamlx.NonNegative(id+": eti_amount", s.Amount), "eti_amount"),
		fieldErr(yamlx.NonNegative(id+": eti_endowment", s.Endowment), "eti_endowment"),
	} {
		if err != nil {
			return err
		}
	}
	if s.ExpiryMonth <= 0 {
		return fieldErr(fmt.Errorf("%s: eti_expiry_month %d: a record on extended term needs the policy month its cover ends, above 0", id, s.ExpiryMonth), "eti_expiry_month")
	}
	return nil
}

// ETIFlows are a line's extended term insurance columns, one value per
// projection month, all policies: the lapses electing ETI, the ETI policies
// and their amounts in force at the start of the month, their deaths, and
// the policies whose period ends at the month-end.
//
// Rolled is the ETI groups in force at the start of the month a rolled
// snapshot asks for (Engine.ForRoll), for its records (rolled.go): written
// only on a roll, nil otherwise.
type ETIFlows struct {
	Elections, InForce, AmountInForce, Deaths, Expiries []float64
	Rolled                                              []ETICohort
	RolledMonth                                         int // the month Rolled is at; 0 without a roll
	lapseBeforePremium                                  bool
}

// CanElect reports whether the projected base policy can elect extended
// term under its premium schedule, even if the projection has no lapses.
func (f *ETIFlows) CanElect(mp *ModelPoint) bool {
	return f != nil && mp.canElectExtendedTerm(f.lapseBeforePremium)
}

// ETICohort is a group of ETI policies at the start of a month, in totals:
// the policies (Lives), their death benefit (Amount, in units of the face at
// the projection start: the group pays Amount × face(j) ÷ face(0) on death
// in month j) and pure endowment, and the policy month at whose start their
// cover ends.
type ETICohort struct {
	ExpiryMonth              int
	Lives, Amount, Endowment float64
}

// etiFlowCols are ETIFlows' monthly columns.
var etiFlowCols = colSet[ETIFlows]{
	{"Elections", func(e *ETIFlows) *[]float64 { return &e.Elections }, nil},
	{"InForce", func(e *ETIFlows) *[]float64 { return &e.InForce }, nil},
	{"AmountInForce", func(e *ETIFlows) *[]float64 { return &e.AmountInForce }, nil},
	{"Deaths", func(e *ETIFlows) *[]float64 { return &e.Deaths }, nil},
	{"Expiries", func(e *ETIFlows) *[]float64 { return &e.Expiries }, nil},
}

func (f *ETIFlows) clone() *ETIFlows {
	c := cloneFlows(f, etiFlowCols)
	if c != nil {
		c.Rolled = slices.Clone(f.Rolled) // the buffer's own, written again by the next policy
	}
	return c
}

// etiGroup is the ETI policies whose cover ends at the start of policy
// month expiry: their number, total amount and total pure endowment. The
// amount is in units of the face at the projection start: the group pays
// amount × face(j) ÷ face(projection start) on death in month j (every
// group follows the same face pattern, so merging groups is exact).
type etiGroup struct {
	expiry               int
	lives, amount, endow float64
}

// etiPolicy is one policy's ETI state through its projection.
type etiPolicy struct {
	vals     ETIValues
	election float64
	fullFace bool    // eti_amount: face
	scalar   float64 // eti_mortality_scalar
	face0    float64 // the face at the projection start, the unit of a group's amount
	groups   []etiGroup
	out      *ETIFlows
	// rollAt is the month whose groups at its start a rolled snapshot
	// asks for (Engine.ForRoll); 0 without.
	rollAt int
	// aboveFace is the elections that bought a pure endowment above the
	// face, for the run's warning.
	aboveFace float64
	// capped is set when the basis caps the pure endowment at the face
	// (PureEndowmentCap); cappedElect is the elections the cap cut, and
	// unused the value it left unused (the excess pure endowment's NSP at
	// the election, all of them), for the run's warning.
	capped              bool
	cappedElect, unused float64
}

// PureEndowmentCap is extended term values whose basis caps the pure
// endowment ETI buys at the face (the SNFL basis'
// cap_pure_endowment_at_face).
type PureEndowmentCap interface {
	CapsPureEndowment() bool
}

// pattern is the face pattern's value for a face: face ÷ the face at the
// projection start (1 on a level face, exactly).
func (p *etiPolicy) pattern(face float64) float64 {
	if p.face0 <= 0 {
		return 1
	}
	return face / p.face0
}

// newETIPolicy sets up a policy's ETI from its basis; nil when it elects
// none.
func (e *Engine) newETIPolicy(mp *ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (*etiPolicy, error) {
	if pb.ETIElection <= 0 {
		if mp.Traditional.ETI != nil {
			return nil, fmt.Errorf("%s: eti_amount: a record on extended term needs a line with eti_election above 0", mp.ID)
		}
		return nil, nil
	}
	switch {
	case pb.Dividends != nil:
		return nil, fmt.Errorf("%s: eti_election is not available on a participating line yet", mp.ID)
	case cf.nf.ETI == nil:
		return nil, fmt.Errorf("%s: eti_election needs a nonforfeiture basis that gives extended term values", mp.ID)
	}
	capped := false
	if c, ok := cf.nf.ETI.(PureEndowmentCap); ok {
		capped = c.CapsPureEndowment()
	}
	p := &etiPolicy{vals: cf.nf.ETI, election: pb.ETIElection, fullFace: pb.ETIAmount == assumptions.ETIFace,
		scalar: pb.ETIMortalityScalar, face0: mp.Face, out: reuse(&cf.ETI, e.n, etiFlowCols), capped: capped, rollAt: e.rollAt}
	p.out.Rolled, p.out.RolledMonth = p.out.Rolled[:0], 0
	p.out.lapseBeforePremium = pb.LapseBeforePremium
	if s := mp.Traditional.ETI; s != nil {
		// A record on extended term: its policies are one group from the
		// start, none on the base (lives).
		if s.ExpiryMonth <= mp.DurationMonths {
			return nil, fmt.Errorf("%s: eti_expiry_month %d is not after the policy month at the valuation date (%d)", mp.ID, s.ExpiryMonth, mp.DurationMonths)
		}
		n := mp.PolicyCount
		p.add(etiGroup{expiry: s.ExpiryMonth, lives: n, amount: n * s.Amount / p.pattern(mp.FaceAt(mp.DurationMonths)), endow: n * s.Endowment})
	}
	return p, nil
}

// baseLives is a record's policies on the base at the projection start:
// none on a record on extended term (ETIStatus), all otherwise.
func (p *etiPolicy) baseLives(mp *ModelPoint) float64 {
	if p != nil && mp.Traditional.ETI != nil {
		return 0
	}
	return mp.PolicyCount
}

// snapshot keeps the groups in force at the start of month t when it is
// the month a rolled snapshot asks for (rollAt).
func (p *etiPolicy) snapshot(t int) {
	if t != p.rollAt || t == 0 {
		return
	}
	p.out.RolledMonth = t
	for _, g := range p.groups {
		p.out.Rolled = append(p.out.Rolled, ETICohort{ExpiryMonth: g.expiry, Lives: g.lives, Amount: g.amount, Endowment: g.endow})
	}
}

// buy takes the lapses electing ETI in policy month dur: elect of them
// (lives), on a net cash value netCV per policy, buying at policy month k
// (the month-end, or the month's start before a due premium), on a face of
// face and a loan balance of loan per policy. It returns the lapses it
// took; those whose net cash value buys no cover take the cash.
func (p *etiPolicy) buy(dur, k int, elect, netCV, face, loan float64) float64 {
	if p == nil || elect <= 0 || netCV <= 0 {
		return 0
	}
	amount := face
	if !p.fullFace {
		amount = face - loan
	}
	end := p.vals.End()
	if amount <= 0 || k >= end {
		return 0
	}
	// The amount in units of the face pattern: it follows the pattern from
	// the face at lapse.
	amount /= p.pattern(face)
	value := netCV / amount
	n, endow := end-k, 0.0
	switch full := p.vals.TermNSP(k, n); {
	case value > full:
		if pe := p.vals.EndowmentNSP(k); pe > 0 {
			endow = (value - full) / pe * amount // the excess buys a pure endowment at the end
			if p.capped && endow > face {        // capped at the face: the rest of the value is unused, reported
				p.cappedElect += elect
				p.unused += elect * (endow - face) * pe
				endow = face
			}
		}
	case value < full*(1-etiFullTolerance):
		// The longest n with TermNSP(k, n) ≤ value: the NSP rises with n.
		n = sort.Search(n+1, func(m int) bool { return p.vals.TermNSP(k, m) > value }) - 1
	}
	// Otherwise the value is the full term's NSP to rounding: cover to the end.
	expiry := k + n
	if expiry <= dur+1 && endow == 0 {
		return 0 // no whole month of cover: the cash
	}
	p.add(etiGroup{expiry: expiry, lives: elect, amount: elect * amount, endow: elect * endow})
	if endow > face {
		p.aboveFace += elect
	}
	return elect
}

// endowmentAboveFace is the elections that bought a pure endowment above
// the face; 0 on a nil policy.
func (p *etiPolicy) endowmentAboveFace() float64 {
	if p == nil {
		return 0
	}
	return p.aboveFace
}

// endowmentCapped is the elections whose pure endowment the cap cut to the
// face, and the value it left unused; 0 on a nil policy.
func (p *etiPolicy) endowmentCapped() (elect, unused float64) {
	if p == nil {
		return 0, 0
	}
	return p.cappedElect, p.unused
}

// etiFullTolerance is the relative shortfall from the NSP of term to the
// end within which a value buys cover to the end: a paid-up policy's cash
// value is that NSP (its death benefit follows the same face pattern), and
// the last bit of rounding must not decide its last month of cover.
const etiFullTolerance = 1e-12

// add puts a group in, merged with the one of the same expiry month.
func (p *etiPolicy) add(g etiGroup) {
	for i := range p.groups {
		if p.groups[i].expiry == g.expiry {
			p.groups[i].lives += g.lives
			p.groups[i].amount += g.amount
			p.groups[i].endow += g.endow
			return
		}
	}
	p.groups = append(p.groups, g)
}

// value is a group's cash value at policy month k: its amount × the NSP of
// the term left, and its pure endowment's NSP.
func (p *etiPolicy) value(g *etiGroup, k int) float64 {
	v := 0.0
	if g.expiry > k {
		v = g.amount * p.vals.TermNSP(k, g.expiry-k)
	}
	if g.endow > 0 && k <= p.vals.End() {
		v += g.endow * p.vals.EndowmentNSP(k)
	}
	return v
}

// etiMonth is what the ETI policies did in a month.
type etiMonth struct {
	inForce       float64 // at the start of the month
	deathBenefits float64
	surrenders    float64 // their cash values, at τ
	maturities    float64 // pure endowments paid at the end
}

// month runs projection month t (policy month dur, face face) for the ETI
// policies in force at its start: deaths at the base policy's experience
// rate, the annual q (rate) × the ETI scalar (a rate of 1 stays 1), made
// monthly as the basis does; paid-up surrenders at wpu; expiries at the
// month-end. qm is the base policy's monthly rate, used as it is when the
// scalar is 1.
func (p *etiPolicy) month(t, dur int, mort *assumptions.ExperienceMortality, face, rate, qm, wpu, tau float64) etiMonth {
	var m etiMonth
	if p == nil {
		return m
	}
	w := p.pattern(face)
	qe := qm
	if p.scalar != 1 {
		qe = mort.MonthlyQ(assumptions.ScaledQ(rate, p.scalar), dur%12)
	}
	p.snapshot(t)
	o := p.out
	o.InForce[t], o.AmountInForce[t], o.Deaths[t], o.Expiries[t] = 0, 0, 0, 0
	kept := p.groups[:0]
	for i := range p.groups {
		g := p.groups[i]
		o.InForce[t] += g.lives
		o.AmountInForce[t] += g.amount * w
		m.inForce += g.lives
		deaths := g.lives * qe
		o.Deaths[t] += deaths
		m.deathBenefits += g.amount * w * qe
		share := (1 - qe) * wpu // of the group, surrendering
		if share > 0 {
			m.surrenders += share * ((1-tau)*p.value(&g, dur) + tau*p.value(&g, dur+1))
		}
		stay := (1 - qe) * (1 - wpu)
		g.lives, g.amount, g.endow = g.lives*stay, g.amount*stay, g.endow*stay
		if dur+1 >= g.expiry {
			o.Expiries[t] += g.lives
			m.maturities += g.endow
			continue
		}
		kept = append(kept, g)
	}
	p.groups = kept
	return m
}

// elected records the lapses taking ETI in month t.
func (p *etiPolicy) elected(t int, lives float64) {
	if p != nil {
		p.out.Elections[t] = lives
	}
}

// cashValueInForce is the ETI policies' cash value at the end of policy
// month dur.
func (p *etiPolicy) cashValueInForce(dur int) float64 {
	if p == nil {
		return 0
	}
	v := 0.0
	for i := range p.groups {
		v += p.value(&p.groups[i], dur+1)
	}
	return v
}

// inForce is the ETI policies in force after the month's decrements.
func (p *etiPolicy) inForce() float64 {
	if p == nil {
		return 0
	}
	n := 0.0
	for _, g := range p.groups {
		n += g.lives
	}
	return n
}

// ETIAggregate holds a group's ETI totals by month (ETIFlows' columns) and
// the ETI policies in force at the end of the projection.
type ETIAggregate struct {
	Elections, InForce, AmountInForce, Deaths, Expiries []float64
	EndInForce                                          float64
}

// etiAggCols are ETIAggregate's monthly columns.
var etiAggCols = colSet[ETIAggregate]{
	{"Elections", func(e *ETIAggregate) *[]float64 { return &e.Elections }, nil},
	{"InForce", func(e *ETIAggregate) *[]float64 { return &e.InForce }, nil},
	{"AmountInForce", func(e *ETIAggregate) *[]float64 { return &e.AmountInForce }, nil},
	{"Deaths", func(e *ETIAggregate) *[]float64 { return &e.Deaths }, nil},
	{"Expiries", func(e *ETIAggregate) *[]float64 { return &e.Expiries }, nil},
}

// etiPairs add a policy's ETI columns into the group's.
var etiPairs = pairsByName(etiAggCols, etiFlowCols)

// addETI adds a policy's ETI columns; nothing for a policy without.
func (a *Aggregate) addETI(cf *CashFlows, s Summary) {
	if cf.ETI == nil {
		return
	}
	e := orNew(&a.ETI, a.Len(), etiAggCols)
	etiPairs.add(e, cf.ETI)
	e.EndInForce += s.EndETIInForce
}

// mergeETI adds another aggregate's ETI totals.
func (a *Aggregate) mergeETI(o *ETIAggregate) {
	if o == nil {
		return
	}
	e := orNew(&a.ETI, a.Len(), etiAggCols)
	etiAggCols.add(e, o)
	e.EndInForce += o.EndInForce
}

// etiPurchaseMonth applies the premium-period boundary at the month-end,
// or the month-start if the lapse precedes a due premium.
func etiPurchaseMonth(dur, payYears int, single, beforePremium bool) (int, bool) {
	k := dur + 1
	if beforePremium {
		k = dur
	}
	return k, !single && k < payYears*12
}

// canElectExtendedTerm checks the first projected policy month. The
// purchase month never decreases, so if it is outside the premium payment
// period, no later month can qualify either.
func (mp *ModelPoint) canElectExtendedTerm(lapseBeforePremium bool) bool {
	dur := max(mp.DurationMonths, 0) // future issues start at duration zero
	beforePremium := lapseBeforePremium && mp.PremiumProjected(dur)
	_, ok := etiPurchaseMonth(dur, mp.PayYears, !mp.PeriodicPremiums(), beforePremium)
	return ok
}

// CanElectExtendedTerm checks a record's configured extended term election
// before projecting. A nil engine uses the durations already on the record.
func (e *Engine) CanElectExtendedTerm(mp *ModelPoint, pb *assumptions.PolicyBasis) bool {
	if pb.ETIElection <= 0 || !mp.PeriodicPremiums() {
		return false
	}
	policy := *mp
	if e != nil && e.setDurations(&policy) != nil {
		return false // projection reports an invalid date
	}
	if policy.Premium == nil && pb.Premium != nil {
		policy.Premium = premiumPatternFromBasis(pb.Premium)
	}
	return policy.canElectExtendedTerm(pb.LapseBeforePremium)
}

// electing is the month's lapses electing extended term (eti.go), bought at
// the values the lapses take (in the month before a due premium with
// lapses before premium, at the start of the month): only by a periodic
// premium policy in its premium-paying period. 0 without ETI.
func (p *etiPolicy) electing(dur, payYears int, single, beforePremium bool, lapses, election, netCV, face, loan float64) float64 {
	if p == nil {
		return 0
	}
	k, ok := etiPurchaseMonth(dur, payYears, single, beforePremium)
	if !ok {
		return 0
	}
	return p.buy(dur, k, lapses*election, netCV, face, loan)
}

// mature pays month t's ETI pure endowments at the end of their cover,
// through Maturities, inside Surrenders: after the base's, par's and the
// endowment's or maturity age's.
func (p *etiPolicy) mature(cf *CashFlows, t int, maturities float64) {
	if p == nil || maturities == 0 {
		return
	}
	cf.Maturities[t] += maturities
	cf.Surrenders[t] += maturities
}
