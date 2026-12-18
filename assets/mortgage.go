package assets

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Commercial mortgage loans (AM1c): the mortgage_holdings record, read
// through a layout only (D17), into a Bond with Mortgage set, projected on
// the expected-principal schedule (Bond.sch, AM0a) of shape level_payment:
// interest only for io_months from origination, then the level payment on
// the remaining amortization term, the balance left at maturity paid as a
// balloon.
//
// With f payments a year, payment k's period rate i_k = coupon / f, the
// current par B and N_k the amortizing payments left at payment k, an
// amortizing payment repays the share P_k / B_{k−1} − i_k of the par, with
// P_k = B_{k−1} · i_k / (1 − (1 + i_k)^−N_k) (1 / N_k when i_k = 0, the
// whole par when N_k ≤ 1); an interest-only payment repays none; the
// maturity month repays the rest (the balloon). Shares are of the current
// par (D4).
//
// Fixed: i is fixed, so the payment is level from the valuation date,
// computed from the current par and the remaining term. Floating: the
// payment re-solves at each reset on the remaining term at the period's
// rate, so the projection's shares (schedule.run) are built from the
// scenario's period rates; the holding is valued on the schedule implied
// by the payment as last re-solved, held to maturity (schedule.sched at the
// valuation date; the step's own copy rebuilt at each reset, events.go),
// with coupons at the curve's forward rates (spec choice 5).

// RecordMortgageHoldings is the commercial mortgage loan record.
const RecordMortgageHoldings = "mortgage_holdings"

// KindMortgages is a mortgage holding's kind (assumptions.HoldingKinds).
const KindMortgages = "mortgages"

// PropertyTypes are the property_type labels. A label only: no calculation
// reads it.
var PropertyTypes = []string{"office", "multifamily", "retail", "industrial", "hotel", "mixed_use", "other"}

// MortgageTerms are a commercial mortgage loan's own fields (a Bond's
// Mortgage; nil for any other holding).
type MortgageTerms struct {
	Origination time.Time
	// AmortizationMonths is the amortization term from the end of the
	// interest-only period; 0 is interest only to maturity.
	AmortizationMonths int
	IOMonths           int // interest-only months from origination
	// Labels: no calculation reads them. PropertyType "" and LTV, DSCR 0
	// when blank.
	PropertyType string
	LTV, DSCR    float64

	// Prepayment (AM2a, prepayment.go). Lockout is lockout_end_date (zero:
	// none); Penalty is penalty_type (PenaltyTypes; none when blank); steps
	// are a step_down loan's mortgage_penalties rows, by date; CPR is
	// prepayment.cpr resolved for the loan, nil when every value is 0 (held
	// to maturity). Set at load, read-only after.
	Lockout time.Time
	Penalty string
	steps   []penaltyStep
	CPR     assumptions.YearList
	// cprAt is prepayment.cpr's table row when the table steps along a
	// holding index (TB1b), read at each payment date on cprClock (cprIn);
	// CPR is then its values, read only for whether some is above 0. nil
	// for a CPR by loan year.
	cprAt    *assumptions.IndexSchedule
	cprClock holdingClock
	// Extended reports a loan already in balloon extension (the row's
	// extended: 1, which the rolled snapshot writes, AM4a): its maturity
	// is the extended one and no extension rule is applied again (D7).
	Extended bool
}

// reserved is a reserved field: mappable, but a value in it is a row error
// until its feature is built (IsReservedIn).
func reserved(name, label string, kind layout.Kind, help string) layout.Field {
	return layout.Field{Name: name, Label: label, Kind: kind, Help: help, Blank: yamlx.BlankDefault{Value: "0", Class: yamlx.FeatureOff}}
}

// mortgageReserved are the mortgage fields a row must leave blank: none
// since AM2a built prepayment. The table, its row error (readMortgage) and
// IsReservedIn stay for the next field a feature reserves.
var mortgageReserved = []string{}

var mortgageHoldingsCatalog = &layout.Catalog{
	Record:         RecordMortgageHoldings,
	Name:           "mortgage holdings field",
	Records:        "mortgage holdings",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "maturity_date"},
	Fields: []layout.Field{
		assetIDField("The loan's identifier, unique in the portfolio and across the portfolios a projection selects."),
		{Name: "coupon_type", Label: "Rate type", Kind: layout.Text, Required: true, Choices: []string{"fixed", "float"},
			Help:    "fixed: the note rate for the loan's life; float: the rate resets each payment period to the scenario rate at the index tenor plus the spread, and the payment re-solves on the remaining amortization term.",
			Aliases: []string{"COUPONTYPE", "RATETYPE", "FIXEDFLOAT", "CPNTYPE"}},
		{Name: "par", Label: "Outstanding balance", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "The loan's current outstanding balance at the valuation date.",
			Aliases: []string{"PAR", "BALANCE", "UPB", "CURRENTBALANCE", "OUTSTANDING", "PRINCIPALBALANCE"}},
		bookField, marketField,
		{Name: "coupon_rate", Label: "Note rate", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "rate"}, Required: true,
			Help:    "Annual note rate, a decimal (0.06 for 6%). A floating loan's is the rate of the current payment period.",
			Aliases: []string{"COUPON", "RATE", "NOTERATE", "INTERESTRATE", "COUPONRATE"}},
		{Name: "index", Label: "Index tenor", Kind: layout.Text,
			Help:    "Floating loans only: the index tenor in the interest rate scenarios, such as 1m or 3m. Blank on a fixed loan.",
			Aliases: []string{"INDEX", "INDEXTENOR", "RESETINDEX"}},
		{Name: "spread", Label: "Spread", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Floating loans only: the margin over the index at each reset, a decimal (0.025 for 250 bps). Blank on a fixed loan.",
			Aliases: []string{"SPREAD", "MARGIN"}},
		{Name: "cap", Label: "Rate cap", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Floating loans only: the most a reset rate can be, a decimal. Blank: no cap.",
			Aliases: []string{"CAP", "CAPRATE", "LIFECAP"}},
		{Name: "floor", Label: "Rate floor", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Floating loans only: the least a reset rate can be, a decimal, at most the cap. Blank: no floor.",
			Aliases: []string{"FLOOR", "FLOORRATE", "LIFEFLOOR"}},
		{Name: "payment_frequency", Label: "Payments a year", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "Payments a year: 1, 2, 4 or 12. Payment dates run back from the maturity date, as a bond's coupon dates do.",
			Aliases: []string{"PAYFREQ", "PAYMENTFREQUENCY", "FREQ", "FREQUENCY"}},
		{Name: "origination_date", Label: "Origination date", Kind: layout.Date, Required: true,
			Help:    "The date the loan was made, on or before the valuation date. The interest-only period starts here.",
			Aliases: []string{"ORIGDATE", "ORIGINATIONDATE", "ORIGINATION", "CLOSINGDATE", "FUNDINGDATE"}},
		{Name: "maturity_date", Label: "Maturity date", Kind: layout.Date, Required: true,
			Help:    "The loan's maturity, after the valuation date: the balance left then is paid as a balloon.",
			Aliases: []string{"MATURITY", "MATDATE", "MATURITYDATE", "BALLOONDATE"}},
		{Name: "amortization_months", Label: "Amortization months", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "The amortization term in months from the end of the interest-only period (360 for a 30-year schedule), a multiple of the months between payments. 0: interest only to maturity. A term that ends on or before maturity amortizes the loan fully.",
			Aliases: []string{"AMORTTERM", "AMORTIZATIONMONTHS", "AMORTISATIONMONTHS", "AMORTMONTHS", "AMORTIZATIONTERM"}},
		{Name: "io_months", Label: "Interest-only months", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Months of interest-only payments from origination, at most the months to maturity. Blank: 0.",
			Aliases: []string{"IOMONTHS", "IOPERIOD", "INTERESTONLYMONTHS", "IOTERM"}},
		accruedField,
		{Name: "rating", Label: "Rating", Kind: layout.Text, Choices: ratingScales[RatingsCM],
			Help:    "The loan's commercial mortgage rating, CM1 to CM5, whatever the portfolio's ratings.scheme (a code table maps other codes onto it). Defaults by rating key on CM1 … CM5. Blank: no rating (the portfolio's default rate).",
			Aliases: []string{"RATING", "CMRATING", "RISKRATING", "NAIC", "NAICDESIGNATION"}},
		{Name: "property_type", Label: "Property type", Kind: layout.Text, Choices: PropertyTypes,
			Help:    "A label (office, multifamily, retail, industrial, hotel, mixed_use, other); no calculation reads it. Blank: none.",
			Aliases: []string{"PROPERTYTYPE", "PROPTYPE", "COLLATERALTYPE"}},
		{Name: "ltv", Label: "Loan to value", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Loan-to-value ratio, a decimal (0.65): a label no calculation reads; holding rules can key on it as a declared attribute. Blank: none.",
			Aliases: []string{"LTV", "LOANTOVALUE"}},
		{Name: "dscr", Label: "Debt service coverage", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Debt service coverage ratio, a decimal (1.40): a label no calculation reads; holding rules can key on it as a declared attribute. Blank: none.",
			Aliases: []string{"DSCR", "DEBTSERVICECOVERAGE"}},
		defaultRateField,
		{Name: "asset_class", Label: "Sector", Kind: layout.Text, Choices: AssetClasses, Aliases: classField.Aliases,
			Help: "Sector: a label the reports group by; no calculation depends on it. Blank: mortgage."},
		statementScheduleField("Blank: B."), purchaseDateField,
		segmentField, sbaCategoryField,
		creditFields[7], // oas: its PBR credit rating is its CM category's (9.F.3.d)
		{Name: "default_survival", Label: "Default survival", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Share of each payment still expected under defaults.method haircut, the survival from defaults since purchase, a decimal. Blank: 1.",
			Aliases: []string{"DEFAULTSURVIVAL", "SURVIVAL"}},
		{Name: "lockout_end_date", Label: "Lockout end date", Kind: layout.Date,
			Help:    "The loan does not prepay on or before this date; after it, it prepays at the portfolio's prepayment.cpr (0 when not given: held to maturity) on its payment dates. Blank: no lockout.",
			Aliases: []string{"LOCKOUT", "LOCKOUTEND", "LOCKOUTENDDATE", "LOCKOUTDATE"}},
		{Name: "penalty_type", Label: "Prepayment penalty type", Kind: layout.Text, Choices: PenaltyTypes,
			Help: "What a prepayment pays on top of the prepaid balance, as investment income: none (an open loan); step_down, a share of the prepaid balance by date from a mortgage penalties file; yield_maintenance, the value of the note rate's excess over the scenario rate at the remaining term on the prepaid balance, floored at 0 (fixed loans only); " +
				"defeasance, which is treated as no prepayment (the loan is held to maturity; the load report counts these). Prepayment itself does not depend on rates. Blank: none.",
			Aliases: []string{"PENALTYTYPE", "PREPAYPENALTY", "PREPAYMENTPENALTY", "PPTYPE", "PREPAYTYPE"}},
		extendedField("loan", "maturity_date"),
	},
}

// extendedField is the extended field of the mortgage and structured
// records (AM4a): 1 for a holding already in balloon extension, whose date
// field is then the extended final date. A balloon extends at most once
// (D7).
func extendedField(what, date string) layout.Field {
	return layout.Field{Name: "extended", Label: "Already extended", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
		Help:    "1 if the " + what + " is already in balloon extension (" + date + " is then its extended final date): it counts in the extended balance and is not extended again, as a balloon extends at most once. The rolled snapshot writes it. Blank: 0.",
		Aliases: []string{"EXTENDED", "INEXTENSION", "EXTENSIONFLAG"}}
}

// readExtended reads a row's extended field: blank or 0 false, 1 true.
func readExtended(get func(string) string, errs *errList) bool {
	switch s := strings.TrimSpace(get("extended")); s {
	case "", "0":
		return false
	case "1":
		return true
	default:
		errs.addf("extended %q must be 1 (already in extension) or 0", s)
		return false
	}
}

// MortgageHoldingsCatalog is the fields a mortgage holdings layout can
// map.
func MortgageHoldingsCatalog() *layout.Catalog { return mortgageHoldingsCatalog }

// ReadMortgageHoldings reads a mortgage holdings file in a
// mortgage_holdings layout. reject is as for ReadBondHoldings.
func ReadMortgageHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection), at ...time.Time) ([]Bond, []string, error) {
	return readMortgageHoldings(r, l, reject, nil, nil, dateOf(at))
}

func readMortgageHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection), stats *layout.ReadStats, scope *holdingScope, val time.Time) ([]Bond, []string, error) {
	var warnings []string
	got, err := readHoldings(r, l, mortgageHoldingsCatalog, reject, stats, scope, val, func(get func(string) string) (Bond, error) {
		return parseMortgage(get, func(w string) { warnings = append(warnings, w) })
	})
	return got, warnings, err
}

// parseMortgage reads a mortgage loan's row: the bond's fields (its
// frequency is payment_frequency), then its own.
func parseMortgage(get func(string) string, warn func(string)) (Bond, error) {
	return parseRow(func(k string) string {
		if k == "frequency" {
			return get("payment_frequency")
		}
		return get(k)
	}, warn, rowMortgage)
}

// readMortgage reads a mortgage row's own fields onto b (parseRow, before
// the frequency is read).
func readMortgage(b *Bond, get func(string) string, num func(string) float64, errs *errList) {
	m := &MortgageTerms{}
	b.Mortgage = m
	var err error
	if m.Origination, err = yamlx.ParseDate(get("origination_date")); err != nil {
		errs.addf("origination_date %q must be YYYY-MM-DD", get("origination_date"))
	}
	months := func(k string, required bool) int {
		s := get(k)
		if s == "" {
			if required {
				errs.addf("%s is blank (0 is interest only to maturity)", k)
			}
			return 0
		}
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n < 0 {
			errs.addf("%s %q must be a whole number of months, 0 or more", k, s)
			return 0
		}
		if n > yamlx.MaxBondTermYears*12 {
			errs.addf("%s %d is more than %d years", k, n, yamlx.MaxBondTermYears)
		}
		return n
	}
	m.AmortizationMonths = months("amortization_months", true)
	m.IOMonths = months("io_months", false)
	if s := get("property_type"); strings.TrimSpace(s) != "" {
		if m.PropertyType, err = yamlx.Choice("property_type", s, PropertyTypes...); err != nil {
			errs.addf("%w", err)
		}
	}
	label := func(k string) float64 {
		if get(k) == "" {
			return 0
		}
		v := num(k)
		if !(v > 0) {
			errs.addf("%s = %v must be above 0 (a decimal, such as %s)", k, v, map[string]string{"ltv": "0.65", "dscr": "1.40"}[k])
		}
		return v
	}
	m.LTV, m.DSCR = label("ltv"), label("dscr")
	readPrepaymentFields(b, m, get, errs)
	m.Extended = readExtended(get, errs)
	for _, k := range mortgageReserved {
		if get(k) != "" {
			errs.addf("%s is set, but its feature is not modeled yet; until then leave the column unmapped or blank", k)
		}
	}
}

// checkMortgage checks a mortgage row's fields against each other once the
// bond's are read: the amortization term a multiple of the payment period,
// the interest-only period within the loan, origination before maturity.
// It sets the defaults of a blank asset_class (mortgage) and
// statement_schedule (B).
func checkMortgage(b *Bond, errs *errList) {
	m := b.Mortgage
	if b.AssetClass == "" {
		b.AssetClass = "mortgage"
	}
	if !b.scheduleGiven {
		b.StatementSchedule = ScheduleMortgages
	}
	if b.Frequency == 0 || m.Origination.IsZero() || b.Maturity.IsZero() {
		return // already an error
	}
	if step := b.step(); m.AmortizationMonths%step != 0 {
		errs.addf("amortization_months %d is not a multiple of the %d months between payments (payment_frequency %d)", m.AmortizationMonths, step, b.Frequency)
	}
	if !m.Origination.Before(b.Maturity) {
		errs.addf("origination_date %s is not before maturity_date %s", m.Origination.Format(yamlx.DateLayout), b.Maturity.Format(yamlx.DateLayout))
		return
	}
	if addMonths(m.Origination, m.IOMonths).After(b.Maturity) {
		errs.addf("io_months %d runs past maturity_date %s (origination %s)", m.IOMonths, b.Maturity.Format(yamlx.DateLayout), m.Origination.Format(yamlx.DateLayout))
	}
}

// Kind is the holding's kind (assumptions.HoldingKinds): external,
// mortgages, structured or bonds.
func (b *Bond) Kind() string {
	switch {
	case b.ext != nil:
		return "external"
	case b.Mortgage != nil:
		return KindMortgages
	case b.Structured != nil:
		return KindStructured
	}
	return "bonds"
}

// planLevel sets levelN, the amortizing payments left at each payment
// (couponMonths), from the loan's dates and the valuation date: 0 for an
// interest-only payment (its date on or before origination + io_months, or
// every payment of an interest-only loan), else the amortization term's
// payments less those already made between the end of the interest-only
// period and the valuation date, less those since (at least 1: a loan that
// amortizes fully before its maturity repays the rest at that payment). A
// loan whose amortizing payments all fall on or before the valuation date,
// with payments still to come, is refused: its dates and term disagree.
func (b *Bond) planLevel(val time.Time) error {
	m := b.Mortgage
	if m.Origination.After(val) {
		return fmt.Errorf("origination_date %s is after the valuation date %s", m.Origination.Format(yamlx.DateLayout), val.Format(yamlx.DateLayout))
	}
	step := b.step()
	total := m.AmortizationMonths / step
	ioEnd := addMonths(m.Origination, m.IOMonths)
	past := 0
	for k := 0; past < total; k++ {
		d := addMonths(b.Maturity, -k*step)
		if !d.After(ioEnd) {
			break
		}
		if !d.After(val) {
			past++
		}
	}
	n := len(b.couponMonths)
	if total > 0 && past >= total && n > 1 {
		// Every amortizing payment is on or before the valuation date, yet
		// par is outstanding and payments remain: the dates and term
		// disagree (a loan fully amortized before its maturity is paid off).
		return fmt.Errorf("amortization_months %d from origination_date %s (after io_months %d) is fully paid by the valuation date %s, but par %v is outstanding to maturity_date %s: check the dates and the amortization term",
			m.AmortizationMonths, m.Origination.Format(yamlx.DateLayout), m.IOMonths, val.Format(yamlx.DateLayout), b.Par, b.Maturity.Format(yamlx.DateLayout))
	}
	b.levelN = make([]int, n)
	left := total - past
	for j := range b.levelN {
		if total == 0 || !addMonths(b.Maturity, -(n-1-j)*step).After(ioEnd) {
			continue // interest only
		}
		b.levelN[j] = max(left, 1)
		left--
	}
	return nil
}

// levelShare is the share of the par outstanding before payment j that it
// repays at annual period rate rate: 0 interest only, 1 at maturity or with
// at most one amortizing payment left, else the level payment's principal
// share P / B − i.
func (b *Bond) levelShare(j int, rate float64) float64 {
	if j == len(b.couponMonths)-1 {
		return 1
	}
	return b.levelPrincipal(b.levelN[j], rate)
}

// levelPrincipal is the share of the par outstanding that an amortizing
// payment with n payments left (0: interest only) repays at annual period
// rate rate: 0 interest only, 1 with at most one left, else P / B − i.
func (b *Bond) levelPrincipal(n int, rate float64) float64 {
	switch {
	case n == 0:
		return 0
	case n == 1:
		return 1
	}
	i := rate / float64(b.Frequency)
	if i == 0 {
		return 1 / float64(n)
	}
	return i/(1-math.Pow(1+i, -float64(n))) - i
}

// fillLevel writes into dst (a schedule's shares from month from) the
// shares of the months after month start: 0 but in payment months, payment
// j's share at rate(j), the last month 1. It stops after the first share
// of 1 (the months after it cannot be reached).
func (b *Bond) fillLevel(dst []float64, from, start int, rate func(j int) float64) {
	clear(dst[start-from:])
	dst[len(dst)-1] = 1 // maturity, unless an earlier payment ends the loan
	for j, u := range b.couponMonths {
		if u <= start {
			continue
		}
		s := b.levelShare(j, rate(j))
		dst[u-from-1] = s
		if s == 1 {
			return
		}
	}
}

// levelSchedule builds a mortgage's schedule at its calibration month
// (always 0: a mortgage is never bought): sched, the shares the holding is
// valued on (the payment as now solved: every period at the current
// period's rate), and for a floating loan run, the projection's (each
// period at its own rate, re-solved at each reset). A fixed loan's are the
// same, run nil. The last share is 1 (the balloon); a fully amortizing
// loan's first 1 is its last payment.
func (b *Bond) levelSchedule(month int) *schedule {
	n := b.MaturityMonth() - month
	sch := &schedule{sched: make([]float64, n)}
	now := b.periodRates[0]
	b.fillLevel(sch.sched, month, month, func(int) float64 { return now })
	if b.Floating {
		sch.run = make([]float64, n)
		b.fillLevel(sch.run, month, month, func(j int) float64 { return b.periodRates[j] })
	}
	b.fillPrepay(sch, month) // deterministic prepayment (AM2a), nil when none
	return sch
}

// resolve rebuilds the schedule h is valued on after the reset at the end
// of month (a floating level-payment loan's): the payment re-solved at the
// new period's rate (couponMonths[h.next]) on the remaining term, and the
// expected balances the balance-weighted amortization divides by. In place:
// the step's own copy.
func (e *events) resolve(h *Holding, month int) {
	b := h.Bond
	if h.next >= len(b.couponMonths) {
		return
	}
	rate := b.periodRates[h.next]
	b.fillLevel(e.val.sched, e.from, month, func(int) float64 { return rate })
	e.val.setBalSum(month - e.from)
}
