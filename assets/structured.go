package assets

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Structured holdings (AM2c): CMBS, CLO and ABS tranches in one record,
// structured_holdings, read through a layout only (D17), into a Bond with
// Structured set, projected on the expected-principal schedule (Bond.sch,
// AM0a) of shape window.
//
// The payment months are the coupon months, run back from window_end_date
// (the holding's maturity) at 12 / frequency months. The window's payment
// months are those on or after window_start_date and after the valuation
// date, w_1 < … < w_n; principal is straight-line over them (D16), equal
// amounts of the current par: the share of the par outstanding repaid at
// w_j is 1 / (n − j + 1), 0 in every other month, so w_n repays the rest.
// A one-month window is a bullet at it. Coupons stop with the last
// principal: nothing is paid after window_end_date. The shares are of the
// current par (D4), so defaults and partial sales scale them.
//
// A CLO's reinvestment period (AM3b): with reinvestment_end_date, the
// window starts at the first payment date after it (and on or after
// window_start_date when that is given too). An expected_call_date, on any
// structure, is part of the expected schedule: the share at the first
// payment date on or after it is 1, so the balance left then is repaid at
// par and the schedule's final principal month moves to it; the shares
// before it are those of the full window. It is deterministic (in the book
// yield, the market spread and the analytics), not a rate-triggered call:
// a structured holding takes no call terms. No reinvestment-period
// extension, refinancing or reset is modeled.
//
// ABS collateral (AM3c): an abs row's collateral label (auto, card,
// student, equipment, other; blank other) groups the reports and is read
// by no calculation. A card row with no window start takes the window end
// (a one-date window: a bullet at the expected maturity); with a start it
// is a controlled-accumulation window as given. No collateral-level
// prepayment (ABS speed) or loss modeling; esoteric ABS (aircraft, whole
// business, timeshare) belong on external cash flows.
//
// No deal waterfall (owner decision 6): no sequential pay, no loss
// allocation from the collateral, no interest shortfalls, no coverage
// tests. legal_final_date caps a CMBS tranche's balloon extension: the
// extension pays as scheduled up to it and what is left on it
// (legalFinalMonths, extend); nothing else reads it.

// RecordStructuredHoldings is the structured security record.
const RecordStructuredHoldings = "structured_holdings"

// KindStructured is a structured holding's kind (assumptions.HoldingKinds).
const KindStructured = "structured"

// Structures are the structure labels; each is also its holding's default
// asset_class.
var Structures = []string{"cmbs", "clo", "abs"}

// StructureABS is the ABS structure, the only one that takes a collateral.
const StructureABS = "abs"

// Collaterals are the ABS collateral labels; CollateralOther the blank's,
// CollateralCard the one whose blank window start is a bullet.
var Collaterals = []string{"auto", "card", "student", "equipment", "other"}

const (
	CollateralCard  = "card"
	CollateralOther = "other"
)

// StructuredTerms are a structured holding's own fields (a Bond's
// Structured; nil for any other holding).
type StructuredTerms struct {
	Structure   string    // cmbs, clo or abs
	WindowStart time.Time // the first date principal may be paid
	// LegalFinal is the legal final date: an extension ends on or before
	// it (legalFinalMonths); zero when blank.
	LegalFinal time.Time
	// WAC reports coupon_type wac (a CMBS tranche paying the collateral's
	// weighted average coupon, AM3a): projected as fixed at the current
	// coupon_rate, so the label is all that differs from fixed (the
	// collateral's WAC drift is not modeled).
	WAC bool
	// ReinvestmentEnd is a CLO's reinvestment period end (AM3b): no
	// principal on or before it; zero when blank.
	ReinvestmentEnd time.Time
	// ExpectedCall is the expected call date (AM3b): the balance left is
	// repaid at par on the first payment date on or after it; zero when
	// blank.
	ExpectedCall time.Time
	// Collateral is an ABS tranche's collateral label (Collaterals; other
	// when blank), "" for CMBS and CLO; read by no calculation (AM3c).
	Collateral string
	// CardBullet reports a card ABS row whose blank window start took the
	// window end: a bullet at the expected maturity (AM3c).
	CardBullet bool
	// Extended reports a CMBS tranche already in window extension (the
	// row's extended: 1, which the rolled snapshot writes, AM4a): its
	// window_end_date is the extended one and no extension rule is applied
	// again (D7).
	Extended bool
}

// CouponWAC is the coupon_type of a CMBS tranche paying the collateral's
// weighted average coupon (AM3a).
const CouponWAC = "wac"

// structuredCouponTypes are a structured row's coupon types: wac on a CMBS
// tranche only (checkStructured).
var structuredCouponTypes = []string{"fixed", "float", CouponWAC}

// CouponType is the holding's coupon_type label: wac for a WAC tranche
// (StructuredTerms.WAC), float for a floater, else fixed.
func (b *Bond) CouponType() string {
	switch {
	case b.Structured != nil && b.Structured.WAC:
		return CouponWAC
	case b.Floating:
		return "float"
	}
	return "fixed"
}

// wacNote is the load report's line for a portfolio's WAC tranches: how
// they are projected, or "" with none.
func wacNote(bonds []Bond) string {
	n := 0
	for i := range bonds {
		if s := bonds[i].Structured; s != nil && s.WAC {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	what := "tranches give"
	if n == 1 {
		what = "tranche gives"
	}
	return fmt.Sprintf("%d CMBS %s coupon_type wac; a WAC coupon is projected as fixed at the current coupon_rate (the collateral's WAC drift is not modeled)", n, what)
}

// structuredReserved are the structured fields a row must leave blank, and
// the spec each waits for: none since AM3b and AM3c.
var structuredReserved []string

// bondField is the bond holdings catalog's field name, for a record that
// reads it alike (the floater fields).
func bondField(name string) layout.Field {
	for _, f := range bondHoldingsCatalog.Fields {
		if f.Name == name {
			return f
		}
	}
	panic("assets: no bond holdings field " + name)
}

var structuredHoldingsCatalog = &layout.Catalog{
	Record:         RecordStructuredHoldings,
	Name:           "structured holdings field",
	Records:        "structured holdings",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "window_end_date"},
	Fields: []layout.Field{
		assetIDField("The tranche's identifier, unique in the portfolio and across the portfolios a projection selects; a CUSIP is typical."),
		{Name: "structure", Label: "Structure", Kind: layout.Text, Required: true, Choices: Structures,
			Help:    "cmbs, clo or abs. Every structure projects alike: principal straight-line over its window, no deal waterfall, no collateral-level prepayment (ABS speed) or loss modeling. Also the default sector. A tranche rated below A loads with a warning recommending external cash flows. " + StructuredRedLine,
			Aliases: []string{"STRUCTURE", "DEALTYPE", "SECURITYTYPE", "COLLATERALTYPE"}},
		{Name: "coupon_type", Label: "Coupon type", Kind: layout.Text, Required: true, Choices: structuredCouponTypes,
			Help:    "fixed: the coupon rate for the tranche's life; float: the coupon resets each period to the scenario rate at the index tenor plus the spread; wac (CMBS only): the collateral's weighted average coupon, projected as fixed at the current coupon rate (its drift is not modeled).",
			Aliases: []string{"COUPONTYPE", "RATETYPE", "FIXEDFLOAT", "CPNTYPE"}},
		{Name: "par", Label: "Current face", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "The tranche's current face (par outstanding) held at the valuation date.",
			Aliases: []string{"PAR", "FACE", "CURRENTFACE", "CURRFACE", "BALANCE", "PARVALUE"}},
		bookField, marketField,
		{Name: "coupon_rate", Label: "Coupon rate", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "rate"}, Required: true,
			Help:    "Annual coupon rate, a decimal (0.05 for 5%). A floater's is the rate of the current coupon period.",
			Aliases: []string{"COUPON", "CPN", "COUPONRATE", "CPNRATE", "RATE"}},
		{Name: "frequency", Label: "Payments a year", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "Payments a year: 1, 2, 4 or 12. Payment dates run back from window_end_date, as a bond's coupon dates do from its maturity.",
			Aliases: []string{"FREQ", "FREQUENCY", "PAYFREQ", "CPNFREQ"}},
		bondField("index"), bondField("spread"), bondField("cap"), bondField("floor"),
		{Name: "window_start_date", Label: "Window start date", Kind: layout.Date,
			Help:    "The first date principal may be paid, on or before window_end_date. It may be before the valuation date (a window in progress): the payment dates left share the current face equally. Required on every row but a CLO that gives reinvestment_end_date (with both, on or after the reinvestment end) and a card ABS (collateral card), whose blank start is the window end: a bullet at the expected maturity.",
			Aliases: []string{"WINDOWSTART", "WINDOWSTARTDATE", "PRINCIPALWINDOWSTART", "FIRSTPRINCIPALDATE"}},
		{Name: "window_end_date", Label: "Window end date", Kind: layout.Date, Required: true,
			Help:    "The expected final principal date, after the valuation date: the tranche's last payment, and the date its payment dates run back from. Nothing is paid after it.",
			Aliases: []string{"WINDOWEND", "WINDOWENDDATE", "PRINCIPALWINDOWEND", "EXPECTEDMATURITY", "EXPECTEDFINAL"}},
		{Name: "legal_final_date", Label: "Legal final date", Kind: layout.Date,
			Help:    "The legal final maturity, on or after window_end_date. A balloon extension pays what is left on this date; the outputs carry it. Blank: none.",
			Aliases: []string{"LEGALFINAL", "LEGALFINALDATE", "LEGALMATURITY", "STATEDMATURITY"}},
		accruedField,
		ratingField,
		defaultRateField,
		{Name: "asset_class", Label: "Sector", Kind: layout.Text, Choices: AssetClasses, Aliases: classField.Aliases,
			Help: "Sector: a label the reports group by; no calculation depends on it. Blank: the structure (cmbs, clo or abs)."},
		statementScheduleField("Blank: D."), purchaseDateField,
		segmentField, sbaCategoryField,
		creditFields[0], creditFields[1], creditFields[2], creditFields[3], creditFields[4], creditFields[5], creditFields[6], creditFields[7],
		{Name: "default_survival", Label: "Default survival", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Share of each payment still expected under defaults.method haircut, the survival from defaults since purchase, a decimal. Blank: 1.",
			Aliases: []string{"DEFAULTSURVIVAL", "SURVIVAL"}},
		{Name: "reinvestment_end_date", Label: "Reinvestment end date", Kind: layout.Date,
			Help:    "CLOs only: the end of the reinvestment period. No principal is paid until the first payment date after it, then straight-line over the payment dates to window_end_date. Before window_end_date. Blank: the window starts at window_start_date.",
			Aliases: []string{"REINVESTMENTEND", "REINVESTMENTENDDATE", "REINVENDDATE", "REINVEND", "REINVESTMENTPERIODEND"}},
		{Name: "expected_call_date", Label: "Expected call date", Kind: layout.Date,
			Help:    "The date the tranche is expected to be called (a CLO's call, an ABS clean-up call): the balance left is repaid at par on the first payment date on or after it, and nothing is paid after. After the valuation date, on or before window_end_date. Part of the expected schedule, so in the book yield and market spread; not a rate-triggered call. Blank: no call.",
			Aliases: []string{"EXPECTEDCALL", "EXPECTEDCALLDATE", "CALLDATE", "OPTIONALREDEMPTIONDATE"}},
		{Name: "collateral", Label: "Collateral", Kind: layout.Text, Choices: Collaterals,
			Help:    "ABS only (structure abs): auto, card, student, equipment or other, a label the reports group by; no calculation reads it. A card ABS with no window start is a bullet at the window end; give a start for a controlled-accumulation window. No collateral-level prepayment (ABS speed) or loss modeling; esoteric ABS (aircraft, whole business, timeshare) are not in scope: give their cash flows as external holdings (external_holdings). Blank: other.",
			Aliases: []string{"COLLATERAL", "ABSCOLLATERAL", "ABSTYPE", "COLLATERALCLASS"}},
		extendedField("tranche (CMBS only)", "window_end_date"),
	},
}

// StructuredHoldingsCatalog is the fields a structured holdings layout
// can map.
func StructuredHoldingsCatalog() *layout.Catalog { return structuredHoldingsCatalog }

// ReadStructuredHoldings reads a structured holdings file in a
// structured_holdings layout. reject is as for ReadBondHoldings.
func ReadStructuredHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection), at ...time.Time) ([]Bond, []string, error) {
	return readStructuredHoldings(r, l, reject, nil, nil, dateOf(at))
}

func readStructuredHoldings(r io.Reader, l *layout.Layout, reject func(layout.Rejection), stats *layout.ReadStats, scope *holdingScope, val time.Time) ([]Bond, []string, error) {
	var warnings []string
	got, err := readHoldings(r, l, structuredHoldingsCatalog, reject, stats, scope, val, func(get func(string) string) (Bond, error) {
		return parseStructured(get, func(w string) { warnings = append(warnings, w) })
	})
	return got, warnings, err
}

// parseStructured reads a structured holding's row: the bond's fields (its
// maturity is window_end_date), then its own.
func parseStructured(get func(string) string, warn func(string)) (Bond, error) {
	return parseRow(func(k string) string {
		if k == "maturity_date" {
			return get("window_end_date")
		}
		return get(k)
	}, warn, rowStructured)
}

// readStructured reads a structured row's own fields onto b (parseRow,
// before the frequency is read).
func readStructured(b *Bond, get func(string) string, errs *errList) {
	s := &StructuredTerms{}
	b.Structured = s
	var err error
	if s.Structure, err = yamlx.Choice("structure", get("structure"), Structures...); err != nil {
		errs.addf("%w", err)
	}
	if c := get("collateral"); strings.TrimSpace(c) != "" {
		if s.Structure != StructureABS {
			errs.addf("collateral %q is set, but structure is %s: collateral is for ABS (structure abs) only", c, s.Structure)
		} else if s.Collateral, err = yamlx.Choice("collateral", c, Collaterals...); err != nil {
			errs.addf("%w", err)
		}
	} else if s.Structure == StructureABS {
		s.Collateral = CollateralOther
	}
	date := func(k string, d *time.Time) {
		if v := get(k); strings.TrimSpace(v) != "" {
			if *d, err = yamlx.ParseDate(v); err != nil {
				errs.addf("%s %q must be YYYY-MM-DD", k, v)
			}
		}
	}
	date("window_start_date", &s.WindowStart)
	date("legal_final_date", &s.LegalFinal)
	date("reinvestment_end_date", &s.ReinvestmentEnd)
	date("expected_call_date", &s.ExpectedCall)
	if s.Extended = readExtended(get, errs); s.Extended && s.Structure != "" && s.Structure != "cmbs" {
		errs.addf("extended is set on a %s tranche; only a CMBS window extends (structure: cmbs)", s.Structure)
	}
	if strings.TrimSpace(get("reinvestment_end_date")) != "" && s.Structure != "" && s.Structure != "clo" {
		errs.addf("reinvestment_end_date is set on a %s tranche; it is a CLO's field (structure: clo)", s.Structure)
	}
	if strings.TrimSpace(get("window_start_date")) == "" {
		switch {
		case s.Collateral == CollateralCard:
			s.CardBullet = true // the window end, set by checkStructured
		case s.Structure != "clo" || strings.TrimSpace(get("reinvestment_end_date")) == "":
			errs.addf("window_start_date is blank; it is required, but for a CLO that gives reinvestment_end_date or a card ABS (collateral card)")
		}
	}
	for _, k := range structuredReserved {
		if get(k) != "" {
			errs.addf("%s is set, but it is reserved; until then leave the column unmapped or blank", k)
		}
	}
}

// legalFinalMonths is the whole months from b's window end (Maturity) to
// its legal final date, the most a balloon extension may run; ok is false
// without a legal final date.
func (b *Bond) legalFinalMonths() (months int, ok bool) {
	if b.Structured == nil || b.Structured.LegalFinal.IsZero() {
		return 0, false
	}
	for !addMonths(b.Maturity, months+1).After(b.Structured.LegalFinal) {
		months++
	}
	return months, true
}

// checkStructured checks a structured row's dates against each other once
// the bond's are read (the window starts on or before it ends, the legal
// final is on or after the window end; a reinvestment end is before the
// window end and on or before a given window start; an expected call is on
// or before the window end), and sets the defaults of a blank
// asset_class (the structure) and statement_schedule (D).
func checkStructured(b *Bond, errs *errList) {
	s := b.Structured
	if s.WAC && s.Structure != "" && s.Structure != "cmbs" {
		errs.addf("coupon_type wac is for CMBS tranches (structure cmbs); a %s tranche's coupon type is fixed or float", s.Structure)
	}
	if b.AssetClass == "" {
		b.AssetClass = s.Structure
	}
	if !b.scheduleGiven {
		b.StatementSchedule = ScheduleBonds
	}
	if b.Maturity.IsZero() {
		return // already an error
	}
	if s.CardBullet {
		s.WindowStart = b.Maturity
	}
	if !s.WindowStart.IsZero() && s.WindowStart.After(b.Maturity) {
		errs.addf("window_start_date %s is after window_end_date %s", s.WindowStart.Format(yamlx.DateLayout), b.Maturity.Format(yamlx.DateLayout))
	}
	if !s.LegalFinal.IsZero() && s.LegalFinal.Before(b.Maturity) {
		errs.addf("legal_final_date %s is before window_end_date %s", s.LegalFinal.Format(yamlx.DateLayout), b.Maturity.Format(yamlx.DateLayout))
	}
	if r := s.ReinvestmentEnd; !r.IsZero() {
		if !r.Before(b.Maturity) {
			errs.addf("reinvestment_end_date %s is on or after window_end_date %s", r.Format(yamlx.DateLayout), b.Maturity.Format(yamlx.DateLayout))
		}
		if !s.WindowStart.IsZero() && s.WindowStart.Before(r) {
			errs.addf("window_start_date %s is before reinvestment_end_date %s: the window starts after the reinvestment period ends", s.WindowStart.Format(yamlx.DateLayout), r.Format(yamlx.DateLayout))
		}
	}
	if c := s.ExpectedCall; !c.IsZero() && c.After(b.Maturity) {
		errs.addf("expected_call_date %s is after window_end_date %s", c.Format(yamlx.DateLayout), b.Maturity.Format(yamlx.DateLayout))
	}
}

// cardBulletNote is the load report's line for the card ABS rows whose
// blank window start was taken as the window end; "" when none.
func cardBulletNote(bonds []Bond) string {
	n := 0
	for i := range bonds {
		if s := bonds[i].Structured; s != nil && s.CardBullet {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	what := "rows leave"
	if n == 1 {
		what = "row leaves"
	}
	return fmt.Sprintf("%d card ABS %s window_start_date blank, taken as window_end_date: a bullet at the expected maturity", n, what)
}

// checkWindow sets windowFirst, the first payment (couponMonths, built from
// the valuation date) on or after window_start_date and after
// reinvestment_end_date, and windowCall, the month of the first payment on
// or after expected_call_date (0: none). The window end is a payment date,
// so the window holds at least it.
func (b *Bond) checkWindow(val time.Time) error {
	if len(b.couponMonths) == 0 {
		return fmt.Errorf("window_end_date %s is on or before the valuation date %s", b.Maturity.Format(yamlx.DateLayout), val.Format(yamlx.DateLayout))
	}
	s := b.Structured
	if c := s.ExpectedCall; !c.IsZero() && !c.After(val) {
		return fmt.Errorf("expected_call_date %s is on or before the valuation date %s", c.Format(yamlx.DateLayout), val.Format(yamlx.DateLayout))
	}
	in := func(d time.Time) bool {
		return !d.Before(s.WindowStart) && (s.ReinvestmentEnd.IsZero() || d.After(s.ReinvestmentEnd))
	}
	n, step := len(b.couponMonths), b.step()
	b.windowFirst, b.windowCall = n-1, 0
	for j := n - 2; j >= 0; j-- {
		if !in(addMonths(b.Maturity, -(n-1-j)*step)) {
			break
		}
		b.windowFirst = j
	}
	if !s.ExpectedCall.IsZero() {
		for j := n - 1; j >= 0 && !addMonths(b.Maturity, -(n-1-j)*step).Before(s.ExpectedCall); j-- {
			b.windowCall = b.couponMonths[j]
		}
	}
	return nil
}

// windowSchedule builds a structured holding's schedule at its calibration
// month (always 0: a structured holding is never bought): straight-line
// over the window's payment months after month, the share at the j-th of
// n being 1 / (n − j + 1), the last 1. An expected call's month has share 1
// (a call before the window is a bullet then), and so has every month after
// it, on a par already 0: the schedule's last share stays 1 (checkSched)
// and its final principal month (newEvents) is the call's.
func (b *Bond) windowSchedule(month int) *schedule {
	sch := &schedule{sched: make([]float64, b.MaturityMonth()-month)}
	var w []int
	for _, u := range b.couponMonths[b.windowFirst:] {
		if u > month {
			w = append(w, u)
		}
	}
	for j, u := range w {
		sch.sched[u-month-1] = 1 / float64(len(w)-j)
	}
	if c := b.windowCall; c > month {
		for k := c - month - 1; k < len(sch.sched); k++ {
			sch.sched[k] = 1
		}
	}
	return sch
}
