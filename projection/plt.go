package projection

import (
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Post-level term: setup and validation. A policy with plt_to_age renews
// at the end of its level term and runs to the anniversary at plt_to_age.
// The pieces live in their modules: ART premiums and the premium jump ratio
// in the premium module (premium.go), the shock lapse in the lapse module
// (assumptions.ShockLapse), and mortality deterioration here (deteriorate).

// HasPLT reports whether the policy renews past its level term on ART premiums.
func (mp *ModelPoint) HasPLT() bool { return mp.Traditional.PLTToAge > 0 }

// EndMonths is the number of months from issue to the end of all cover,
// including any post-level-term period, or -1 for whole life.
func (mp *ModelPoint) EndMonths() int {
	if mp.HasPLT() {
		return (mp.Traditional.PLTToAge - mp.IssueAge) * 12
	}
	return mp.CoverageMonths()
}

// validatePLT checks the post-level-term inputs.
func (mp *ModelPoint) validatePLT() error {
	level := mp.CoverageMonths()
	switch {
	case mp.Traditional.PLTToAge < 0:
		return fieldErr(yamlx.NonNegativeInt(mp.ID+": plt_to_age", mp.Traditional.PLTToAge), "plt_to_age")
	case mp.Traditional.PLTToAge == 0:
		return nil
	case level < 0:
		return fieldErr(fmt.Errorf("%s: plt_to_age needs a level term (coverage_years or coverage_to_age)", mp.ID), "plt_to_age", "coverage_years", "coverage_to_age")
	case mp.EndMonths() <= level:
		return fieldErr(fmt.Errorf("%s: plt_to_age %d must be after the level term ends at age %d", mp.ID, mp.Traditional.PLTToAge, mp.IssueAge+level/12), append([]string{"plt_to_age"}, mp.coverageFields()...)...)
	case mp.PremiumMode == Single || mp.PremiumMode == "":
		return fieldErr(fmt.Errorf("%s: post-level term needs a periodic premium mode, not single pay", mp.ID), "plt_to_age", "premium_mode")
	case mp.PayYears*12 != level:
		return fieldErr(fmt.Errorf("%s: post-level term needs level premiums for the whole level term (pay_years %d, level term %d years)",
			mp.ID, mp.PayYears, level/12), append([]string{"plt_to_age", "pay_years"}, mp.coverageFields()...)...)
	case mp.levelAnnualPremium() <= 0:
		return fieldErr(fmt.Errorf("%s: post-level term needs a positive level modal_premium to set the jump ratio", mp.ID), "plt_to_age", "modal_premium")
	case !mp.FaceLevel() || mp.Traditional.ROP || mp.Traditional.Graded:
		fields := []string{"plt_to_age"}
		for _, f := range []struct {
			name string
			set  bool
		}{{"face_growth", mp.FaceGrowth != 0}, {"rop", mp.Traditional.ROP}, {"graded", mp.Traditional.Graded}} {
			if f.set {
				fields = append(fields, f.name)
			}
		}
		return fieldErr(fmt.Errorf("%s: post-level term supports a level face only, with no face growth, ROP or grading", mp.ID), fields...)
	}
	return nil
}

// pltPolicy is one policy's post-level-term setup. The ART premiums and
// the jump ratio are the premium module's (premium.go), and the shock lapse
// the lapse module's (assumptions.LapseSchedule.Shock); this keeps what
// mortality deterioration needs.
type pltPolicy struct {
	levelMonths   int     // policy month the ART premiums start (end of the level term)
	ageAtJump     int     // attained age at the premium jump
	jumpRatio     float64 // first ART annual premium ÷ level annual premium
	shock         float64 // share lapsing at the first jump (drives deterioration)
	effectiveness float64
	method        assumptions.DeteriorationMethod
	multiples     []float64 // flat_multiple, by post-level year
	// selectSched is the mortality module's schedule for lives newly select
	// at the age at the jump (the basis resolved as if issued then), the
	// rate deterioration compares against; nil when none is read
	// (readsSelect).
	selectSched *assumptions.MortalitySchedule
	// cohort holds, for the cohort method, the reverter groups at the start
	// of each post-level year (index 0 is the first), built from the jump.
	cohort [][]reverters
}

// reverters is one group of select lapsers in the cohort method: its size
// relative to the persisters at the start of a post-level year, and the
// mortality schedule of lives newly select when it lapsed (at policy month
// from).
type reverters struct {
	ratio float64
	from  int
	sched *assumptions.MortalitySchedule
}

// newPLTPolicy sets up the post-level term: it checks the ART scale covers
// the post-level-term ages and starts the premium module's ART phase on mp,
// then takes the first jump's ratio from the premium module and its shock
// lapse from the lapse module. calYear gives the calendar year of a policy
// month, for the cohort method's rates before the projection start, and
// selectAt the mortality of lives newly select at an issue age (newlySelect),
// the comparator at the jump and at each cohort group's lapse.
func newPLTPolicy(mp *ModelPoint, pb *assumptions.PolicyBasis, valYear int, calYear func(policyMonth int) int,
	selectAt func(issueAge int) (*assumptions.MortalitySchedule, error)) (*pltPolicy, error) {
	if pb.PLT == nil {
		return nil, fmt.Errorf("%s: plt_to_age is set but the basis has no post_level_term assumptions", mp.ID)
	}
	art := pb.PLT.ART
	p := &pltPolicy{levelMonths: mp.CoverageMonths(), effectiveness: pb.PLT.DeteriorationEffectiveness,
		method: pb.PLT.Method, multiples: pb.PLT.FlatMultiple}
	p.ageAtJump = mp.IssueAge + p.levelMonths/12
	if last := mp.Traditional.PLTToAge - 1; p.ageAtJump < art.StartAge || last > art.EndAge() {
		return nil, fmt.Errorf("%s: ART rates cover ages %d-%d, but post-level term runs from age %d to %d",
			mp.ID, art.StartAge, art.EndAge(), p.ageAtJump, last)
	}
	if p.readsSelect() {
		if t := pb.Mortality.Table; t != nil && t.SelectPeriod == 0 {
			return nil, fmt.Errorf("%s: %w", mp.ID, assumptions.ErrDeteriorationNeedsSelect)
		}
		var err error
		if p.selectSched, err = selectAt(p.ageAtJump); err != nil {
			return nil, err
		}
	}
	mp.setARTPremiums(*pb.PLT)
	if pb.PLT.JumpBasis == assumptions.PerThousandExFee {
		if level := mp.levelAnnualOnAnnualMode(); pb.PLT.LevelFee >= level {
			return nil, fmt.Errorf("%s: the level policy fee %v must be below the level annual premium %v for jump_ratio_basis per_1000_excluding_fee",
				mp.ID, pb.PLT.LevelFee, level)
		}
	}
	p.jumpRatio, _ = mp.premiumJump(p.levelMonths)
	// The shock goes on top of the base lapse of the year ending at the jump.
	p.shock = pb.Lapse.Shock.At(p.jumpRatio, true, pb.Lapse.Wx(p.levelMonths/12).W)
	if p.method == assumptions.CohortDeterioration {
		if err := p.buildCohort(mp, pb, valYear, calYear, selectAt); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// readsSelect reports whether deterioration reads the rates of lives newly
// select (static and cohort with an effectiveness above 0): only then must
// the mortality table cover the ages they are select from.
func (p *pltPolicy) readsSelect() bool {
	return p.method != assumptions.FlatMultipleDeterioration && p.effectiveness > 0
}

// newlySelect is the mortality of a life newly select at issueAge with the
// record's other attributes: the basis resolved as if issued then. The
// table must have issueAge among its issue ages (newlySelectTable), not
// read its nearest row.
func (e *Engine) newlySelect(mp *ModelPoint) func(int) (*assumptions.MortalitySchedule, error) {
	return func(issueAge int) (*assumptions.MortalitySchedule, error) {
		p := mp.Policy()
		p.IssueAge = issueAge
		m, err := e.basis.MortalityFor(p)
		if err == nil {
			err = newlySelectTable(m.Table, issueAge)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: mortality of lives newly select at age %d: %w", mp.ID, issueAge, err)
		}
		s := m.Schedule(issueAge, e.valYear)
		return &s, nil
	}
}

// newlySelectTable checks that a mortality table can give the rates of
// lives newly select at age: age is among its issue ages (QxStrict). A nil
// table (no mortality) passes.
func newlySelectTable(t *assumptions.SelectUltimateTable, age int) error {
	if t == nil {
		return nil
	}
	if _, err := t.QxStrict(age, 1); err != nil {
		return fmt.Errorf("%s: %w", t.Name, err)
	}
	return nil
}

// checkJumpAge is the in-force reader's check of a post-level term record
// against the line's basis b: when deterioration reads newly select rates
// (pltPolicy.readsSelect), the age at the premium jump must be among the
// mortality table's issue ages. A basis piece that does not resolve is left
// to the projection, which reports it; the cohort method's later groups
// are checked there (newlySelect), as only the projection knows which
// years add one.
func (mp *ModelPoint) checkJumpAge(b *assumptions.Basis) error {
	if !mp.HasPLT() || b.PostLevelTerm == nil {
		return nil
	}
	p := mp.Policy()
	plt, _, err := b.PostLevelTerm.For(p)
	if err != nil {
		return nil
	}
	if (&pltPolicy{method: plt.Method, effectiveness: plt.DeteriorationEffectiveness}).readsSelect() {
		p.IssueAge = mp.IssueAge + mp.CoverageMonths()/12
		m, err := b.MortalityFor(p)
		if err != nil {
			return nil
		}
		if err := newlySelectTable(m.Table, p.IssueAge); err != nil {
			return fieldErr(fmt.Errorf("%s: the age at the premium jump, %d, must be an issue age of the mortality table, whose newly select rates mortality deterioration reads: %w",
				mp.ID, p.IssueAge, err), append([]string{"plt_to_age", "issue_age"}, mp.coverageFields()...)...)
		}
	}
	return nil
}

// deteriorate applies mortality deterioration to the persisters' base rate
// in policy month dur (on or after the jump), by the basis' method, and
// returns the deteriorated rate and its ratio to the base rate:
//
//	static         q + s·e·(q − q_sel)/(1 − s)   (assumptions.DeterioratedQ)
//	cohort         q + Σ r_j·max(0, q − q_sel,j)  (buildCohort)
//	flat_multiple  q × multiple(post-level year)
//
// all capped at 1, with q_sel the mortality module's rates for lives newly
// select at the jump (cohort: at each group's lapse). A base rate of 1 (the
// end of the table) stays 1.
func (p *pltPolicy) deteriorate(base assumptions.MortalityRate, dur, calYear int) (assumptions.MortalityRate, float64) {
	if base.Q >= 1 {
		return base, 1
	}
	var q float64
	switch p.method {
	case assumptions.FlatMultipleDeterioration:
		q = math.Min(1, base.Q*p.multiple((dur-p.levelMonths)/12+1))
	case assumptions.CohortDeterioration:
		q = base.Q
		y := (dur - p.levelMonths) / 12
		if y < len(p.cohort) {
			for _, g := range p.cohort[y] {
				sel, _ := g.sched.Month(dur-g.from, calYear)
				q += g.ratio * math.Max(0, base.Q-sel.Q)
			}
		}
		q = math.Min(1, q)
	default:
		q = base.Q // no effectiveness: no select rates read (readsSelect)
		if p.selectSched != nil {
			sel, _ := p.selectSched.Month(dur-p.levelMonths, calYear)
			q = assumptions.DeterioratedQ(base.Q, sel.Q, p.shock, p.effectiveness)
		}
	}
	factor := 1.0
	if base.Q > 0 {
		factor = q / base.Q
	}
	base.Q = q
	return base, factor
}

// multiple is flat_multiple's multiple in a 1-based post-level year: the
// vector's (the last repeats), and 1 from the first 1 on.
func (p *pltPolicy) multiple(y int) float64 {
	for i, m := range p.multiples {
		if m == 1 || i == y-1 {
			return m
		}
	}
	return p.multiples[len(p.multiples)-1]
}

// buildCohort follows the cohort method's groups from the jump, a
// post-level year at a time, by conservation of deaths (Dukes-MacDonald).
// Relative to the persisters P at the jump, s·e reverters lapsed healthy
// and die at newly select rates q_sel by select duration from the jump,
// s·(1 − e) other lapsers die at the base rate q, and the persisters at q_p.
// Had nobody lapsed, the whole group would die at q, so each year
//
//	q_p = q + Σ_j (R_j / P) · max(0, q − q_sel,j)
//
// and over the year each group survives at its own rate:
// R_j ← R_j·(1 − q_sel,j), P ← P·(1 − q_p) (the other lapsers drop out of
// the sum). Base lapses that hit every group alike leave the ratios alone.
// With excess_lapse_reference, each post-level year's base lapse w above
// the reference w_ref is selective: a share x = 1 − (1 − w)/(1 − w_ref) of
// the persisters lapses at the year-end, e of them new reverters, newly
// select then; a shock lapse at a later jump (jump_ratio_lapse: every_jump)
// is selective the same way. Survival follows the projection's monthly
// mortality, including calendar-year improvement within a policy year.
func (p *pltPolicy) buildCohort(mp *ModelPoint, pb *assumptions.PolicyBasis, valYear int, calYear func(int) int,
	selectAt func(int) (*assumptions.MortalitySchedule, error)) error {
	years := (mp.EndMonths() - p.levelMonths) / 12
	p.cohort = make([][]reverters, years)
	groups := []reverters{}
	if p.shock > 0 && p.shock < 1 && p.effectiveness > 0 {
		groups = append(groups, reverters{ratio: p.shock * p.effectiveness / (1 - p.shock), from: p.levelMonths, sched: p.selectSched})
	}
	base := pb.Mortality.Schedule(mp.IssueAge, valYear)
	ref := pb.PLT.ExcessLapseReference
	for y := range years {
		p.cohort[y] = slices.Clone(groups)
		m := p.levelMonths + 12*y // the year's first policy month
		persisterSurvival := 1.0
		selectedSurvival := make([]float64, len(groups))
		for j := range selectedSurvival {
			selectedSurvival[j] = 1
		}
		for month := m; month < m+12; month++ {
			cy := calYear(month)
			rate, qm := base.Month(month, cy)
			// Use the same deterioration and monthly conversion as the
			// traditional projection, with this year's opening cohort ratios.
			_, qm, _ = p.rates(rate, qm, month, cy, p.levelMonths, &pb.Mortality)
			persisterSurvival *= 1 - qm
			for j, g := range groups {
				_, selectedQ := g.sched.Month(month-g.from, cy)
				selectedSurvival[j] *= 1 - selectedQ
			}
		}
		if persisterSurvival <= 0 { // no persisters left: retain finite ratios
			for k := y + 1; k < years; k++ {
				p.cohort[k] = p.cohort[y]
			}
			break
		}
		for j := range groups {
			groups[j].ratio *= selectedSurvival[j] / persisterSurvival
		}
		// Selective lapses at the year-end: the base lapse above the
		// reference, and a later jump's shock.
		next := m + 12
		if next >= mp.EndMonths() {
			continue
		}
		w := pb.Lapse.Wx(m/12 + 1).W
		keep := 1.0
		if len(ref) > 0 {
			if wr := ref.At(y + 1); w > wr {
				keep = (1 - w) / (1 - wr)
			}
		}
		if jump, first := mp.premiumJump(next); jump > 0 && !first {
			keep *= 1 - pb.Lapse.Shock.At(jump, false, w)
		}
		if x := 1 - keep; x > 0 && keep > 0 {
			for j := range groups {
				groups[j].ratio /= keep
			}
			if p.effectiveness > 0 {
				sched, err := selectAt(mp.IssueAge + next/12)
				if err != nil {
					return err
				}
				groups = append(groups, reverters{ratio: p.effectiveness * x / keep, from: next, sched: sched})
			}
		}
	}
	return nil
}

// The post-level term step of the traditional month loop (traditional.go,
// tradSteps.plt): a nil policy (no post-level term) changes nothing.

// rates are the month's mortality rate, monthly rate and deterioration
// after the level term (levelMonths): the persisters' deteriorated rate
// (deteriorate), made monthly as the mortality module does (m). Before it,
// and without post-level term, the rates as they are and no deterioration.
func (p *pltPolicy) rates(rate assumptions.MortalityRate, qm float64, dur, calYear, levelMonths int, m *assumptions.ExperienceMortality) (assumptions.MortalityRate, float64, float64) {
	if p == nil || dur < levelMonths {
		return rate, qm, 1
	}
	rate, deterioration := p.deteriorate(rate, dur, calYear)
	return rate, m.MonthlyQ(rate.Q, dur%12), deterioration
}

// shockLapse is the shock lapse ahead of an ART premium jump at the next
// anniversary, among the policies left after the month's deaths, claims
// and lapses: the jump ratio from the premium module, the rate from the
// lapse module. It takes no cash value: there is none after the level term.
func (p *pltPolicy) shockLapse(mp *ModelPoint, ls *assumptions.LapseSchedule, dur int, left float64) (jumpRatio, shock float64) {
	if p == nil {
		return 0, 0
	}
	jumpRatio, first := mp.premiumJump(dur + 1)
	return jumpRatio, left * ls.Shock(jumpRatio, first)
}

// write writes month t's jump ratio and shock lapses.
func (p *pltPolicy) write(cf *CashFlows, t int, jumpRatio, shock float64) {
	if p == nil {
		return
	}
	cf.JumpRatio[t] = jumpRatio
	cf.ShockLapses[t] = shock
}
