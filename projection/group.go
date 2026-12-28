package projection

// Grouping: before a line is projected, in-force records whose projections
// are known to be the same are merged into one model point, which is
// projected once. Two records are merged only when that is exact, so line,
// company and statement totals are unchanged (to floating-point rounding).
//
// Records group in two ways:
//   - Identical records (any product): every field but id and policy_count
//     is the same. Every cash flow is policies × an amount per policy, so the
//     merged model point, with the summed policy count, gives the sum.
//   - FDAs proportional to their account value: in a fixed deferred annuity
//     basis with no minimum cash value and no policy fee, every amount per
//     policy is a linear function of its account value and premium (the
//     account value, credited interest, withdrawals, death and surrender
//     payments, % of AV and % of premium expenses), with no floor or cap that
//     could bind. Records that agree on everything else, and all have an
//     account value above 0, are merged with the policy-weighted average
//     account value and premium, which gives the sum.
//   - FIAs the same way, when they also hold the same strategies with the
//     same shares of their account value (index credits and option budgets
//     are then linear in it too): each strategy value is averaged as well.
//     Different shares never merge.
//
// Durations, not issue dates, are compared when nothing reads the issue date
// itself: always for FDAs, FIAs, UL and IUL, and for other products when the run has no
// nonforfeiture basis (it looks up its valuation bands by issue date).
//
// The merged model point takes the id and issue date of its first record,
// and Records counts the records it stands for. Records are kept in order of
// first appearance, so a run is still deterministic.

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// groupKey is every model point field a projection can depend on, but the
// id, the policy count, and the amounts that are averaged.
type groupKey struct {
	PlanCode, Cohort, Treaty string
	Sex                      assumptions.Sex
	IssueAge, DurationMonths int
	PaidMonths               int       // set when durations are compared (the issue date gives it otherwise)
	IssueDate                time.Time // zero when durations are compared
	UWClass                  assumptions.UWClass
	Smoker                   assumptions.SmokerStatus
	Face, FaceGrowth         float64
	Premium                  *PremiumPattern
	PremiumMode              PremiumMode
	PayYears                 int
	ModalPremium             float64 // 0 when averaged
	PremiumByPolicyYear      string  // the record's premium schedule, as text
	Traditional              traditionalKey
	Annuity                  AnnuityTerms
	AccountValue             accountValueKey
	UniversalLife            universalLifeKey
	FIA                      fiaKey
	Participating            ParTerms
	ISWL                     iswlKey
	Riders                   string // RiderTerms as text
	Loans                    loanKey
	HasCommissionPaid        bool
	CommissionPaid           float64
	HasPremiumsPaid          bool
	HasPremiumFace           bool
	PremiumFace              float64
	PremiumsPaid             float64
	// Attrs are the in-force attributes the basis or treaties use, as
	// name=value; pairs in name order; the others do not split groups.
	Attrs string
	// Unit is the record's reporting unit (UnitRules.Label), set only when
	// the engine has unit rules: compression never merges across units.
	Unit     string
	averaged bool // grouped by proportion to the account value
}

// loanKey is LoanTerms, comparable.
type loanKey struct {
	Balance       float64
	HasRate       bool
	Rate          float64
	HasCollateral bool
	Collateral    float64
}

// iswlKey is ISWLTerms, comparable.
type iswlKey struct {
	HasGuaranteedFund bool
	GuaranteedFund    float64
	IncreasedFace     float64
}

// traditionalKey is TraditionalTerms, comparable.
type traditionalKey struct {
	ROP                          bool
	ROPYears                     int
	ROPInterest                  float64
	ROPPaidOn                    ROPPaidOn
	ROPPct                       float64
	Graded                       bool
	coverEndDefaulted            bool
	GradedPcts                   string
	CoverageYears, CoverageToAge int
	PLTToAge                     int
	FaceChangeYear               int
	FaceBeforeChange             float64
	FacePattern                  *FacePattern
	MaturityAge                  int
	HasETI                       bool
	ETI                          ETIStatus // a record on extended term's (eti.go)
}

// accountValueKey is AccountValueTerms, comparable.
type accountValueKey struct {
	Value               float64 // 0 when averaged
	HasMinimumCashValue bool
	MinimumCashValue    float64
	HasCreditedRate     bool
	CreditedRate        float64
	GLWB                glwbKey
	FundByDepositYear   string // depositSharesText
}

// glwbKey is GLWBTerms, comparable.
type glwbKey struct {
	HasBenefitBase     bool
	BenefitBase        float64
	WithdrawalsStarted bool
	HasStartAge        bool
	StartAge           int
	Rider              string
	RollUpYears        int
	HasAmount          bool
	Amount             float64
	Utilized           float64
	HasRollUpBase      bool
	RollUpBase         float64
	// Withdrawing is a carried withdrawing pool (GLWBPoolTerms) as text,
	// with the record's ID: its policies are a count of the record's own,
	// so a record carrying one is never merged with another.
	Withdrawing string
}

// universalLifeKey is UniversalLifeTerms, comparable.
type universalLifeKey struct {
	DBOption               DeathBenefitOption
	TargetPremium          float64
	HasSurrenderChargeFace bool
	SurrenderChargeFace    float64
	HasInitialFace         bool
	InitialFace            float64
	SGStatus               SGStatus
	PremiumPattern         ULPremiumPattern
	SGValues               string // the secondary guarantee values as text
}

// fiaKey is FIATerms, comparable.
type fiaKey struct {
	Strategies, Values, Rates string // as text; Values "" when averaged
	ReturnsToDate             string // as text
	Average                   string // the monthly averages so far, as text
	PremiumAllocation         string // as text
	Shares                    string // the strategies' shares of the account value, when averaged
	HasElapsed                bool
	Elapsed                   int
}

// fiaKeyOf is a record's FIA terms as a key.
func fiaKeyOf(f *FIATerms) fiaKey {
	var k fiaKey
	var b strings.Builder
	for _, s := range f.Strategies {
		b.WriteString(s + "|")
	}
	k.Strategies = b.String()
	k.Values = floatsText(f.Values)
	b.Reset()
	for _, r := range f.CurrentRates {
		if r != nil {
			b.WriteString(strconv.FormatFloat(*r, 'g', -1, 64))
		}
		b.WriteString("|")
	}
	k.Rates = b.String()
	b.Reset()
	for _, r := range f.ReturnsToDate {
		if r != nil {
			b.WriteString(strconv.FormatFloat(*r, 'g', -1, 64))
		}
		b.WriteString("|")
	}
	k.ReturnsToDate = b.String()
	b.Reset()
	if len(f.AverageSum) == 0 && len(f.AverageMonths) == 0 && len(f.AverageStart) == 0 {
		k.Average = ";;;" // the loop's text for no averages, built for none
	} else {
		for _, xs := range [][]*float64{f.AverageSum, f.AverageMonths, f.AverageStart} {
			for _, r := range xs {
				if r != nil {
					b.WriteString(strconv.FormatFloat(*r, 'g', -1, 64))
				}
				b.WriteString("|")
			}
			b.WriteString(";")
		}
		k.Average = b.String()
	}
	k.PremiumAllocation = floatsText(f.PremiumAllocation)
	if f.TermMonthsElapsed != nil {
		k.HasElapsed, k.Elapsed = true, *f.TermMonthsElapsed
	}
	return k
}

// floatsText writes numbers as text, each followed by |.
func floatsText(xs []float64) string {
	var b strings.Builder
	for _, x := range xs {
		b.WriteString(strconv.FormatFloat(x, 'g', -1, 64) + "|")
	}
	return b.String()
}

// groupKeyFields lists the ModelPoint fields groupKey does not hold as they
// are, for the test that every field is accounted for. A sub-struct's
// fields are named Sub.Field.
var groupKeyFields = map[string]string{
	"SourceRow":                         "not compared: source row identity for rolled output; it cannot change projected cash flows",
	"ID":                                "not compared",
	"Block":                             "the line's block, checked equal for every record of a line (VB01_2c)",
	"PolicyCount":                       "summed",
	"Records":                           "summed",
	"Traditional.GradedPcts":            "compared as text",
	"Traditional.ETI":                   "compared by value",
	"AccountValue.MinimumCashValue":     "compared by value",
	"AccountValue.CreditedRate":         "compared by value",
	"AccountValue.GLWB":                 "compared by value",
	"UniversalLife.SurrenderChargeFace": "compared by value",
	"UniversalLife.InitialFace":         "compared by value",
	"art":                               "set by the engine from the basis and PLTToAge, which is in the key",
	"rateFace":                          "set by the engine from Face, the face pattern and the durations, which are in the key",
	"defaultSingle":                     "represented by an internal premium mode in the key when it matters on a flexible deferred annuity",
	"blankZero":                         "set by the in-force reader: a face or annuity payment of 0 reaches grouping only when left blank, and both are in the key",
	"Traditional.Limit":                 "set by the engine from the basis (limited_death_benefit), whose rules match fields in the key",
	"Traditional.AccidentalShare":       "set by the engine from the basis (accidental_death_share), whose rules match fields in the key",
	"Traditional.Endowment":             "set by the engine from the basis (endowment), whose rules match fields in the key",
	"FIA.Strategies":                    "compared as text",
	"FIA.Values":                        "compared as text",
	"FIA.CurrentRates":                  "compared as text",
	"FIA.TermMonthsElapsed":             "compared by value",
	"FIA.ReturnsToDate":                 "compared as text",
	"FIA.AverageSum":                    "compared as text",
	"FIA.AverageMonths":                 "compared as text",
	"FIA.AverageStart":                  "compared as text",
	"UniversalLife.ShadowAccountValues": "compared as text",
	"UniversalLife.SGPremiumsPaid":      "compared as text",
	"UniversalLife.SGMinimumDue":        "compared as text",
	"UniversalLife.SGSpecifiedPremium":  "compared as text",
	"UniversalLife.SGDeficit":           "compared as text",
	"UniversalLife.SGLostGuarantees":    "compared as text",
	"UniversalLife.SGFailedLastTest":    "compared as text",
	"UniversalLife.Grace":               "compared as text",
	"FIA.PremiumAllocation":             "compared as text",
	"ISWL.GuaranteedFund":               "compared by value",
	"Riders.Attached":                   "compared as text",
	"Riders.Life":                       "compared as text",
	"NewIssue":                          "set by the engine from the issue date; new business is never grouped",
	"PaidMonths":                        "set by the engine from the issue date (in the key with the duration when durations are compared), or DurationMonths for a record without one",
	"Attrs":                             "those the basis or treaties use, as text (the others are carried for output only; TestGroupAttributes)",
	"NumberAttrs":                       "the layout's, the same for every record of the line",
}

// sgValuesText is a record's secondary guarantee values as text: each list,
// blank entries kept, then the specified premium and the deficit.
func sgValuesText(u *UniversalLifeTerms) string {
	if noSGValues(u) {
		return blankSGValues // most records: no text built
	}
	return writeSGValues(u)
}

// writeSGValues builds sgValuesText's text.
func writeSGValues(u *UniversalLifeTerms) string {
	var b strings.Builder
	for _, xs := range [][]*float64{u.ShadowAccountValues, u.SGPremiumsPaid, u.SGMinimumDue, {u.SGSpecifiedPremium}, {u.SGDeficit}} {
		if xs == nil {
			b.WriteString("-")
		}
		for _, x := range xs {
			if x != nil {
				b.WriteString(strconv.FormatFloat(*x, 'g', -1, 64))
			}
			b.WriteString("|")
		}
		b.WriteString(";")
	}
	if m := u.Grace.MonthsInDefault; m != nil {
		b.WriteString("grace " + strconv.Itoa(*m))
	}
	b.WriteString(strconv.FormatFloat(u.Grace.ArrearsFees, 'g', -1, 64) + "," + strconv.FormatFloat(u.Grace.ArrearsCOI, 'g', -1, 64) + ";")
	for _, xs := range [][]string{u.SGLostGuarantees, u.SGFailedLastTest} {
		b.WriteString(strconv.Itoa(len(xs)) + ":" + strings.Join(xs, "|") + ";")
	}
	return b.String()
}

// groupBasis is what grouping reads of a policy's basis (Basis.For): its
// error, and whether an FDA's or an FIA's terms are linear in the account
// value (no minimum cash value share of premiums, no policy fee).
type groupBasis struct {
	err                                    error
	fdaLinear, fiaLinear, deferredFlexible bool
}

// groupBasisOf resolves the basis for p and reads what grouping needs of
// it.
func (e *Engine) groupBasisOf(p *assumptions.Policy, fda, fia bool) groupBasis {
	pb, err := e.basis.For(*p)
	if err != nil {
		return groupBasis{err: err}
	}
	var gb groupBasis
	if fda {
		gb.deferredFlexible = pb.AccountValue.PremiumType == assumptions.FlexiblePremium
		gb.fdaLinear = pb.AccountValue.Terms.MinimumCashValue.PremiumPct == 0 && pb.AccountValue.Terms.PolicyFee == 0
	}
	if f := pb.FixedIndexedAnnuity; fia && f != nil {
		gb.deferredFlexible = f.PremiumType == assumptions.FlexiblePremium
		gb.fiaLinear = f.Terms.MinimumCashValue.PremiumPct == 0 && f.Terms.PolicyFee == 0
	}
	return gb
}

// blankSGValues is sgValuesText of a record with no secondary guarantee
// values (noSGValues).
var blankSGValues = writeSGValues(&UniversalLifeTerms{})

// noSGValues reports whether u has none of the values sgValuesText writes:
// its text is then blankSGValues.
func noSGValues(u *UniversalLifeTerms) bool {
	g := &u.Grace
	return u.ShadowAccountValues == nil && u.SGPremiumsPaid == nil && u.SGMinimumDue == nil && u.SGSpecifiedPremium == nil && u.SGDeficit == nil &&
		g.MonthsInDefault == nil && math.Float64bits(g.ArrearsFees) == 0 && math.Float64bits(g.ArrearsCOI) == 0 && // −0 writes as "-0"
		len(u.SGLostGuarantees) == 0 && len(u.SGFailedLastTest) == 0
}

// groupBy sets k to the grouping key of a model point; memo keeps the
// basis lookups of one Group by policy key. On an error k is not a key.
func (e *Engine) groupBy(mp *ModelPoint, memo *lookupMemo[groupBasis], k *groupKey) error {
	tr, av := &mp.Traditional, &mp.AccountValue
	*k = groupKey{PlanCode: mp.PlanCode, Cohort: mp.Cohort, Treaty: mp.Treaty, Sex: mp.Sex, IssueAge: mp.IssueAge, DurationMonths: mp.DurationMonths,
		IssueDate: mp.IssueDate, UWClass: mp.UWClass, Smoker: mp.Smoker, Face: mp.Face, FaceGrowth: mp.FaceGrowth,
		Premium: mp.Premium, PremiumMode: mp.PremiumMode, PayYears: mp.PayYears, ModalPremium: mp.ModalPremium,
		PremiumByPolicyYear: floatsText(mp.PremiumByPolicyYear),
		Traditional: traditionalKey{ROP: tr.ROP, ROPYears: tr.ROPYears, ROPInterest: tr.ROPInterest, ROPPaidOn: tr.ROPPaidOn, ROPPct: tr.ROPPct, Graded: tr.Graded,
			CoverageYears: tr.CoverageYears, CoverageToAge: tr.CoverageToAge, PLTToAge: tr.PLTToAge, FacePattern: tr.FacePattern,
			coverEndDefaulted: tr.coverEndDefaulted && ProductValuedByModel830(e.cfg.Product),
			MaturityAge:       tr.MaturityAge, FaceChangeYear: tr.FaceChangeYear, FaceBeforeChange: tr.FaceBeforeChange},
		Annuity:      mp.Annuity,
		AccountValue: accountValueKey{Value: av.Value},
		UniversalLife: universalLifeKey{DBOption: mp.UniversalLife.DBOption, TargetPremium: mp.UniversalLife.TargetPremium,
			SGStatus: mp.UniversalLife.SGStatus, PremiumPattern: mp.UniversalLife.PremiumPattern, SGValues: sgValuesText(&mp.UniversalLife)},
		FIA:           fiaKeyOf(&mp.FIA),
		Participating: mp.Participating,
		ISWL:          iswlKey{IncreasedFace: mp.ISWL.IncreasedFace},
		Riders:        mp.Riders.text()}
	if g := mp.ISWL.GuaranteedFund; g != nil {
		k.ISWL.HasGuaranteedFund, k.ISWL.GuaranteedFund = true, *g
	}
	if s := tr.ETI; s != nil {
		k.Traditional.HasETI, k.Traditional.ETI = true, *s
	}
	k.Loans.Balance = mp.Loans.Balance
	if c := mp.Loans.Collateral; c != nil {
		k.Loans.HasCollateral, k.Loans.Collateral = true, *c
	}
	if r := mp.Loans.Rate; r != nil {
		k.Loans.HasRate, k.Loans.Rate = true, *r
	}
	if c := mp.CommissionPaid; c != nil {
		k.HasCommissionPaid, k.CommissionPaid = true, *c
	}
	if p := mp.PremiumsPaid; p != nil { // never averaged: records merge only when equal
		k.HasPremiumsPaid, k.PremiumsPaid = true, *p
	}
	if p := mp.PremiumFace; p != nil {
		k.HasPremiumFace, k.PremiumFace = true, *p
	}
	if len(mp.Attrs) > 0 {
		var b strings.Builder
		for _, a := range e.Attributes().Names() {
			b.WriteString(a + "=" + mp.Attrs[a] + ";")
		}
		k.Attrs = b.String()
	}
	if len(tr.GradedPcts) > 0 {
		var b strings.Builder
		for _, p := range tr.GradedPcts {
			b.WriteString(strconv.FormatFloat(p, 'g', -1, 64) + "|")
		}
		k.Traditional.GradedPcts = b.String()
	}
	if av.MinimumCashValue != nil {
		k.AccountValue.HasMinimumCashValue, k.AccountValue.MinimumCashValue = true, *av.MinimumCashValue
	}
	if av.CreditedRate != nil {
		k.AccountValue.HasCreditedRate, k.AccountValue.CreditedRate = true, *av.CreditedRate
	}
	if d := av.FundByDepositYear; d != nil {
		k.AccountValue.FundByDepositYear = "fund|" + depositSharesText(d.Shares) // set, even with no shares
	}
	if g := av.GLWB; g.set() {
		k.AccountValue.GLWB.WithdrawalsStarted, k.AccountValue.GLWB.Rider, k.AccountValue.GLWB.RollUpYears = g.WithdrawalsStarted, g.Rider, g.RollUpYears
		k.AccountValue.GLWB.Utilized = g.Utilized
		if b := g.RollUpBase; b != nil {
			k.AccountValue.GLWB.HasRollUpBase, k.AccountValue.GLWB.RollUpBase = true, *b
		}
		if w := g.Withdrawing; w != nil {
			k.AccountValue.GLWB.Withdrawing = fmt.Sprintf("%s|%v|%v|%v|%v|%v|%v", mp.ID, w.Policies, w.Values, w.Base, w.Amount, optText(w.RollUpBase), optText(w.MinimumCashValue))
		}
		if a := g.GuaranteedAmount; a != nil {
			k.AccountValue.GLWB.HasAmount, k.AccountValue.GLWB.Amount = true, *a
		}
		if g.BenefitBase != nil {
			k.AccountValue.GLWB.HasBenefitBase, k.AccountValue.GLWB.BenefitBase = true, *g.BenefitBase
		}
		if g.StartAge != nil {
			k.AccountValue.GLWB.HasStartAge, k.AccountValue.GLWB.StartAge = true, *g.StartAge
		}
	}
	if f := mp.UniversalLife.SurrenderChargeFace; f != nil {
		k.UniversalLife.HasSurrenderChargeFace, k.UniversalLife.SurrenderChargeFace = true, *f
	}
	if f := mp.UniversalLife.InitialFace; f != nil {
		k.UniversalLife.HasInitialFace, k.UniversalLife.InitialFace = true, *f
	}
	if e.units != nil {
		u, err := e.units.label(mp)
		if err != nil {
			return err // the reader rejects such a record; left alone otherwise
		}
		k.Unit = u
	}
	fda, fia := e.cfg.Product == ProductFDA, e.cfg.Product == ProductFIA
	p := e.policyOf(mp)
	pk := policyKeyOf(&p)
	gb, ok := memo.find(&pk)
	if !ok {
		gb = e.groupBasisOf(&p, fda, fia)
		memo.keep(&pk, gb)
	}
	if gb.err != nil {
		return gb.err // left for the projection to report
	}
	if gb.deferredFlexible && mp.defaultSingle {
		// Keep a valid defaulted mode apart from an explicitly incompatible
		// single mode. This value is used only in the grouping key.
		k.PremiumMode = "defaulted_single"
	}
	// Compare durations rather than issue dates where the projection depends
	// only on the duration: not for a payout annuity with a first payment
	// date, which the issue date places in a policy month. A bad issue date
	// is left for the projection to report.
	if !mp.IssueDate.IsZero() {
		if dur, paid, ok := e.preparedDurations(mp); ok && !e.scopeByIssueDate && (productGroupsByDuration(e.cfg.Product) || e.nonforf == nil) &&
			mp.Annuity.FirstPaymentDate.IsZero() {
			k.IssueDate, k.DurationMonths, k.PaidMonths = time.Time{}, dur, paid
		}
	}
	// A record's premium schedule is not proportional to the account value.
	scheduled := len(mp.PremiumByPolicyYear) > 0
	// A GLWB is proportional to the account value only when the benefit base
	// is too: a given benefit base is not averaged, so those records merge
	// only when identical.
	glwbBase := mp.AccountValue.GLWB.BenefitBase != nil
	// A flexible premium record (any premium mode but single) is never
	// averaged: its premiums are not in proportion to its account value
	// whatever their ratio, and a GLWB's base, ratchet and exhaustion are not
	// linear in it (SPEC_40a).
	flexible := mp.PremiumMode != Single
	if fda && gb.fdaLinear &&
		mp.AccountValue.Value > 0 && mp.AccountValue.MinimumCashValue == nil && !scheduled && !glwbBase && !flexible {
		k.AccountValue.Value, k.ModalPremium, k.averaged = 0, 0, true
	}
	if fia && gb.fiaLinear &&
		mp.AccountValue.Value > 0 && mp.AccountValue.MinimumCashValue == nil && !scheduled && len(mp.FIA.Values) == len(mp.FIA.Strategies) && !glwbBase && !flexible {
		k.AccountValue.Value, k.ModalPremium, k.averaged = 0, 0, true
		k.FIA.Values, k.FIA.Shares = "", fiaShareKey(&mp.FIA)
	}
	return nil
}

// preparedDurations are the durations the engine gives mp when it
// projects it (prepare), and whether prepare accepts it; mp is left as it
// was.
func (e *Engine) preparedDurations(mp *ModelPoint) (dur, paid int, ok bool) {
	d, p, n := mp.DurationMonths, mp.PaidMonths, mp.NewIssue // all prepare sets (setDurations)
	err := e.prepare(mp)
	dur, paid = mp.DurationMonths, mp.PaidMonths
	mp.DurationMonths, mp.PaidMonths, mp.NewIssue = d, p, n
	return dur, paid, err == nil
}

// Grouping gives up once it holds more than groupGiveUpAt model points and
// they are more than half the records read: the records are then mostly
// unique, so holding them would cost memory and time for little gain. The
// rest of the records are passed through one by one, which is still exact.
const groupGiveUpAt = 20000

// GroupStats describes the grouping of one source.
type GroupStats struct {
	Records, ModelPoints int
	GaveUp               bool // the records were mostly unique, so most were passed through on their own
	// Warnings are for the run log: an attribute that values are read
	// from (from_inforce) with so many values that grouping is close to
	// seriatim.
	Warnings []string
}

// spreadValues is the number of distinct values of an attribute read by
// from_inforce above which grouping is close to seriatim (or above a
// tenth of the records).
const spreadValues = 50

// attributeSpread counts the distinct values of the attributes a line
// reads values from (from_inforce), up to spreadValues + 1 each.
type attributeSpread struct {
	reads  map[string][]string // attribute -> the keys that read it
	values map[string]map[string]bool
}

func newAttributeSpread(a assumptions.Attributes) *attributeSpread {
	s := &attributeSpread{reads: map[string][]string{}, values: map[string]map[string]bool{}}
	for _, u := range a.FromInforce() {
		if !slices.Contains(s.reads[u.Attribute], u.Key) {
			s.reads[u.Attribute] = append(s.reads[u.Attribute], u.Key)
		}
		s.values[u.Attribute] = map[string]bool{}
	}
	return s
}

func (s *attributeSpread) see(mp *ModelPoint) {
	for a, vals := range s.values {
		if len(vals) <= spreadValues {
			vals[mp.Attrs[a]] = true
		}
	}
}

// warnings are the attributes with more than spreadValues distinct values,
// or more than a tenth of the records.
func (s *attributeSpread) warnings(records int) []string {
	var out []string
	for _, a := range slices.Sorted(maps.Keys(s.values)) {
		n := len(s.values[a])
		if n <= 1 || n <= spreadValues && float64(n) <= 0.1*float64(records) {
			continue
		}
		many := strconv.Itoa(n)
		if n > spreadValues {
			many = "more than " + strconv.Itoa(spreadValues)
		}
		for _, k := range s.reads[a] {
			out = append(out, fmt.Sprintf("grouping is close to seriatim because %s reads in-force attribute %s (%s distinct values in %d records)", k, a, many, records))
		}
	}
	return out
}

// GroupedSource serves the model points Group made, then any records left
// after it gave up.
type GroupedSource struct {
	mps      []ModelPoint
	i        int
	rest     Source // nil when every record was read
	onRecord func(record, modelPoint string) error
	stats    GroupStats
	spread   *attributeSpread
}

// Next returns the next model point or io.EOF.
func (g *GroupedSource) Next() (ModelPoint, error) {
	if g.i < len(g.mps) {
		g.i++
		return g.mps[g.i-1], nil
	}
	if g.rest == nil {
		return ModelPoint{}, io.EOF
	}
	mp, err := g.rest.Next()
	if err != nil {
		return mp, err
	}
	mp.Records = max(mp.Records, 1)
	g.stats.Records++
	g.stats.ModelPoints++
	g.spread.see(&mp)
	if g.onRecord != nil {
		if err := g.onRecord(mp.ID, mp.ID); err != nil {
			return ModelPoint{}, err
		}
	}
	return mp, nil
}

// Stats describes the grouping; it is complete once Next has returned io.EOF.
func (g *GroupedSource) Stats() GroupStats {
	st := g.stats
	st.Warnings = g.spread.warnings(st.Records)
	return st
}

// Group reads the records from src and merges those whose projections are
// the same (see the top of this file). keep reports records to leave on
// their own (those whose monthly detail is wanted); it may be nil. onRecord,
// which may be nil, is called for every record with the id of the model
// point it went into, in input order.
func (e *Engine) Group(src Source, keep func(ModelPoint) bool, onRecord func(record, modelPoint string) error) (*GroupedSource, error) {
	type group struct {
		key         groupKey // its records' key (when not alone)
		next        int      // the next group whose key has the same hash, -1 for none
		mp          ModelPoint
		count       float64   // policies
		av, premium float64   // policy-weighted sums, when averaged
		strategies  []float64 // policy-weighted sums of the FIA strategy values, when averaged
		averaged    bool
	}
	var groups []*group
	// index is the first group (in groups) of each key hash; a group's
	// next is the next of the same hash. Records share a group only when
	// their keys are equal (==), whatever the hash.
	index := map[uint64]int{}
	var key groupKey                // the record's, reused
	var memo lookupMemo[groupBasis] // the basis lookups, once per policy key
	out := &GroupedSource{onRecord: onRecord, spread: newAttributeSpread(e.Attributes())}
	st := &out.stats
	for {
		if len(groups) > groupGiveUpAt && 2*len(groups) > st.Records {
			st.GaveUp, out.rest = true, src
			break
		}
		mp, err := src.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		st.Records++
		mp.Records = max(mp.Records, 1)
		out.spread.see(&mp)
		alone := keep != nil && keep(mp)
		if !alone && e.groupBy(&mp, &memo, &key) != nil {
			alone = true
		}
		id := mp.ID
		var h uint64
		found := -1
		if !alone {
			h = key.hash()
			first, ok := index[h]
			for i := first; ok && i >= 0; i = groups[i].next {
				if groups[i].key == key {
					found = i
					break
				}
			}
		}
		if found >= 0 {
			g := groups[found]
			g.mp.Records += mp.Records
			g.count += mp.PolicyCount
			g.av += mp.PolicyCount * mp.AccountValue.Value
			g.premium += mp.PolicyCount * mp.ModalPremium
			for j, v := range mp.FIA.Values {
				g.strategies[j] += mp.PolicyCount * v
			}
			id = g.mp.ID
		} else {
			g := &group{next: -1, mp: mp, count: mp.PolicyCount, av: mp.PolicyCount * mp.AccountValue.Value,
				premium: mp.PolicyCount * mp.ModalPremium, averaged: !alone && key.averaged}
			if !alone {
				if first, ok := index[h]; ok {
					g.next = first
				}
				g.key, index[h] = key, len(groups)
			}
			for _, v := range mp.FIA.Values {
				g.strategies = append(g.strategies, mp.PolicyCount*v)
			}
			groups = append(groups, g)
		}
		if onRecord != nil {
			if err := onRecord(mp.ID, id); err != nil {
				return nil, err
			}
		}
	}
	out.mps = make([]ModelPoint, len(groups))
	for i, g := range groups {
		mp := g.mp
		if mp.Records > 1 {
			mp.PolicyCount = g.count
			if g.averaged && g.count > 0 {
				mp.AccountValue.Value, mp.ModalPremium = g.av/g.count, g.premium/g.count
				if len(g.strategies) > 0 {
					mp.FIA.Values = make([]float64, len(g.strategies))
					for j, v := range g.strategies {
						mp.FIA.Values[j] = v / g.count
					}
				}
			}
		}
		out.mps[i] = mp
	}
	st.ModelPoints = len(out.mps)
	return out, nil
}

// optText is an optional number as text, "" for none.
func optText(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatFloat(*p, 'g', -1, 64)
}
