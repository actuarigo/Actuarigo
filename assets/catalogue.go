package assets

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The asset files' records: a layout file names one (record:), which says
// the catalogue its fields are checked against.
const (
	RecordBondHoldings      = "bond_holdings"
	RecordExternalHoldings  = "external_holdings"
	RecordExternalCashflows = "external_cashflows"
	// RecordPrincipalSchedule is a portfolio's irregular bond principal
	// schedules (AM1a), one row per asset and date, listed among its
	// holdings files.
	RecordPrincipalSchedule = "bond_principal_schedule"
	// RecordBondCallSchedule is a portfolio's bond call price schedules
	// (AM1b), one row per asset and date, listed among its holdings files.
	RecordBondCallSchedule = "bond_call_schedule"
)

// The fields every asset kind reads alike.
var (
	assetIDField = func(help string) layout.Field {
		return layout.Field{Name: "asset_id", Label: "Asset ID", Kind: layout.Text, Required: true, Help: help,
			Aliases: []string{"CUSIP", "ISIN", "ASSETID", "ASSET", "SECID", "SECURITYID", "ID"}}
	}
	parField = layout.Field{Name: "par", Label: "Par amount", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
		Help:    "Par (face) amount held at the valuation date.",
		Aliases: []string{"PAR", "FACE", "PARVALUE", "PARAMT", "FACEAMOUNT", "ORIGFACE", "CURRENTFACE"}}
	bookField = layout.Field{Name: "book_value", Label: "Book value", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
		Help:    "Book (amortised cost) value at the valuation date, excluding accrued interest.",
		Aliases: []string{"BOOK", "BV", "BOOKVALUE", "AMORTIZEDCOST", "AMORTISEDCOST", "BACV"}}
	marketField = layout.Field{Name: "market_value", Label: "Market value", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
		Help:    "Clean market value at the valuation date, excluding accrued interest. The engine solves the spread over the scenario curve that reproduces it.",
		Aliases: []string{"MARKET", "MV", "MARKETVALUE", "FAIRVALUE", "FV"}}
	accruedField = layout.Field{Name: "accrued_interest", Label: "Accrued interest", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "accrued from the last coupon date; 0 on external assets", Class: "feature"},
		Help:    "Interest accrued at the valuation date. Blank: whole months since the last coupon date for a bond, 0 for an external asset.",
		Aliases: []string{"ACCRUED", "ACCRUEDINT", "ACCRUEDINTEREST", "AI"}}
	ratingField = layout.Field{Name: "rating", Label: "Rating", Kind: layout.Text,
		Help:    "Credit rating in the portfolio's ratings.scheme (letters or NAIC). A code table maps S&P, Moody's or NAIC codes onto the scheme; mapping several notches onto one rating (A+, A, A- to A) collapses them, so defaults and spreads by rating can no longer tell them apart. Blank: no rating (the portfolio's default rate).",
		Aliases: []string{"RATING", "RTG", "SPRATING", "MOODYS", "NAIC", "NAICDESIGNATION", "CREDITRATING"}}
	defaultRateField = layout.Field{Name: "default_rate", Label: "Default rate", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "class rate by rating, then class default rate, then 0", Class: "rate"},
		Help:    "Annual default rate for this asset, net of recoveries, a decimal (on an external asset, used with apply_defaults). Blank: the portfolio's rate by rating, else its default rate.",
		Aliases: []string{"DEFAULTRATE", "PD"}}
	classField = layout.Field{Name: "asset_class", Label: "Sector", Kind: layout.Text, Choices: AssetClasses,
		Help:    "Sector: a label the reports group by (treasury, agency, municipal, corporate, private, mbs, mortgage, cmbs, clo, abs, private_credit, other); no calculation depends on it. Blank: other.",
		Aliases: []string{"SECTOR", "CLASS", "ASSETCLASS", "ASSETTYPE"}}
)

// statementScheduleField is the statutory schedule label: a label and a
// holding rule key (statement_schedule), no behaviour.
func statementScheduleField(blank string) layout.Field {
	return layout.Field{Name: "statement_schedule", Label: "Statement schedule", Kind: layout.Text, Choices: StatementSchedules,
		Help:    "The statutory statement schedule the holding is reported on: D (bonds), B (mortgage loans) or BA (other long-term invested assets), any case. A label the reports carry and holding rules can match (statement_schedule); no calculation depends on it. " + blank,
		Aliases: []string{"SCHEDULE", "STATEMENTSCHEDULE", "STATSCHEDULE", "ANNUALSTATEMENTSCHEDULE"}}
}

// purchaseDateField is when the holding was bought (TB1b): what a class
// key's table indexed by time held counts from, for every holdings record.
var purchaseDateField = layout.Field{Name: "purchase_date", Label: "Purchase date", Kind: layout.Date,
	Help:    "The date the holding was bought, on or before the valuation date: an assumption table indexed by time held counts whole years from it. Blank: the valuation date.",
	Aliases: []string{"PURCHASEDATE", "ACQUISITIONDATE", "TRADEDATE", "SETTLEDATE", "SETTLEMENTDATE"}}

// segmentField is the reserved tag column structure reads (VB01_2c): a
// segment's where {segment: <value>} selects holdings by it.
var segmentField = layout.Field{Name: "segment", Label: "Segment", Kind: layout.Text,
	Help:    "Reserved tag: the structure's segment this holding belongs to, when a segment's where names it (such as a deal's trust account). Blank: the portfolio's holdings not selected by a where.",
	Aliases: []string{"SEGMENT", "ACCOUNT", "TRUSTACCOUNT"}}

// sbaCategoryField is the user's eligibility tag, never inferred from a holding.
var sbaCategoryField = layout.Field{Name: "sba_category", Label: "SBA category", Kind: layout.Text,
	Choices: []string{"acceptable", "approval", "limited", "not_eligible"},
	Help:    "The BMA SBA asset category of this holding (Schedule XXVI para 28(13)-(15)), as your approvals make it. Read only by a reporting basis that filters on it. Blank: counts as eligible.",
	Aliases: []string{"SBACATEGORY"}}

var bondHoldingsCatalogue = &layout.Catalogue{
	Record:         RecordBondHoldings,
	Name:           "bond holdings field",
	Records:        "bond holdings",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "maturity_date"},
	Fields: []layout.Field{
		assetIDField("The bond's identifier, unique in the portfolio; a CUSIP is typical."),
		{Name: "coupon_type", Label: "Coupon type", Kind: layout.Text, Required: true, Choices: []string{"fixed", "float"},
			Help:    "fixed: the coupon rate for the bond's life; float: the coupon resets each period to the scenario rate at the index tenor plus the spread.",
			Aliases: []string{"COUPONTYPE", "RATETYPE", "FIXEDFLOAT", "CPNTYPE"}},
		parField, bookField, marketField,
		{Name: "coupon_rate", Label: "Coupon rate", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "rate"}, Required: true,
			Help:    "Annual coupon rate, a decimal (0.05 for 5%). A floater's is the rate of the current coupon period. 0 on a fixed bond is a zero coupon: one payment of par at maturity, no coupons.",
			Aliases: []string{"COUPON", "CPN", "COUPONRATE", "CPNRATE", "RATE"}},
		{Name: "frequency", Label: "Coupons a year", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Coupons a year: 1, 2, 4 or 12. Required except on a zero coupon, which ignores it.",
			Aliases: []string{"FREQ", "FREQUENCY", "PAYFREQ", "CPNFREQ"}},
		{Name: "maturity_date", Label: "Maturity date", Kind: layout.Date, Required: true,
			Help:    "The date par is repaid.",
			Aliases: []string{"MATURITY", "MATDATE", "MATURITYDATE", "MATDT"}},
		{Name: "index", Label: "Index tenor", Kind: layout.Text,
			Help:    "Floaters only: the index tenor in the interest rate scenarios, such as 3m or 1y. Blank on a fixed bond.",
			Aliases: []string{"INDEX", "INDEXTENOR", "RESETINDEX"}},
		{Name: "spread", Label: "Spread", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Floaters only: the margin over the index at each reset, a decimal (0.015 for 150 bps). Blank on a fixed bond.",
			Aliases: []string{"SPREAD", "MARGIN", "QUOTEDMARGIN"}},
		{Name: "cap", Label: "Coupon cap", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Floaters only: the most a reset coupon can be, a decimal. Market value uses the capped projected coupons; it is not an option-adjusted value. Blank: no cap.",
			Aliases: []string{"CAP", "CAPRATE", "LIFECAP"}},
		{Name: "floor", Label: "Coupon floor", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Floaters only: the least a reset coupon can be, a decimal, at most the cap. Market value uses the floored projected coupons; it is not an option-adjusted value. Blank: no floor.",
			Aliases: []string{"FLOOR", "FLOORRATE", "LIFEFLOOR"}},
		accruedField, ratingField, classField,
		defaultRateField, segmentField, sbaCategoryField, statementScheduleField("Blank: D."), purchaseDateField,
		creditFields[0], creditFields[1], creditFields[2], creditFields[3], creditFields[4], creditFields[5], creditFields[6], creditFields[7],
		{Name: "default_survival", Label: "Default survival", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Share of each payment still expected under defaults.method haircut, the survival from defaults since purchase, a decimal (the rolled snapshot writes it). Blank: 1.",
			Aliases: []string{"DEFAULTSURVIVAL", "SURVIVAL"}},
		{Name: "sink_start_date", Label: "Sinking fund start date", Kind: layout.Date,
			Help:    "The first sinking fund payment date, on or before the maturity date. Sink dates are this date plus whole multiples of 12 / sink_frequency months, up to the last before maturity; par left after them is repaid at maturity. Dates on or before the valuation date are past: par is already after them. Required with any other sink field. Blank: no sinking fund (or give an irregular schedule in a bond_principal_schedule file, not both).",
			Aliases: []string{"SINKSTART", "SINKSTARTDATE", "SINKDATE", "FIRSTSINKDATE"}},
		{Name: "sink_amount", Label: "Sinking fund amount", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Par repaid on each sink date, above 0: an amount on this holding's par (sink_basis amount), or a share of original_par (sink_basis original_par_share). A sink date's amount is capped at the par left, so the last sink takes what remains; sinks that repay par before the last sink date end the schedule there (noted in the load report). Required with sink_start_date.",
			Aliases: []string{"SINKAMT", "SINKAMOUNT", "SINKPAR"}},
		{Name: "sink_frequency", Label: "Sinking fund frequency", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Sinking fund payments a year: 1, 2, 4 or 12. Required with sink_start_date.",
			Aliases: []string{"SINKFREQ", "SINKFREQUENCY"}},
		{Name: "sink_basis", Label: "Sinking fund basis", Kind: layout.Text, Choices: SinkBases,
			Help:    "What sink_amount is: amount (par repaid on each sink date, on this holding's par) or original_par_share (a share of original_par, a decimal). A value's basis is never guessed from its size. Blank: amount.",
			Aliases: []string{"SINKBASIS", "SINKTYPE"}},
		{Name: "original_par", Label: "Original par", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "This holding's par at issue, at least par: what sink_amount is a share of under sink_basis original_par_share. Required with original_par_share; blank otherwise.",
			Aliases: []string{"ORIGPAR", "ORIGINALPAR", "ORIGINALFACE"}},
		{Name: "call_date", Label: "Call date", Kind: layout.Date,
			Help:    "The first date the issuer may call the bond at par or a premium: before maturity_date, after the valuation date or not (a bond already callable is fine). Required with call_price. " + callHelp,
			Aliases: []string{"CALLDATE", "FIRSTCALLDATE", "NEXTCALLDATE", "CALLDT"}},
		{Name: "call_price", Label: "Call price", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "1", Class: "multiplicative"},
			Help:    "The call price per 1 of par (1.02 for 102), above 0 and at most 2. Required with call_date, unless the bond's call prices are in a call schedule file (bond_call_schedule), which then gives them all.",
			Aliases: []string{"CALLPRICE", "CALLPX"}},
		{Name: "make_whole_spread", Label: "Make-whole spread", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Loaded and ignored: make-whole calls are not modelled (priced so that the issuer rarely gains by calling), so the bond is projected without one. The load report counts the bonds that give it.",
			Aliases: []string{"MAKEWHOLE", "MAKEWHOLESPREAD", "MWSPREAD"}},
	},
}

// callHelp ends call_date's help: what the call does.
const callHelp = "The bond is called in a coupon month on or after it (never between coupon dates, and never at maturity) when the clean value of its remaining flows, on the scenario curve plus its calibrated spread, is more than the call price × par × (1 + calls.threshold, the portfolio's holding rule, 0.01 when not given)."

// reservedFields are the bond fields a holdings row must leave blank, with
// the feature each is for and its hook: none since AM1a (sinking funds)
// and AM1b (calls) built theirs. The table, its row error (parseBond) and
// the GUI's warning (IsReserved) stay for the next feature a field is
// reserved for.
var reservedFields = []struct{ name, feature, hook string }{}

// bondCallScheduleCatalogue is the long-format call schedule (AM1b, spec
// choice 6): a bond's step-down call prices, one row per asset and date.
var bondCallScheduleCatalogue = &layout.Catalogue{
	Record:         RecordBondCallSchedule,
	Name:           "bond call schedule field",
	Records:        "bond call schedule",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "call_date"},
	Fields: []layout.Field{
		{Name: "asset_id", Label: "Asset ID", Kind: layout.Text, Required: true,
			Help:    "The bond the row is for: its asset_id in the portfolio's bond holdings. One row per asset and date. Its holdings row then gives no call_price (and call_date blank, or its first row's date).",
			Aliases: []string{"CUSIP", "ISIN", "ASSETID", "ASSET", "SECID", "SECURITYID", "ID"}},
		{Name: "call_date", Label: "Call date", Kind: layout.Date, Required: true,
			Help:    "The date the row's price applies from, to the next row's date; before the bond's maturity. The first row's date is the first call date.",
			Aliases: []string{"CALLDATE", "DATE", "STEPDATE"}},
		{Name: "call_price", Label: "Call price", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "1", Class: "multiplicative"}, Required: true,
			Help:    "The call price per 1 of par from the row's date (1.02 for 102), above 0 and at most 2.",
			Aliases: []string{"CALLPRICE", "PRICE", "CALLPX"}},
	},
}

var externalHoldingsCatalogue = &layout.Catalogue{
	Record:         RecordExternalHoldings,
	Name:           "external holdings field",
	Records:        "external holdings",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	Fields: []layout.Field{
		assetIDField("The asset's identifier, unique in the portfolio: the key looked up in the external cash flows file."),
		{Name: "par", Label: "Par amount", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true, Aliases: parField.Aliases,
			Help: "Opening par at the valuation date. The cash flows file's principal, recovery and default loss must add up to it (within 0.01%)."},
		bookField, marketField, accruedField, ratingField, classField, defaultRateField, segmentField, sbaCategoryField,
		creditFields[0], creditFields[1], creditFields[2], creditFields[3], creditFields[4], creditFields[5], creditFields[6], creditFields[7],
		statementScheduleField("Blank: none (an external asset can be anything)."), purchaseDateField,
		{Name: "apply_defaults", Label: "Apply defaults", Kind: layout.Switch, Default: "N",
			Help:    "Y: the portfolio's default rate for the asset cuts each projected payment (the vendor's flows are then taken as before defaults, and must give no default_loss). N or blank: the flows are net of defaults.",
			Aliases: []string{"APPLYDEFAULTS"}},
		{Name: "vendor_duration", Label: "Vendor duration", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "The vendor's effective duration in years, reported beside the engine's cash flow duration for comparison. Blank: none.",
			Aliases: []string{"DURATION", "EFFDUR", "EFFECTIVEDURATION", "VENDORDURATION", "OAD"}},
		{Name: "default_survival", Label: "Default survival", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "With apply_defaults Y: the share of each payment still expected from defaults before the valuation date, a decimal (the rolled snapshot writes it). Blank: 1.",
			Aliases: []string{"DEFAULTSURVIVAL", "SURVIVAL"}},
	},
}

var externalCashflowsCatalogue = &layout.Catalogue{
	Record:  RecordExternalCashflows,
	Name:    "external cash flow field",
	Records: "external cash flow",
	// Attributes are read but unused: rules read the holding's.
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "date"},
	Fields: []layout.Field{
		{Name: "asset_id", Label: "Asset ID", Kind: layout.Text, Required: true,
			Help:    "The asset the row is for: its asset_id in the external holdings. One row per asset, date (or month) and scenario; rows of the same asset, month and scenario add up. Columns declared here to vary by are not used: flows are per asset, so assumptions read the holding's columns.",
			Aliases: []string{"CUSIP", "ISIN", "ASSETID", "ASSET", "SECID", "ID", "CASHFLOWID"}},
		{Name: "date", Label: "Date", Kind: layout.Date,
			Help:    "The projection date of the flows (the vendor's \"proj date\"), after the valuation date: the projection month holding it. Map date or month, not both.",
			Aliases: []string{"DATE", "PROJDATE", "CFDATE", "PAYDATE", "PERIODDATE"}},
		{Name: "month", Label: "Projection month", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "The projection month of the flows (1 is the month after the valuation date). Map date or month, not both.",
			Aliases: []string{"MONTH", "PERIOD", "PROJMONTH", "T"}},
		{Name: "scenario", Label: "Scenario", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "The scenario the row's path is for, 1 and up. Blank (or unmapped): one path used in every scenario. Lining the vendor's scenario numbers up with the projection's is yours to do; the engine checks only the count.",
			Aliases: []string{"SCENARIO", "SCEN", "SCENARIOID", "PATH"}},
		{Name: "interest", Label: "Interest", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "rate"}, Required: true,
			Help:    "Interest received in the month.",
			Aliases: []string{"INTEREST", "INT", "COUPON", "INTCF"}},
		{Name: "principal", Label: "Principal", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Total principal received in the month (scheduled and prepaid). Map either principal or the split, scheduled_principal and prepayment, not both.",
			Aliases: []string{"PRINCIPAL", "PRIN", "TOTALPRINCIPAL", "PRINCF"}},
		{Name: "scheduled_principal", Label: "Scheduled principal", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Scheduled (regular) principal received in the month; with prepayment, in place of principal. The two are kept apart in asset_cashflows.csv.",
			Aliases: []string{"SCHEDPRIN", "SCHEDULEDPRINCIPAL", "AMORT", "REGPRIN"}},
		{Name: "prepayment", Label: "Prepayment", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Principal prepaid in the month; with scheduled_principal, in place of principal.",
			Aliases: []string{"PREPAY", "PREPAYMENT", "PREPAYMENTS", "UNSCHEDPRIN"}},
		{Name: "default_loss", Label: "Default loss", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Par written off in the month with no cash received.",
			Aliases: []string{"DEFAULT", "LOSS", "DEFAULTLOSS", "WRITEDOWN", "PRINLOSS"}},
		{Name: "recovery", Label: "Recovery", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Cash received on defaulted par in the month: principal-like cash, which reduces par and book value, not income.",
			Aliases: []string{"RECOVERY", "RECOVERIES", "RECOV"}},
		{Name: "par_balance", Label: "Par balance", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "The vendor's par balance at the date, after the month's flows. A reconciliation check only (external_reconciliation.csv): the engine's own roll-forward governs.",
			Aliases: []string{"BALANCE", "PARBAL", "PARBALANCE", "ENDBAL", "ENDINGBALANCE"}},
		{Name: "book_value_balance", Label: "Book value balance", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "The vendor's book value at the date. A reconciliation check only.",
			Aliases: []string{"BOOKBAL", "BOOKBALANCE", "BVBAL"}},
		{Name: "market_value_balance", Label: "Market value balance", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "The vendor's market value at the date. A reconciliation check only, never warned on: the vendor discounts on its own curve.",
			Aliases: []string{"MVBAL", "MARKETBALANCE", "MARKETVALUEBALANCE"}},
	},
}

// principalScheduleCatalogue is a bond_principal_schedule file's fields
// (AM1a): one row per asset and date, no packed cells.
var principalScheduleCatalogue = &layout.Catalogue{
	Record:  RecordPrincipalSchedule,
	Name:    "bond principal schedule field",
	Records: "bond principal schedule",
	// Attributes are read but unused: rules read the holding's.
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "date"},
	Fields: []layout.Field{
		{Name: "asset_id", Label: "Asset ID", Kind: layout.Text, Required: true,
			Help:    "The bond the row is for: its asset_id in the portfolio's bond holdings. A bond with rows here takes no sink fields. One row per asset and date.",
			Aliases: []string{"CUSIP", "ISIN", "ASSETID", "ASSET", "SECID", "ID"}},
		{Name: "date", Label: "Date", Kind: layout.Date, Required: true,
			Help:    "The date par is repaid: after the valuation date, on or before the bond's maturity date.",
			Aliases: []string{"DATE", "PAYDATE", "SINKDATE", "PRINDATE", "PAYMENTDATE"}},
		{Name: "amount", Label: "Amount", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "Par repaid on the date, above 0, on this holding's par. A bond's rows may not add up to more than its par; what they leave is repaid at maturity.",
			Aliases: []string{"AMOUNT", "AMT", "PRINCIPAL", "PAR", "SINKAMOUNT"}},
	},
}

// BondHoldingsCatalogue is the fields a bond holdings layout can map.
func BondHoldingsCatalogue() *layout.Catalogue { return bondHoldingsCatalogue }

// ExternalHoldingsCatalogue is the fields an external holdings layout can
// map.
func ExternalHoldingsCatalogue() *layout.Catalogue { return externalHoldingsCatalogue }

// ExternalCashflowsCatalogue is the fields an external cash flows layout
// can map.
func ExternalCashflowsCatalogue() *layout.Catalogue { return externalCashflowsCatalogue }

// PrincipalScheduleCatalogue is the fields a bond principal schedule
// layout can map.
func PrincipalScheduleCatalogue() *layout.Catalogue { return principalScheduleCatalogue }

// BondCallScheduleCatalogue is the fields a bond call schedule layout can
// map.
func BondCallScheduleCatalogue() *layout.Catalogue { return bondCallScheduleCatalogue }

// Catalogues are the asset files' catalogues.
func Catalogues() []*layout.Catalogue {
	return []*layout.Catalogue{bondHoldingsCatalogue, mortgageHoldingsCatalogue, structuredHoldingsCatalogue, externalHoldingsCatalogue, externalCashflowsCatalogue, purchaseUniverseCatalogue, principalScheduleCatalogue, bondCallScheduleCatalogue, mortgagePenaltiesCatalogue}
}

// LoadLayout reads an asset file's layout: its record: key says which of
// the catalogues its fields are checked against.
func LoadLayout(path string) (*layout.Layout, error) { return layout.LoadFor(path, Catalogues()...) }

// ParseLayout is LoadLayout on a layout's bytes; source names it.
func ParseLayout(raw []byte, source string) (*layout.Layout, error) {
	return layout.ParseFor(raw, source, Catalogues()...)
}

// IsReservedIn reports whether a field of record's catalogue is reserved:
// mappable, but a value in it is a row error until its feature is built.
func IsReservedIn(record, name string) bool {
	switch record {
	case RecordBondHoldings:
		return IsReserved(name)
	case RecordMortgageHoldings:
		return contains(mortgageReserved, name)
	case RecordStructuredHoldings:
		return contains(structuredReserved, name)
	}
	return false
}

// IsReserved reports whether a bond holdings field is reserved: mappable,
// but a value in it is a row error until its feature is built.
func IsReserved(name string) bool {
	for _, r := range reservedFields {
		if r.name == name {
			return true
		}
	}
	return false
}
