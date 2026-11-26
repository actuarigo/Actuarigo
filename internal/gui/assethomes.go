package gui

// The asset class page's placement table (AC2a): where every asset input
// lives. Each holdings field of each asset catalogue (assets/catalogue.go,
// mortgage.go, structured.go: the holdings records and their companions)
// and each class file key (AC1, assets.ClassFileShape) has one home here: a
// section of the class page (D6's order), a group on it and, where a record
// serves several class types, the types it is for. The table is the only
// list: classLayout builds each class type's page from it (the same
// pageLayout a product's layout_*.go builds, with the same item helpers),
// so a section a type has no input for is not in its index (D4), and the
// search index and the Holdings page's "used by" read it too.
// TestAssetHomes checks every field and key has exactly one home (or is on
// assetHomeless with the reason); TestAssetSectionOrder each type's
// sections are in D6's order.

import (
	"slices"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
)

// The class page's section ids, in D6's order.
const (
	asecHoldings       = "holdings"
	asecBalances       = "balances"
	asecClassification = "classification"
	asecPrincipal      = "principal"
	asecCoupon         = "coupon"
	asecCalls          = "calls"
	asecPrepayments    = "prepayments"
	asecCredit         = "credit"
	asecExpenses       = "expenses"
	asecValuation      = "valuation"
	asecModeling       = "modeling"
)

// assetSectionInfo are the class page's sections in D6's order, with their
// titles: a class type lists the ones it has inputs for, in this order
// (TestAssetSectionOrder). Valuation settings and Modeling are reserved at
// the end for later inputs; no class type has any today.
var assetSectionInfo = []struct{ ID, Title string }{
	{asecHoldings, "Holdings"},
	{asecBalances, "Current balances"},
	{asecClassification, "Classification"},
	{asecPrincipal, "Principal"},
	{asecCoupon, "Coupon"},
	{asecCalls, "Calls"},
	{asecPrepayments, "Prepayments"},
	{asecCredit, "Credit"},
	{asecExpenses, "Investment expenses"},
	{asecValuation, "Valuation settings"},
	{asecModeling, "Modeling"},
}

// classTypeInfo is a class type as New asset class offers it: its id (a
// class entry's type:), its name and the muted line under it.
type classTypeInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Record      string `json:"record"`
	// Offered: listed in New asset class (structured is read from a
	// format whose structure comes from a column, never chosen).
	Offered bool `json:"offered"`
}

// classTypes are the class types in the overview's order.
var classTypes = []classTypeInfo{
	{assets.ClassBonds, "Bonds", "Corporate and government bonds, fixed or floating", assets.RecordBondHoldings, true},
	{assets.ClassCML, "Commercial mortgage loans", "Loans with balloons, prepayments and penalties", assets.RecordMortgageHoldings, true},
	{assets.ClassCMBS, "CMBS", "Commercial mortgage-backed securities", assets.RecordStructuredHoldings, true},
	{assets.ClassCLO, "CLO", "Collateralised loan obligations", assets.RecordStructuredHoldings, true},
	{assets.ClassABS, "ABS", "Asset-backed securities", assets.RecordStructuredHoldings, true},
	{assets.ClassScheduleBA, "Schedule BA debt", "Bonds reported on Schedule BA", assets.RecordBondHoldings, true},
	{assets.ClassExternal, "External cash flows", "Holdings whose cash flows are projected outside the engine", assets.RecordExternalHoldings, true},
	{assets.ClassStructured, "Structured", "CMBS, CLO and ABS in one file, the structure read from a column", assets.RecordStructuredHoldings, false},
}

// classTypeLabel is a class type's name ("" for none).
func classTypeLabel(typ string) string {
	for _, t := range classTypes {
		if t.ID == typ {
			return t.Label
		}
	}
	return typ
}

// assetHome is one input's home: a holdings field (Records, the catalogues'
// records it is homed for) or a class file key (no Records), its section and
// group, and the class types it is for (none: every type taking the
// record, or every type for a key). Label and Unit name it on the page
// where the catalogue's label or kind does not say it; ReadOnly is a field
// a rolled snapshot writes, shown, not set; Grid a schedule's grid word;
// Small the line under the row's label (AC2b).
type assetHome struct {
	Records  []string
	Key      string
	Section  string
	Group    string
	Types    []string
	Label    string
	Unit     string
	ReadOnly bool
	// Grid is a schedule's grid in its source menu (layoutItem.Grid).
	Grid string
	// Small is the row's small line (layoutItem.Help): what the input
	// does, where the record's help is longer than a line.
	Small string
	// Feature nests the row under that feature's switch (classFeatures:
	// the balloon extension), consecutive rows with the same feature one
	// switch; drawn while it is on.
	Feature string
	// Options are a choice's labels on the page (Fixed, Floating).
	Options []choiceItem
	// Hint is the grey example an empty field shows (layoutItem.Hint).
	Hint string
	// OnlyMapped: a read-only row drawn only while the format reads it.
	OnlyMapped bool
	// UnitIf makes the unit tab follow another in-force field's constant
	// (layoutItem.UnitIf).
	UnitIf *unitIf
	// Before places the row before the row of that key in its group (the
	// table lists holdings fields before class file keys; a page may want
	// a key first).
	Before string
	// Blank is a holdings field's blank meaning on this record's rows,
	// where the record's help gives one for several records together
	// (accrued interest: a bond's, a loan's or a tranche's from its last
	// coupon date, an external asset's 0); "" for the record's own.
	Blank string
	// SmallBy is a class type's own small line in place of Small, for a
	// class file key (no record to split the row by): an external
	// class's Net default rate.
	SmallBy map[string]string
}

// The records, by group of class types.
var (
	recHoldings  = []string{assets.RecordBondHoldings, assets.RecordMortgageHoldings, assets.RecordStructuredHoldings, assets.RecordExternalHoldings}
	recBondLike  = []string{assets.RecordBondHoldings, assets.RecordMortgageHoldings, assets.RecordStructuredHoldings}
	recBondStruc = []string{assets.RecordBondHoldings, assets.RecordStructuredHoldings}
	recBond      = []string{assets.RecordBondHoldings}
	recMortgage  = []string{assets.RecordMortgageHoldings}
	recStruc     = []string{assets.RecordStructuredHoldings}
	recExternal  = []string{assets.RecordExternalHoldings}
	recMortStruc = []string{assets.RecordMortgageHoldings, assets.RecordStructuredHoldings}
)

// The class types, by group.
var (
	typesBond      = []string{assets.ClassBonds, assets.ClassScheduleBA}
	typesExtension = []string{assets.ClassCML, assets.ClassCMBS}
)

// The groups on each section (wave 3 refines them).
const (
	grpIdentity  = "Record identity and dates"
	grpCompanion = "Companion files"
	grpCashflows = "Cash flows"
	grpBalances  = "Current balances"
	grpClass     = "Classification"
	grpSchedule  = "Schedule"
	grpMaturity  = "Maturity"
	grpSinking   = "Sinking fund"
	grpPrinSched = "Principal schedule"
	grpExtension = "Balloon extension"
	grpPrinFile  = "Principal schedule file"
	grpCoupon    = "Coupon"
	grpCalls     = "Calls"
	grpCallFile  = "Call schedule file"
	grpPrepay    = "Prepayments"
	grpPenalty   = "Penalty file"
	grpApply     = "Apply defaults"
	grpDefaults  = "Net default rate"
	grpHow       = "How defaults are taken"
	grpScalar    = "Multiplier by projection year"
	grpExpenses  = "Investment expenses"
	grpReadBack  = "Read-back"
)

// assetHomes are every asset input's home: the holdings fields, then the
// companions' (each companion file is a row of the class's Holdings and of
// the section reading it; its fields are set on its own format, not drawn
// as rows of the class page), then the class file keys.
var assetHomes = []assetHome{
	// Holdings.
	{Records: recHoldings, Key: "asset_id", Section: asecHoldings, Group: grpIdentity},
	{Records: recMortgage, Key: "origination_date", Section: asecHoldings, Group: grpIdentity, Unit: "date"},
	{Records: recHoldings, Key: "purchase_date", Section: asecHoldings, Group: grpIdentity, Unit: "date", Blank: "the valuation date", Small: "Tables by time held count from it"},
	// Current balances.
	{Records: recHoldings, Key: "par", Section: asecBalances, Group: grpBalances, Unit: "$"},
	{Records: recHoldings, Key: "book_value", Section: asecBalances, Group: grpBalances, Unit: "$"},
	{Records: recHoldings, Key: "market_value", Section: asecBalances, Group: grpBalances, Unit: "$", Small: "Each holding's spread is solved to match it"},
	{Records: recBondLike, Key: "accrued_interest", Section: asecBalances, Group: grpBalances, Unit: "$", Blank: "accrued from the last coupon date"},
	{Records: recExternal, Key: "accrued_interest", Section: asecBalances, Group: grpBalances, Unit: "$", Blank: "0"},
	{Records: recExternal, Key: "vendor_duration", Section: asecBalances, Group: grpBalances, Unit: "years", Small: "Reported beside the engine's duration"},
	// Classification.
	{Records: recHoldings, Key: "rating", Section: asecClassification, Group: grpClass},
	{Records: recHoldings, Key: "asset_class", Section: asecClassification, Group: grpClass},
	{Records: recMortgage, Key: "property_type", Section: asecClassification, Group: grpClass},
	{Records: recStruc, Key: "collateral", Section: asecClassification, Group: grpClass, Types: []string{assets.ClassABS}},
	{Records: recHoldings, Key: "statement_schedule", Section: asecClassification, Group: grpClass},
	{Records: recHoldings, Key: "segment", Section: asecClassification, Group: grpClass},
	{Records: recMortgage, Key: "ltv", Section: asecClassification, Group: grpClass, Unit: "share", Small: infoOnly},
	{Records: recMortgage, Key: "dscr", Section: asecClassification, Group: grpClass, Unit: "×", Small: infoOnly},
	// Principal.
	{Records: recBond, Key: "maturity_date", Section: asecPrincipal, Group: grpMaturity, Unit: "date"},
	{Records: recMortgage, Key: "maturity_date", Section: asecPrincipal, Group: grpSchedule, Unit: "date"},
	{Records: recMortgage, Key: "payment_frequency", Section: asecPrincipal, Group: grpSchedule, Unit: "per year"},
	{Records: recMortgage, Key: "amortization_months", Section: asecPrincipal, Group: grpSchedule, Unit: "months", Small: "0: interest only to maturity"},
	{Records: recMortgage, Key: "io_months", Section: asecPrincipal, Group: grpSchedule, Unit: "months", Small: "From origination"},
	// A tranche's (AC3c).
	{Records: recStruc, Key: "window_start_date", Section: asecPrincipal, Group: grpSchedule, Unit: "date", Small: "First date principal may be paid"},
	{Records: recStruc, Key: "window_end_date", Section: asecPrincipal, Group: grpSchedule, Unit: "date", Small: "Expected final principal date"},
	{Records: recStruc, Key: "reinvestment_end_date", Section: asecPrincipal, Group: grpSchedule, Types: []string{assets.ClassCLO}, Unit: "date", Small: "No principal before it"},
	{Records: recStruc, Key: "legal_final_date", Section: asecPrincipal, Group: grpSchedule, Unit: "date", Small: "Information only"},
	// A bond's (AC3b).
	{Records: recBond, Key: "sink_start_date", Section: asecPrincipal, Group: grpSinking, Unit: "date", Small: "Blank: no sinking fund"},
	{Records: recBond, Key: "sink_amount", Section: asecPrincipal, Group: grpSinking, Label: "Sink amount", Unit: "$", UnitIf: &unitIf{Key: "sink_basis", Value: "original_par_share", Unit: "share"}},
	{Records: recBond, Key: "sink_frequency", Section: asecPrincipal, Group: grpSinking, Label: "Sinks a year", Unit: "per year"},
	{Records: recBond, Key: "sink_basis", Section: asecPrincipal, Group: grpSinking, Label: "Amount is", Options: sinkBasisOptions},
	{Records: recBond, Key: "original_par", Section: asecPrincipal, Group: grpSinking, Unit: "$", Small: "Only for a share of original par"},
	{Records: recMortStruc, Key: "extended", Section: asecPrincipal, Group: grpExtension, Types: typesExtension, ReadOnly: true, OnlyMapped: true, Small: rolledNote},
	// Coupon.
	// A tranche's (AC3c): a WAC rate on a CMBS only (a Structured class
	// takes the first home that fits, the CMBS's).
	{Records: recStruc, Key: "coupon_type", Section: asecCoupon, Group: grpCoupon, Types: []string{assets.ClassCMBS}, Label: "Rate type", Options: couponTypeWAC, Small: "A WAC coupon is held at its current rate"},
	{Records: recStruc, Key: "coupon_type", Section: asecCoupon, Group: grpCoupon, Types: []string{assets.ClassCLO, assets.ClassABS}, Label: "Rate type", Options: couponTypeOptions},
	{Records: recStruc, Key: "coupon_rate", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: "Floating tranches: the current period's rate"},
	{Records: recStruc, Key: "frequency", Section: asecCoupon, Group: grpCoupon, Unit: "per year"},
	{Records: recStruc, Key: "index", Section: asecCoupon, Group: grpCoupon, Unit: "tenor", Small: floatingTranches},
	{Records: recStruc, Key: "spread", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingTranches},
	{Records: recStruc, Key: "cap", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingTranches},
	{Records: recStruc, Key: "floor", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingTranches},
	// A bond's (AC3b): a zero coupon is a fixed rate of 0.
	{Records: recBond, Key: "coupon_type", Section: asecCoupon, Group: grpCoupon, Label: "Rate type", Options: couponTypeOptions},
	{Records: recBond, Key: "coupon_rate", Section: asecCoupon, Group: grpCoupon, Label: "Coupon rate", Unit: "rate / year", Small: "Floating bonds: the current period's rate. 0 on a fixed bond: a zero coupon"},
	{Records: recBond, Key: "frequency", Section: asecCoupon, Group: grpCoupon, Label: "Coupons a year", Unit: "per year"},
	{Records: recBond, Key: "index", Section: asecCoupon, Group: grpCoupon, Unit: "tenor", Small: floatingBonds},
	{Records: recBond, Key: "spread", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingBonds},
	{Records: recBond, Key: "cap", Section: asecCoupon, Group: grpCoupon, Label: "Rate cap", Unit: "rate / year", Small: floatingBonds},
	{Records: recBond, Key: "floor", Section: asecCoupon, Group: grpCoupon, Label: "Rate floor", Unit: "rate / year", Small: floatingBonds},
	// A loan's (AC3a): its floating rows on every CML class (a file may
	// hold both kinds).
	{Records: recMortgage, Key: "coupon_type", Section: asecCoupon, Group: grpCoupon, Options: couponTypeOptions},
	{Records: recMortgage, Key: "coupon_rate", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: "Floating loans: the current period's rate"},
	{Records: recMortgage, Key: "index", Section: asecCoupon, Group: grpCoupon, Unit: "tenor", Small: floatingOnly},
	{Records: recMortgage, Key: "spread", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingOnly},
	{Records: recMortgage, Key: "cap", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingOnly},
	{Records: recMortgage, Key: "floor", Section: asecCoupon, Group: grpCoupon, Unit: "rate / year", Small: floatingOnly},
	// Calls.
	{Records: recBond, Key: "call_date", Section: asecCalls, Group: grpCalls, Unit: "date", Small: "Blank: not callable"},
	{Records: recBond, Key: "call_price", Section: asecCalls, Group: grpCalls, Unit: "per 1 of par", Small: "1.02 for 102"},
	{Records: recStruc, Key: "expected_call_date", Section: asecCalls, Group: grpCalls, Types: []string{assets.ClassCLO}, Unit: "date", Small: "The tranche's call"},
	{Records: recStruc, Key: "expected_call_date", Section: asecCalls, Group: grpCalls, Types: []string{assets.ClassABS}, Unit: "date", Small: "A clean-up call"},
	// Prepayments.
	{Records: recMortgage, Key: "lockout_end_date", Section: asecPrepayments, Group: grpPrepay, Unit: "date", Small: "No prepayment before it"},
	{Records: recMortgage, Key: "penalty_type", Section: asecPrepayments, Group: grpPrepay, Label: "Penalty", Options: penaltyOptions},
	// Credit.
	// An external class's Apply defaults first, a group of its own (AC4:
	// not under the Net default rate's heading).
	{Records: recExternal, Key: "apply_defaults", Section: asecCredit, Group: grpApply, Small: "No: the vendor's flows are already net of defaults"},
	// D12: the class's rate first, then a record's own (bonds, structured,
	// external; a CML class has no such row: assetHomeless).
	{Key: "defaults.rate", Section: asecCredit, Group: grpDefaults, Label: "Net default rate", Unit: "rate / year",
		SmallBy: map[string]string{assets.ClassExternal: "Used only where Apply defaults is Yes"}},
	{Records: recStruc, Key: "default_rate", Section: asecCredit, Group: grpDefaults, Label: "Own default rate", Unit: "rate / year"},
	{Records: recExternal, Key: "default_rate", Section: asecCredit, Group: grpDefaults, Label: "Own default rate", Unit: "rate / year", Small: "A holding's own rate, used instead of the net default rate, where Apply defaults is Yes"},
	{Records: recBond, Key: "default_rate", Section: asecCredit, Group: grpDefaults, Label: "Own default rate", Unit: "rate / year", Small: "A bond's own rate, used instead of the net default rate"},
	{Records: recBondLike, Key: "default_survival", Section: asecCredit, Group: grpHow, Unit: "share", ReadOnly: true, Small: "With Cuts each payment: survival from defaults since purchase. Blank: 1"},
	{Records: recExternal, Key: "default_survival", Section: asecCredit, Group: grpHow, Unit: "share", ReadOnly: true, Small: "With Apply defaults: share of each payment still expected. Blank: 1"},

	// The companions' fields: set on each companion's own format.
	{Records: []string{assets.RecordPrincipalSchedule, assets.RecordBondCallSchedule, assets.RecordMortgagePenalties}, Key: "asset_id", Section: asecHoldings, Group: grpCompanion},
	{Records: []string{assets.RecordPrincipalSchedule}, Key: "date", Section: asecPrincipal, Group: grpPrinFile},
	{Records: []string{assets.RecordPrincipalSchedule}, Key: "amount", Section: asecPrincipal, Group: grpPrinFile},
	{Records: []string{assets.RecordBondCallSchedule}, Key: "call_date", Section: asecCalls, Group: grpCallFile},
	{Records: []string{assets.RecordBondCallSchedule}, Key: "call_price", Section: asecCalls, Group: grpCallFile},
	{Records: []string{assets.RecordMortgagePenalties}, Key: "start_date", Section: asecPrepayments, Group: grpPenalty},
	{Records: []string{assets.RecordMortgagePenalties}, Key: "penalty", Section: asecPrepayments, Group: grpPenalty},
	{Records: []string{assets.RecordExternalCashflows}, Key: "asset_id", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "date", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "month", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "scenario", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "interest", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "principal", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "scheduled_principal", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "prepayment", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "default_loss", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "recovery", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "par_balance", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "book_value_balance", Section: asecHoldings, Group: grpCashflows},
	{Records: []string{assets.RecordExternalCashflows}, Key: "market_value_balance", Section: asecHoldings, Group: grpCashflows},

	// The class file's keys.
	{Key: "require_scenario_cashflows", Section: asecHoldings, Group: grpCashflows, Types: []string{assets.ClassExternal}, Label: "Cash flows for every scenario"},
	// The balloon extension under its switch, before Already extended.
	{Key: "extension.trigger", Section: asecPrincipal, Group: grpExtension, Types: typesExtension, Label: "Trigger", Unit: "rate gap", Small: "Over the note rate", Feature: featureExtension, Hint: "e.g. 0.01", Before: "extended"},
	{Key: "extension.share", Section: asecPrincipal, Group: grpExtension, Types: typesExtension, Label: "Share that extends", Unit: "share", Feature: featureExtension, Hint: "e.g. 0.5", Before: "extended"},
	{Key: "extension.months", Section: asecPrincipal, Group: grpExtension, Types: typesExtension, Label: "Extension", Unit: "months", Feature: featureExtension, Hint: "e.g. 24", Before: "extended"},
	{Key: "extension.refinance_term_years", Section: asecPrincipal, Group: grpExtension, Types: typesCML, Label: "Refinance term", Unit: "years", Feature: featureExtension, Before: "extended"},
	{Key: "extension.refinance_term_years", Section: asecPrincipal, Group: grpExtension, Types: []string{assets.ClassCMBS}, Label: "Refinance term", Unit: "years", Small: "Blank: 10 years", Hint: "10 years", Feature: featureExtension, Before: "extended"},
	{Key: "calls.threshold", Section: asecCalls, Group: grpCalls, Types: typesBond, Label: "Call threshold", Unit: "of call price"},
	{Key: "prepayment.cpr", Section: asecPrepayments, Group: grpPrepay, Types: []string{assets.ClassCML}, Grid: "loanYear", Label: "Prepayment rate (CPR)", Unit: "rate / year", Before: "lockout_end_date"},
	{Key: "defaults.scalar_by_projection_year", Section: asecCredit, Group: grpScalar, Grid: "projectionYear", Label: "Multiplier by projection year", Unit: "×"},
	{Key: "investment_expense", Section: asecExpenses, Group: grpExpenses, Unit: "rate / year", Small: "Charged each month on book value"},
}

// The placement table's words (AC3a).
const (
	rolledNote       = "Written by a rolled snapshot"
	floatingOnly     = "Floating loans only"
	floatingBonds    = "Floating bonds only"
	floatingTranches = "Floating tranches only"
)

// sinkBasisOptions are a bond's sink amount basis as the page names it.
var sinkBasisOptions = []choiceItem{{Value: "amount", Label: "An amount of par"}, {Value: "original_par_share", Label: "A share of original par"}}

// unitIf is a unit tab that follows another in-force field's constant:
// Unit while the format gives Key the constant Value (a sink amount is
// dollars, or a share when its basis says so).
type unitIf struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Unit  string `json:"unit"`
}

// couponTypeOptions and penaltyOptions are a loan's rate type and
// penalty as the page names them.
var (
	couponTypeOptions = []choiceItem{{Value: "fixed", Label: "Fixed"}, {Value: "float", Label: "Floating"}}
	couponTypeWAC     = []choiceItem{{Value: "fixed", Label: "Fixed"}, {Value: "float", Label: "Floating"}, {Value: assets.CouponWAC, Label: "WAC"}}
	penaltyOptions    = []choiceItem{{Value: assets.PenaltyNone, Label: "None"}, {Value: assets.PenaltyStepDown, Label: "Step-down"},
		{Value: assets.PenaltyYieldMaintenance, Label: "Yield maintenance"}, {Value: assets.PenaltyDefeasance, Label: "Defeasance"}}
)

// featureExtension is the balloon extension's switch (classFeatures).
const featureExtension = "balloon_extension"

// classFeatures are the class pages' switches, served beside the
// liability registry (schema.class_features): the balloon extension, on
// only while trigger, share and months are all given (the engine's off
// unless all three are, AM decision D15); off clears its keys.
var classFeatures = []feature{
	{Name: featureExtension, Label: "Extend balloons when rates are high",
		Keys:        []string{"extension.trigger", "extension.share", "extension.months", "extension.refinance_term_years"},
		All:         []string{"extension.trigger", "extension.share", "extension.months"},
		Description: "At a balloon, a share of it extends for some months when refinancing rates are above its note rate by at least the trigger. Off unless trigger, share and months are all given.",
		KeepsOn:     "A stress cannot turn the balloon extension off where a class's file has it on: change its trigger, share or months instead"},
}

// assetExtra is a row of a class page that is no input's home: a group's
// formula line, a section's read-back, the portfolio's default method
// shown read-only, a crumb to a companion file. Types: the class types
// it is for (none: every type whose page has the group's section, or,
// for a group of its own, every type with the section). First puts it at
// the head of its group; Before before that key's row; else it ends the
// group. The words are the class describers' (describe_class.go).
type assetExtra struct {
	Section, Group string
	Types          []string
	First          bool
	Before         string
	Item           layoutItem
}

// classFormula is a formula line over keys, its words describer's.
func classFormula(describer string, keys ...string) layoutItem {
	return layoutItem{Kind: itemFormula, Key: describer, Fields: keys}
}

// classReadBack is a section's read-back over keys, its words
// describer's (from the holdings file too).
func classReadBack(describer string, keys ...string) layoutItem {
	return layoutItem{Kind: itemReadBack, Key: describer, Fields: keys}
}

// The class describers' keys (classDescribers).
const (
	cdScheduleFormula  = "class:schedule_formula"
	cdExtensionFormula = "class:extension_formula"
	cdPrincipal        = "class:principal"
	cdCouponFormula    = "class:coupon_formula"
	cdCoupon           = "class:coupon"
	cdPrepayFormula    = "class:prepayment_formula"
	cdPrepayments      = "class:prepayments"
	cdCreditFormula    = "class:credit_formula"
	cdCredit           = "class:credit"
	cdExpenses         = "class:expenses"
	// A bond class's (AC3b).
	cdSinkFormula       = "class:sink_formula"
	cdBondPrincipal     = "class:bond_principal"
	cdBondCouponFormula = "class:bond_coupon_formula"
	cdCallFormula       = "class:call_formula"
	cdCalls             = "class:calls"
	// A tranche's (AC3c).
	cdWindowFormula      = "class:window_formula"
	cdWindows            = "class:windows"
	cdTrancheCallFormula = "class:tranche_call_formula"
)

// The keys the extension's and credit's words read.
var (
	extensionKeys = []string{"extension.trigger", "extension.share", "extension.months", "extension.refinance_term_years"}
	creditKeys    = []string{"defaults.rate", "defaults.scalar_by_projection_year"}
)

var typesCML = []string{assets.ClassCML}

// assetExtras are the class pages' rows that are no input's home, by
// section, in page order within each group.
var assetExtras = []assetExtra{
	// Principal (CML).
	{Section: asecPrincipal, Group: grpSchedule, Types: typesCML, Item: classFormula(cdScheduleFormula)},
	{Section: asecPrincipal, Group: grpExtension, Types: typesExtension, Before: "extended", Item: classFormula(cdExtensionFormula, extensionKeys...).when(&shownWhen{Feature: featureExtension})},
	{Section: asecPrincipal, Group: grpReadBack, Types: typesCML, Item: classReadBack(cdPrincipal, extensionKeys...)},
	// Coupon (CML).
	{Section: asecCoupon, Group: grpCoupon, Types: typesCML, Item: classFormula(cdCouponFormula)},
	{Section: asecCoupon, Group: grpReadBack, Types: typesCML, Item: classReadBack(cdCoupon)},
	// Prepayments (CML): the step-down rates are the penalty file's.
	{Section: asecPrepayments, Group: grpPrepay, Types: typesCML, Item: layoutItem{Kind: itemCrumb, Label: "Step-down rates", Help: "In the penalty file", Sub: asecHoldings, SubPage: "penalties", Crumb: "Holdings › Prepayment penalties ›"}},
	{Section: asecPrepayments, Group: grpPrepay, Types: typesCML, Item: classFormula(cdPrepayFormula, "prepayment.cpr")},
	{Section: asecPrepayments, Group: grpReadBack, Types: typesCML, Item: classReadBack(cdPrepayments, "prepayment.cpr")},
	// Principal, Coupon and Calls (bonds and Schedule BA debt): the sinking
	// fund's rule, the principal and call schedule files' rows, the
	// floating rule and each page's read-back.
	{Section: asecPrincipal, Group: grpSinking, Types: typesBond, Item: classFormula(cdSinkFormula)},
	{Section: asecPrincipal, Group: grpPrinSched, Types: typesBond, Item: layoutItem{Kind: itemCrumb, Label: "Principal schedule", Help: "Expected principal by date, from a file", Sub: asecHoldings, SubPage: "principal_schedule", Crumb: "Holdings › Principal schedule ›"}},
	{Section: asecPrincipal, Group: grpReadBack, Types: typesBond, Item: classReadBack(cdBondPrincipal)},
	{Section: asecCoupon, Group: grpCoupon, Types: typesBond, Item: classFormula(cdBondCouponFormula)},
	{Section: asecCoupon, Group: grpReadBack, Types: typesBond, Item: classReadBack(cdCoupon)},
	{Section: asecCalls, Group: grpCalls, Types: typesBond, Before: "calls.threshold", Item: layoutItem{Kind: itemCrumb, Label: "Call schedule", Help: "Call prices by date, from a file", Sub: asecHoldings, SubPage: "call_schedule", Crumb: "Holdings › Call schedule ›"}},
	{Section: asecCalls, Group: grpCalls, Types: typesBond, Item: classFormula(cdCallFormula, "calls.threshold")},
	{Section: asecCalls, Group: grpReadBack, Types: typesBond, Item: classReadBack(cdCalls)},
	// Principal, Coupon and Calls (CMBS, CLO, ABS and Structured, AC3c): the
	// payment rule, the CMBS's balloon extension (the extension formula above, which words
	// a CMBS's), the floating rule, the calls' rule and each page's
	// read-back.
	{Section: asecPrincipal, Group: grpSchedule, Types: assets.Structures, Item: classFormula(cdWindowFormula)},
	{Section: asecPrincipal, Group: grpReadBack, Types: assets.Structures, Item: classReadBack(cdWindows)},
	{Section: asecCoupon, Group: grpCoupon, Types: assets.Structures, Item: classFormula(cdBondCouponFormula)},
	{Section: asecCoupon, Group: grpReadBack, Types: assets.Structures, Item: classReadBack(cdCoupon)},
	{Section: asecCalls, Group: grpCalls, Types: []string{assets.ClassCLO, assets.ClassABS}, Item: classFormula(cdTrancheCallFormula)},
	// Credit (every type): the portfolio's default method, read-only,
	// and how it takes the defaults.
	{Section: asecCredit, Group: grpHow, First: true, Item: layoutItem{Kind: itemElsewhere, Key: "defaults.method", Label: "Defaulted principal", Help: "Set on the portfolio ›"}},
	{Section: asecCredit, Group: grpHow, Item: classFormula(cdCreditFormula, creditKeys...)},
	{Section: asecCredit, Group: grpReadBack, Item: classReadBack(cdCredit, creditKeys...)},
	// Investment expenses (every type).
	{Section: asecExpenses, Group: grpReadBack, Item: classReadBack(cdExpenses, "investment_expense")},
}

// infoOnly is the small line of a loan's labels no calculation reads.
const infoOnly = "Information only: does not change defaults"

// assetHomeless are the catalogue fields with no home, by record.field,
// and why.
var assetHomeless = map[string]string{
	assets.RecordStructuredHoldings + ".structure":   "fixed by the class type (a CMBS, CLO or ABS class's format gives it as a constant)",
	assets.RecordBondHoldings + ".make_whole_spread": "the engine loads it and ignores it: there is no make-whole call (overview D9), so it is not an input",
	assets.RecordMortgageHoldings + ".default_rate":  "D12: a CML class has no own default rate row",
	// The SBA category (VB03) is read only by a reporting basis: like the
	// other SBA controls it is offered only with reporting on (the File
	// formats wizard's reportingOnlyFields, the Holdings table's SBA
	// category column), so it is not a row of the class page.
	assets.RecordBondHoldings + ".sba_category":       reportingOnly,
	assets.RecordMortgageHoldings + ".sba_category":   reportingOnly,
	assets.RecordStructuredHoldings + ".sba_category": reportingOnly,
	assets.RecordExternalHoldings + ".sba_category":   reportingOnly,
	// The VM-20 credit columns (US2a) are read only by VM-20's default
	// costs, a reporting basis's asset rules: reporting-only, as above.
	assets.RecordBondHoldings + ".moodys_rating":              reportingOnly,
	assets.RecordBondHoldings + ".sp_rating":                  reportingOnly,
	assets.RecordBondHoldings + ".fitch_rating":               reportingOnly,
	assets.RecordBondHoldings + ".dbrs_rating":                reportingOnly,
	assets.RecordBondHoldings + ".realpoint_rating":           reportingOnly,
	assets.RecordBondHoldings + ".am_best_rating":             reportingOnly,
	assets.RecordBondHoldings + ".designation_adjusted":       reportingOnly,
	assets.RecordBondHoldings + ".oas":                        reportingOnly,
	assets.RecordStructuredHoldings + ".moodys_rating":        reportingOnly,
	assets.RecordStructuredHoldings + ".sp_rating":            reportingOnly,
	assets.RecordStructuredHoldings + ".fitch_rating":         reportingOnly,
	assets.RecordStructuredHoldings + ".dbrs_rating":          reportingOnly,
	assets.RecordStructuredHoldings + ".realpoint_rating":     reportingOnly,
	assets.RecordStructuredHoldings + ".am_best_rating":       reportingOnly,
	assets.RecordStructuredHoldings + ".designation_adjusted": reportingOnly,
	assets.RecordStructuredHoldings + ".oas":                  reportingOnly,
	assets.RecordExternalHoldings + ".moodys_rating":          reportingOnly,
	assets.RecordExternalHoldings + ".sp_rating":              reportingOnly,
	assets.RecordExternalHoldings + ".fitch_rating":           reportingOnly,
	assets.RecordExternalHoldings + ".dbrs_rating":            reportingOnly,
	assets.RecordExternalHoldings + ".realpoint_rating":       reportingOnly,
	assets.RecordExternalHoldings + ".am_best_rating":         reportingOnly,
	assets.RecordExternalHoldings + ".designation_adjusted":   reportingOnly,
	assets.RecordExternalHoldings + ".oas":                    reportingOnly,
	assets.RecordMortgageHoldings + ".oas":                    reportingOnly,
}

// reportingOnly is why a reporting-only holdings field has no home.
const reportingOnly = "read only by a reporting basis: mapped in File formats and shown in the Holdings table when reporting is on"

// classRecords are the records a class type reads: its holdings record,
// its companions' and an external class's cash flows.
func classRecords(typ string) []string {
	out := []string{assets.ClassRecord(typ)}
	out = append(out, assets.ClassCompanions(typ)...)
	if typ == assets.ClassExternal {
		out = append(out, assets.RecordExternalCashflows)
	}
	return out
}

// homeFor reports whether a home is for class type typ: its record is one
// the type reads (any, for a class file key) and its types name typ (a
// structured class takes what any of CMBS, CLO and ABS takes, overview
// D13).
func (h assetHome) homeFor(typ string) bool {
	if len(h.Records) > 0 && !slices.ContainsFunc(h.Records, func(r string) bool { return slices.Contains(classRecords(typ), r) }) {
		return false
	}
	if len(h.Types) == 0 || slices.Contains(h.Types, typ) {
		return true
	}
	return typ == assets.ClassStructured && slices.ContainsFunc(h.Types, func(t string) bool { return slices.Contains(assets.Structures, t) })
}

// smallOn is the home's small line on class type typ.
func (h assetHome) smallOn(typ string) string {
	if s, ok := h.SmallBy[typ]; ok {
		return s
	}
	return h.Small
}

// holdingsField reports whether a home is a field of the type's holdings
// record (drawn as a row saved to the class's holdings format), not a
// companion's or a class file key.
func (h assetHome) holdingsField(typ string) bool {
	return slices.Contains(h.Records, assets.ClassRecord(typ))
}

// assetCatalogue is a record's catalogue (nil for none).
func assetCatalogue(record string) *layout.Catalogue {
	for _, c := range assets.Catalogues() {
		if c.RecordName() == record {
			return c
		}
	}
	return nil
}

// assetFieldOf is a record's catalogue field by name.
func assetFieldOf(record, name string) (layout.Field, bool) {
	if c := assetCatalogue(record); c != nil {
		if i := c.Field(name); i >= 0 {
			return c.Fields[i], true
		}
	}
	return layout.Field{}, false
}

// homeItem is a home's row on a type's page: a holdings field the source
// field on In-force, saved to the class's format (inforceSource, as a
// liability's in-force field), its label the record's (or the home's);
// a class file key a field of the class file.
func homeItem(h assetHome, typ string) layoutItem {
	if h.holdingsField(typ) {
		label := h.Label
		if f, ok := assetFieldOf(assets.ClassRecord(typ), h.Key); ok && label == "" {
			label = f.Label
		}
		it := inforceSource(h.Key, label, h.Unit)
		it.Help, it.Options, it.UnitIf, it.Blank = h.Small, h.Options, h.UnitIf, h.Blank
		if h.ReadOnly {
			it.Muted, it.OnlyMapped = true, h.OnlyMapped
		}
		// A value the class type fixes in its format (Schedule BA debt's
		// statement schedule): shown, not set.
		if classConstants(typ)[h.Key] != "" {
			it.Muted, it.Fixed = true, true
		}
		return it
	}
	// A class file key: varied by holding where its kind is (one value, or
	// rules by rating, sector or an attribute: the source field's Varies
	// by…).
	it := layoutItem{Kind: itemField, Key: h.Key, Label: h.Label, Unit: h.Unit, Grid: h.Grid, Help: h.smallOn(typ), Hint: h.Hint, Indent: h.Feature != ""}
	if sch, err := schemaFor(docAssetClass); err == nil {
		for _, f := range sch.Fields {
			if f.Key == h.Key && (f.Kind == kindVNumber || f.Kind == kindVVector) {
				it.Varied = true
			}
		}
	}
	return it
}

// classLayout is a class type's page: its sections in D6's order, each the
// groups of the homes for the type (a holdings field of its record, or a
// class file key), a section with none left out of the layout (and so the
// index, D4). Holdings, which owns the file, is always in it. The
// companions' fields are set on their own formats, not drawn here. Within
// a group the rows are in the table's order (a home's Before moving it),
// consecutive rows under one feature its switch (pageSwitch), and the
// type's extras (assetExtras) at the group's head, before a key or at its
// end; a group named as its section has no heading (Investment
// expenses), and a group of extras only follows the homes' groups (the
// read-back). A section with no home is not listed, whatever its extras.
func classLayout(typ string) *pageLayout {
	l := &pageLayout{}
	type row struct {
		key, feature string
		it           layoutItem
	}
	for _, si := range assetSectionInfo {
		var order []string
		groups := map[string][]row{}
		place := func(g string, r row, first bool, before string) {
			if _, ok := groups[g]; !ok {
				order = append(order, g)
			}
			rows := groups[g]
			at := len(rows)
			if first {
				at = 0
			} else if i := slices.IndexFunc(rows, func(x row) bool { return before != "" && x.key == before }); i >= 0 {
				at = i
			}
			groups[g] = slices.Insert(rows, at, r)
		}
		placed := map[string]bool{}
		for _, h := range assetHomes {
			if h.Section != si.ID || !h.homeFor(typ) || (len(h.Records) > 0 && !h.holdingsField(typ)) {
				continue
			}
			// A key with a home per class type (a CMBS's Rate type and a
			// CLO's): a Structured class takes the first that fits.
			if placed[h.Key] {
				continue
			}
			placed[h.Key] = true
			place(h.Group, row{key: h.Key, feature: h.Feature, it: homeItem(h, typ)}, false, h.Before)
		}
		if len(order) == 0 && si.ID != asecHoldings {
			continue
		}
		for _, x := range assetExtras {
			if x.Section != si.ID || (len(x.Types) > 0 && !slices.Contains(x.Types, typ) && !(typ == assets.ClassStructured && slices.ContainsFunc(x.Types, func(t string) bool { return slices.Contains(assets.Structures, t) }))) {
				continue
			}
			place(x.Group, row{it: x.Item}, x.First, x.Before)
		}
		sec := layoutSection{ID: si.ID, Title: si.Title, Blocks: []layoutBlock{}}
		for _, g := range order {
			b := layoutBlock{Heading: g}
			if g == si.Title {
				b.Heading = ""
			}
			for _, r := range groups[g] {
				if n := len(b.Items); r.feature != "" && n > 0 && b.Items[n-1].Kind == itemFeature && b.Items[n-1].Feature == r.feature {
					b.Items[n-1].Items = append(b.Items[n-1].Items, r.it)
					continue
				}
				if r.feature != "" {
					b.Items = append(b.Items, pageSwitch(r.feature, r.it))
					continue
				}
				b.Items = append(b.Items, r.it)
			}
			sec.Blocks = append(sec.Blocks, b)
		}
		l.Sections = append(l.Sections, sec)
	}
	return l
}

// classLayouts are every class type's page, as the schema serves them.
func classLayouts() map[string]*pageLayout {
	out := map[string]*pageLayout{}
	for _, t := range classTypes {
		out[t.ID] = classLayout(t.ID)
	}
	return out
}

// assetSectionOf is the section a class type's page places a holdings
// field or class file key on ("" for none): the search index's and the
// Holdings page's "used by".
func assetSectionOf(typ, key string) string {
	for _, h := range assetHomes {
		if h.Key == key && h.homeFor(typ) && (len(h.Records) == 0 || h.holdingsField(typ)) {
			return h.Section
		}
	}
	return ""
}
