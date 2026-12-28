package compile

// IFRS 17's statements, finance income and disclosures for contracts
// issued (IF4): per group, the period's insurance revenue (B120–B125),
// insurance service expenses (84, 103(b)), insurance finance income or
// expenses with the OCI option (87–92, B128–B131), and the
// reconciliations of 100 and 101 with the items of 103 and 104; summed to
// the entity's portfolios into ifrs17_statement.csv,
// ifrs17_reconciliation.csv and ifrs17_disclosures.csv (106, 107, 109,
// 117–119). Every amount comes from the CSM step's reads (the analysis of
// change's rungs, the prior close's paths, the actuals) and its items: no
// amount is valued again. Paragraph numbers are IFRS 17's.

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The kinds of a group's statement at a close.
const (
	IFRS17KindInitial  = "initial"  // measured at initial recognition at this close
	IFRS17KindFresh    = "fresh"    // started fresh at a first close (no cash before it)
	IFRS17KindExisting = "existing" // rolled forward through the analysis of change
	IFRS17KindOpened   = "opened"   // opened from imported balances with no analysis of change
)

// IFRS17Row is one row of a reconciliation: its words and its three
// columns (100: the liability for remaining coverage excluding the loss
// component, the loss component and the liability for incurred claims;
// 101: the present value of future cash flows, the risk adjustment and
// the CSM).
type IFRS17Row struct {
	Row    string
	Values [3]float64
	// Terms are, for each column, the amounts whose exact sum its value
	// rounds (nil: the value is exact). The reconciliation closes when
	// the opening plus the rows less the closing, each column's own
	// rounding taken out, is exactly 0 (as the movements' residual).
	Terms [3][]float64
}

// The rows of the reconciliations, in words, in the order they are shown.
const (
	RowOpening             = "Opening"
	RowClosing             = "Closing"
	RowRevenue             = "Insurance revenue"
	RowIncurred            = "Incurred claims and other insurance service expenses"
	RowAcqAmortization     = "Amortization of insurance acquisition cash flows"
	RowAcqExperience       = "Insurance acquisition cash flows paid above or below those expected"
	RowOnerous             = "Losses on onerous cohorts and reversals of those losses"
	RowLCAllocation        = "Loss component allocated to the release of the liability"
	RowPastService         = "Changes to the liability for incurred claims (past service)"
	RowIncurredClaimsFirst = "Liability for incurred claims at the first close"
	RowFinance             = "Insurance finance income or expenses"
	RowInvComponents       = "Investment components"
	RowPremiums            = "Premiums received"
	RowAcqPaid             = "Insurance acquisition cash flows paid"
	RowClaimsPaid          = "Claims paid, other than investment components"
	RowInvCompPaid         = "Investment components paid"
	RowExpensesPaid        = "Other insurance service expenses paid"
	RowLoans               = "Policy loans paid out, net (as expected)"
	RowFresh               = "Cohorts started fresh at the first close"
	RowNewContracts        = "Contracts initially recognized in the period"
	RowAdjustCSM           = "Changes in estimates that adjust the CSM"
	RowNotAdjustCSM        = "Changes in estimates that do not adjust the CSM (losses on onerous cohorts and reversals)"
	RowCSMRelease          = "CSM recognized for the services provided"
	RowRAExpired           = "Risk adjustment: release for the risk expired, net of interest accreted"
	RowRAOther             = "Other changes in the risk adjustment (all in the insurance service result)"
	RowExperience          = "Experience adjustments"
	RowCashFlows           = "Cash flows"
	IFRS17Reconcile100     = "remaining coverage and incurred claims"
	IFRS17Reconcile101     = "measurement components"
	IFRS17CoverageIssue    = "issued"
)

// IFRS17GroupStatement is one group's statement items of the period. The
// revenue is ExpectedClaimsExpenses − LCClaimsExpenses + RAChange − LCRA +
// CSMRelease + AcqRecovery + PremiumExperience; the service expenses
// Claims + Expenses + AcqRecovery + AcqExperience + Onerous −
// LCAllocation (the change in outstanding claims is added for the
// portfolio: the liability for incurred claims); the finance income or expenses Finance = FinancePL + FinanceOCI
// (an expense positive). Recon100 lacks the liability for incurred claims'
// balances (the portfolio's); Recon101 is complete.
type IFRS17GroupStatement struct {
	Kind string
	OCI  bool

	ExpectedClaimsExpenses, LCClaimsExpenses, RAChange, LCRA, CSMRelease, AcqRecovery, PremiumExperience float64
	Claims, Expenses, AcqExperience, Onerous, LCAllocation                                               float64
	Finance, FinancePL, FinanceOCI                                                                       float64

	Recon100, Recon101 []IFRS17Row
	// Recognized are the contracts initially recognized in the period
	// (107): the group's at initial recognition, or those joining it.
	Recognized *IFRS17Recognized
	// Bands are the closing CSM's expected release by IFRS17CUBands (109).
	Bands [7]float64
	// IncurredClaims are the group's outstanding claims at the opening (its balance
	// at the prior close) and the closing: its own row of the actuals,
	// else an equal share of each of its lines' rows among the line's
	// groups. First says the close has no prior close.
	IncurredClaims [2]float64
	First          bool
	// LRC is the liability for remaining coverage measured at the close
	// (fulfillment cash flows at the current curve, the risk adjustment
	// and the CSM: the composition of the reconciliation's closing row),
	// set for a group opened from imported balances, which has no
	// reconciliation, so its financial position is still shown.
	LRC float64
}

// Revenue is the group's insurance revenue.
func (s *IFRS17GroupStatement) Revenue() float64 {
	return s.ExpectedClaimsExpenses - s.LCClaimsExpenses + s.RAChange - s.LCRA + s.CSMRelease + s.AcqRecovery + s.PremiumExperience
}

// ServiceExpenses are the group's insurance service expenses (without the
// portfolio's change in outstanding claims).
func (s *IFRS17GroupStatement) ServiceExpenses() float64 {
	return s.Claims + s.Expenses + s.AcqRecovery + s.AcqExperience + s.Onerous - s.LCAllocation
}

// IFRS17Recognized are the contracts initially recognized in the period
// (107): PV of outflows apart from the acquisition cash flows, PV of the
// acquisition cash flows, PV of inflows, the risk adjustment, the CSM, the
// cash flows before the close, and the loss (onerous contracts).
type IFRS17Recognized struct {
	Outflows, Acquisition, Inflows, RA, CSM, CashBefore, Loss float64
}

// IFRS17RAFacts are what the disclosures say of a group's risk adjustment
// (117, 119): each line's method, whether a correlation matrix is given,
// and the confidence level the user gave (nil: not given).
type IFRS17RAFacts struct {
	Methods    map[string]string
	Correlated bool
	Confidence *float64
}

// IFRS17StatementHook, when set (a test), is called with each group's
// statement before the reconciliations are checked.
var IFRS17StatementHook func(unit string, s *IFRS17GroupStatement)

// IFRS17ExpectedAmountsText is a cohort's line for a line whose actual
// amounts of an item are not given: the expected are taken. The close
// folds these into one note (IFRS17ExpectedNote).
func IFRS17ExpectedAmountsText(line, what string) string {
	return fmt.Sprintf("%s: no actual %s are given for the period, so the expected amounts are taken.", line, what)
}

// IFRS17NoOutstandingClaimsText is the close's line when the prior close
// had outstanding claims and this close gives none: none are carried.
func IFRS17NoOutstandingClaimsText(prior string) string {
	return fmt.Sprintf("The %s close had outstanding claims; this close gives none, so none are carried.", prior)
}

// IFRS17UnexpectedSharedText is the close's line for a line with an
// actual amount of an item that none of its groups recognized before
// expected: the statements share it by the groups' coverage units of the
// period (equal shares where they have none); the CSM does not take it.
func IFRS17UnexpectedSharedText(line, what string, equal bool) string {
	by := "their coverage units of the period"
	if equal {
		by = "equal shares, as they have no coverage units for the period"
	}
	return fmt.Sprintf("%s: none of the product's cohorts expected the actual %s of the period, so the statements share them among the cohorts by %s; the contractual service margin does not take them.", line, what, by)
}

// IFRS17UnallocatedRepaymentText is the open item of a line whose actual
// investment components none of its several cohorts forecast: nothing says
// whose they are. They stay in insurance claims, which is wrong whoever
// they belong to (85, B96(c)), so sign-off waits for them by cohort.
func IFRS17UnallocatedRepaymentText(line string, amount float64, cohorts int) string {
	return fmt.Sprintf("%s: the actuals give investment components of %s that none of the product's %d cohorts expected, so nothing says which cohort they belong to. They are shown in insurance claims, and no contractual service margin or loss component takes them. Give the product's claims and investment components by cohort in the actuals file and run the close again.", line, centsWord(amount), cohorts)
}

// IFRS17NegativeClaimsText is the open item of a cohort (in words) whose
// share of a product's actual investment components is more than its share
// of the claims they are part of; sole, a cohort no other shares them with,
// which amounts by cohort would not help.
func IFRS17NegativeClaimsText(cohort string, claims, investment float64, sole bool) string {
	if sole {
		return fmt.Sprintf("%s: its actual investment components, %s, are more than its claims, %s, which include them, so its insurance claims are below zero. Give the claims, or correct the amounts, in the actuals file and run the close again.", cohort, centsWord(investment), centsWord(claims))
	}
	return fmt.Sprintf("%s: its share of the actual investment components, %s, is more than its share of the claims, %s, which include them, so its insurance claims are below zero. Give the claims and the investment components by cohort in the actuals file and run the close again.", cohort, centsWord(investment), centsWord(claims))
}

// IFRS17ComponentsAboveClaimsText is the open item of a product or a cohort
// (of, in words) whose actuals give more investment components than the
// claims that contain them: the insurance claims are below zero (owner,
// 2026-12-24).
func IFRS17ComponentsAboveClaimsText(of string, claims, investment float64) string {
	return fmt.Sprintf("%s: the actuals give investment components of %s and claims of %s. The claims include the investment components, so they should not be less. Correct the amounts in the actuals file and run the close again.", of, centsWord(investment), centsWord(claims))
}

// ifrs17Notes are the sentences a cohort can add to the close's one note on
// expected amounts, each around the products or cohorts it is about, in the
// order the note says them: IFRS17ZeroClaimsText's, IFRS17BlankComponentsText's
// and IFRS17SharedByWeightText's two.
var ifrs17Notes = [...]struct{ head, tail string }{
	{"Insurance claims are taken as zero for ", ": the actuals give investment components and no claims, so the claims are taken as the investment components given."},
	{"Insurance claims are below zero for ", ": the investment components expected are more than the claims given. Giving the investment components as well, or both by cohort, in the actuals file replaces them."},
	{"The claims and investment components given for ", ifrs17SharedTail},
	{"The investment components given for ", ifrs17SharedTail},
}

const ifrs17SharedTail = " are shared among the product's cohorts by the claims each expected; giving claims and investment components by cohort replaces that."

// ifrs17NoteText is the k-th of ifrs17Notes about of.
func ifrs17NoteText(k int, of []string) string {
	return ifrs17Notes[k].head + listWords(of, "and") + ifrs17Notes[k].tail
}

// IFRS17BlankComponentsText is the close's note on cohorts (in words) whose
// share of a product's actual claims is less than the investment components
// they expected, taken because the actuals give none. A blank holds no
// sign-off (blankComponents).
func IFRS17BlankComponentsText(cohorts ...string) string {
	return ifrs17NoteText(1, cohorts)
}

// IFRS17ZeroClaimsText is the close's note on the products and cohorts (in
// words) whose actuals give investment components and leave the claims
// blank: the one blank not taken as expected (owner, 2026-12-24).
func IFRS17ZeroClaimsText(of ...string) string {
	return ifrs17NoteText(0, of)
}

// IFRS17SharedByWeightText is the close's note on products whose actual
// investment components, with the claims given for the product (claimsToo) or
// alone, several cohorts share by the claims each expected (owner,
// 2026-12-24): a cohort can then differ from its forecast where the product
// does not.
func IFRS17SharedByWeightText(claimsToo bool, products ...string) string {
	if claimsToo {
		return ifrs17NoteText(2, products)
	}
	return ifrs17NoteText(3, products)
}

// ifrs17FoldNotes adds the cohorts' sentences (ifrs17Notes) to the close's
// note on expected amounts, each said once, so that it has one note (the
// first one's place where it has none).
func ifrs17FoldNotes(lines []string) []string {
	at := -1
	var of [len(ifrs17Notes)][]string
	var out []string
	for _, s := range lines {
		k := slices.IndexFunc(ifrs17Notes[:], func(n struct{ head, tail string }) bool {
			_, ok := cutAround(s, n.head, n.tail)
			return ok
		})
		if k < 0 {
			out = append(out, s)
			continue
		}
		if at < 0 {
			at = len(out)
		}
		name, _ := cutAround(s, ifrs17Notes[k].head, ifrs17Notes[k].tail)
		of[k] = append(of[k], name)
	}
	if at < 0 {
		return lines
	}
	var text []string
	for k, names := range of {
		if len(names) > 0 {
			text = append(text, ifrs17NoteText(k, names))
		}
	}
	note := strings.Join(text, " ")
	if i := slices.IndexFunc(out, IFRS17ExpectedNoteLine.MatchString); i >= 0 {
		out[i] += " " + note
		return out
	}
	return slices.Insert(out, at, note)
}

// cutAround is s without the head and the tail, and whether it has both.
func cutAround(s, head, tail string) (string, bool) {
	s, a := strings.CutPrefix(s, head)
	s, b := strings.CutSuffix(s, tail)
	return s, a && b
}

// IFRS17AccountValueOCIText is the close's line for an account-value line
// whose portfolio takes other comprehensive income (D16).
func IFRS17AccountValueOCIText(line string) string {
	return fmt.Sprintf("%s: other comprehensive income is not available for products with an account value in this version, so its insurance finance income or expenses are all in profit or loss.", line)
}

// IFRS17ReconcileDefectText is the defect requirement for a group's or
// a portfolio's reconciliation (paragraph table) that does not close by
// gap: the program is wrong, not an input.
func IFRS17ReconcileDefectText(subject, table string, gap float64) string {
	return fmt.Sprintf("IFRS 17: the reconciliation of %s (paragraph %s) does not close by %s: this is a defect, report it", subject, table, fmt.Sprint(gap))
}

// ifrs17Statement is the group's statement items (v's items and in's
// reads), set on v with the parts the statements add (the acquisition
// cash flows and the accumulated OCI); and the close's lines.
func ifrs17Statement(in csmInputs, v *IFRS17CSMValues) []string {
	it := v.Items
	s := &IFRS17GroupStatement{OCI: in.oci, First: in.first}
	v.Statement = s
	var info []string
	val := func(ref, name string) float64 { x, _ := in.scalar(ref, name); return x }
	FL, R := val(in.fcf, in.fcf), val(in.ra, in.ra)
	FC := val(in.fcfCurrent, "")
	csm, lc := it[IFRS17CSMPart], it[IFRS17LossComponent]
	// Outstanding claims: the group's balance at the prior close (a
	// close's actuals are not read on the opening rung) and the close's:
	// its own row, else its share of each of its lines' rows by the
	// groups' expected claims of the period (as the actual claims are
	// shared, experienceBy), an equal share where the line's groups
	// expect none; blank, 0 (P15).
	s.IncurredClaims[0] = val(in.self+"."+IFRS17OutstandingClaims+"@"+plan.RungOpening, IFRS17OutstandingClaims)
	if g, hasG, lines := in.actualOf("actuals", "outstanding_claims"); hasG {
		s.IncurredClaims[1] = g
	} else if len(lines) > 0 {
		claimsOf := func(unit string) float64 {
			return pathSum(in.openingPath(unit, IFRS17Claims), in.period) + pathSum(in.openingPath(unit, IFRS17InvestmentComponent), in.period)
		}
		_, s.IncurredClaims[1], _ = in.experienceBy(claimsOf, "outstanding_claims", nil, nil)
		for _, l := range in.lines {
			x, ok := lines[l]
			if !ok || len(in.unitLines[l]) == 0 {
				continue
			}
			total := 0.0
			for _, other := range in.unitLines[l] {
				total += claimsOf(other)
			}
			if total == 0 {
				s.IncurredClaims[1] += x / float64(len(in.unitLines[l]))
			}
		}
	}
	it[IFRS17OutstandingClaims] = s.IncurredClaims[1]
	// A close giving no outstanding claims after one that had some keeps
	// the measure (none carried) and says so once (owner, 2026-12-10).
	if s.IncurredClaims[0] != 0 && in.prior != "" && !in.actualGiven("actuals", "outstanding_claims") {
		info = append(info, IFRS17NoOutstandingClaimsText(in.prior))
	}
	pvAcq := val(in.fcf+"."+IFRS17Acquisition, "")
	oci := 0.0
	if in.oci {
		oci = FC - FL
	}
	ociOpen := val(in.self+"."+IFRS17OCIAccumulated+"@"+plan.RungOpening, IFRS17OCIAccumulated)
	// The CSM's expected release by band (109).
	if cu := val(in.fcf+"."+IFRS17CoverageUnitsFuture, ""); cu != 0 {
		for i, b := range IFRS17CUBands {
			s.Bands[i] = csm * val(in.fcf+"."+b, "") / cu
		}
	}
	defer func() { it[IFRS17OCIAccumulated] = oci }()
	_, hasCSM := in.scalar(in.self+"@opening", in.self)
	_, hasLC := in.scalar(in.self+"."+IFRS17LossComponent+"@opening", IFRS17LossComponent)
	_, hasGiven := in.scalar(in.openings, "csm")
	_, hasGivenLC := in.scalar(in.openings, IFRS17LossComponent)
	switch {
	case v.Initial && in.startsFresh():
		// A fresh start: the whole measurement is the opening of the
		// group; no result of the period.
		s.Kind = IFRS17KindFresh
		it[IFRS17AcqUnrecovered] = pvAcq
		s.Recon100 = []IFRS17Row{{Row: RowOpening}, {Row: RowFresh, Values: [3]float64{FC + R + csm - lc, lc, 0}}, {Row: RowClosing, Values: [3]float64{FC + R + csm - lc, lc, 0}}}
		s.Recon101 = []IFRS17Row{{Row: RowOpening}, {Row: RowFresh, Values: [3]float64{FC, R, csm}}, {Row: RowClosing, Values: [3]float64{FC, R, csm}}}
		oci = 0
		if in.oci {
			oci = FC - FL
		}
		return info
	case v.Initial:
		s.Kind = IFRS17KindInitial
		terms, _ := in.cashBeforeTerms(false)
		cash := map[string]float64{}
		p0 := 0.0
		cashT := map[string][]float64{}
		principal := 0.0 // the investment components in the claims paid
		var p0T []float64
		for _, t := range terms {
			cash[t.item] += t.value
			p0 += t.value
			cashT[t.item] = append(cashT[t.item], t.value)
			p0T = append(p0T, t.value)
			principal += t.principal
		}
		if principal != 0 {
			for _, of := range in.zeroClaims(0, true) {
				info = append(info, IFRS17ZeroClaimsText(of))
			}
		}
		loss := it[IFRS17CSMLossOnOnerous]
		it[IFRS17AcqUnrecovered] = -cash["acquisition"] + pvAcq
		s.Onerous = loss
		s.Finance = FC - FL
		s.FinanceOCI = oci
		s.FinancePL = s.Finance - s.FinanceOCI
		// The CSM less the loss component is −(F + R − P₀) (rollCSM).
		margin := cat(p0T, []float64{-FL, -R})
		s.Recon100 = []IFRS17Row{
			{Row: RowOpening},
			{Row: RowOnerous, Values: [3]float64{0, loss, 0}},
			{Row: RowFinance, Values: [3]float64{s.Finance, 0, 0}, Terms: [3][]float64{{FC, -FL}}},
			{Row: RowPremiums, Values: [3]float64{cash["premiums"], 0, 0}, Terms: [3][]float64{cashT["premiums"]}},
			{Row: RowAcqPaid, Values: [3]float64{cash["acquisition"], 0, 0}, Terms: [3][]float64{cashT["acquisition"]}},
			{Row: RowClaimsPaid, Values: [3]float64{cash["claims"] + principal, 0, 0}, Terms: [3][]float64{cat(cashT["claims"], []float64{principal})}},
			{Row: RowExpensesPaid, Values: [3]float64{cash["expenses"], 0, 0}, Terms: [3][]float64{cashT["expenses"]}},
			{Row: RowClosing, Values: [3]float64{FC + R + csm - lc, lc, 0}, Terms: [3][]float64{cat([]float64{FC, R}, margin)}},
		}
		if principal != 0 {
			s.Recon100 = slices.Insert(s.Recon100, len(s.Recon100)-1, IFRS17Row{Row: RowInvCompPaid, Values: [3]float64{0 - principal, 0, 0}})
		}
		s.Recon101 = []IFRS17Row{
			{Row: RowOpening},
			{Row: RowNewContracts, Values: [3]float64{FL - p0, R, csm}, Terms: [3][]float64{cat([]float64{FL}, neg(p0T))}},
			{Row: RowFinance, Values: [3]float64{FC - FL, 0, 0}, Terms: [3][]float64{{FC, -FL}}},
			{Row: RowCashFlows, Values: [3]float64{p0, 0, 0}, Terms: [3][]float64{p0T}},
			{Row: RowClosing, Values: [3]float64{FC, R, csm}},
		}
		prem, out := val(in.fcf+"."+IFRS17Premiums, ""), val(in.fcf+"."+IFRS17Outflows, "")
		loans := FL - out + prem
		s.Recognized = &IFRS17Recognized{Outflows: out - pvAcq + loans, Acquisition: pvAcq, Inflows: prem, RA: R, CSM: csm, CashBefore: p0, Loss: loss}
		return info
	case !hasCSM && !hasLC && (hasGiven || hasGivenLC) && !in.ladder:
		s.Kind = IFRS17KindOpened
	}
	fl, have := onRungs(func(r string) (float64, bool) { return in.scalar(in.fcf+"@"+r, in.fcf) })
	ra, _ := onRungs(func(r string) (float64, bool) { return in.scalar(in.ra+"@"+r, in.ra) })
	if s.Kind == IFRS17KindOpened || !in.ladder || !have {
		// No analysis of change: the CSM's accretion and release only, not
		// reconciled.
		s.Kind = IFRS17KindOpened
		s.LRC = FC + R + csm
		s.CSMRelease = it[IFRS17CSMRelease]
		s.Finance = it[IFRS17CSMAccretion]
		s.FinanceOCI = oci - ociOpen
		s.FinancePL = s.Finance - s.FinanceOCI
		it[IFRS17AcqUnrecovered] = pvAcq
		return info
	}
	s.Kind = IFRS17KindExisting
	n := v.Months
	// The period's expected amounts (the prior close's paths).
	E := func(part string) float64 { return pathSum(in.openingPath(in.unit, part), n) }
	Ep, Ec, Eic, Ee, Ea, El := E(IFRS17Premiums), E(IFRS17Claims), E(IFRS17InvestmentComponent), E(IFRS17Expenses), E(IFRS17Acquisition), E(IFRS17Loans)
	hasPaths := in.reads[in.fcf+"."+IFRS17Premiums+"@"+plan.RungOpening] != nil
	// The period's actual amounts of the group's contracts recognized
	// before (the records issued in the period take their share of each
	// line's row first, as P₀ does); blank, the expected.
	newShare, acqShare := in.joinerShares()
	lessNew := func(l string, row float64) float64 { return row - newShare[l]*row }
	lessNewAcq := func(l string, row float64) float64 { return row - acqShare[l]*row }
	said := map[string]bool{}
	note := func(lines []string, what string) {
		for _, l := range lines {
			if !said[l+what] {
				said[l+what] = true
				info = append(info, IFRS17ExpectedAmountsText(l, what))
			}
		}
	}
	var Ap, ApX, Aic, Ac, Ae, Aacq float64
	if hasPaths {
		var lines []string
		_, Ap, lines = in.experience(IFRS17Premiums, "premiums", true, n)
		if !in.future {
			for _, l := range lines {
				info = append(info, IFRS17ExpectedPremiumsText(l))
			}
		}
		_, Aic, lines = in.investmentExperience(n)
		note(lines, "investment components")
		blankComponents := len(lines) > 0
		of := func(parts ...string) func(string) float64 {
			return func(unit string) float64 {
				x := 0.0
				for _, p := range parts {
					x += pathSum(in.openingPath(unit, p), n)
				}
				return x
			}
		}
		grossClaims := of(IFRS17Claims, IFRS17InvestmentComponent)
		_, Ac, lines = in.experienceBy(grossClaims, "claims", nil, lessNew)
		note(lines, "claims")
		_, Ae, lines = in.experienceBy(of(IFRS17Expenses), "expenses", nil, lessNew)
		note(lines, "expenses")
		_, Aacq, lines = in.experienceBy(of(IFRS17Acquisition), "acquisition", nil, lessNewAcq)
		note(lines, "insurance acquisition cash flows")
		// A line's row none of its groups expects (experienceBy gives it
		// to no group, and the CSM does not take it): shared by the
		// groups' coverage units of the period, equal shares where they
		// have none; premiums the records took first, as experience does.
		ApX = in.unexpected(of(IFRS17Premiums), "premiums", "premiums", n, in.lessJoinersPaid, &info)
		Ac += in.unexpected(grossClaims, "claims", "claims", n, lessNew, &info)
		Ae += in.unexpected(of(IFRS17Expenses), "expenses", "expenses", n, lessNew, &info)
		Aacq += in.unexpected(of(IFRS17Acquisition), "acquisition", "insurance acquisition cash flows", n, lessNewAcq, &info)
		v.Open = append(in.unallocatedRepayments(n), in.negativeClaims(Ac, Aic)...)
		if blankComponents && Ac-Aic < -0.005 && in.sharesClaims() {
			info = append(info, IFRS17BlankComponentsText(GroupLabelWords(in.unit)))
		}
		for _, of := range in.zeroClaims(n, false) {
			info = append(info, IFRS17ZeroClaimsText(of))
		}
		shared, claimsToo := in.sharedByWeight(n)
		for i, l := range shared {
			info = append(info, IFRS17SharedByWeightText(claimsToo[i], l))
		}
	}
	Acx := Ac - Aic
	// The joiners' cash before the close (in the CSM's new item).
	J := map[string]float64{}
	JT := map[string][]float64{}
	var Jall []float64
	Jic := 0.0 // the investment components in the joiners' claims
	terms, _ := in.cashBeforeTerms(true)
	for _, t := range terms {
		J[t.item] += t.value
		JT[t.item] = append(JT[t.item], t.value)
		Jall = append(Jall, t.value)
		Jic += t.principal
	}
	Jsum := J["premiums"] + J["acquisition"] + J["claims"] + J["expenses"]
	PE, ICE := it[IFRS17CSMPremiumExp], it[IFRS17CSMInvCompExp]
	PEcur := 0.0
	if !in.future && hasPaths {
		PEcur = Ap - Ep
	}
	PEcur += ApX // premiums no group expects: current service, the CSM does not take them
	// The rungs' changes (future service at the locked-in curve).
	msL, nbL, elL, neL := fl["model_setup"]-fl[plan.RungOpening], fl["new_business"]-fl["expected"], fl["experience_liability"]-fl["new_business"], fl["non_economic"]-fl["experience_asset"]
	msR, nbR, elR, neR := ra["model_setup"]-ra[plan.RungOpening], ra["new_business"]-ra["expected"], ra["experience_liability"]-ra["new_business"], ra["non_economic"]-ra["experience_asset"]
	raExpired := ra["model_setup"] - ra["expected"]
	raOther := (ra["experience_asset"] - ra["experience_liability"]) + (R - ra["non_economic"])
	// The opening.
	FCo := val(in.fcfCurrent+"@"+plan.RungOpening, "")
	Ro := ra[plan.RungOpening]
	csmO, okO := in.scalar(in.self+"@opening", in.self)
	lcO, _ := in.scalar(in.self+"."+IFRS17LossComponent+"@opening", IFRS17LossComponent)
	if !okO {
		csmO = val(in.openings, "csm")
		lcO = val(in.openings, IFRS17LossComponent)
	}
	acc := it[IFRS17CSMAccretion]
	// The acquisition cash flows recovered in the period (B125), by
	// coverage units as the CSM, those of joining contracts added first.
	acqO := val(in.self+"."+IFRS17AcqUnrecovered+"@"+plan.RungOpening, IFRS17AcqUnrecovered)
	acqNB, okNB := in.scalar(in.fcf+"."+IFRS17Acquisition+"@new_business", "")
	acqExp, okExp := in.scalar(in.fcf+"."+IFRS17Acquisition+"@expected", "")
	dAcq := 0.0
	if okNB && okExp {
		dAcq = acqNB - acqExp
	}
	pre := acqO - J["acquisition"] + dAcq
	uFuture := val(in.fcf+"."+IFRS17CoverageUnitsFuture, "")
	units := in.periodUnits(n, uFuture)
	rec := pre
	if units+uFuture != 0 {
		rec = pre * units / (units + uFuture)
	}
	it[IFRS17AcqRecovery] = rec
	it[IFRS17AcqUnrecovered] = pre - rec
	// Insurance finance income or expenses (87, B128–B130): the change in
	// the fulfillment cash flows at current rates not from future service
	// at the locked-in curve and not the period's expected cash flows,
	// and the CSM's accretion.
	Eout := Ec + Eic + Ee + Ea + El
	fin := (FC - FCo) - (msL + nbL + elL + neL) + (Eout - Ep) + acc
	s.ExpectedClaimsExpenses = Ec + Ee
	s.LCRA = it[IFRS17CSMLCAllocRA]
	s.LCClaimsExpenses = it[IFRS17CSMLCAllocation] - s.LCRA
	s.RAChange = raExpired - raOther
	s.CSMRelease = it[IFRS17CSMRelease]
	s.AcqRecovery = rec
	s.PremiumExperience = PEcur
	s.Claims, s.Expenses, s.AcqExperience = Acx, Ae, Aacq-Ea
	s.Onerous = it[IFRS17CSMLossOnOnerous] - it[IFRS17CSMLCReversal]
	s.LCAllocation = it[IFRS17CSMLCAllocation]
	s.Finance = fin
	s.FinanceOCI = oci - ociOpen
	s.FinancePL = fin - s.FinanceOCI
	rev := s.Revenue()
	// The exact terms each row rounds: the rungs' values, the expected
	// and actual amounts, the CSM step's items (rollCSM's own arithmetic:
	// its future-service items are the rungs' F + R changes, the premium
	// and investment component experience the actual less the expected).
	d := func(x map[string]float64, a, b string) []float64 { return []float64{x[a], -x[b]} }
	msLt, nbLt, elLt, neLt := d(fl, "model_setup", plan.RungOpening), d(fl, "new_business", "expected"), d(fl, "experience_liability", "new_business"), d(fl, "non_economic", "experience_asset")
	msRt, nbRt, elRt, neRt := d(ra, "model_setup", plan.RungOpening), d(ra, "new_business", "expected"), d(ra, "experience_liability", "new_business"), d(ra, "non_economic", "experience_asset")
	raExpT := d(ra, "model_setup", "expected")
	raOtherT := []float64{ra["experience_asset"], -ra["experience_liability"], R, -ra["non_economic"]}
	PEt, ICEt, PEcurT := []float64{PE}, []float64{ICE}, []float64(nil)
	if hasPaths {
		ICEt = []float64{Eic, -Aic}
		if in.future {
			PEt = []float64{Ap, -Ep}
		} else {
			PEcurT = []float64{Ap, -Ep}
		}
		PEcurT = append(PEcurT, ApX)
	}
	AcxT := []float64{Ac, -Aic}
	St := cat(neg(cat(nbLt, nbRt)), Jall, neg(cat(msLt, msRt)), neg(cat(elLt, elRt)), neg(cat(neLt, neRt)), PEt, ICEt)
	loss, reversal, lcA := it[IFRS17CSMLossOnOnerous], it[IFRS17CSMLCReversal], it[IFRS17CSMLCAllocation]
	csmT := cat([]float64{csmO, acc}, St, []float64{-reversal, loss, -it[IFRS17CSMRelease]})
	lcT := []float64{lcO, -reversal, loss, -lcA}
	revT := cat([]float64{Ec, Ee, -lcA, s.LCRA}, raExpT, neg(raOtherT), []float64{-s.LCRA, it[IFRS17CSMRelease], rec}, PEcurT)
	finT := cat([]float64{FC, -FCo}, neg(cat(msLt, nbLt, elLt, neLt)), []float64{Ec, Eic, Ee, Ea, El, -Ep, acc})
	s.Recon100 = []IFRS17Row{
		{Row: RowOpening, Values: [3]float64{FCo + Ro + csmO - lcO, lcO, 0}, Terms: [3][]float64{{FCo, Ro, csmO, -lcO}}},
		{Row: RowRevenue, Values: [3]float64{-rev, 0, 0}, Terms: [3][]float64{neg(revT)}},
		{Row: RowIncurred, Values: [3]float64{0, 0, Acx + Ae}, Terms: [3][]float64{2: cat(AcxT, []float64{Ae})}},
		{Row: RowAcqAmortization, Values: [3]float64{rec, 0, 0}},
		{Row: RowAcqExperience, Values: [3]float64{Aacq - Ea, 0, 0}, Terms: [3][]float64{{Aacq, -Ea}}},
		{Row: RowOnerous, Values: [3]float64{0, s.Onerous, 0}, Terms: [3][]float64{1: {loss, -reversal}}},
		{Row: RowLCAllocation, Values: [3]float64{0, -s.LCAllocation, 0}},
		{Row: RowFinance, Values: [3]float64{fin, 0, 0}, Terms: [3][]float64{finT}},
		{Row: RowInvComponents, Values: [3]float64{-Aic, 0, Aic}},
		{Row: RowPremiums, Values: [3]float64{Ap + ApX + J["premiums"], 0, 0}, Terms: [3][]float64{cat([]float64{Ap, ApX}, JT["premiums"])}},
		{Row: RowAcqPaid, Values: [3]float64{-Aacq + J["acquisition"], 0, 0}, Terms: [3][]float64{cat([]float64{-Aacq}, JT["acquisition"])}},
		{Row: RowClaimsPaid, Values: [3]float64{J["claims"] + Jic, 0, -Acx}, Terms: [3][]float64{cat(JT["claims"], []float64{Jic}), nil, neg(AcxT)}},
		{Row: RowInvCompPaid, Values: [3]float64{0 - Jic, 0, -Aic}},
		{Row: RowExpensesPaid, Values: [3]float64{J["expenses"], 0, -Ae}, Terms: [3][]float64{JT["expenses"]}},
		{Row: RowLoans, Values: [3]float64{-El, 0, 0}},
		{Row: RowClosing, Values: [3]float64{FC + R + csm - lc, lc, 0}, Terms: [3][]float64{cat([]float64{FC, R}, csmT, neg(lcT)), lcT}},
	}
	// 101: the CSM's change from S (its future-service items) is shared
	// between the contracts joining and the changes in estimates by their
	// shares of S; the part that goes to the loss component is the
	// onerous row's.
	S := it[IFRS17CSMNew] + it[IFRS17CSMModelSetup] + it[IFRS17CSMExperience] + it[IFRS17CSMNonEconomic] + PE + ICE
	dS := S + it[IFRS17CSMLossOnOnerous] - it[IFRS17CSMLCReversal]
	dSt := cat(St, []float64{loss, -reversal})
	cNB := 0.0
	if S != 0 {
		cNB = dS * it[IFRS17CSMNew] / S
	}
	cash := (Ap + ApX + J["premiums"]) - Aacq + J["acquisition"] - Acx - Aic + J["claims"] - Ae + J["expenses"] - El
	cashT := cat([]float64{Ap, ApX}, JT["premiums"], []float64{-Aacq}, JT["acquisition"], neg(AcxT), []float64{-Aic}, JT["claims"], []float64{-Ae}, JT["expenses"], []float64{-El})
	s.Recon101 = []IFRS17Row{
		{Row: RowOpening, Values: [3]float64{FCo, Ro, csmO}},
		{Row: RowNewContracts, Values: [3]float64{nbL - Jsum, nbR, cNB}, Terms: [3][]float64{cat(nbLt, neg(Jall)), nbRt}},
		{Row: RowAdjustCSM, Values: [3]float64{msL + elL + neL - PE - ICE - s.Onerous, msR + elR + neR, dS - cNB},
			Terms: [3][]float64{cat(msLt, elLt, neLt, neg(PEt), neg(ICEt), []float64{-loss, reversal}), cat(msRt, elRt, neRt), cat(dSt, []float64{-cNB})}},
		{Row: RowNotAdjustCSM, Values: [3]float64{s.Onerous, 0, 0}, Terms: [3][]float64{{loss, -reversal}}},
		{Row: RowCSMRelease, Values: [3]float64{0, 0, -it[IFRS17CSMRelease]}},
		{Row: RowRAExpired, Values: [3]float64{0, -raExpired, 0}, Terms: [3][]float64{1: neg(raExpT)}},
		{Row: RowRAOther, Values: [3]float64{0, raOther, 0}, Terms: [3][]float64{1: raOtherT}},
		{Row: RowExperience, Values: [3]float64{(Acx - Ec) + (Ae - Ee) + (Aacq - Ea) - PEcur, 0, 0}, Terms: [3][]float64{cat(AcxT, []float64{-Ec, Ae, -Ee, Aacq, -Ea}, neg(PEcurT))}},
		{Row: RowFinance, Values: [3]float64{fin - acc, 0, acc}, Terms: [3][]float64{cat(finT, []float64{-acc})}},
		{Row: RowCashFlows, Values: [3]float64{cash, 0, 0}, Terms: [3][]float64{cashT}},
		{Row: RowClosing, Values: [3]float64{FC, R, csm}, Terms: [3][]float64{2: csmT}},
	}
	// Contracts joining the group (107).
	premNB, ok1 := in.scalar(in.fcf+"."+IFRS17Premiums+"@new_business", "")
	premExp, ok2 := in.scalar(in.fcf+"."+IFRS17Premiums+"@expected", "")
	if ok1 && ok2 && (nbL != 0 || nbR != 0 || Jsum != 0) {
		dPrem := premNB - premExp
		s.Recognized = &IFRS17Recognized{Outflows: nbL + dPrem - dAcq, Acquisition: dAcq, Inflows: dPrem, RA: nbR, CSM: cNB, CashBefore: Jsum, Loss: -it[IFRS17CSMNew] + cNB}
	}
	return info
}

// joinerShares are, by line, the share of each actuals row (newShare) and
// of the acquisition row (acqShare) that the records issued in the period
// take first, as P₀ does (cashBeforeTerms); the groups recognized before
// take the rest.
func (in csmInputs) joinerShares() (newShare, acqShare map[string]float64) {
	newShare, acqShare = map[string]float64{}, map[string]float64{}
	_, _, premRows := in.actual("premiums")
	for _, l := range in.lines {
		p, given := premRows[l]
		switch {
		case !given || p == 0:
			// No premiums row, or premiums entered as zero (a zero is
			// zero: no share of the claims and expenses rows): the records
			// take their share of the acquisition row alone, as P₀ does
			// (noPremiumRowShare).
			acqShare[l] = in.noPremiumRowShare(l, in.recs.linePaid[l])
		default:
			newShare[l] = in.recs.linePaid[l] / p
			if p > 0 && newShare[l] > 1 {
				newShare[l] = 1 // the records take at most the line's row
			}
			acqShare[l] = newShare[l]
		}
	}
	return newShare, acqShare
}

// unallocatedRepayments are the open items of the group's lines whose
// investment components investmentExperience gives to no group: a row, more
// than the joining contracts' share, that none of several groups expected.
func (in csmInputs) unallocatedRepayments(n int) []string {
	_, _, rows := in.actual("investment_components")
	var out []string
	for _, l := range in.lines {
		if in.unallocated(l, n) {
			out = append(out, IFRS17UnallocatedRepaymentText(l, in.lessJoinersPrincipal(l, rows[l]), len(in.recognizedBefore(l))))
		}
	}
	return out
}

// negativeClaims are the open items of a group whose actuals, both items
// given, leave its insurance claims below zero (85; owner, 2026-12-24): the
// rows that give more investment components than the claims containing them
// (componentsAboveClaims), else the group left with less claims than the
// investment components in them, one item given for it and the other for its
// line (both given for the line are shared by one weight). Investment
// components of 0 contradict no claims, a net reversal's included.
func (in csmInputs) negativeClaims(claims, investment float64) []string {
	if in.held {
		return nil
	}
	if out := in.componentsAboveClaims(); len(out) > 0 {
		return out
	}
	_, own, rows := in.actual("investment_components")
	if (!own && len(rows) == 0) || investment <= 0 || investment-claims <= 0.005 {
		return nil
	}
	sole := !slices.ContainsFunc(in.lines, func(l string) bool { return len(in.recognizedBefore(l)) > 1 })
	return []string{IFRS17NegativeClaimsText(GroupLabelWords(in.unit), claims, investment, sole)}
}

// componentsAboveClaims are the open items of the actuals rows the group
// takes that give investment components above zero and more than the claims:
// its own two, or a line's two. A blank or a zero contradicts nothing.
func (in csmInputs) componentsAboveClaims() []string {
	investment, ownInvestment, rows := in.actual("investment_components")
	claims, ownClaims, claimRows := in.actual("claims")
	var out []string
	switch {
	case ownInvestment && ownClaims:
		if investment > 0 && investment-claims > 0.005 {
			out = append(out, IFRS17ComponentsAboveClaimsText(GroupLabelWords(in.unit), claims, investment))
		}
	case !ownInvestment && !ownClaims:
		for _, l := range in.lines {
			row, given := rows[l]
			gross, both := claimRows[l]
			if given && both && row > 0 && row-gross > 0.005 {
				out = append(out, IFRS17ComponentsAboveClaimsText(l, gross, row))
			}
		}
	}
	return out
}

// sharesClaims reports whether the group takes its claims from a line's row
// that several groups recognized before share.
func (in csmInputs) sharesClaims() bool {
	_, own, rows := in.actual("claims")
	return !own && !in.held && slices.ContainsFunc(in.lines, func(l string) bool {
		_, given := rows[l]
		return given && len(in.recognizedBefore(l)) > 1
	})
}

// recognizedBefore are the line l's groups recognized before this close (a
// group with nothing at the prior close is new). The group itself counts
// as one: it asks only when it was.
func (in csmInputs) recognizedBefore(l string) []string {
	var out []string
	for _, o := range in.unitLines[l] {
		if o == in.unit || in.opening[o] != nil {
			out = append(out, o)
		}
	}
	return out
}

// unexpected is the group's share of each of its lines' rows of item
// (by lineRow) that none of the line's groups expects over the n months
// (expectedOf; experienceBy gives such a row to no group): by the groups'
// coverage units of the period, equal shares where they have none, among
// the groups recognized before; each line said once in info. None where
// the group has its own row.
func (in csmInputs) unexpected(expectedOf func(unit string) float64, item, what string, n int, lineRow func(string, float64) float64, info *[]string) float64 {
	_, hasG, rows := in.actual(item)
	if hasG {
		return 0
	}
	unitsOf := func(unit string) float64 { return pathSum(in.openingPath(unit, IFRS17CoverageUnitsFuture), n) }
	x := 0.0
	for _, l := range in.lines {
		row, ok := rows[l]
		if !ok {
			continue
		}
		row = lineRow(l, row)
		expected, units := 0.0, 0.0
		for _, o := range in.unitLines[l] {
			expected += expectedOf(o)
		}
		before := in.recognizedBefore(l)
		for _, o := range before {
			units += unitsOf(o)
		}
		if expected != 0 || row == 0 || len(before) == 0 {
			continue
		}
		if units != 0 {
			x += row * unitsOf(in.unit) / units
		} else {
			x += row / float64(len(before))
		}
		if text := IFRS17UnexpectedSharedText(l, what, units == 0); !slices.Contains(*info, text) {
			*info = append(*info, text)
		}
	}
	return x
}

// The levels of the statements' rows (IP1 §4.8): a cohort, a product
// inside a block whose cohorts are by product type (the statement only), a
// block (IFRS17NoBlock for the products in no block), a treaty's cohorts of
// reinsurance held, and a legal entity.
const (
	IFRS17LevelCohort  = "cohort"
	IFRS17LevelProduct = "product"
	IFRS17LevelBlock   = "block"
	IFRS17LevelTreaty  = "treaty"
	IFRS17LevelEntity  = "entity"
)

// IFRS17Statements are a close's statements of contracts issued from its
// report, the cohorts the CSM step valued summed (IP1 §4.8), place giving
// a line's block and entity: ifrs17_statement.csv's rows (one per block,
// and per product inside a block whose cohorts are by product type; one
// per treaty of reinsurance held; then each entity's total),
// ifrs17_reconciliation.csv's (per cohort, per block or treaty and per
// entity, each level checked to close) and ifrs17_disclosures.csv's (per
// block or treaty and per entity), and what sign-off waits for: the
// cohorts' open items on their actual amounts (IFRS17CSMValues.Open), and
// a cohort, block, treaty or entity whose reconciliation does not close
// (the program is wrong, not an input). None when no cohort was valued.
func IFRS17Statements(rep *rungraph.Report, place func(line string) (block, entity string)) (statement, reconciliation, disclosures [][]string, open []MissingInput) {
	type group struct {
		id                                               string
		v                                                *IFRS17CSMValues
		entity, block, product, issueYear, profitability string
	}
	coverageOf := func(v *IFRS17CSMValues) string {
		if v.Held {
			return IFRS17CoverageHeld
		}
		return IFRS17CoverageIssue
	}
	var groups []group
	for _, n := range rep.Nodes {
		if strings.HasPrefix(n.ID, "aoc/") {
			continue
		}
		if out, ok := rep.Output(n.ID); ok {
			if r, ok := out.(*Result); ok && r.NotComputed == "" && r.IFRS17CSM != nil && r.IFRS17CSM.Statement != nil {
				v := r.IFRS17CSM
				entity, block, product, year, prof := v.place(place)
				groups = append(groups, group{n.ID, v, entity, block, product, year, prof})
			}
		}
	}
	if len(groups) == 0 {
		return nil, nil, nil, nil
	}
	slices.SortFunc(groups, func(a, b group) int { return strings.Compare(a.v.Unit, b.v.Unit) })
	basis := func(id string) string { b, _, _ := strings.Cut(id, "/"); return b }
	type key struct{ level, entity, block, product, issueYear, profitability, coverage string }
	// levelsOf are the rows a cohort is summed into: its own, its
	// product's (in a block by product type), its block's or treaty's and
	// its entity's.
	levelsOf := func(g group) []key {
		cov := coverageOf(g.v)
		out := []key{{IFRS17LevelCohort, g.entity, g.block, g.product, g.issueYear, g.profitability, cov}}
		blockLevel := IFRS17LevelBlock
		if g.v.Held {
			blockLevel = IFRS17LevelTreaty
		} else if g.product != "" {
			out = append(out, key{IFRS17LevelProduct, g.entity, g.block, g.product, "", "", cov})
		}
		return append(out, key{blockLevel, g.entity, g.block, "", "", "", cov}, key{IFRS17LevelEntity, g.entity, "", "", "", "", cov})
	}
	type port struct {
		label                              string // a cohort's label
		shown                              string // a cohort's profitability as shown (shownProfitability)
		r100, r101                         map[string][3]float64
		t100, t101                         map[string][3][]float64 // the rows' exact terms
		incurredClaimsOT, incurredClaimsCT []float64
		rev, exp, pl, oci                  float64
		lrc                                float64
		incurredClaimsO, incurredClaimsC   float64
		first                              bool
		ra                                 map[string]string
		correlated                         bool
		confidence                         *float64
		revParts                           [5]float64
		rec                                [2]IFRS17Recognized
		hasRec                             [2]bool
		bands                              [7]float64
		opened                             int
		basis                              string
		ociLines                           []string
		onerous                            float64 // reinsurance held's recoveries of underlying losses and their reversals
	}
	ports := map[key]*port{}
	var order []key
	f := vm20CSVText
	for _, g := range groups {
		s := g.v.Statement
		for _, what := range g.v.Open {
			// A product's, said by each of its cohorts, once.
			if in := (MissingInput{Basis: basis(g.id), What: what}); !slices.ContainsFunc(open, func(x MissingInput) bool { return x.Basis == in.Basis && x.What == in.What }) {
				open = append(open, in)
			}
		}
		if IFRS17StatementHook != nil {
			IFRS17StatementHook(g.v.Unit, s)
		}
		for _, k := range levelsOf(g) {
			p := ports[k]
			if p == nil {
				p = &port{r100: map[string][3]float64{}, r101: map[string][3]float64{}, t100: map[string][3][]float64{}, t101: map[string][3][]float64{}, ra: map[string]string{}, basis: basis(g.id)}
				if k.level == IFRS17LevelCohort {
					p.label, p.shown = g.v.Unit, g.v.shownProfitability(g.profitability)
				}
				ports[k] = p
				order = append(order, k)
			}
			p.first = p.first || s.First
			p.incurredClaimsO += s.IncurredClaims[0]
			p.incurredClaimsC += s.IncurredClaims[1]
			p.incurredClaimsOT = append(p.incurredClaimsOT, s.IncurredClaims[0])
			p.incurredClaimsCT = append(p.incurredClaimsCT, s.IncurredClaims[1])
			for l, m := range g.v.RAFacts.Methods {
				p.ra[l] = m
			}
			p.correlated = p.correlated || g.v.RAFacts.Correlated
			if g.v.RAFacts.Confidence != nil {
				p.confidence = g.v.RAFacts.Confidence
			}
			if s.Kind == IFRS17KindOpened {
				p.opened++
			}
			// The cohort's rows, summed (each level's checked to close below).
			lrcC := 0.0
			for i, rows := range [][]IFRS17Row{s.Recon100, s.Recon101} {
				if len(rows) == 0 {
					continue
				}
				for _, r := range rows {
					m, mt := p.r100, p.t100
					if i == 1 {
						m, mt = p.r101, p.t101
					}
					x, xt := m[r.Row], mt[r.Row]
					for c := range 3 {
						x[c] += r.Values[c]
						xt[c] = append(xt[c], r.termsOf(c)...)
					}
					m[r.Row], mt[r.Row] = x, xt
				}
				if i == 1 {
					last := rows[len(rows)-1].Values
					lrcC = last[0] + last[1] + last[2]
				}
			}
			if len(s.Recon101) == 0 {
				// Opened from imported balances: not reconciled, but
				// measured; anything else without a closing row is not
				// computed.
				lrcC = math.NaN()
				if s.Kind == IFRS17KindOpened {
					lrcC = s.LRC
				}
			}
			p.lrc += lrcC
			p.rev += s.Revenue()
			p.exp += s.ServiceExpenses()
			p.pl += s.FinancePL
			p.oci += s.FinanceOCI
			p.revParts[0] += s.ExpectedClaimsExpenses - s.LCClaimsExpenses
			p.revParts[1] += s.RAChange - s.LCRA
			p.revParts[2] += s.CSMRelease
			p.revParts[3] += s.PremiumExperience
			p.revParts[4] += s.AcqRecovery
			p.onerous += s.Onerous
			if r := s.Recognized; r != nil {
				// Onerous by the measurement at recognition (a loss), not by
				// the group's label.
				i := 0
				if r.Loss > 0 {
					i = 1
				}
				p.hasRec[i] = true
				x := &p.rec[i]
				x.Outflows += r.Outflows
				x.Acquisition += r.Acquisition
				x.Inflows += r.Inflows
				x.RA += r.RA
				x.CSM += r.CSM
				x.CashBefore += r.CashBefore
				x.Loss += r.Loss
			}
			for i := range s.Bands {
				p.bands[i] += s.Bands[i]
			}
			if s.OCI {
				p.ociLines = append(p.ociLines, g.v.Lines...)
			}
		}
	}
	// The rows in order: by entity, contracts issued before reinsurance
	// held, each entity's own rows after its blocks' (its products in no
	// block after its declared blocks), each block's after
	// its products' and cohorts', each product's after its cohorts'.
	covRank := map[string]int{IFRS17CoverageIssue: 0, IFRS17CoverageHeld: 1}
	last := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(order, func(a, b key) int {
		return cmp.Or(strings.Compare(a.entity, b.entity), cmp.Compare(covRank[a.coverage], covRank[b.coverage]),
			cmp.Compare(last(a.level == IFRS17LevelEntity), last(b.level == IFRS17LevelEntity)),
			cmp.Compare(last(a.block == IFRS17NoBlock), last(b.block == IFRS17NoBlock)), strings.Compare(a.block, b.block),
			cmp.Compare(last(a.level == IFRS17LevelBlock || a.level == IFRS17LevelTreaty), last(b.level == IFRS17LevelBlock || b.level == IFRS17LevelTreaty)),
			strings.Compare(a.product, b.product), cmp.Compare(last(a.level == IFRS17LevelProduct), last(b.level == IFRS17LevelProduct)),
			strings.Compare(a.issueYear, b.issueYear), strings.Compare(a.profitability, b.profitability))
	})
	// subject is a level's row set in words, for a defect.
	subject := func(k key, p *port) string {
		switch k.level {
		case IFRS17LevelCohort:
			w := GroupLabelWords(p.label)
			if shown, ok := IFRS17NotOnerousWords(p.label); ok && p.shown == IFRS17NotOnerous {
				w = strings.Replace(w, IFRS17CohortWords(p.label), shown, 1) // as the measure shows it
			}
			return w
		case IFRS17LevelBlock:
			if k.block == IFRS17NoBlock {
				return "the products in no block of the legal entity " + k.entity
			}
			return "the block " + k.block + " of the legal entity " + k.entity
		case IFRS17LevelTreaty:
			return "the reinsurance held under the treaty " + k.block + " of the legal entity " + k.entity
		}
		w := "the legal entity " + k.entity
		if k.coverage == IFRS17CoverageHeld {
			w += "'s reinsurance held"
		}
		return w
	}
	// Each level: its outstanding claims (the liability for incurred
	// claims), the statement, the reconciliations and the disclosures.
	type totals struct{ assets, liabilities float64 }
	type entityKey struct{ entity, coverage string }
	entityTotals := map[entityKey]*totals{}
	// netText is an amount, blank when it is not computed.
	netText := func(x float64) string {
		if math.IsNaN(x) {
			return ""
		}
		return f(x)
	}
	for _, k := range order {
		p := ports[k]
		held := k.coverage == IFRS17CoverageHeld
		cov := k.coverage
		words := func(row string) string {
			if w, ok := ifrs17HeldRowWords[row]; ok && held {
				return w
			}
			return row
		}
		past := p.incurredClaimsC - p.incurredClaimsO
		r100, t100 := p.r100, p.t100
		if p.first {
			r100[RowIncurredClaimsFirst] = [3]float64{0, 0, p.incurredClaimsC}
			t100[RowIncurredClaimsFirst] = [3][]float64{2: p.incurredClaimsCT}
			past = 0
		} else {
			o, ot := r100[RowOpening], t100[RowOpening]
			o[2] += p.incurredClaimsO
			ot[2] = append(ot[2], p.incurredClaimsOT...)
			r100[RowOpening], t100[RowOpening] = o, ot
			r100[RowPastService] = [3]float64{0, 0, past}
			t100[RowPastService] = [3][]float64{2: cat(p.incurredClaimsCT, neg(p.incurredClaimsOT))}
		}
		c, ct := r100[RowClosing], t100[RowClosing]
		c[2] += p.incurredClaimsC
		ct[2] = append(ct[2], p.incurredClaimsCT...)
		r100[RowClosing], t100[RowClosing] = c, ct
		p.exp += past
		if p.opened == 0 && k.level != IFRS17LevelProduct {
			for i, order := range [][]string{ifrs17Rows100, ifrs17Rows101} {
				m, mt := r100, t100
				if i == 1 {
					m, mt = p.r101, p.t101
				}
				rows := make([]IFRS17Row, 0, len(m))
				for _, name := range order {
					if x, ok := m[name]; ok {
						rows = append(rows, IFRS17Row{Row: name, Values: x, Terms: mt[name]})
					}
				}
				for col := range 3 {
					if gap := closingGap(rows, col); gap != 0 {
						open = append(open, MissingInput{Basis: p.basis, What: IFRS17ReconcileDefectText(subject(k, p), map[int]string{0: "100", 1: "101"}[i], gap)})
					}
				}
			}
		}
		net := p.lrc + p.incurredClaimsC
		if held {
			net = 0 - net // reinsurance held's amounts are an asset's: shown in the liabilities' sign
		}
		asset, liability := 0.0, 0.0
		lrcText := f(p.lrc)
		if held {
			lrcText = f(0 - p.lrc)
		}
		switch {
		case math.IsNaN(net):
			// Not computed: the row's side is unknown, so both its
			// cells and both its entity's totals are blank (NaN), never
			// a partial sum.
			lrcText, asset, liability = "", math.NaN(), math.NaN()
		case net < 0:
			asset = -net
		default:
			liability = net
		}
		ek := entityKey{k.entity, cov}
		// The product and profitability in words (the Terms).
		prof := IFRS17ProfitabilityWords(k.profitability)
		if k.level == IFRS17LevelCohort {
			prof = p.shown // as the measure shows it
		}
		place := []string{k.entity, k.block, IFRS17ProductWords(k.product), k.issueYear, prof}
		switch k.level {
		case IFRS17LevelBlock, IFRS17LevelTreaty:
			// The entity's total sums its blocks' and treaties' sides.
			if entityTotals[ek] == nil {
				entityTotals[ek] = &totals{}
			}
			entityTotals[ek].assets += asset
			entityTotals[ek].liabilities += liability
		case IFRS17LevelEntity:
			t := entityTotals[ek]
			if t == nil {
				t = &totals{}
			}
			statement = append(statement, []string{"total", k.entity, "", "", cov, "", "", "", "", "", "", "", netText(t.assets), netText(t.liabilities)})
		}
		if k.level != IFRS17LevelCohort && k.level != IFRS17LevelEntity {
			if held {
				// The reinsurance result (86): the amounts recovered less the
				// allocation of the premiums paid, one net amount; the finance
				// income or expenses an expense when positive.
				statement = append(statement, []string{k.level, k.entity, k.block, IFRS17ProductWords(k.product), cov, "", "", f(p.exp - p.rev), f(0 - p.pl), f(0 - p.oci),
					lrcText, f(0 - p.incurredClaimsC), netText(asset), netText(liability)})
			} else {
				statement = append(statement, []string{k.level, k.entity, k.block, IFRS17ProductWords(k.product), cov, f(p.rev), f(p.exp), f(p.rev - p.exp), f(p.pl), f(p.oci),
					lrcText, f(p.incurredClaimsC), netText(asset), netText(liability)})
			}
		}
		if k.level == IFRS17LevelProduct {
			continue // the statement only
		}
		rec := func(row ...string) {
			reconciliation = append(reconciliation, append(append([]string{k.level}, place...), row...))
		}
		for _, name := range ifrs17Rows100 {
			if x, ok := r100[name]; ok {
				rec(cov, IFRS17Reconcile100, words(name), f(x[0]), f(x[1]), f(x[2]), "", "", "")
			}
		}
		for _, name := range ifrs17Rows101 {
			if x, ok := p.r101[name]; ok {
				rec(cov, IFRS17Reconcile101, words(name), "", "", "", f(x[0]), f(x[1]), f(x[2]))
			}
		}
		if p.opened > 0 {
			rec(cov, "", "Cohorts opened from imported balances with no prior close are not reconciled at this close.", "", "", "", "", "", "")
		}
		if held {
			rec(cov, "", IFRS17HeldSignText, "", "", "", "", "", "")
		}
		if k.level == IFRS17LevelCohort {
			continue // the reconciliations only
		}
		dis := func(row ...string) {
			disclosures = append(disclosures, append([]string{k.level, k.entity, k.block, cov}, row...))
		}
		d := func(section, item string, v float64, note string) { dis(section, item, f(v), note) }
		if held {
			const sRes = "Reinsurance result (86)"
			d(sRes, "Allocation of the premiums paid", p.rev, "The expected recoveries and other amounts from the reinsurer, the risk adjustment's change and the contractual service margin recognized.")
			d(sRes, "Amounts recovered from the reinsurer", p.exp, "Including the loss-recovery component's changes.")
			d(sRes, "Recoveries of losses on onerous underlying contracts and their reversals", p.onerous, "")
			d(sRes, "Reinsurance result", p.exp-p.rev, "")
			for i := range 2 {
				if !p.hasRec[i] {
					continue
				}
				r := p.rec[i]
				const section = "Cohorts of reinsurance held initially recognized in the period (107)"
				d(section, "Present value of the future amounts from the reinsurer", r.Outflows, "")
				d(section, "Present value of the future premiums paid to the reinsurer", r.Inflows, "")
				d(section, "Risk adjustment for non-financial risk (the risk transferred)", r.RA, "")
				d(section, "Contractual service margin", r.CSM, "")
				d(section, "Loss-recovery component", r.Loss, "")
			}
			const s109 = "Expected recognition of the CSM of reinsurance held in profit or loss (109)"
			total := 0.0
			for i, b := range p.bands {
				d(s109, IFRS17CUBandWords[i], b, "")
				total += b
			}
			d(s109, "Total", total, "The closing contractual service margin by each band's share of the cohort's discounted future coverage units: no future accretion and no contracts recognized later.")
			dis("Risk adjustment for non-financial risk (117, 119)", "Method", "",
				"The risk transferred: each underlying cohort's risk adjustment of the treaty's products gross less net of the treaty, on the same stresses, combined the same way.")
			continue
		}
		// 106: the analysis of revenue.
		const s106 = "Insurance revenue (106)"
		d(s106, "Expected claims and other insurance service expenses, less the loss component's share", p.revParts[0], "")
		d(s106, "Change in the risk adjustment for non-financial risk, less the loss component's share", p.revParts[1], "")
		d(s106, "Contractual service margin recognized for the services provided", p.revParts[2], "")
		d(s106, "Premium experience for current or past service", p.revParts[3], "")
		d(s106, "Recovery of insurance acquisition cash flows", p.revParts[4], "")
		d(s106, "Insurance revenue", p.rev, "")
		// 107: contracts initially recognized in the period.
		for i, what := range []string{"not onerous", "onerous"} {
			if !p.hasRec[i] {
				continue
			}
			r := p.rec[i]
			section := "Contracts initially recognized in the period (107), " + what
			d(section, "Present value of future cash outflows other than insurance acquisition cash flows", r.Outflows, "")
			d(section, "Insurance acquisition cash flows (present value)", r.Acquisition, "")
			d(section, "Present value of future cash inflows", r.Inflows, "")
			d(section, "Risk adjustment for non-financial risk", r.RA, "")
			d(section, "Contractual service margin", r.CSM, "")
			d(section, "Cash flows before the close", r.CashBefore, "Paid before the close by the contracts recognized, so not in the present values.")
			d(section, "Loss recognized", r.Loss, "")
		}
		// 109: the CSM's expected release.
		const s109 = "Expected recognition of the CSM in profit or loss (109)"
		total := 0.0
		for i, b := range p.bands {
			d(s109, IFRS17CUBandWords[i], b, "")
			total += b
		}
		d(s109, "Total", total, "The closing contractual service margin by each band's share of the cohort's discounted future coverage units: no future accretion and no contracts recognized later.")
		// 117 and 119: the risk adjustment.
		const sRA = "Risk adjustment for non-financial risk (117, 119)"
		for _, l := range slices.Sorted(func(yield func(string) bool) {
			for l := range p.ra {
				if !yield(l) {
					return
				}
			}
		}) {
			dis(sRA, "Method for "+l, "", raMethodWords(p.ra[l], p.correlated))
		}
		conf := ""
		confNote := "Not given."
		if p.confidence != nil {
			conf, confNote = f(*p.confidence), "As given."
		}
		dis(sRA, "Confidence level", conf, confNote)
		dis(sRA, "Change in the risk adjustment", "",
			"The whole change in the risk adjustment is in the insurance service result: splitting out its insurance finance part (paragraph 81) is not offered in this version.")
		if len(p.ociLines) > 0 {
			dis("Insurance finance income or expenses (88, 89)", "Other comprehensive income", "",
				"Insurance finance income or expenses are split: profit or loss takes the unwind at the locked-in curve and the CSM's accretion; other comprehensive income takes the rest.")
		}
	}
	return statement, reconciliation, disclosures, open
}

// IFRS17HeldSignText is the reconciliations' line for reinsurance held:
// its amounts are an asset's.
const IFRS17HeldSignText = "Reinsurance contracts held: the amounts are an asset's (positive is an asset): the remaining coverage column excludes the loss-recovery component, which the loss-recovery component column holds."

// ifrs17HeldRowWords are the reconciliations' rows in reinsurance held's
// words, where they differ.
var ifrs17HeldRowWords = map[string]string{
	RowRevenue:      "Allocation of the premiums paid to the reinsurer",
	RowIncurred:     "Amounts recovered for incurred claims and other expenses",
	RowOnerous:      "Recoveries of losses on onerous underlying contracts and their reversals",
	RowLCAllocation: "Loss-recovery component allocated to the release of the asset",
	RowPremiums:     "Premiums paid to the reinsurer",
	RowClaimsPaid:   "Amounts received from the reinsurer for claims",
	RowExpensesPaid: "Other amounts received from the reinsurer",
	RowNotAdjustCSM: "Changes in estimates that do not adjust the CSM (recoveries of underlying losses and their reversals)",
	RowCSMRelease:   "CSM recognized for the services received",
	RowRAExpired:    RowRAExpired + " (the risk transferred)",
	RowFinance:      "Finance income or expenses from reinsurance contracts held",
}

// IFRS17StatementFile, IFRS17ReconciliationFile and IFRS17DisclosuresFile
// are the close's statements of contracts issued (P19), written as
// ifrs17_cohorts.csv is; their headers are the columns.
const (
	IFRS17StatementFile      = "ifrs17_statement.csv"
	IFRS17ReconciliationFile = "ifrs17_reconciliation.csv"
	IFRS17DisclosuresFile    = "ifrs17_disclosures.csv"
)

// The statements' columns. Revenue is income and the service expenses and
// finance expenses are expenses, each positive; the liabilities are
// positive; a block's net position (the liability for remaining coverage
// plus incurred claims) is an asset when negative (78). The statement's
// row is its level (IFRS17LevelProduct, IFRS17LevelBlock,
// IFRS17LevelTreaty) or total; the reconciliations' and disclosures' level
// their first column.
var (
	IFRS17StatementHeader = []string{"row", "entity", "block", "product", "coverage", "insurance_revenue", "insurance_service_expenses", "insurance_service_result",
		"insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci", "liability_for_remaining_coverage", "liability_for_incurred_claims",
		"insurance_contract_assets", "insurance_contract_liabilities"}
	IFRS17ReconciliationHeader = []string{"level", "entity", "block", "product", "issue_year", "profitability", "coverage", "table", "row", "lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims",
		"pv_future_cash_flows", "risk_adjustment", "csm"}
	IFRS17DisclosuresHeader = []string{"level", "entity", "block", "coverage", "section", "item", "value", "note"}
)

// The reconciliations' rows in the order shown.
var (
	ifrs17Rows100 = []string{RowOpening, RowIncurredClaimsFirst, RowFresh, RowRevenue, RowIncurred, RowAcqAmortization, RowAcqExperience, RowOnerous, RowLCAllocation, RowPastService,
		RowFinance, RowInvComponents, RowPremiums, RowAcqPaid, RowClaimsPaid, RowInvCompPaid, RowExpensesPaid, RowLoans, RowClosing}
	ifrs17Rows101 = []string{RowOpening, RowFresh, RowNewContracts, RowAdjustCSM, RowNotAdjustCSM, RowCSMRelease, RowRAExpired, RowRAOther, RowExperience, RowFinance, RowCashFlows, RowClosing}
)

// closingGap is a reconciliation column's opening plus its rows less its
// closing, each row's own rounding taken out, exactly (as the movements'
// residual): 0 when the rows are their terms' sums, each rounded as
// computed, and chain from opening to closing. A row whose value is not
// its terms' sum rounded counts at its value.
func closingGap(rows []IFRS17Row, col int) float64 {
	sum := ExactSum()
	for _, r := range rows {
		v, t := r.Values[col], r.termsOf(col)
		x := ExactSum(v)
		if roundsTo(v, t) {
			x = ExactSum(t...)
		}
		if r.Row == RowClosing {
			sum.Sub(sum, x)
		} else {
			sum.Add(sum, x)
		}
	}
	gap, _ := sum.Float64()
	if gap == 0 && sum.Sign() != 0 {
		gap = math.Copysign(math.SmallestNonzeroFloat64, float64(sum.Sign()))
	}
	return gap
}

// termsOf is the column's exact terms: the value itself when none.
func (r IFRS17Row) termsOf(col int) []float64 {
	if r.Terms[col] == nil {
		return []float64{r.Values[col]}
	}
	return r.Terms[col]
}

// roundsTo reports whether v is the sum of the terms rounded as computed:
// within one ulp of the terms' magnitude per rounding (each addition and
// each of the steps that built the terms' sum rounds once).
func roundsTo(v float64, terms []float64) bool {
	e := ExactSum(v)
	e.Sub(e, ExactSum(terms...))
	gap, _ := e.Float64()
	mag := math.Abs(v)
	for _, x := range terms {
		mag += math.Abs(x)
	}
	return math.Abs(gap) <= float64(len(terms)+1)*(math.Nextafter(mag, math.Inf(1))-mag)
}

// cat is the term lists joined.
func cat(ts ...[]float64) []float64 {
	var out []float64
	for _, t := range ts {
		out = append(out, t...)
	}
	if out == nil {
		out = []float64{}
	}
	return out
}

// neg is the terms negated.
func neg(t []float64) []float64 {
	out := make([]float64, len(t))
	for i, x := range t {
		out[i] = -x
	}
	return out
}

// raMethodWords is a risk adjustment method in words.
func raMethodWords(method string, correlated bool) string {
	combination := "combined as the larger of lapse up and down, plus the larger of mortality and longevity, plus expenses"
	if correlated {
		combination = "combined by the correlation matrix given"
	}
	switch method {
	case RACostOfCapital:
		return "Cost of capital on the stresses' losses, " + combination + "."
	case RASupplied:
		return "Supplied by the user."
	}
	return "The present value of the stressed less the base net cash flows, " + combination + "."
}

// key is the facts as text, for the node's key.
func (r IFRS17RAFacts) key() string {
	conf := "none"
	if r.Confidence != nil {
		conf = fmt.Sprint(*r.Confidence)
	}
	return fmt.Sprintf("%v %v %s", r.Methods, r.Correlated, conf)
}

// ifrs17GroupFacts are a group's (its lines') finance income choice, oci
// when its portfolio takes other comprehensive income and none of its
// lines is of a product with an account value (D16: such a line reads
// profit or loss, said once); and its risk adjustment's facts for the
// disclosures: each line's method, whether its entity gives a correlation
// matrix, and the confidence level given.
func (c *compiler) ifrs17GroupFacts(fs *fstep, lines []string) (oci bool, info []string, ra IFRS17RAFacts, err error) {
	facts, err := c.ifrs17LineFacts(fs.b.plan.Dir)
	if err != nil {
		return false, nil, ra, err
	}
	ra.Methods = map[string]string{}
	takesAV := false
	for _, l := range lines {
		f, ok := facts[l]
		if !ok {
			continue
		}
		if f.FinanceIncome == "oci" {
			oci = true
			if projection.ProductTakesAccountValue(f.Product) {
				takesAV = true
				info = append(info, IFRS17AccountValueOCIText(l))
			}
		}
		method := RAStressedPV
		if v, ok := c.memberSetting(fs, "line="+l, "ra_method"); ok {
			method = fmt.Sprint(v)
		}
		ra.Methods[l] = method
		if v, ok := c.memberSetting(fs, "entity="+c.lineEntity(l), "ra_correlation"); ok && settingPath(c.setup, v) != "" {
			ra.Correlated = true
		}
	}
	if takesAV {
		oci = false
	}
	if x, ok := c.number(fs, "setting.ra_confidence_level"); ok {
		ra.Confidence = &x
	}
	return oci, info, ra, nil
}
