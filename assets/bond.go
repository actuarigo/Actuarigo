package assets

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Bond is one corporate bond holding: fixed or floating rate, principal at
// maturity or on a schedule (a sinking fund, sinks.go), optionally callable
// at par or a premium (calls.go).
type Bond struct {
	ID          string
	Par         float64
	BookValue   float64 // excluding accrued interest
	MarketValue float64 // clean, excluding accrued interest
	CouponRate  float64 // fixed: the coupon rate; floater: the rate of the current coupon period
	Frequency   int     // coupons a year: 1, 2, 4 or 12
	Maturity    time.Time
	Index       string  // floater: index tenor in the interest rate scenarios, such as 3m
	IndexMonths int     // Index in months
	Spread      float64 // floater: margin over the index at each reset
	Rating      string  // optional; in the file's ratings.scheme
	DefaultRate float64 // annual, net of recoveries, when HasDefault (else by rating, else the portfolio's)
	HasDefault  bool
	SBACategory SBACategory // optional eligibility tag, packed in existing padding
	Floating    bool
	// scheduleGiven reports whether the holdings row gave
	// statement_schedule (Config.HasStatementSchedule).
	scheduleGiven bool
	// bought is purchase_date (TB1b), which a table indexed by time held
	// counts from: days since 1970-01-01, plus 1; 0 when blank (the
	// valuation date). Packed in existing padding (PurchaseDate).
	bought     int32
	Template   string // the template a purchased bond was bought from; "" for in-force
	AssetClass string // the asset_class label (AssetClasses); "" when blank, reported as other
	Segment    string // the reserved segment column (VB01_2c), read only by structure; "" when blank
	// StatementSchedule is the statement_schedule label (StatementSchedules):
	// a bond's D when blank, an external asset's "" when blank. A label
	// only: no behavior depends on it.
	StatementSchedule string
	// Cap and Floor bound a floater's reset coupon (nil: none):
	// min(max(index rate + spread, floor), cap).
	Cap, Floor *float64
	// Attrs are the holding's declared attributes (the holdings layout's
	// attributes:), by name; nil when the layout declares none.
	Attrs map[string]string
	// Portfolio is the name of the portfolio that holds it (a model's
	// asset_portfolios); a bought bond's
	// is PortfolioReinvestment.
	Portfolio string

	// Mortgage is a commercial mortgage loan's own fields (the
	// mortgage_holdings record, mortgage.go); nil for any other holding.
	Mortgage *MortgageTerms
	// Structured is a structured holding's own fields (the
	// structured_holdings record, structured.go); nil for any other.
	Structured *StructuredTerms

	// PrincipalSchedule and CallRule are Go hooks (hooks.go), nil unless
	// set in Go: a holdings file has no value for them (its sinking fund
	// fields and schedule rows build their own, built; its call fields theirs,
	// call).
	PrincipalSchedule PrincipalSchedule
	CallRule          CallRule

	// sinks is the bond's sinking fund (its row's sink fields) or principal
	// schedule rows, as read (sinks.go); nil: none. built is the
	// PrincipalSchedule made from them at load (buildSinks), nil when no
	// sink falls after the valuation date.
	sinks *sinkFund
	built PrincipalSchedule

	// call is the bond's call terms from its holdings row or a call
	// schedule file (calls.go); nil: not callable (but for a Go CallRule).
	// callPrices, set by calibration, is the price in effect at each coupon
	// month, 0 where the call is not tested.
	call       *callTerms
	callPrices []float64
	// makeWhole reports whether the row gave make_whole_spread (loaded and
	// ignored, with a load-report note).
	makeWhole bool
	// pbr is the holding's PBR credit rating, 1 to 21, under default costs
	// or spreads by VM-20 (pbrrating.go; set by checkDefaultCosts); 0 for
	// none.
	pbr uint8
	// credit are the row's VM-20 credit columns (agency ratings, OAS;
	// readCredit); nil when it gives none.
	credit *creditInputs

	// extension is the holding's balloon extension rule (extension.go),
	// resolved from its portfolio's assumptions; nil: off.
	extension *extensionRule

	purchased int // projection month of purchase; 0 for in-force
	// Survival is the survival from defaults since purchase at the
	// valuation date (default_survival, a rolled snapshot's row, VB01_4d):
	// the share of each payment defaults.method haircut has already cut;
	// nil: 1.
	Survival *float64
	line     int // the line of its holdings file read through a user's layout, for a rejection; 0 otherwise

	// ext is an external asset's cash flows and calibration (external.go);
	// nil for a bond.
	ext *ExternalAsset

	// assumed is the holding's own investment expense and default rate,
	// resolved from its portfolio's holding rules (pool.go), or a bought
	// bond's from the strategy's bought_assets; nil: the Config's.
	assumed *holdingAssumptions

	// A purchased bond's template and spread table, which reprice it.
	tmpl    *Template
	spreads *SpreadTable

	// Set by calibration at the valuation date (or the purchase month).
	couponMonths []int     // projection months holding a coupon date, ascending; the last is maturity
	periodRates  []float64 // coupon rate of the period ending in couponMonths[i]
	accrued      float64   // accrued interest at the valuation date (0 when purchased)
	// accruedGiven is the holdings row's accrued_interest, or nil (the
	// whole-month rule); accrual0 is then the annual rate the months up to
	// the first coupon accrue at, so that the first coupon is the
	// contractual one: (par × coupon / frequency − accrued) spread evenly.
	accruedGiven *float64
	accrual0     *float64
	bookYield    float64 // monthly effective book yield j (fixed bonds)
	mvSpread     float64 // annual spread over the curve that reproduces MarketValue

	// sch is the bond's expected principal schedule; nil: a bullet, par
	// at maturity.
	sch *schedule
	// levelN is a mortgage's amortizing payments left at each payment
	// (couponMonths), 0 for interest only (planLevel); nil for a bond.
	levelN []int
	// windowFirst is a structured holding's first payment in its window
	// (an index of couponMonths, checkWindow); 0 for any other.
	windowFirst int
	// windowCall is a structured holding's expected call month, the first
	// payment on or after expected_call_date (checkWindow, AM3b); 0: none.
	windowCall int
	// prepayJ is a mortgage's prepaid share at each payment and penaltyJ a
	// step_down loan's penalty rate at each (planPrepay, AM2a); nil: none.
	prepayJ, penaltyJ []float64
}

// schedule is a bond's expected principal (AM0a): shares of the current
// par, not amounts, so they hold through Config.Scale, par decrement
// defaults and partial sales, which all scale par. Read-only after
// calibration and shared by every copy of the config (Config.Scale,
// ForScenario); a recalibration builds a new one.
type schedule struct {
	// sched is the expected principal before scenario events, from the
	// calibration month on: sched[k] is the share of the par outstanding at
	// the start of month from+k+1 repaid at the end of it (0 to 1); the last
	// entry is 1 (the final principal month).
	sched []float64
	// run is a floating level-payment loan's projection shares (each
	// period's payment re-solved at the scenario's rate, mortgage.go); sched
	// is then the schedule it is valued on at calibration. nil: sched.
	run []float64
	// prepay is the deterministic prepayment share on the same months,
	// applied to the par left after sched's (AM2a); nil: none.
	prepay []float64
	// penalty is a step_down loan's penalty rate on the same months, where
	// prepay is set (AM2a); nil otherwise.
	penalty []float64
	// Set by calibration: from is the calibration month, and balSum[k] the
	// expected balance from month from+k+1 to the end per 1 of par
	// outstanding at its start, balSum[k] = 1 + (1 − sched[k])(1 −
	// prepay[k]) · balSum[k+1], the last 1: what a floater's
	// balance-weighted amortization divides by.
	from   int
	balSum []float64
}

// MaturityMonth is the projection month holding the maturity date.
func (b *Bond) MaturityMonth() int { return b.couponMonths[len(b.couponMonths)-1] }

// AccruedInterest is the accrued interest at the valuation date.
func (b *Bond) AccruedInterest() float64 { return b.accrued }

// BookYield is the annual effective book yield of a fixed bond or an external
// asset (0 for a floater, or an external asset, that amortizes straight-line):
// (1 + j)^12 − 1 of the monthly accrual yield j on monthly accruals (coupon
// rate / 12 a month), not a bond-equivalent yield on the coupon dates.
func (b *Bond) BookYield() float64 {
	if b.Floating {
		return 0
	}
	return math.Pow(1+b.bookYield, 12) - 1
}

// firstIncome is the holding's income in projection month 1 before
// expenses and defaults (coupon accrual plus amortization, as Project
// books it): book value × the monthly book yield for a fixed bond or an
// external asset that solves one; for a floater, its first period's coupon
// accrual plus straight-line amortization to maturity; for an external
// asset amortizing straight-line, its first month's accrual plus
// straight-line amortization to its last flow.
func (b *Bond) firstIncome() float64 {
	if x := b.ext; x != nil {
		accrual := 0.0
		if len(x.accrual) > 0 {
			accrual = x.accrual[0]
		}
		switch {
		case x.last <= 1:
			return accrual + b.Par - b.BookValue
		case x.straight:
			return accrual + (b.Par-b.BookValue)/float64(x.last)
		}
		return b.BookValue * x.bookYield
	}
	if !b.Floating && b.MaturityMonth() > 1 {
		return b.BookValue * b.bookYield
	}
	rate := b.periodRates[0]
	if b.accrual0 != nil {
		rate = *b.accrual0
	}
	accrual := b.Par * rate / 12
	if b.sch != nil && b.MaturityMonth() > 1 {
		return accrual + (b.Par-b.BookValue)/b.sch.balSum[0] // balance-weighted (events.go)
	}
	if b.MaturityMonth() <= 1 {
		return accrual + b.Par - b.BookValue
	}
	return accrual + (b.Par-b.BookValue)/float64(b.MaturityMonth())
}

// BookYield is the holdings' annual effective book yield at the valuation
// date: their income in projection month 1 before expenses and defaults
// (firstIncome) over their book value, (1 + that)^12 − 1; 0 with no book
// value. For fixed bonds it is the book-value-weighted mean of their
// monthly book yields, annualized. Cash does not count.
func (c *Config) BookYield() float64 {
	var income, book float64
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if b.BookValue <= 0 || len(b.periodRates) == 0 && b.ext == nil {
			continue
		}
		income += b.firstIncome()
		book += b.BookValue
	}
	if !(book > 0) {
		return 0
	}
	return math.Pow(1+income/book, 12) - 1
}

// MarketSpread is the annual spread over the scenario curve (or, with no
// scenarios, the level annual yield) that discounts the remaining cash flows
// to the market value plus accrued interest at the valuation date.
func (b *Bond) MarketSpread() float64 { return b.mvSpread }

// marketSpread is the spread over the curve that the market value discounts
// at, at the end of month: a holding's calibrated spread; a bond bought from
// a template is repriced from the template, its own spread or the spread
// table's for its rating at its years to maturity.
func (b *Bond) marketSpread(month int) float64 {
	if b.tmpl == nil {
		return b.mvSpread
	}
	return b.tmpl.spreadAt(b.spreads, float64(b.MaturityMonth()-month)/12, month)
}

func (b *Bond) step() int { return 12 / b.Frequency }

// zeroFrequency is a zero coupon's Frequency: it has no coupon dates (its
// one payment is par at maturity), and a coupon of 0 per period.
const zeroFrequency = 1

// zero reports whether b is a zero coupon: a fixed bond with coupon rate 0.
func (b *Bond) zero() bool {
	return !b.Floating && b.CouponRate == 0 && b.Mortgage == nil && b.Structured == nil
}

// accrualRate uses the contractual remaining coupon in the first period
// when the opening accrued interest is supplied by the holdings row.
func (b *Bond) accrualRate(i int) float64 {
	if i == 0 && b.accrual0 != nil {
		return *b.accrual0
	}
	return b.periodRates[i]
}

// bounded is a floater's reset coupon rate within its floor and cap.
func (b *Bond) bounded(rate float64) float64 {
	if b.Floor != nil {
		rate = max(rate, *b.Floor)
	}
	if b.Cap != nil {
		rate = min(rate, *b.Cap)
	}
	return rate
}

var bondColumns = []string{"asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "frequency", "maturity_date", "index", "spread"}

// optionalBondColumns may be left out of a holdings file (the legacy
// holdings file, read through the built-in layouts: holdings.go).
var optionalBondColumns = []string{"rating", "default_rate", "source", "accrued_interest", "apply_defaults", "cashflow_id", "vendor_duration", "asset_class", "segment", "default_survival",
	"moodys_rating", "sp_rating", "fitch_rating", "dbrs_rating", "realpoint_rating", "am_best_rating", "designation_adjusted", "oas"}

// AssetClasses are the asset_class labels, in report order. A label only:
// no behavior depends on it.
var AssetClasses = []string{"treasury", "agency", "municipal", "corporate", "private", "mbs", "mortgage", "cmbs", "clo", "abs", "private_credit", "other"}

// alwaysReportedClasses are the classes a run with asset classes reports
// whether or not a holding carries them (the labels before AM0b); a later
// label is reported only when in use (Config.reportedClasses), so a run
// that uses none writes the same columns as before.
var alwaysReportedClasses = []string{"treasury", "agency", "municipal", "corporate", "private", "mbs", "mortgage", "other"}

// reportedClasses are the classes the outputs report, in AssetClasses
// order: alwaysReportedClasses, and any other label some holding or
// template carries.
func (c *Config) reportedClasses() []string {
	used := map[string]bool{}
	for i := range c.Bonds {
		used[c.Bonds[i].AssetClass] = true
	}
	for i := range c.Templates {
		used[c.Templates[i].AssetClass] = true
	}
	var out []string
	for _, cl := range AssetClasses {
		if used[cl] || slices.Contains(alwaysReportedClasses, cl) {
			out = append(out, cl)
		}
	}
	return out
}

// setLabels sets HasAssetClass (some holding or template gives an
// asset_class) and HasStatementSchedule (some holding's row gives a
// statement_schedule) from the holdings and templates.
func (c *Config) setLabels() {
	c.HasAssetClass, c.HasStatementSchedule = false, false
	for i := range c.Bonds {
		c.HasAssetClass = c.HasAssetClass || c.Bonds[i].AssetClass != ""
		c.HasStatementSchedule = c.HasStatementSchedule || c.Bonds[i].scheduleGiven
	}
	for _, tp := range c.Templates {
		c.HasAssetClass = c.HasAssetClass || tp.AssetClass != ""
	}
}

// StatementSchedules are the statement_schedule labels: the statutory
// schedule a holding is reported on (D bonds, B mortgage loans, BA other
// long-term invested assets). A label only: no behavior depends on it.
var StatementSchedules = []string{"D", "B", "BA"}

// The records' default statement schedules, for a blank cell: bonds and
// structured D, mortgages B (AM1c, AM2c); an external asset has none.
const (
	ScheduleBonds     = "D"
	ScheduleMortgages = "B"
)

// checkStatementSchedule checks s is blank or a statement schedule, and
// returns it trimmed and in upper case (ba is BA).
func checkStatementSchedule(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	return yamlx.ChoiceUpper("statement_schedule", s, StatementSchedules...)
}

// Class is the bond's asset class, other when blank.
func (b *Bond) Class() string {
	if b.AssetClass == "" {
		return "other"
	}
	return b.AssetClass
}

// checkClass checks class is blank or an asset class, and returns it
// trimmed and in lower case.
func checkClass(class string) (string, error) {
	if strings.TrimSpace(class) == "" {
		return "", nil
	}
	c, err := yamlx.Choice("asset_class", class, AssetClasses...)
	return c, yamlx.Hint(err, "or blank: other")
}

// parseBond reads a bond's row: get returns a field's value in the
// engine's text form ("" for blank, and for a field the file does not
// have). warn receives the row's load warnings.
func parseBond(get func(string) string, warn func(string)) (Bond, error) {
	return parseRow(get, warn, rowBond)
}

// rowKind is the record a row parseRow reads is from.
type rowKind int

const (
	rowBond       rowKind = iota
	rowMortgage           // mortgage_holdings (parseMortgage)
	rowStructured         // structured_holdings (parseStructured)
)

// parseRow is parseBond, and for a mortgage loan's row (parseMortgage) or a
// structured holding's (parseStructured) its own fields too: a mortgage's
// frequency is payment_frequency, a structured holding's maturity
// window_end_date.
func parseRow(get func(string) string, warn func(string), kind rowKind) (Bond, error) {
	mortgage := kind == rowMortgage
	b := Bond{ID: get("asset_id")}
	var errs errList
	num := func(k string) float64 {
		v, err := yamlx.ParseFinite(get(k))
		if err != nil {
			errs.addf("%s %q is not a %s", k, get(k), yamlx.Number(err))
		}
		return v
	}
	if b.ID == "" {
		errs.addf("asset_id is blank")
	}
	couponTypes := []string{"fixed", "float"}
	if kind == rowStructured {
		couponTypes = structuredCouponTypes
	}
	wac := false
	if t, err := yamlx.Choice("coupon_type", get("coupon_type"), couponTypes...); err != nil {
		errs = append(errs, err)
	} else {
		b.Floating = t == "float"
		wac = t == CouponWAC
	}
	b.Par, b.BookValue, b.MarketValue, b.CouponRate = num("par"), num("book_value"), num("market_value"), num("coupon_rate")
	errs = yamlx.AppendErrs(errs, yamlx.Positive("par", b.Par),
		yamlx.Positive("book_value", b.BookValue), yamlx.Positive("market_value", b.MarketValue))
	// A floater's current coupon may be negative: an index reset below 0
	// with no floor (a rolled holdings file writes it as projected).
	lowest := 0.0
	if b.Floating {
		lowest = -0.5
	}
	if b.CouponRate < lowest || b.CouponRate > 0.5 {
		errs.addf("coupon_rate = %v looks wrong (use a decimal, e.g. 0.05)", b.CouponRate)
	}
	freqName := "frequency"
	if mortgage {
		freqName = "payment_frequency"
		readMortgage(&b, get, num, &errs)
	}
	matName := "maturity_date"
	if kind == rowStructured {
		matName = "window_end_date"
		readStructured(&b, get, &errs)
		b.Structured.WAC = wac
	}
	switch f, err := strconv.Atoi(get("frequency")); {
	case b.zero():
		// One payment of par at maturity: no coupon dates.
		b.Frequency = zeroFrequency
		if get("frequency") != "" {
			warn(fmt.Sprintf("asset %s: coupon_rate 0 is a zero coupon, so its frequency %s is ignored", b.ID, get("frequency")))
		}
	case err != nil || (f != 1 && f != 2 && f != 4 && f != 12):
		errs.addf("%s %q must be 1, 2, 4 or 12", freqName, get("frequency"))
	default:
		b.Frequency = f
	}
	var err error
	if b.Maturity, err = yamlx.ParseDate(get("maturity_date")); err != nil {
		errs.addf("%s %q must be YYYY-MM-DD", matName, get("maturity_date"))
	}
	if b.Floating {
		b.Index = get("index")
		if tn, err := scenarios.ParseTenor(b.Index); err != nil {
			errs.addf("index: %w", err)
		} else {
			b.IndexMonths = tn.Months
		}
		b.Spread = num("spread")
		if math.Abs(b.Spread) > 0.2 {
			errs.addf("spread = %v looks wrong (use a decimal, e.g. 0.0150 for 150 bps)", b.Spread)
		}
		bound := func(k string) *float64 {
			if get(k) == "" {
				return nil
			}
			v := num(k)
			if math.Abs(v) > 0.5 {
				errs.addf("%s = %v looks wrong (use a decimal, e.g. 0.07 for 7%%)", k, v)
			}
			return &v
		}
		b.Cap, b.Floor = bound("cap"), bound("floor")
		if b.Cap != nil && b.Floor != nil && *b.Floor > *b.Cap {
			errs.addf("floor %v is above cap %v", *b.Floor, *b.Cap)
		}
	} else if get("index") != "" || get("spread") != "" {
		errs.addf("index and spread are for floaters; leave them blank for a fixed bond")
	} else if get("cap") != "" || get("floor") != "" {
		errs.addf("cap and floor are for floaters; leave them blank for a fixed bond")
	}
	if get("accrued_interest") != "" {
		v := num("accrued_interest")
		if b.Floating && b.CouponRate < 0 {
			// A negative coupon accrues negative interest.
			if v > 0 {
				errs.addf("accrued_interest = %v must not be above 0 on a negative coupon_rate %v", v, b.CouponRate)
			}
		} else {
			errs = yamlx.AppendErrs(errs, yamlx.NonNegative("accrued_interest", v))
		}
		b.accruedGiven = &v
	}
	for _, k := range externalOnlyColumns {
		if k == "accrued_interest" {
			continue // a bond's own, or blank for whole months
		}
		if get(k) != "" {
			errs.addf("%s is for external rows (source external); leave it blank for a bond", k)
		}
	}
	readCallFields(&b, get, num, &errs)
	if b.call != nil && b.zero() {
		warn(fmt.Sprintf("asset %s: a zero coupon has no coupon dates before maturity, so its call is never tested (calls are tested on coupon dates)", b.ID))
	}
	for _, r := range reservedFields {
		if get(r.name) != "" {
			errs.addf("%s is set, but %s are not modeled yet (a Go hook exists, %s; until then leave the column unmapped or blank)", r.name, r.feature, r.hook)
		}
	}
	parseSinks(&b, get, num, &errs)
	readRating(&b, get, num, &errs)
	switch {
	case mortgage:
		checkMortgage(&b, &errs)
	case kind == rowStructured:
		checkStructured(&b, &errs)
	case b.StatementSchedule == "":
		b.StatementSchedule = ScheduleBonds
	}
	if get("default_survival") != "" { // the haircut's survival since purchase (a rolled snapshot's row)
		v := num("default_survival")
		if !(v > 0 && v <= 1) {
			errs.addf("default_survival = %v must be above 0 and at most 1", v)
		}
		b.Survival = &v
	}
	if err := errors.Join(errs...); err != nil {
		return Bond{}, fmt.Errorf("asset %s: %w", b.ID, err)
	}
	return b, nil
}

// readRating reads the rating, default_rate, asset_class and
// statement_schedule columns, which bonds and external rows share (a
// blank statement_schedule stays blank: parseBond gives a bond D).
func readRating(b *Bond, get func(string) string, num func(string) float64, errs *errList) {
	class, err := checkClass(get("asset_class"))
	if err != nil {
		errs.addf("%w", err)
	}
	b.AssetClass = class
	sched, err := checkStatementSchedule(get("statement_schedule"))
	if err != nil {
		errs.addf("%w", err)
	}
	b.StatementSchedule, b.scheduleGiven = sched, sched != ""
	b.Rating = get("rating")
	b.Segment = strings.TrimSpace(get("segment"))
	if s := get("purchase_date"); s != "" {
		d, err := yamlx.ParseDate(s)
		if err != nil {
			errs.addf("purchase_date %q must be YYYY-MM-DD", s)
		}
		b.setPurchaseDate(d)
	}
	var validCategory bool
	b.SBACategory, validCategory = parseSBACategory(get("sba_category"))
	if !validCategory {
		errs.addf("%w", yamlx.ChoiceError("sba_category", get("sba_category"), sbaCategoryField.Choices...))
	}
	readCredit(b, get, num, errs)
	if get("default_rate") != "" {
		b.DefaultRate, b.HasDefault = num("default_rate"), true
		if b.DefaultRate < 0 || b.DefaultRate >= 0.5 {
			errs.addf("default_rate = %v looks wrong (use a decimal, e.g. 0.0020 for 20 bps)", b.DefaultRate)
		}
	}
}

// calibrate builds the coupon schedule from the valuation date, with the
// interest accrued at that date, and calibrates the bond at month 0.
func (b *Bond) calibrate(val time.Time, cv Curve) error {
	if limit := val.AddDate(yamlx.MaxBondTermYears, 0, 0); b.Maturity.After(limit) {
		return yamlx.OverLimit("maturity_date", b.Maturity.Format(yamlx.DateLayout), limit.Format(yamlx.DateLayout),
			fmt.Sprintf("a bond matures at most %d years after the valuation date; check the date", yamlx.MaxBondTermYears))
	}
	step := b.step()
	// The coupon months from the maturity back, then put in order.
	b.couponMonths = nil
	for k := 0; ; k++ {
		d := addMonths(b.Maturity, -k*step)
		if !d.After(val) {
			break
		}
		b.couponMonths = append(b.couponMonths, monthOf(val, d))
	}
	slices.Reverse(b.couponMonths)
	if b.zero() && b.tmpl == nil {
		b.couponMonths = []int{monthOf(val, b.Maturity)}
	}
	b.setCallPrices(val)
	if b.Mortgage != nil {
		if err := b.checkLockout(); err != nil {
			return err
		}
		if err := b.planLevel(val); err != nil {
			return err
		}
		b.planPrepay()
	}
	if b.Structured != nil {
		if err := b.checkWindow(val); err != nil {
			return err
		}
	}
	b.accrual0 = nil
	if b.accruedGiven != nil {
		// Used as is; the months to the first coupon accrue the rest of it.
		coupon := b.Par * b.CouponRate / float64(b.Frequency)
		if a := *b.accruedGiven; (coupon >= 0 && a > coupon) || (coupon < 0 && a < coupon) {
			return fmt.Errorf("accrued_interest %v is more than the first coupon, %v", a, coupon)
		}
		b.accrued = *b.accruedGiven
		r := (coupon - b.accrued) / float64(b.couponMonths[0]) * 12 / b.Par
		b.accrual0 = &r
		return b.calibrateAt(0, cv)
	}
	elapsed := min(max(step-b.couponMonths[0], 0), step-1)
	b.accrued = b.Par * b.CouponRate / 12 * float64(elapsed)
	return b.calibrateAt(0, cv)
}

// calibrateAt sets the coupon rates of each period and solves the book
// yield and market value spread at the end of projection month (0 for the
// valuation date), from the bond's schedule, BookValue, MarketValue and
// accrued interest.
func (b *Bond) calibrateAt(month int, cv Curve) error {
	step := b.step()
	b.periodRates = make([]float64, len(b.couponMonths))
	for i, m := range b.couponMonths {
		if i == 0 || !b.Floating {
			b.periodRates[i] = b.CouponRate
		} else {
			b.periodRates[i] = b.bounded(cv.Rate(m-step, b.IndexMonths) + b.Spread)
		}
	}

	if b.Mortgage != nil {
		// level_payment (mortgage.go): a loan's schedule is its own, so a
		// PrincipalSchedule on it is an error (one mechanism, D3).
		if b.PrincipalSchedule != nil || b.built != nil {
			return errors.New("a mortgage loan's principal is its level-payment schedule; it takes no principal schedule (sinking fund rows or a PrincipalSchedule hook)")
		}
		b.sch = b.levelSchedule(month)
	} else if b.Structured != nil {
		// window (structured.go): its own schedule, as a mortgage's.
		if b.PrincipalSchedule != nil || b.built != nil {
			return errors.New("a structured holding's principal is its window schedule; it takes no principal schedule (principal schedule rows or a PrincipalSchedule hook)")
		}
		b.sch = b.windowSchedule(month)
	} else if err := b.expandSchedule(month); err != nil {
		// A PrincipalSchedule (built from the files, or a Go hook) becomes
		// the schedule vector: one path for both.
		return err
	}
	if b.sch != nil {
		return b.calibrateSched(month, cv)
	}
	if !b.Floating {
		n := b.MaturityMonth() - month
		c := b.CouponRate / 12
		price := func(j float64) float64 {
			v := 1 / (1 + j)
			vn := math.Pow(v, float64(n))
			annuity := float64(n)
			if j != 0 {
				annuity = (1 - vn) / j
			}
			return b.Par * (c*annuity + vn)
		}
		if b.accrual0 != nil && month == 0 {
			// The first period accrues at accrual0: the book value rolls
			// on that accrual stream.
			price = func(j float64) float64 {
				v, d, pv := 1/(1+j), 1.0, 0.0
				for t := 1; t <= n; t++ {
					d *= v
					rate := b.CouponRate
					if t <= b.couponMonths[0] {
						rate = *b.accrual0
					}
					pv += rate / 12 * d
				}
				return b.Par * (pv + d)
			}
		}
		j, ok := solveDecreasing(price, b.BookValue, -0.04, 0.1)
		if !ok {
			return fmt.Errorf("no book yield between -40%% and 214%% a year reproduces book_value %v", b.BookValue)
		}
		b.bookYield = j
	}

	if b.tmpl != nil {
		// Bought at par on its purchase spread (Template.Bond).
		b.mvSpread = b.marketSpread(month)
		return nil
	}
	s, ok := solveDecreasing(func(s float64) float64 { return b.dirtyValue(month, s, b.Par, cv) }, b.MarketValue+b.accrued, -0.5, 2)
	if !ok {
		return fmt.Errorf("no spread between -50%% and 200%% reproduces market_value %v%s", b.MarketValue, b.curveNote(month, cv))
	}
	b.mvSpread = s
	return nil
}

// calibrateSched is calibrateAt's arithmetic for a bond with an expected
// principal schedule (sched): the fixed book yield and the market spread on
// the expected balance. The bullet (nil sched) keeps calibrateAt's own
// arithmetic: these sums round differently.
func (b *Bond) calibrateSched(month int, cv Curve) error {
	n := b.MaturityMonth() - month
	if err := b.checkSched(n); err != nil {
		return err
	}
	sch := *b.sch // a copy: the config's copies share the one calibrated before
	sch.from, sch.balSum = month, make([]float64, n)
	b.sch = &sch
	b.sch.setBalSum(0)

	if !b.Floating {
		// BookValue = Par · Σ v^k (b_{k−1} rate_k / 12 + b_{k−1} − b_k):
		// monthly accrual on the expected par, principal at par when repaid.
		first := b.couponMonths[0]
		price := func(j float64) float64 {
			v, d, bal, pv := 1/(1+j), 1.0, 1.0, 0.0
			for k := 1; k <= n; k++ {
				d *= v
				rate := b.CouponRate
				if b.accrual0 != nil && month == 0 && k <= first {
					rate = *b.accrual0
				}
				next := bal * b.keep(k-1)
				pv += d * (bal*rate/12 + bal - next)
				bal = next
			}
			return b.Par * pv
		}
		j, ok := solveDecreasing(price, b.BookValue, -0.04, 0.1)
		if !ok {
			return fmt.Errorf("no book yield between -40%% and 214%% a year reproduces book_value %v", b.BookValue)
		}
		b.bookYield = j
	}

	if b.tmpl != nil {
		b.mvSpread = b.marketSpread(month)
		return nil
	}
	s, ok := solveDecreasing(func(s float64) float64 { return b.dirtyValueSched(b.sch, month, s, b.Par, b.accrued, cv) }, b.MarketValue+b.accrued, -0.5, 2)
	if !ok {
		return fmt.Errorf("no spread between -50%% and 200%% reproduces market_value %v%s", b.MarketValue, b.curveNote(month, cv))
	}
	b.mvSpread = s
	return nil
}

// checkSched checks the schedule covers the n months to maturity, its
// shares are 0 to 1 and the last is 1, and prepay (when set) is as long.
func (b *Bond) checkSched(n int) error {
	if len(b.sch.sched) != n {
		return fmt.Errorf("the principal schedule has %d months, the bond %d to maturity", len(b.sch.sched), n)
	}
	if b.sch.prepay != nil && len(b.sch.prepay) != n {
		return fmt.Errorf("the prepayment schedule has %d months, the bond %d to maturity", len(b.sch.prepay), n)
	}
	for k, x := range b.sch.sched {
		if !(x >= 0 && x <= 1) {
			return fmt.Errorf("principal schedule month %d: share %v is not 0 to 1", k+1, x)
		}
	}
	for k, x := range b.sch.prepay {
		if !(x >= 0 && x <= 1) {
			return fmt.Errorf("prepayment schedule month %d: share %v is not 0 to 1", k+1, x)
		}
	}
	if b.sch.sched[n-1] != 1 {
		return fmt.Errorf("the principal schedule's last share is %v, not 1", b.sch.sched[n-1])
	}
	return nil
}

// keep is the share of the par at the start of schedule month k left at
// its end: (1 − sched[k])(1 − prepay[k]).
func (b *Bond) keep(k int) float64 { return b.sch.keep(k) }

// keep is the share of the par at the start of schedule month k left at
// its end: (1 − sched[k])(1 − prepay[k]).
func (s *schedule) keep(k int) float64 {
	x := 1 - s.sched[k]
	if s.prepay != nil {
		x *= 1 - s.prepay[k]
	}
	return x
}

// setBalSum sets balSum[k] for k from k0 on, from the end back.
func (s *schedule) setBalSum(k0 int) {
	n := len(s.sched)
	for k := n - 1; k >= k0; k-- {
		s.balSum[k] = 1
		if k < n-1 {
			s.balSum[k] += s.keep(k) * s.balSum[k+1]
		}
	}
}

// value is the dirty value at the end of month t of par's remaining flows
// at spread s: along the schedule (dirtyValueSched) when the bond has one,
// else the bullet's (dirtyValue).
func (b *Bond) value(t int, s, par float64, cv Curve) float64 {
	if b.sch != nil {
		return b.dirtyValueSched(b.sch, t, s, par, b.accrued, cv)
	}
	return b.dirtyValue(t, s, par, cv)
}

// schedFlows calls emit with each expected cash flow after the end of month
// t on a scheduled bond, along sch (the bond's, or a holding's own: a
// floating level-payment loan's re-solved schedule, events.go), par
// outstanding then: principal in the month it is
// repaid, the period's accrual on the expected balance at each coupon month
// (the unpaid accrual carried by the holding, or opening accrual at calibration).
// The first period uses the accrual rate from the ledger when the holdings
// row supplies accrued interest. Later resets use valuedRate.
func (b *Bond) schedFlows(sch *schedule, t int, par, accrued float64, cv Curve, emit func(u int, cf float64)) {
	i := 0
	for i < len(b.couponMonths) && b.couponMonths[i] <= t {
		i++
	}
	if i == len(b.couponMonths) {
		return
	}
	rate := b.valuedRate(i, t, cv)
	if i == 0 && b.accrual0 != nil {
		rate = b.accrualRate(i)
	}
	acc := accrued
	bal := par
	final := sch.from + len(sch.sched)
	for u := t + 1; u <= final; u++ {
		k := u - sch.from - 1
		acc += bal * rate / 12
		repaid := bal * sch.sched[k]
		bal -= repaid
		if sch.prepay != nil {
			p := bal * sch.prepay[k]
			repaid += p
			bal -= p
		}
		cf := repaid
		if u == b.couponMonths[i] || bal == 0 {
			cf += acc
			acc = 0
			if u == b.couponMonths[i] && i+1 < len(b.couponMonths) {
				i++
				rate = b.valuedRate(i, t, cv)
			}
		}
		emit(u, cf)
		if bal == 0 {
			return
		}
	}
}

// dirtyValueSched is dirtyValue on the expected flows of a scheduled bond
// along sch (schedFlows), each discounted at the curve at month t + spread s.
func (b *Bond) dirtyValueSched(sch *schedule, t int, s, par, accrued float64, cv Curve) float64 {
	var d discountSeries
	pv, bad := 0.0, false
	b.schedFlows(sch, t, par, accrued, cv, func(u int, cf float64) {
		base := 1 + cv.Rate(t, u-t) + s
		if base <= 0 {
			bad = true
			return
		}
		pv += cf * d.factor(base, u-t)
	})
	if bad {
		return math.Inf(1)
	}
	return pv
}

// periodStart is the month the period ending in couponMonths[i] starts:
// the payment month before it, or for the first a regular step before it.
// Every period is a regular step but a balloon extension's last when the
// extension is not a whole number of steps (extendedTo): that one starts
// at the payment before it.
func (b *Bond) periodStart(i int) int {
	if i > 0 {
		return b.couponMonths[i-1]
	}
	return b.couponMonths[0] - b.step()
}

// valuedRate is the coupon rate that values the period ending in
// couponMonths[i] at the end of month t: its rate when it has reset by t
// (and every period of a fixed bond); for a floater period that resets
// after t, at month u, the forward index rate over the period on the curve
// at t plus the margin,
//
//	forward(cv, t, u − t, IndexMonths) + Spread
//
// Valuation only: the projection's coupons (periodRates) reset to the
// scenario's index rate at the reset month.
func (b *Bond) valuedRate(i, t int, cv Curve) float64 {
	if b.Floating {
		if u := b.periodStart(i); u > t {
			return b.bounded(forward(cv, t, u-t, b.IndexMonths) + b.Spread)
		}
	}
	return b.periodRates[i]
}

// dirtyValue is the value at the end of month t of the remaining contractual
// cash flows on par, discounted at the curve at month t + spread s. Floater
// periods that reset after t are projected at the curve's forward index
// rates (valuedRate).
func (b *Bond) dirtyValue(t int, s, par float64, cv Curve) float64 {
	var d discountSeries
	var factors []float64
	var maturity, step int
	if c, ok := cv.(*monthlyCurve); ok && len(b.couponMonths) > 0 {
		maturity, step = b.MaturityMonth()-t, b.step()
		factors = c.coupons(t, maturity, step, s)
	}
	pv := 0.0
	for i, u := range b.couponMonths {
		if u <= t {
			continue
		}
		cf := par * b.valuedRate(i, t, cv) / float64(b.Frequency)
		if i == len(b.couponMonths)-1 {
			cf += par
		}
		term := u - t
		k := len(b.couponMonths) - 1 - i
		// A short final period can put earlier coupons off the regular grid.
		if k < len(factors) && maturity-k*step == term {
			pv += cf * factors[k]
			continue
		}
		base := 1 + cv.Rate(t, term) + s
		if base <= 0 {
			return math.Inf(1)
		}
		pv += cf * d.factor(base, term)
	}
	return pv
}

// curveNote is the curve context of a failed spread fit at the end of
// month: the lowest and highest spot rates the holding's remaining
// payments discount at, each with its term, or the first rate that cannot
// discount (not a number, or at or below −100%), so that an extreme curve
// rate is not taken for a wrong market_value. "" when no payment is left.
func (b *Bond) curveNote(month int, cv Curve) string {
	lo, hi, loTerm, hiTerm := math.Inf(1), math.Inf(-1), 0, 0
	for _, u := range b.couponMonths {
		if u <= month {
			continue
		}
		term := u - month
		r := cv.Rate(month, term)
		if math.IsNaN(r) || math.IsInf(r, 0) || r <= -1 {
			return fmt.Sprintf(": the curve's %d-month spot rate at month %d is %v, which cannot discount (check the interest rate scenarios)", term, month, r)
		}
		if r < lo {
			lo, loTerm = r, term
		}
		if r > hi {
			hi, hiTerm = r, term
		}
	}
	if loTerm == 0 {
		return ""
	}
	return fmt.Sprintf(" (the curve's spot rates for its payments at month %d run from %.4f%% at %d months to %.4f%% at %d months; check them as well as market_value)",
		month, lo*100, loTerm, hi*100, hiTerm)
}

// solveDecreasing finds x in [lo, hi] with f(x) = target for f decreasing.
// It fails (ok false) when the bracket holds no solution, or f is NaN at
// either end or at any midpoint (a bond whose price cannot be computed).
// Plain bisection, 200 steps to a width of 1e-15 (numeric.Bisect), kept so
// calibrated numbers do not move.
func solveDecreasing(f func(float64) float64, target, lo, hi float64) (float64, bool) {
	return numeric.Bisect(f, target, lo, hi, 200, 1e-15)
}

// monthOf is the projection month (from 1) holding date d, after the
// valuation date val: month t runs from val+1 day + (t−1) months to the day
// before val+1 day + t months, the months clamped to their last day as the
// liability period starts are (projection.AddMonths; calendar_test.go
// checks they agree).
func monthOf(val, d time.Time) int {
	s := val.AddDate(0, 0, 1)
	k := (d.Year()-s.Year())*12 + int(d.Month()) - int(s.Month())
	if addMonths(s, k).After(d) {
		k--
	}
	return k + 1
}

// addMonths moves d by n months, keeping the day of month but no later than
// the month's last day (so 31 Aug − 6 months is 28 or 29 Feb). It is
// projection.AddMonths (the assets package can't import projection).
func addMonths(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, d.Location()).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d.Day(), last)-1)
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// discountSeries reuses the last logarithm within one cash flow stream.
// This also covers flat extrapolation. Keep the original exponent at each
// term so a factor is independent of the other payments in the stream.
type discountSeries struct {
	base, logBase float64
}

func (d *discountSeries) factor(base float64, months int) float64 {
	if base != d.base || base == 0 {
		d.base, d.logBase = base, math.Log(base)
	}
	return math.Exp(-float64(months) / 12 * d.logBase)
}

// survival0 is the bond's survival from defaults since purchase at the
// valuation date: Survival, 1 when not given.
func (b *Bond) survival0() float64 {
	if b.Survival == nil {
		return 1
	}
	return *b.Survival
}
