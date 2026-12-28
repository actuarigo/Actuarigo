// =============================================================================
// PRODUCT:            Traditional life, term, whole life or endowment —
//
//	single or multi-pay, growing face, optional return of
//	premium (ROP) and graded death benefit (preneed). The method is
//	the SNFL's for any of these; the shipped config is the
//	preneed basis (Model #817 mortality).
//
// VALUATION BASIS:    Minimum nonforfeiture values — cash surrender values by
//
//	the adjusted premium method of the Standard
//	Nonforfeiture Law for Life Insurance, with preneed
//	nonforfeiture mortality per NAIC Model Regulation #817;
//	extended term insurance values on the same basis
//
// REGULATORY REGIME:  United States statutory (NAIC)
// CONFIG:             config/nonforfeiture/preneed_us_snfl.yaml
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Method, per policy, on the nonforfeiture basis for its issue date:
//
//   - A monthly benefit stream (UDD within each year of age; death benefits
//     mid-month, at the end of the month or at the end of the policy year,
//     death_benefit_timing; premiums on gross due dates). The valuation table is read
//     like an experience table (age,ultimate; age,male,female; or select
//     issue_age,dur1,...,durN,ultimate) at the policy's (issue age, policy
//     year), and must end with q = 1. A blended table is its own CSV.
//   - A    = PV at issue of the guaranteed death benefits.
//     a(n) = PV at issue of 1 a year of premium in the policy's mode over the
//     premium period, or with premium_annuity: annual of 1 on each
//     anniversary a premium falls due (a single premium is one payment at
//     issue). With annual, the adjusted premium is paid on the anniversaries;
//     for a policy paying more often than once a year, within a policy year
//     the value allows for the installments of the year's adjusted premium
//     paid to date (the modal fraction): at month k of a premium year,
//     the anniversary value's recursion less AP × the share of the year's
//     installments due from k to the year's end (unpaidShare). The
//     anniversary values are the law's.
//     Avg  = average face at the start of each of the first 10 policy years
//     (or of every policy year of cover, for term shorter than 10 years).
//   - Nonforfeiture net level premium  NLP = A / a(n).
//     Expense allowance  E = pct_of_average_amount × Avg
//   - pct_of_nonforfeiture_premium × min(NLP, cap × Avg).
//     Adjusted premium   AP = (A + E) / a(n).
//   - Cash value at policy month k = max(0, PV future benefits − AP × PV of
//     future premium payments), zero before cash_values_from_policy_month.
//     For single pay this is the net single premium of future benefits.
//   - Term: benefits stop when cover ends, so A and the cash values only
//     count deaths before then. Level or decreasing term
//     of at most term_without_cash_values.max_years, ending before
//     expiring_before_age, with uniform premiums payable over the whole
//     cover (Model #808 §5: periodic, the last one due on the cover's last
//     mode date), has no cash values (and so no extended term). A
//     single-premium or limited-pay term takes the minimum values.
//   - Return of premium paid at expiry (rop_paid_on expiry, term's default):
//     the death benefit is the face, and the premiums paid accumulated to
//     the end of cover × rop_pct are a pure endowment there, in A and the
//     cash values; the cash value at the end of
//     cover is that amount, about to be paid.
//   - The stream's face is the full face pattern, or with
//     include_face_growth false the contractual face (the issue face, or
//     the schedule by policy year): the flag excludes non-guaranteed
//     growth only.
//   - premium_pattern: uniform_percentage (optional; absent or level keeps
//     the level adjusted premium and the projection's refusal of modified
//     premiums): the adjusted premiums are a uniform percentage of the
//     contract premiums, k = (A + E) ÷ PV of the gross premiums
//     (ModelPoint.PremiumAt, at the premium annuity's timing), the adjusted
//     premium due k × the gross premium due; E is unchanged (the NLP on
//     the level annuity). The reported adjusted premium is the first policy
//     year's. With premium_annuity: annual a modal payer's year is paid in
//     equal installments of that year's adjusted premium.
//   - benefit_change: allowance (optional; absent values a face schedule
//     from issue, as before): a change in benefits marked in the in-force
//     record (face_change_policy_year, face_before_change) is valued from
//     issue on the face before it, then with the additional expense
//     allowance and a recomputed adjusted premium (us_snfl_change.go, its
//     own simplifications; a decrease takes no additional allowance, a
//     provisional reading). A record without the fields, or with a face
//     schedule (face_by_policy_year), keeps the from-issue value, as does a
//     record with the fields on a basis without the option.
//   - exempt_below_pct_of_amount (optional; absent: no exemption): a policy
//     whose cash values and paid-up benefits never exceed that share of the
//     amount gets none (ARS 20-1231 I.8: both tests, not the cash value
//     alone). Tested at each anniversary from issue: the cash value ÷ the
//     face then, and the paid-up benefit it buys (the cash value ÷ the PV of
//     the stream's future benefits, the paid-up plan being the policy's own
//     benefits) ÷ the face. Not applied to a record with a change in
//     benefits (benefit_change).
//   - average_amount (optional) is the reading of the average amount for a
//     graded death benefit (Appendix A L16): face_before_grading (default,
//     the reading the basis has always taken: the face at the first 10
//     anniversaries before grading, (b)), graded_amounts (the graded death
//     benefit in the first month of each of those years, (a)), or
//     uniform_amount (Model 808 §5c(G): a graded policy valued as if it
//     paid the uniform amount, the face, throughout, in A, the average
//     amount and the cash values, (c)). The expense allowance's average
//     amount (SNFL §5c.A(2), the first ten years including year 1) is not
//     AG XVII's nine-year renewal average of the CRVM cap.
//   - Endowment (a line naming its own basis; the run's does not apply):
//     the stream runs to the end of the term, its death benefit is none for
//     a pure endowment, and the maturity benefit (maturity_pct_of_face × the
//     face) is a pure endowment there, in A and the cash values; the cash
//     value at maturity is that benefit. An endowment is never term without
//     cash values. Survival benefits are not valued: a record with one
//     above 0% of the face is refused (projection/endowment.go).
//   - Reduced paid-up is not supported (a lapse takes the cash value or
//     extended term), so the basis gives no paid-up NSPs.
//
// Simplifications to review:
//   - The nonforfeiture interest rate in the config is a PLACEHOLDER; set
//     the SNFL nonforfeiture rate for each issue year.
//   - A band's interest_rate may instead be a formula on the valuation
//     rate, {formula: life_nf_125, valuation_rate, tie, floor}
//     (us_snfl_rate.go): 125% of the valuation rate to the nearest 0.25%,
//     ties half_up by default, floor required (none or a decimal). The
//     valuation rate itself is still the user's input.
//   - By default death benefits are paid mid-month and the adjusted premium
//     uses the policy's premium mode. death_benefit_timing:
//     end_of_policy_year (curtate deaths, as Model #808 §7 and published
//     tables) and premium_annuity: annual (the law's annuity-due of 1 a year
//     on each anniversary a premium falls due, §5c(B)) give the law's own
//     basis; between anniversaries the values stay the monthly prospective
//     value on those timings (NY Reg. 149 §42-2.9(c)). Contract cash values
//     above the minimum (and any surrender charges or loans) are not
//     modeled.
//   - Extended term insurance (a line's eti_election, projection/eti.go):
//     the term NSPs are on the band's eti_mortality (default its mortality)
//     at the band's rate and the death benefit timing above, on a death
//     benefit that follows the policy's face pattern; a pure
//     endowment beyond the term to the end of the stream is worth nothing at
//     the table's end (q = 1). By default that pure endowment is not capped;
//     cap_pure_endowment_at_face: true caps it at the face, and the value
//     the cap leaves unused is reported in the run log, not paid
//     (projection/eti.go). No statute read for Appendix A L14 (Model 808,
//     ARS 20-1231/1231.01, Minn. 61A.24, NY §4220, Idaho 41-1928, 28 TAC
//     3.108) caps it: the cap is an option only, and 28 TAC 3.108(b) asks
//     for an equitable disposition of the whole cash value when ETI is
//     limited.
//   - Past the valuation table's last age (q = 1), while the policy is still
//     in force on its experience table, the cash value is held at the
//     stream's face at that month (a death is certain on the valuation
//     basis). The
//     table's end is not a maturity: nothing matures without maturity_age.
package reserves

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// USSNFL is the US minimum nonforfeiture basis for preneed.
type USSNFL struct {
	label             projection.ReserveLabel
	bands             []band
	includeFaceGrowth bool
	issueAgeAdjust    int
	pctAvgAmount      float64
	pctNFPremium      float64
	nfPremiumCap      float64
	cashFromMonth     int
	termMaxYears      int // term exempt from cash values: cover of at most this many years...
	termBeforeAge     int // ...ending before this attained age
	deathTiming       deathTiming
	annualAnnuity     bool    // premium_annuity: annual
	uniformPct        bool    // premium_pattern: uniform_percentage
	benefitAllowance  bool    // benefit_change: allowance (us_snfl_change.go)
	exemptBelow       float64 // exempt_below_pct_of_amount; 0 for none
	capEndowment      bool    // cap_pure_endowment_at_face
	avgReading        string  // average_amount: avgFaceBeforeGrading (default), avgGradedAmounts or avgUniformAmount
	SourceFile        string
	SourceSHA256      string
}

type snflFile struct {
	Label *struct {
		Product        string `yaml:"product"`
		ValuationBasis string `yaml:"valuation_basis"`
		Regime         string `yaml:"regulatory_regime"`
	} `yaml:"label"`
	Bands             []bandSpec `yaml:"nonforfeiture_bands"`
	FractionalAges    *string    `yaml:"fractional_ages"`
	IncludeFaceGrowth *bool      `yaml:"include_face_growth"`
	ExpenseAllowance  *struct {
		PctAverageAmount *float64 `yaml:"pct_of_average_amount" blank:"0" blankclass:"additive"`
		PctNFPremium     *float64 `yaml:"pct_of_nonforfeiture_premium" blank:"0" blankclass:"feature"`
		NFPremiumCap     *float64 `yaml:"nonforfeiture_premium_cap_pct_of_amount" blank:"0" blankclass:"rate"`
	} `yaml:"expense_allowance"`
	CashFromMonth      *int `yaml:"cash_values_from_policy_month" blank:"0" blankclass:"feature"`
	IssueAgeAdjustment *int `yaml:"issue_age_adjustment" blank:"0" blankclass:"additive"`
	TermExemption      *struct {
		MaxYears          *int `yaml:"max_years" blank:"0" blankclass:"feature"`
		ExpiringBeforeAge *int `yaml:"expiring_before_age" blank:"0" blankclass:"feature"`
	} `yaml:"term_without_cash_values"`
	DeathBenefitTiming *string  `yaml:"death_benefit_timing"`                                      // optional: mid_month (default), end_of_month, end_of_policy_year
	PremiumAnnuity     *string  `yaml:"premium_annuity"`                                           // optional: modal (default) or annual
	PremiumPattern     *string  `yaml:"premium_pattern"`                                           // optional: level (default) or uniform_percentage
	BenefitChange      *string  `yaml:"benefit_change"`                                            // optional: allowance; absent values a face schedule from issue
	ExemptBelow        *float64 `yaml:"exempt_below_pct_of_amount" blank:"0" blankclass:"feature"` // optional: e.g. 0.025 (ARS 20-1231 I.8)
	CapEndowment       *bool    `yaml:"cap_pure_endowment_at_face"`                                // optional: false (default) leaves the ETI pure endowment uncapped
	AverageAmount      *string  `yaml:"average_amount"`                                            // optional: face_before_grading (default), graded_amounts, uniform_amount
}

// The average amount readings (average_amount) for a graded death benefit.
const (
	avgFaceBeforeGrading = "face_before_grading" // the face, before grading (L16 reading (b))
	avgGradedAmounts     = "graded_amounts"      // the death benefit, graded (L16 reading (a))
	avgUniformAmount     = "uniform_amount"      // valued as if the uniform amount were paid throughout (Model 808 §5c(G); L16 (c))
)

// deathTiming is when in the stream a death benefit is paid.
type deathTiming string

const (
	deathMidMonth   deathTiming = "mid_month"          // half a month after the start of the month of death
	deathEndOfMonth deathTiming = "end_of_month"       // at the end of the month of death
	deathEndOfYear  deathTiming = "end_of_policy_year" // at the end of the policy year of death (curtate)
)

// LoadUSSNFL reads the nonforfeiture basis from YAML. Unknown or
// missing keys are errors; table paths are relative to the YAML file.
func LoadUSSNFL(path string) (*USSNFL, error) {
	var f snflFile
	yf, err := yamlx.Load(path, &f)
	if err != nil {
		return nil, err
	}
	var errs []error
	miss := func(k string, hint ...string) { errs = append(errs, yamlx.Missing(k, hint...)) }
	r := &USSNFL{SourceFile: path}
	r.SourceSHA256 = yf.SHA256
	if f.Label == nil || f.Label.Product == "" || f.Label.ValuationBasis == "" || f.Label.Regime == "" {
		miss("label", "product, valuation_basis, regulatory_regime")
	} else {
		r.label = projection.ReserveLabel{Product: f.Label.Product, ValuationBasis: f.Label.ValuationBasis, Regime: f.Label.Regime}
	}
	if f.FractionalAges == nil {
		miss("fractional_ages")
	} else if _, err := yamlx.Choice("fractional_ages", *f.FractionalAges, "udd"); err != nil {
		errs = append(errs, err)
	}
	if f.IncludeFaceGrowth == nil {
		miss("include_face_growth")
	} else {
		r.includeFaceGrowth = *f.IncludeFaceGrowth
	}
	if ea := f.ExpenseAllowance; ea == nil || ea.PctAverageAmount == nil || ea.PctNFPremium == nil || ea.NFPremiumCap == nil {
		miss("expense_allowance", "pct_of_average_amount, pct_of_nonforfeiture_premium, nonforfeiture_premium_cap_pct_of_amount")
	} else {
		r.pctAvgAmount, r.pctNFPremium, r.nfPremiumCap = *ea.PctAverageAmount, *ea.PctNFPremium, *ea.NFPremiumCap
		for _, c := range []struct {
			key string
			v   float64
		}{{"expense_allowance.pct_of_average_amount", r.pctAvgAmount},
			{"expense_allowance.pct_of_nonforfeiture_premium", r.pctNFPremium},
			{"expense_allowance.nonforfeiture_premium_cap_pct_of_amount", r.nfPremiumCap}} {
			if err := yamlx.NonNegative(c.key, c.v); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if f.CashFromMonth == nil {
		miss("cash_values_from_policy_month")
	} else {
		r.cashFromMonth = *f.CashFromMonth
		if err := yamlx.NonNegativeInt("cash_values_from_policy_month", r.cashFromMonth); err != nil {
			errs = append(errs, err)
		}
	}
	if f.IssueAgeAdjustment == nil {
		miss("issue_age_adjustment")
	} else {
		r.issueAgeAdjust = *f.IssueAgeAdjustment
	}
	if te := f.TermExemption; te == nil || te.MaxYears == nil || te.ExpiringBeforeAge == nil {
		miss("term_without_cash_values", "max_years, expiring_before_age")
	} else {
		r.termMaxYears, r.termBeforeAge = *te.MaxYears, *te.ExpiringBeforeAge
		if err := yamlx.NonNegativeInt("term_without_cash_values.max_years", r.termMaxYears); err != nil {
			errs = append(errs, err)
		}
		if err := yamlx.NonNegativeInt("term_without_cash_values.expiring_before_age", r.termBeforeAge); err != nil {
			errs = append(errs, err)
		}
	}
	r.deathTiming = deathMidMonth
	if f.DeathBenefitTiming != nil {
		if t, err := yamlx.Choice("death_benefit_timing", *f.DeathBenefitTiming, string(deathMidMonth), string(deathEndOfMonth), string(deathEndOfYear)); err != nil {
			errs = append(errs, err)
		} else {
			r.deathTiming = deathTiming(t)
		}
	}
	if f.PremiumAnnuity != nil {
		if v, err := yamlx.Choice("premium_annuity", *f.PremiumAnnuity, "modal", "annual"); err != nil {
			errs = append(errs, err)
		} else {
			r.annualAnnuity = v == "annual"
		}
	}
	if f.PremiumPattern != nil {
		if v, err := yamlx.Choice("premium_pattern", *f.PremiumPattern, "level", "uniform_percentage"); err != nil {
			errs = append(errs, err)
		} else {
			r.uniformPct = v == "uniform_percentage"
		}
	}
	if f.BenefitChange != nil {
		if _, err := yamlx.Choice("benefit_change", *f.BenefitChange, "allowance"); err != nil {
			errs = append(errs, err)
		} else {
			r.benefitAllowance = true
		}
	}
	if f.ExemptBelow != nil {
		if v := *f.ExemptBelow; v <= 0 || v >= 1 {
			errs = append(errs, fmt.Errorf("exempt_below_pct_of_amount = %v must be above 0 and below 1 (0.025 for 2.5%%)", v))
		} else {
			r.exemptBelow = v
		}
	}
	r.avgReading = avgFaceBeforeGrading
	if f.AverageAmount != nil {
		if v, err := yamlx.Choice("average_amount", *f.AverageAmount, avgFaceBeforeGrading, avgGradedAmounts, avgUniformAmount); err != nil {
			errs = append(errs, err)
		} else {
			r.avgReading = v
		}
	}
	if f.CapEndowment != nil {
		r.capEndowment = *f.CapEndowment
	}
	bands, berrs := loadBands("nonforfeiture_bands", path, f.Bands)
	r.bands = bands
	errs = append(errs, berrs...)
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

// Label identifies the product, basis and regime.
func (r *USSNFL) Label() projection.ReserveLabel { return r.label }

// TakesModifiedPremiums reports premium_pattern: uniform_percentage: the
// adjusted premiums are a uniform percentage of the contract premiums, so a
// modified (non-level) premium is valued, not refused
// (projection.ModifiedPremiumBasis).
func (r *USSNFL) TakesModifiedPremiums() bool { return r.uniformPct }

// IncludesFaceGrowth reports include_face_growth: whether the valuation
// stream takes the non-guaranteed face growth.
func (r *USSNFL) IncludesFaceGrowth() bool { return r.includeFaceGrowth }

// PolicyValues computes cash values (and extended term values) for one
// policy.
func (r *USSNFL) PolicyValues(mp *projection.ModelPoint, s *projection.NonforfeitureSchedule) error {
	b, err := findBand(r.bands, mp.IssueDate)
	if err != nil {
		return fmt.Errorf("%s: %w", mp.ID, err)
	}
	if b, err = policyBand(b, mp); err != nil {
		return fmt.Errorf("%s: nonforfeiture values: %w", mp.ID, err)
	}
	smp := mp // the policy the stream is built on
	if r.avgReading == avgUniformAmount && mp.Traditional.Graded {
		u := *mp // valued as if it paid the uniform amount (the face) throughout
		u.Traditional.Graded = false
		smp = &u
	}
	st, err := buildStream(smp, b, r.issueAgeAdjust, r.includeFaceGrowth, r.deathTiming)
	if err != nil {
		return fmt.Errorf("%s: nonforfeiture values: %w", mp.ID, err)
	}
	K := st.K
	after := s.AfterPremium()

	payYears := mp.PayYears
	if st.single {
		payYears = 1
	}
	var change *faceChange
	if mp.Traditional.FaceChangeYear > 0 && r.benefitAllowance { // a change in benefits (us_snfl_change.go); without the option, valued from issue
		if err := r.checkFaceChange(mp, st, payYears); err != nil {
			return err
		}
		if change, err = r.newFaceChange(mp, b, st, payYears); err != nil {
			return fmt.Errorf("%s: nonforfeiture values: %w", mp.ID, err)
		}
	}
	A := st.pvBenefits(K)
	an := st.premiumAnnuity(mp, payYears, r.annualAnnuity)
	if st.single {
		an = 1 // one payment at issue
	}
	avg := averageAmount(st)
	if r.avgReading == avgGradedAmounts {
		avg = averageDeathBenefit(st)
	}
	nlp := A / an
	E := r.pctAvgAmount*avg + r.pctNFPremium*math.Min(nlp, r.nfPremiumCap*avg)
	ap := (A + E) / an
	adj := adjusted{ap: ap}
	if r.uniformPct && !st.single {
		adj = uniformPercentage(mp, st, payYears, r.annualAnnuity, A+E)
		ap = adj.ap
	}
	s.AdjustedPremium, s.Rate, s.Table = ap, b.rate, b.tableName
	if s.WantETI {
		eti, err := newETIValues(mp, b, r.issueAgeAdjust, st)
		if err != nil {
			return fmt.Errorf("%s: nonforfeiture values: %w", mp.ID, err)
		}
		eti.capEndowment = r.capEndowment
		s.ETI = eti
	}
	if change != nil {
		r.writeChangeValues(mp, st, s, after, payYears, change)
		return nil
	}
	r.writeValues(mp, st, s, after, payYears, adj)
	if r.exemptBelow > 0 {
		if cv, pu := r.exemptionMaxima(mp, st, payYears, adj); cv <= r.exemptBelow && pu <= r.exemptBelow {
			clear(s.CashValue) // exempt: no nonforfeiture values
			clear(after)
		}
	}
	return nil
}

// exemptionMaxima are, over the policy anniversaries from issue to the end
// of the stream, the largest cash value as a share of the face then (cv),
// and the largest paid-up benefit it buys as a share of the face (pu): the
// cash value ÷ the PV of the future benefits (the paid-up NSP of the
// stream's own benefits, on the face then). exempt_below_pct_of_amount.
func (r *USSNFL) exemptionMaxima(mp *projection.ModelPoint, st *stream, payYears int, adj adjusted) (cv, pu float64) {
	pvb, pvp := st.endow+st.ropEndow, 0.0
	for k := st.K - 1; k >= 0; k-- {
		prem := 0.0
		if !st.single && k < payYears*12 && st.premiumIn(mp, k, r.annualAnnuity) {
			prem = adj.due(st, k, r.annualAnnuity)
		}
		pvb = st.q[k]*st.db[k]*st.vDeath[k%12] + (1-st.q[k])*st.v*pvb
		pvp = prem + (1-st.q[k])*st.v*pvp
		if k%12 != 0 || k < r.cashFromMonth || st.face[k] <= 0 {
			continue
		}
		v := math.Max(0, pvb-pvp)
		cv = math.Max(cv, v/st.face[k])
		if pvb > 0 {
			pu = math.Max(pu, v/pvb)
		}
	}
	return cv, pu
}

// averageAmount is the average face at the start of each of the first 10
// policy years, or of every policy year of cover if that is shorter.
func averageAmount(st *stream) float64 {
	avg, years := 0.0, 0
	for y := 0; y < 10 && 12*y < st.K; y++ {
		avg += st.face[12*y]
		years++
	}
	return avg / float64(years)
}

// averageDeathBenefit is the average death benefit (the graded amount) in
// the first month of each of the first 10 policy years, or of every policy
// year of cover if that is shorter (average_amount: graded_amounts).
func averageDeathBenefit(st *stream) float64 {
	avg, years := 0.0, 0
	for y := 0; y < 10 && 12*y < st.K; y++ {
		avg += st.db[12*y]
		years++
	}
	return avg / float64(years)
}

// adjusted is the adjusted premium a cash value recursion reads: ap a year,
// or with gross (premium_pattern: uniform_percentage) k × the contract
// premium due (gross[k], the year's on its anniversary with the annual
// premium annuity).
type adjusted struct {
	ap    float64 // a year; the first policy year's with gross
	k     float64
	gross []float64
}

// due is the adjusted premium paid at policy month k when one falls due:
// the installment in the policy's mode, or with annual the whole year's on
// the anniversary.
func (a adjusted) due(st *stream, k int, annual bool) float64 {
	switch {
	case a.gross != nil:
		return a.k * a.gross[k]
	case annual:
		return a.ap // the whole year's adjusted premium, on the anniversary
	}
	return a.ap / float64(st.perYear)
}

// year is the adjusted premium of the policy year containing month k (a
// modal payer on the annual premium annuity pays it in installments).
func (a adjusted) year(k int) float64 {
	if a.gross != nil {
		return a.k * a.gross[k-k%12]
	}
	return a.ap
}

// uniformPercentage is the adjusted premium as a uniform percentage of the
// contract premiums (premium_pattern: uniform_percentage): k = (A + E) ÷ the
// PV at issue of the gross premiums, each the premium due
// (ModelPoint.PremiumAt) in the policy's mode, or with annual the year's
// premiums on the anniversary a premium falls due; the adjusted premium due
// is k × the gross premium due. pv is A + E.
func uniformPercentage(mp *projection.ModelPoint, st *stream, payYears int, annual bool, pv float64) adjusted {
	a := adjusted{gross: make([]float64, st.K)}
	pvg, surv, disc := 0.0, 1.0, 1.0
	for k := 0; k < st.K && k < payYears*12; k++ {
		if st.premiumIn(mp, k, annual) {
			g := mp.PremiumAt(k, 0)
			if annual {
				g = 0
				for j := k; j < k+12 && j < payYears*12; j++ {
					g += mp.PremiumAt(j, 0)
				}
			}
			a.gross[k] = g
			pvg += surv * disc * g
		}
		surv *= 1 - st.q[k]
		disc *= st.v
	}
	if pvg > 0 {
		a.k = pv / pvg
	}
	for k := 0; k < 12 && k < st.K; k++ { // the first policy year's adjusted premiums
		a.ap += a.k * a.gross[k]
	}
	return a
}

// writeValues fills the schedule's cash values, before and just after the
// month's premium (after), by backward recursion on the stream st with the
// adjusted premium adj, then sets the values from the end of the stream
// (none, the face past the table's end, a maturity or return of premium).
func (r *USSNFL) writeValues(mp *projection.ModelPoint, st *stream, s *projection.NonforfeitureSchedule, after []float64, payYears int, adj adjusted) {
	K, dur0, n := st.K, mp.DurationMonths, len(s.CashValue)-1
	// Backward recursion for values at the start of each policy month
	// (before that month's premium), and just after it (pvb − pvp + the
	// month's adjusted premium installment).
	pvb, pvp := st.endow+st.ropEndow, 0.0                          // a maturity age's pure endowment at K, or a return of premium at expiry
	modalAnnual := r.annualAnnuity && !st.single && st.perYear > 1 // a modal payer on the annual premium annuity
	for k := K - 1; k >= 0; k-- {
		prem := 0.0
		if !st.single && k < payYears*12 && st.premiumIn(mp, k, r.annualAnnuity) {
			prem = adj.due(st, k, r.annualAnnuity)
		}
		vd := st.vDeath[k%12]
		pvb = st.q[k]*st.db[k]*vd + (1-st.q[k])*st.v*pvb
		pvp = prem + (1-st.q[k])*st.v*pvp
		if i := k - dur0; i >= 0 && i <= n {
			// pvp holds the anniversary's whole adjusted premium to its
			// month and none of it after. A modal payer on the annual
			// annuity pays it in installments: within the year, the part
			// not yet paid (unpaid × ap) is still to come, and its month's
			// installment is what is paid just after the start (paid).
			owed, paid := 0.0, prem
			if modalAnnual {
				ap := adj.year(k)
				owed, paid = st.unpaidShare(mp, k, payYears)*ap, st.installment(mp, k, payYears)*ap
			}
			cv, cvAfter := math.Max(0, pvb-pvp-owed), math.Max(0, pvb-pvp-owed+paid)
			if k < r.cashFromMonth {
				cv, cvAfter = 0, 0
			}
			s.CashValue[i], after[i] = cv, cvAfter
		}
	}
	exempt := r.termExempt(mp)
	for i := 0; i <= n; i++ {
		if dur0+i >= K || exempt {
			s.CashValue[i], after[i] = 0, 0
		}
		if dur0+i >= K && st.tableEnd && !exempt { // in force past the valuation table: a death is certain there, so the face
			s.CashValue[i] = st.faceAt(mp, dur0+i)
		}
		if dur0+i == K && st.endow > 0 { // at the maturity anniversary: the face, about to be paid
			s.CashValue[i] = st.endow
		}
		if dur0+i == K && st.ropEndow > 0 { // at the end of cover: the return of premium, about to be paid
			s.CashValue[i] = st.ropEndow
		}
		if dur0+i >= K { // no premium is due then
			after[i] = s.CashValue[i]
		}
	}
}

// termExempt reports whether the policy is term insurance that needs no cash
// values: level or decreasing cover (no face growth, ROP, grading or limit) of at
// most termMaxYears, ending before attained age termBeforeAge, for which
// uniform premiums are payable during the entire term (Model #808 §5):
// periodic premiums, one due on the cover's last mode date. Single-premium
// and limited-pay term are not exempt.
func (r *USSNFL) termExempt(mp *projection.ModelPoint) bool {
	cm := mp.CoverageMonths()
	if cm < 0 || mp.Traditional.Endowment != nil || mp.FaceIncreases() || mp.Traditional.ROP || mp.Traditional.Graded || mp.Traditional.Limit != nil {
		return false
	}
	if !mp.PeriodicPremiums() || !mp.PremiumDue(cm-mp.PremiumMode.MonthsBetweenPayments()) {
		return false
	}
	years := (cm + 11) / 12
	return years <= r.termMaxYears && mp.IssueAge+years < r.termBeforeAge
}

// ---- Tables, issue-date bands and the benefit stream on a valuation basis ----

// band is a valuation mortality table and interest rate for an issue-date range.
type band struct {
	issueDates
	table     *assumptions.SelectUltimateTable
	tableKey  string // the input naming table (its band's mortality), for a keyed table's error
	tableName string // the file's base name, for the policy summary
	rate      float64
	// etiTable is the extended term insurance mortality (eti_mortality);
	// nil uses table.
	etiTable *assumptions.SelectUltimateTable
	etiKey   string // the input naming etiTable
	// files are the table files the band read (TableFiles).
	files []string
	// formula is a nonforfeiture rate formula on a valuation rate table
	// (interest_rate: {formula: ..., valuation_rate: {table: ...}}): the
	// rate is the policy's (policyBand); nil otherwise (rate holds it).
	formula *nfFormula
}

// TableFiles are the valuation tables the basis read, each once, in band
// order: what a run records it read (internal/runner run_inputs.csv).
func (r *USSNFL) TableFiles() []string {
	var out []string
	for _, b := range r.bands {
		for _, f := range b.files {
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// bandSpec is the YAML form of a band.
type bandSpec struct {
	IssuedFrom   *string               `yaml:"issued_from"`
	IssuedTo     *string               `yaml:"issued_to"`
	Mortality    *assumptions.TableRef `yaml:"mortality"`
	InterestRate *nfRateSpec           `yaml:"interest_rate"`
	ETIMortality *assumptions.TableRef `yaml:"eti_mortality"` // optional: extended term insurance's table (e.g. 1980 CET); default mortality
}

// loadBands checks and loads issue-date bands; table paths are relative to cfgPath.
func loadBands(key, cfgPath string, specs []bandSpec) ([]band, []error) {
	var out []band
	var errs []error
	if len(specs) == 0 {
		return nil, []error{yamlx.Missing(key)}
	}
	tables := valuationTables{}
	for i, b := range specs {
		k := func(s string) string { return fmt.Sprintf("%s[%d].%s", key, i, s) }
		if b.IssuedFrom == nil || b.IssuedTo == nil || b.Mortality == nil || b.InterestRate == nil {
			for _, r := range []struct {
				key   string
				given bool
			}{{"issued_from", b.IssuedFrom != nil}, {"issued_to", b.IssuedTo != nil}, {"mortality", b.Mortality != nil}, {"interest_rate", b.InterestRate != nil}} {
				if !r.given {
					errs = append(errs, yamlx.Missing(k(r.key)))
				}
			}
			continue
		}
		var bd band
		var derrs []error
		bd.issueDates, derrs = parseIssueDates(k, *b.IssuedFrom, *b.IssuedTo)
		errs = append(errs, derrs...)
		if b.InterestRate.Plain != nil {
			if bd.rate = *b.InterestRate.Plain; bd.rate <= -1 || bd.rate > 0.2 {
				errs = append(errs, fmt.Errorf("%s = %v looks wrong", k("interest_rate"), bd.rate))
			}
		} else if f, err := b.InterestRate.formula(k("interest_rate"), cfgPath); err != nil {
			errs = append(errs, err)
		} else if f.val.kind == rateFixed {
			bd.rate = f.rateFor(f.valBP) // fixed at load
		} else {
			bd.formula = f // by issue year and guarantee duration, per policy
		}
		t, p, err := tables.load(cfgPath, *b.Mortality)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", k("mortality"), err))
			continue
		}
		bd.table, bd.tableName, bd.files, bd.tableKey = t, filepath.Base(p), []string{p}, k("mortality")
		if bd.formula != nil {
			bd.files = append(bd.files, bd.formula.val.table.file)
		}
		if b.ETIMortality != nil {
			te, pe, err := tables.load(cfgPath, *b.ETIMortality)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", k("eti_mortality"), err))
				continue
			}
			bd.etiTable, bd.files, bd.etiKey = te, append(bd.files, pe), k("eti_mortality")
		}
		for j, prev := range out {
			if bd.overlaps(prev.issueDates) {
				errs = append(errs, overlapErr(key, i, j))
			}
		}
		out = append(out, bd)
	}
	return out, errs
}

func findBand(bands []band, issue time.Time) (*band, error) {
	for i := range bands {
		if bands[i].covers(issue) {
			return &bands[i], nil
		}
	}
	return nil, noBandErr(issue)
}

// stream is one policy's monthly decrements and benefits on a valuation
// basis, from issue (policy month 0) to the end of cover or of the table,
// whichever is first.
type stream struct {
	K  int       // months from issue to the end of cover or of the table
	q  []float64 // monthly death probability (UDD)
	db []float64 // contractual death benefit per policy (face, grading, ROP)
	// face per policy (no grading or ROP): the full face pattern, or
	// the level face selected for the valuation basis.
	face []float64
	// growth is set when the stream takes the face pattern from issue
	// (include_face_growth, or a contractual schedule by policy year).
	growth bool
	v      float64 // monthly discount factor
	// vDeath[j] discounts a death benefit for a death in month j (0-11) of
	// the policy year from the start of that month to when it is paid
	// (death_benefit_timing): v^½, v, or v^(12−j) at the end of the year.
	vDeath  [12]float64
	perYear int  // premium payments a year
	single  bool // single pay (no future premiums after issue)
	// endow is the pure endowment per policy paid at K, the anniversary at
	// the maturity age (the full face in the month before it, as the
	// projection pays) or an endowment's term end (maturity_pct_of_face ×
	// that face); 0 without either.
	endow float64
	// ropEndow is a return of premium paid at expiry (rop_paid_on expiry):
	// the premiums paid accumulated to K, the end of cover, × rop_pct, a
	// pure endowment there that the face does not take; 0
	// without, or when the table ends first.
	ropEndow float64
	// tableEnd is set when K is the table's end (not the end of cover or a
	// maturity age): nobody survives to it.
	tableEnd bool
	// history is set when the benefits from the valuation month on read the
	// record's premiums paid (premiums_paid) in place of the schedule's
	// (paidHistory), so they can differ from those the issue-date net
	// premiums are calibrated to.
	history bool
}

// paidHistory is how a record's premiums paid before the projection start
// (premiums_paid) move the premiums a statutory stream's benefits read from
// the valuation month on, as the projection moves them (traditional.go's
// return of premium, limiteddeathbenefit.go's limitStep.start): shift is
// added to the premiums paid to date (premiums_paid less the premiums the
// schedule rebuilds); the return of premium's accumulation at the valuation
// month is scaled by scale (premiums_paid ÷ the rebuilt premiums), its
// month's premium too where it was paid before the start (first), or with
// none rebuilt set to premiums_paid (set). ok is false without
// premiums_paid.
type paidHistory struct {
	ok, set     bool
	at          int
	shift       float64
	scale       float64
	first, paid float64
}

// newPaidHistory is the record's premium history at the valuation month.
func newPaidHistory(mp *projection.ModelPoint) paidHistory {
	if mp.PremiumsPaid == nil {
		return paidHistory{}
	}
	rebuilt := 0.0
	for m := 0; m < mp.PaidMonths; m++ {
		rebuilt += mp.PremiumAt(m, 0)
	}
	h := paidHistory{ok: true, at: mp.DurationMonths, paid: *mp.PremiumsPaid, shift: *mp.PremiumsPaid - rebuilt, scale: 1, first: 1}
	if rebuilt > 0 {
		h.scale = *mp.PremiumsPaid / rebuilt
		if mp.PaidMonths > mp.DurationMonths {
			h.first = h.scale
		}
	} else {
		h.set = true
	}
	return h
}

// buildStream lays out the guaranteed benefit stream for a policy.
func buildStream(mp *projection.ModelPoint, b *band, issueAgeAdjust int, includeFaceGrowth bool, timing deathTiming) (*stream, error) {
	return buildStreamWithFace(mp, b, issueAgeAdjust, includeFaceGrowth, timing, false, false)
}

// buildStreamWithFace distinguishes the statutory current face from the SNFL
// issue face; with history, the benefits from the valuation month on read
// the record's premiums paid (paidHistory), as the statutory reserve's
// prospective benefits do; without, the schedule's from issue, as the SNFL
// cash values and the issue-date net premiums do.
func buildStreamWithFace(mp *projection.ModelPoint, b *band, issueAgeAdjust int, includeFaceGrowth bool, timing deathTiming, currentFace, history bool) (*stream, error) {
	if mp.IssueDate.IsZero() {
		return nil, errors.New("needs an issue date")
	}
	tbl, err := b.table.For(b.tableKey, mp.TableKey())
	if err != nil {
		return nil, err
	}
	x := mp.IssueAge + issueAgeAdjust
	if x > tbl.LastAge() {
		return nil, fmt.Errorf("issue age %d is beyond the valuation table", x)
	}
	s := &stream{K: (tbl.LastAge() + 1 - x) * 12, tableEnd: true}
	if cm := mp.CoverageMonths(); cm >= 0 && cm < s.K {
		s.K, s.tableEnd = cm, false // term: no benefits after cover ends
	}
	matures, maturityPct := false, 1.0
	if mm := mp.MaturityMonths(); mm > 0 && mm <= s.K {
		s.K, s.tableEnd, matures = mm, false, true // a maturity age: the face at its anniversary
	}
	pe := mp.Traditional.Endowment // an endowment: its maturity benefit at the end of the term
	if pe != nil && !matures && !s.tableEnd {
		matures, maturityPct = true, pe.MaturityPct
	}
	s.v = math.Pow(1+b.rate, -1.0/12)
	for j := range s.vDeath {
		switch timing {
		case deathEndOfMonth:
			s.vDeath[j] = s.v
		case deathEndOfYear:
			s.vDeath[j] = math.Pow(1+b.rate, -float64(12-j)/12)
		default:
			s.vDeath[j] = math.Sqrt(s.v)
		}
	}
	s.perYear = 12 / mp.PremiumMode.MonthsBetweenPayments()
	s.single = mp.PremiumMode == projection.Single || mp.PremiumMode == "" // single implies pay_years 1; a mode with pay_years 1 is refused at load

	ropGrowth := math.Pow(1+mp.Traditional.ROPInterest, 1.0/12)
	ropMid := math.Sqrt(ropGrowth)
	s.q = make([]float64, s.K)
	s.db = make([]float64, s.K)
	s.face = make([]float64, s.K)
	// A contractual schedule by policy year is always valued;
	// Without future growth, SNFL retains the issue face; statutory
	// reserves retain the face already in force at valuation.
	s.growth = includeFaceGrowth || hasSchedule(mp)
	if s.growth {
		mp.Faces(0, s.face)
	} else {
		face := mp.FaceAt(0)
		if currentFace {
			face = mp.Face
		}
		for k := range s.face {
			s.face[k] = face
		}
	}
	ropAcc := 0.0
	// A limited death benefit (projection's limiteddeathbenefit.go) reads
	// the premiums paid on schedule from issue, through month k, with no
	// interest: the cash values are contractual, so a record's actual
	// premiums paid do not enter them. With history, the benefits from the
	// valuation month on read them, as the projection pays them.
	limit := mp.Traditional.Limit != nil
	var h paidHistory
	if history && (limit || mp.Traditional.ROP) {
		h = newPaidHistory(mp)
		s.history = h.ok
	}
	paid := 0.0
	for k := 0; k < s.K; k++ {
		s.q[k] = uddQ(tbl.Qx(x, k/12+1), k%12) // at (issue age, policy year), as the experience tables are read
		later := h.ok && k >= h.at
		if limit {
			paid += mp.PremiumAt(k, 0)
			p := paid
			if later {
				p += h.shift
			}
			s.db[k] = mp.LimitedDeathBenefit(k, s.face[k], p)
			continue
		}
		ropAmount := 0.0
		if mp.Traditional.ROP {
			prem, first := mp.PremiumAt(k, 0), 1.0
			if h.ok && k == h.at {
				if h.set {
					ropAcc = h.paid
				} else {
					ropAcc *= h.scale
					first = h.first
				}
			}
			ropAcc *= ropGrowth
			ropAcc += first * prem
			ropAmount = ropAcc * ropMid
		}
		s.db[k] = mp.DeathBenefit(k/12+1, s.face[k], ropAmount)
		if pe != nil && pe.NoDeathBenefit {
			s.db[k] = 0 // a pure endowment
		}
	}
	if mp.ROPAtExpiry() && s.K == mp.CoverageMonths() {
		s.ropEndow = mp.ROPExpiryAmount(ropAcc * ropGrowth)
	}
	if matures {
		s.endow = maturityPct * s.face[s.K-1]
	}
	return s, nil
}

// hasSchedule reports whether the policy's face follows a contractual
// schedule by policy year (death_benefit.face_by_policy_year).
func hasSchedule(mp *projection.ModelPoint) bool {
	p := mp.Traditional.FacePattern
	return p != nil && len(p.ByPolicyYear) > 0
}

// faceAt is the stream's face at policy month k. At and after K, a growth
// pattern continues by its rule and a level stream retains its last face:
// current face for statutory reserves and issue face for SNFL.
func (s *stream) faceAt(mp *projection.ModelPoint, k int) float64 {
	switch {
	case k < s.K:
		return s.face[k]
	case s.growth:
		return mp.FaceAt(k)
	case s.K > 0:
		return s.face[s.K-1]
	default:
		return mp.FaceAt(0)
	}
}

// uddQ is the monthly rate in month j of a year of age with annual rate qa,
// under a uniform distribution of deaths (fractional_ages: udd).
func uddQ(qa float64, j int) float64 {
	if den := 1 - float64(j)*qa/12; den > 0 {
		return math.Min(1, (qa/12)/den)
	}
	return 1
}

// etiValues are a policy's extended term NSPs (projection.ETIValues) on a
// band's ETI mortality, at the stream's interest and death benefit timing,
// from cumulative sums: pv[k] = survival to policy month k × v^k, and c[k]
// the PV at issue of a unit death benefit in months [0, k) following the
// face pattern (in month j, the face then ÷ the face at the projection
// start: 1 on a level face).
type etiValues struct {
	end          int
	c, pv        []float64
	capEndowment bool // cap_pure_endowment_at_face (projection.PureEndowmentCap)
}

// CapsPureEndowment reports cap_pure_endowment_at_face: the engine caps the
// pure endowment extended term buys at the face and reports the value left
// unused.
func (e *etiValues) CapsPureEndowment() bool { return e.capEndowment }

// newETIValues builds the ETI values of the policy whose stream is st: to
// the end of cover, of the ETI table or the maturity age, whichever is
// first.
func newETIValues(mp *projection.ModelPoint, b *band, issueAgeAdjust int, st *stream) (*etiValues, error) {
	t, input := b.etiTable, b.etiKey
	if t == nil {
		t, input = b.table, b.tableKey
	}
	tbl, err := t.For(input, mp.TableKey())
	if err != nil {
		return nil, err
	}
	x := mp.IssueAge + issueAgeAdjust
	if x > tbl.LastAge() {
		return nil, fmt.Errorf("issue age %d is beyond the extended term table", x)
	}
	end := (tbl.LastAge() + 1 - x) * 12
	tableEnd := true // a valuation table ends with q = 1: nobody survives its end
	if cm := mp.CoverageMonths(); cm >= 0 && cm < end {
		end, tableEnd = cm, false
	}
	if mm := mp.MaturityMonths(); mm > 0 && mm < end {
		end, tableEnd = mm, false
	}
	e := &etiValues{end: end, c: make([]float64, end+1), pv: make([]float64, end+1)}
	// The face pattern per unit of the face at the projection start (the
	// ETI amount follows it), in pv's room until pv is filled: pv[k] is
	// written after w[k] is read.
	w := e.pv[:end]
	mp.Faces(0, w)
	for k := range w {
		if mp.Face > 0 {
			w[k] /= mp.Face
		} else {
			w[k] = 1
		}
	}
	surv, disc := 1.0, 1.0
	for k := 0; k < end; k++ {
		q := uddQ(tbl.Qx(x, k/12+1), k%12)
		wk := w[k]
		e.pv[k] = surv * disc
		e.c[k+1] = e.c[k] + surv*q*disc*st.vDeath[k%12]*wk
		surv *= 1 - q
		disc *= st.v
	}
	e.pv[end] = surv * disc
	if tableEnd {
		e.pv[end] = 0 // exactly, not the rounding UDD's last month leaves: a pure endowment there is worth nothing
	}
	return e, nil
}

func (e *etiValues) End() int { return e.end }

func (e *etiValues) TermNSP(k, n int) float64 {
	if k < 0 || n <= 0 || k >= e.end || e.pv[k] == 0 {
		return 0
	}
	return (e.c[min(k+n, e.end)] - e.c[k]) / e.pv[k]
}

func (e *etiValues) EndowmentNSP(k int) float64 {
	if k < 0 || k > e.end || e.pv[k] == 0 {
		return 0
	}
	return e.pv[e.end] / e.pv[k]
}

// premiumAnnuity is the PV at issue of 1 a year for n years: paid in the
// policy's mode, or with annual (premium_annuity: annual, the SNFL's
// annuity-due) as 1 on each anniversary a premium falls due.
func (s *stream) premiumAnnuity(mp *projection.ModelPoint, years int, annual bool) float64 {
	step := mp.PremiumMode.MonthsBetweenPayments()
	a, surv, disc := 0.0, 1.0, 1.0
	for k := 0; k < s.K && k < years*12; k++ {
		switch {
		case annual && k%12 == 0 && mp.PremiumDue(k):
			a += surv * disc
		case !annual && k%step == 0:
			a += surv * disc / float64(s.perYear)
		}
		surv *= 1 - s.q[k]
		disc *= s.v
	}
	return a
}

// premiumIn reports whether the adjusted premium falls due in policy
// month k: on the policy's due dates, or with annual on the anniversaries
// a premium falls due.
func (s *stream) premiumIn(mp *projection.ModelPoint, k int, annual bool) bool {
	if annual {
		return k%12 == 0 && mp.PremiumDue(k)
	}
	return mp.PremiumDue(k)
}

// unpaidShare is, for a modal payer on the annual premium annuity, the share
// of the adjusted premium of the policy year containing month k that its
// installments due from k to the year's end still owe (the modal fraction):
// 0 at an anniversary, whose premium the recursion holds whole, and in a
// year without a premium.
func (s *stream) unpaidShare(mp *projection.ModelPoint, k, payYears int) float64 {
	y0 := k - k%12
	if k == y0 || y0 >= payYears*12 || !s.premiumIn(mp, y0, true) {
		return 0
	}
	due := 0
	for d := k; d < y0+12; d++ {
		if mp.PremiumDue(d) {
			due++
		}
	}
	return float64(due) / float64(s.perYear)
}

// installment is the share of the year's adjusted premium paid at the start
// of month k by a modal payer on the annual premium annuity: 1/perYear on a
// due date of a year with a premium, else 0.
func (s *stream) installment(mp *projection.ModelPoint, k, payYears int) float64 {
	y0 := k - k%12
	if y0 >= payYears*12 || !s.premiumIn(mp, y0, true) || !mp.PremiumDue(k) {
		return 0
	}
	return 1 / float64(s.perYear)
}

// pvBenefits returns the PV at issue of death benefits in months [0, to).
func (s *stream) pvBenefits(to int) float64 {
	pv, surv, disc := 0.0, 1.0, 1.0
	for k := 0; k < s.K && k < to; k++ {
		pv += surv * s.q[k] * s.db[k] * disc * s.vDeath[k%12]
		surv *= 1 - s.q[k]
		disc *= s.v
	}
	if to >= s.K {
		pv += surv * disc * (s.endow + s.ropEndow)
	}
	return pv
}
