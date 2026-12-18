// PRODUCT: UL with secondary guarantees.
// Each secondary guarantee is valued on its own and the greatest reserve is held.
// VALUATION BASIS: AG XXXVIII §§7, 8A, 8B, 8C and 8E Method I,
// post-processing the Model 830 §7 pair; Model 585 remains independent.
// REGULATORY REGIME: US statutory pre-PBR; unvetted, not for filing.
//
// These calculations have not been vetted. Do not rely on them for valuation reporting.
// Independent actuarial review is required.
// Minimum premiums for 8A–8C and 8E are annual zero-to-zero premiums (shadow)
// or the contractual annual requirement (premium tests). Zero valuation lapse
// is used; the maximum lapse table is a limit, never a default assumption.
// Shadow premiums and funding use the projection's monthly rated charges,
// NAR convention and credits. Premium-test minimums account for contractual
// accrual and interest. Steps 3–9 use the funding actually projected at
// each bracketing anniversary, with its unmodified full-funding denominator.
// Their annual increments are interpolated; no current-year funding is
// subtracted from either side of the ratio. This avoids a collapsing
// denominator and a discontinuity in a segment's last policy year.
// Step 2 and Steps 3–9 are evaluated for possible segment ending dates;
// the greatest complete adjusted basic/deficiency pair is retained. 8A is
// unsegmented (confirmed, including the pre-2003 route).
// Before max(2003-01-01, state adoption), only Steps 1–2 apply,
// with §7 catch-up. The AG38 terminal increment takes the Step 2 timing
// convention; no new timing, claim or death-timing refusals are imposed.
// Both surrender-charge NLPs use one minimum basic-mortality curve; the
// segmentation adjustment changes boundaries, not mortality probabilities.
// 2020+ and vm20_elected retain legacy 585 / §7, explicitly labeled AG38
// excluded and VM-20 NOT CALCULATED. This compatibility was selected
// behavior; it is not a VM-20 implementation.
// Filed Method I classification (including INT 22 and the Index/opinion
// tests) is asserted per plan/form or homogeneous band, not inferred from
// catch_up. Method II, Design 3, prefunding caps and unsupported
// charge/credit designs remain outside scope. Section 8D and
// 8C asset adequacy additions remain external. The §3A(2) exemption is not
// tested: qualifying short guarantees are conservatively valued.
// Sources: NAIC APPM 2026, AG XXXVIII §§7, 8A–C, 8E; INT 22, 33 and 37;
// the user-supplied REF_AG38_knowledge.md informed these implementation choices.
package reserves

import (
	"fmt"
	"math"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

type ag38Options struct {
	method   string
	byPlan   map[string]string
	vm20     bool
	adoption time.Time
}

var ag38OptionKeys = []string{"ag38_method", "vm20_elected", "ag38_adoption_date", "ag38_method_by_plan"}

func (o *usStatLifeOptions) parseAG38(key, product string, opts map[string]any, allowMethodII bool) []error {
	var errs []error
	for _, k := range ag38OptionKeys {
		if _, ok := opts[k]; ok && !projection.ProductStatUniversalLife(product) {
			errs = append(errs, fmt.Errorf("%s.%s: only a ul band takes it", key, k))
		}
	}
	if !projection.ProductStatUniversalLife(product) {
		return errs
	}
	o.ag38.adoption = xxxDate
	if v, ok := opts["ag38_method"]; ok {
		str, ok := v.(string)
		if !ok {
			errs = append(errs, fmt.Errorf("%s.ag38_method: give method_i_design_1 or method_i_design_2", key))
		} else {
			var err error
			o.ag38.method, err = yamlx.Choice(key+".ag38_method", str, "method_i_design_1", "method_i_design_2", "method_i_design_3", "method_ii")
			if err != nil {
				errs = append(errs, err)
			}
			if str == "method_i_design_3" || str == "method_ii" && !allowMethodII {
				errs = append(errs, fmt.Errorf("%s.ag38_method: AG 38 %s is not implemented; premium-pattern search and multiple charge sets must not be approximated by Method I", key, str))
			}
		}
	}
	if v, ok := opts["ag38_method_by_plan"]; ok {
		entries, ok := v.(map[string]any)
		if !ok || len(entries) == 0 {
			errs = append(errs, fmt.Errorf("%s.ag38_method_by_plan: give plan_code: filed_method entries", key))
		} else {
			o.ag38.byPlan = make(map[string]string, len(entries))
			for plan, value := range entries {
				method, ok := value.(string)
				if !ok || plan == "" || (method != "method_i_design_1" && method != "method_i_design_2") {
					errs = append(errs, fmt.Errorf("%s.ag38_method_by_plan.%s: only method_i_design_1 and method_i_design_2 are implemented", key, plan))
				} else {
					o.ag38.byPlan[plan] = method
				}
			}
		}
	}

	if v, ok := opts["vm20_elected"]; ok {
		b, ok := v.(bool)
		if !ok {
			errs = append(errs, fmt.Errorf("%s.vm20_elected: give true or false", key))
		}
		o.ag38.vm20 = b
	}
	if v, ok := opts["ag38_adoption_date"]; ok {
		str, ok := v.(string)
		d, err := time.Parse(yamlx.DateLayout, str)
		if !ok || err != nil {
			errs = append(errs, fmt.Errorf("%s.ag38_adoption_date: give YYYY-MM-DD", key))
		} else {
			o.ag38.adoption = d
		}
	}
	return errs
}

type ag38Section string

const (
	ag38Step2  ag38Section = "8A_steps_1_2"
	ag38Legacy ag38Section = "AG38_excluded_legacy_section_7"
	ag38A      ag38Section = "8A"
	ag38B      ag38Section = "8B"
	ag38C      ag38Section = "8C"
	ag38E      ag38Section = "8E"
)

func (o ag38Options) forPlan(plan string) ag38Options {
	if method, ok := o.byPlan[plan]; ok {
		o.method = method
	}
	return o
}

func (o ag38Options) methodIIRefusal() *Refusal {
	if o.method != "method_ii" {
		return nil
	}
	return &Refusal{Method: "AG 38", Feature: "Method II",
		Reason: "Actuarigo values secondary guarantees on AG 38 Method I only",
		err:    fmt.Errorf("AG 38: ag38_method %s is not implemented", o.method)}
}

func (o ag38Options) section(issue time.Time) (ag38Section, error) {
	if issue.Year() >= 2020 || o.vm20 {
		return ag38Legacy, nil
	}
	effective := time.Date(2003, 1, 1, 0, 0, 0, 0, time.UTC)
	if o.adoption.After(effective) {
		effective = o.adoption
	}
	if issue.Before(effective) {
		return ag38Step2, nil
	}

	switch {
	case issue.Before(time.Date(2005, 7, 1, 0, 0, 0, 0, time.UTC)):
		return ag38A, nil
	case issue.Year() < 2007:
		return ag38B, nil
	case issue.Year() < 2013:
		return ag38C, nil
	}
	if r := o.methodIIRefusal(); r != nil {
		return "", r
	}
	if o.method == "" {
		return "", yamlx.Missing("options.ag38_method", "method_i_design_1 or method_i_design_2 (the filed AG 38 classification; no default)")
	}
	if o.method != "method_i_design_1" && o.method != "method_i_design_2" {
		return "", fmt.Errorf("AG 38: ag38_method %s is not implemented", o.method)
	}
	return ag38E, nil
}

// checkDesign checks guarantee index of all against the filed Method I
// classification: Design 1 a shadow account, Design 2 a premium test. On a
// policy carrying both kinds whose filing matches one of them, each leg is
// valued on its own kind's design (each guarantee is valued on its own and
// the greatest reserve held); a policy no leg of which matches its filing
// is refused.
func (o ag38Options) checkDesign(section ag38Section, all []assumptions.PolicySecondaryGuarantee, index int, plan string) error {
	if section != ag38E {
		return nil
	}
	matches := func(g assumptions.PolicySecondaryGuarantee) bool {
		if g.Kind == assumptions.SGShadowAccount {
			return o.method == "method_i_design_1"
		}
		return o.method == "method_i_design_2"
	}
	g := all[index]
	if matches(g) {
		return nil
	}
	for _, other := range all {
		if other.Kind != g.Kind && matches(other) {
			return nil
		}
	}
	return fmt.Errorf("AG 38: filed ag38_method %s does not match secondary guarantee %s (plan %s)", o.method, g.Kind, plan)
}

// ag38Steps implements §§8A–C / 8E Method I Steps 4, 6–9. Inputs are per
// policy. Negative Method I funding is handled by §7 before these steps.
func ag38Steps(section ag38Section, basic, deficiency, nsp, funding, full, surrender, nlpRatio float64) (b, d float64) {
	base := basic + deficiency
	ratio := 0.0
	if full > 0 {
		ratio = math.Max(0, funding) / full
	}
	// A zero denominator does not classify a positive dollar as fully
	// funded. At an expired anniversary there is no remaining increment.
	if section != ag38A {
		ratio = math.Min(1, 0.93*ratio)
	}

	d = math.Max(0, deficiency*(1-ratio))
	charge := math.Max(0, surrender)
	if section != ag38A {
		charge *= nlpRatio
	}
	if section == ag38B && funding >= full {
		charge = 0
	}
	total := math.Min(nsp, base+ratio*(nsp-base)) - charge
	if total < base {
		if section != ag38E {
			return basic, deficiency
		} // 8A–C stop; 8E still applies Step 9.
		total = base
	}
	return total - d, d
}

// ag38CatchUp is §7's proportional allocation, including an exhausted pair.
func ag38CatchUp(b, d, shortfall float64) (float64, float64) {
	if b+d <= 0 {
		return 0, 0
	}
	share := math.Max(0, 1-math.Max(0, shortfall)/(b+d))
	return b * share, d * share
}

type ag38Candidate struct {
	end       int
	step2     lifeMonthEnd
	terminal  lifeMonthEnd
	nsp, full []float64 // NSP annually; full funding monthly
	nlpRatio  float64
}
type ag38Valuation struct {
	guarantee         int
	section           ag38Section
	candidates        []ag38Candidate
	catchUp           bool
	funding           []float64 // actual/projected funding at policy anniversaries, before the next premium
	surrender         []float64 // contractual surrender charge at each anniversary
	observedSurrender []float64 // AV minus CSV observed at each anniversary
	roll              func(float64, float64, int) (float64, error)
	mp                *projection.ModelPoint
	months            int
	load              assumptions.RepeatingVector
	shadow            bool
	timing            string
}

// newAG38 keeps reported Step 2 values and canonical terminal values
// separately, so every previously supported timing convention survives.
func newAG38(s *projection.Summary, pb *usStatPolicyBasis, gross []float64, last, index int) (*ag38Valuation, error) {
	mp, ul := &s.ModelPoint, s.UniversalLife
	o := pb.band.life
	options := o.ag38.forPlan(mp.PlanCode)
	section, err := options.section(mp.IssueDate)
	pb.ag38Section = section
	if err != nil {
		return nil, err
	}
	g := ul.SecondaryGuarantees[index]
	if err := options.checkDesign(section, ul.SecondaryGuarantees, index, mp.PlanCode); err != nil {
		return nil, err
	}
	// Catch-up does not identify designs terminating at exactly zero (INT 22).
	// For section 8E, eligibility is asserted by the filed classification.
	n := len(gross) - 1
	out := &ag38Valuation{guarantee: index, section: section, catchUp: g.CatchUp, load: g.PremiumLoad, shadow: g.Kind == assumptions.SGShadowAccount, timing: o.tm.convention}
	if section == ag38Legacy {
		me, err := xxxMonthEnd(sgTerm(mp, gross), pb, max(last, 12*n), nil, nil)
		if err != nil {
			return nil, err
		}
		out.catchUp = false
		out.candidates = []ag38Candidate{{end: n, step2: me}}
		return out, nil
	}
	// The charge at anniversary y is policy year y+1's contractual rate.
	// Read it independently of the current valuation month (including the
	// record's surrender-charge face). Monthly/annual grading agree here.
	out.surrender = make([]float64, n+1)
	chargeFace := mp.Face
	if f := mp.UniversalLife.SurrenderChargeFace; f != nil {
		chargeFace = *f
	}
	if ul.SurrenderCharge != nil {
		for y := range out.surrender {
			rate, _ := ul.SurrenderCharge.Per1000(mp.IssueAge, y+1)
			out.surrender[y] = rate * chargeFace / 1000
		}
	}

	if err := ag38CheckLoans(g); err != nil {
		return nil, err
	}
	xv, err := xxxValuation(sgTerm(mp, gross), pb, nil, nil)
	if err != nil {
		return nil, err
	}
	ends := []int{n}
	if section != ag38A && section != ag38Step2 {
		ends = nil
		for _, seg := range xv.segs {
			ends = append(ends, seg.to)
		}
	}
	fund, err := newSGFunding(g, ul, mp, gross)
	if err != nil {
		return nil, err
	}
	out.mp, out.months = mp, 12*n
	out.roll = fund.roll

	// Both NLPs and the NSP use one minimum basic-mortality curve, without
	// a segment-dependent switch. The segmentation adjustment changes only
	// premium/mortality ratio break tests; it is not a mortality multiplier.
	tbl, err := o.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		return nil, err
	}
	whole := tbl.LastAge() + 1 - mp.IssueAge
	wholeGross := make([]float64, whole+1)
	st, _, err := lifeStream(sgTerm(mp, wholeGross), pb, nil)
	if err != nil {
		return nil, err
	}
	q := make([]float64, whole)
	costs := make([]float64, whole)
	survival := make([]float64, whole)
	for y := range whole {
		q[y] = tbl.Qx(mp.IssueAge, y+1) * factorAt(o.xxx.selectFactors, y+1)
		if q[y] < 0 || q[y] > 1 {
			return nil, fmt.Errorf("AG 38: basic mortality outside [0,1] in policy year %d", y+1)
		}
		p, d := 1.0, 1.0
		for m := range 12 {
			qm := uddQ(q[y], m)
			costs[y] += p * qm * d * st.vDeath[m] * st.db[12*y+m]
			p *= 1 - qm
			d *= st.v
		}
		if o.tm.claims == claimsAG32Third || o.tm.claims == claimsAG32Half {
			costs[y] *= o.tm.claimsFactor(pb.valuationRate)
		}
		survival[y] = (1 - q[y]) / (1 + pb.valuationRate)
	}
	pv := func(end int) ([]float64, float64) {
		a := 0.0
		v := make([]float64, end+1)
		for y := end - 1; y >= 0; y-- {
			v[y] = costs[y] + survival[y]*v[y+1]
			a = 1 + survival[y]*a
		}
		nlp := 0.0
		if a > 0 {
			nlp = v[0] / a
		}
		return v, nlp
	}
	_, wlNLP := pv(whole)
	canonicalOptions := *o
	canonicalOptions.tm.convention = timingInterpolated
	canonicalOptions.tm.deferredAsset = false
	band := *pb.band
	band.life = &canonicalOptions
	canonical := *pb
	canonical.band = &band
	for _, end := range ends {
		term := sgTerm(mp, gross[:end+1])
		value := func(b *usStatPolicyBasis) (lifeMonthEnd, error) {
			if section == ag38A || section == ag38Step2 {
				return floorPreXXX(term, b, max(last, 12*end), nil, nil)
			}
			return xxxMonthEnd(term, b, max(last, 12*end), nil, nil)
		}
		me, err := value(pb)
		if err != nil {
			return nil, err
		}
		terminal, err := value(&canonical)
		if err != nil {
			return nil, err
		}
		c := ag38Candidate{end: end, step2: me, terminal: terminal}
		var nlp float64
		c.nsp, nlp = pv(end)
		if wlNLP > 0 {
			c.nlpRatio = nlp / wlNLP
		}
		if c.full, err = fund.full(end); err != nil {
			return nil, err
		}
		out.candidates = append(out.candidates, c)
	}
	if _, ok := openingSGFunding(s, index); ok {
		if err := out.bindFunding(s, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sgFunding is one secondary guarantee's funding, by policy month m from
// issue: a shadow account's monthly roll (the projection's own charges and
// credits, projection.ShadowGuaranteeReserveRoll), or a premium-based
// test's excess of the premiums paid over the requirements, accumulated
// at the guarantee's interest. AG 38 (us_stat_ag38.go) and the VM-20 NPR's
// funding measures (3.B.1, us_stat_vm20_ulsg.go) read it.
type sgFunding struct {
	shadow bool
	// shadowRoll is a shadow account's roll (nil otherwise); rate a
	// cumulative premium test's interest (0 otherwise), annual whether it
	// accrues its requirement at each anniversary, and requirements the
	// premium-based test's requirement by policy year (index 1..n).
	shadowRoll   func(float64, float64, int) (float64, error)
	rate         float64
	annual       bool
	requirements []float64
	face         float64
}

// newSGFunding sets up guarantee g's funding over the policy years of
// gross (index 1..n; a specified premium test's requirement).
func newSGFunding(g assumptions.PolicySecondaryGuarantee, ul *assumptions.PolicyUniversalLife, mp *projection.ModelPoint, gross []float64) (*sgFunding, error) {
	n := len(gross) - 1
	f := &sgFunding{shadow: g.Kind == assumptions.SGShadowAccount, face: mp.Face}
	var err error
	if f.shadow {
		if err := ag38CheckShadow(g); err != nil {
			return nil, err
		}
		f.shadowRoll, err = projection.ShadowGuaranteeReserveRoll(g, ul, mp)
		if err != nil {
			return nil, err
		}
	}
	if g.Kind == assumptions.SGCumulativePremium {
		f.rate = g.InterestRate
	}
	f.annual = g.Kind == assumptions.SGCumulativePremium && g.Accrual == assumptions.SGAccrueAnnual
	f.requirements = append([]float64(nil), gross...)
	if g.Kind == assumptions.SGCumulativePremium {
		for y := 1; y <= n; y++ {
			f.requirements[y], err = g.MinimumPremium.For(mp.IssueAge, y, mp.Face)
			if err != nil {
				return nil, err
			}
		}
	}
	return f, nil
}

// required is a premium-based test's requirement in policy month m.
func (f *sgFunding) required(m int) float64 {
	required := f.requirements[m/12+1] / 12
	if f.annual {
		required = 0
		if m%12 == 0 {
			required = f.requirements[m/12+1]
		}
	}
	return required
}

// roll is the funding at the end of policy month m from balance at its
// start, with premium paid in it.
func (f *sgFunding) roll(balance, premium float64, m int) (float64, error) {
	if f.shadow {
		return f.shadowRoll(balance, premium, m)
	}
	return (balance + premium - f.required(m)) * math.Pow(1+f.rate, 1.0/12), nil
}

// full is the funding that fully funds the guarantee to the end of policy
// year end with no further premium, at the start of each policy month
// 0..12 end: a shadow account's least balance that stays at or above 0 to
// the end, a premium-based test's present value of its requirements left.
func (f *sgFunding) full(end int) ([]float64, error) {
	full := make([]float64, 12*end+1)
	var err error
	for m := 12*end - 1; m >= 0; m-- {
		if f.shadow {
			full[m], err = ag38Solve(func(av float64) (float64, error) { return f.shadowRoll(av, 0, m) }, full[m+1], f.face)
			if err != nil {
				return nil, err
			}
		} else {
			full[m] = f.required(m) + full[m+1]/math.Pow(1+f.rate, 1.0/12)
		}
	}
	return full, nil
}

// bindFunding stores actual anniversary observations where the projection
// supplies them. The opening balance anchors reconstruction of the preceding
// anniversary and projection beyond the visible horizon. Outside observed
// months, planned premiums and no withdrawals are assumed, as in the engine's
// opening rebuild. This assumption cannot recover an unknown payment history.
func (a *ag38Valuation) bindFunding(s *projection.Summary, cf *projection.CashFlows) error {
	if a.section == ag38Legacy || a.section == ag38Step2 {
		return nil
	}
	opening, ok := openingSGFunding(s, a.guarantee)
	if !ok {
		return fmt.Errorf("AG 38: missing opening funding for anniversary projection")
	}
	start := a.mp.DurationMonths
	if start < 0 || start >= a.months {
		return nil
	}
	annual := a.funding
	if cap(annual) < a.months/12+1 {
		annual = make([]float64, a.months/12+1)
	} else {
		annual = annual[:a.months/12+1]
	}
	for i := range annual {
		annual[i] = math.NaN()
	}
	charges := a.observedSurrender
	if cap(charges) < a.months/12+1 {
		charges = make([]float64, a.months/12+1)
	} else {
		charges = charges[:a.months/12+1]
	}
	for i := range charges {
		charges[i] = math.NaN()
	}
	if start%12 == 0 && cf != nil && len(cf.InForce) > 0 && cf.InForce[0] > 0 && len(cf.AccountValueBOM) > 0 && a.mp.PolicyCount > 0 {
		charges[start/12] = math.Max(0, cf.AccountValueBOM[0]/cf.InForce[0]-s.OpeningCashValue/a.mp.PolicyCount)
	}

	lower := start / 12 * 12
	before := opening
	// An in-progress month's prepaid premium is in the opening state, but
	// was paid after the preceding anniversary. Remove it when rebuilding
	// that earlier date; do not credit it again during the forward roll.
	if start != lower {
		for m := start; m < a.mp.PaidMonths && m < a.months; m++ {
			premium := a.mp.PremiumAt(m, 0)
			if a.shadow {
				premium *= 1 - a.load.At(m/12+1)
			}
			before -= premium
		}
	}
	for m := start - 1; m >= lower; m-- {
		premium := a.mp.PremiumAt(m, 0)
		var err error
		before, err = ag38InvertFunding(func(balance float64) (float64, error) { return a.roll(balance, premium, m) }, before, a.mp.Face)
		if err != nil {
			return err
		}
	}
	annual[lower/12] = before
	balance := opening
	if start == lower {
		annual[start/12] = opening
	}
	for m := start; m < a.months; m++ {
		t := m - start
		observed := false
		if cf != nil && t < len(cf.InForce) && t < len(cf.Reserves) {
			count := inForceAtEnd(cf, t)
			if count > 0 {
				var err error
				balance, err = ag38Funding(s, cf, a.guarantee, t, count)
				if err != nil {
					return err
				}
				if (m+1)%12 == 0 && t < len(cf.AccountValue) && t < len(cf.CashValueEOM) {
					charges[(m+1)/12] = math.Max(0, cf.AccountValue[t]/count-cf.CashValueEOM[t])
				}
				observed = true
			}
		}
		if !observed {
			premium := 0.0
			if m >= a.mp.PaidMonths {
				premium = a.mp.PremiumAt(m, 0)
			}
			var err error
			balance, err = a.roll(balance, premium, m)
			if err != nil {
				return err
			}
		}
		if (m+1)%12 == 0 {
			annual[(m+1)/12] = balance
		}
	}
	a.funding = annual
	a.observedSurrender = charges
	return nil
}

// ag38InvertFunding reverses a monthly roll without flooring negative
// balances. Catch-up histories can be below zero on either side.
func ag38InvertFunding(f func(float64) (float64, error), target, face float64) (float64, error) {
	lo, hi := -math.Max(face, 1), math.Max(face, 1)
	for i := 0; i < 60; i++ {
		l, err := f(lo)
		if err != nil {
			return 0, err
		}
		h, err := f(hi)
		if err != nil {
			return 0, err
		}
		if l <= target && h >= target {
			break
		}
		if l > target {
			lo *= 2
		}
		if h < target {
			hi *= 2
		}
		if i == 59 {
			return 0, fmt.Errorf("AG 38: cannot reconstruct preceding anniversary funding")
		}
	}
	for range 70 {
		mid := (lo + hi) / 2
		v, err := f(mid)
		if err != nil {
			return 0, err
		}
		if v < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, nil
}

// ag38Solve inverts a monotone monthly contract roll or annual premium
// roll. Nonnegative balances maintain the guarantee at every month-end.
func ag38Solve(f func(float64) (float64, error), target, face float64) (float64, error) {
	at, err := f(0)
	if err != nil {
		return 0, err
	}
	if at >= target {
		return 0, nil
	}
	lo, hi := 0.0, math.Max(face, 1)
	for i := 0; i < 60; i++ {
		v, err := f(hi)
		if err != nil {
			return 0, err
		}
		if v >= target {
			break
		}
		hi *= 2
		if i == 59 {
			return 0, fmt.Errorf("AG 38: unable to fund guarantee")
		}
	}
	for range 70 {
		mid := (lo + hi) / 2
		v, err := f(mid)
		if err != nil {
			return 0, err
		}
		if v < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi, nil
}

// ag38CheckLoans refuses a guarantee test that treats policy loans.
func ag38CheckLoans(g assumptions.PolicySecondaryGuarantee) error {
	if g.Loans != "" && g.Loans != assumptions.SGLoansIgnore {
		return &Refusal{Method: "AG 38", Feature: "a secondary guarantee test that includes policy loans",
			Reason: "Actuarigo does not value secondary guarantee tests that include policy loans",
			err:    fmt.Errorf("AG 38: guarantee tests with loans %s are not implemented", g.Loans)}
	}
	return nil
}

func ag38CheckShadow(g assumptions.PolicySecondaryGuarantee) error {
	if g.HasLoadSplit || g.CreditedRate.Source != nil || g.HasNegativeBalanceRate || g.COIOn == assumptions.SGCOIOnShadowFloored {
		return &Refusal{Method: "AG 38", Feature: "a shadow account with an unsupported charge or credit design",
			Reason: "Actuarigo does not value this shadow account charge or credit design",
			err:    fmt.Errorf("AG 38: shadow %s has an unsupported charge or credit design", g.Name)}
	}
	return nil
}

// surrenderAt uses the actual anniversary AV minus CSV where observed.
// Outside the visible projection, the dated contractual rate is capped by
// the current policy value under the existing UL value-proxy convention.
// The charge's policy-year lookup is never a current-month proxy.
func (a *ag38Valuation) surrenderAt(y int, policyValue float64) float64 {
	if y >= 0 && y < len(a.observedSurrender) && !math.IsNaN(a.observedSurrender[y]) {
		return a.observedSurrender[y]
	}
	if y < 0 || y >= len(a.surrender) {
		return 0
	}
	return math.Min(math.Max(0, policyValue), a.surrender[y])
}

func (a *ag38Valuation) at(k int, rawFunding, policyValue float64) (float64, float64) {
	bestB, bestD, total := 0.0, 0.0, -1.0
	for _, c := range a.candidates {
		if k >= 12*c.end {
			continue
		}
		d2 := 0.0
		if c.step2.deficiency != nil {
			d2 = c.step2.deficiency[k]
		}
		b2 := c.step2.reserve[k] - d2
		shortfall := math.Max(0, -rawFunding)
		if a.shadow && shortfall > 0 {
			shortfall /= 1 - a.load.At(k/12+1)
		}
		if a.catchUp && shortfall > 0 {
			// Section 7 allocates the gross catch-up premium at this valuation
			// date, after the Step 2 timing convention. Method I funding is zero
			// here, so the adjusted pair is also the Step 8(c) floor (INT 33).
			b2, d2 = ag38CatchUp(b2, d2, shortfall)
		} else if a.section == ag38Legacy || a.section == ag38Step2 {
			// These routes do not apply Steps 3–9.
		} else {
			correction := func(y int) (float64, float64) {
				idx := 12 * y
				d := 0.0
				if c.terminal.deficiency != nil {
					d = c.terminal.deficiency[idx]
				}
				b := c.terminal.reserve[idx] - d
				origB, origD := b, d
				// All of Steps 3–9 use the funding and denominator at THIS
				// anniversary. A month-end balance is never reused at both ends.
				funding := rawFunding
				if y < len(a.funding) && !math.IsNaN(a.funding[y]) {
					funding = a.funding[y]
				}
				full := c.full[idx]
				if a.section == ag38A && a.shadow {
					full /= 1 - a.load.At(y+1)
				}
				b, d = ag38Steps(a.section, b, d, c.nsp[y], math.Max(0, funding), full, a.surrenderAt(y, policyValue), c.nlpRatio)
				return b - origB, d - origD
			}
			y := k / 12
			fraction := float64(k%12) / 12
			if a.timing == timingMean || a.timing == timingMidTerminal {
				y = max(0, (k+11)/12-1)
				fraction = .5
			}
			db, dd := correction(y)
			if fraction > 0 {
				b, d := correction(y + 1)
				db = (1-fraction)*db + fraction*b
				dd = (1-fraction)*dd + fraction*d
			}
			b2, d2 = math.Max(0, b2+db), math.Max(0, d2+dd)
		}
		if b2+d2 > total {
			bestB, bestD, total = b2, d2, b2+d2
		}
	}
	return bestB, bestD
}

func ag38Premiums(g assumptions.PolicySecondaryGuarantee, ul *assumptions.PolicyUniversalLife, mp *projection.ModelPoint, years int) ([]float64, error) {
	if g.Kind == assumptions.SGSpecifiedPremium {
		p := g.SpecifiedPremium
		if mp.UniversalLife.SGSpecifiedPremium != nil {
			p = *mp.UniversalLife.SGSpecifiedPremium
		} else if !g.HasSpecifiedPremium {
			return nil, fmt.Errorf("AG 38: secondary guarantee %s needs sg_specified_premium", g.Name)
		}
		gross := make([]float64, years+1)
		for y := 1; y <= years; y++ {
			gross[y] = p
		}
		return gross, nil
	}
	gross := make([]float64, years+1)
	if g.Kind == assumptions.SGCumulativePremium {
		for y := 1; y <= years; y++ {
			p, err := g.MinimumPremium.For(mp.IssueAge, y, mp.Face)
			if err != nil {
				return nil, err
			}
			gross[y] = p
			if g.Accrual != assumptions.SGAccrueAnnual {
				gross[y] = 0
				for m := range 12 {
					gross[y] += p / 12 * math.Pow(1+g.InterestRate, -float64(m)/12)
				}
			}
		}
		return gross, nil
	}
	if err := ag38CheckShadow(g); err != nil {
		return nil, err
	}
	roll, err := projection.ShadowGuaranteeReserveRoll(g, ul, mp)
	if err != nil {
		return nil, err
	}
	for y := range years {
		gross[y+1], err = ag38Solve(func(p float64) (float64, error) {
			balance := 0.0
			for m := 0; m < 12; m++ {
				premium := 0.0
				if m == 0 {
					premium = p
				}
				var err error
				balance, err = roll(balance, premium, 12*y+m)
				if err != nil {
					return 0, err
				}
			}
			return balance, nil
		}, 0, mp.Face)
		if err != nil {
			return nil, err
		}
	}
	return gross, nil
}

// Slice access is checked at the boundary because missing projection state
// must be an error, never implicit zero prefunding.
func ag38Funding(s *projection.Summary, cf *projection.CashFlows, index, t int, staying float64) (float64, error) {
	if t < 0 {
		funding, ok := openingSGFunding(s, index)
		if !ok {
			return 0, fmt.Errorf("AG 38: missing opening secondary guarantee funding")
		}
		return funding, nil
	}
	if cf.SG == nil || index >= len(cf.SG.Guarantees) {
		return 0, fmt.Errorf("AG 38: missing secondary guarantee projection state")
	}
	g := &cf.SG.Guarantees[index]
	if g.Kind == assumptions.SGShadowAccount {
		if t >= len(g.Shadow) {
			return 0, fmt.Errorf("AG 38: missing month-end shadow balance")
		}
		return g.Shadow[t] / staying, nil
	}
	if t >= len(g.PremiumsPaid) || t >= len(g.MinimumDue) {
		return 0, fmt.Errorf("AG 38: missing cumulative premium balances")
	}
	excess := g.PremiumsPaid[t] - g.MinimumDue[t]
	if g.Kind == assumptions.SGCumulativePremium {
		// The projection tests at the monthiversary; grow its state through
		// the month so numerator and denominator are both at month-end.
		excess *= math.Pow(1+s.UniversalLife.SecondaryGuarantees[index].InterestRate, 1.0/12)
	}
	return excess, nil
}
