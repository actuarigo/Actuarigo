package projection

// Reinsurance: a cash flow overlay. Once a model point's gross projection
// and its reserves are done, applyReinsurance reads the gross columns and
// the reserves and writes one CededFlows per treaty on the line; it never
// writes a gross column. Per policy per month, with s the ceded share in the
// policy year (0 after recapture):
//
//	coinsurance and modco
//	  ceded premiums, death benefits, surrenders (with partial withdrawals
//	  and maturities), annuity payments, living rider claims (claim cost,
//	  waiver, accelerated CI: RiderFlows.Claims),
//	  annuitization benefits (AnnuitizationAV) = s × the gross column
//	                          (the death benefits hold the rider deaths and
//	                          the CI residual group's, the premiums the riders')
//	  allowances                          = allowance(policy year) × ceded premiums
//	  ceded reserve (start and end of month) = s × the gross reserve; on a line
//	                          whose reserve values its cash flows (pv_cash_flows),
//	                          s × the PV there of the gross flows ceded from then on
//	                          (benefits less premiums net of the allowance, at the
//	                          line's discount_rate and timings: cededFlowValues)
//	modco, in addition: the modco adjustment, paid by the reinsurer to the
//	cedant, which keeps the assets and the gross reserve,
//	  = ceded reserve EOM − ceded reserve BOM − ceded reserve BOM × ((1 + modco rate)^(1/12) − 1)
//	yrt: mortality only, no reserve credit, surrenders or allowances
//	  NAR per policy        = max(0, death benefit [− cash value | − account value | − max(0, reserve)]),
//	                          the death benefit (DeathBenefitBOM, before the month's premium and
//	                          withdrawal) and the deductions per policy at the start of the month; for a
//	                          participating policy on one scope: the death benefit with the
//	                          PUA face (attached bonus) and interim bonus, the cash value with
//	                          the PUA (attached bonus) cash value, the reserve less only the dividend
//	                          accumulations the method values; accumulations and terminal dividends in neither;
//	                          on a line whose reserve values the policy loans, the
//	                          reserve with the loan balance at the start of the month
//	                          added back (gross of the loan, as the death benefit is)
//	  retained              = 1 − the month's coinsurance and modco shares with applies_to_retained, else 1
//	  ceded NAR per policy  = s × retained × NAR                 (quota share; excess of retention, proportional)
//	                        = max(0, retained × NAR − R)         (excess of retention R, retention_basis constant;
//	                                                              the default with applies_to_retained beside
//	                                                              coinsurance or modco, or on a death benefit that
//	                                                              can differ from the face: deathBenefitLevel)
//	  ceded death benefits  = deaths × ceded NAR per policy (the base's deaths: neither the
//	                          accelerated CI claim nor the CI residual group's deaths are ceded)
//	  YRT premiums          = in force at the start of the month × (ceded NAR per policy × rate / 1,000
//	                          + per_policy_annual) / 12; the fee only in a month the treaty cedes
//	                          the policy some NAR (the amount its share applies to, retained × NAR or
//	                          the layer's, above narTolerance × the NAR), under either retention basis
//	  rate                  = the table's rate for the issue age (the sex's column of a
//	                          sex-distinct table) and policy year × scalar; an issue age
//	                          outside the table is an error (attained ages past it take
//	                          its last rate)
//
// Mortality is ceded at most once: in every month, a policy's coinsurance and
// modco shares plus its YRT shares of the NAR (the ceded NAR over the NAR,
// the YRT share in the detail) must add up to at most 1, an error naming the
// treaties otherwise (checkMortalityCeded). A YRT treaty that stacks on
// coinsurance takes applies_to_retained. No part of a policy is ceded twice:
// within each group of treaties (coinsurance and modco on the face, YRT on
// the NAR, YRT on the retained NAR), the shares ceding any band of the
// amount add up to at most 1 in every month (checkLayers, below).
//
// Expenses and commissions stay gross (the allowances reimburse them). An
// FDA's or FIA's annuitization benefits (the annuitizing contracts' account
// value, paid out to buy the payout) are ceded as surrenders are; YRT cedes
// nothing on them (no net amount at risk).
//
// Recapture (after a policy year, or at recapture_date: from the projection
// month containing it, every policy at once) ends the share at the end of
// the last ceded month L. Under coinsurance the reinsurer then pays the
// cedant the ceded reserve:
//
//	recapture payment (month L) = ceded reserve EOM(L) − fee
//	ceded reserve EOM(L)        = 0 (the reserve credit falls away against the payment)
//
// with fee = recapture_fee × the contracts in force at the end of month L
// (policiesInForce: every status, a payout annuity's certain-only and
// refund contracts included), or
// recapture_fee_pct_of_ceded_reserve × ceded reserve EOM(L). Under modco
// and YRT the cedant already holds the assets: the payment is −fee. A
// coinsurance or modco treaty settles a policy it shares in month L; a YRT
// treaty charges its fee on a policy it ceded some NAR in any projected
// month up to L (not only in L: its NAR may have run off below the
// retention), none on one it never ceded. Months before the valuation date
// are not known, so a policy ceded only before it pays no YRT fee.
//
// A treaty with effective cedes nothing before the projection month E
// containing the date (0 for the valuation date). In month E, for the
// policies in force at the date (a new issue in month E or later is ceded
// from issue with no settlement):
//
//	initial premium (paid, coinsurance only) = s × the gross reserve at the start of month E
//	ceded reserve BOM(E)                     = 0 (coinsurance; the reserve credit then starts)
//	ceding commission (received)             = initial_ceding_commission × the contracts in force at the start of month E,
//	                                           or initial_ceding_commission_pct_of_ceded_reserve × s × the gross reserve there
//
// (the gross reserve there being, on a line whose reserve values its cash
// flows, the ceded reserve's PV of the gross flows ceded).
//
// Policy loans are not shared with the reinsurer: the cedant keeps the loan
// balance and its interest, the reinsurer pays its share of the benefits
// gross of the loan, and the YRT net amount at risk is gross of it.
//
// Each ceded column pays at the τ of its gross column in Timing; the modco
// adjustment, a reserve roll-forward item, and the recapture payment are
// discounted with DiscountEOM (the end of their month), the initial premium
// and the ceding commission with DiscountBOM (its start).
//
// Gross reserves are unchanged: the reserve method (ValueNetOutgo) reads
// gross flows only.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// TreatyCoverage holds the quantities that cannot be read from ceded
// payments. Premium and annuity units already have their own columns.
type TreatyCoverage struct {
	DeathBenefit, AccountValue, Policies []float64
}

var treatyCoverageCols = colSet[TreatyCoverage]{
	{"DeathBenefit", func(c *TreatyCoverage) *[]float64 { return &c.DeathBenefit }, nil},
	{"AccountValue", func(c *TreatyCoverage) *[]float64 { return &c.AccountValue }, nil},
	{"Policies", func(c *TreatyCoverage) *[]float64 { return &c.Policies }, nil},
}

// Apply the policy's actual monthly share before grouping. A lifetime
// recovery ratio would spread service outside the contractual dates.
func (e *Engine) addTreatyCoverage(a *Aggregate, cf *CashFlows, mp *ModelPoint) error {
	for k := range cf.Ceded {
		c := &cf.Ceded[k]
		tr := e.treaties.Treaties[k]
		if !c.IsCoinsurance() || (tr.Effective == nil && tr.RecaptureDate.IsZero()) {
			continue
		}
		ta := a.treaty(c.Name, c.Form)
		u := orNew(&ta.DatedCoverage, a.Len(), treatyCoverageCols)
		for t, share := range c.Share {
			u.Policies[t] += share * cf.InForce[t]
			if a.AV != nil {
				u.AccountValue[t] += share * cf.AccountValueBOM[t]
			}
		}
		if err := e.addDeathCover(u.DeathBenefit, cf, mp, c.Share); err != nil {
			return err
		}
	}
	return nil
}

// CededFlows are one treaty's ceded flows for a model point, one value per
// projection month. Share is the ceded share per policy in the month; NAR
// is the ceded net amount at risk of the policies in force at the start of
// the month (YRT); ReserveBOM and ReserveEOM the ceded reserve (coinsurance
// and modco). Surrenders include PartialWithdrawals and Maturities, as the
// gross Surrenders do.
type CededFlows struct {
	Name string
	Form reinsurance.Form

	Share              []float64
	Premiums           []float64
	Allowances         []float64
	DeathBenefits      []float64
	Surrenders         []float64
	PartialWithdrawals []float64
	AnnuityPayments    []float64
	Annuitizations     []float64 // ceded annuitization benefits (coinsurance and modco)
	Maturities         []float64
	RiderClaims        []float64 // ceded living rider claims (coinsurance and modco)
	NAR                []float64
	// AmountAtRisk is a YRT treaty's net amount at risk before any share,
	// on its basis (fullNAR, for the policies in force at the start of the
	// month): what its ceded NAR is a part of. No output writes it; IFRS
	// 17's held coverage units read the ceded NAR over it.
	AmountAtRisk    []float64
	YRTPremiums     []float64
	ReserveBOM      []float64
	ReserveEOM      []float64
	ModcoAdjustment []float64 // paid by the reinsurer to the cedant
	// Settlements, received by the cedant (InitialPremium is paid): at a
	// recapture, and at the treaty's effective date.
	RecapturePayment []float64
	InitialPremium   []float64
	CedingCommission []float64
	// SettlesRecapture and Inception report whether the treaty can have
	// recapture payments (Treaty.SettlesRecapture) and settlements at
	// inception (Treaty.Effective), for the outputs' optional columns.
	SettlesRecapture, Inception bool
	// recapturedAtStart reports that the policy was ceded at the valuation
	// date and recaptured from month 0 (coinsurance and modco): its
	// RecapturePayment[0] replaces the opening reserve credit and so
	// settles at the start of month 0, as an inception does, not at its end.
	recapturedAtStart bool
	// closesBefore is how many closes, counted from the valuation date's,
	// come before the treaty is in force (Engine.closesBefore): 0 for one in
	// force at the valuation date. InForceAtEnd reads it.
	closesBefore int
	// OpeningYRTCredit is a YRT treaty's credit against the reserve at the
	// valuation date, for the policies in force then, written by a reserve
	// basis that takes one (ReserveCreditBasis: us_stat's legacy formula
	// reserves, a one year term reserve on the ceded net amount at risk,
	// OT2a); 0 otherwise, reset by the overlay for each policy. No output
	// writes it; the reporting layer's US stat legacy chapter reads it
	// (Aggregate.OpeningYRTCredit). A VM-20 NPR band's credit is in
	// CashFlows.NPR instead.
	OpeningYRTCredit float64
	// YRTReserveCreditEOM is the monthly counterpart, kept separate
	// from the ceded reserves of coinsurance and modified coinsurance.
	YRTReserveCreditEOM []float64
	// NAREnd is a YRT treaty's ceded net amount at risk per policy in force
	// at the end of the last projected month (endNAR), the month-end
	// exposure no later month's NAR gives; 0 for other forms. The month-end
	// reserve credit of every earlier month reads the next month's NAR.
	NAREnd          float64
	LegacyYRTValued bool

	fullSurrenders []float64 // the ceded part of CashFlows.fullSurrenders

	// PV is the treaty's present values for the policy
	// (cededPresentValues, VB01_13a).
	PV TreatyPVs
}

// cededCols are CededFlows' monthly columns.
var cededCols = colSet[CededFlows]{
	{"Share", func(c *CededFlows) *[]float64 { return &c.Share }, nil},
	{"Premiums", func(c *CededFlows) *[]float64 { return &c.Premiums }, nil},
	{"Allowances", func(c *CededFlows) *[]float64 { return &c.Allowances }, nil},
	{"DeathBenefits", func(c *CededFlows) *[]float64 { return &c.DeathBenefits }, nil},
	{"Surrenders", func(c *CededFlows) *[]float64 { return &c.Surrenders }, nil},
	{"PartialWithdrawals", func(c *CededFlows) *[]float64 { return &c.PartialWithdrawals }, nil},
	{"AnnuityPayments", func(c *CededFlows) *[]float64 { return &c.AnnuityPayments }, nil},
	{"Annuitizations", func(c *CededFlows) *[]float64 { return &c.Annuitizations }, nil},
	{"Maturities", func(c *CededFlows) *[]float64 { return &c.Maturities }, nil},
	{"RiderClaims", func(c *CededFlows) *[]float64 { return &c.RiderClaims }, nil},
	{"NAR", func(c *CededFlows) *[]float64 { return &c.NAR }, nil},
	{"AmountAtRisk", func(c *CededFlows) *[]float64 { return &c.AmountAtRisk }, nil},
	{"YRTPremiums", func(c *CededFlows) *[]float64 { return &c.YRTPremiums }, nil},
	{"YRTReserveCreditEOM", func(c *CededFlows) *[]float64 { return &c.YRTReserveCreditEOM }, nil},
	{"ReserveBOM", func(c *CededFlows) *[]float64 { return &c.ReserveBOM }, nil},
	{"ReserveEOM", func(c *CededFlows) *[]float64 { return &c.ReserveEOM }, nil},
	{"ModcoAdjustment", func(c *CededFlows) *[]float64 { return &c.ModcoAdjustment }, nil},
	{"RecapturePayment", func(c *CededFlows) *[]float64 { return &c.RecapturePayment }, nil},
	{"InitialPremium", func(c *CededFlows) *[]float64 { return &c.InitialPremium }, nil},
	{"CedingCommission", func(c *CededFlows) *[]float64 { return &c.CedingCommission }, nil},
	{"fullSurrenders", func(c *CededFlows) *[]float64 { return &c.fullSurrenders }, nil},
}

func newCededFlows(t *reinsurance.Treaty, n int) CededFlows {
	c := CededFlows{Name: t.Name, Form: t.Form, SettlesRecapture: t.SettlesRecapture(), Inception: t.Effective != nil}
	cededCols.alloc(&c, n)
	return c
}

func (c *CededFlows) clone() CededFlows {
	out := CededFlows{Name: c.Name, Form: c.Form, SettlesRecapture: c.SettlesRecapture, Inception: c.Inception, recapturedAtStart: c.recapturedAtStart, closesBefore: c.closesBefore, OpeningYRTCredit: c.OpeningYRTCredit, LegacyYRTValued: c.LegacyYRTValued, PV: c.PV}
	cededCols.clone(&out, c)
	return out
}

// InForceAtEnd reports whether the treaty has taken effect by the end of
// month t, −1 for the valuation date. A month-end reserve credit measured
// on the next month's NAR reads it: a treaty effective in that next month
// cedes then, and is not in force at the month-end.
func (c *CededFlows) InForceAtEnd(t int) bool { return t+1 >= c.closesBefore }

// IsCoinsurance reports whether the treaty is coinsurance (its ceded
// reserve, ReserveEOM, leaves the cedant); IsYRT whether it is YRT
// (mortality only, on the NAR). A modco treaty is neither: the cedant keeps
// the reserve.
func (c *CededFlows) IsCoinsurance() bool { return c.Form == reinsurance.Coinsurance }

// IsYRT reports whether the treaty is yearly renewable term.
func (c *CededFlows) IsYRT() bool { return c.Form == reinsurance.YRT }

// CededBenefits is month t's ceded benefits (recoveries): death benefits,
// surrenders, annuity payments, annuitization benefits and living rider
// claims.
func (c *CededFlows) CededBenefits(t int) float64 {
	return c.DeathBenefits[t] + c.Surrenders[t] + c.AnnuityPayments[t] + c.Annuitizations[t] + c.RiderClaims[t]
}

// NetEffect is month t's effect of the treaty on the cedant's net cash
// flow: recoveries, allowances, the modco adjustment and the settlements
// received, less the ceded and YRT premiums and the initial premium paid.
func (c *CededFlows) NetEffect(t int) float64 {
	return -c.Premiums[t] + c.Allowances[t] + c.CededBenefits(t) - c.YRTPremiums[t] + c.ModcoAdjustment[t] + c.Settlement(t)
}

// Settlement is month t's settlements received: the recapture payment and
// the ceding commission, less the initial premium.
func (c *CededFlows) Settlement(t int) float64 {
	return c.RecapturePayment[t] + c.CedingCommission[t] - c.InitialPremium[t]
}

// CheckTreaties checks a line's treaties against its product type: every
// treaty form must be one the product takes (CheckReinsurance), and an
// excess of retention needs a face that is the death benefit (not an
// account value product). The YRT treaties' NAR bases are CheckTreatySet's.
// A treaty of a deal file (deal:) that the product can't take (its form,
// a retention or a layer limit) is said of the deal: the deal can't cover
// the product.
func CheckTreaties(product string, ts *reinsurance.Treaties) error {
	var errs []error
	for _, t := range ts.Treaties {
		if err := CheckReinsurance(product, string(t.Form)); err != nil {
			if t.Deal != "" && checkProductType(product) == nil {
				errs = append(errs, fmt.Errorf("deal %s (%s) can't cover %s: its treaty %s is %s, which %s doesn't take", t.Deal, t.File, product, t.Name, formWord(t.Form), product))
			} else {
				errs = append(errs, fmt.Errorf("treaty %s: %w", t.Name, err))
			}
			continue
		}
		if t.ExcessOfRetention != nil && !productTakesExcessOfRetention(product) && productTakesAccountValue(product) {
			if t.Deal != "" {
				errs = append(errs, fmt.Errorf("deal %s (%s) can't cover %s: its treaty %s has an excess_of_retention, which %s doesn't take (it has no face to hold a retention on); give a quota_share", t.Deal, t.File, product, t.Name, product))
			} else {
				errs = append(errs, fmt.Errorf("treaty %s: product %s has no face to hold a retention on (its death benefit is the account value), so excess_of_retention is not supported; give a quota_share", t.Name, product))
			}
		}
		if t.LayerLimit != nil && !productTakesExcessOfRetention(product) && productTakesAccountValue(product) {
			if t.Deal != "" {
				errs = append(errs, fmt.Errorf("deal %s (%s) can't cover %s: its treaty %s has a layer_limit, which %s doesn't take (it has no face to hold a layer on); give a quota_share", t.Deal, t.File, product, t.Name, product))
			} else {
				errs = append(errs, fmt.Errorf("treaty %s: product %s has no face to hold a layer on (its death benefit is the account value), so layer_limit is not supported; give a quota_share", t.Name, product))
			}
		}
	}
	return errors.Join(errs...)
}

// formWord is a treaty form as a message names it.
func formWord(f reinsurance.Form) string {
	if f == reinsurance.YRT {
		return "YRT"
	}
	return string(f)
}

// CheckTreatyScenarios checks every modco rate that reads a tenor has
// interest rate scenarios to read, with that tenor: the basis' blocks'
// (Basis.InterestScenarios), else the projection's
// (Basis.ProjectionInterestRates), on any product. A line reading them
// (Engine.UsesScenarios) depends on the scenario run.
func CheckTreatyScenarios(ts *reinsurance.Treaties, b *assumptions.Basis) error {
	rates, _ := b.InterestScenarios()
	if rates == nil {
		rates = b.ProjectionInterestRates
	}
	var errs []error
	for _, t := range ts.Treaties {
		if t.Form != reinsurance.Modco || !t.ModcoRate.ReadsScenario() {
			continue
		}
		if rates == nil {
			errs = append(errs, fmt.Errorf("%s: treaty %s: modco_rate reads tenor %s, but the line reads no interest rate scenarios: name the file as projection.scenarios.interest", ts.SourceFile, t.Name, t.ModcoRate.Tenor))
		} else if _, err := scenarios.TenorIndex(rates.Tenors, t.ModcoRate.Tenor); err != nil {
			errs = append(errs, fmt.Errorf("%s: treaty %s: modco_rate: tenor %s is not in %s", ts.SourceFile, t.Name, t.ModcoRate.Tenor, rates.LayoutFile))
		}
	}
	return errors.Join(errs...)
}

// CheckTreatyReserves checks a line with a coinsurance or modco treaty
// holds reserves: their ceded reserve (the coinsurance reserve credit, and
// the reserve the modco adjustment rolls forward) is a share of the gross
// reserve, so without a reserve basis it would be 0 and modco would give
// coinsurance cash flows with no reserve movement. YRT needs none, unless
// its net amount at risk is the death benefit less the reserve.
func CheckTreatyReserves(ts *reinsurance.Treaties, hasReserves bool) error {
	if hasReserves || ts == nil {
		return nil
	}
	var errs []error
	for _, t := range ts.Treaties {
		if t.Ceding() {
			errs = append(errs, fmt.Errorf("%s: treaty %s: %s cedes a share of the gross reserve, but the line holds no reserves; give the product a reserve method (reserve_method)", ts.SourceFile, t.Name, t.Form))
		} else if t.NARBasis == reinsurance.NARLessReserve {
			errs = append(errs, fmt.Errorf("%s: treaty %s: nar_basis %s reads the reserve, but the line holds no reserves; give the product a reserve method (reserve_method)", ts.SourceFile, t.Name, t.NARBasis))
		}
	}
	return errors.Join(errs...)
}

// TreatiesReadReserve reports whether a line's treaties read its reserve
// (a coinsurance or modco treaty's ceded reserve, or a YRT net amount at
// risk less the reserve): what CheckTreatyReserves needs a reserve for. A
// valuation reads the product's reserve method for these only.
func TreatiesReadReserve(ts *reinsurance.Treaties) bool {
	return CheckTreatyReserves(ts, false) != nil
}

// CheckTreatyDividends refuses coinsurance and modco on a line paying a
// dividend scale (dividends, method scale, whatever the dividend options):
// the overlay cedes the death benefits and surrenders the dividends buy and
// a share of the reserve that holds the accumulations, but not the
// dividends themselves, so the reserve credit and the recoveries would be
// inconsistent. YRT, on the net amount at risk only, stays allowed, and so
// do attached reversionary bonus lines, whose bonuses are sum assured
// ceded with the death benefit. Bonuses paid in cash are refused too.
func CheckTreatyDividends(ts *reinsurance.Treaties, b *assumptions.Basis) error {
	if b == nil || b.Dividends == nil || (b.Dividends.Method != assumptions.DividendMethodScale && (b.Dividends.Bonus == nil || !b.Dividends.Bonus.Cash)) {
		return nil
	}
	var errs []error
	for _, t := range ts.Treaties {
		if t.Ceding() {
			errs = append(errs, fmt.Errorf("treaty %s: coinsurance and modco do not yet cede policyholder dividends or bonuses paid in cash; the reserve credit and recoveries would be inconsistent. Use YRT, or model the line gross", t.Name))
		}
	}
	return errors.Join(errs...)
}

// SetTreaties turns on reinsurance for the run: the line's treaties, checked
// against its product, as a set (CheckTreatySet) and by their bands
// (reinsurance.Treaties.CheckBands). A modco rate that reads a tenor reads the basis'
// interest rate scenarios, so the basis must name a scenario file. Like the
// other setters, call it before Run, and after SetReserveBasis: a
// coinsurance or modco treaty needs the reserve basis (CheckTreatyReserves).
// SetScenario after it rereads the modco rates.
func (e *Engine) SetTreaties(ts *reinsurance.Treaties) error {
	if ts == nil {
		e.treaties, e.modcoMonthly = nil, nil
		return nil
	}
	if err := CheckTreaties(e.cfg.Product, ts); err != nil {
		return fmt.Errorf("%s: %w", ts.SourceFile, err)
	}
	// The treaty set's rules and bands, before any policy, every error
	// together (the runner checks them when the lines load, with the
	// line's name).
	if err := errors.Join(CheckTreatySet("", e.cfg.Product, ts), ts.CheckBands("")); err != nil {
		return fmt.Errorf("%s: %w", ts.SourceFile, err)
	}
	if err := CheckTreatyScenarios(ts, e.basis); err != nil {
		return err
	}
	if err := CheckTreatyReserves(ts, e.reserves != nil); err != nil {
		return err
	}
	if err := CheckTreatyDividends(ts, e.basis); err != nil {
		return err
	}
	return e.useTreaties(ts)
}

// useTreaties sets the checked treaties on the engine: their months and
// modco rates.
func (e *Engine) useTreaties(ts *reinsurance.Treaties) error {
	months, err := e.treatyMonthsFor(ts)
	if err != nil {
		return fmt.Errorf("%s: %w", ts.SourceFile, err)
	}
	e.treaties, e.treatyMonths, e.attrs = ts, months, nil
	e.scopeByIssueDate = slices.ContainsFunc(ts.Treaties, (*reinsurance.Treaty).ScopeReadsIssueDate)
	return e.setModcoRates()
}

// scopeCovers reports whether treaty k's applies_to takes the policy, by
// its issue date (reinsurance.Treaty.CoversIssued, the one rule the band
// checks and the IFRS 17 held groups read too). A record with no issue
// date is taken as issued on the first day of its issue month.
func (e *Engine) scopeCovers(pt *PolicyTreaty, mp *ModelPoint) bool {
	return pt.CoversIssued(e.issueDateOf(mp), mp.NewIssue)
}

// issueDateOf is the policy's issue date: the record's, or for a record
// with none, the first day of the projection month −DurationMonths.
func (e *Engine) issueDateOf(mp *ModelPoint) time.Time {
	if !e.hasDates {
		return mp.IssueDate
	}
	return issuedFrom(mp.IssueDate, mp.DurationMonths, e.calStart, e.monthOffset)
}

// issuedFrom is issueDateOf on a calendar of months from start, the
// record's DurationMonths counted from month offset.
func issuedFrom(issue time.Time, durationMonths int, start time.Time, offset int) time.Time {
	if !issue.IsZero() {
		return issue
	}
	return AddMonths(start, offset-durationMonths)
}

// CedesInforce gives whether treaty t cedes a record of the in-force file
// at valuation, by the projection's own rule: its applies_to on the
// record's issue date (CoversIssued) and its applies_to_treaty_field. A
// treaty already recaptured or not yet effective still counts its records.
func CedesInforce(t *reinsurance.Treaty, valuation time.Time) func(mp *ModelPoint) bool {
	issued := InforceIssued(valuation)
	return func(mp *ModelPoint) bool {
		return t.TakesTreatyField(mp.Treaty) && t.CoversIssued(issued(mp.IssueDate, mp.DurationMonths), false)
	}
}

// InforceIssued gives the issue date an applies_to reads for a record of the
// in-force file (issueDateOf), from its IssueDate and DurationMonths: the
// record's, or for a record with none the
// first day of the month its duration at valuation gives. With no valuation
// date a record with none has none.
func InforceIssued(valuation time.Time) func(issue time.Time, durationMonths int) time.Time {
	start := Config{ValuationDate: valuation}.ProjectionStart()
	return func(issue time.Time, durationMonths int) time.Time {
		if valuation.IsZero() {
			return issue
		}
		return issuedFrom(issue, durationMonths, start, 0)
	}
}

// monthsOf is treaty k's months: always in force with no recapture date
// when the line's treaties have no dates.
func (e *Engine) monthsOf(k int) reinsurance.Months {
	if e.treatyMonths == nil {
		return reinsurance.Months{Effective: reinsurance.NoEffective, Recapture: reinsurance.NoRecaptureDate}
	}
	return e.treatyMonths[k]
}

// closesBefore is how many closes, counted from the valuation date's, come
// before treaty k is in force: with its effective date in month m, those at
// the valuation date and the ends of months 0..m−1. A treaty effective on
// the valuation date is in force at that close, though it too cedes from
// month 0; one effective later in month 0 is not.
func (e *Engine) closesBefore(k int) int {
	m := e.monthsOf(k).Effective
	if m < 0 || m == 0 && !e.treaties.Treaties[k].Effective.Date.After(e.cfg.ValuationDate) {
		return 0
	}
	return m + 1
}

// recaptured reports whether a policy's treaty pt is recaptured in month
// t: from its recapture_date's month, or after its recapture policy year.
func recaptured(m reinsurance.Months, pt *PolicyTreaty, policyYear []int, t int) bool {
	return t >= m.Recapture || afterRecaptureYear(pt, policyYear, t)
}

func afterRecaptureYear(pt *PolicyTreaty, policyYear []int, t int) bool {
	return pt.RecaptureAfterPolicyYear > 0 && policyYear[t] > pt.RecaptureAfterPolicyYear
}

// cedes reports whether a policy's treaty pt, of months m, cedes it in month
// t: the treaty covers the policy (not Excluded), its dates have it ceding
// (reinsurance.Months.Cedes) and it is not past its recapture policy year.
// The one rule for the ceded flows (applyReinsurance) and the layer check
// (cedingMonths).
func cedes(m reinsurance.Months, pt *PolicyTreaty, policyYear []int, t int) bool {
	return !pt.Excluded && m.Cedes(t) && !afterRecaptureYear(pt, policyYear, t)
}

// treatyMonthsFor resolves each treaty's effective and recapture dates to
// projection months (reinsurance.Calendar.Months), and refuses dates that
// cannot be. Months hold for a standalone projection and a reporting close
// alike.
func (e *Engine) treatyMonthsFor(ts *reinsurance.Treaties) ([]reinsurance.Months, error) {
	out := make([]reinsurance.Months, len(ts.Treaties))
	var errs []error
	c := &reinsurance.Calendar{Valuation: e.cfg.ValuationDate, Starts: e.periodStart, End: e.monthStart(e.n)}
	val := e.cfg.ValuationDate.Format(yamlx.DateLayout)
	for i, t := range ts.Treaties {
		out[i] = reinsurance.Months{Effective: reinsurance.NoEffective, Recapture: reinsurance.NoRecaptureDate}
		ef := t.Effective
		if ef == nil && t.RecaptureDate.IsZero() {
			continue
		}
		if !e.hasDates {
			errs = append(errs, fmt.Errorf("treaty %s: effective and recapture_date need the projection's valuation date", t.Name))
			continue
		}
		out[i] = c.Months(t)
		if ef == nil || t.RecaptureDate.IsZero() {
			continue
		}
		switch atValuation := ef.ValuationDate || ef.Date.Equal(e.cfg.ValuationDate); {
		case atValuation && !t.RecaptureDate.After(e.cfg.ValuationDate) && !ts.AtClose:
			errs = append(errs, fmt.Errorf("treaty %s takes effect on the valuation date %s, but its recapture date %s is not after it", t.Name, val, t.RecaptureDate.Format(yamlx.DateLayout)))
		case !atValuation && ef.Date.After(e.cfg.ValuationDate) && out[i].Effective != e.n && out[i].Effective == out[i].Recapture:
			errs = append(errs, fmt.Errorf("treaty %s takes effect %s and is recaptured %s, in the same projection month: monthly, it would never cede", t.Name, ef.String(), t.RecaptureDate.Format(yamlx.DateLayout)))
		}
	}
	return out, errors.Join(errs...)
}

// Attributes are the in-force attributes the line's basis and treaties
// use: rules on them, and values read from them (from_inforce).
func (e *Engine) Attributes() assumptions.Attributes {
	if e.attrs == nil {
		a := assumptions.AttributeUsesOf(e.basis)
		if e.treaties != nil {
			a = a.Join(assumptions.AttributeUsesOf(e.treaties))
		}
		e.attrs = &a
	}
	return *e.attrs
}

// Treaties returns the line's treaties, or nil.
func (e *Engine) Treaties() *reinsurance.Treaties { return e.treaties }

// TreatyWarnings lists what the run should be told about the line's
// treaties: the file's (reinsurance.Treaties.Warnings); on a line whose
// death benefit can differ from the face (a product whose death benefit
// varies, a basis giving the faces a pattern, death_benefit, or
// variableFace: the in-force layout maps face_growth, graded or rop), a YRT
// excess of retention held proportional (reinsurance.Treaties.
// FaceWarnings); and a YRT net amount at risk less the reserve on a line
// that splits its cells (extended term, riders), whose
// reserve per policy is the cell's over the base policies in force; and a
// recapture fee with no recapture (reinsurance.Treaties.FeeWarnings).
func (e *Engine) TreatyWarnings(variableFace bool) []string {
	if e.treaties == nil {
		return nil
	}
	out := append(slices.Clone(e.treaties.Warnings), e.treaties.FeeWarnings()...)
	if variableFace || productDeathBenefitVaries(e.cfg.Product) || len(e.basis.DeathBenefit.Values()) > 0 {
		out = append(out, e.treaties.FaceWarnings()...)
	}
	positive := func(x float64) bool { return x > 0 }
	if slices.ContainsFunc(e.basis.ETIElection.Values(), positive) || len(e.basis.Riders) > 0 {
		for _, t := range e.treaties.Treaties {
			if t.Form == reinsurance.YRT && t.NARBasis == reinsurance.NARLessReserve {
				out = append(out, fmt.Sprintf("treaty %s: nar_basis %s divides the cell's whole reserve (extended term and rider claimants included) "+
					"over the base policies in force, so the net amount at risk is understated where they are in force", t.Name, t.NARBasis))
			}
		}
	}
	return out
}

// setModcoRates works out each modco treaty's monthly effective rate by
// projection month, on the scenario the run reads.
func (e *Engine) setModcoRates() error {
	if e.treaties == nil {
		return nil
	}
	rates, _ := e.interestScenarios()
	e.modcoMonthly = make([][]float64, len(e.treaties.Treaties))
	for i, t := range e.treaties.Treaties {
		if t.Form != reinsurance.Modco {
			continue
		}
		path, err := t.ModcoRate.Path(rates, e.Scenario(), e.n)
		if err != nil {
			return fmt.Errorf("treaty %s: modco_rate: %w", t.Name, err)
		}
		for k, r := range path {
			path[k] = math.Pow(1+r, 1.0/12) - 1
		}
		e.modcoMonthly[i] = path
	}
	return nil
}

// reinsure resolves the line's treaties for a model point, applies them to
// its gross flows and reserves, and adds the ceded PVs and shares to its
// summary.
func (e *Engine) reinsure(sum *Summary, cf *CashFlows) error {
	mp := &sum.ModelPoint
	pts, err := e.treaties.For(e.policyOf(mp), mp.RetentionFace(), e.deathBenefitLevel(mp), mp.Treaty)
	if err != nil {
		return fmt.Errorf("%s: reinsurance: %w", mp.ID, err)
	}
	for k := range pts {
		if !e.scopeCovers(&pts[k], mp) { // applies_to: in force only, or new business only
			pts[k].Share, pts[k].Excluded = 0, true
		}
	}
	if len(cf.Ceded) != len(pts) {
		return fmt.Errorf("%s: reinsurance: the cash flow buffer has %d treaties, the line %d (use the engine's NewCashFlows)", mp.ID, len(cf.Ceded), len(pts))
	}
	if err := e.applyReinsurance(cf, mp, pts, sum.OpeningReserve); err != nil {
		var ne *NARError
		if errors.As(err, &ne) { // it names the record
			return err
		}
		return fmt.Errorf("%s: reinsurance: %w", mp.ID, err)
	}
	if paid := cf.horizon.paid; paid != 0 { // the lapse at the horizon's ceded share (horizon.go)
		for k := range cf.Ceded {
			if f := &cf.Ceded[k]; f.Form != reinsurance.YRT && len(f.Share) > 0 {
				sum.Horizon.CededPaid += f.Share[len(f.Share)-1] * paid
			}
		}
	}
	var names []string
	for k, pt := range pts {
		// The share at the projection start: the first month's actual
		// cession (applyReinsurance, cedes), so 0 for a treaty
		// not yet effective, already recaptured (by date or past its
		// recapture year) or not covering the policy. A YRT share that
		// moves with the NAR (constant retention) or the coinsurance shares
		// (applies_to_retained) is the first month's too.
		share := pt.Share
		if cf.Len() > 0 {
			share = cf.Ceded[k].Share[0]
		}
		if share == 0 {
			continue
		}
		names = append(names, pt.Name)
		if pt.Ceding() {
			sum.CededShareCoins += share
		} else {
			sum.CededShareYRT += share
		}
	}
	sum.Treaties = strings.Join(names, ";")
	sum.PV.Ceded, sum.PV.YRTPremiums, sum.PV.ModcoAdjustment, sum.PV.ReinsuranceSettlements = cf.cededPresentValues()
	return nil
}

// deathBenefitLevel reports whether a policy's death benefit is its face at
// the projection start for as long as it is in force, so a YRT excess of
// retention given no retention_basis may hold the retention as a share of
// that face (proportional). It is not on a product whose death benefit
// varies (productDeathBenefitVaries: UL, IUL, ISWL), a face that changes
// (FaceLevel), a graded or limited benefit, a return of premium paid on death, an
// endowment's death face reduced by its survival benefits, or a policy
// buying PUAs (scale dividends taken as PUAs, the default option, a PUA
// face in force, or reversionary bonuses). A return of premium at expiry
// and a plain endowment stay level. mp's return of premium is resolved
// (resolveROP) by the time the overlay runs.
func (e *Engine) deathBenefitLevel(mp *ModelPoint) bool {
	switch t := &mp.Traditional; {
	case productDeathBenefitVaries(e.cfg.Product), !mp.FaceLevel(), t.Graded, t.ROP && !mp.ROPAtExpiry(), t.Limit != nil:
		return false
	case e.basis.Endowment != nil && e.basis.Endowment.FaceAfterSurvival == "reduced":
		return false
	}
	return !e.buysPUAs(mp)
}

// buysPUAs reports whether a policy's death benefit takes PUAs or attached
// bonuses: a PUA face in force, or a dividend basis whose bonuses attach
// (reversionary_bonus) or whose dividends the policy takes as PUAs (the
// option pua, or blank, which defaults to it; dividendOption).
func (e *Engine) buysPUAs(mp *ModelPoint) bool {
	par := &mp.Participating
	if par.PUAFace > 0 {
		return true
	}
	d := e.basis.Dividends
	if d == nil {
		return false
	}
	opt := dividendOption(d, mp)
	return d.Method == assumptions.DividendMethodBonus || opt == "" || opt == DividendPUA
}

// applyReinsurance writes the ceded flows of each treaty from the gross
// columns and reserves of cf (see the top of this file). It reads gross
// columns only and writes cf.Ceded only. The coinsurance and modco
// treaties go first: a YRT treaty with applies_to_retained reads their
// shares.
func (e *Engine) applyReinsurance(cf *CashFlows, mp *ModelPoint, treaties []PolicyTreaty, openingReserve float64) error {
	order := make([]int, 0, len(treaties))
	for k, pt := range treaties {
		if pt.Ceding() {
			order = append(order, k)
		}
	}
	for k, pt := range treaties {
		if !pt.Ceding() {
			order = append(order, k)
		}
	}
	for _, k := range order {
		pt := treaties[k]
		c := &cf.Ceded[k]
		modco := e.modcoMonthly[k]
		months := e.monthsOf(k)
		// The month the treaty's inception settles in: its effective month,
		// for the policies in force at the date: every in-force record, and
		// a new issue of the effective month issued before the date
		// (Treaty.InForceAtInception; new issues are issued on a month's
		// first day). One issued on the date or later is ceded from issue.
		inception := -1
		if m := months.Effective; m != reinsurance.NoEffective && m < len(cf.InForce) && (m > 0 || (m == 0 && (!mp.NewIssue || pt.InForceAtInception(e.issueDateOf(mp))))) {
			inception = m
		}
		// On a line whose reserve values its cash flows (pv_cash_flows,
		// e.cededByFlows), the reserve a coinsurance or modco treaty cedes a
		// share of is the PV of the gross flows it cedes (cededFlowValues),
		// written first into c.ReserveEOM, its value at each month-end, with
		// valueBOM the one at the projection start: a gross premium reserve
		// holds the cedant's expenses and commissions, which the reinsurer
		// never pays. On every other reserve basis it is the gross reserve.
		// A policy ceded at the valuation date (in force, a treaty with no
		// effective date, covering it) and recaptured from month 0 itself:
		// the recapture_date in month 0, or month 0 the first of the policy
		// year after recapture_after_policy_year.
		atStart := !mp.NewIssue && !pt.Excluded && pt.Share > 0 && months.Effective == reinsurance.NoEffective &&
			(months.Recapture == 0 || pt.RecaptureAfterPolicyYear > 0 && mp.DurationMonths == 12*pt.RecaptureAfterPolicyYear)
		start := startAmounts(cf, mp, openingReserve)
		loans := start.loans
		valueBOM := 0.0
		yrtCeded := false // a YRT treaty has ceded some NAR in a projected month
		byFlows := e.cededByFlows && pt.Ceding()
		c.recapturedAtStart = atStart && pt.Form != reinsurance.YRT
		// The reserve basis writes these after the overlay.
		clear(c.YRTReserveCreditEOM)
		c.OpeningYRTCredit, c.LegacyYRTValued, c.NAREnd = 0, false, 0
		c.closesBefore = e.closesBefore(k)
		if byFlows {
			valueBOM = e.cededFlowValues(cf, pt, c.ReserveEOM)
			if mp.NewIssue { // nothing of it is in force at the valuation date, as its gross opening reserve
				valueBOM = 0
			}
		}
		for t := range cf.InForce {
			s := 0.0
			if cedes(months, &pt, cf.PolicyYear, t) {
				s = pt.Share
			}
			c.Share[t] = s
			grossBOM, accumulationsBOM := start.at(cf, t)
			// The reserve a coinsurance or modco treaty cedes a share of: the
			// gross reserve, or on a line whose reserve values its cash flows
			// the PV of the gross flows ceded (benefits less premiums net of
			// the allowance; gross of any policy loan, as the benefits it
			// cedes are).
			cededBOM, cededEOM := grossBOM, cf.Reserves[t]
			if byFlows {
				cededBOM, cededEOM = valueBOM, c.ReserveEOM[t]
				valueBOM = cededEOM
			}
			c.RecapturePayment[t], c.InitialPremium[t], c.CedingCommission[t] = 0, 0, 0
			if t == inception && s > 0 {
				ceded := 0.0
				if pt.Ceding() {
					ceded = s * cededBOM
				}
				if pt.Form == reinsurance.Coinsurance {
					c.InitialPremium[t] = ceded
				}
				c.CedingCommission[t] = pt.InitialCedingCommission*cf.policiesInForce(t) + pt.InitialCedingCommissionPct*ceded
			}
			if pt.Form == reinsurance.YRT {
				retained := 1.0
				if pt.AppliesToRetained {
					for j, other := range treaties {
						if other.Ceding() {
							retained -= cf.Ceded[j].Share[t]
						}
					}
				}
				// nar is the ceded NAR per policy, s × amount, with amount the
				// part of the NAR the share applies to (the layer's, under
				// constant).
				nar, amount := 0.0, 0.0
				full := fullNAR(cf, t, pt.NARBasis, grossBOM, accumulationsBOM, loans)
				if s > 0 {
					nar, amount, c.Share[t] = yrtNAR(&pt, s, retained, full)
				}
				c.AmountAtRisk[t] = cf.InForce[t] * full
				// The treaty cedes the policy this month when the amount its
				// share applies to is above rounding (narTolerance of the NAR,
				// whatever the share): the per-policy fee is charged only then,
				// and a recapture fee only on a policy it ceded in some
				// projected month. The risk premium is charged on any ceded NAR.
				cedes := s > 0 && amount > narTolerance*math.Max(1, full)
				yrtCeded = yrtCeded || cedes
				c.NAR[t] = cf.InForce[t] * nar
				if last := len(cf.InForce) - 1; t == last && s > 0 {
					reserveEOM, accumulationsEOM := start.at(cf, t+1)
					c.NAREnd, _, _ = yrtNAR(&pt, s, retained, endNAR(cf, t, pt.NARBasis, reserveEOM, accumulationsEOM, loans))
				}
				c.DeathBenefits[t] = cf.Deaths[t] * nar
				c.YRTPremiums[t] = 0
				if nar > 0 && cf.InForce[t] > 0 {
					rate, err := pt.Rates.Rate(mp.IssueAge, cf.PolicyYear[t])
					if err != nil {
						return fmt.Errorf("treaty %s: %w", pt.Name, err)
					}
					fee := 0.0
					if cedes {
						fee = pt.PerPolicyAnnual
					}
					c.YRTPremiums[t] = cf.InForce[t] * (nar*rate/1000 + fee) / 12
				}
				c.Premiums[t], c.Allowances[t], c.Surrenders[t], c.fullSurrenders[t] = 0, 0, 0, 0
				c.PartialWithdrawals[t], c.AnnuityPayments[t], c.Annuitizations[t], c.Maturities[t], c.RiderClaims[t] = 0, 0, 0, 0, 0
				c.ReserveBOM[t], c.ReserveEOM[t], c.ModcoAdjustment[t] = 0, 0, 0
			} else {
				c.Premiums[t] = s * cf.Premiums[t]
				c.Allowances[t] = pt.Allowance.At(cf.PolicyYear[t]) * c.Premiums[t]
				c.DeathBenefits[t] = s * cf.DeathBenefits[t]
				c.Surrenders[t] = s * cf.Surrenders[t]
				c.fullSurrenders[t] = s * cf.fullSurrenders[t]
				c.PartialWithdrawals[t] = s * cf.PartialWithdrawals[t]
				c.Maturities[t] = s * cf.Maturities[t]
				c.AnnuityPayments[t] = s * cf.AnnuityPayments[t]
				c.Annuitizations[t] = s * cf.AnnuitizationAV[t]
				c.RiderClaims[t] = 0
				if cf.Riders != nil {
					c.RiderClaims[t] = s * cf.Riders.Claims[t]
				}
				c.ReserveBOM[t] = s * cededBOM
				if c.InitialPremium[t] != 0 { // the reserve credit starts against the initial premium
					c.ReserveBOM[t] = 0
				}
				c.ReserveEOM[t] = s * cededEOM
				c.NAR[t], c.AmountAtRisk[t], c.YRTPremiums[t], c.ModcoAdjustment[t] = 0, 0, 0, 0
				if pt.Form == reinsurance.Modco {
					c.ModcoAdjustment[t] = c.ReserveEOM[t] - c.ReserveBOM[t] - c.ReserveBOM[t]*modco[t]
				}
				if t == 0 && atStart {
					// Recaptured from month 0: the treaty opens with the
					// reserve credit it held at the valuation date (the
					// opening ceded reserve), which the month-0 settlement
					// below replaces. The share stays 0, so nothing is ceded
					// in the month, and the modco adjustment stays 0: under
					// modco the fee is the only cash.
					c.ReserveBOM[0] = pt.Share * cededBOM
				}
			}
			// A recapture from month t settles in the last ceded month.
			// A YRT treaty charges its fee on a policy it ceded in any
			// projected month up to then; coinsurance and modco settle a
			// policy with a share in month L.
			if t == 0 && c.recapturedAtStart {
				// Recaptured from month 0: the last ceded month is before the
				// projection, so the ceded reserve at the valuation date
				// settles at the start of month 0, replacing the opening
				// reserve credit (ReserveBOM[0]). YRT charges no fee (no
				// projected month ceded).
				ceded := pt.Share * cededBOM
				c.RecapturePayment[0] = -(pt.RecaptureFee*cf.policiesInForce(0) + pt.RecaptureFeePct*ceded)
				if pt.Form == reinsurance.Coinsurance {
					c.RecapturePayment[0] += ceded
				}
			}
			if l := t - 1; l >= 0 && recaptured(months, &pt, cf.PolicyYear, t) && !recaptured(months, &pt, cf.PolicyYear, l) &&
				(pt.Form == reinsurance.YRT && yrtCeded || pt.Form != reinsurance.YRT && c.Share[l] > 0) {
				ceded := c.ReserveEOM[l]
				fee := pt.RecaptureFee*cf.policiesInForce(t) + pt.RecaptureFeePct*ceded
				c.RecapturePayment[l] = -fee
				if pt.Form == reinsurance.Coinsurance {
					c.RecapturePayment[l] += ceded
					c.ReserveEOM[l] = 0
				}
			}
		}
	}
	if err := e.checkLayers(cf, mp, treaties, openingReserve); err != nil {
		return err
	}
	if err := checkMortalityCeded(cf, treaties); err != nil {
		return err
	}
	return e.checkCededNAR(cf, mp, treaties, openingReserve)
}

// yrtNAR is the net amount at risk per policy a YRT treaty cedes in a
// month (applyReinsurance): s its share this month (above 0), retained the
// share of the NAR the coinsurance and modco treaties leave (1 for a treaty
// on the whole NAR), full the policy's NAR on the treaty's basis. amount
// is the part of the NAR the share applies to (the layer's, under a
// constant retention), share the ceded share of full.
func yrtNAR(pt *PolicyTreaty, s, retained, full float64) (nar, amount, share float64) {
	share = s
	if pt.RetentionBasis == reinsurance.RetentionConstant {
		amount = pt.InLayer(retained * full)
		nar = s * amount
		share = 0
		if full > 0 {
			share = nar / full
		}
	} else if pt.AppliesToRetained {
		amount = retained * full
		share = s * retained
		nar = share * full
	} else {
		amount = full
		nar = s * full
	}
	return nar, amount, share
}

// CededAt is what each treaty of a set cedes of one policy, as
// applyReinsurance cedes it in a month, and what the company keeps: a
// policy of the product whose face and net amount at risk are both amount
// (an illustration at issue), every treaty ceding at its largest share
// (Treaty.AtLargest; dates, recapture and applies_to aside). A coinsurance
// or modco treaty cedes its share of the amount; a YRT treaty its ceded
// NAR (yrtNAR), on what the coinsurance and modco treaties leave when it
// applies to the retained NAR. ceded is by treaty, in the set's order.
func CededAt(ts *reinsurance.Treaties, product string, amount float64) (ceded []float64, kept float64) {
	level := !productDeathBenefitVaries(product)
	pts := make([]PolicyTreaty, len(ts.Treaties))
	retained := 1.0
	for k, t := range ts.Treaties {
		pts[k] = t.AtLargest(amount, level)
		if pts[k].Ceding() {
			retained -= pts[k].Share
		}
	}
	ceded = make([]float64, len(pts))
	kept = amount
	for k := range pts {
		pt := &pts[k]
		switch {
		case pt.Form != reinsurance.YRT:
			ceded[k] = pt.Share * amount
		case pt.Share > 0:
			r := 1.0
			if pt.AppliesToRetained {
				r = retained
			}
			ceded[k], _, _ = yrtNAR(pt, pt.Share, r, amount)
		}
		kept -= ceded[k]
	}
	return ceded, kept
}

// cededFlowValues writes into eom, at each month-end, the PV of the gross
// flows a coinsurance or modco treaty cedes a share of from the month after
// on, per unit of share, and returns it at the projection start: on a line
// whose reserve values its cash flows (pv_cash_flows), the reserve the
// treaty cedes, as the reinsurer pays none of the cedant's expenses and no
// policy loan is shared with it (it pays its share of the benefits gross of
// the loan). The flows are the benefits
// (death benefits, surrenders with partial withdrawals and maturities,
// annuity payments, annuitization benefits, living rider claims) less the
// premiums net of the allowance, each at its timing and the lapse at the
// horizon at the month-end, discounted at the line's discount_rate as the
// pv_cash_flows reserve is. A loan sharing option would add the ceded loan
// flows here.
func (e *Engine) cededFlowValues(cf *CashFlows, pt PolicyTreaty, eom []float64) float64 {
	v := math.Pow(1+e.basis.DiscountRate, -1.0/12)
	next := 0.0 // value at the start of month t+1 of the flows from then on
	for t := cf.Len() - 1; t >= 0; t-- {
		eom[t] = next
		next = cf.valueCededOutgo(t, v, pt.Allowance.At(cf.PolicyYear[t])) + v*next
	}
	return next
}

// valueCededOutgo is month t's gross outgo a coinsurance or modco treaty
// cedes a share of (cededFlowValues), with allowance the allowance rate on
// its premiums, valued at the start of the month with the monthly discount
// factor v, each column at its own timing τ (v^τ), as ValueNetOutgo values
// the net outgo.
func (c *CashFlows) valueCededOutgo(t int, v, allowance float64) float64 {
	tm := c.Timing
	claims := 0.0
	if c.Riders != nil {
		claims = c.Riders.Claims[t]
	}
	flows := [...]TimedFlow{{-(1 - allowance) * c.Premiums[t], tm.Premiums}, {c.DeathBenefits[t] + claims, tm.DeathBenefits},
		{c.Surrenders[t], tm.Surrenders}, {c.AnnuityPayments[t], tm.AnnuityPayments}, {c.AnnuitizationAV[t], tm.Annuitizations}}
	outgo := AtTiming(flows[:], func(tau float64) float64 { return math.Pow(v, tau) })
	if h := &c.horizon; h.paid != 0 && t == c.Len()-1 { // the lapse at the horizon, at the month-end (horizon.go)
		outgo += h.paid * (v - math.Pow(v, tm.Surrenders))
	}
	return outgo
}

// checkMortalityCeded checks no month of a policy cedes more than all of its
// mortality: the coinsurance and modco shares plus the YRT shares of the NAR
// at most 1.
func checkMortalityCeded(cf *CashFlows, treaties []PolicyTreaty) error {
	if len(treaties) < 2 {
		return nil
	}
	for t := range cf.InForce {
		sum := 0.0
		for k := range treaties {
			sum += cf.Ceded[k].Share[t]
		}
		if sum <= 1+shareTolerance {
			continue
		}
		var parts []string
		for k, pt := range treaties {
			if s := cf.Ceded[k].Share[t]; s > 0 {
				parts = append(parts, fmt.Sprintf("%s %s %v", pt.Form, pt.Name, s))
			}
		}
		return fmt.Errorf("month %d cedes %v of the mortality, more than all of it (%s): give the YRT treaty applies_to_retained: true, or lower a share",
			t+1, sum, strings.Join(parts, ", "))
	}
	return nil
}

// The ceded net amount at risk. A policy on a line with a YRT treaty may
// never have more of its net amount at risk ceded than it has: in every
// month, per policy,
//
//	NAR      = the net amount at risk on the line's nar_basis (the smallest,
//	           if its YRT treaties use more than one)
//	ceded    = Σ coinsurance and modco share × NAR + Σ YRT ceded NAR
//	retained = NAR − ceded
//
// and the run stops with a NARError when ceded is above the NAR (retained
// below 0) by more than narTolerance × max(1, NAR). It backs up the
// load-time band check (reinsurance.Treaties.CheckBands) and catches what
// that can't see, such as YRT treaties measuring the NAR on different
// bases (checkCededNAR).

// narTolerance is the rounding allowed, per unit of NAR (at least 1), on
// the check that the ceded NAR is at most the NAR.
const narTolerance = 1e-9

// NARError is a policy month in which the treaties cede more net amount at
// risk than the policy has (checkCededNAR). The amounts are per policy.
type NARError struct {
	Record     string
	Month      int       // 1-based projection month
	Period     time.Time // its first day; zero with no valuation date
	PolicyYear int
	NAR        float64
	Basis      reinsurance.NARBasis
	Bases      []reinsurance.NARBasis // the YRT treaties' bases, when more than one
	Retentions []NamedAmount          // the YRT treaties' retentions (excess_of_retention)
	Ceded      []NamedAmount          // each treaty's ceded NAR
	Total      float64
	Cause      string
}

// NamedAmount is a treaty's amount in a message.
type NamedAmount struct {
	Name   string
	Amount float64
}

func (e *NARError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Reinsurance error on record %s, projection month %d", e.Record, e.Month)
	if !e.Period.IsZero() {
		fmt.Fprintf(&b, " (%s)", e.Period.Format("2006-01"))
	}
	fmt.Fprintf(&b, ", policy year %d:\nthe treaties cede more net amount at risk than the policy has.\n", e.PolicyYear)
	fmt.Fprintf(&b, "  Net amount at risk: %s (%s", reinsurance.FormatMoney(e.NAR), narBasisWords(e.Basis))
	if len(e.Bases) > 1 {
		b.WriteString(", the smallest of the treaties' bases")
	}
	b.WriteString(")\n")
	retention := "none"
	if len(e.Retentions) > 0 {
		retention = namedAmounts(e.Retentions)
		if same := slices.IndexFunc(e.Retentions, func(r NamedAmount) bool { return r.Amount != e.Retentions[0].Amount }) < 0; same {
			retention = reinsurance.FormatMoney(e.Retentions[0].Amount)
		}
	}
	fmt.Fprintf(&b, "  Retention: %s\n", retention)
	fmt.Fprintf(&b, "  Ceded: %s — total %s\n", namedAmounts(e.Ceded), reinsurance.FormatMoney(e.Total))
	fmt.Fprintf(&b, "  Kept by the company: %s\n", reinsurance.FormatMoney(e.NAR-e.Total))
	b.WriteString("Likely cause: " + e.Cause)
	return b.String()
}

// namedAmounts is "a 25,000.00, b 175,000.00".
func namedAmounts(xs []NamedAmount) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = x.Name + " " + reinsurance.FormatMoney(x.Amount)
	}
	return strings.Join(parts, ", ")
}

// narBasisWords is what a nar_basis measures, in words.
func narBasisWords(b reinsurance.NARBasis) string {
	switch b {
	case reinsurance.NARLessCashValue:
		return "death benefit less cash value"
	case reinsurance.NARLessAccountValue:
		return "death benefit less account value"
	case reinsurance.NARLessReserve:
		return "death benefit less reserve"
	}
	return "death benefit"
}

// checkCededNAR checks no month of a policy cedes more net amount at risk
// than it has (see The ceded net amount at risk above). It reads only the
// ceded columns applyReinsurance wrote and does not allocate unless it
// fails.
func (e *Engine) checkCededNAR(cf *CashFlows, mp *ModelPoint, treaties []PolicyTreaty, openingReserve float64) error {
	yrt := false
	for k := range treaties {
		yrt = yrt || treaties[k].Form == reinsurance.YRT
	}
	if !yrt {
		return nil // coinsurance and modco only: their shares add up to at most 1 (checkMortalityCeded)
	}
	start := startAmounts(cf, mp, openingReserve)
	for t, n := range cf.InForce {
		if n <= 0 {
			continue
		}
		nar, basis := e.smallestNAR(cf, treaties, start, t)
		ceded := 0.0
		for k := range treaties {
			if c := &cf.Ceded[k]; treaties[k].Ceding() {
				ceded += c.Share[t] * nar
			} else {
				ceded += c.NAR[t] / n
			}
		}
		if ceded-nar > narTolerance*math.Max(1, nar) {
			if notFinite(ceded) {
				return notFiniteOperand("ceded_nar", ceded, t, len(cf.InForce)) // an overflow, not the treaties' shares: the record's whole projection is written
			}
			return e.narError(cf, mp, treaties, t, nar, basis)
		}
	}
	return nil
}

// smallestNAR is the net amount at risk per policy in month t on the
// smallest of the line's YRT treaties' bases, and that basis.
func (e *Engine) smallestNAR(cf *CashFlows, treaties []PolicyTreaty, start treatyStart, t int) (float64, reinsurance.NARBasis) {
	grossBOM, accumulationsBOM := start.at(cf, t)
	nar, basis := math.Inf(1), reinsurance.NARDeathBenefit
	for k := range treaties {
		if pt := &treaties[k]; pt.Form == reinsurance.YRT {
			if x := fullNAR(cf, t, pt.NARBasis, grossBOM, accumulationsBOM, start.loans); x < nar {
				nar, basis = x, pt.NARBasis
			}
		}
	}
	return nar, basis
}

// narError is the NARError of month t, with its likely cause: YRT treaties
// on different nar_basis; else a band of the NAR the month's shares cede
// more than once; else an engine error.
func (e *Engine) narError(cf *CashFlows, mp *ModelPoint, treaties []PolicyTreaty, t int, nar float64, basis reinsurance.NARBasis) *NARError {
	n := cf.InForce[t]
	ne := &NARError{Record: mp.ID, Month: t + 1, PolicyYear: cf.PolicyYear[t], NAR: nar, Basis: basis}
	if t < len(e.periodStart) {
		ne.Period = e.periodStart[t]
	}
	byBasis := map[reinsurance.NARBasis][]string{}
	var layers []reinsurance.BandLayer
	for k := range treaties {
		pt, c := &treaties[k], &cf.Ceded[k]
		amount := c.Share[t] * nar
		if pt.Form == reinsurance.YRT {
			amount = c.NAR[t] / n
			if !slices.Contains(ne.Bases, pt.NARBasis) {
				ne.Bases = append(ne.Bases, pt.NARBasis)
			}
			byBasis[pt.NARBasis] = append(byBasis[pt.NARBasis], pt.Name)
			if pt.ExcessOfRetention != nil {
				ne.Retentions = append(ne.Retentions, NamedAmount{pt.Name, pt.Lower()})
			}
			if cedes(e.monthsOf(k), pt, cf.PolicyYear, t) {
				layers = append(layers, reinsurance.BandLayer{Name: pt.Name, Layer: pt.Layer()})
			}
		} else if c.Share[t] > 0 {
			layers = append(layers, reinsurance.BandLayer{Name: pt.Name, Layer: reinsurance.Layer{Upper: math.Inf(1), Share: c.Share[t]}})
		}
		ne.Ceded = append(ne.Ceded, NamedAmount{pt.Name, amount})
		ne.Total += amount
	}
	if len(ne.Bases) < 2 {
		ne.Bases = nil
	}
	switch {
	case ne.Bases != nil:
		var parts []string
		for i, b := range ne.Bases {
			verb, what := "measures", "the net amount at risk"
			if len(byBasis[b]) > 1 {
				verb = "measure"
			}
			if i > 0 {
				what = "it"
			}
			parts = append(parts, fmt.Sprintf("%s %s %s as %s", joinNames(byBasis[b]), verb, what, narBasisWords(b)))
		}
		ne.Cause = strings.Join(parts, ",\nbut ") + ". Use the same nar_basis on every YRT treaty on this line."
	default:
		ne.Cause = "this is an engine error and should be reported."
		for _, band := range reinsurance.Ladder(layers) {
			if band.OverFull() && band.Lower < nar {
				var parts []string
				for _, l := range band.Treaties {
					parts = append(parts, l.Name+" "+strconv.FormatFloat(math.Round(l.Share*1e6)/1e4, 'f', -1, 64)+"%")
				}
				ne.Cause = fmt.Sprintf("the treaties cede the band of net amount at risk from %s up at %s%% (%s), more than all of it. Lower the shares so they add up to at most 100%% in that band.",
					reinsurance.FormatAmount(band.Lower), strconv.FormatFloat(math.Round(band.Total*1e6)/1e4, 'f', -1, 64), strings.Join(parts, ", "))
				break
			}
		}
	}
	return ne
}

// shareTolerance is the rounding allowed on the ≤ 1 check of the shares
// ceded in a month and in a band of face (the GUI's TOLERANCE.layerShares
// mirrors it).
const shareTolerance = 1e-12

// Layers. Every treaty cedes a share of a layer of each policy
// (PolicyTreaty.Layer: from its excess_of_retention, or 0, up to its
// layer_limit, or with no upper edge). Treaties are
// compared within three groups, each measuring its layers on one amount:
// coinsurance and modco on the face per policy at the projection start;
// YRT on the net amount at risk; YRT with applies_to_retained on the
// retained net amount at risk. A YRT retention held proportional is a
// layer of the face at the start, one held constant a layer of the month's
// NAR. In every month, among a group's treaties that cede the policy then
// (not Excluded, from their effective month, before their recapture), the
// shares of the treaties whose layer covers a band between two layer edges
// must add up to at most 1 wherever the amount reaches the band (a band
// from 0 always). Within a YRT group the layers with an edge share one
// retention basis, and one policy's YRT treaties apply to the retained NAR all at
// once or none (checkLayers). Totals across the groups stay with
// checkMortalityCeded.

// layerGroup is a group of treaties whose layers are compared.
type layerGroup int

const (
	groupCeding   layerGroup = iota // coinsurance and modco, on the face
	groupYRT                        // YRT, on the net amount at risk
	groupRetained                   // YRT with applies_to_retained, on the retained net amount at risk
	layerGroups
)

func groupOf(pt *PolicyTreaty) layerGroup {
	switch {
	case pt.Ceding():
		return groupCeding
	case pt.AppliesToRetained:
		return groupRetained
	}
	return groupYRT
}

// LayerError is a policy month in which treaties of one group cede a band
// of the amount more than once (checkLayers).
type LayerError struct {
	Month    int    // 1-based projection month
	Group    string // the treaties' forms: "coinsurance and modco" or "YRT"
	Amount   string // what the band is of: "face", "net amount at risk", "retained net amount at risk"
	Treaties []string
	// Lower and Upper are the band's edges (Upper math.Inf(1): no upper
	// edge), Share the shares of it ceded, added up.
	Lower, Upper, Share float64
}

func (e *LayerError) Error() string {
	band := "from " + fmtAmount(e.Lower) + " up"
	if !math.IsInf(e.Upper, 1) {
		band = "from " + fmtAmount(e.Lower) + " to " + fmtAmount(e.Upper)
	}
	return fmt.Sprintf("month %d: %s treaties %s cede the band of the %s %s at %s%% (more than all of it). Give each a share of the layer (quota_share) or different layers",
		e.Month, e.Group, joinNames(e.Treaties), e.Amount, band, strconv.FormatFloat(math.Round(e.Share*1e6)/1e4, 'f', -1, 64))
}

// fmtAmount is an amount with its thousands separated by commas when it is
// a whole number.
func fmtAmount(x float64) string {
	if x == math.Trunc(x) && math.Abs(x) < 1e15 {
		return fmtCount(int(x))
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

// joinNames is "a", "a and b", "a, b and c".
func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// layerBuf is the number of treaties the layer check holds on the stack:
// a policy with more allocates its tables once (never in the month loop).
const layerBuf = 32

// checkLayers checks no month of a policy cedes a band of its amount more
// than once within a group of treaties (see Layers above). The months are
// cut where a treaty starts or stops ceding the policy; each stretch of
// one set of treaties is checked once, and only a group whose layers are
// held on the monthly NAR (a constant retention) reads the months.
func (e *Engine) checkLayers(cf *CashFlows, mp *ModelPoint, treaties []PolicyTreaty, openingReserve float64) error {
	if len(treaties) < 2 {
		return nil
	}
	n := cf.Len()
	var spanBuf [layerBuf][2]int
	var cutBuf [2*layerBuf + 2]int
	spans, cuts := spanBuf[:0], append(cutBuf[:0], 0, n)
	for k := range treaties {
		from, to := 0, 0
		if pt := &treaties[k]; !pt.Excluded && pt.Layer().Share > 0 {
			from, to = e.cedingMonths(cf, pt, k)
		}
		spans = append(spans, [2]int{from, to})
		if from < to {
			cuts = append(cuts, from, to)
		}
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	for i := 0; i+1 < len(cuts); i++ {
		if err := e.checkLayersFrom(cf, mp, treaties, spans, cuts[i], cuts[i+1], openingReserve); err != nil {
			return err
		}
	}
	return nil
}

// cedingMonths are the months [from, to) in which treaty k cedes the
// policy (cedes, as applyReinsurance's share): from its
// effective month, before its recapture (recapture_date, or after a policy
// year).
func (e *Engine) cedingMonths(cf *CashFlows, pt *PolicyTreaty, k int) (from, to int) {
	months := e.monthsOf(k)
	n := cf.Len()
	if months.Effective != reinsurance.NoEffective {
		from = min(n, max(0, months.Effective))
	}
	to = from
	for to < n && cedes(months, pt, cf.PolicyYear, to) {
		to++
	}
	return from, to
}

// checkLayersFrom checks months [a, b), in which the treaties ceding the
// policy are those whose span holds a.
func (e *Engine) checkLayersFrom(cf *CashFlows, mp *ModelPoint, treaties []PolicyTreaty, spans [][2]int, a, b int, openingReserve float64) error {
	var memberBuf [layerGroups][layerBuf]int
	var groups [layerGroups][]int
	for g := range groups {
		groups[g] = memberBuf[g][:0]
	}
	for k := range treaties {
		if spans[k][0] <= a && a < spans[k][1] {
			g := groupOf(&treaties[k])
			groups[g] = append(groups[g], k)
		}
	}
	if len(groups[groupYRT]) > 0 && len(groups[groupRetained]) > 0 {
		return fmt.Errorf("month %d: YRT treaties on one policy must all apply to the retained share, or none: %s on the whole net amount at risk, %s on the retained (applies_to_retained)",
			a+1, joinNames(treatyNames(treaties, groups[groupYRT])), joinNames(treatyNames(treaties, groups[groupRetained])))
	}
	for g, members := range groups {
		if len(members) < 2 {
			continue
		}
		group, amount, onNAR := "coinsurance and modco", "face", false
		if layerGroup(g) != groupCeding {
			basis, err := layerBasis(treaties, members, a)
			if err != nil {
				return err
			}
			group, onNAR = "YRT", basis != reinsurance.RetentionProportional
			if amount = "net amount at risk"; !onNAR {
				amount = "face"
			} else if layerGroup(g) == groupRetained {
				amount = "retained net amount at risk"
			}
		}
		lo, hi, total, ok := overBand(treaties, members)
		if !ok {
			continue
		}
		month, found := a, lo == 0 || (!onNAR && mp.RetentionFace() > lo)
		for t := a; !found && onNAR && t < b; t++ {
			if e.layerAmount(cf, mp, treaties, members, layerGroup(g), t, openingReserve) > lo {
				month, found = t, true
			}
		}
		if !found {
			continue
		}
		var names []string
		for _, k := range members {
			if l := treaties[k].Layer(); l.Covers(lo) && l.Share > 0 {
				names = append(names, treaties[k].Name)
			}
		}
		return &LayerError{Month: month + 1, Group: group, Amount: amount, Treaties: names, Lower: lo, Upper: hi, Share: total}
	}
	return nil
}

// layerBasis is the retention basis a YRT group's layers with an edge (a
// lower edge above 0, or an upper edge) share: constant when they are held
// on the NAR, proportional on the face at the projection start, and ""
// when the group has none (its quota shares of the whole NAR are the same
// under either). Layers on both are an error: their bands can't be
// compared.
func layerBasis(treaties []PolicyTreaty, members []int, a int) (reinsurance.RetentionBasis, error) {
	var basis reinsurance.RetentionBasis
	for _, k := range members {
		pt := &treaties[k]
		if l := pt.Layer(); l.Lower == 0 && math.IsInf(l.Upper, 1) {
			continue
		}
		if basis == "" {
			basis = pt.RetentionBasis
		} else if pt.RetentionBasis != basis {
			var parts []string
			for _, j := range members {
				if l := treaties[j].Layer(); l.Lower > 0 || !math.IsInf(l.Upper, 1) {
					q := &treaties[j]
					parts = append(parts, fmt.Sprintf("%s (%s)", q.Name, q.RetentionBasis))
				}
			}
			return "", fmt.Errorf("month %d: YRT treaties %s hold their retentions on different bases: a band of the face at the projection start (proportional) "+
				"and one of the monthly net amount at risk (constant) can't be compared; give them one retention_basis", a+1, joinNames(parts))
		}
	}
	return basis, nil
}

// overBand is the lowest band of the amount, between two of the members'
// layer edges, whose covering layers' shares add up to more than 1: from lo
// to hi (math.Inf(1): no upper edge), at total; ok false when there is none
// (reinsurance.OverFullBand, the band calculator).
func overBand(treaties []PolicyTreaty, members []int) (lo, hi, total float64, ok bool) {
	return reinsurance.OverFullBand(len(members), func(i int) reinsurance.Layer { return treaties[members[i]].Layer() })
}

// layerAmount is the amount a YRT group's layers held constant are measured
// on in month t: the net amount at risk per policy (the largest of the
// members' nar_basis), times the share the coinsurance and modco leave for
// the retained group.
func (e *Engine) layerAmount(cf *CashFlows, mp *ModelPoint, treaties []PolicyTreaty, members []int, g layerGroup, t int, openingReserve float64) float64 {
	start := startAmounts(cf, mp, openingReserve)
	grossBOM, accumulationsBOM := start.at(cf, t)
	retained := 1.0
	if g == groupRetained {
		for j := range treaties {
			if treaties[j].Ceding() {
				retained -= cf.Ceded[j].Share[t]
			}
		}
	}
	amount := 0.0
	for _, k := range members {
		amount = math.Max(amount, retained*fullNAR(cf, t, treaties[k].NARBasis, grossBOM, accumulationsBOM, start.loans))
	}
	return amount
}

// treatyNames are the names of treaties ks.
func treatyNames(treaties []PolicyTreaty, ks []int) []string {
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = treaties[k].Name
	}
	return out
}

// fullNAR is a YRT net amount at risk per policy in month t, before the
// treaty's share and retention: the death benefit less the offset of its
// nar_basis, floored at 0, with grossBOM and accumulationsBOM the gross
// reserve and the deposits included in that reserve at the start of the
// month (all policies). The reserve deducted is gross of the policy loans, as the
// death benefit is: on a line whose reserve is net of them (loans), with
// the balance at the start of the month added back.
func fullNAR(cf *CashFlows, t int, b reinsurance.NARBasis, grossBOM, accumulationsBOM float64, loans bool) float64 {
	offset := grossBOM - accumulationsBOM
	if loans {
		offset += cf.Loans.BalanceBOM[t]
	}
	return math.Max(0, narDeathBenefit(cf, t)-narOffset(cf, t, b, offset))
}

// endNAR is the net amount at risk per policy in force at the end of month
// t on basis b, before any share, for the month-end reserve credit of the
// last projected month, which no later month's NAR gives: the month's
// opening death benefit per policy (narDeathBenefit: no later month gives a
// month-end one) less the offset at the month-end (the cash
// value, the account value, or the gross reserve less the deposits it
// holds, plus the loan when the reserve holds it, per policy in force at
// the end, floored at 0), floored at 0. The share and retention are the
// month's.
func endNAR(cf *CashFlows, t int, b reinsurance.NARBasis, reserveEOM, accumulationsEOM float64, loans bool) float64 {
	db := narDeathBenefit(cf, t)
	n := inForceAtEnd(cf, t)
	offset := 0.0
	switch b {
	case reinsurance.NARLessCashValue:
		offset = cf.CashValueEOM[t]
	case reinsurance.NARLessAccountValue:
		if n > 0 {
			offset = cf.AccountValue[t] / n
		}
	case reinsurance.NARLessReserve:
		if n > 0 {
			r := reserveEOM - accumulationsEOM
			if loans {
				r += cf.Loans.BalanceEOM[t]
			}
			offset = math.Max(r, 0) / n
		}
	}
	return math.Max(0, db-offset)
}

// inForceAtEnd is the policies in force at the end of month t: the start of
// month t+1's, or after the last month its own less its decrements.
func inForceAtEnd(cf *CashFlows, t int) float64 {
	if t+1 < len(cf.InForce) {
		return cf.InForce[t+1]
	}
	return cf.InForce[t] - cf.Deaths[t] - cf.Lapses[t] - cf.Expiries[t] - cf.MaturityCount[t] - cf.CIClaimants[t]
}

// narDeathBenefit is the death benefit per policy a YRT net amount at risk
// is measured from in month t, at the start of the month, before its
// premium and withdrawal (DeathBenefitBOM): the base's, with a
// participating policy's PUA face (or attached bonus) and interim bonus
// (ParFlows.DeathBenefitPerPolicy, at the start already); not its
// accumulations or terminal dividends, which the offsets leave out too.
func narDeathBenefit(cf *CashFlows, t int) float64 {
	if cf.Par == nil {
		return cf.DeathBenefitBOM[t]
	}
	return cf.DeathBenefitBOM[t] + cf.Par.DeathBenefitPerPolicy[t]
}

// narOffset is what a YRT net amount at risk per policy deducts from the
// death benefit in month t, every one at the start of the month, as the
// death benefit is: nothing, the cash value (CashValueBOM: the base's with
// the PUA or attached bonus cash value, no accumulations), the account
// value, or the gross reserve less the dividend accumulations it holds
// (reserveBOM, the policies'), floored at 0, per policy.
func narOffset(cf *CashFlows, t int, b reinsurance.NARBasis, reserveBOM float64) float64 {
	switch b {
	case reinsurance.NARLessCashValue:
		return cf.CashValueBOM[t]
	case reinsurance.NARLessAccountValue:
		if cf.InForce[t] > 0 {
			return cf.AccountValueBOM[t] / cf.InForce[t]
		}
	case reinsurance.NARLessReserve:
		if cf.InForce[t] > 0 {
			return math.Max(reserveBOM, 0) / cf.InForce[t]
		}
	}
	return 0
}

// openingAccumulations are the deposits the reserve method declares it
// values at the projection start, all policies; 0 when it excludes them.
func openingAccumulations(cf *CashFlows, mp *ModelPoint) float64 {
	if cf.Par == nil || !cf.Par.ReserveIncludesAccumulations {
		return 0
	}
	return mp.PolicyCount * mp.Participating.DividendAccumulations
}

// treatyStart is what the treaties read of a policy at the projection
// start: its gross reserve and the deposits that reserve values (all policies), and
// whether the line's reserve values the policy loans (net of them).
type treatyStart struct {
	reserve, accumulations float64
	loans                  bool
}

// startAmounts is a policy's treatyStart, with openingReserve its gross
// reserve at the projection start.
func startAmounts(cf *CashFlows, mp *ModelPoint, openingReserve float64) treatyStart {
	return treatyStart{openingReserve, openingAccumulations(cf, mp), cf.Loans != nil && cf.Loans.InReserve}
}

// at is the gross reserve and the deposits it values at the start of month
// t: the projection start's in month 0, the end of month t-1's after (the
// accumulations stay the start's on a policy without dividends).
func (s treatyStart) at(cf *CashFlows, t int) (reserve, accumulations float64) {
	if t == 0 {
		return s.reserve, s.accumulations
	}
	reserve, accumulations = cf.Reserves[t-1], s.accumulations
	if cf.Par != nil && cf.Par.ReserveIncludesAccumulations {
		accumulations = cf.Par.Accumulations[t-1]
	}
	return reserve, accumulations
}

// PolicyTreaty is a treaty resolved for one policy.
type PolicyTreaty = reinsurance.PolicyTreaty
