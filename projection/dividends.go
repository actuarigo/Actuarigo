package projection

// Participating whole life, preneed and endowments: dividends, dividend
// options and paid-up additions. A whole_life, preneed or endowment line
// whose liability basis has a dividends block (assumptions.Dividends) is
// participating; without one, CashFlows.Par is nil and nothing here runs.
//
// The dividend is the company's declared scale, an input: Actuarigo applies
// it, it does not calculate it. Each switch in the dividends block defaults
// to the behavior before it existed. For month t in policy year y, with τ
// the cash flow timing:
//
//   - Dividend. At the end of each policy year y ≥ first_dividend_year (in the
//     anniversary month, after that month's deaths and lapses, at τ), every
//     surviving original policy (premium-paying, or paid up by its terms)
//     gets
//       D = max(0, scale(issue age, y) × face / 1,000 × scalar)
//         + max(0, pua_scale × PUA face / 1,000 × scalar)
//     (DividendMethod; scalar = dividend_scale_scalar). pua_scale is keyed on
//     the base policy's issue age and policy year y (pua_scale_by
//     issue_age_duration, the default), or on the attained age in year y
//     (attained_age).
//     With anniversary_exits_get_dividend, the policies that lapse in the
//     anniversary month get D too, in cash (with their surrender, in
//     DividendsCash).
//   - Options (the record's dividend_option; pua when blank):
//       cash               D is paid in cash (DividendsCash).
//       pua                D buys D / purchase_rate(x) of paid-up additions
//                          face: x = issue age + y, the attained age in the
//                          policy year starting (pua_purchase_age next, the
//                          default), or issue age + y − 1 (last).
//       premium_reduction  D is held as a credit, released against each
//                          premium due in policy year y + 1 (PremiumReductions);
//                          what is left at the next anniversary is paid in
//                          cash then. Premiums are net of the reductions;
//                          commissions and premium-related expenses stay on
//                          the gross premium. For a policy with no premium
//                          above 0 due in year y + 1 (paid up by its terms,
//                          single premium, or a year its premium scale
//                          sets to 0), premium_reduction_without_premiums
//                          decides: hold (the credit as above, so paid in
//                          cash a year later without interest; the default),
//                          cash (paid at the anniversary) or pua (buys PUAs
//                          as the pua option does).
//       accumulate         D is credited to the dividend accumulation balance.
//   - Post-mortem dividend (post_mortem_dividend): none (the default), full
//     (D for the policy year of death, on the face and PUA face held then)
//     or pro_rata (× (policy month in the year + τ) / 12), paid on death in
//     policy years from first_dividend_year, with the death benefit
//     (DeathBenefits, PostMortemDividends).
//   - Paid-up additions (PUAs) are paid-up whole life: they die at the base
//     policy's rates and pay their face on death (in DeathBenefits); their
//     cash value is PUA face × the PUA cash value rate (pua_cash_value_rate,
//     the purchase rate table when none is given): within policy year k, m
//     months in, (12 − m)/12 × rate(x) + m/12 × rate(x + 1), x the attained
//     age at the start of the year (parPolicy.cvAt; rate(x) at the
//     anniversary), as the base cash value is interpolated. It is paid with
//     the base cash value when a policy lapses (in Surrenders), at τ: linear
//     between the value at the start and at the end of the month on the PUA
//     face held in the month.
//   - Accumulations earn accumulation_rate (annual effective, or a tenor of
//     the interest rate scenario, never below its floor when it has one:
//     max(floor, rate) each month), monthly: to τ, then from τ to the
//     month-end. At τ they are paid out on death (DeathBenefits) and lapse
//     (Surrenders), and a share accumulation_withdrawal(y) / 12 of the
//     balance is withdrawn (Surrenders and PartialWithdrawals).
//   - Terminal dividend: terminal_dividend_per_1,000(y) × face / 1,000 ×
//     terminal_dividend_scalar (dividend_scale_scalar when not given) on
//     death (DeathBenefits) or surrender (Surrenders) from policy year
//     terminal_dividend_from_year, and when cover ends only with
//     terminal_dividend_on_maturity (the default is none at maturity).
//   - A premium credit left to a policy that dies or lapses goes
//     by premium_credit_on_exit, the same way for each: refund (paid in cash
//     then, the default), next_anniversary (held without interest and paid
//     in cash at the next anniversary of the policy date: the end of the
//     month for an exit in the anniversary month before it) or forfeit.
//   - At an exit of the whole cover (an expiry, a maturity, the lapse at the
//     horizon) the dividend declared that month is paid in cash whatever
//     the option (a reversionary bonus stays attached), and every premium
//     credit, held ones included, is paid in cash, premium_credit_on_exit
//     notwithstanding (parPolicy.exitSettle). At an expiry or a maturity it
//     buys no PUAs first, so no purchase rate is read for it. Once nothing
//     is in force (after cover ends) the module's months are 0.
//   - When cover ends (coverage_years or coverage_to_age), the PUA cash value
//     and the accumulations of the policies whose cover ends are paid with
//     the expiry (Surrenders).
//   - At maturity (maturity_age, or an endowment's term end), every policy
//     in force is paid with the face its PUA face, its
//     accumulations (at τ) and, with terminal_dividend_on_maturity, its
//     terminal dividend; the dividend declared then and every credit are
//     paid in cash, and every dividend value of the policy is then 0
//     (parPolicy.mature, endowment.go).
//   - Under lapse.on_due_date: before_premium a premium month's lapses leave
//     before its premium: the credit is released against the payers'
//     premiums only, and the lapses leave with all of theirs.
//   - Cash value: CashFlows.CashValue (per original policy) and
//     CashValueInForce include the PUA cash value at the month-end (cvAt the
//     month-end) and the accumulations, so the cash_value reserve
//     method holds them; the premium credit is not in them.
//   - Cash dividends are company outgo: CashFlows.Net and every PV of the
//     net cash flow subtract them, and PresentValues.CashDividends holds
//     their PV. Dividends used to buy PUAs or credited to accumulations are
//     not cash when declared: the PUA benefits and accumulation payouts are,
//     when paid.
//   - Statements (financials/statements.go): policyholder dividends are the
//     cash dividends, premium reductions, dividends credited to
//     accumulations, accumulation interest and post-mortem dividends; the
//     accumulations are a liability of their own (ParAggregate's
//     ReservedAccumulations are the part the reserves hold), and their
//     payouts (AccumulationPayouts, the death part in
//     AccumulationDeathPayouts) draw it down rather than being benefits.
//
// Reversionary bonuses (dividends.method reversionary_bonus, a with-profits
// line) run through the same module with bonusDividend as the method: the
// bonus declared at each anniversary (simple, compound or super_compound, on
// bonusBase, the face less survival benefits paid under reduced) attaches
// as paid-up face at a purchase rate of 1 (buy), or is paid in cash
// (cash_bonus, the cash option). Attached bonuses die and lapse as PUAs do,
// at the bonus cash value table's rate (cvRate: by years to maturity or
// attained age, the nearest rate outside the table). An interim bonus (the
// year's bonus × (policy month + τ) / 12) is paid on death, in
// PostMortemDividends and InterimBonuses; a terminal bonus, a share of SA +
// attached, on the exits terminal_bonus.on names. On a graded policy the
// attached bonus paid on death is graded as the face is (× the grading
// factor in the grading period; the bonus declared is on the ungraded face). An endowment's maturity
// (parPolicy.mature) pays every bonus attached, the one declared then
// included, and the terminal bonus. The scale's options, accumulations and
// premium credit do not apply.
//
// Not modeled (a later spec if a user needs it): the one-year-term option,
// direct recognition of policy loans, a dividend liability or reserve for
// dividends payable, closed-block mechanics, dynamic (scenario-dependent)
// scales, and a three-factor contribution dividend (DividendMethod is the
// hook; the YAML rejects method contribution).

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// DividendOption is how a participating policy takes its dividends.
type DividendOption string

const (
	DividendCash             DividendOption = "cash"
	DividendPUA              DividendOption = "pua"
	DividendPremiumReduction DividendOption = "premium_reduction"
	DividendAccumulate       DividendOption = "accumulate"
)

// dividendOptions are the dividend options, as written.
var dividendOptions = []string{string(DividendCash), string(DividendPUA), string(DividendPremiumReduction), string(DividendAccumulate)}

// ParseDividendOption reads a dividend option.
func ParseDividendOption(s string) (DividendOption, error) {
	o, err := yamlx.Choice("dividend_option", s, dividendOptions...)
	return DividendOption(o), err
}

// dividendOption is the option a policy takes its dividends by: the
// basis' (dividends.option) when it names one, else the record's
// dividend_option, as written ("" takes pua).
func dividendOption(d *assumptions.Dividends, mp *ModelPoint) DividendOption {
	if d != nil && d.Option != "" && d.Option != assumptions.DividendOptionInforce {
		return DividendOption(d.Option)
	}
	return mp.Participating.DividendOption
}

// ParTerms are a participating policy's in-force values, per policy at the
// projection start: its dividend option ("" takes pua), paid-up additions
// face, dividend accumulation balance and the premium credit left from its
// last dividend under premium_reduction. A line without a dividends block
// takes none of them.
type ParTerms struct {
	DividendOption        DividendOption
	PUAFace               float64
	DividendAccumulations float64
	PremiumCredit         float64
	// PremiumCreditHeld is the premium credit of policies gone, held to
	// the next anniversary (premium_credit_on_exit: next_anniversary), per
	// policy in force at the projection start (the rolled snapshot's).
	PremiumCreditHeld float64
}

// set reports whether a record sets any of the terms.
func (p ParTerms) set() bool {
	return p.DividendOption != "" || p.PUAFace != 0 || p.DividendAccumulations != 0 || p.PremiumCredit != 0 || p.PremiumCreditHeld != 0
}

// CheckParTerms is the check a record's participating terms pass against
// its line's dividends (d nil: the line has no dividends block), as the
// projection makes it: terms need a dividends block, and a reversionary
// bonus line takes no dividend option, accumulations or premium credit.
// The GUI's save checks a line's records with it before a sensitivity
// file is kept (internal/gui parrecords.go).
func (mp *ModelPoint) CheckParTerms(d *assumptions.Dividends) error {
	par := &mp.Participating
	switch {
	case d == nil:
		if par.set() {
			return fmt.Errorf("%s: dividend_option, pua_face, dividend_accumulations and premium_credit need a line with a dividends block", mp.ID)
		}
	case d.Bonus != nil:
		switch {
		case par.DividendOption != "":
			return fmt.Errorf("%s: dividend_option %q is for scale dividends; a reversionary bonus line attaches its bonuses (dividends.cash_bonus pays them in cash): leave it blank", mp.ID, par.DividendOption)
		case par.DividendAccumulations != 0 || par.PremiumCredit != 0 || par.PremiumCreditHeld != 0:
			return fmt.Errorf("%s: dividend_accumulations and premium_credit are for scale dividends; a reversionary bonus line holds neither", mp.ID)
		}
	}
	return nil
}

func (p ParTerms) validate(id string) error {
	if err := keyed(yamlx.NonNegative, id, "pua_face", p.PUAFace); err != nil { // each key built only for its error
		return fieldErr(err, "pua_face")
	}
	if err := keyed(yamlx.NonNegative, id, "dividend_accumulations", p.DividendAccumulations); err != nil {
		return fieldErr(err, "dividend_accumulations")
	}
	if err := keyed(yamlx.NonNegative, id, "premium_credit", p.PremiumCredit); err != nil {
		return fieldErr(err, "premium_credit")
	}
	if p.PremiumCreditHeld != 0 { // its message built only when given: no allocation per policy without
		return fieldErr(yamlx.NonNegative(id+": premium_credit_held", p.PremiumCreditHeld), "premium_credit_held")
	}
	return nil
}

// ParFlows are a participating policy's dividend columns, one value per
// projection month, all policies unless marked.
type ParFlows struct {
	Dividends               []float64 // declared at the anniversary, every option
	DividendsCash           []float64 // paid in cash: the cash option, premium credit not used, and credit refunds
	DividendsToPUA          []float64 // declared dividends that buy PUAs
	DividendsToAccumulation []float64 // declared dividends credited to accumulations
	PremiumReductions       []float64 // premium credit released against premiums due (Premiums are net of it)
	PUAPurchased            []float64 // PUA face bought
	PUAFace                 []float64 // PUA face in force at the start of the month
	PUADeathBenefits        []float64 // in DeathBenefits
	PUACashValue            []float64 // per original policy at the month-end
	// CashValueWithoutAccumulations is the base plus PUA cash value per
	// original policy, captured before deposits are added. Internal reserve
	// input; no output column. Opening is for all policies at valuation.
	CashValueWithoutAccumulations        []float64
	OpeningCashValueWithoutAccumulations float64
	// ReserveIncludesAccumulations copies the reserve method's declaration
	// for consumers of this policy's reserve (not an output column).
	ReserveIncludesAccumulations bool
	PUASurrenders                []float64 // PUA cash value paid on lapse or expiry, in Surrenders
	Accumulations                []float64 // balance at the month-end
	AccumulationInterest         []float64
	AccumulationPayouts          []float64 // paid on death, lapse, withdrawal or expiry, in DeathBenefits and Surrenders
	AccumulationDeathPayouts     []float64 // the part of AccumulationPayouts paid on death (in DeathBenefits; not an output column)
	TerminalDividends            []float64 // on death and surrender (and maturity, if set), in DeathBenefits and Surrenders
	ContingentSurrenderDividends []float64 // part of TerminalDividends paid on surrender but not at maturity
	PostMortemDividends          []float64 // paid on death (post_mortem_dividend), in DeathBenefits
	// InterimBonuses are a reversionary bonus policy's interim bonuses,
	// paid on death: in PostMortemDividends too (the column they are
	// written in) and in DeathBenefits; not an output column.
	InterimBonuses []float64
	// DeathBenefitPerPolicy is what a death of an original policy in month
	// t adds to the base's DeathBenefit on a YRT net amount at risk's
	// scope: the PUA face (the attached bonus, graded as it is paid) and
	// the interim bonus, at the start of the month; not the accumulations,
	// terminal or post-mortem dividends (riders.go and reinsurance.go read
	// the base's DeathBenefit only; an ISWL's increased sum assured is in
	// its DeathBenefit, so 0 here).
	DeathBenefitPerPolicy []float64
	// InterestAdjustment is the part of Dividends the interest adjustment
	// adds (signed: the dividends declared less the scale's), with
	// InterestAdjusted set; 0 without the block.
	InterestAdjustment []float64
	InterestAdjusted   bool
	// Bonus is set for a policy on reversionary bonuses: then Dividends are
	// the bonuses declared, PUAPurchased (= DividendsToPUA) the bonuses
	// attached, PUAFace the attached bonus, PUACashValue and PUASurrenders
	// its cash value, TerminalDividends the terminal bonuses and
	// PostMortemDividends the interim bonuses.
	Bonus bool
	// RolledCredit and RolledCreditHeld are the premium credit per
	// policy and the credit held for policies gone (in total) at the start
	// of the month a rolled snapshot asks for (Engine.ForRoll), for its
	// records (rolled.go): written only on a roll, 0 otherwise.
	RolledCredit, RolledCreditHeld float64
	RolledMonth                    int // the month they are at; 0 without a roll
}

// parFlowCols are ParFlows' monthly columns.
var parFlowCols = colSet[ParFlows]{
	{"Dividends", func(p *ParFlows) *[]float64 { return &p.Dividends }, nil},
	{"DividendsCash", func(p *ParFlows) *[]float64 { return &p.DividendsCash }, nil},
	{"DividendsToPUA", func(p *ParFlows) *[]float64 { return &p.DividendsToPUA }, nil},
	{"DividendsToAccumulation", func(p *ParFlows) *[]float64 { return &p.DividendsToAccumulation }, nil},
	{"PremiumReductions", func(p *ParFlows) *[]float64 { return &p.PremiumReductions }, nil},
	{"PUAPurchased", func(p *ParFlows) *[]float64 { return &p.PUAPurchased }, nil},
	{"PUAFace", func(p *ParFlows) *[]float64 { return &p.PUAFace }, nil},
	{"PUADeathBenefits", func(p *ParFlows) *[]float64 { return &p.PUADeathBenefits }, nil},
	{"PUACashValue", func(p *ParFlows) *[]float64 { return &p.PUACashValue }, nil},
	{"CashValueWithoutAccumulations", func(p *ParFlows) *[]float64 { return &p.CashValueWithoutAccumulations }, nil},
	{"PUASurrenders", func(p *ParFlows) *[]float64 { return &p.PUASurrenders }, nil},
	{"Accumulations", func(p *ParFlows) *[]float64 { return &p.Accumulations }, nil},
	{"AccumulationInterest", func(p *ParFlows) *[]float64 { return &p.AccumulationInterest }, nil},
	{"AccumulationPayouts", func(p *ParFlows) *[]float64 { return &p.AccumulationPayouts }, nil},
	{"AccumulationDeathPayouts", func(p *ParFlows) *[]float64 { return &p.AccumulationDeathPayouts }, nil},
	{"ContingentSurrenderDividends", func(p *ParFlows) *[]float64 { return &p.ContingentSurrenderDividends }, nil},
	{"TerminalDividends", func(p *ParFlows) *[]float64 { return &p.TerminalDividends }, nil},
	{"PostMortemDividends", func(p *ParFlows) *[]float64 { return &p.PostMortemDividends }, nil},
	{"InterimBonuses", func(p *ParFlows) *[]float64 { return &p.InterimBonuses }, nil},
	{"DeathBenefitPerPolicy", func(p *ParFlows) *[]float64 { return &p.DeathBenefitPerPolicy }, nil},
	{"InterestAdjustment", func(p *ParFlows) *[]float64 { return &p.InterestAdjustment }, nil},
}

func (p *ParFlows) clone() *ParFlows { return cloneFlows(p, parFlowCols) }

// DividendMethod is how a policy's dividend is worked out: the dividend at
// the end of a policy year for a policy (or group of policies) with face
// and PUA face, the attained age in the policy year ending. The scale method
// reads the declared scale; a contribution (three-factor) method would
// implement it from the guaranteed reserve. dividends.method selects one:
// scale (scaleDividend) or reversionary_bonus (bonusDividend); contribution
// is rejected by the loader.
type DividendMethod interface {
	Dividend(policyYear, attainedAge int, face, puaFace float64) float64
}

// scaleDividend is the declared scale per 1,000 of face and of PUA face,
// times the scale scalar, each part floored at 0. The PUA scale is by the
// base policy's issue age and policy year (puaScale), or by attained age
// (puaByAge). The table lookups are checked when the policy starts
// (newParPolicy), so an issue age, policy year or age outside a table is an
// error before the projection, not a 0.
type scaleDividend struct {
	issueAge        int
	scale, puaScale *assumptions.DividendScale
	puaByAge        *assumptions.AgeRates
	scalar          float64
}

// adjusted is the dividend with faceAdj added to the face's part and
// puaAdj to the PUA's, each before its floor at 0 (an interest adjustment).
func (s scaleDividend) adjusted(policyYear, attainedAge int, face, puaFace, faceAdj, puaAdj float64) float64 {
	b, _ := s.scale.Per1000(s.issueAge, policyYear)
	d := math.Max(0, b*face/1000*s.scalar+faceAdj)
	if puaFace != 0 {
		var p float64
		if s.puaByAge != nil {
			p, _ = s.puaByAge.Rate(attainedAge)
		} else {
			p, _ = s.puaScale.Per1000(s.issueAge, policyYear)
		}
		d += math.Max(0, p*puaFace/1000*s.scalar+puaAdj)
	}
	return d
}

func (s scaleDividend) Dividend(policyYear, attainedAge int, face, puaFace float64) float64 {
	b, _ := s.scale.Per1000(s.issueAge, policyYear)
	d := math.Max(0, b*face/1000*s.scalar)
	if puaFace != 0 {
		var p float64
		if s.puaByAge != nil {
			p, _ = s.puaByAge.Rate(attainedAge)
		} else {
			p, _ = s.puaScale.Per1000(s.issueAge, policyYear)
		}
		d += math.Max(0, p*puaFace/1000*s.scalar)
	}
	return d
}

// bonusDividend is the reversionary bonus declared at the end of a policy
// year: the rate × the sum assured (simple), × the sum assured and the
// bonuses attached (compound), or the rate × the sum assured + the rate on
// bonuses × the bonuses attached (super_compound). face is the bonus base
// (the face, reduced by survival benefits paid only under
// face_after_survival_benefit: reduced) and attached the bonus attached.
type bonusDividend struct {
	kind                string
	rate, rateOnBonuses assumptions.RepeatingVector
}

func (b bonusDividend) Dividend(policyYear, _ int, face, attached float64) float64 {
	r := b.rate.At(policyYear)
	switch b.kind {
	case "simple":
		return r * face
	case "super_compound":
		return r*face + b.rateOnBonuses.At(policyYear)*attached
	}
	return r * (face + attached)
}

// parPolicy is one participating policy's dividend state through its
// projection. Amounts are per policy (every policy has the same).
type parPolicy struct {
	pd       *assumptions.PolicyDividends
	method   DividendMethod
	option   DividendOption
	issueAge int
	tau      float64
	accRate  []float64 // annual effective, by month

	pua, acc, credit     float64 // per original policy
	creditHeld           float64 // credit of policies gone, held to the next anniversary (next_anniversary)
	rollAt               int     // the month a rolled snapshot asks the credits at the start of (Engine.ForRoll); 0 without
	toPUA, bought, toAcc float64 // the month's dividends buying PUAs (and the face bought) and credited to accumulations
	boughtOrig           float64 // the PUA face an original policy bought this month
	accD                 float64 // this month's dividend into the accumulations, per original policy
	out                  *ParFlows
	// The latest base cash value lets horizon settlement recompose the
	// deposit-free value exactly when it unwinds a PUA purchase.
	baseCashValue  float64
	cashValueMonth int
	// What an original policy leaving in the month is paid on top of the
	// base's, per policy: on death, on a cash lapse, and at the end of
	// cover (expiry or maturity). Policy loans settle against them.
	exitDeath, exitLapse, exitEnd float64

	// Reversionary bonuses (bonus set): the bonus attaches as paid-up face
	// with no purchase rate. maturityAge is the attained age at the end of
	bonusCashValues *assumptions.BonusCashValues
	// the term, the earlier of the cover's end and the maturity age (for the
	// cash value table by years to maturity; −1 without either), reducedSB the survival benefits that reduce the bonus base
	// (face_after_survival_benefit: reduced), and bonusFace the base in the
	// month being projected.
	bonus       bool
	maturityAge int
	reducedSB   []assumptions.SurvivalBenefit
	bonusFace   float64

	// ia is the interest adjustment (dividends.interest_adjustment; nil
	// for none).
	ia *interestAdjusted

	// Dates, for the changes by calendar year and the bonus declarations:
	// start is the run's projection start, off the true projection month of
	// the engine's month 0 (as Engine.monthStart counts) and dur0 the
	// policy month then.
	start time.Time
	off   int
	dur0  int
}

// holds says premium credit of policies gone is held to the next
// anniversary (paid then, with none in force). false on a nil policy.
func (p *parPolicy) holds() bool { return p != nil && p.creditHeld != 0 }

// anniversary is the date of the anniversary ending policy year y.
func (p *parPolicy) anniversary(y int) time.Time { return AddMonths(p.start, p.off+12*y-p.dur0) }

// exitDate is the date an exit in projection month t is dated at: the
// month's end (a maturity's date).
func (p *parPolicy) exitDate(t int) time.Time { return AddMonths(p.start, p.off+t+1) }

// calendarScalar is scale_scalar_by_calendar_year's multiplier on the
// dividend declared at the anniversary ending policy year y.
func (p *parPolicy) calendarScalar(y int) float64 {
	if len(p.pd.ScaleMultipliers) != 0 {
		return p.pd.ScaleMultipliers.At(y)
	}
	return p.pd.CalendarScalar(p.anniversary(y).Year())
}

// terminalCalendarScalar is its multiplier on a terminal dividend paid in
// month t: 1 when terminal_dividend_scalar is given.
func (p *parPolicy) terminalCalendarScalar(t int) float64 {
	if p.pd.TerminalScalarGiven() {
		return 1
	}
	if len(p.pd.ScaleMultipliers) != 0 {
		return p.pd.ScaleMultipliers.At((p.dur0+t)/12 + 1)
	}
	return p.pd.CalendarScalar(p.exitDate(t).Year())
}

// interestAdjusted is a policy's interest-sensitive scale: the scale's
// dividend plus (i″(y) − scale_rate) × the interest base, before the floor
// at 0 (assumptions.InterestAdjustment). i″ is read at the start of policy
// year y: the valuation date's rate for the policy year in progress then.
// The cash_value base of the original policies is their cash value at the
// start of the year (the valuation date's, for the year in progress) plus
// the year's gross premiums (for the year in progress, those not yet paid
// at the valuation date: PaidMonths on). The
// reserve_table base is per 1,000 of face, with the net
// premium only in a year the policies have a premium due.
type interestAdjusted struct {
	a          *assumptions.InterestAdjustment
	scaleRate  float64 // the policy's scale_rate
	scale      scaleDividend
	rate       []float64 // i″ by projection month
	dur0       int
	mp         *ModelPoint
	cashValues []float64 // per policy at the start of each projection month; nil without
}

// at is the index of a value at the start of policy year y (0 for the year
// in progress at the valuation date), at most last.
func (ia *interestAdjusted) at(y, last int) int {
	return min(max(12*(y-1)-ia.dur0, 0), last)
}

// spread is i″(y) − scale_rate.
func (ia *interestAdjusted) spread(y int) float64 {
	return ia.rate[ia.at(y, len(ia.rate)-1)] - ia.scaleRate
}

// faceBase is the interest base of the face held, per policy (face its
// face).
func (ia *interestAdjusted) faceBase(y int, face float64) float64 {
	if ia.a.BaseKind == "reserve_table" {
		b, _ := ia.a.Base(ia.mp.IssueAge, y, ia.paying(y))
		return b * face / 1000
	}
	b := 0.0
	if ia.cashValues != nil {
		b = ia.cashValues[ia.at(y, len(ia.cashValues)-1)]
	}
	// The year's premiums; for the year in progress at the valuation date,
	// those still to be paid (the valuation date's cash value holds the
	// rest).
	for dur := max(12*(y-1), ia.mp.PaidMonths); dur < 12*y; dur++ {
		b += ia.mp.PremiumAt(dur, 0)
	}
	return b
}

// paying reports whether a premium falls due in policy year y.
func (ia *interestAdjusted) paying(y int) bool {
	for m := 12 * (y - 1); m < 12*y; m++ {
		if ia.mp.PremiumDue(m) {
			return true
		}
	}
	return false
}

// dividend is the dividend at the end of policy year y per original
// policy, on face and PUA face pua: the method's (a bonus at the rate
// declared for the anniversary, under rate_by_declaration), with the
// interest adjustment and the calendar year's multiplier.
func (p *parPolicy) dividend(y, age int, face, pua float64) float64 {
	if p.ia != nil {
		return p.calendar(y, p.ia.dividend(p, y, age, face, pua))
	}
	return p.scaleDividend(y, age, face, pua)
}

// scaleDividend is the dividend without the interest adjustment.
func (p *parPolicy) scaleDividend(y, age int, face, pua float64) float64 {
	if p.bonus && len(p.pd.BonusDeclarations) > 0 {
		if d, ok := p.pd.BonusDeclared(p.anniversary(y)); ok {
			b := bonusDividend{kind: p.pd.Bonus.Kind, rate: []float64{d.Rate}, rateOnBonuses: []float64{d.RateOnBonuses}}
			return b.Dividend(y, age, face, pua)
		}
	}
	return p.calendar(y, p.method.Dividend(y, age, face, pua))
}

// calendar applies scale_scalar_by_calendar_year to the dividend at the end
// of policy year y.
func (p *parPolicy) calendar(y int, d float64) float64 {
	if len(p.pd.ScaleByCalendarYear) == 0 && len(p.pd.ScaleMultipliers) == 0 {
		return d
	}
	return d * p.calendarScalar(y)
}

func (ia *interestAdjusted) dividend(p *parPolicy, y, age int, face, pua float64) float64 {
	s := ia.spread(y)
	puaAdj := 0.0
	if ia.a.PUABase == "pua_cash_value" && pua != 0 {
		puaAdj = s * pua * p.cvRate(p.issueAge+y-1)
	}
	return ia.scale.adjusted(y, age, face, pua, s*ia.faceBase(y, face), puaAdj)
}

// setInterest sets up the policy's interest adjustment (none without the
// block): cashValues are the base cash values per policy at the start of
// each projection month (nil without).
func (e *Engine) setInterest(p *parPolicy, mp *ModelPoint, cashValues []float64) error {
	a := p.pd.InterestAdjustment
	if a == nil || p.bonus {
		return nil
	}
	rate, err := e.dividendRatePath(p.pd.DividendRate, p.pd.DividendRateFloor)
	if err != nil {
		return fmt.Errorf("%s: dividends.interest_adjustment.dividend_rate: %w", mp.ID, err)
	}
	if len(rate) == 0 {
		return nil
	}
	p.ia = &interestAdjusted{a: a, scaleRate: p.pd.ScaleRate, scale: p.method.(scaleDividend), rate: rate, dur0: mp.DurationMonths, mp: mp, cashValues: cashValues}
	p.out.InterestAdjusted = true
	return nil
}

// bonusBase is the face a bonus is worked out on in policy month dur: the
// face, less the share of it paid as survival benefits before dur under
// face_after_survival_benefit: reduced (as the endowment's death benefit).
func (p *parPolicy) bonusBase(dur int, face float64) float64 {
	share := 1.0
	for _, sb := range p.reducedSB {
		if 12*sb.PolicyYear <= dur {
			share -= sb.PctOfFace
		}
	}
	return math.Max(0, share) * face
}

// terminalBonus is the terminal bonus per 1 of SA + attached bonus for an
// exit in projection month t of policy year y (0 before
// terminal_bonus.from_year): the declaration in force at the exit's date,
// or else the rate by policy year.
func (p *parPolicy) terminalBonus(t, y int) float64 {
	if y < p.pd.TerminalBonusFromYear {
		return 0
	}
	if len(p.pd.TerminalDeclarations) > 0 {
		if d, ok := p.pd.TerminalDeclared(p.exitDate(t)); ok {
			return d.Value
		}
	}
	return p.pd.TerminalBonusPct.At(y)
}

// terminalAmount is n × the terminal bonus on an exit in projection month t
// of policy year y with sum assured sa (the bonus base) and attached
// bonuses attached: terminalBonus's rate × SA + attached (the default
// base), × SA, × attached, or per 1,000 of SA.
func (p *parPolicy) terminalAmount(n float64, t, y int, sa, attached float64) float64 {
	x, b := p.terminalBonus(t, y), p.pd.Bonus
	switch {
	case b.TerminalPer1000:
		return n * x * sa / 1000
	case b.TerminalBase == "sa":
		return n * x * sa
	case b.TerminalBase == "attached":
		return n * x * attached
	}
	return n * x * (sa + attached)
}

// purchaseAge is the attained age a dividend at the end of policy year y
// buys PUAs at.
func (p *parPolicy) purchaseAge(y int) int {
	if p.pd.PUAPurchaseAge == "last" {
		return p.issueAge + y - 1
	}
	return p.issueAge + y
}

// buysPUAs reports whether a dividend can buy PUAs: the pua option, or
// premium_reduction on a policy without premiums when that buys PUAs.
func (p *parPolicy) buysPUAs() bool {
	return p.option == DividendPUA || p.option == DividendPremiumReduction && p.pd.ReductionWithoutPremiums == "pua"
}

// newParPolicy sets up a policy's dividends and checks every table it can
// read in the projection covers the issue age, policy years and attained
// ages it reads: months dur0 to last (the last month cover lasts, or the
// horizon's); ends when cover ends (an expiry or a maturity) at the end of
// month last.
func (e *Engine) newParPolicy(mp *ModelPoint, pd *assumptions.PolicyDividends, dur0, last int, ends bool, out *ParFlows) (*parPolicy, error) {
	p := &parPolicy{pd: pd, option: dividendOption(pd.Dividends, mp), issueAge: mp.IssueAge, tau: e.tau, out: out, rollAt: e.rollAt,
		pua: mp.Participating.PUAFace, acc: mp.Participating.DividendAccumulations, credit: mp.Participating.PremiumCredit,
		creditHeld: mp.Participating.PremiumCreditHeld * mp.PolicyCount, method: scaleDividend{issueAge: mp.IssueAge, scale: pd.Scale, puaScale: pd.PUAScale, puaByAge: pd.PUAScaleByAge, scalar: pd.ScaleScalar}}
	if p.option == "" {
		p.option = DividendPUA
	}
	out.RolledCredit, out.RolledCreditHeld, out.RolledMonth = 0, 0, 0
	p.dur0 = dur0
	if len(pd.ScaleByCalendarYear) > 0 || len(pd.BonusDeclarations) > 0 || len(pd.TerminalDeclarations) > 0 {
		if !e.hasDates {
			return nil, fmt.Errorf("%s: dividends: changes by calendar year and bonus declarations need a valuation date", mp.ID)
		}
	}
	if e.hasDates && e.n > 0 {
		p.start, p.off = e.calStart, e.monthOffset
	}
	if pd.Bonus != nil {
		return e.newBonusPolicy(mp, p)
	}
	path, err := e.dividendRatePath(pd.AccumulationRate, pd.AccumulationFloor)
	if err != nil {
		return nil, fmt.Errorf("%s: dividends.accumulation_rate: %w", mp.ID, err)
	}
	for t, r := range path {
		if r <= -1 || math.IsNaN(r) || math.IsInf(r, 0) { // yamlx.AboveMinusOne's test, before building its key: this runs every month
			return nil, yamlx.AboveMinusOne(fmt.Sprintf("%s: dividends.accumulation_rate in month %d", mp.ID, t+1), r)
		}
	}
	p.accRate = path

	// Dividends are worked out for policy years yLo to yHi: those ending at
	// an anniversary in the projection and, with a post-mortem dividend,
	// those deaths can happen in.
	var errs []error
	yLo, yHi := max((dur0+1+11)/12, pd.FirstDividendYear), (last+1)/12
	annLo, annHi := yLo, yHi
	if pd.PostMortem != "none" {
		yLo, yHi = min(yLo, max(dur0/12+1, pd.FirstDividendYear)), max(yHi, last/12+1)
	}
	puaPossible := p.pua > 0 || p.buysPUAs()
	if yHi >= yLo && e.n > 0 {
		if _, err := pd.Scale.Per1000(mp.IssueAge, yLo); err != nil {
			errs = append(errs, err)
		} else if _, err := pd.Scale.Per1000(mp.IssueAge, yHi); err != nil {
			errs = append(errs, err)
		}
		if a := pd.InterestAdjustment; a != nil && a.BaseKind == "reserve_table" {
			for _, y := range []int{yLo, yHi} {
				if _, err := a.Base(mp.IssueAge, y, true); err != nil {
					errs = append(errs, fmt.Errorf("interest_adjustment: %w", err))
				}
			}
		}
		if puaPossible {
			if pd.PUAScaleByAge != nil {
				for _, age := range []int{mp.IssueAge + yLo - 1, mp.IssueAge + yHi - 1} {
					if _, err := pd.PUAScaleByAge.Rate(age); err != nil {
						errs = append(errs, fmt.Errorf("PUA dividend scale %w", err))
					}
				}
			} else if _, err := pd.PUAScale.Per1000(mp.IssueAge, yLo); err != nil {
				errs = append(errs, err)
			} else if _, err := pd.PUAScale.Per1000(mp.IssueAge, yHi); err != nil {
				errs = append(errs, err)
			}
		}
	}
	// The dividend at the anniversary cover ends at (ends) is paid in cash:
	// no purchase rate is read for it.
	buyHi := annHi
	if ends && (last+1)%12 == 0 {
		buyHi--
	}
	if buyHi >= annLo && e.n > 0 && p.buysPUAs() {
		for _, age := range []int{p.purchaseAge(annLo), p.purchaseAge(buyHi)} {
			if _, err := pd.PUAPurchaseRate.Rate(age); err != nil {
				errs = append(errs, fmt.Errorf("PUA purchase rate table %w", err))
			}
		}
	}
	if puaPossible && e.n > 0 {
		// Within a year the rate is interpolated to the next age's
		// (cvAt): a horizon ending mid-year reads the age after.
		for _, age := range []int{mp.IssueAge + dur0/12, mp.IssueAge + (last+1+11)/12} {
			if _, err := pd.PUACashValueRate.Rate(age); err != nil {
				errs = append(errs, fmt.Errorf("PUA cash value rate table %w", err))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: dividends: %w", mp.ID, err)
	}
	return p, nil
}

// dividendRatePath is a dividends rate at each projection month: the
// source's rate (a tenor read on the run's scenario), never below floor
// (nil: no floor).
func (e *Engine) dividendRatePath(src scenarios.RateSource, floor *float64) ([]float64, error) {
	path, err := src.Path(e.basis.Dividends.InterestRates, e.Scenario(), e.n)
	if err != nil || floor == nil {
		return path, err
	}
	for t, r := range path {
		path[t] = math.Max(*floor, r)
	}
	return path, nil
}

// newBonusPolicy finishes setting up a policy on reversionary bonuses: the
// bonus attaches (or, with cash_bonus, is paid in cash), and the record
// takes no dividend option, accumulations or premium credit.
func (e *Engine) newBonusPolicy(mp *ModelPoint, p *parPolicy) (*parPolicy, error) {
	b := p.pd.Bonus
	if err := mp.CheckParTerms(p.pd.Dividends); err != nil {
		return nil, err
	}
	p.option = DividendPUA
	if b.Cash {
		p.option = DividendCash
	}
	p.bonus, p.out.Bonus = true, true
	p.method = bonusDividend{kind: b.Kind, rate: p.pd.BonusRate, rateOnBonuses: p.pd.BonusRateOnBonuses}
	p.accRate = make([]float64, e.n)
	// The end of the term: the earlier of the cover's end (coverage_years,
	// coverage_to_age) and the maturity age, whichever are given.
	p.maturityAge = -1
	end := mp.CoverageMonths()
	if m := mp.MaturityMonths(); m >= 0 && (end < 0 || m < end) {
		end = m
	}
	if end >= 0 {
		p.maturityAge = mp.IssueAge + end/12
	}
	if p.pd.BonusCashValues.NeedsMaturity() && p.maturityAge < 0 {
		return nil, fmt.Errorf("%s: dividends.bonus.cash_value_rate %s is by years to maturity, and the policy has no term (coverage_years, coverage_to_age or maturity_age)", mp.ID, p.pd.BonusCashValues.Name)
	}
	p.bonusCashValues = p.pd.BonusCashValues.ForMaturity(p.maturityAge)
	if eb := e.basis.Endowment; eb != nil {
		pe, err := eb.For(mp.Policy())
		if err != nil {
			return nil, err
		}
		if pe.Reduced {
			p.reducedSB = pe.SurvivalBenefits
		}
	}
	return p, nil
}

// setOpeningCashValue captures the base plus additions before deposits
// enter the reported cash value, then adds the complete participating value.
// Both summary values are for all policies. Keep this optional preparation
// with the participating state, outside the traditional month-loop frame.
func (p *parPolicy) setOpeningCashValue(sum *Summary, mp *ModelPoint) {
	p.out.OpeningCashValueWithoutAccumulations = sum.OpeningCashValue + mp.PolicyCount*(p.pua*p.cvAt(mp.DurationMonths))
	sum.OpeningCashValue += mp.PolicyCount * p.openingCashValue(mp.DurationMonths)
}

// openingCashValue is the PUA cash value and accumulations per policy at the
// projection start, policy month dur.
func (p *parPolicy) openingCashValue(dur int) float64 {
	return p.pua*p.cvAt(dur) + p.acc
}

// cvAt is the PUA cash value per 1 of PUA face at policy month dur (months
// from issue): within policy year k, m months in, (12 − m)/12 × rate(x) +
// m/12 × rate(x + 1), x the attained age at the start of the year, as the
// base cash value is interpolated; rate(x) at an anniversary.
func (p *parPolicy) cvAt(dur int) float64 {
	x, m := p.issueAge+dur/12, dur%12
	if m == 0 {
		return p.cvRate(x)
	}
	return float64(12-m)/12*p.cvRate(x) + float64(m)/12*p.cvRate(x+1)
}

// cvRate is the PUA cash value per 1 of PUA face at an attained age (checked
// in newParPolicy wherever PUAs can be held). For reversionary bonuses it is
// the bonus cash value table's, by attained age or by the years to maturity
// then (the nearest rate outside the table).
func (p *parPolicy) cvRate(age int) float64 {
	if p.bonus {
		c := p.bonusCashValues
		if c == nil {
			c = p.pd.BonusCashValues
		}
		if c != nil && c.By == assumptions.IndexYearsToMaturity {
			return c.Rate(p.maturityAge - age)
		}
		return c.Rate(age)
	}
	r, _ := p.pd.PUACashValueRate.Rate(age)
	return r
}

// parMonth is what the traditional projection gives the dividend module for
// month t.
type parMonth struct {
	t, dur, policyYear int
	face               float64
	lives              float64 // original policies in force at the start of the month
	deaths, lapses     float64 // the policies' deaths and lapses
	due                bool    // a premium falls due
	before             bool    // the month's lapses leave before the due premium (lapse.on_due_date: before_premium)
	modal              float64 // gross premium per policy when due
	grade              float64 // the grading factor on the face paid on death (1 when not graded)
	premiumsNextYear   bool    // at an anniversary: a premium falls due in the policy year starting
	expires            bool    // cover ends at the end of the month
	exits              bool    // the policies leave at the end of the month (an expiry or a maturity): a dividend declared then is paid in cash
}

// parAdd is what the dividend module adds to the policy's cash flows for
// one month.
type parAdd struct {
	premiumReductions float64
	deathBenefits     float64
	surrenders        float64 // full surrenders and expiries
	withdrawals       float64 // accumulation withdrawals (partial withdrawals)
	cashValue         float64 // per original policy at the month-end
	cashValueBOM      float64 // the PUA cash value per original policy at the start of the month (no accumulations)
	cashValueInForce  float64 // every policy at the month-end
}

// step is the participating policy's month in the traditional loop
// (traditional.go), a step of tradSteps: the month's dividends, options and
// PUAs (month), with the maturing policies' dividend values paid with the
// maturity benefit, then their effect on the base's columns of month t:
// premium reductions, PUA death benefits, surrenders and withdrawals, and
// the cash value. It returns the additions (for the cash value in force)
// and the maturity's part (0 unless the policies mature). On a nil policy
// (not participating) it does nothing and returns zeros; once nothing is in
// force (after a maturity, or the end of cover) its month is zeros.
func (p *parPolicy) step(cf *CashFlows, mp *ModelPoint, m parMonth, matures bool, survivors float64) (parAdd, float64, error) {
	if p == nil {
		return parAdd{}, 0, nil
	}
	if (m.dur+1)%12 == 0 {
		// A year pays premiums only if one due is above 0: a year whose
		// premium is scaled to 0 is as a paid-up one.
		for d := m.dur + 1; d <= m.dur+12 && !m.premiumsNextYear; d++ {
			m.premiumsNextYear = mp.PremiumAt(d, 0) > 0
		}
	}
	t := m.t
	if t == p.rollAt && t > 0 { // a rolled snapshot's credits at the start of month t
		p.out.RolledCredit, p.out.RolledCreditHeld, p.out.RolledMonth = p.credit, p.creditHeld, t
	}
	var pa parAdd
	if !p.inForce(m) {
		p.idle(t)
		matures = false
	} else {
		m.exits = m.expires || matures
		var err error
		if pa, err = p.month(m); err != nil {
			return parAdd{}, 0, fmt.Errorf("%s: dividends: %w", mp.ID, err)
		}
	}
	maturity := 0.0
	if matures {
		// The maturing policies' dividend values are paid with the
		// maturity benefit (endowment.go).
		maturity = p.mature(t, m.policyYear, m.face, survivors)
		pa.cashValue, pa.cashValueInForce = 0, 0
	}
	p.baseCashValue, p.cashValueMonth = cf.CashValue[t], t
	p.out.CashValueWithoutAccumulations[t] = p.baseCashValue + p.out.PUACashValue[t]
	cf.mark(grpPartialWithdrawals)
	cf.Premiums[t] -= pa.premiumReductions // commissions and expenses stay on the gross premium
	cf.DeathBenefits[t] += pa.deathBenefits
	cf.Surrenders[t] += pa.surrenders + pa.withdrawals
	cf.fullSurrenders[t] += pa.surrenders
	cf.PartialWithdrawals[t] = pa.withdrawals
	cf.CashValue[t] += pa.cashValue
	cf.CashValueBOM[t] += pa.cashValueBOM
	return pa, maturity, nil
}

// inForce reports whether anything of the policy is in force in month m:
// policies, or a premium credit held for policies gone.
func (p *parPolicy) inForce(m parMonth) bool {
	return m.lives > 0 || p.creditHeld > 0
}

// idle is a month with nothing in force: every column 0, and nothing paid
// on an exit.
func (p *parPolicy) idle(t int) {
	for _, c := range parFlowCols {
		(*c.get(p.out))[t] = 0
	}
	p.toPUA, p.bought, p.toAcc = 0, 0, 0
	p.boughtOrig, p.accD = 0, 0
	p.exitDeath, p.exitLapse, p.exitEnd = 0, 0, 0
}

// month runs one month of the policy's dividends, in the order above:
// interest to τ, premium credit against premiums due, payouts to the
// policies leaving, withdrawals, the anniversary's dividend, expiry, and
// interest to the month-end.
func (p *parPolicy) month(m parMonth) (parAdd, error) {
	o, t, pd := p.out, m.t, p.pd
	var a parAdd
	i := p.accRate[t]
	toTau, fromTau := math.Pow(1+i, p.tau/12), math.Pow(1+i, (1-p.tau)/12)
	o.Dividends[t], o.InterestAdjustment[t] = 0, 0
	p.toPUA, p.bought, p.toAcc = 0, 0, 0
	p.boughtOrig, p.accD = 0, 0
	o.PUAFace[t] = m.lives * p.pua
	accStartEach := p.acc // per policy, at the start of the month
	accStart := m.lives * accStartEach
	accTau := p.acc * toTau
	age := p.issueAge + m.policyYear - 1
	// An original policy's PUAs at the start of the month, and their cash
	// value then (the end of the month before's).
	puaStart, cvStart := p.pua, 0.0
	if puaStart > 0 {
		cvStart = p.cvAt(m.dur)
	}
	dface := m.face // the face a dividend is on; a bonus's base
	if p.bonus {
		dface = p.bonusBase(m.dur, m.face)
		p.bonusFace = dface
	}
	// The PUA cash value per 1 of face at τ: linear between the rates at
	// the start and the end of the month, as the base cash value.
	cvTau := func() float64 {
		if p.pua == 0 {
			return 0
		}
		return (1-p.tau)*p.cvAt(m.dur) + p.tau*p.cvAt(m.dur+1)
	}
	cv := cvTau()

	// The premium credit pays premiums falling due: the payers', so not
	// the lapses leaving before it (before), which keep their credit.
	cash := 0.0
	credit0 := p.credit // before the release
	if m.due && p.credit > 0 {
		r := math.Min(p.credit, m.modal)
		p.credit -= r
		payers := m.lives
		if m.before {
			payers -= m.lapses
		}
		a.premiumReductions = payers * r
	}

	// Policies leaving at τ take their PUAs, accumulations and terminal
	// dividend. Their premium credit goes by premium_credit_on_exit.
	td := p.scaleTerminal(t, m.policyYear, m.face)
	// The attached bonus paid on death is graded as the face is (grade is
	// 1 outside the grading period, and for scale PUAs).
	grade := 1.0
	if p.bonus {
		grade = m.grade
	}
	puaDeaths := m.deaths * p.pua * grade
	accDeaths := m.deaths * accTau
	tdDeaths := m.deaths * td
	// Lapses leaving before the due premium (before) leave at the start of
	// the month: they take the PUAs' cash value and the accumulations then,
	// with no interest to τ.
	lapseCV, lapseAcc := cv, accTau
	if m.before {
		lapseCV, lapseAcc = cvStart, p.acc
	}
	puaLapses := (m.lapses * p.pua) * lapseCV
	accLapses := m.lapses * lapseAcc
	tdLapses := m.lapses * td
	if p.bonus {
		// Terminal bonus: a share of SA + attached bonus, per policy, on
		// the exits named.
		b := pd.Bonus
		tOrig := p.terminalAmount(1, t, m.policyYear, dface, p.pua)
		tdDeaths, tdLapses = 0, 0
		if b.TerminalOnDeath {
			tdDeaths = m.deaths * tOrig
		}
		if b.TerminalOnSurrender {
			tdLapses = m.lapses * tOrig
		}
	}
	// Per original policy, for a policy loan's settlement.
	tdD, tdL := td, td
	if p.bonus {
		tOrig := p.terminalAmount(1, t, m.policyYear, dface, p.pua)
		tdD, tdL = 0, 0
		if pd.Bonus.TerminalOnDeath {
			tdD = tOrig
		}
		if pd.Bonus.TerminalOnSurrender {
			tdL = tOrig
		}
	}
	p.exitDeath, p.exitLapse, p.exitEnd = p.pua*grade+accTau+tdD, p.pua*lapseCV+lapseAcc+tdL, 0
	exitCredit := (m.deaths + m.lapses) * p.credit
	if m.before && credit0 != p.credit {
		exitCredit = m.deaths*p.credit + m.lapses*credit0
	}
	p.exitCredit(&cash, exitCredit)

	// Post-mortem dividend: the year's dividend, or its share to the death.
	postMortem, interim, interimEach := 0.0, 0.0, 0.0
	if p.bonus && pd.Bonus.Interim != "none" && m.policyYear >= pd.FirstDividendYear {
		// Interim bonus: the year's bonus × the share of the year gone at
		// death (pro_rata) or in full (full), paid once with the death
		// benefit, not attached.
		share := 1.0
		if pd.Bonus.Interim == "pro_rata" {
			share = (float64(m.dur%12) + p.tau) / 12
		}
		d := p.dividend(m.policyYear, age, dface, p.pua)
		interim, interimEach = m.deaths*d*share, d*share
		p.exitDeath += interimEach
		postMortem = interim
	}
	if pd.PostMortem != "none" && m.policyYear >= pd.FirstDividendYear {
		share := 1.0
		if pd.PostMortem == "pro_rata" {
			share = (float64(m.dur%12) + p.tau) / 12
		}
		postMortem = m.deaths * p.dividend(m.policyYear, age, m.face, p.pua) * share
		p.exitDeath += p.dividend(m.policyYear, age, m.face, p.pua) * share
	}

	survivors := m.lives - m.deaths - m.lapses

	// Withdrawals from the accumulations of the policies staying.
	w := pd.AccumulationWithdrawal.At(m.policyYear) / 12
	withdrawn := (survivors * accTau) * w
	accTau -= accTau * w

	// The anniversary: last year's unused credit and the credit held for
	// policies gone are paid, then the dividend.
	if (m.dur+1)%12 == 0 {
		cash += survivors*p.credit + p.creditHeld
		p.credit, p.creditHeld = 0, 0
		if y := m.policyYear; y >= pd.FirstDividendYear {
			d := 0.0 // per policy; none once none is left (after cover ends)
			if m.lives > 0 {
				d = p.dividend(y, age, dface, p.pua)
			}
			// With anniversary exits, this month's lapses get it too.
			if pd.AnniversaryExits {
				cash += m.lapses * d // lapsing policies take theirs in cash
			}
			o.Dividends[t] = survivors * d
			if pd.AnniversaryExits {
				o.Dividends[t] += m.lapses * d
			}
			if p.ia != nil {
				// The adjustment: the dividends declared less the scale's.
				ds := 0.0
				if m.lives > 0 {
					ds = p.scaleDividend(y, age, dface, p.pua)
				}
				scale := survivors * ds
				if pd.AnniversaryExits {
					scale += m.lapses * ds
				}
				o.InterestAdjustment[t] = o.Dividends[t] - scale
			}
			if err := p.apply(&cash, &accTau, survivors, d, y, m.premiumsNextYear, m.exits); err != nil {
				return parAdd{}, err
			}
		}
	}

	// Cover ends: the policies whose cover ends take the month's dividend
	// and their credits in cash (exitSettle), then their PUA cash value,
	// accumulations and (with terminal_dividend_on_maturity) terminal
	// dividend.
	expiryPUA, expiryAcc, expiryTD := 0.0, 0.0, 0.0
	if m.expires {
		c, accD := p.exitSettle(survivors)
		cash += c
		accTau -= accD
		expiryPUA = (survivors * p.pua) * cvTau()
		expiryAcc = survivors * accTau
		tdEnd := 0.0 // per policy
		if pd.TerminalOnMaturity {
			expiryTD = survivors * td
			tdEnd = td
		}
		if p.bonus && pd.Bonus.TerminalOnMaturity {
			expiryTD, tdEnd = p.bonusTerminal(t, m.policyYear, dface, survivors)
		}
		p.exitEnd = p.pua*cvTau() + accTau + tdEnd
		p.pua, accTau, p.credit = 0, 0, 0
		survivors = 0
	}

	p.acc = accTau * fromTau
	accEnd := survivors * p.acc
	cvEnd := 0.0
	if p.pua > 0 {
		cvEnd = p.cvAt(m.dur + 1)
	}

	o.DividendsCash[t] = cash
	o.DividendsToPUA[t], o.PUAPurchased[t], o.DividendsToAccumulation[t] = p.toPUA, p.bought, p.toAcc
	o.PremiumReductions[t] = a.premiumReductions
	o.PUADeathBenefits[t] = puaDeaths
	o.PUACashValue[t] = p.pua * cvEnd
	o.PUASurrenders[t] = puaLapses + expiryPUA
	o.Accumulations[t] = accEnd
	o.AccumulationPayouts[t] = accDeaths + accLapses + withdrawn + expiryAcc
	o.AccumulationDeathPayouts[t] = accDeaths
	// Interest: the start-of-month balance to τ, and what is left at τ
	// (after payouts, withdrawals and credits) to the month-end.
	// The lapses leaving before the premium earned none.
	earning := accStart
	if m.before {
		earning -= m.lapses * accStartEach
	}
	o.AccumulationInterest[t] = earning*(toTau-1) + (accEnd/fromTau)*(fromTau-1)
	o.TerminalDividends[t] = tdDeaths + tdLapses + expiryTD
	o.ContingentSurrenderDividends[t] = 0
	if !p.bonus && !pd.TerminalOnMaturity {
		o.ContingentSurrenderDividends[t] = tdLapses
	}
	o.PostMortemDividends[t] = postMortem
	o.InterimBonuses[t] = interim
	o.DeathBenefitPerPolicy[t] = puaStart*grade + interimEach

	a.deathBenefits = puaDeaths + accDeaths + tdDeaths + postMortem
	a.surrenders = puaLapses + accLapses + tdLapses + expiryPUA + expiryAcc + expiryTD
	a.withdrawals = withdrawn
	a.cashValue = p.pua*cvEnd + p.acc
	a.cashValueBOM = puaStart * cvStart
	a.cashValueInForce = survivors * a.cashValue
	return a, nil
}

// horizon is what a participating policy's policies still in force at the
// end of the horizon month t (policy month dur, face face) are paid on top
// of the cash value in force when they lapse then (lapse_at_horizon,
// horizon.go): first the month's dividend and every premium credit in cash
// (exitSettle, in s), with the part of the cash value at the month-end that
// dividend was (its additions' cash value, its accumulations with
// interest), in total and per original policy, which the caller takes out
// of the values; then the
// terminal dividend or bonus the basis pays on surrender, for the lives
// policies (each policy's in perPolicy, for its loan); and the paid-up additions' (attached bonuses')
// cash value in force, a memo. The month's policy year, as a lapse in it.
// Zeros on a nil policy.
func (p *parPolicy) horizon(t, dur int, face, lives float64) (terminal, puaCV, perPolicy float64, s horizonSettle) {
	if p == nil {
		return 0, 0, 0, s
	}
	o, pd, y := p.out, p.pd, dur/12+1
	cvEnd := 0.0
	if p.pua > 0 {
		cvEnd = p.cvAt(dur + 1)
	}
	faceBefore, puaBefore := lives*p.pua, p.pua
	cash, out, outPerPolicy := p.exitUnwind(t, lives)
	s.cash = cash
	if p.pua != puaBefore { // else exactly 0: arm64 fuses faceBefore - lives*p.pua into a rounding error
		s.held, s.perPolicy = (faceBefore-(lives*p.pua))*cvEnd, (puaBefore-p.pua)*cvEnd
	}
	if out != 0 {
		s.held += out
		s.perPolicy += outPerPolicy
	}
	if s.held != 0 {
		o.PUACashValue[t] = p.pua * cvEnd
	}
	if t == p.cashValueMonth {
		o.CashValueWithoutAccumulations[t] = p.baseCashValue + o.PUACashValue[t]
	}
	puaCV = (lives * p.pua) * cvEnd
	if p.bonus {
		if !pd.Bonus.TerminalOnSurrender {
			return 0, puaCV, 0, s
		}
		terminal, perPolicy = p.bonusTerminal(t, y, p.bonusBase(dur, face), lives)
		return terminal, puaCV, perPolicy, s
	}
	perPolicy = p.scaleTerminal(t, y, face)
	terminal = lives * perPolicy
	return terminal, puaCV, perPolicy, s
}

// scaleTerminal is the scale terminal dividend per original policy of face
// face leaving in month t, policy year y: the terminal dividend per 1,000
// times terminal_scalar, at least 0, times the calendar year scalar
// (scale_by_calendar_year); 0 before terminal_from_year.
func (p *parPolicy) scaleTerminal(t, y int, face float64) float64 {
	pd := p.pd
	if y < pd.TerminalFromYear {
		return 0
	}
	td := math.Max(0, pd.TerminalDividend.At(y)*face/1000*pd.TerminalScalar)
	if len(pd.ScaleByCalendarYear) > 0 || len(pd.ScaleMultipliers) > 0 {
		td *= p.terminalCalendarScalar(t)
	}
	return td
}

// bonusTerminal is the terminal bonus (terminalAmount) for lives
// policies of sum assured sa leaving in month t, policy year y; and per
// policy.
func (p *parPolicy) bonusTerminal(t, y int, sa, lives float64) (total, perPolicy float64) {
	total = p.terminalAmount(lives, t, y, sa, p.pua)
	perPolicy = p.terminalAmount(1, t, y, sa, p.pua)
	return total, perPolicy
}

// exitUnwind settles the month's dividend and every premium credit of lives
// original policies whose cover ends after the dividend module ran month t
// (exitSettle), resets the month's to-PUA, PUA-purchased and
// to-accumulation amounts it unwound, and takes the accumulations the
// dividend went into back out of the balances and columns, with the
// interest from τ to the month-end the module added. It returns the cash,
// and the accumulations taken out at the month-end, in total (out) and per
// original policy.
func (p *parPolicy) exitUnwind(t int, lives float64) (cash, out, perPolicy float64) {
	o := p.out
	cash, accD := p.exitSettle(lives)
	o.DividendsToPUA[t], o.PUAPurchased[t], o.DividendsToAccumulation[t] = p.toPUA, p.bought, p.toAcc
	if n := lives * accD; n != 0 {
		fromTau := math.Pow(1+p.accRate[t], (1-p.tau)/12)
		p.acc -= accD * fromTau
		o.Accumulations[t] -= n * fromTau
		o.AccumulationInterest[t] -= n * (fromTau - 1)
		out, perPolicy = n*fromTau, accD*fromTau
	}
	return cash, out, perPolicy
}

// horizonSettle is what a participating policy's lapse at the horizon pays
// in cash before the surrender (parPolicy.horizon): cash, and the value at
// the month-end it was, held in total (in the cash value in force) and
// perPolicy per original policy (in its cash value).
type horizonSettle struct{ cash, held, perPolicy float64 }

// exitCredit settles the premium credit of policies leaving
// (premium_credit_on_exit): paid now, held to the next anniversary, or
// dropped.
func (p *parPolicy) exitCredit(cash *float64, credit float64) {
	switch p.pd.CreditOnExit {
	case "next_anniversary":
		p.creditHeld += credit
	case "forfeit":
	default: // refund
		*cash += credit
	}
}

// exitSettle settles what a participating policy's policies leaving at an
// exit of their whole cover (an expiry, a maturity, the lapse at the
// horizon) hold in its month that is not a cash value, survivors
// policies, after the month's dividend is applied:
//   - The dividend declared this month is paid in cash whatever the option:
//     the additions it bought are unwound (pua; the month's
//     DividendsToPUA and PUAPurchased are 0 after it), the accumulations it
//     went into give it back (acc per policy, at τ: the caller takes them out of the balances and
//     columns it holds; DividendsToAccumulation is 0 after it), and a
//     premium reduction's credit is paid with the credits. A reversionary
//     bonus stays attached.
//   - Every premium credit, survivors × credit + the
//     credit held for policies gone, is paid in cash, whatever
//     premium_credit_on_exit (which governs deaths and lapses before an
//     exit of the whole cover).
//
// It returns the cash and resets the values it paid.
func (p *parPolicy) exitSettle(survivors float64) (cash, acc float64) {
	if p.toPUA != 0 && !p.bonus {
		cash += p.toPUA
		p.pua -= p.boughtOrig
		p.toPUA, p.bought, p.boughtOrig = 0, 0, 0
	}
	if p.toAcc != 0 {
		cash += p.toAcc
		acc = p.accD
		p.toAcc, p.accD = 0, 0
	}
	credits := survivors * p.credit
	credits += p.creditHeld
	cash += credits
	p.credit, p.creditHeld = 0, 0
	return cash, acc
}

// apply applies the anniversary's dividend under the policy's option: d
// per surviving policy. premiumsNext is whether the policies have a premium due in the
// policy year starting. With exits (the policies leave at the end of the
// month) a scale dividend buys nothing: it is held as the dividend that
// would buy PUAs (toPUA), which exitSettle pays in cash, so no purchase rate
// is read at the anniversary cover ends at.
func (p *parPolicy) apply(cash, accTau *float64, survivors, d float64, y int, premiumsNext, exits bool) error {
	var err error
	buy := func(orig float64) {
		if exits && !p.bonus {
			p.toPUA += survivors * orig
			return
		}
		rate := 1.0 // a bonus attaches as it is declared
		if !p.bonus {
			var e error
			if rate, e = p.pd.PUAPurchaseRate.Rate(p.purchaseAge(y)); e != nil {
				err = fmt.Errorf("PUA purchase rate table %w", e)
				return
			}
		}
		p.pua += orig / rate
		p.boughtOrig += orig / rate
		p.toPUA += survivors * orig
		p.bought += (survivors * orig) / rate
	}
	switch p.option {
	case DividendCash:
		*cash += survivors * d
	case DividendPUA:
		buy(d)
	case DividendAccumulate:
		*accTau += d
		p.accD = d
		p.toAcc += survivors * d
	case DividendPremiumReduction:
		// Policies with premiums next year hold a credit; the rest by
		// premium_reduction_without_premiums.
		orig := 0.0
		if premiumsNext {
			p.credit = d
		} else {
			orig = d
		}
		switch p.pd.ReductionWithoutPremiums {
		case "cash":
			*cash += survivors * orig
		case "pua":
			buy(orig)
		default: // hold
			p.credit += orig
		}
	}
	return err
}

// pvDividendsPaid is the PV of the dividends paid to policyholders: cash,
// premium reductions, accumulation payouts and post-mortem dividends, each
// at its timing.
func (c *CashFlows) pvDividendsPaid() float64 {
	if c.Par == nil {
		return 0
	}
	dPrem, dSurr, dDeath := c.discountAt(c.Timing.Premiums), c.discountAt(c.Timing.Surrenders), c.discountAt(c.Timing.DeathBenefits)
	pv := 0.0
	for t := range c.Par.Dividends {
		pv += c.Par.PremiumReductions[t]*dPrem[t] + (c.Par.DividendsCash[t]+c.Par.AccumulationPayouts[t])*dSurr[t] +
			(c.Par.PostMortemDividends[t]-c.Par.InterimBonuses[t])*dDeath[t]
	}
	// The accumulations and the cash dividends paid at the horizon, at the month-end (horizon.go).
	return pv + c.atHorizonEnd(c.horizon.acc, dSurr) + c.atHorizonEnd(c.horizon.cash, dSurr)
}

// pvBonuses is the PV of the bonuses declared and of the terminal bonuses,
// at the surrender timing (a traditional policy pays every flow at τ).
func (c *CashFlows) pvBonuses() (declared, terminal float64) {
	if c.Par == nil {
		return 0, 0
	}
	dSurr := c.discountAt(c.Timing.Surrenders)
	for t := range c.Par.Dividends {
		declared += c.Par.Dividends[t] * dSurr[t]
		terminal += c.Par.TerminalDividends[t] * dSurr[t]
	}
	return declared, terminal + c.atHorizonEnd(c.horizon.terminal, dSurr)
}

// ParAggregate holds the dividend totals of a group of participating
// policies, by month (ParFlows' columns but the per-policy PUA cash value),
// and the PV of the dividends paid to them.
type ParAggregate struct {
	Dividends, DividendsCash, DividendsToPUA, DividendsToAccumulation, PremiumReductions []float64
	PUAFace, PUAPurchased, PUADeathBenefits, PUASurrenders                               []float64
	Accumulations, AccumulationInterest, AccumulationPayouts, TerminalDividends          []float64
	ContingentSurrenderDividends                                                         []float64 // part of TerminalDividends paid on surrender but not at maturity
	PostMortemDividends, AccumulationDeathPayouts, InterimBonuses                        []float64
	// InterestAdjustment is the interest adjustment's part of Dividends
	// (signed), and InterestAdjusted whether the group holds policies with
	// one (the output files carry the column only then).
	InterestAdjustment []float64
	InterestAdjusted   bool
	PVDividendsPaid    float64
	// Opening PUA face and accumulations, all policies.
	OpeningPUAFace, OpeningAccumulations float64
	// ReservedAccumulations are Accumulations of the policies with a
	// reserve method (which holds them), and OpeningReservedAccumulations
	// their opening balance: what the statements take out of the reserves
	// to carry as the dividend accumulation liability.
	ReservedAccumulations        []float64
	OpeningReservedAccumulations float64
	// Scale and Bonus report whether the group holds policies on the
	// dividend scale and on reversionary bonuses (the output files name the
	// columns for bonuses when it holds only those).
	Scale, Bonus bool
	// PVBonusesDeclared is the PV of the reversionary bonuses declared (a
	// memo: attached, they are paid through the benefits) and
	// PVTerminalBonuses that of the terminal bonuses (terminal dividends
	// too, under the scale), at the cash flow timing.
	PVBonusesDeclared, PVTerminalBonuses float64
	// Participating reports whether the group holds participating policies
	// (a line with a dividends block), whose dividends the statements show;
	// an ISWL's increased sum assured uses these columns too, but pays no
	// dividends.
	Participating bool
}

// parAggCols are ParAggregate's monthly columns.
var parAggCols = colSet[ParAggregate]{
	{"Dividends", func(p *ParAggregate) *[]float64 { return &p.Dividends }, nil},
	{"DividendsCash", func(p *ParAggregate) *[]float64 { return &p.DividendsCash }, nil},
	{"DividendsToPUA", func(p *ParAggregate) *[]float64 { return &p.DividendsToPUA }, nil},
	{"DividendsToAccumulation", func(p *ParAggregate) *[]float64 { return &p.DividendsToAccumulation }, nil},
	{"PremiumReductions", func(p *ParAggregate) *[]float64 { return &p.PremiumReductions }, nil},
	{"PUAFace", func(p *ParAggregate) *[]float64 { return &p.PUAFace }, nil},
	{"PUAPurchased", func(p *ParAggregate) *[]float64 { return &p.PUAPurchased }, nil},
	{"PUADeathBenefits", func(p *ParAggregate) *[]float64 { return &p.PUADeathBenefits }, nil},
	{"PUASurrenders", func(p *ParAggregate) *[]float64 { return &p.PUASurrenders }, nil},
	{"Accumulations", func(p *ParAggregate) *[]float64 { return &p.Accumulations }, nil},
	{"AccumulationInterest", func(p *ParAggregate) *[]float64 { return &p.AccumulationInterest }, nil},
	{"AccumulationPayouts", func(p *ParAggregate) *[]float64 { return &p.AccumulationPayouts }, nil},
	{"ContingentSurrenderDividends", func(p *ParAggregate) *[]float64 { return &p.ContingentSurrenderDividends }, nil},
	{"TerminalDividends", func(p *ParAggregate) *[]float64 { return &p.TerminalDividends }, nil},
	{"PostMortemDividends", func(p *ParAggregate) *[]float64 { return &p.PostMortemDividends }, nil},
	{"AccumulationDeathPayouts", func(p *ParAggregate) *[]float64 { return &p.AccumulationDeathPayouts }, nil},
	{"InterimBonuses", func(p *ParAggregate) *[]float64 { return &p.InterimBonuses }, nil},
	{"InterestAdjustment", func(p *ParAggregate) *[]float64 { return &p.InterestAdjustment }, nil},
	{"ReservedAccumulations", func(p *ParAggregate) *[]float64 { return &p.ReservedAccumulations }, nil},
}

// parPairs add a policy's dividend columns into the group's (ReservedAccumulations by hand: only a policy whose reserve values deposits).
var parPairs = pairsByName(parAggCols, parFlowCols, "ReservedAccumulations")

func (a *ParAggregate) addPolicy(p *ParFlows, s Summary) {
	parPairs.add(a, p)
	a.PVDividendsPaid += s.PVDividendsPaid
	a.InterestAdjusted = a.InterestAdjusted || p.InterestAdjusted
	mp := s.ModelPoint
	a.OpeningPUAFace += mp.PolicyCount * mp.Participating.PUAFace
	a.OpeningAccumulations += mp.PolicyCount * mp.Participating.DividendAccumulations
	if s.ReserveIncludesAccumulations { // declared by the reserve method
		for t, x := range p.Accumulations {
			a.ReservedAccumulations[t] += x
		}
		a.OpeningReservedAccumulations += mp.PolicyCount * mp.Participating.DividendAccumulations
	}
}

func (a *ParAggregate) merge(o *ParAggregate) {
	parAggCols.add(a, o)
	a.PVDividendsPaid += o.PVDividendsPaid
	a.OpeningPUAFace += o.OpeningPUAFace
	a.OpeningAccumulations += o.OpeningAccumulations
	a.OpeningReservedAccumulations += o.OpeningReservedAccumulations
	a.PVBonusesDeclared += o.PVBonusesDeclared
	a.PVTerminalBonuses += o.PVTerminalBonuses
	a.Scale, a.Bonus = a.Scale || o.Scale, a.Bonus || o.Bonus
	a.Participating = a.Participating || o.Participating
	a.InterestAdjusted = a.InterestAdjusted || o.InterestAdjusted
}

// CashDividends is the dividends paid in cash in month t (0 without
// participating policies): outgo, which Net leaves out (the statements
// take it in policyholder dividends).
func (a *Aggregate) CashDividends(t int) float64 {
	if a.Par == nil {
		return 0
	}
	return a.Par.DividendsCash[t]
}
