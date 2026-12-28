package gui

// The names and help of the generic documents' keys (documents.go): what
// the page shows for each key. An item's keys are LIST[].KEY. Kinds,
// options and units here override what the loader's Go type gives.

import (
	"errors"
	"github.com/actuarigo/actuarigo/reserves"
	"io/fs"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

const (
	kindRateSource = "rate_source" // {rate} or {tenor, scalar, spread}
	kindIndexRef   = "index_ref"   // an index column of the projection's index scenarios, or {name, measure}, {fixed_growth, measure} or {specified_by_policy_year}
)

const advanced = "Advanced"

// labeled names a choice's options in words, as the picker shows them:
// id, label, id, label, … (the file keeps the ids).
func labeled(pairs ...string) []productTypeInfo {
	out := make([]productTypeInfo, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, productTypeInfo{ID: pairs[i], Label: pairs[i+1]})
	}
	return out
}

// The asset choices several documents share, in words.
var (
	scaleChoices         = labeled(assets.ScaleNone, "As given", assets.ScaleLiabilities, "To the opening liabilities", assets.ScaleLiabilitiesPlusSurplus, "To the liabilities plus initial surplus")
	defaultMethods       = []string{assets.DefaultParDecrement, assets.DefaultHaircut}
	defaultMethodChoices = labeled(assets.DefaultParDecrement, "Par write-off", assets.DefaultHaircut, "Haircut")
	// The asset file's and an asset overlay's methods: the portfolio's, and
	// the write-off at a rate from default cost tables (EB1b).
	assetDefaultMethods       = append(slices.Clone(defaultMethods), assets.DefaultNominalByYear, assets.DefaultVM20)
	assetDefaultMethodChoices = append(append(slices.Clone(defaultMethodChoices), labeled(assets.DefaultNominalByYear, "Nominal write-off from cost tables")...), labeled(assets.DefaultVM20, "VM-20 default cost factors")...)
	// The blank first: a method once chosen can be put back (ACT-177).
	spreadMethodChoices  = labeled("", "By rating and years to maturity", assets.SpreadsVM20, "VM-20 benchmark spreads")
	ratingChoices        = labeled(assets.RatingsLetters, "Letters (AAA to CCC, NR)", assets.RatingsNAIC, "NAIC designations (1 to 6)")
	gainsChoices         = labeled(assets.GainsImmediate, "In the month of the sale")
	reserveMethodChoices = labeled("pv_cash_flows", "Present value of cash flows", "account_value", "Account value", "cash_value", "Cash value", "us_stat", "Legacy US statutory")
)

// spreadMethodHelp is spreads.method's help (US2a).
const spreadMethodHelp = "Blank: the spread table by rating and years to maturity, graded to the long-term table over the months to grade. VM-20 benchmark spreads: the tables are NAIC Tables F and G (current) and H and I (long-term) for the close, by PBR credit rating and weighted average life; a purchase reads the current spreads in projection year one and the long-term from year four, in yearly steps between (VM-20 9.F.8). " + yamlx.UnvettedNote

const (
	scaleHelp         = "Every holding is scaled so the pool is worth this at the valuation date."
	defaultMethodHelp = "Par write-off: a share of par is written off each month. Haircut: each payment is cut by the cumulative default probability; only for portfolios that never sell. Every portfolio a projection selects uses the same method."
	// assetDefaultMethodHelp adds the cost tables' method (EB1b).
	assetDefaultMethodHelp = defaultMethodHelp + " Nominal write-off from cost tables: par is written off as by Par write-off, at a rate by rating and projection year from the expected loss and downgrade cost tables (the BMA's method 1.B)." +
		" VM-20 default cost factors: par is written off as by Par write-off, at VM-20's total annual default cost factor by PBR credit rating and weighted average life: the baseline from NAIC Table A, the spread related factor and the maximum net spread adjustment, both grading to nothing by year four. " + yamlx.UnvettedNote
)

// The asset keys an asset overlay replaces or sets (overlayMeta), in the
// overlay's sections, named and helped once.
const (
	secBonds     = "Bonds"
	secCash      = "Cash account"
	secTrading   = "Expenses and trading"
	secStrategy  = "Strategy"
	secTemplates = "Purchase templates"
)

var assetMeta = map[string]meta{
	"investment_expense":                 {Name: "Investment expense", Unit: "annual, share of book value", Help: "Charged each month on the assets' book value: 0.0010 is 10 basis points.", Section: secTrading},
	"defaults.rate":                      {Name: "Default rate", Unit: "annual", Help: "The annual default rate applied to bonds without a rating's own rate.", Section: secBonds},
	"defaults.method":                    {Name: "Default method", Kind: kindChoice, Options: assetDefaultMethods, Choices: assetDefaultMethodChoices, Help: assetDefaultMethodHelp, Section: secBonds},
	"defaults.by_rating":                 {Name: "Default rate by rating", Unit: "annual", Help: "Default rates by rating, replacing the default rate for bonds with that rating.", Section: secBonds},
	"defaults.scalar_by_projection_year": {Name: "Default multiplier by projection year", First: 1.0, Help: "Multiplies every annual default rate in each projection year; the last value repeats. For example 1, 1, 2.5, 2.5, 1 for a recession. Blank: 1 in every year.", Section: secBonds},
	"spreads.table":                      {Name: "Spread table", Kind: kindPath, Table: tableSpread, Help: "Spreads by rating and years to maturity (CSV: rating, years_to_maturity, value; read between rows in a straight line, the nearest row before the first and past the last), for new purchases and market values. With VM-20 spreads: NAIC Tables F and G for the close (CSV: rating, wal_at_valuation, spread), blank meaning no spread table, so each template gives its own spread.", Section: secBonds},
	"spreads.long_term_table":            {Name: "Long-term spread table", Kind: kindPath, Table: tableSpread, Blank: "the spread table throughout", Help: "The spreads new money grades to, linearly by projection month, reached at Months to grade spreads; the same file format as the spread table. A bond's own spread stays fixed. With VM-20 spreads: NAIC Tables H and I for the close, reached in yearly steps by projection year four.", Section: secBonds},
	"spreads.grade_months":               {Name: "Months to grade spreads", Unit: "months", Help: "With a long-term spread table: the projection month from which the long-term spreads apply. Not read with VM-20 spreads.", Section: secBonds},
	"spreads.method":                     {Name: "Spread method", Kind: kindChoice, Options: []string{assets.SpreadsVM20}, Choices: spreadMethodChoices, Help: spreadMethodHelp, Section: secBonds},
	"spreads.pbr_rating_table":           {Name: "PBR credit rating table", Kind: kindPath, Help: "VM-20 Table K, which turns a bond's rating into its PBR credit rating (CSV: scale, rating, pbr_rating). With VM-20 spreads only. Blank: the shipped Table K (tables/USA_Assets/vm20_table_k.csv).", Section: secBonds},
	"spreads.rating_columns":             {Name: "Spread rating reading", Kind: kindPath, Help: "Which row of the spread tables each PBR credit rating reads (CSV: rating, column; ratings PBR1 to PBR21). With VM-20 spreads only. Blank: each reads the row of its own name.", Section: secBonds},
	"templates":                          {Name: "What it buys", Help: "The bonds the strategy buys, each a term, coupons a year, rating and spread.", Section: secTemplates},
	"templates[].name":                   {Name: "Name", Prefill: true},
	"templates[].term_years":             {Name: "Term", Unit: "years"},
	"templates[].frequency":              {Name: "Coupons a year", Kind: kindChoice, Options: []string{"1", "2", "4", "12"}},
	"templates[].rating":                 {Name: "Rating"},
	"templates[].spread":                 {Name: "Spread", Unit: "annual, over the curve", Help: "Blank: from the spread table, by its rating and years to maturity."},
	"templates[].asset_class":            {Name: "Sector", Kind: kindChoice, Options: assets.AssetClasses, Help: "A label the asset outputs report by. No calculation depends on it."},
	"templates[].sba_category":           {Name: "SBA category", Kind: kindChoice, Options: sbaPurchaseCategoryOptions(), Choices: sbaCategoryChoices(), Help: "Your explicit SBA category for new purchases. Blank: not categorized; never inferred from the rating or sector."},
	"templates[].floating.index":         {Name: "Floating on tenor", Help: "A floater: the tenor of the interest rate scenarios its coupon resets to."},
	"strategy":                           {Name: "Investment strategy", Help: "What the portfolio buys and sells with its cash. Strategies are set up on Assets › Reinvestment strategies.", Section: secStrategy},
	"cash.rate":                          {Name: "Cash rate", Kind: kindRateSource, Help: "The rate cash earns.", Section: secCash},
	"cash.borrowing_rate":                {Name: "Borrowing rate", Kind: kindRateSource, Help: "The rate negative cash pays.", Section: secCash},
	"cash.minimum":                       {Name: "Minimum cash", Help: "Cash kept uninvested, as an amount.", Section: secCash},
	"cash.minimum_pct":                   {Name: "Minimum cash share", Unit: "share of assets", Section: secCash},
	"cash.maximum_pct":                   {Name: "Maximum cash share", Unit: "share of assets", Section: secCash},
	"cash.borrowing_limit_pct":           {Name: "Borrowing limit", Unit: "share of assets", Help: "The most borrowed when the strategy borrows on a shortfall, as a share of total assets.", Section: secCash},
	"transaction_costs_bps":              {Name: "Trading costs", Unit: "basis points of par traded", Section: secTrading},
	"realized_gains":                     {Name: "Realized gains", Kind: kindChoice, Options: []string{assets.GainsImmediate}, Choices: gainsChoices, Help: "When a sale's gain or loss is recognized.", Section: secTrading},

	// defaults under nominal_by_year (EB1b, assets/defaultcosts.go)
	"defaults.expected_loss_table":      {Name: "Expected loss table", Kind: kindPath, Help: "The expected loss from defaults by rating and projection year (CSV). Columns rating, rate (decimals) and an index: projection_year (a row applies until the next year's, the last for every later year) or wal_at_valuation (the holding's weighted average life at the valuation date, or at purchase for one bought later, kept for the whole projection: the row's rate applies in every year). With Nominal write-off from cost tables only. Blank: no expected loss.", Section: secBonds},
	"defaults.expected_loss_annualized": {Name: "Expected loss table is annualized", Help: "Yes: each year's value is an average annual rate over the years to that one (the BMA's tables), turned into the year's own rate. No: each value is the year's rate as given. A table by wal_at_valuation is never annualized. With Nominal write-off from cost tables only. Blank: yes (a table by wal_at_valuation: no).", Section: secBonds},
	"defaults.downgrade_table":          {Name: "Downgrade cost table", Kind: kindPath, Help: "The cost of downgrade by rating and projection year (CSV), added to the expected loss after the downgrade share. Columns rating, rate (decimals) and an index: projection_year (a row applies until the next year's, the last for every later year) or wal_at_valuation (the holding's weighted average life at the valuation date, or at purchase for one bought later, kept for the whole projection: the row's rate applies in every year). With Nominal write-off from cost tables only. Blank: no downgrade cost.", Section: secBonds},
	"defaults.downgrade_annualized":     {Name: "Downgrade cost table is annualized", Help: "Yes: each year's value is an average annual rate over the years to that one (the BMA's tables), turned into the year's own rate. No: each value is the year's rate as given. A table by wal_at_valuation is never annualized. With Nominal write-off from cost tables only. Blank: yes (a table by wal_at_valuation: no).", Section: secBonds},
	"defaults.downgrade_share":          {Name: "Downgrade share", Unit: "share", Help: "Multiplies the downgrade cost table only, each rate then rounded to a whole basis point (halves up); the expected loss is never scaled. With Nominal write-off from cost tables only. Blank: 1.", Section: secBonds},
	"defaults.rating_columns":           {Name: "Rating reading", Kind: kindPath, Help: "Which row of the cost tables each rating reads (CSV: rating, column), over the letter, NAIC and commercial mortgage scales and the blank rating. Under VM-20 default cost factors the ratings are the PBR credit ratings, PBR1 to PBR21. A rating with no row here reads the row of its own name. With Nominal write-off from cost tables or VM-20 default cost factors. Blank: every rating reads its own row.", Section: secBonds},
	"defaults.pbr_rating_table":         {Name: "PBR credit rating table", Kind: kindPath, Help: "VM-20 Table K: the agencies' ratings and the NAIC designations as PBR credit ratings 1 to 21 (CSV: scale, rating, pbr_rating). With VM-20 default cost factors only. Blank: the shipped Table K (tables/USA_Assets/vm20_table_k.csv).", Section: secBonds},
	"defaults.baseline_table":           {Name: "Baseline default cost table", Kind: kindPath, Table: tableCostWAL, Help: "NAIC Table A for the close: the baseline annual default costs by PBR credit rating and weighted average life (CSV: rating, wal_at_valuation, rate; decimals). A rating reads the row PBR1 to PBR21, or the row the rating reading names. With VM-20 default cost factors only. Blank: no baseline default cost (the run says so).", Section: secBonds},
	"defaults.current_spread_table":     {Name: "Current benchmark spread table", Kind: kindPath, Table: tableSpreadWAL, Help: "NAIC Tables F and G for the close: the current market benchmark spreads by PBR credit rating and weighted average life (CSV: rating, wal_at_valuation, spread; decimals), read by the spread related factor and the maximum net spread adjustment. With VM-20 default cost factors only. Blank: no current spreads, so both are read at 0 (the run says so).", Section: secBonds},
	"defaults.long_term_spread_table":   {Name: "Long-term benchmark spread table", Kind: kindPath, Table: tableSpreadWAL, Help: "NAIC Tables H and I for the close: the long-term benchmark spreads by PBR credit rating and weighted average life (CSV: rating, wal_at_valuation, spread; decimals), read by the spread related factor. With VM-20 default cost factors only. Blank: no long-term spreads, read at 0 (the run says so).", Section: secBonds},
	"defaults.replaces_holding_rates":   {Name: "Tables replace holdings' own rates", Help: "Yes: every holding reads the cost tables, a holding's own default rate set aside (the run says how many). No: a holding's own default rate wins. With Nominal write-off from cost tables only. Blank: no.", Section: secBonds},
}

// The asset overlay's sections (VB01_2h): the overlay's own keys, then the
// asset keys it replaces.
const secOverlay = "Overlay"

var overlaySections = []string{secOverlay, secBonds, secCash, secTrading, secStrategy, secTemplates}

// overlayMeta: an asset overlay's own keys, and the asset file's keys it
// replaces (under replace:) or sets one by one (cash:), named and helped as
// the asset file's.
var overlayMeta = func() map[string]meta {
	m := map[string]meta{
		"asset_overlay":            {Name: "Overlay name", Kind: kindText, Section: secOverlay, Help: "The name a regime plan's run step gives as asset_overlay."},
		"label":                    {Name: "Label", Kind: kindText, Section: secOverlay, Help: "What the overlay is, in words. The values are yours: a package's overlay ships without prescribed numbers."},
		"reinvest_as":              {Name: "Reinvestment mix", Section: secStrategy, Help: "A reinvestment another set of asset rules is run under instead of its own strategy, at that strategy's weighted average life (VM-20 7.E.1.g's alternative investment strategy is one).", Blank: "None: these rules carry no mix."},
		"reinvest_as.label":        {Name: "Mix label", Kind: kindText, Section: secStrategy, Help: "What the mix is, in words.", Blank: "The alternative reinvestment."},
		"reinvest_as.frequency":    {Name: "Coupons a year", Section: secStrategy, Help: "The mix's bonds' coupons a year; the term is the company strategy's weighted average life in whole coupon periods.", Blank: "2."},
		"reinvest_as.mix":          {Name: "Mix", Section: secStrategy, Help: "Each bond of the mix: a name, its rating and its weight (the weights sum to 1).", Blank: "None."},
		"reinvest_as.mix[].name":   {Name: "Name", Kind: kindText, Section: secStrategy, Help: "The bond's template name.", Blank: "None: the row is left out."},
		"reinvest_as.mix[].rating": {Name: "Rating", Kind: kindText, Section: secStrategy, Help: "Its rating, in the holdings' rating scheme.", Blank: "None: the row is left out."},
		"reinvest_as.mix[].weight": {Name: "Weight", Section: secStrategy, Help: "Its share of the purchases.", Blank: "0."},
		"forbid":                   {Name: "Refuse", Section: secOverlay, Help: "Checks on the segment's strategy once overlaid, never a change: borrowing (shortfall: borrow, unless the borrowing limit is 0), external_sales (a sale of an external, vendor-projected asset; bonds may be sold); not_eligible_purchases (a purchase of an asset marked not eligible is not made, and its amount stays in cash, with one note)."},
	}
	for k, v := range assetMeta {
		top := strings.SplitN(strings.SplitN(k, ".", 2)[0], "[", 2)[0]
		v.Prefill = false
		switch {
		case top == "cash":
			m[k] = v
		case slices.Contains(assets.OverlayReplaceable, top):
			m["replace."+k] = v
		}
	}
	// The asset rules' cost tables are the valuation's (VP2c): read by
	// rating and projection year, a cost table's shape. The asset file's
	// own rows (which may also read a table by WAL) declare none.
	for _, k := range []string{"replace.defaults.expected_loss_table", "replace.defaults.downgrade_table"} {
		v := m[k]
		v.Table = tableCost
		m[k] = v
	}
	return m
}()

var sensitivityMeta = map[string]meta{
	"sensitivities":                  {Name: "Sensitivities", Help: "Each sensitivity reruns the model with some products (and the financial statements) on other assumptions."},
	"sensitivities[].name":           {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -; not already used."},
	"sensitivities[].lines":          {Name: "Products changed", Kind: kindPairs, Help: "For each product it changes, the assumptions to use: a file based on the product's own."},
	"sensitivities[].financials":     {Name: "Financial statements", Kind: kindPath, Help: "Other financial statement assumptions. Blank: the projection's."},
	"sensitivities[].all_lines":      {Name: "Every product", Kind: kindPath, Help: "One file of assumptions over every product's own. A product's own file under Products changed wins; a value a product does not take is left out for it. Blank: none."},
	"sensitivities[].portfolios":     {Name: "Portfolios changed", Kind: kindPairs, Help: "For each asset portfolio it changes, a portfolio assumptions file based on the portfolio's own."},
	"sensitivities[].all_portfolios": {Name: "Every portfolio", Kind: kindPath, Help: "One file of assumptions over those of every portfolio the projection selects. A portfolio's own file under Portfolios changed wins. Blank: none."},
	"sensitivities[].strategy":       {Name: "Strategy", Kind: kindText, Help: "Another reinvestment strategy: one of the model's, none, or a strategy file. Blank: the projection's."},
}

// financialsSections: the statement settings (statementsSection) are drawn
// on Projections › Settings, the investment income on the financials
// document's page (#/doc/financials/).
var financialsSections = []string{"Investment income", statementsSection, advanced}

const statementsSection = "Statements"

var financialsMeta = map[string]meta{
	"label.product":           {Name: "Label: product (old key)", Section: advanced, Help: "Older files labeled the statements here; it changes nothing."},
	"label.valuation_basis":   {Name: "Label: valuation basis (old key)", Section: advanced, Help: "Older files labeled the statements here; it changes nothing."},
	"label.regulatory_regime": {Name: "Label: regime (old key)", Section: advanced, Help: "Older files labeled the statements here; it changes nothing."},
	"investment_income":       {Name: "Investment income", Kind: kindChoice, Options: []string{financials.IncomeNIER, financials.IncomeAssetPortfolio}, Defaulted: true, Default: financials.IncomeNIER, Section: "Investment income", Choices: labeled(financials.IncomeNIER, "Fixed rate on reserves", financials.IncomeAssetPortfolio, "From the asset portfolios"), Help: "A fixed earned rate on the reserves, or the income the projection's asset portfolios earn."},
	"nier":                    {Name: "Net investment earned rate", Kind: kindNumber, Unit: "annual", Section: "Investment income", Help: "The rate assets backing the reserves earn, compounded monthly."},
	"nier_by_line":            {Name: "Earned rate by product", Kind: kindMap, Unit: "annual", Section: "Investment income", Help: "A product's own earned rate in place of the one above, by product name: new sales can earn their own. The company total earns the sum of its products' income."},
	"opening_assets.scale_to": {Name: "Scale opening assets", Kind: kindChoice, Options: assets.ScaleTargets, Choices: scaleChoices, Defaulted: true, Default: assets.ScaleNone, Section: "Investment income", Help: scaleHelp},
	"initial_surplus":         {Name: "Initial surplus", Kind: kindNumber, Section: statementsSection, Help: "Capital and surplus at the valuation date. A number per entity ({entity: amount}) is set in the file itself."},
	"tax.rate":                {Name: "Income tax rate", Unit: "of taxable income", Section: statementsSection, Help: "The tax rate on taxable income, as a decimal (0.21 is 21%). The tax is paid from the assets in the month it arises; a loss gets a credit at once. Blank: no tax."},
	"tax.tax_reserve_factor":  {Name: "Tax reserve", Unit: "share of the reserve", Section: statementsSection, Help: "The tax reserve as a share of the reserve; taxable income takes off its increase in place of the reserve's. US federal income tax uses 0.9281 (Internal Revenue Code section 807). Blank: the reserve itself."},
	"policy_loans":            {Name: "Policy loans in the statements", Kind: kindChoice, Options: financials.LoanTreatments, Defaulted: true, Default: financials.LoansLiabilityOffset, Section: statementsSection, Choices: labeled(financials.LoansLiabilityOffset, "Netted from the reserve", financials.LoansAsset, "Carried as an asset"), Help: "How the statements show policy loans."},
	"company_name":            {Name: "Company name", Kind: kindText, Section: statementsSection, Help: "Printed at the top of the statements workbook."},
	"statement_units":         {Name: "Statement units", Kind: kindChoice, Options: financials.StatementUnits, Defaulted: true, Default: financials.UnitsThousands, Section: statementsSection, Help: "The units the statements workbook shows amounts in; the cells hold the exact amounts."},
}

var projectionMeta = map[string]meta{
	"valuation_date":                                    {Name: "Valuation date", Kind: kindDate, Blank: "No valuation date", Help: "The last day of a month. Projection month 1 starts the next day."},
	"horizon_years":                                     {Name: "Projection horizon", Blank: "No horizon"},
	"time_step":                                         {Name: "Time step", Kind: kindChoice, Options: []string{"monthly"}, Section: advanced, Blank: "Monthly", Help: "Every projection is monthly."},
	"created_with":                                      {Name: "Created with", Kind: kindText, Section: advanced, Help: "The version of Actuarigo that created this model. Read only: it is never checked."},
	"cash_flow_timing":                                  {Name: "Cash flow timing", Defaulted: true, Default: 0.5, Unit: "share of the month", Help: "When in the month every cash flow is paid: 0 the start, 1 the end."},
	"scenarios.interest":                                {Name: "Interest rate scenarios", Kind: kindPath, Help: "The interest rate scenarios this projection's products and asset portfolios read."},
	"scenarios.index":                                   {Name: "Index scenarios", Kind: kindPath, Help: "The index scenarios this projection's indexed strategies read."},
	"scenarios.run":                                     {Name: "Scenarios to run", Kind: kindText, Help: "Which scenarios this projection runs: all, a number, or a list (1-3,7 is scenarios 1, 2, 3 and 7). Blank: scenario 1."},
	"lines_of_business":                                 {Name: "Products in this model", Blank: "No products", Help: "Each product is an in-force file projected on its own assumptions."},
	"lines_of_business[].name":                          {Name: "Name", Prefill: true},
	"lines_of_business[].product":                       {Name: "Product", Kind: kindChoice, Options: productIDs(), Choices: products, Prefill: true},
	"lines_of_business[].inforce":                       {Name: "In-force file", Kind: kindPath, AbsOutside: true},
	"lines_of_business[].allow_duplicate_ids":           {Name: "Allow repeated policy IDs", Help: "Opt a payout line into independent settlement benefit records. Valuations and scope filters require unique stream IDs."},
	"lines_of_business[].inforce_layout":                {Name: "In-force file format", Kind: kindPath},
	"lines_of_business[].assumptions":                   {Name: "Assumptions", Kind: kindPath},
	"lines_of_business[].reserve_method":                {Name: "Reserve method", Kind: kindChoice, Options: reserves.Methods(), Choices: reserveMethodChoices, Help: "The reserve a projection holds for this product. A valuation uses its own basis's methods whatever this says.", Blank: "No reserve."},
	"lines_of_business[].reserve_anchor":                {Name: "Scale the opening reserve to the ledger", Kind: kindChoice, Options: []string{"ledger"}, Choices: labeled("ledger", "To the ledger"), Help: "With the present value of cash flows: each group's reserve is scaled so its opening reserve is the ledger's.", Blank: "The opening reserve is not scaled."},
	"lines_of_business[].reserve_anchor_missing_groups": {Name: "A group the ledger lacks", Kind: kindChoice, Options: []string{"error", "unscaled"}, Choices: labeled("error", "Stop the run", "unscaled", "Leave it unscaled"), Help: "With the opening reserve scaled to the ledger: what to do for a group the ledger has no row for.", Blank: "Stop the run."},
	"lines_of_business[].statutory_basis":               {Name: "Legacy US statutory settings file", Kind: kindPath, Help: "The legacy US statutory reserve's settings: issue-year bands, tables, rates and method options. A projection reads it when the reserve method is Legacy US statutory; a US statutory valuation reads it whatever the reserve method is.", Blank: "None: no legacy US statutory reserve."},
	"lines_of_business[].nonforfeiture":                 {Name: "Nonforfeiture basis", Kind: kindPath, Help: "Blank: the projection's."},
	"lines_of_business[].ledger":                        {Name: "Ledger", Kind: kindPath, Help: "The product's ledger CSV, for reconciliation or anchoring."},
	"lines_of_business[].fund_by_deposit_year":          {Name: "Fund by deposit year", Kind: kindPath, Help: "A deferred annuity's fund split by the calendar year its money came in: one row per policy and year, with the policy number, the year and that year's share of the fund. The US statutory change-in-fund basis values each share on its own year's rates. Blank: each policy's whole fund is from its issue year."},
	"lines_of_business[].reinsurance":                   {Name: "Reinsurance", Kind: kindPath, Help: "The treaties file, or a list of treaty files (a shared deal and the product's own), applied in list order. Blank: not reinsured."},
	"lines_of_business[].new_business":                  {Name: "New business plan", Kind: kindPath, Help: "A sales plan: the product projects its future sales. On a product with an in-force file it is the old form, run as <name>_nb."},
	"lines_of_business[].new_sales_of":                  {Name: "New sales of", Help: "The in-force product these are the new sales of: this product takes its product type, file format, bases and treaties, and its assumptions unless it names its own."},
	"lines_of_business[].tags":                          {Name: "Tags", Help: "Labels to select by (a treaty, a legal entity): letters, digits, _ and -. They change no number."},
	"lines_of_business[].keep_records":                  {Name: "Rows used", Help: "Rules on which rows of the in-force file the product uses, in order; a row a rule leaves out is not projected. Blank: every row."},
	"lines_of_business[].keep_records[].field":          {Name: "Field", Prefill: true, Help: "A field the file format maps, or an attribute it declares."},
	"lines_of_business[].keep_records[].in":             {Name: "Keep these values", Help: "The values kept, as the file format reads them; a blank cell is \"\"."},
	"lines_of_business[].keep_records[].not_in":         {Name: "Leave out these values", Help: "The values left out; every other value is kept."},
	"lines_of_business[].keep_records[].left_out":       {Name: "Values left out", Help: "With Keep these values: the other values seen and decided as left out. A value in neither stops the run."},
	"lines_of_business[].keep_records[].above":          {Name: "Keep above"},
	"lines_of_business[].keep_records[].at_least":       {Name: "Keep at least"},
	"lines_of_business[].keep_records[].below":          {Name: "Keep below"},
	"lines_of_business[].keep_records[].at_most":        {Name: "Keep at most"},
	"lines_of_business[].keep_records[].between":        {Name: "Keep between", Help: "Low and high, both kept."},
	"lines_of_business[].keep_records[].blank":          {Name: "Keep blanks", Help: "Yes keeps blank cells only; No keeps the others."},
	"asset_portfolios":                                  {Name: "Asset portfolios", Help: "Each portfolio is its holdings files, its external assets' cash flow files and its assumptions file; a projection selects some into one pool."},
	"asset_portfolios[].name":                           {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -; not a sector, reinvestment or total."},
	"asset_portfolios[].tags":                           {Name: "Tags", Help: "Labels to select by (a treaty, a legal entity)."},
	"asset_portfolios[].classes":                        {Name: "Classes", Help: "Each a holdings file of one type, with its name, its format, its own assumptions file and the files read beside it."},
	"asset_portfolios[].classes[].name":                 {Name: "Name", Prefill: true, Help: "Any name on one line, spaces included; unique in the model, in any case. Blank: the holdings file's name."},
	"asset_portfolios[].classes[].type":                 {Name: "Type", Help: "bonds, cml (commercial mortgage loans), cmbs, clo, abs, schedule_ba (Schedule BA debt), external (external cash flows) or structured (CMBS, CLO and ABS rows in one file). Blank: read from the file format."},
	"asset_portfolios[].classes[].file":                 {Name: "Holdings file", Kind: kindPath, AbsOutside: true},
	"asset_portfolios[].classes[].layout":               {Name: "File format", Kind: kindPath},
	"asset_portfolios[].classes[].assumptions":          {Name: "Assumptions", Kind: kindPath, Help: "The class's assumptions file: investment expense, default rates, calls, prepayment, extension. Blank: every one blank."},
	"asset_portfolios[].classes[].companions":           {Name: "Files read beside it", Help: "A bond class's principal schedule and call schedule files, a mortgage class's penalty files, each a file and its file format."},
	"asset_portfolios[].classes[].companions[].file":    {Name: "File", Kind: kindPath, AbsOutside: true},
	"asset_portfolios[].classes[].companions[].layout":  {Name: "File format", Kind: kindPath},
	"asset_portfolios[].classes[].cashflows":            {Name: "Cash flow files", Help: "An external class's cash flows, each a file and its file format."},
	"asset_portfolios[].classes[].cashflows[].file":     {Name: "File", Kind: kindPath, AbsOutside: true},
	"asset_portfolios[].classes[].cashflows[].layout":   {Name: "File format", Kind: kindPath},
	"asset_portfolios[].assumptions":                    {Name: "Assumptions", Kind: kindPath, Help: "The portfolio assumptions file: the rating scheme, the default method and sale priority."},
	"asset_strategies":                                  {Name: "Reinvestment strategies", Help: "Each a strategy file; a projection chooses one, or none."},
	"asset_strategies[].name":                           {Name: "Name", Prefill: true},
	"asset_strategies[].file":                           {Name: "File", Kind: kindPath},
	"structure.entities":                                {Name: "Entities file", Kind: kindPath},
	"structure.blocks":                                  {Name: "Blocks file", Kind: kindPath},
	"structure.segments":                                {Name: "Segments file", Kind: kindPath},
}

// entitiesMeta, blocksMeta and segmentsMeta: the structure files
// (projection/structure.go). No page draws them yet.
var entitiesMeta = map[string]meta{
	"entities":                {Name: "Entities", Help: "The legal entities of the model."},
	"entities[].name":         {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -."},
	"entities[].label":        {Name: "Label", Help: "Free text for the pages. Blank: the name."},
	"entities[].year_end":     {Name: "Fiscal year end", Kind: kindText, Defaulted: true, Default: "12-31", Help: "Month and day, MM-DD (02-29 is not allowed)."},
	"entities[].currency":     {Name: "Currency", Help: "A label only: nothing is converted."},
	"entities[].jurisdiction": {Name: "Jurisdiction", Help: "A label only: it changes no calculation."},
	"group":                   {Name: "Group", Help: "The group every entity of the model consolidates into. Blank: no group name; the entities still consolidate."},
	"group.name":              {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -; not the name of an entity, block or segment."},
	"group.label":             {Name: "Label", Help: "Free text for the pages. Blank: the name."},
}

var blocksMeta = map[string]meta{
	"blocks":               {Name: "Blocks", Help: "Sets of products whose assets are managed together (pooled) or on their own (standalone)."},
	"blocks[].name":        {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -."},
	"blocks[].entity":      {Name: "Entity", Help: "Blank: the model's one entity."},
	"blocks[].fungibility": {Name: "Fungibility", Kind: kindChoice, Options: []string{"standalone", "pooled"}, Prefill: true, Help: "Standalone: the block's assets are its own (a trust, a funds-withheld account). Pooled: shared with the entity's other pooled blocks."},
	"blocks[].segment":     {Name: "Segment", Help: "The segment of the same entity that holds the block's assets."},
	"blocks[].strategy":    {Name: "Reinvestment strategy", Help: "One of the model's reinvestment strategies."},
	"blocks[].lines":       {Name: "Products", Kind: kindTextList, Help: "The products in the block; a product is in exactly one block."},
}

var segmentsMeta = map[string]meta{
	"segments":                {Name: "Segments", Help: "Sets of asset portfolios, each in one entity."},
	"segments[].name":         {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -."},
	"segments[].entity":       {Name: "Entity", Help: "Blank: the model's one entity."},
	"segments[].portfolios":   {Name: "Asset portfolios", Kind: kindTextList, Prefill: true, Help: "Whole portfolios of the model."},
	"segments[].where":        {Name: "Only holdings where", Kind: kindYAML, Help: "Limits the segment to holdings whose column equals the value, such as {segment: tr07}."},
	"segments[].opening_cash": {Name: "Opening cash", Defaulted: true, Default: 0, Help: "Cash held in the account at the valuation date. Read only for a segment of a standalone block."},
}

// planMeta: a line's sales plan (sales_<line>.yaml), drawn on its product
// page's Sales card and the new-sales steps (pages/newsales.js).
var planMeta = map[string]meta{
	"cells":                       {Name: "Kinds of policy sold", Kind: kindPath, Help: "A CSV of the kinds of policy sold, one row each with its share (weight). Give this or the mix."},
	"mix":                         {Name: "Mix", Help: "The kinds of policy sold, built from parts: what every policy shares, independent splits crossed together, and exceptions. Give this or the cells file."},
	"mix.every_policy":            {Name: "Every policy", Kind: kindYAML, Help: "The fields every policy sold shares, each with one value."},
	"mix.splits":                  {Name: "Splits", Kind: kindYAML, Help: "Each split's values and their shares, which add to 100%; the splits are crossed into one kind of policy per combination."},
	"mix.only":                    {Name: "Exceptions", Kind: kindYAML, Help: "When a kind of policy matches when, the named split keeps only the values listed; the matching kinds keep their share."},
	"cells_layout":                {Name: "Cells file format", Kind: kindPath, Help: "The format the cells file is in; builtin:standard reads columns named as the in-force fields. Blank: the product's in-force file format."},
	"issues":                      {Name: "Sales", Help: "The periods of sales, each from a month to a month, per month or per year."},
	"issues[].from":               {Name: "From", Kind: kindText, Prefill: true, Help: "YYYY-MM."},
	"issues[].to":                 {Name: "To", Kind: kindText, Prefill: true, Help: "YYYY-MM."},
	"issues[].policies_per_month": {Name: "Per month", Help: "The amount sold each month, in the plan's unit."},
	"issues[].policies_per_year":  {Name: "Per year", Help: "The amount sold each year, in the plan's unit, spread through the year by the seasonality."},
	"issues[].growth_per_year":    {Name: "Growth a year", Unit: "rate", Help: "Applied each full year from the period's from."},
	"seasonality":                 {Name: "Through each year", Help: "12 shares, January first, adding to 1. Blank: evenly."},
	"issue_day":                   {Name: "Issue day", Kind: kindChoice, Options: []string{"first"}, Defaulted: true, Default: "first"},
	"size":                        {Name: "Amounts are in", Kind: kindChoice, Options: []string{"policies", "annual_premium", "face"}, Defaulted: true, Default: "policies"},
}

// marketMeta: a market data snapshot (market/<date>.yaml), edited in the
// generic document editor only (no page yet).
var marketMeta = map[string]meta{
	"valuation_date":                               {Name: "Valuation date", Kind: kindDate, Help: "The last day of a month."},
	"curves":                                       {Name: "Curves", Help: "Named curves, each a term structure at the valuation date."},
	"curves[].name":                                {Name: "Name", Kind: kindText, Prefill: true, Help: "What the curve is called; unique in the file."},
	"curves[].source":                              {Name: "Source", Kind: kindText, Help: "Who published it (a free label)."},
	"curves[].published":                           {Name: "Published", Kind: kindDate, Help: "The publication date."},
	"curves[].values":                              {Name: "Rates by tenor", Kind: kindYAML, Help: "Tenor: rate, for example 10y: 0.039. Give this or a file."},
	"curves[].file":                                {Name: "Rates file", Kind: kindPath, Help: "A CSV of tenor,rate. Give this or the rates by tenor."},
	"curves[].rates.type":                          {Name: "Quoted as", Kind: kindChoice, Options: []string{"spot", "par"}, Defaulted: true, Default: "spot"},
	"curves[].rates.compounding":                   {Name: "Compounding", Kind: kindChoice, Options: []string{"annual", "semiannual", "continuous"}, Defaulted: true, Default: "annual"},
	"curves[].extrapolation.method":                {Name: "Extrapolation method", Kind: kindChoice, Options: []string{"smith_wilson", "flat_forward"}, Help: "How the curve continues past its last liquid point. Blank: flat beyond the last tenor."},
	"curves[].extrapolation.last_liquid_point":     {Name: "Last liquid point", Kind: kindText, Help: "A tenor of the curve, for example 20y."},
	"curves[].extrapolation.ultimate_forward_rate": {Name: "Ultimate forward rate", Help: "Smith-Wilson: the annual rate the forward converges to. No default."},
	"curves[].extrapolation.convergence_point":     {Name: "Convergence point", Kind: kindText, Help: "Smith-Wilson: the tenor where the forward is within the tolerance of the ultimate forward rate, for example 60y."},
	"curves[].extrapolation.convergence_tolerance": {Name: "Convergence tolerance", Help: "Smith-Wilson: for example 0.0001."},
	"parameters":                                   {Name: "Parameters", Help: "Published scalars, such as a volatility adjustment."},
	"parameters[].name":                            {Name: "Name", Kind: kindText, Prefill: true, Help: "Unique in the file."},
	"parameters[].value":                           {Name: "Value", Prefill: true},
	"parameters[].unit":                            {Name: "Unit", Kind: kindChoice, Options: []string{"rate", "ratio", "amount", "years"}, Help: "Shown beside the value; changes nothing."},
	"parameters[].source":                          {Name: "Source", Kind: kindText, Help: "Who published it."},
	"shocks":                                       {Name: "Shocks", Kind: kindYAML, Help: "Prescribed shocks to generate off a curve: name, base (a curve here), kind (parallel, by_tenor or twist), the kind's own keys and an optional floor. On a curve that extrapolates, shocks apply before extrapolation."},
	"shock_sets":                                   {Name: "Shock sets", Kind: kindYAML, Help: "Named groups of scenarios a plan refers to as <market step>.<set>. Each is curve (a curve here) and either shocks (shocks here on that curve, each held level; base: false leaves out the held-level curve as scenario 1) or deterministic (ny7, bma_sba or your own definition file: a graded set run from the curve; ny7 and bma_sba include built-in definitions. To override either one, set definition to your own file), or goes: {file, set, start_date}, a published GOES file of the stochastic set, the 16 exclusion-test scenarios or scenario 12, which starts on its own curve (no curve) and on the eight-digit date in its name (20261031), a start_date overriding it; with neither date, a plan naming it reports it as not built. vm20_stochastic, vm20_exclusion and vm20_deterministic are kept for those three GOES sets: named alone, each is its set with no file yet. A GOES set's blank set is the stochastic set (a kept name's own kind); a blank file is a set with no file behind it, which a plan naming it reports as not built."},
}

// runMeta: the keys under Advanced are drawn under Advanced on their
// Projections page (Settings or Run, menus.go's Shows).
var runMeta = map[string]meta{
	"projection":        {Name: "Model", Kind: kindPath, Section: advanced, Help: "The model file this projection runs: its products, portfolios and strategies."},
	"nonforfeiture":     {Name: "Nonforfeiture basis", Kind: kindPath, Help: "For products that set none of their own."},
	"financials":        {Name: "Financial statements", Kind: kindPath, Help: "None: no statements."},
	"out":               {Name: "Output folder", Kind: kindPath},
	"entities":          {Name: "Entities to run", Help: "Every product and portfolio in these entities, as Structure maps them when the projection runs, with the products and portfolios chosen below."},
	"blocks":            {Name: "Blocks to run", Help: "Every product and portfolio in these blocks, as Structure maps them when the projection runs, with the products and portfolios chosen below."},
	"lines":             {Name: "Products to run", Help: "Blank: every product."},
	"portfolios":        {Name: "Asset portfolios", Help: "The model's asset portfolios pooled. Blank: every complete one."},
	"strategy":          {Name: "Reinvestment strategy", Kind: kindText, Help: "One of the model's strategies. Blank: none."},
	"scenarios":         {Name: "Scenarios", Help: "Which scenarios this projection runs. Blank: the model's list.", Section: advanced},
	"sensitivities":     {Name: "Sensitivities file", Kind: kindPath, Section: advanced},
	"sensitivities_run": {Name: "Sensitivities to run", Help: "Blank: every sensitivity of the file."},
	"detail":            {Name: "Detail for policies", Section: advanced, Help: "The policies whose month-by-month detail is written: their IDs, separated by commas, or all. Blank: none."},
	"policy_summary":    {Name: "Policy summary", Section: advanced},
	"seriatim":          {Name: "Seriatim", Section: advanced, Help: "Project every record on its own, with no grouping."},
	"workers":           {Name: "Workers", Section: advanced, Help: "How many batches of policies are projected at once: 0 is one per processor core."},
	"load_report":       {Name: "Load report", Section: advanced, Defaulted: true, Default: true},
	"reject_rows":       {Name: "Skip bad records", Section: advanced, Help: "Yes: a record that does not load is skipped and listed in the rejected records file. No: the run stops at it."},
	"store":             {Name: "Result store", Kind: kindPath, Section: advanced, Help: "The folder where each product's results are kept and reused while its inputs are unchanged. Blank: the store the model's reporting setup names (its store:), or, without one, the store folder beside the model file."},
}

// The generator config's sections, in page order: a generator's own
// section is shown only while the generator is chosen (each key's
// DependsOn).
const (
	secGenerator = "Generator"
	secCurve     = "Starting curve"
	secAIRG      = "AIRG"
	secDetSet    = "Deterministic set"
	secForward   = "Forward curve"
	secOutput    = "Output files"
)

var generatorSections = []string{secGenerator, secCurve, secAIRG, secDetSet, secForward, secOutput, advanced}

// airgStatus is the status line the AIRG's description carries.
const airgStatus = "The NAIC retired the AIRG for statutory reserves and capital on 1 January 2026 (GOES replaced it, with phase-ins): it is not the current prescribed generator. It stays a fully specified public generator for projections, pricing, sensitivities and cash flow testing-style work. GOES scenarios can be imported, not generated."

// generatorLabels are the generators in plain words.
var generatorLabels = map[string]string{
	"airg":          "AIRG (Academy, stochastic)",
	"ny7":           "New York 7",
	"bma_sba":       "BMA SBA set",
	"forward":       "Forward curve",
	"deterministic": "Custom deterministic set",
	"goes_import":   "GOES file import (NAIC prescribed)",
}

// goesAssumedHelp is what is assumed of a GOES file's layout, as a
// sentence (generate.GOESUnchecked, declared once).
var goesAssumedHelp = strings.ToUpper(generate.GOESUnchecked[:1]) + generate.GOESUnchecked[1:] + "."

// goesSetChoices are the kinds of GOES file under their labels
// (scenarios.GOESSetLabels, which the scenarios' names use too).
func goesSetChoices() []productTypeInfo {
	var pairs []string
	for _, id := range generate.GOESSets {
		pairs = append(pairs, id, scenarios.GOESSetLabels[id])
	}
	return labeled(pairs...)
}

// generatorTypes are the generators as the dropdown names them.
func generatorTypes() []productTypeInfo {
	var out []productTypeInfo
	for _, n := range generate.Names() {
		out = append(out, productTypeInfo{ID: n, Label: generatorLabels[n], Description: generatorAbout(n)})
	}
	return out
}

// generatorAbout is a generator's one-line description, a sentence (its
// first letter a capital); the AIRG's carries its status.
func generatorAbout(n string) string {
	about := generate.About(n)
	if r, size := utf8.DecodeRuneInString(about); size > 0 {
		about = string(unicode.ToUpper(r)) + about[size:]
	}
	if n == "airg" {
		return about + ". " + airgStatus
	}
	if n == "bma_sba" {
		return about + ". A new set uses illustrative spot rates. " + yamlx.UnvettedNote
	}
	return about
}

// prescribedSets are the deterministic sets read from a definition the
// generator ships (definition: default).
var prescribedSets = []string{"ny7", "bma_sba"}

// offeredGenerators are the generators New generator… offers: not a
// prescribed set whose definition does not ship yet, which would fail at
// once (a file that names one still opens and runs on its own definition),
// and not goes_import, whose config the page's defaults (a starting curve
// and date) do not fit: a config's Generator choice offers it (US1a: the
// schema only, no page work).
func offeredGenerators() []string {
	var out []string
	for _, n := range generate.Names() {
		if n == "goes_import" {
			continue
		}
		if slices.Contains(prescribedSets, n) {
			if _, err := generate.LoadDefinition("embed:defs/"+n+".yaml", nil); errors.Is(err, fs.ErrNotExist) {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

func generatorMeta() map[string]meta {
	on := func(gens ...string) *dependsOn { return &dependsOn{Key: "generator", Values: gens} }
	det := on("ny7", "bma_sba", "deterministic")
	var generated []string // every generator but goes_import, which starts on its file's date and curve
	for _, n := range generate.Names() {
		if n != "goes_import" {
			generated = append(generated, n)
		}
	}
	curve := on(generated...)
	return map[string]meta{
		"generator": {Name: "Generator", Kind: kindChoice, Options: generate.Names(), Choices: generatorTypes(), Section: secGenerator,
			Help: "AIRG: the Academy's Interest Rate Generator, stochastic Treasury curves and nine funds. Forward curve: the starting curve rolled forward on its forwards, with parallel shifts. Custom deterministic set: shifts of the starting curve, from a definition file. GOES file import: the NAIC's prescribed scenarios read from the provider's published file, not generated."},
		"seed":           {Name: "Seed", Section: secGenerator, DependsOn: on("airg"), Help: "Any whole number. Scenario k depends only on the seed and k, so the first 10 of 10,000 scenarios are the 10 scenarios a run of 10 writes."},
		"scenarios":      {Name: "Scenarios", Kind: kindText, Section: secGenerator, DependsOn: on("airg", "goes_import"), Blank: "GOES file import: every scenario in the file", Help: "AIRG: how many, up to 10,000. GOES file import: which of the file's scenarios, such as 1-1000 or 1,5,9, written in the file's order."},
		"months":         {Name: "Months to generate", Unit: "months", Section: secGenerator, Blank: "GOES file import: every month in the file", Help: "Projection months written, 1 to 1,800; month 0, the valuation date, is written too. GOES file import: at most the file's months."},
		"valuation_date": {Name: "Valuation date", Kind: kindDate, Section: secGenerator, Blank: "GOES file import: the eight-digit date in the file's name (20261031); with none there, nothing is imported or written, and the page says so", Help: "The date of the starting curve. A mean reversion point from a history is worked out for it. GOES file import: the date the scenarios start on, typed here to override the date in the file's name."},
		"file":           {Name: "GOES file", Kind: kindPath, Section: secGenerator, DependsOn: on("goes_import"), Blank: "no file: nothing is imported or written, and the run says so", Help: "The published GOES scenario file, as downloaded. The scenarios start on the eight-digit date in its name (20261031) unless a valuation date is typed, and on the file's own curve: its Treasury Coupon columns, read as par yields. " + goesAssumedHelp},
		"set":            {Name: "Which set", Kind: kindChoice, Options: generate.GOESSets, Choices: goesSetChoices(), Section: secGenerator, DependsOn: on("goes_import"), Blank: "the stochastic set", Help: "What the file holds: the stochastic set, the 16 exclusion-test scenarios (numbered 1 to 16 as published), or scenario 12 alone (or scenario 12 of an exclusion-test file)."},
		"funds":          {Name: "Funds", Kind: kindYAML, Section: secGenerator, DependsOn: on("goes_import"), Help: "Index names for the file's funds: SP500: Large Cap writes the published fund Large Cap as the index SP500. Each is written as index levels from 1, its monthly total returns (the fund's Price plus its Income) compounded. A name with no fund after it reads the published fund of that name. Written only when an index file is named.", Blank: "every fund under its published name, each space an underscore (Large_Cap), when an index file is named"},

		"starting_curve.rates.type":        {Name: "Rate type", Kind: kindChoice, Options: []string{"spot", "par"}, Choices: labeled("spot", "Spot (zero-coupon)", "par", "Par yields"), Defaulted: true, Default: "spot", Section: secCurve, DependsOn: curve, Help: "What the starting curve's values are; the written files say the same. The AIRG takes a Treasury par curve."},
		"starting_curve.rates.compounding": {Name: "Compounding", Kind: kindChoice, Options: []string{"annual", "semiannual", "continuous"}, Defaulted: true, Default: "annual", Section: secCurve, DependsOn: curve, Help: "The values' compounding. Treasury (CMT) par yields are semiannual (bond-equivalent)."},
		"starting_curve.values":            {Name: "Rates by tenor", Section: secCurve, DependsOn: curve, Help: "The curve at the valuation date: a rate for each tenor (3m, 1y, 10y …). The output's tenors are these. The AIRG takes its ten: 3m 6m 1y 2y 3y 5y 7y 10y 20y 30y."},
		"starting_curve.file":              {Name: "Or a curve file", Kind: kindPath, Section: secCurve, DependsOn: curve, Help: "A CSV of tenor and rate, in place of the rates above."},

		"airg.parameters":                      {Name: "Parameters", Kind: kindPath, Section: secAIRG, DependsOn: on("airg"), Defaulted: true, Default: "default", Placeholder: "the published parameters", Help: "The Academy's published parameters (workbook 7.1.202506), built in, or a parameter file: a copy of them, changed. Blank: the published parameters."},
		"airg.mean_reversion_point.value":      {Name: "Mean reversion point", Unit: "annual", Section: secAIRG, DependsOn: on("airg"), Help: "The rate the 20-year Treasury yield reverts to. Give this or a history."},
		"airg.mean_reversion_point.history":    {Name: "Or from a 20-year history", Kind: kindPath, Section: secAIRG, DependsOn: on("airg"), Help: "A CSV of month-end 20-year Treasury yields, date and rate. The point is the NAIC blend at the December before the valuation year: a fifth of the 50-year median, three tenths of the 10-year average and half of the 3-year average, to the nearest 0.25%."},
		"airg.funds":                           {Name: "Funds written", Section: secAIRG, DependsOn: on("airg"), Help: "The funds written, each an index column: us_equity, international_equity, intermediate_risk_equity, aggressive_equity, money_market, us_itgovt, us_ltcorp, diversified_fixed, diversified_balanced. Blank: all nine."},
		"airg.subset":                          {Name: "Scenario subset", Section: advanced, DependsOn: on("airg"), Help: "Every scenario generated is written. A subset picked by significance is not available in Actuarigo."},
		"deterministic.definition":             {Name: "Definition", Section: secDetSet, DependsOn: det, Defaulted: true, Default: "default", Help: "The definition file: the set's shifts of the starting curve. Confirm the prescribed rules in force before using a set."},
		"deterministic.equity.indices":         {Name: "Equity indices", Section: secDetSet, DependsOn: det, Help: "Index names (SP500 is one) written with flat levels in every scenario, so FIA and IUL products can run the set. Blank: none."},
		"deterministic.equity.return_per_year": {Name: "Equity growth", Unit: "annual", Section: secDetSet, DependsOn: det, Help: "The indices grow at this annual rate, compounded monthly, in every scenario."},
		"forward.shifts":                       {Name: "Parallel shifts", Section: secForward, DependsOn: on("forward"), Help: "One scenario per shift, added to every forward rate: 0, 0.01, -0.01 is base, up 100 basis points and down 100."},
		"forward.floor":                        {Name: "Floor", Section: secForward, DependsOn: on("forward"), Help: "No rate below this, after the shift. Blank: no floor."},
		"forward.extrapolation":                {Name: "Beyond the longest tenor", Kind: kindChoice, Options: []string{"flat_forward"}, Choices: labeled("flat_forward", "Flat forward"), Defaulted: true, Default: "flat_forward", Section: advanced, DependsOn: on("forward"), Help: "Beyond the longest tenor, the last one-month forward rate holds."},

		"output.interest": {Name: "Interest rate scenarios", Kind: kindPath, Section: secOutput, Help: "The interest rate scenarios file written, its CSV next to it. Use in this projection names it in the projection's scenarios."},
		"output.index":    {Name: "Index scenarios", Kind: kindPath, Section: secOutput, Blank: "GOES file import: no index file is written, whatever Funds says, and the run says so", Help: "The index levels file written: the AIRG's funds, a GOES file's funds, or a deterministic set's equity indices."},
		"output.stats":    {Name: "Statistics", Kind: kindPath, Section: secOutput, DependsOn: on("airg"), Help: "Percentiles of the rates and fund wealth ratios at 1, 5, 10, 20 and 30 years, and the mean 20-year rate. Blank: not written."},
	}
}

// A portfolio assumptions file's sections (spec 19's portfolio page; AM5a's
// index, after Holdings, which is the page's own): how the holdings
// default, which are sold first and when bonds are called, how mortgage
// loans prepay and balloons extend, what they cost, the external assets'
// check.
const (
	secRatingsDefaults = "Ratings and defaults"
	secSalesCalls      = "Sales and calls"
	secPrepayExtension = "Prepayment and extension"
	secCosts           = "Expenses"
	secExternalAssets  = "External assets"
)

var portfolioSections = []string{secRatingsDefaults, secSalesCalls}

// classSections are an asset class assumptions file's sections (AC1): the
// per-holding keys that were the portfolio file's, in its sections.
var classSections = []string{secRatingsDefaults, secSalesCalls, secPrepayExtension, secCosts, secExternalAssets}

// holdingRulesHelp ends the help of a portfolio value that varies by
// holding; classRulesHelp a class's (kind and portfolio are constant
// within a class).
const (
	holdingRulesHelp = " One value, or vary it by kind, rating, sector, portfolio or an attribute the portfolio's holdings formats declare."
	classRulesHelp   = " One value, or vary it by rating, sector or an attribute the class's holdings format declares."
)

var portfolioMeta = map[string]meta{
	"ratings.scheme":  {Name: "Rating scheme", Kind: kindChoice, Options: []string{assets.RatingsLetters, assets.RatingsNAIC}, Choices: ratingChoices, Section: secRatingsDefaults, Help: "How the holdings' ratings are written. Every portfolio a projection selects uses the same scheme. Blank: the holdings carry no ratings."},
	"defaults.method": {Name: "Default method", Kind: kindChoice, Options: defaultMethods, Choices: defaultMethodChoices, Section: secRatingsDefaults, Help: defaultMethodHelp},
	"sale_priority": {Name: "Sale priority", Kind: kindVYAML, Section: secSalesCalls, Help: "Which holdings the strategy sells first: 1 is sold first, then 2, and so on; never is never sold. " +
		"The strategy's own rule orders the holdings within a tier. When one portfolio of a projection gives it, every one must, with a value for each holding, and external assets take never." + holdingRulesHelp + " Blank: every holding in one tier. No kind of holding has a priority of its own: to sell mortgage loans last, or never, give them a priority by kind (mortgage loans: 3, or never); to keep Schedule BA holdings, give them never by statement schedule."},
}

// classMeta are an asset class assumptions file's rows (AC1), moved from
// portfolioMeta with the same names, units and help.
var classMeta = map[string]meta{
	"investment_expense":                 {Name: "Investment expense", Unit: "annual, share of book value", Section: secCosts, Blank: "0: no investment expense", Help: "Charged each month on each holding's book value: 0.0010 is 10 basis points." + classRulesHelp},
	"defaults.rate":                      {Name: "Default rate", Unit: "annual", Section: secRatingsDefaults, Blank: "0: no defaults", Help: "The annual default rate of each holding without a default rate of its own in its file, net of recoveries." + classRulesHelp},
	"defaults.scalar_by_projection_year": {Name: "Default multiplier by projection year", First: 1.0, Blank: "1 in every year", Section: secRatingsDefaults, Help: "Multiplies this class's holdings' annual default rates in each projection year; the last value repeats. For example 1, 1, 2.5, 2.5, 1 for a recession. Blank: 1 in every year."},
	"calls.threshold":                    {Name: "Call threshold", Unit: "share of the call price", Section: secSalesCalls, Blank: "0.01", Placeholder: "default 0.01", Help: "Default 0.01: your assumption, standing in for the issuer's issuance costs and refinancing hurdle. A callable bond is called on a coupon date on or after its call date when it is worth more than its call price by this share: 0.01 calls it when its clean value (its remaining flows on the scenario curve plus its spread) is more than 1.01 × the call price × par." + classRulesHelp},
	"extension.trigger":                  {Name: "Balloon extension trigger", Unit: "rate gap", Section: secPrepayExtension, Feature: featureExtension, Blank: extensionOff, Help: "Mortgage holdings and CMBS tranches only. At a loan's balloon (a CMBS tranche's window end), a share of the balloon extends when the scenario rate at the refinance term, plus the loan's market spread, is above its note rate by at least this gap: for example 0.01. Your assumption, an example and not a default: extension is off unless trigger, share and months are all given for a loan." + classRulesHelp},
	"extension.share":                    {Name: "Balloon extension share", Unit: "share of the balloon", Section: secPrepayExtension, Feature: featureExtension, Blank: extensionOff, Help: "Mortgage holdings and CMBS tranches only. The share of the balloon that extends when the trigger is met, above 0 and at most 1: for example 0.5. The rest is paid at the balloon. The extended part keeps its note rate, amortization and payments, and pays off at the new date (a CMBS tranche's is paid in equal parts on its payment dates to the new date); it extends once only." + classRulesHelp},
	"extension.months":                   {Name: "Balloon extension months", Unit: "months", Section: secPrepayExtension, Feature: featureExtension, Blank: extensionOff, Help: "Mortgage holdings and CMBS tranches only. How long an extended balloon runs past its maturity, whole months above 0: for example 24." + classRulesHelp},
	"extension.refinance_term_years":     {Name: "Refinance term", Unit: "years", Section: secPrepayExtension, Feature: featureExtension, Blank: "the loan's original term; 10 years for a CMBS tranche", Help: "Mortgage holdings and CMBS tranches only. The term of the loan a borrower would refinance into, whose scenario rate the extension trigger reads, in whole years. Blank: the loan's original term (maturity less origination, to the nearest year, at least 1); for a CMBS tranche, 10." + classRulesHelp},
	"prepayment.cpr": {Name: "Mortgage prepayment rate (CPR)", Unit: "a year", Kind: kindVVector, Section: secPrepayExtension, Blank: "0: held to maturity", Help: "The annual rate at which mortgage loans prepay, on their payment dates after any lockout: one value, or a list by loan year from origination (0, 0.02, 0.05 …), the last carrying forward. " +
		"Your assumption, at least 0 and below 1; it does not move with interest rates, and it is part of the expected schedule the book yield and market spread are solved on. A loan's prepayment penalty is investment income when received. Only mortgage loans prepay: a rule giving another holding a rate above 0 is an error." + classRulesHelp + " Blank: 0, every loan held to maturity."},
	"require_scenario_cashflows": {Name: "Cash flows for every scenario", Section: secExternalAssets, Help: "Yes: every external asset of this class must have cash flows for every scenario run. No: an asset with one set of cash flows uses it in every scenario."},
}

// extensionOff is a balloon extension key's blank meaning: extension is
// off unless trigger, share and months are all given.
const extensionOff = "no extension: off unless trigger, share and months are all given"

// stressMeta are a portfolio sensitivity file's rows: the portfolio's and
// the classes'.
func stressMeta() map[string]meta {
	out := map[string]meta{}
	for k, v := range portfolioMeta {
		out[k] = v
	}
	for k, v := range classMeta {
		out[k] = v
	}
	return out
}

// A strategy file's sections (spec 20b's strategy page): the kind, then
// the kind's own sections, drawn by the page itself (strategies.js); then,
// under Advanced, Read from a file (the page's), Trading, Spreads and
// Costs of what it buys (the form's). secStratYAML holds the keys the page
// does not show (hooks, and realized_gains, which has one value): they load
// from the file and show in the YAML view.
const (
	secStratKind   = "Kind"
	secBuys        = "What it buys"
	secBuckets     = "Target mix"
	secRebalance   = "Rebalancing"
	secStratCash   = "Cash"
	secShort       = "When cash runs short"
	secFromFile    = "Read from a file"
	secStratTrade  = "Trading"
	secSpreads     = "Spreads"
	secBoughtCosts = "Costs of what it buys"
	secStratYAML   = "YAML only"
)

var strategySections = []string{secStratKind, secBuys, secBuckets, secRebalance, secStratCash, secShort, secFromFile, secStratTrade, secSpreads, secBoughtCosts, secStratYAML}

// strategyFormSections are the sections the strategy page draws through the
// schema-driven form, under Advanced.
var strategyFormSections = []string{secStratTrade, secSpreads, secBoughtCosts}

// Which strategy kinds take a key: buys (invest-new-money and constant
// mix), mix (target mix only).
var (
	whenBuys = &dependsOn{Key: "kind", Values: []string{assets.StrategyNewMoney, assets.StrategyTargetMix}}
	whenMix  = &dependsOn{Key: "kind", Values: []string{assets.StrategyTargetMix}}
)

// saleRules are the shortfall rules that sell, in the page's order.
var saleRules = []string{assets.ShortfallSellProRata, assets.ShortfallSellShortest, assets.ShortfallSellLongest, assets.ShortfallSellLossesFirst, assets.ShortfallSellGainsFirst}

// A strategy's kinds and its ways to raise cash in words, the strategy
// page's (pages/strategies.js reads them here) and a sensitivity's.
var (
	strategyKindChoices = labeled(assets.StrategyNone, "Hold to maturity", assets.StrategyNewMoney, "Invest new money by weight", assets.StrategyTargetMix, "Rebalance to a target mix")
	saleRuleChoices     = labeled(assets.ShortfallSellProRata, "Sell a slice of everything", assets.ShortfallSellShortest, "Sell the shortest first",
		assets.ShortfallSellLongest, "Sell the longest first", assets.ShortfallSellLossesFirst, "Sell the biggest losses first", assets.ShortfallSellGainsFirst, "Sell the biggest gains first")
	shortfallChoices = append(slices.Clone(saleRuleChoices), labeled(assets.ShortfallBorrow, "Borrow")...)
	// sectorChoices are the sectors (assets.AssetClasses) in words.
	sectorChoices = labeled("treasury", "Treasury", "agency", "Agency", "municipal", "Municipal", "corporate", "Corporate", "private", "Private placement",
		"mbs", "MBS", "mortgage", "Mortgage", "cmbs", "CMBS", "clo", "CLO", "abs", "ABS", "private_credit", "Private credit", "other", "Other")
)

var strategyMeta = map[string]meta{
	"kind": {Name: "Kind of strategy", Kind: kindChoice, Options: []string{assets.StrategyNone, assets.StrategyNewMoney, assets.StrategyTargetMix}, Choices: strategyKindChoices, Section: secStratKind,
		Help: "Hold to maturity buys nothing; Invest new money by weight invests each month's spare cash by fixed shares, and what is already held does not count toward them; Rebalance to a target mix also sells and buys to keep the whole portfolio near target shares."},
	"templates":                              {Name: "What it buys", Section: secBuys, DependsOn: whenBuys, Help: "The bonds the strategy may buy, a row each, with the share of each month's spare cash that goes to each."},
	"templates[].name":                       {Name: "Name", Prefill: true, Help: "A name for the bond, used in the outputs."},
	"templates[].term_years":                 {Name: "Term", Unit: "years", Help: "Its term when bought."},
	"templates[].frequency":                  {Name: "Coupons a year", Kind: kindChoice, Options: []string{"1", "2", "4", "12"}, Help: "How many coupons it pays a year."},
	"templates[].rating":                     {Name: "Rating", Help: "Its credit rating when bought, which picks its spread from the spread table and its default rate."},
	"templates[].spread":                     {Name: "Spread", Unit: "annual, over the curve", Help: "The yield over the risk-free curve it is bought at. Blank: from the spread table, by its rating and years to maturity."},
	"templates[].asset_class":                {Name: "Sector", Kind: kindChoice, Options: assets.AssetClasses, Choices: sectorChoices, Help: "What kind of bond it is, reported by sector in the asset outputs."},
	"templates[].sba_category":               {Name: "SBA category", Kind: kindChoice, Options: sbaPurchaseCategoryOptions(), Choices: sbaCategoryChoices(), Help: "Your explicit SBA category for new purchases. Blank: not categorized; never inferred from the rating or sector."},
	"templates[].floating.index":             {Name: "Floating on tenor", Help: "A floating rate bond: the tenor of the interest rate scenarios its coupon resets to."},
	"weights":                                {Name: "Share", Section: secBuys, DependsOn: whenBuys, Help: "The share of each month's spare cash each bond gets, and the share kept in cash; together 100%."},
	"weights_by_projection_year":             {Name: "Change the mix later", Section: secBuys, DependsOn: whenBuys, Help: "New shares from a later projection year on; the table above is the mix until then."},
	"weights_by_projection_year[].from_year": {Name: "From year", Prefill: true, Help: "The projection year the shares start in."},
	"weights_by_projection_year[].weights":   {Name: "Shares", Help: "A share for each bond and cash, together 100%."},
	"weights_by_projection_year[].targets":   {Name: "Targets"},
	"buckets":                                {Name: "Target mix", Section: secBuckets, DependsOn: whenMix, Help: "The portfolio in buckets, each the holdings of given ratings and years left, kept near a target share of the portfolio's value. A holding in no bucket counts in the portfolio's value and is never traded to target. A bucket over target sells at market value, in sale priority order; mortgage loans are held only, so a bucket of CM ratings sells but never buys."},
	"buckets[].name":                         {Name: "Name", Prefill: true, Help: "The bucket's name, as the asset outputs report it."},
	"buckets[].ratings":                      {Name: "Ratings", Help: "The ratings of the holdings in the bucket: the portfolio's rating scheme, or CM1 to CM5 for mortgage loans, for example CM1, CM2. Blank: any rating."},
	"buckets[].term_band":                    {Name: "Term", Unit: "years, from and to", Help: "Holdings with more than the first and at most the second number of years left are in the bucket. Years left are to the final principal date (after a balloon extension, the new one), not the average life, for sinking funds, mortgage loans and structured holdings as for bullet bonds."},
	"buckets[].templates":                    {Name: "Buys", Help: "Which bonds of What it buys the bucket buys when it is below target, in equal amounts. Blank only for a bucket of CM ratings, which buys nothing."},
	"targets":                                {Name: "Target", Section: secBuckets, DependsOn: whenMix, Help: "Each bucket's target share of the portfolio's value; together 100%."},
	"targets_by_projection_year":             {Name: "Change the targets later", Section: secBuckets, DependsOn: whenMix, Help: "New targets from a later projection year on; the targets above apply until then."},
	"targets_by_projection_year[].from_year": {Name: "From year", Prefill: true, Help: "The projection year the targets start in."},
	"targets_by_projection_year[].weights":   {Name: "Shares"},
	"targets_by_projection_year[].targets":   {Name: "Targets", Help: "A target for each bucket, together 100%."},
	"tolerance":                              {Name: "Tolerance", Unit: "share of the portfolio", Section: secRebalance, DependsOn: whenMix, Help: "A bucket is traded back to target once its share is more than this away from it: 0.05 is 5 points."},
	"rebalance_months":                       {Name: "Rebalance every", Unit: "months", Section: secRebalance, DependsOn: whenMix, Help: "How often the buckets are checked against their targets: 12 is once a year."},
	"measure":                                {Name: "Shares measured at", Kind: kindChoice, Options: []string{assets.MeasureMarket, assets.MeasureBook}, Choices: labeled(assets.MeasureMarket, "Market value", assets.MeasureBook, "Book value"), Section: secRebalance, DependsOn: whenMix, Help: "Whether a bucket's share is of market value or book value. Blank: market value."},
	"cash.rate":                              {Name: "Cash rate", Kind: kindRateSource, Section: secStratCash, Help: "What cash earns."},
	"cash.minimum":                           {Name: "Minimum cash", Section: secStratCash, Help: "An amount of cash never invested."},
	"cash.minimum_pct":                       {Name: "Minimum cash share", Unit: "share of assets", Section: secStratCash, Help: "Cash never invested, as a share of total assets; the larger of this and the amount is kept."},
	"shortfall": {Name: "When cash runs short", Kind: kindChoice, Options: append(slices.Clone(saleRules), assets.ShortfallBorrow), Choices: shortfallChoices, Section: secShort, DependsOn: whenBuys,
		Help: "What the strategy does when cash falls below its minimum: sell a slice of every bond, sell bonds by term or by gain or loss, or borrow."},
	"cash.borrowing_rate":      {Name: "Borrowing rate", Kind: kindRateSource, Section: secShort, DependsOn: whenBuys, Help: "What borrowed cash costs."},
	"cash.borrowing_limit_pct": {Name: "Borrowing limit", Unit: "share of assets", Section: secShort, DependsOn: whenBuys, Help: "The most it borrows, as a share of total assets. Blank: no limit."},
	"beyond_limit":             {Name: "Beyond the limit", Kind: kindChoice, Options: saleRules, Choices: saleRuleChoices, Section: secShort, DependsOn: whenBuys, Help: "How it raises cash it needs beyond the borrowing limit."},
	"universe.file":            {Name: "File of what it buys", Kind: kindPath, Section: secFromFile, DependsOn: whenBuys, Help: "A CSV with a record for each bond it may buy, instead of the table: name, term, coupons a year, rating, spread, and optionally its share or bucket."},
	"universe.layout":          {Name: "Its format", Kind: kindPath, Section: secFromFile, DependsOn: whenBuys, Help: "How the file's columns are read: a file format, or the built-in one for Actuarigo's own column names."},
	"first_trade":              {Name: "First trade", Kind: kindChoice, Options: []string{assets.FirstTradeMonth1, assets.FirstTradeValuation}, Choices: labeled(assets.FirstTradeMonth1, "End of month 1", assets.FirstTradeValuation, "Also at the valuation date"), Section: secStratTrade, DependsOn: whenBuys, Help: "When it first buys or sells. Blank: at the end of month 1."},
	"min_trade":                {Name: "Smallest trade", Unit: "par", Section: secStratTrade, DependsOn: whenBuys, Help: "Trades of less par than this are skipped."},
	"transaction_costs_bps":    {Name: "Trading costs", Unit: "basis points of par traded", Section: secStratTrade, DependsOn: whenBuys, Help: "What each purchase and sale costs: 10 is 0.10% of its par."},
	"cash.maximum_pct":         {Name: "Maximum cash share", Unit: "share of assets", Section: secStratTrade, Help: "Cash above this share of total assets is invested even when the strategy would keep it. Blank: no maximum."},
	"spreads.table":            {Name: "New money spread table", Kind: kindPath, Table: tableSpread, Section: secSpreads, DependsOn: whenBuys, Help: "A CSV of spreads by rating and years to maturity (rating, years_to_maturity, value; read between rows in a straight line, the nearest row before the first and past the last), for the bonds bought without a spread of their own. With VM-20 spreads: NAIC Tables F and G for the close (rating, wal_at_valuation, spread); blank: no spread table, so each template gives its own spread."},
	"spreads.long_term_table":  {Name: "Long-term spread table", Kind: kindPath, Table: tableSpread, Blank: "the first table throughout", Section: secSpreads, DependsOn: whenBuys, Help: "The spreads new money moves to over the months below."},
	"spreads.grade_months":     {Name: "Months to grade", Unit: "months", Section: secSpreads, DependsOn: whenBuys, Help: "With a long-term table: the months over which spreads move from the first table to it. Not read with VM-20 spreads."},
	"spreads.method":           {Name: "Spread method", Kind: kindChoice, Options: []string{assets.SpreadsVM20}, Choices: spreadMethodChoices, Section: secSpreads, DependsOn: whenBuys, Help: spreadMethodHelp},
	"spreads.pbr_rating_table": {Name: "PBR credit rating table", Kind: kindPath, Section: secSpreads, DependsOn: whenBuys, Help: "VM-20 Table K, which turns a bond's rating into its PBR credit rating. With VM-20 spreads only. Blank: the shipped Table K (tables/USA_Assets/vm20_table_k.csv)."},
	"spreads.rating_columns":   {Name: "Spread rating reading", Kind: kindPath, Section: secSpreads, DependsOn: whenBuys, Help: "Which row of the spread tables each PBR credit rating reads (ratings PBR1 to PBR21). With VM-20 spreads only. Blank: each reads the row of its own name."},
	"bought_assets.investment_expense": {Name: "Investment expense", Unit: "annual, share of book value", Section: secBoughtCosts, DependsOn: whenBuys,
		Help: "What managing a bond it buys costs a year. Blank: the portfolio's, as for its own holdings." + holdingRulesHelp},
	"bought_assets.defaults.rate": {Name: "Default rate", Unit: "annual", Section: secBoughtCosts, DependsOn: whenBuys,
		Help: "How much of what it buys defaults a year, by the portfolio's default method. Blank: the portfolio's, as for its own holdings." + holdingRulesHelp},
	"bought_assets.defaults.scalar_by_projection_year": {Name: "Default multiplier", First: 1.0, Section: secBoughtCosts, DependsOn: whenBuys, Help: "Multiplies the default rate in each projection year; the last value repeats. Blank: the portfolio's, when the default rate is blank too."},
	"bought_assets.sale_priority": {Name: "Sale priority of what it buys", Kind: kindVYAML, Section: secBoughtCosts, DependsOn: whenBuys,
		Help: "The sale tier of each bond it buys: 1 is sold first, never is never sold. Needed when the portfolios give a sale priority, and only then." + holdingRulesHelp},
	"realized_gains":  {Name: "Realized gains", Kind: kindChoice, Options: []string{assets.GainsImmediate}, Choices: gainsChoices, Section: secStratYAML, Help: "When a sale's gain or loss is recognized."},
	"target":          {Name: "Duration target", Section: secStratYAML},
	"tolerance_years": {Name: "Duration tolerance", Unit: "years", Section: secStratYAML},
	"tenors":          {Name: "Key rate tenors", Section: secStratYAML},
}

func sbaPurchaseCategoryOptions() []string {
	catalog := assets.BondHoldingsCatalog()
	return slices.Clone(catalog.Fields[catalog.Field("sba_category")].Choices)
}

// sbaCategoryChoices are the SBA categories in plain words ("Not
// eligible"), the words the holdings table and the strategy page show.
func sbaCategoryChoices() []productTypeInfo {
	catalog := assets.BondHoldingsCatalog()
	field := catalog.Fields[catalog.Field("sba_category")]
	words := choiceWords(field)
	out := []productTypeInfo{}
	for _, v := range field.Choices {
		out = append(out, productTypeInfo{ID: v, Label: words[v]})
	}
	return out
}

// sbaCategoryWord is one SBA category in plain words, "" for none.
func sbaCategoryWord(v string) string {
	for _, c := range sbaCategoryChoices() {
		if c.ID == v {
			return c.Label
		}
	}
	return v
}

// valuationMeta names a valuation file's keys (EB2a's file; US2b's us_stat:
// key), each blank declared.
var valuationMeta = map[string]meta{
	"basis":                {Name: "Basis", Help: "The basis this valuation reports on: a built-in basis.", Blank: "No basis: the valuation runs nothing."},
	"entities":             {Name: "Entities", Help: "The legal entities this valuation values.", Blank: "Every entity of the model."},
	"horizon_years":        {Name: "Projection horizon", Help: "Every close of this valuation projects this many years.", Blank: "50 years."},
	"closes":               {Name: "Closes folder", Help: "Where this valuation's closes are kept, beside this file.", Blank: "A folder named after the valuation, beside this file."},
	"settings":             {Name: "Settings", Help: "The basis's standing settings.", Blank: "Each setting's own blank."},
	"at_close":             {Name: "Values by close", Help: "A close uses the most recent curves file and settings given on or before its date. The actuals and asset adequacy files apply only to their own close.", Blank: "None: a value no close gives is the setting's own blank."},
	"first_valuation_date": {Name: "First valuation date", Kind: kindDate, Help: "The valuation's own date before its first close: its pages show this close's settings, and its first close is made at it.", Blank: "No date: the first close's date is typed in New close."},
	"history_from":         {Name: "History from", Kind: kindDate, Help: "The date the basis's history starts at.", Blank: "From the first close."},
	"nonforfeiture":        {Name: "Default nonforfeiture basis", Help: "For lines that name no nonforfeiture basis of their own.", Blank: "None."},
	"financials":           {Name: "Financial statements", Help: "The financial statements a close's runs use.", Blank: "None."},
	"us_stat":              {Name: "US statutory", Help: "The US statutory basis's choices: how a block of several methods shares its starting assets, and VM-20's groups and tests."},
	"us_stat.asset_split":  {Name: "Starting asset split", Help: "A block holding contracts valued under more than one method shares its starting assets between them before any solve (VM-20 7.D.2)."},
	"us_stat.asset_split.driver": {Name: "Split by", Kind: kindChoice, Options: reporting.SplitDrivers,
		Help:  "statutory_reserve: each method's opening statutory reserve (on a first close, its contracts' legacy reserve); pv_liability: each method's present value of the block's net liability outgo at a curve; specified: the shares given.",
		Blank: "By opening statutory reserve."},
	"us_stat.asset_split.curve":              {Name: "Curve", Help: "The curve of the close's curves file the present values are taken at (split by pv_liability).", Blank: "The split is by opening statutory reserve."},
	"us_stat.asset_split.shares":             {Name: "Shares", Help: "A share for each method (legacy, vm20), in proportion (split by specified).", Blank: "A method given no share has none; none given at all: by opening statutory reserve."},
	"us_stat.asset_adequacy":                 {Name: "Asset adequacy", Help: "Choose scenario sets, pools of blocks, aggregates and detail for each legal entity. Calculations are unavailable.", Blank: "Off for every entity."},
	"us_stat.vm20":                           {Name: "VM-20", Help: "VM-20's choices."},
	"us_stat.vm20.subgroups":                 {Name: "Stochastic reserve subgroups", Help: "Blocks of one entity whose stochastic reserve is computed together (VM-20 5.A). A standalone block never offsets another.", Blank: "Each block alone."},
	"us_stat.vm20.subgroups[].name":          {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -. " + textNameCase},
	"us_stat.vm20.subgroups[].blocks":        {Name: "Blocks", Help: "The blocks in the subgroup.", Blank: "None."},
	"us_stat.vm20.exclusion_groups":          {Name: "Exclusion test groups", Help: "Blocks of one entity tested together (VM-20 6.A, 6.B).", Blank: "Each category within each block."},
	"us_stat.vm20.exclusion_groups[].name":   {Name: "Name", Prefill: true, Help: "Letters, digits, _ and -. " + textNameCase},
	"us_stat.vm20.exclusion_groups[].blocks": {Name: "Blocks", Help: "The blocks in the group.", Blank: "None."},
	"us_stat.vm20.elections":                 {Name: "Exclusion tests", Help: "Whether each exclusion test is run, and the groups certified."},
	"us_stat.vm20.elections.run_set":         {Name: "Run the stochastic exclusion test", Help: "VM-20 6.A.", Blank: "The test is run."},
	"us_stat.vm20.elections.run_det":         {Name: "Run the deterministic exclusion test", Help: "VM-20 6.B.", Blank: "The test is run."},
	"us_stat.vm20.elections.set_certified":   {Name: "Stochastic exclusion test certified", Help: "Exclusion test groups the actuary certifies as passing the stochastic exclusion test (VM-20 6.A.1.a.iii): their stochastic reserve is not calculated.", Blank: "None: each group is tested."},
	"us_stat.vm20.elections.det_certified":   {Name: "Deterministic exclusion test certified", Help: "Exclusion test groups the actuary certifies as passing the deterministic exclusion test (VM-20 6.B.2.b).", Blank: "None: each group is tested."},
	"us_stat.vm20.elections.non_material_sg": {Name: "Non-material secondary guarantees", Help: "Universal life groups whose secondary guarantee meets the definition of a non-material secondary guarantee: only these may pass the deterministic exclusion test (VM-20 6.B.1.a).", Blank: "None: a universal life group with a secondary guarantee does not pass the deterministic exclusion test."},
	"us_stat.vm20.elections.alt_strategy_demonstrated": {Name: "Alternative investment strategy demonstrated", Kind: kindYAML,
		Help:  "The company has demonstrated that its investment strategy's reserve is at least the alternative strategy's (VM-20 7.E.1.g and its guidance note): the reserves are calculated under the company's strategy only.",
		Blank: "Not demonstrated: the deterministic and stochastic reserves are calculated under both strategies and the larger taken."},
	"us_stat.vm20.prudent_estimate": {Name: "Prudent-estimate assumptions", Kind: kindYAML,
		Help:  "The changes from each product's own assumptions to VM-20's prudent estimate (VM-20 9): one of the model's sensitivities, {sensitivity: <name>, file: <the model's sensitivities file>}, or a sensitivities file holding one sensitivity; paths relative to this file. A sensitivity the file no longer holds is none.",
		Blank: "No margins: each product's own assumptions, with the prescribed mortality margins where its mortality asks for them."},
	"us_stat.vm20.asset_rules": {Name: "Asset rules", Kind: kindPath,
		Help:  "The company's own asset rules for VM-20's projections (an asset overlay: reinvestment, disinvestment and borrowing, VM-20 7.E.2, and the close's NAIC Tables A and F to I for the prescribed default costs and spreads), relative to this file.",
		Blank: "The program's VM-20 asset rules: VM-20's default cost and spread methods with no NAIC tables (their parts zero), each other rule the segment's own."},
	"us_stat.vm20.npr_rates":             {Name: "Net premium reserve interest rates", Help: "The inputs of the net premium reserve's valuation interest rate (VM-20 3.C.2)."},
	"us_stat.vm20.npr_rates.series":      {Name: "Moody's averages", Kind: kindPath, Table: tableAverages, Help: "The Moody's corporate bond yield averages the valuation interest rate is set from (CSV), relative to this file.", Blank: "None: the net premium reserve cannot be calculated, and the close says so."},
	"us_stat.vm20.npr_rates.seed":        {Name: "Seed year", Help: "The valuation interest rates of one year the series starts from."},
	"us_stat.vm20.npr_rates.seed.year":   {Name: "Year", Kind: kindNumber, Help: "The calendar year of the seed rates.", Blank: "None: the net premium reserve cannot be calculated, and the close says so."},
	"us_stat.vm20.npr_rates.seed.le10":   {Name: "Rate, guarantees of 10 years or less", Kind: kindNumber, Blank: "0."},
	"us_stat.vm20.npr_rates.seed.10to20": {Name: "Rate, guarantees of 10 to 20 years", Kind: kindNumber, Blank: "0."},
	"us_stat.vm20.npr_rates.seed.gt20":   {Name: "Rate, guarantees over 20 years", Kind: kindNumber, Blank: "0."},
	"us_stat.vm20.index_funds":           {Name: "Indices", Kind: kindMap, Help: "The published fund column each named index reads in the close's VM-20 scenario sets.", Blank: "Products crediting on this index are not valued under VM-20."},
	"us_stat.vm20.amounts": {Name: "Amounts the company supplies", Kind: kindGroupAmounts,
		Help:  "By exclusion test group: the stochastic reserve's additional amount for risks the models do not capture (VM-20 5.E) and the PIMR allocated to the group (4.A, 5.F, 7.D.7).",
		Blank: "None: 0 for each group."},
	"us_stat.vm20.amounts[].group":             {Name: "Group", Help: "An exclusion test group of the valuation.", Blank: "None: the row supplies nothing."},
	"us_stat.vm20.amounts[].additional_amount": {Name: "Additional amount", Help: "VM-20 5.E: added to the group's stochastic reserve.", Blank: "0."},
	"us_stat.vm20.amounts[].pimr":              {Name: "Allocated PIMR", Help: "VM-20 7.D.7: taken from the group's deterministic and stochastic reserves (4.A, 5.F).", Blank: "0."},
	"ifrs17":                                   {Name: "IFRS 17", Help: "The IFRS 17 basis's choices: each product's facts, how each block's cohorts are formed, the opening at the first close and each reinsurance treaty held."},
	"ifrs17.lines": {Name: "Products", Kind: kindYAML,
		Help:  "Each product's IFRS 17 facts, by its name: in scope, coverage units, investment component, illiquidity premium, finance income and onerous risk adjustment load. A product given here must be a product of the model.",
		Blank: "Every product in scope with its product type's facts."},
	"ifrs17.lines[].in_scope":             {Name: "In scope", Kind: kindChoice, Options: []string{"true", "false"}, Help: "No: the product is not valued under this basis, and the close says so once (paragraphs 3 to 8).", Blank: "In scope."},
	"ifrs17.lines[].coverage_units":       {Name: "Coverage units", Kind: kindChoice, Options: reporting.IFRS17CoverageUnits, Help: "The amount the contractual service margin is released in proportion to (paragraph B119).", Blank: "The product's default."},
	"ifrs17.lines[].investment_component": {Name: "Investment component", Kind: kindChoice, Options: reporting.IFRS17InvestmentComponents, Help: "The amount repaid to the policyholder in every case, kept out of insurance revenue (paragraph 85).", Blank: "The product's default."},
	"ifrs17.lines[].illiquidity_premium":  {Name: "Illiquidity premium", Kind: kindNumber, Help: "Added to every rate of the current discount curve for this product (paragraph 36, B80).", Blank: "0."},
	"ifrs17.lines[].finance_income":       {Name: "Insurance finance income", Kind: kindChoice, Options: reporting.IFRS17FinanceIncome, Help: "All in profit or loss, or split between profit or loss and other comprehensive income (paragraph 88). A cohort over products that chose differently takes the first product's choice in the model's order, and the close says so once.", Blank: "Profit or loss."},
	"ifrs17.lines[].onerous_ra_load":      {Name: "Onerous test risk adjustment load", Kind: kindNumber, Help: "The risk adjustment, as a share of the present value of future outflows, added when testing contracts at initial recognition for a loss (paragraph 16).", Blank: "The product's ratio of risk adjustment to the present value of outflows at the prior close. At a first close, or with no ratio there, no load: contracts are tested for a loss without a risk adjustment, and the close says so once for the product."},
	"ifrs17.blocks": {Name: "Blocks", Kind: kindYAML,
		Help:  "How each block's cohorts are formed, by block name. A block given here must be a block of the valuation's legal entities.",
		Blank: "Every block's cohorts by product type."},
	"ifrs17.blocks[].cohorts_by": {Name: "Cohorts by", Kind: kindChoice, Options: reporting.IFRS17CohortsBy, Choices: labeled(reporting.IFRS17CohortsBy[0], "Product type", reporting.IFRS17WholeBlock, "Whole block"),
		Help:  "Product type: the block's contracts of one product type, issued in one year and of one profitability, form a cohort. Whole block: the block's contracts of every product type, issued in one year and of one profitability, form one cohort. A change applies to contracts recognized afterwards: each contract keeps the cohort it was first given.",
		Blank: "Product type."},
	"ifrs17.groups": {Name: "Cohorts", Help: "How contracts are put in cohorts by profitability (paragraph 16)."},
	"ifrs17.groups.no_significant_risk_margin": {Name: "Margin for no significant possibility of becoming onerous", Kind: kindNumber, Help: "A profitable contract whose margin, as a share of the present value of premiums, is at least this is given the profitability No significant possibility of becoming onerous (paragraph 16(b)).", Blank: "No contract is put in that profitability."},
	"ifrs17.opening": {Name: "Opening at the first close", Kind: kindChoice, Options: reporting.IFRS17Openings, Help: "Fresh start: the cohorts are measured at the first close as if recognized then. Given: the opening balances are supplied.", Blank: "Fresh start."},
	"ifrs17.treaties": {Name: "Reinsurance treaties held", Kind: kindYAML,
		Help:  "Each reinsurance treaty's facts as a contract held, by treaty name: the risk the reinsurer does not pay. A treaty given here must be a treaty of one of the model's products.",
		Blank: "Every treaty with its blanks."},
	"ifrs17.treaties[].non_performance": {Name: "Reinsurer non-performance", Kind: kindNumber, Help: "The share of the expected recoveries the reinsurer is expected not to pay, taken off their present value (paragraph 63).", Blank: "0: every recovery is expected to be paid."},
}
