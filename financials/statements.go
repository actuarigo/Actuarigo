// =============================================================================
// PRODUCT:            Every product (all lines in the run)
// VALUATION BASIS:    Simplified statutory financial statements: income
//
//	statement and balance sheet built from the projected
//	cash flows and the reserves of the run (each line's
//	reserve method),
//	with investment income at a fixed net investment
//	earned rate (NIER) on reserves, or from an in-force
//	asset portfolio (assets/)
//
// REGULATORY REGIME:  United States statutory (NAIC), simplified
// CONFIG:             config/financials.yaml
// STATUS:             First draft for review — see "Simplifications".
// =============================================================================
//
// For each projection month t, per group (plan code) and in total, on the
// net basis (after reinsurance; see "Reinsurance" below):
//
//	Income statement
//	  premiums − ceded premiums − YRT premiums   = net premiums
//	+ net investment income  = investment_income: nier
//	                             (the reserves the statements carry at the
//	                             start of the month)
//	                             × ((1 + NIER)^(1/12) − 1)
//	                           + the month's net cash flow (after
//	                             reinsurance, dividends, rider claims,
//	                             chargebacks and loan cash), paid at τ
//	                             (cash_flow_timing)
//	                             × ((1 + NIER)^((1 − τ)/12) − 1);
//	                             the lapse at the horizon, paid at the
//	                             month-end, earns nothing. With the NIER at
//	                             the pv_cash_flows discount rate a closed
//	                             block's pre-tax income is 0
//	                           investment_income: asset_portfolio
//	                             ALL: the portfolio's net investment income
//	                             (coupon accrual + amortization − investment
//	                             expenses − default losses + cash interest
//	                             − borrowing cost − transaction costs, see
//	                             assets/)
//	                             other groups: their reserves at the start of
//	                             the month × the portfolio's earned rate (its
//	                             income over its book value plus accrued
//	                             interest at the start of the month)
//	− (death benefits + surrenders + annuity payments + annuitization benefits
//	   − the ceded death benefits, surrenders, annuity payments and
//	     annuitization benefits)                                    = net benefits
//	− expenses + allowances − commissions
//	+ modco adjustment (received from the reinsurer)
//	+ recapture payments + ceding commissions − initial premiums
//	                         (treaty settlements; see "Reinsurance")
//	− policyholder dividends = participating business (below)
//	− increase in reserves   = the reserves carried at the end of the month
//	                           − those at the start of the month
//	+ realized gains         = asset portfolio, ALL only: gains less losses on
//	                           sales, recognized at once
//	= pre-tax statutory income
//	− income tax             = tax.rate × taxable income (below); 0, and
//	                           the lines left out, without a tax rate
//	= net income
//
//	Income tax (tax.rate; a simplified federal income tax)
//	  tax basis      = the reserves carried, before any policy loan
//	                   balance taken off them (liability_offset): how
//	                   loans are presented does not change the tax
//	  tax reserve    = tax.tax_reserve_factor × the tax basis
//	                   (blank: 1, the tax reserve is the reserve)
//	  taxable income = pre-tax income + (1 − tax.tax_reserve_factor) ×
//	                   the increase in the tax basis
//	  income tax     = tax.rate × taxable income, paid from the assets in
//	                   the month it arises; negative on a taxable loss (an
//	                   immediate credit: no loss carryforward)
//
//	Balance sheet (end of month)
//	  assets      = assets at the start of the month + the net cash flow
//	                after reinsurance + investment income + realized gains
//	  liabilities = reserves carried + dividend accumulations
//	  reserves carried = gross reserves − ceded reserve credit
//	  capital and surplus = assets − liabilities
//
// At the valuation date, assets = opening liabilities (+ initial_surplus
// for the total), so the change in surplus each month equals pre-tax
// income (net income, with a tax rate).
//
// Participating business (a line with a dividends block; projection/
// dividends.go). Without one every line below is 0 and nothing changes.
//   - Premiums are gross: the premium reductions are dividends.
//   - Policyholder dividends = cash dividends + premium reductions +
//     dividends credited to accumulations + accumulation interest +
//     post-mortem dividends. PUA purchases are not dividends paid: they are
//     benefit increases, whose cost is in the benefits and reserves.
//     Terminal dividends are in death benefits and surrenders already;
//     terminal_dividends is a memo.
//   - Dividend accumulations are a separate liability. Only methods that
//     declare they value deposits (cash_value and pv_cash_flows) have that
//     balance reclassified out of reserves. US statutory methods exclude
//     deposits, so their full reserve is carried beside the deposit liability.
//     Under pv_cash_flows the PV of payouts equals the balance only when
//     the accumulation and discount rates agree; reserves retain the difference.
//   - The accumulations' payouts (on death, lapse, withdrawal, expiry or
//     maturity) and post-mortem dividends are taken out of death benefits
//     and surrenders: payouts draw the liability down, post-mortem
//     dividends are in policyholder dividends (interim bonuses stay in
//     death benefits). The balance moves by
//     credits plus interest less payouts outside income (its credits and
//     interest are dividends), so each amount is counted once.
//   - Investment income (NIER) is earned on the reserves carried plus the
//     accumulations at the start of the month.
//
// Reinsurance: gross reserves are the reserve method's. The ceded reserve
// credit is the coinsurance ceded reserve (share × gross reserve); under
// modco the cedant keeps the assets and the gross reserve, so the modco
// ceded reserve is reported (aggregate_cashflows.csv) but not deducted, and
// the modco adjustment moves its change less interest to the cedant; YRT
// carries no reserve credit. A line with no treaties has every reinsurance
// line at 0 and is unchanged. Settlements (projection/reinsurance.go): on a
// coinsurance recapture the reserve credit falls away at the end of the last
// ceded month against the recapture payment, received in that month (less
// any fee); a treaty with an effective date starts gross, the reserve credit
// starting in its effective month against the initial premium paid then,
// with the ceding commission received.
// With an asset portfolio, the total's assets are the bonds at book value
// plus accrued interest plus cash, with opening cash = opening reserves +
// initial_surplus − the bonds (negative when the bonds are worth more), and
// the balance sheet shows them as bonds_book, accrued_interest, cash and
// borrowings (negative cash), with the bonds' market value as a memo.
// Liability cash flows go to cash, which earns the asset file's cash rate,
// and its strategy trades (see assets/).
// Calendar-year statements sum the months in each year; balance sheets are
// taken at each year-end (or the last projected month).
//
// Simplifications to review:
//   - NIER: investment income is earned only on reserves and dividend
//     accumulations (assets backing liabilities); surplus assets earn
//     nothing, and there is no asset model.
//   - Asset portfolio: realized gains on sales are recognized at once (no
//     IMR: a deferring RealizedGainsTreatment would also need a liability
//     line here); default losses are inside net investment income, not a
//     separate realized capital loss line; no AVR; groups other than ALL get
//     the earned rate of the portfolio projected on its own (no liability
//     cash flows) on their reserves, so the groups need not add up to ALL.
//   - Income tax (tax.rate) is one rate on taxable income, whose only
//     difference from pre-tax income is the tax reserve at a flat share of
//     the reserves carried (no cash value floor on it): no deferred tax, no
//     loss carryforward (a loss is credited at once), no tax DAC, no
//     separate treatment of investment income or gains, paid in the month.
//     With an asset portfolio the company's tax leaves cash at the end of
//     the month, after the month's trades.
//   - No required capital (RBC), no dividends to shareholders; reinsurance
//     has no experience refunds or reinsurer default.
//   - Cash flows are summed within the month at one time in it (τ,
//     cash_flow_timing); investment income is earned on reserves carried at
//     the start of the month and on the month's net cash flow from when it
//     is paid.
//   - Initial surplus is held at company level (the "ALL" group only).
//
// Policy loans (projection/loans.go), when a line in the group has them,
// by policy_loans in the config:
//   - liability_offset (the default): the reserves carried are the
//     reserves less the loan balance (net_reserves; reserves is before the
//     loan); new loans less the balance netted from the benefits are an
//     income line (policy_loan_cash_flows), and the capitalized interest
//     reaches income through the smaller increase in the net reserve.
//   - asset: the reserves carried are gross, and the balance is an asset
//     (policy_loans) earning the loan's charged rate as investment income
//     (policy_loan_interest, the interest accrued). New loans and the
//     netting only exchange cash for the loan asset; an extended term
//     election's balance, closed against its cover with no cash, is an
//     expense (policy_loans_to_paid_up) against the smaller reserve.
//   - Either way the NIER is earned on the reserves carried less the loan
//     (the assets backing them other than the loan), and the cash flows are
//     the same, so both give the same surplus; they differ in presentation.
//   - Loan write-offs (loan_write_offs): the balance of the policies leaving
//     beyond the benefit it is settled against, closed with no cash, is a
//     pre-tax loss under either treatment. Under asset it is the fall in the
//     loan asset; under liability_offset the fall in the offset, taken out
//     of the increase in reserves (which is then the reserves carried at the
//     end less those at the start, plus the write-off) to stand as its own
//     line, so income is unchanged by the presentation.
//   - A line whose reserve method values the loan flows (pv_cash_flows) has
//     a reserve already net of the loan: liability_offset does not take its
//     balance off again, and asset adds it back to show the gross reserve.
//   - Loans need investment_income: nier; with an asset portfolio they are
//     not yet supported (CheckLoans).
package financials

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Investment income bases.
const (
	IncomeNIER           = "nier"            // a fixed earned rate on reserves
	IncomeAssetPortfolio = "asset_portfolio" // projected from an in-force asset portfolio
)

// Policy loan treatments; the first is the default.
const (
	LoansLiabilityOffset = "liability_offset"
	LoansAsset           = "asset"
)

// LoanTreatments are policy_loans' values.
var LoanTreatments = []string{LoansLiabilityOffset, LoansAsset}

// Units the statements workbook shows amounts in (statement_units); the
// first is the default. The cells hold the exact amounts: the units only
// scale the display.
const (
	UnitsThousands = "thousands"
	UnitsUnits     = "units"
	UnitsMillions  = "millions"
)

// StatementUnits are statement_units' values.
var StatementUnits = []string{UnitsThousands, UnitsUnits, UnitsMillions}

// Config holds the statement assumptions.
type Config struct {
	InvestmentIncome string  // IncomeNIER or IncomeAssetPortfolio
	NIER             float64 // annual effective net investment earned rate on reserves (IncomeNIER)
	// NIERByLine are, by line name, the lines' own earned rates in place of
	// NIER (nier_by_line, IncomeNIER only); nil for none. A line's own group
	// earns its rate (ForLine); a group of several lines, any with its own
	// rate, earns the sum of its lines' income (BuildSummed).
	NIERByLine map[string]float64
	// NIERTable is the table nier's rates by projection year are read from
	// (PJ1c: {from_table: file}, as written), "" for a number; NIERSchedule
	// is its rates along projection_year (year 1 the first twelve projection
	// months), stepping and holding the last, read through the shared table
	// reader (assumptions.IndexSchedule). Nil: NIER every month. A table
	// with no projection_year column is one rate, read into NIER.
	NIERTable    string
	NIERSchedule *assumptions.IndexSchedule
	// TableFiles are the table files the file read (nier's), each by its
	// path, for the run's record of its inputs; nil for none.
	TableFiles     []string
	Assets         *assets.Config // the asset portfolio (IncomeAssetPortfolio)
	InitialSurplus float64        // company capital and surplus at the valuation date
	// InitialSurplusByEntity is initial_surplus given per entity
	// ({entity: amount}, VB01_12e), nil for the scalar form; InitialSurplus
	// is then the amounts' sum, in entity name order. Each entity's amount
	// goes to its first pooled segment (the runner sets Segment.Surplus and
	// SurplusAmount).
	InitialSurplusByEntity map[string]float64
	// TaxRate is the income tax rate on taxable income (tax.rate; 0, the
	// blank, for no tax: the statements are then those without the key).
	// TaxReserveFactor is the tax reserve as a share of the reserves
	// carried (tax.tax_reserve_factor; 1, the blank: the reserve itself).
	TaxRate, TaxReserveFactor float64
	// PolicyLoans is how the statements carry policy loans: LoansLiabilityOffset
	// or LoansAsset.
	PolicyLoans string
	// CompanyName is printed at the top of the statements workbook ("" for
	// none), and StatementUnits are the units it shows amounts in.
	CompanyName    string
	StatementUnits string
	// ScaleTo is opening_assets.scale_to of a file on the pool (none when
	// absent; "" on NIER), for a file loaded alone: a
	// run's pool carries it (assets.Config.ScaleTo).
	ScaleTo      string
	SourceFile   string
	SourceFiles  []string // SourceFile, then the base it extends, and so on
	SourceSHA256 string
	// Warnings are things in the file that are accepted for now but should
	// be changed, for the run log.
	Warnings []string

	// LineFolder is set on the config of a line's own folder
	// (ForLineFolder): its total is one line's, not the company's, so with an
	// asset portfolio it earns the stand-alone earned rate on its reserves,
	// as the company file's row for the line does. Only the company's total
	// projects the portfolio.
	LineFolder bool

	// Segments are the company's asset segments (VB01_4e, segments.go),
	// set by the runner for a model with structure: the company total's
	// statement projects each on its own blocks' liabilities and sums them.
	// Nil projects Assets on every line's liabilities, as without structure.
	Segments []Segment

	// RollMonth is the rolled snapshot's month (VB01_3e,
	// internal/runner/rolled.go): the company's asset projection keeps its
	// snapshot at that month too, for the holdings then; 0 for none. Not a
	// file key.
	RollMonth int

	alone *standaloneCache // the asset portfolio with no liabilities, by months
}

// standaloneCache holds the asset portfolio projected on its own (no
// liability cash flows, no opening cash, no cash floor): the projection
// behind the earned rate of every group but the total. It is the same for
// every group, so it is projected once per config and horizon.
type standaloneCache struct {
	mu  sync.Mutex
	res map[int]*assets.Result
}

// standalone returns the portfolio projected on its own for months months.
func (c *Config) standalone(valuationDate time.Time, months int) (*assets.Result, error) {
	if c.alone == nil { // a Config built by hand
		c.alone = &standaloneCache{}
	}
	sc := c.alone
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if r := sc.res[months]; r != nil {
		return r, nil
	}
	// No cash floor: with no opening cash and no liability cash flows, a
	// floor would only sell bonds to build it out of nothing.
	r, err := assets.Project(c.Assets, assets.Options{ValuationDate: valuationDate, Months: months, NoCashFloor: true, Unscaled: true})
	if err != nil {
		return nil, err
	}
	if sc.res == nil {
		sc.res = map[int]*assets.Result{}
	}
	sc.res[months] = r
	return r, nil
}

// initialSurplusFile is initial_surplus: a number (the company's, held by
// the first pooled segment) or a map of entity names to numbers (each
// entity's, held by its first pooled segment; VB01_12e). Blank (the key
// absent or empty, an entity's amount blank, a map naming no entity): 0.
type initialSurplusFile struct {
	total    float64
	byEntity map[string]float64 // nil for a number
}

// UnmarshalYAML accepts a number or a map of entity names to numbers.
func (f *initialSurplusFile) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*f = initialSurplusFile{total: x}
		return nil
	}
	// An entity's blank amount is 0; a map naming no entity is a blank
	// initial surplus, 0.
	var raw map[string]*float64
	if err := unmarshal(&raw); err != nil {
		return errors.New("initial_surplus: give a number, or a number per entity ({entity: amount})")
	}
	if len(raw) == 0 {
		*f = initialSurplusFile{}
		return nil
	}
	m := make(map[string]float64, len(raw))
	for n, x := range raw {
		if strings.TrimSpace(n) == "" {
			return errors.New("initial_surplus: an entity name is blank")
		}
		if x != nil {
			m[n] = *x
		} else {
			m[n] = 0
		}
	}
	*f = initialSurplusFile{byEntity: m}
	for _, n := range slices.Sorted(maps.Keys(m)) {
		f.total += m[n]
	}
	return nil
}

type configFile struct {
	// Label is no longer used: statement headers name each line's reserve
	// method. It is accepted, with a warning, for one release.
	Label *struct {
		Product        string `yaml:"product"`
		ValuationBasis string `yaml:"valuation_basis"`
		Regime         string `yaml:"regulatory_regime"`
	} `yaml:"label"`
	InvestmentIncome *string             `yaml:"investment_income"`                                          // optional; default nier
	NIER             *earnedRateFile     `yaml:"nier" indexes:"projection_year" blank:"0" blankclass:"rate"` // a number, or a table by projection year (PJ1c)
	NIERByLine       map[string]float64  `yaml:"nier_by_line" blank:"0" blankclass:"rate"`                   // optional; line name -> its own earned rate
	InitialSurplus   *initialSurplusFile `yaml:"initial_surplus" blank:"0" blankclass:"additive"`            // a number, or {entity: number} (VB01_12e); blank: 0
	PolicyLoans      *string             `yaml:"policy_loans"`                                               // optional; default liability_offset
	CompanyName      *string             `yaml:"company_name"`                                               // optional; default blank
	StatementUnits   *string             `yaml:"statement_units"`                                            // optional; default thousands
	OpeningAssets    *struct {
		ScaleTo *string `yaml:"scale_to"`
	} `yaml:"opening_assets"` // optional; default scale_to: none (asset_portfolio)
	// Tax is the income tax: its rate on taxable income (blank: no tax),
	// and the tax reserve as a share of the reserves carried (blank: 1; US
	// federal income tax: 0.9281, IRC section 807(d)(1)).
	Tax *struct {
		Rate             *float64 `yaml:"rate" blank:"0" blankclass:"rate"`
		TaxReserveFactor *float64 `yaml:"tax_reserve_factor" blank:"1" blankclass:"multiplicative"`
	} `yaml:"tax"`
}

// earnedRateFile is nier: a number, or a table by projection year
// ({from_table: file}, PJ1c), read through the shared table reader as an
// asset table by projection year is (assumptions.HoldingRules: the table's
// file found relative to the statements file, its rates stepping along
// projection_year and the last held). The table varies by nothing else.
type earnedRateFile struct {
	// Table is the from_table form, read by assumptions.ResolveTables (its
	// tags declare the index and the unit, as on any table field).
	Table  assumptions.HoldingRules[float64] `yaml:"-" indexes:"projection_year" blank:"0" blankclass:"rate"`
	number *float64                          `form:"number"` // the number form, nil for a table (form: the blank scan, internal/archtest, reads it as a number input)
}

// UnmarshalYAML reads a number, or the from_table mapping.
func (r *earnedRateFile) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		r.number = &x
		return nil
	}
	var m map[string]any
	if err := unmarshal(&m); err != nil || m[yamlx.FromTableKey] == nil {
		return errors.New("nier: give a rate (a decimal, e.g. 0.05) or a table of rates by projection year ({from_table: file})")
	}
	return r.Table.UnmarshalYAML(unmarshal)
}

// checkNIER is the check on an earned rate, from the number or a row of
// its table (what names the rate in the message).
func checkNIER(what string, r float64) error {
	if r <= -1 || r > 0.5 {
		return fmt.Errorf("%s = %v looks wrong (use a decimal, e.g. 0.05)", what, r)
	}
	return nil
}

// read sets c's earned rate from the table: its rates by projection year
// (NIERSchedule), or its one rate (NIER) for a table without that column.
func (r *earnedRateFile) read(c *Config) error {
	t := r.Table
	if len(t.Attributes()) > 0 || len(t.Values()) != 1 {
		return fmt.Errorf("nier: table %s: give the rates by projection year alone (columns projection_year and value): the earned rate varies by nothing else", t.Table())
	}
	if errs := t.Validate(func(x float64) error { return checkNIER("nier: table "+t.Table()+": rate", x) }); len(errs) > 0 {
		return errors.Join(errs...)
	}
	c.NIERTable = t.Table()
	c.TableFiles = []string{yamlx.Rel(c.SourceFile, t.Table())}
	if s := t.Schedule(assumptions.Holding{}); s != nil {
		c.NIERSchedule = s
		return nil
	}
	x, err := t.ForHolding(assumptions.Holding{})
	c.NIER = x
	return err
}

// nierOfYear is the earned rate of projection year y (1 for months 1 to
// 12): the table's row for it, else NIER.
func (c *Config) nierOfYear(y int) float64 {
	if c.NIERSchedule == nil {
		return c.NIER
	}
	return c.NIERSchedule.Value(float64(y))
}

// LoadConfig reads the statement assumptions alone (LoadConfigWith with no
// options: no asset pool). Unknown or missing keys are errors.
func LoadConfig(path string) (*Config, error) {
	return LoadConfigWith(path, assets.LoadOptions{})
}

// LoadConfigWith reads the statement assumptions as LoadConfig does,
// loading the asset portfolio with the run's options (the projection's
// scenario files, assets.LoadOptions).
func LoadConfigWith(path string, opts assets.LoadOptions) (*Config, error) {
	var f configFile
	// A sensitivity's override may scale or add to the earned rate
	// ({plus: -0.01} on nier, SN3a §4).
	// The rate's table (nier: {from_table: file}) is found relative to
	// the file that names it, through an extends chain too.
	ld, err := yamlx.LoadWith(path, yamlx.Options{Operators: true, PathKeys: []string{"nier." + yamlx.FromTableKey}}, &f)
	if err != nil {
		return nil, err
	}
	if err := readTables(&f, path); err != nil {
		return nil, err
	}
	c := &Config{SourceFile: path, SourceFiles: ld.Sources, alone: &standaloneCache{}}
	c.SourceSHA256 = ld.SHA256
	var errs []error
	if f.Label != nil {
		c.Warnings = append(c.Warnings, `"label" is no longer used (statement headers name each line's reserve method) and is ignored; remove it, as a later release will reject it`)
	}
	c.InvestmentIncome = IncomeNIER
	if f.InvestmentIncome != nil {
		v, err := yamlx.Choice("investment_income", *f.InvestmentIncome, IncomeNIER, IncomeAssetPortfolio)
		if err != nil {
			errs = append(errs, err)
		}
		c.InvestmentIncome = v
	}
	switch c.InvestmentIncome {
	case IncomeNIER:
		if f.OpeningAssets != nil && f.OpeningAssets.ScaleTo != nil {
			if v, err := yamlx.Choice("opening_assets.scale_to", *f.OpeningAssets.ScaleTo, assets.ScaleTargets...); err != nil {
				errs = append(errs, err)
			} else if v != assets.ScaleNone {
				errs = append(errs, errors.New(`"opening_assets" is for investment_income: asset_portfolio; remove it or switch`))
			}
		}
		switch {
		case f.NIER == nil:
			errs = append(errs, yamlx.Missing("nier"))
		case f.NIER.number == nil: // a table by projection year
			if err := f.NIER.read(c); err != nil {
				errs = append(errs, err)
			}
		default:
			if c.NIER = *f.NIER.number; c.NIER <= -1 || c.NIER > 0.5 {
				errs = append(errs, fmt.Errorf("nier = %v looks wrong (use a decimal, e.g. 0.05)", c.NIER))
			}
		}
		for _, line := range slices.Sorted(maps.Keys(f.NIERByLine)) {
			if r := f.NIERByLine[line]; r <= -1 || r > 0.5 {
				errs = append(errs, fmt.Errorf("nier_by_line.%s = %v looks wrong (use a decimal, e.g. 0.05)", line, r))
			}
		}
		if len(f.NIERByLine) > 0 {
			c.NIERByLine = f.NIERByLine
		}
	case IncomeAssetPortfolio:
		if f.NIER != nil {
			errs = append(errs, errors.New(`"nier" is for investment_income: nier; remove it or switch`))
		}
		if f.NIERByLine != nil {
			errs = append(errs, errors.New(`"nier_by_line" is for investment_income: nier: new money for new sales under an asset portfolio is a reinvestment strategy question, not yet supported`))
		}
		if a, err := c.loadAssets(&f, opts); err != nil {
			errs = append(errs, err)
		} else {
			c.Assets = a
		}
	}
	// A blank initial surplus is 0 (nothing is required).
	if f.InitialSurplus != nil {
		c.InitialSurplus, c.InitialSurplusByEntity = f.InitialSurplus.total, f.InitialSurplus.byEntity
	}
	c.TaxReserveFactor = 1
	if f.Tax != nil {
		if f.Tax.Rate != nil {
			if c.TaxRate = *f.Tax.Rate; c.TaxRate < 0 || c.TaxRate >= 1 {
				errs = append(errs, fmt.Errorf("tax.rate = %v looks wrong (use a decimal, e.g. 0.21)", c.TaxRate))
			}
		}
		if f.Tax.TaxReserveFactor != nil {
			if c.TaxReserveFactor = *f.Tax.TaxReserveFactor; c.TaxReserveFactor < 0 || c.TaxReserveFactor > 1 {
				errs = append(errs, fmt.Errorf("tax.tax_reserve_factor = %v looks wrong (the tax reserve as a share of the reserve, e.g. 0.9281)", c.TaxReserveFactor))
			}
		}
	}
	c.PolicyLoans = LoansLiabilityOffset
	if f.PolicyLoans != nil {
		v, err := yamlx.Choice("policy_loans", *f.PolicyLoans, LoanTreatments...)
		if err != nil {
			errs = append(errs, err)
		}
		c.PolicyLoans = v
	}
	if f.CompanyName != nil {
		c.CompanyName = strings.TrimSpace(*f.CompanyName)
	}
	c.StatementUnits = UnitsThousands
	if f.StatementUnits != nil {
		v, err := yamlx.Choice("statement_units", *f.StatementUnits, StatementUnits...)
		if err != nil {
			errs = append(errs, err)
		}
		c.StatementUnits = v
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// readTables reads the tables the decoded file f names (nier's
// from_table), relative to the file at path, then checks none is left
// unread (assumptions.PendingTables): a table file that cannot be found is
// returned alone, as any missing file is.
func readTables(f *configFile, path string) error {
	errs := assumptions.ResolveTables(f, path)
	for _, err := range errs {
		var fe *yamlx.FileError
		if errors.As(err, &fe) {
			return fe
		}
	}
	if err := errors.Join(append(errs, assumptions.PendingTables(f)...)...); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// errNoPool is the error of statements on a pool that was not loaded: a
// financials file loaded alone (LoadConfig) has none.
var errNoPool = errors.New("investment income is asset_portfolio and no asset pool was loaded with the statements (load them for a run)")

// loadAssets loads the statements' asset portfolio: the pool the
// projection selects (opts.Pool), scaled at the valuation date by
// opening_assets.scale_to. With no pool handed in (the file loaded alone,
// not for a run) it is nil.
func (c *Config) loadAssets(f *configFile, opts assets.LoadOptions) (*assets.Config, error) {
	scaleTo := assets.ScaleNone
	if f.OpeningAssets != nil && f.OpeningAssets.ScaleTo != nil {
		s, err := yamlx.Choice("opening_assets.scale_to", *f.OpeningAssets.ScaleTo, assets.ScaleTargets...)
		if err != nil {
			return nil, err
		}
		scaleTo = s
	}
	c.ScaleTo = scaleTo
	if opts.Pool == nil {
		return nil, nil
	}
	if len(opts.Pool.Portfolios) == 0 {
		return nil, errors.New("investment income is asset_portfolio but this projection selects no portfolios")
	}
	a, err := assets.LoadPool(*opts.Pool, opts)
	if err != nil {
		return nil, fmt.Errorf("assets: %w", err)
	}
	a.ScaleTo = scaleTo
	for _, w := range a.Warnings {
		c.Warnings = append(c.Warnings, "assets: "+w)
	}
	return a, nil
}

// Statement holds monthly income statement and balance sheet lines for one
// group. Income statement lines are flows for month t; balance sheet lines
// are at the end of month t. Opening* fields are at the valuation date.
type Statement struct {
	Group       string
	PeriodStart []time.Time

	Premiums           []float64
	InvestmentIncome   []float64 // net of investment expenses and default losses
	InvestmentExpenses []float64 // in InvestmentIncome (asset portfolio, ALL only)
	DefaultLosses      []float64 // in InvestmentIncome (asset portfolio, ALL only)
	DeathBenefits      []float64
	Surrenders         []float64
	AnnuityPayments    []float64
	// AnnuitizationBenefits are the account value of the FDA and FIA
	// contracts annuitizing (projection.CashFlows.AnnuitizationAV), paid
	// out to buy the payout: benefits, in NetBenefits and taken off
	// PreTaxIncome, so the reserve released on annuitization is offset.
	AnnuitizationBenefits []float64
	Expenses              []float64 // maintenance, premium and acquisition expenses
	Commissions           []float64
	IncreaseInReserves    []float64 // in the reserves carried
	PreTaxIncome          []float64
	// Income tax (nil, and Taxed false, without a tax rate; see the top of
	// this file): TaxReserves are the tax reserve at the end of the month
	// (a memo: the balance sheet carries the reserves), TaxableIncome the
	// pre-tax income with the reserve increase restated on it, IncomeTax
	// the tax, paid from the assets in the month, and NetIncome the pre-tax
	// income less it.
	Taxed                               bool
	TaxableIncome, IncomeTax, NetIncome []float64
	TaxReserves                         []float64
	OpeningTaxReserves                  float64
	// RealizedGains are the asset portfolio's gains and losses on sales
	// recognized in income (ALL with an asset portfolio; else 0).
	RealizedGains []float64
	// RiderClaims are the living rider claims (claim cost riders and
	// accelerated CI, projection/riders.go), benefits of their own: in
	// NetBenefits and taken off PreTaxIncome. Zero without riders (Riders
	// false); rider premiums and death claims are in Premiums and
	// DeathBenefits.
	RiderClaims []float64
	Riders      bool
	// CommissionChargebacks are the commissions charged back on early
	// deaths and lapses (projection/expenses.go): income, a line of their
	// own so Commissions stays gross, added to PreTaxIncome. Direct only:
	// no treaty cedes them. Zero without chargebacks (Chargebacks false).
	CommissionChargebacks []float64
	Chargebacks           bool
	// HedgePayoffs and HedgeCosts are an indexed contract's hedge
	// (projection/hedge.go): the payoff of the options maturing at each
	// term's end (income) and the options bought at each term's start (an
	// expense), both investment items, beside the realized gains among the
	// revenues (layout.go). Zero without the hedge (Hedged false). No
	// treaty cedes them.
	HedgePayoffs, HedgeCosts []float64
	Hedged                   bool

	// Reinsurance (zero without treaties): Premiums and the benefit lines
	// above are gross; these are what the treaties take off them, the
	// allowances (a negative expense) and the modco adjustment received.
	CededPremiums, YRTPremiums, NetPremiums                   []float64
	CededDeathBenefits, CededSurrenders, CededAnnuityPayments []float64
	CededAnnuitizationBenefits                                []float64
	// CededRiderClaims are the living rider claims ceded (coinsurance and
	// modco); zero without riders.
	CededRiderClaims                           []float64
	NetBenefits                                []float64
	Allowances, ModcoAdjustment                []float64
	GrossReserves, ReserveCredit               []float64 // end of month; Reserves = GrossReserves − ReserveCredit
	OpeningGrossReserves, OpeningReserveCredit float64
	// Settlements (zero without; Recaptures and Inception report whether
	// a treaty of the group can have them): recapture payments and
	// ceding commissions received, initial premiums paid.
	RecapturePayments, InitialPremiums, CedingCommissions []float64
	Recaptures, Inception                                 bool

	Assets   []float64
	Reserves []float64 // carried: net of the coinsurance reserve credit (and of dividend accumulations)
	Surplus  []float64

	OpeningAssets, OpeningReserves, OpeningSurplus float64

	// Participating business (zero, and Par false, without a participating
	// line in the group): Premiums are gross of premium reductions, and
	// DeathBenefits and Surrenders net of the accumulation payouts and
	// post-mortem dividends, which PolicyholderDividends and the
	// accumulation liability carry instead. TerminalDividends is a memo:
	// they are in DeathBenefits and Surrenders.
	PolicyholderDividends, TerminalDividends []float64
	DividendAccumulations                    []float64 // end of month; a liability beside Reserves
	OpeningDividendAccumulations             float64
	Par                                      bool

	// Reinsured reports whether some line in the group has treaties.
	Reinsured bool

	// Policy loans (zero without; see the top of this file). Loans reports
	// whether some line in the group has them, and LoanTreatment the
	// config's policy_loans. PolicyLoans is the loan asset (asset) and
	// LoanOffset the balance taken off the reserves (liability_offset), at
	// the end of the month; PolicyLoanInterest, PolicyLoansToPaidUp (asset)
	// and PolicyLoanCashFlows (liability_offset) are income lines;
	// LoanWriteOffs, a loss, is one under either.
	Loans                                   bool
	LoanTreatment                           string
	PolicyLoans, LoanOffset                 []float64
	PolicyLoanInterest, PolicyLoansToPaidUp []float64
	PolicyLoanCashFlows, LoanWriteOffs      []float64
	OpeningPolicyLoans, OpeningLoanOffset   float64

	// Portfolio is the asset projection behind the ALL group's statements
	// with an asset portfolio, else nil. Its balances are the balance
	// sheet's assets: bonds at book value, accrued interest and cash
	// (negative cash is borrowing), with market value as a memo.
	Portfolio *assets.Result
	// Notes are the run log's lines on the asset portfolio's opening
	// position (the ALL group only): its scaling, and opening cash that is
	// large against the liabilities.
	Notes []string
	// OpeningAssetScale is the factor opening_assets.scale_to scaled the
	// holdings by (the ALL group only), or 0.
	OpeningAssetScale float64
	// Segments are the projections of the config's segments (the ALL
	// group, with Config.Segments only), in their order; Portfolio is their
	// sum (assets.Sum).
	Segments []SegmentResult
}

// Len is the number of months.
func (s *Statement) Len() int { return len(s.Premiums) }

// AssetLines are the balance sheet's asset lines with an asset portfolio, at
// the end of month t+1 (the valuation date for t = −1): bonds at book value,
// accrued interest, cash (0 when negative) and borrowings (negative cash),
// which add up to Assets, and the bonds' market value as a memo. ok is false
// without a portfolio.
func (s *Statement) AssetLines(t int) (bondsBook, accrued, cash, borrowings, marketValue float64, ok bool) {
	r := s.Portfolio
	if r == nil {
		return 0, 0, 0, 0, 0, false
	}
	c := r.OpeningCash
	bondsBook, accrued, marketValue = r.OpeningBookValue, r.OpeningAccruedInterest, r.OpeningMarketValue
	if t >= 0 {
		c, bondsBook, accrued, marketValue = r.Cash[t], r.BookValue[t], r.AccruedInterest[t], r.MarketValue[t]
	}
	return bondsBook, accrued, max(c, 0), max(-c, 0), marketValue, true
}

// Liabilities is total liabilities at the end of month t: the reserves
// carried and the dividend accumulations.
func (s *Statement) Liabilities(t int) float64 {
	if s.Par {
		return s.Reserves[t] + s.DividendAccumulations[t]
	}
	return s.Reserves[t]
}

// OpeningLiabilities is total liabilities at the valuation date.
func (s *Statement) OpeningLiabilities() float64 {
	if s.Par {
		return s.OpeningReserves + s.OpeningDividendAccumulations
	}
	return s.OpeningReserves
}

// CheckLoans reports whether the statements can carry policy loans: not yet
// with an asset portfolio.
func (c *Config) CheckLoans() error {
	if c.InvestmentIncome == IncomeAssetPortfolio {
		return fmt.Errorf("%s: policy loans are not yet supported with investment_income: asset_portfolio (the loan's cash flows and the loan asset are not in the portfolio); use investment_income: nier", c.SourceFile)
	}
	return nil
}

// Build produces the monthly statements for one group from its aggregate.
// With an asset portfolio it fails if the portfolio cannot be projected
// (for one, if the projection's valuation date is not the asset
// valuation_date; CheckValuationDate checks that when the run loads).
//
// tau is the run's cash_flow_timing, when in the month the cash flows are
// paid: the NIER is earned on the month's net cash flow from then.
func Build(group string, a *projection.Aggregate, periodStarts []time.Time, cfg *Config, initialSurplus, tau float64) (*Statement, error) {
	return build(group, a, periodStarts, cfg, initialSurplus, tau, nil)
}

// BuildSummed is Build for a group of several lines of which some earn
// their own rate (nier_by_line): its investment income each month is
// lines' (each line's own statement, at its own rate), summed; the
// initial surplus earns nothing, as under Build.
func BuildSummed(group string, a *projection.Aggregate, periodStarts []time.Time, cfg *Config, initialSurplus, tau float64, lines []*Statement) (*Statement, error) {
	income := make([]float64, a.Len())
	for _, l := range lines {
		for t := range income {
			income[t] += l.InvestmentIncome[t]
		}
	}
	return build(group, a, periodStarts, cfg, initialSurplus, tau, income)
}

// build is Build, with each month's investment income given (summed) when
// it is not nil.
func build(group string, a *projection.Aggregate, periodStarts []time.Time, cfg *Config, initialSurplus, tau float64, summed []float64) (*Statement, error) {
	n := a.Len()
	f := func() []float64 { return make([]float64, n) }
	s := &Statement{Group: group, PeriodStart: periodStarts,
		Premiums: f(), InvestmentIncome: f(), InvestmentExpenses: f(), DefaultLosses: f(), DeathBenefits: f(), Surrenders: f(), AnnuityPayments: f(),
		AnnuitizationBenefits: f(), CededAnnuitizationBenefits: f(), CededRiderClaims: f(), Expenses: f(), Commissions: f(),
		IncreaseInReserves: f(), PreTaxIncome: f(), RealizedGains: f(), RiderClaims: f(), CommissionChargebacks: f(), Assets: f(), Reserves: f(), Surplus: f(),
		CededPremiums: f(), YRTPremiums: f(), NetPremiums: f(), CededDeathBenefits: f(), CededSurrenders: f(), CededAnnuityPayments: f(),
		NetBenefits: f(), Allowances: f(), ModcoAdjustment: f(), GrossReserves: f(), ReserveCredit: f(),
		RecapturePayments: f(), InitialPremiums: f(), CedingCommissions: f(),
		PolicyholderDividends: f(), TerminalDividends: f(), DividendAccumulations: f()}
	// Without treaties every reinsurance term is skipped, not added as 0,
	// so the statements are those of a gross run to the last bit.
	reinsured := a.ByTreaty != nil
	s.Reinsured = reinsured
	s.Recaptures, s.Inception = a.Recaptures, a.Inception
	s.Riders = a.Riders != nil
	s.Chargebacks = a.Chargebacks
	hedge := (*projection.HedgeFlows)(nil)
	if a.FIA != nil && a.FIA.Hedge != nil {
		hedge = a.FIA.Hedge
		s.Hedged, s.HedgePayoffs, s.HedgeCosts = true, f(), f()
	}

	s.OpeningGrossReserves, s.OpeningReserveCredit = a.OpeningReserve, a.OpeningReserveCredit
	s.OpeningReserves = a.OpeningReserve
	if reinsured {
		s.OpeningReserves = a.OpeningReserve - a.OpeningReserveCredit
	}
	// Policy loans: the balance taken off the reserves (liability_offset)
	// or held as an asset (asset); see the top of this file.
	loans := a.Loans
	loanAssetBOM := 0.0
	if loans != nil {
		s.Loans, s.LoanTreatment = true, cfg.PolicyLoans
		s.PolicyLoans, s.LoanOffset, s.PolicyLoanInterest, s.PolicyLoansToPaidUp, s.PolicyLoanCashFlows, s.LoanWriteOffs = f(), f(), f(), f(), f(), f()
		if cfg.PolicyLoans == LoansAsset {
			s.OpeningReserves += loans.OpeningInReserve
			s.OpeningPolicyLoans = loans.OpeningBalance
		} else {
			s.OpeningLoanOffset = loans.OpeningBalance - loans.OpeningInReserve
			s.OpeningReserves -= s.OpeningLoanOffset
		}
		loanAssetBOM = s.OpeningPolicyLoans
	}
	s.OpeningAssets = s.OpeningReserves + initialSurplus
	s.OpeningSurplus = initialSurplus
	// Reclassify only deposits the reserve method declares it values.
	// Otherwise the deposit liability is added to the full reserve.
	par := a.Par
	if par != nil && !par.Participating {
		par = nil
	}
	if par != nil {
		s.Par = true
		s.OpeningDividendAccumulations = par.OpeningAccumulations
		s.OpeningGrossReserves -= par.OpeningReservedAccumulations
		s.OpeningReserves -= par.OpeningReservedAccumulations
		s.OpeningAssets += par.OpeningAccumulations - par.OpeningReservedAccumulations
	}

	if !(tau >= 0 && tau <= 1) {
		return nil, fmt.Errorf("group %s: cash_flow_timing %v is outside [0, 1]", projection.GroupLabel(group), tau)
	}
	taxed := cfg.TaxRate != 0
	if taxed {
		s.Taxed = true
		s.TaxableIncome, s.IncomeTax, s.NetIncome, s.TaxReserves = f(), f(), f(), f()
		s.OpeningTaxReserves = cfg.TaxReserveFactor * s.taxBasis(-1)
	}
	// NIER: a month's interest on the invested assets at its start, and
	// (1 − τ) of a month's on its net cash flow, paid at τ (netFlow), at
	// the rate of the projection year the month is in (one rate for a
	// number; a table's from year 1 to the horizon, the last held).
	years := 1
	if cfg.NIERSchedule != nil {
		years = max(1, (n+11)/12)
	}
	monthly, onFlow := make([]float64, years), make([]float64, years)
	for y := range years {
		r := cfg.nierOfYear(y + 1)
		monthly[y] = math.Pow(1+r, 1.0/12) - 1
		onFlow[y] = math.Pow(1+r, (1-tau)/12) - 1
	}
	income := func(t int, reservesBOM, start, flow float64) float64 {
		y := min(t/12, years-1)
		return (reservesBOM+start)*monthly[y] + flow*onFlow[y]
	}
	if cfg.InvestmentIncome == IncomeAssetPortfolio {
		var err error
		if income, err = s.portfolioIncome(a, cfg, initialSurplus); err != nil {
			return nil, fmt.Errorf("%s: group %s: asset portfolio: %w", cfg.SourceFile, projection.GroupLabel(group), err)
		}
	}
	if summed != nil {
		income = func(t int, _, _, _ float64) float64 { return summed[t] }
	}

	// assets: other than the loan asset (policy loans)
	assets, reservesBOM, accBOM := s.OpeningAssets-loanAssetBOM, s.OpeningReserves, s.OpeningDividendAccumulations
	for t := 0; t < n; t++ {
		reservesEOM := a.Reserves[t]
		if reinsured {
			reservesEOM = a.Reserves[t] - a.ReserveCredit[t]
		}
		if loans != nil { // the reserves carried, and the loan asset
			if cfg.PolicyLoans == LoansAsset {
				reservesEOM += loans.BalanceInReserve[t]
				s.PolicyLoans[t] = loans.BalanceEOM[t]
			} else {
				s.LoanOffset[t] = loans.BalanceEOM[t] - loans.BalanceInReserve[t]
				reservesEOM -= s.LoanOffset[t]
			}
		}
		base := reservesBOM - loanAssetBOM // invested assets: the reserves and accumulations carried, less the loan asset
		if par != nil {
			reservesEOM -= par.ReservedAccumulations[t]
			base += accBOM
		}
		flow, start := s.netFlow(a, par, t, n)
		nii := income(t, base, start, flow)
		s.Premiums[t] = a.Premiums[t]
		s.InvestmentIncome[t] = nii
		s.DeathBenefits[t] = a.DeathBenefits[t]
		s.Surrenders[t] = a.Surrenders[t]
		s.AnnuityPayments[t] = a.AnnuityPayments[t]
		s.AnnuitizationBenefits[t] = a.AnnuitizationAV[t]
		s.Expenses[t] = a.Expenses[t]
		s.Commissions[t] = a.Commissions[t]
		s.IncreaseInReserves[t] = reservesEOM - reservesBOM
		s.PreTaxIncome[t] = a.Premiums[t] + nii - a.DeathBenefits[t] - a.Surrenders[t] - a.Expenses[t] - a.Commissions[t] - s.IncreaseInReserves[t] - a.AnnuityPayments[t] -
			a.AnnuitizationAV[t]

		cash := a.Premiums[t] + nii - a.DeathBenefits[t] - a.Surrenders[t] - a.Expenses[t] - a.Commissions[t] - a.AnnuityPayments[t] - a.AnnuitizationAV[t]
		s.GrossReserves[t] = a.Reserves[t]
		if par != nil {
			s.parMonth(par, t)
			cash -= par.DividendsCash[t]
			s.GrossReserves[t] -= par.ReservedAccumulations[t]
		}
		s.NetPremiums[t] = s.Premiums[t]
		s.NetBenefits[t] = s.DeathBenefits[t] + s.Surrenders[t] + s.AnnuityPayments[t] + s.AnnuitizationBenefits[t]
		if a.Riders != nil { // living rider claims are benefits
			rc := a.Riders.Claims[t]
			s.RiderClaims[t], s.NetBenefits[t], s.PreTaxIncome[t], cash = rc, s.NetBenefits[t]+rc, s.PreTaxIncome[t]-rc, cash-rc
		}
		if s.Chargebacks { // commissions charged back: income, beside the gross commissions
			cb := a.CommissionChargebacks[t]
			s.CommissionChargebacks[t], s.PreTaxIncome[t], cash = cb, s.PreTaxIncome[t]+cb, cash+cb
		}
		if hedge != nil { // the hedge: the options' payoff received less those bought (projection/hedge.go)
			s.HedgePayoffs[t], s.HedgeCosts[t] = hedge.Payoff[t], hedge.Cost[t]
			s.PreTaxIncome[t] += hedge.Payoff[t] - hedge.Cost[t]
			cash += hedge.Payoff[t] - hedge.Cost[t]
		}
		if reinsured {
			s.CededPremiums[t], s.YRTPremiums[t] = a.CededPremiums[t], a.YRTPremiums[t]
			s.CededDeathBenefits[t], s.CededSurrenders[t], s.CededAnnuityPayments[t] = a.CededDeathBenefits[t], a.CededSurrenders[t], a.CededAnnuityPayments[t]
			s.CededAnnuitizationBenefits[t], s.CededRiderClaims[t] = a.CededAnnuitizations[t], a.CededRiderClaims[t]
			s.Allowances[t], s.ModcoAdjustment[t], s.ReserveCredit[t] = a.Allowances[t], a.ModcoAdjustment[t], a.ReserveCredit[t]
			s.RecapturePayments[t], s.InitialPremiums[t], s.CedingCommissions[t] = a.RecapturePayments[t], a.InitialPremiums[t], a.CedingCommissions[t]
			s.NetPremiums[t] = s.Premiums[t] - a.CededPremiums[t] - a.YRTPremiums[t]
			s.NetBenefits[t] -= a.CededDeathBenefits[t] + a.CededSurrenders[t] + a.CededAnnuityPayments[t] + a.CededAnnuitizations[t] + a.CededRiderClaims[t]
			effect := a.ReinsuranceEffect(t)
			s.PreTaxIncome[t] += effect
			cash += effect
		}
		if s.Portfolio != nil {
			// Gains on sales: their own income line, and in the assets.
			if g := s.Portfolio.RecognizedGains[t]; g != 0 {
				s.RealizedGains[t] = g
				s.PreTaxIncome[t] += g
				cash += g
			}
		}
		if loans != nil {
			lc := loans.Netting[t] - loans.NewLoans[t]
			cash += lc
			if cfg.PolicyLoans == LoansAsset {
				s.PolicyLoanInterest[t], s.PolicyLoansToPaidUp[t] = loans.InterestAccrued[t], loans.PaidUpConversion[t]
				s.PreTaxIncome[t] += s.PolicyLoanInterest[t] - s.PolicyLoansToPaidUp[t]
				s.LoanWriteOffs[t] = loans.WriteOff[t] // the fall in the loan asset
			} else {
				s.PolicyLoanCashFlows[t] = lc
				s.PreTaxIncome[t] += lc
				// The write-off's fall in the offset is its own line, not
				// an increase in reserves; a balance the reserve values
				// (pv_cash_flows) is released inside the increase in
				// reserves, so only the rest is shown.
				wo := loans.WriteOff[t] - loans.WriteOffInReserve[t]
				s.IncreaseInReserves[t] -= wo
				s.PreTaxIncome[t] += wo
				s.LoanWriteOffs[t] = wo
			}
			s.PreTaxIncome[t] -= s.LoanWriteOffs[t]
			loanAssetBOM = s.PolicyLoans[t]
		}
		s.Reserves[t] = reservesEOM
		if taxed {
			s.TaxReserves[t] = cfg.TaxReserveFactor * s.taxBasis(t)
			s.TaxableIncome[t] = cfg.taxable(s.PreTaxIncome[t], s.taxBasis(t)-s.taxBasis(t-1))
			s.IncomeTax[t] = cfg.TaxRate * s.TaxableIncome[t]
			s.NetIncome[t] = s.PreTaxIncome[t] - s.IncomeTax[t]
			cash -= s.IncomeTax[t]
		}
		assets += cash
		s.Assets[t] = assets
		if loans != nil {
			s.Assets[t] += s.PolicyLoans[t]
		}
		s.Surplus[t] = s.Assets[t] - reservesEOM
		if par != nil {
			s.Surplus[t] -= par.Accumulations[t]
			accBOM = par.Accumulations[t]
		}
		reservesBOM = reservesEOM
	}
	return s, nil
}

// taxBasis is the reserves the income tax is figured on at the end of
// month t (t = -1: the valuation date): the reserves carried with any
// policy loan balance taken off them (liability_offset) added back, so
// that the loans' presentation leaves the tax as it is. Reserves[t] must
// be set.
func (s *Statement) taxBasis(t int) float64 {
	if t < 0 {
		return s.OpeningReserves + s.OpeningLoanOffset
	}
	r := s.Reserves[t]
	if s.LoanOffset != nil {
		r += s.LoanOffset[t]
	}
	return r
}

// taxable is a month's taxable income: its pre-tax income with the
// increase in the tax basis (taxBasis), taken off in it through the
// reserves carried, replaced by the increase in the tax reserve
// (TaxReserveFactor × the tax basis).
func (c *Config) taxable(preTax, increaseInReserves float64) float64 {
	return preTax + (1-c.TaxReserveFactor)*increaseInReserves
}

// taxFlow is the income tax of the liabilities a (nil for none) as the
// asset projection's month-end cash flow (assets.Options.MonthEndCashFlow):
// less the tax rate times the month's taxable income, which is a's but for
// the projection's own net investment income and recognized gains, known
// only once the month has traded. Nil without a tax rate.
func (c *Config) taxFlow(a *projection.Aggregate, periodStarts []time.Time, n int) (func(t int, r *assets.Result) float64, error) {
	if c.TaxRate == 0 {
		return nil, nil
	}
	base := make([]float64, n) // taxable income before investment income and gains
	if a != nil {
		// The statement on the NIER basis at a rate of 0: no investment
		// income, so its pre-tax income is every other line.
		cp := *c
		cp.InvestmentIncome, cp.NIER, cp.NIERByLine, cp.Assets, cp.Segments, cp.TaxRate = IncomeNIER, 0, nil, nil, nil, 0
		cp.NIERTable, cp.NIERSchedule = "", nil
		st, err := build(projection.TotalGroup, a, periodStarts, &cp, 0, 0.5, nil)
		if err != nil {
			return nil, err
		}
		for t := range base {
			base[t] = c.taxable(st.PreTaxIncome[t], st.taxBasis(t)-st.taxBasis(t-1))
		}
	}
	return func(t int, r *assets.Result) float64 {
		return -c.TaxRate * (base[t] + r.NetInvestmentIncome[t] + r.RecognizedGains[t])
	}, nil
}

// netFlow is month t of n's net cash flow paid at τ, earning investment
// income from then: premiums less benefits, expenses, commissions net of
// chargebacks, living rider claims and cash dividends, plus the policy loan
// cash and the reinsurance effect but for its settlements and the modco
// adjustment. Those are timed as the ceded PVs time them
// (projection.CashFlows.cededPresentValues): the modco adjustment and a
// recapture payment are paid at the end of the month and earn nothing; a
// treaty's inception (ceding commission less initial premium), and the
// recapture of a policy ceded at the valuation date and recaptured from
// month 0 (Aggregate.OpeningRecapturePayments, which replaces its opening
// reserve credit), are settled at the start, returned as start to earn the
// whole month. The lapse at the
// horizon, paid at the end of the last month, earns nothing and is left out,
// and so is the treaties' share of it, recovered then.
func (s *Statement) netFlow(a *projection.Aggregate, par *projection.ParAggregate, t, n int) (flow, start float64) {
	flow = a.Net(t)
	if s.Reinsured {
		start = a.CedingCommissions[t] - a.InitialPremiums[t]
		flow += a.ReinsuranceEffect(t) - a.ModcoAdjustment[t] - a.RecapturePayments[t] - start
		if t == 0 { // a recapture from month 0 replaces the opening reserve credit: at the start
			start += a.OpeningRecapturePayments
		}
	}
	if par != nil {
		flow -= par.DividendsCash[t]
	}
	if t == n-1 {
		flow += a.Horizon.Paid - a.Horizon.LoanNetting
		if s.Reinsured {
			flow -= a.Horizon.CededPaid
		}
	}
	return flow, start
}

// parMonth restates month t's income lines for participating business
// (PreTaxIncome, from the aggregate's lines, is restated with them):
//   - premiums gross of the premium reductions, which are dividends;
//   - policyholder dividends = cash dividends + premium reductions +
//     dividends credited to accumulations + accumulation interest +
//     post-mortem dividends. PUA purchases are not dividends paid: the
//     additions' cost is in the benefits and reserves;
//   - death benefits and surrenders without the accumulation payouts (they
//     draw down the accumulation liability) and the post-mortem dividends
//     (in policyholder dividends);
//   - the increase in reserves carried, which are without the
//     accumulations: the accumulation balance moves by credits + interest −
//     payouts, outside income.
//
// The pre-tax income is unchanged but for the cash dividends, now outgo:
// the restatement moves amounts between lines.
func (s *Statement) parMonth(p *projection.ParAggregate, t int) {
	// Interim bonuses are written with the post-mortem dividends, but are
	// benefits: they stay in death benefits.
	pm, accDeath := p.PostMortemDividends[t]-p.InterimBonuses[t], p.AccumulationDeathPayouts[t]
	s.Premiums[t] += p.PremiumReductions[t]
	s.PolicyholderDividends[t] = p.DividendsCash[t] + p.PremiumReductions[t] + p.DividendsToAccumulation[t] + p.AccumulationInterest[t] + pm
	s.TerminalDividends[t] = p.TerminalDividends[t]
	s.DeathBenefits[t] -= accDeath + pm
	s.Surrenders[t] -= p.AccumulationPayouts[t] - accDeath
	s.DividendAccumulations[t] = p.Accumulations[t]
	s.PreTaxIncome[t] = s.Premiums[t] + s.InvestmentIncome[t] - s.PolicyholderDividends[t] - s.DeathBenefits[t] - s.Surrenders[t] -
		s.Expenses[t] - s.Commissions[t] - s.IncreaseInReserves[t] - s.AnnuityPayments[t] - s.AnnuitizationBenefits[t]
}

// ForLine is the config for a line's own statements: with the line's own
// earned rate (nier_by_line) in place of NIER, else c itself.
func (c *Config) ForLine(line string) *Config {
	r, ok := c.NIERByLine[line]
	if !ok {
		return c
	}
	cp := *c
	cp.NIER, cp.NIERByLine, cp.NIERTable, cp.NIERSchedule = r, nil, "", nil
	return &cp
}

// ForLineFolder returns the config for the statements of a line's own
// folder (LineFolder).
func (c *Config) ForLineFolder() *Config {
	cp := *c
	cp.LineFolder = true
	return &cp
}

// OwnRate reports whether some line of lines earns its own rate.
func (c *Config) OwnRate(lines []string) bool {
	for _, l := range lines {
		if _, ok := c.NIERByLine[l]; ok {
			return true
		}
	}
	return false
}

// CheckLines refuses a nier_by_line name that is not a line of the
// projection (lines: every line's name).
func (c *Config) CheckLines(lines []string) error {
	var unknown []string
	for _, l := range slices.Sorted(maps.Keys(c.NIERByLine)) {
		if !slices.Contains(lines, l) {
			unknown = append(unknown, l)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("%s: nier_by_line names %s, not a line of the projection (lines %s)", c.SourceFile, strings.Join(unknown, ", "), strings.Join(lines, ", "))
	}
	return nil
}

// IncomeBasis describes the investment income basis for run logs.
func (c *Config) IncomeBasis() string {
	if c.InvestmentIncome == IncomeAssetPortfolio && c.Assets == nil {
		return "asset portfolio (the projection's pool)"
	}
	if c.InvestmentIncome == IncomeAssetPortfolio {
		// A pool's holdings files (several: comma-separated, their hash
		// combined); its portfolios and strategy are in the run log.
		return fmt.Sprintf("asset portfolio %s (%d bonds, sha256 %.12s)", c.Assets.InforceFile, len(c.Assets.Bonds), c.Assets.InforceSHA256)
	}
	basis := fmt.Sprintf("NIER %.2f%%", c.NIER*100)
	if c.NIERSchedule != nil {
		basis = "NIER by projection year (" + c.NIERTable + ")"
	} else if c.NIERTable != "" {
		basis += " (" + c.NIERTable + ")"
	}
	for _, l := range slices.Sorted(maps.Keys(c.NIERByLine)) {
		basis += fmt.Sprintf("; %s %.2f%%", l, c.NIERByLine[l]*100)
	}
	return basis
}

// TaxBasis describes the income tax for run logs; "" without a tax rate.
func (c *Config) TaxBasis() string {
	if c.TaxRate == 0 {
		return ""
	}
	return fmt.Sprintf("income tax %.2f%%, tax reserve %.2f%% of the reserves", c.TaxRate*100, c.TaxReserveFactor*100)
}

// EarnedRates returns the annual effective earned rate for each of months
// projection months, for crediting that follows the portfolio (crediting
// method earned) on the NIER basis: the NIER every month, or its table's
// rate for the projection year of the month. On the asset
// portfolio basis the crediting reads the company pool's earned rate,
// solved over the run (internal/runner/earnedrate.go), so it is an error
// here.
func (c *Config) EarnedRates(months int) ([]float64, error) {
	if c.InvestmentIncome == IncomeAssetPortfolio {
		return nil, errors.New("on asset_portfolio financials the earned rate is the asset pool's, solved over the run, not given by the financials")
	}
	out := make([]float64, months)
	for t := range out {
		out[t] = c.nierOfYear(t/12 + 1)
	}
	return out, nil
}

// CheckValuationDate reports whether an asset portfolio, if any, is as at
// the projection's valuation date.
func (c *Config) CheckValuationDate(d time.Time) error {
	if c.InvestmentIncome != IncomeAssetPortfolio || c.Assets == nil || c.Assets.ValuationDate.Equal(d) {
		return nil
	}
	return fmt.Errorf("%s: asset valuation_date %s differs from the projection valuation date %s",
		c.Assets.SourceFile, c.Assets.ValuationDate.Format(yamlx.DateLayout), d.Format(yamlx.DateLayout))
}

// portfolioIncome projects the asset portfolio and returns the group's net
// investment income for month t+1. The company's ALL gets the portfolio's
// income, with the liability cash flows going to its cash; other groups,
// and a line folder's ALL (Config.LineFolder), get the stand-alone
// portfolio's earned rate on their reserves.
func (s *Statement) portfolioIncome(a *projection.Aggregate, cfg *Config, initialSurplus float64) (func(t int, reservesBOM, start, flow float64) float64, error) {
	if cfg.Assets == nil {
		return nil, errNoPool
	}
	n := a.Len()
	total := s.Group == projection.TotalGroup && !cfg.LineFolder
	if total && len(cfg.Segments) > 0 {
		return s.segmentIncome(a, cfg, initialSurplus)
	}
	portfolio := cfg.Assets
	opt := assets.Options{ValuationDate: s.PeriodStart[0].AddDate(0, 0, -1), Months: n, MarketValues: total}
	if total {
		opt.LiabilityCashFlow = LiabilityNetCashFlows(a)
		var err error
		if opt.MonthEndCashFlow, err = cfg.taxFlow(a, s.PeriodStart, n); err != nil {
			return nil, err
		}
		opening := 0.0
		for i := range cfg.Assets.Bonds {
			b := &cfg.Assets.Bonds[i]
			opening += b.BookValue + b.AccruedInterest()
		}
		if to := portfolio.ScaleTo; to == assets.ScaleLiabilities || to == assets.ScaleLiabilitiesPlusSurplus {
			target := s.OpeningLiabilities()
			if to == assets.ScaleLiabilitiesPlusSurplus {
				target += initialSurplus
			}
			if !(opening > 0) || !(target > 0) {
				return nil, fmt.Errorf("%s: opening_assets.scale_to %s: cannot scale holdings of %.2f to %.2f", portfolio.SourceFile, to, opening, target)
			}
			portfolio = portfolio.Scale(target / opening)
			s.OpeningAssetScale = portfolio.OpeningScale
			s.Notes = append(s.Notes, fmt.Sprintf("opening assets scaled by %.10f (opening_assets.scale_to %s): holdings %.2f to %.2f", portfolio.OpeningScale, to, opening, target))
			opening = target
		}
		opt.OpeningCash = s.OpeningLiabilities() + initialSurplus - opening
		if err := s.checkOpeningCash(portfolio, opt.OpeningCash, s.OpeningLiabilities()); err != nil {
			return nil, err
		}
		opt.SnapshotMonths = s.YearEndMonths()
		if m := cfg.RollMonth; m > 0 && !slices.Contains(opt.SnapshotMonths, m) {
			opt.SnapshotMonths = append(opt.SnapshotMonths, m)
		}
	}
	if !total {
		r, err := cfg.standalone(opt.ValuationDate, n)
		if err != nil {
			return nil, err
		}
		return func(t int, reservesBOM, _, _ float64) float64 { return reservesBOM * r.EarnedRate(t) }, nil
	}
	r, err := assets.Project(portfolio, opt)
	if err != nil {
		return nil, err
	}
	s.Portfolio = r
	copy(s.InvestmentExpenses, r.InvestmentExpenses)
	copy(s.DefaultLosses, r.DefaultLosses)
	return func(t int, _, _, _ float64) float64 { return r.NetInvestmentIncome[t] }, nil
}

// LiabilityNetCashFlows is the liability net cash flow the asset portfolio
// receives each month, index t for month t+1: the aggregate's net cash flow
// (Aggregate.Net), after reinsurance when it has treaties
// (NetCashFlowAfterReinsurance), less cash dividends on participating
// business. The company's ALL projection (portfolioIncome) and the asset
// solve (internal/runner/assetsolve.go) both read it.
func LiabilityNetCashFlows(a *projection.Aggregate) []float64 {
	n := a.Len()
	par := a.Par != nil && a.Par.Participating // Statement.Par
	out := make([]float64, n)
	for t := range n {
		out[t] = a.Net(t)
		if a.ByTreaty != nil {
			out[t] = a.NetCashFlowAfterReinsurance(t)
		}
		if par {
			out[t] -= a.CashDividends(t)
		}
	}
	return out
}

// largeOpeningCash is the share of the opening liabilities above which
// opening cash (either way) is noted in the run log.
const largeOpeningCash = 0.05

// checkOpeningCash refuses negative opening cash that would cost nothing
// (no cash.borrowing_rate and no cash.rate, whatever the strategy) and
// notes opening cash larger than largeOpeningCash of the liabilities liab
// (any opening cash, as an amount alone, when there are no liabilities).
func (s *Statement) checkOpeningCash(a *assets.Config, cash, liab float64) error {
	if cash < 0 && a.Cash.BorrowingRate == nil {
		return fmt.Errorf("%s: opening cash is %.2f (opening liabilities + initial_surplus − the holdings' book value and accrued interest): give cash.borrowing_rate (or cash.rate), or opening_assets.scale_to",
			a.SourceFile, cash)
	}
	switch {
	case liab == 0 && cash != 0: // no share of nothing: the amount alone
		s.Notes = append(s.Notes, fmt.Sprintf("opening cash is %.2f with no opening liabilities: the holdings do not match the liabilities (opening_assets.scale_to scales them)",
			cash))
	case math.Abs(cash) > largeOpeningCash*math.Abs(liab):
		s.Notes = append(s.Notes, fmt.Sprintf("opening cash is %.2f, %.1f%% of the opening liabilities %.2f: the holdings do not match the liabilities (opening_assets.scale_to scales them)",
			cash, 100*cash/liab, liab))
	}
	return nil
}

// YearEndMonths are the valuation date (0) and the last projected month of
// each calendar year (1, 2, ...): the months of the annual balance sheets.
func (s *Statement) YearEndMonths() []int {
	out := []int{0}
	for t := range s.PeriodStart {
		if t == len(s.PeriodStart)-1 || s.PeriodStart[t+1].Year() != s.PeriodStart[t].Year() {
			out = append(out, t+1)
		}
	}
	return out
}

// ForScenario returns the config for interest rate scenario sc of a
// multi-scenario run: with an asset portfolio, the portfolio on that
// scenario (assets.Config.ForScenario); otherwise c.
func (c *Config) ForScenario(sc int) (*Config, error) {
	if c.InvestmentIncome != IncomeAssetPortfolio || c.Assets == nil {
		return c, nil
	}
	a, err := c.Assets.ForScenario(sc)
	if err != nil || a == c.Assets {
		return c, err
	}
	cp := *c
	cp.Assets = a
	cp.alone = &standaloneCache{}
	return &cp, nil
}

// Year is a calendar-year income statement with the balance sheet at its end.
type Year struct {
	Year                                                                                                           int
	Months                                                                                                         int
	AsOf                                                                                                           time.Time // last day of the last month in the year
	Premiums, InvestmentIncome, DeathBenefits, Surrenders, Expenses, Commissions, IncreaseInReserves, PreTaxIncome float64
	AnnuityPayments, RealizedGains, RiderClaims                                                                    float64
	AnnuitizationBenefits, CededAnnuitizationBenefits, CededRiderClaims                                            float64
	CommissionChargebacks                                                                                          float64
	HedgePayoffs, HedgeCosts                                                                                       float64
	CededPremiums, YRTPremiums, NetPremiums, CededDeathBenefits, CededSurrenders, CededAnnuityPayments             float64
	NetBenefits, Allowances, ModcoAdjustment                                                                       float64
	RecapturePayments, InitialPremiums, CedingCommissions                                                          float64
	Assets, Reserves, Surplus                                                                                      float64
	GrossReserves, ReserveCredit                                                                                   float64
	PolicyholderDividends, TerminalDividends, DividendAccumulations                                                float64
	Liabilities                                                                                                    float64
	// Policy loans: the income lines, summed, and the balances at the end.
	PolicyLoanInterest, PolicyLoansToPaidUp, PolicyLoanCashFlows float64
	LoanWriteOffs                                                float64
	PolicyLoans, LoanOffset                                      float64
	// With an asset portfolio (Statement.AssetLines), the balance sheet's
	// asset lines at the end; zero without one.
	BondsBook, AccruedInterest, Cash, Borrowings, MarketValue float64
	// OpeningSurplus is the capital and surplus at the start of the year
	// (the end of the year before, or the valuation date).
	OpeningSurplus float64
	// Income tax (zero without a tax rate): the income lines, summed, and
	// the tax reserve at the end.
	TaxableIncome, IncomeTax, NetIncome float64
	TaxReserves                         float64
}

// OpeningYear is the balance sheet at the valuation date as a Year with no
// months: the Opening* fields, with the asset lines at the valuation date.
// Its income lines are zero.
func (s *Statement) OpeningYear() Year {
	y := Year{Assets: s.OpeningAssets, Reserves: s.OpeningReserves, Surplus: s.OpeningSurplus,
		GrossReserves: s.OpeningGrossReserves, ReserveCredit: s.OpeningReserveCredit,
		DividendAccumulations: s.OpeningDividendAccumulations, Liabilities: s.OpeningLiabilities(),
		PolicyLoans: s.OpeningPolicyLoans, LoanOffset: s.OpeningLoanOffset, OpeningSurplus: s.OpeningSurplus}
	if len(s.PeriodStart) > 0 {
		y.Year, y.AsOf = s.PeriodStart[0].Year(), s.PeriodStart[0].AddDate(0, 0, -1)
	}
	y.BondsBook, y.AccruedInterest, y.Cash, y.Borrowings, y.MarketValue, _ = s.AssetLines(-1)
	y.TaxReserves = s.OpeningTaxReserves
	return y
}

// Month is month t (0-based) as a one-month Year: its income lines, and the
// balance sheet at its end. Year is the month's calendar year.
func (s *Statement) Month(t int) Year {
	y := Year{Year: s.PeriodStart[t].Year(), Months: 1, AsOf: projection.AddMonths(s.PeriodStart[0], t+1).AddDate(0, 0, -1), OpeningSurplus: s.OpeningSurplus}
	if t > 0 {
		y.OpeningSurplus = s.Surplus[t-1]
	}
	y.Premiums = s.Premiums[t]
	y.InvestmentIncome = s.InvestmentIncome[t]
	y.DeathBenefits = s.DeathBenefits[t]
	y.Surrenders = s.Surrenders[t]
	y.AnnuityPayments = s.AnnuityPayments[t]
	y.AnnuitizationBenefits = s.AnnuitizationBenefits[t]
	y.CededAnnuitizationBenefits = s.CededAnnuitizationBenefits[t]
	y.CededRiderClaims = s.CededRiderClaims[t]
	y.Expenses = s.Expenses[t]
	y.Commissions = s.Commissions[t]
	y.IncreaseInReserves = s.IncreaseInReserves[t]
	y.PreTaxIncome = s.PreTaxIncome[t]
	y.RealizedGains = s.RealizedGains[t]
	y.RiderClaims = s.RiderClaims[t]
	y.CommissionChargebacks = s.CommissionChargebacks[t]
	if s.HedgePayoffs != nil { // the hedge's columns, made only with it (Hedged)
		y.HedgePayoffs, y.HedgeCosts = s.HedgePayoffs[t], s.HedgeCosts[t]
	}
	y.CededPremiums = s.CededPremiums[t]
	y.YRTPremiums = s.YRTPremiums[t]
	y.NetPremiums = s.NetPremiums[t]
	y.CededDeathBenefits = s.CededDeathBenefits[t]
	y.CededSurrenders = s.CededSurrenders[t]
	y.CededAnnuityPayments = s.CededAnnuityPayments[t]
	y.NetBenefits = s.NetBenefits[t]
	y.Allowances = s.Allowances[t]
	y.ModcoAdjustment = s.ModcoAdjustment[t]
	y.RecapturePayments = s.RecapturePayments[t]
	y.InitialPremiums = s.InitialPremiums[t]
	y.CedingCommissions = s.CedingCommissions[t]
	y.PolicyholderDividends = s.PolicyholderDividends[t]
	y.TerminalDividends = s.TerminalDividends[t]
	y.Assets, y.Reserves, y.Surplus = s.Assets[t], s.Reserves[t], s.Surplus[t]
	y.GrossReserves, y.ReserveCredit = s.GrossReserves[t], s.ReserveCredit[t]
	y.DividendAccumulations, y.Liabilities = s.DividendAccumulations[t], s.Liabilities(t)
	if s.Loans {
		y.PolicyLoanInterest = s.PolicyLoanInterest[t]
		y.PolicyLoansToPaidUp = s.PolicyLoansToPaidUp[t]
		y.PolicyLoanCashFlows = s.PolicyLoanCashFlows[t]
		y.LoanWriteOffs = s.LoanWriteOffs[t]
		y.PolicyLoans, y.LoanOffset = s.PolicyLoans[t], s.LoanOffset[t]
	}
	y.BondsBook, y.AccruedInterest, y.Cash, y.Borrowings, y.MarketValue, _ = s.AssetLines(t)
	if s.Taxed {
		y.TaxableIncome, y.IncomeTax, y.NetIncome, y.TaxReserves = s.TaxableIncome[t], s.IncomeTax[t], s.NetIncome[t], s.TaxReserves[t]
	}
	return y
}

// add rolls month m into the year: the income lines are summed, and the
// balance sheet is m's (the year's end so far).
func (y *Year) add(m Year) {
	y.Months++
	y.AsOf = m.AsOf
	y.Premiums += m.Premiums
	y.InvestmentIncome += m.InvestmentIncome
	y.DeathBenefits += m.DeathBenefits
	y.Surrenders += m.Surrenders
	y.AnnuityPayments += m.AnnuityPayments
	y.AnnuitizationBenefits += m.AnnuitizationBenefits
	y.CededAnnuitizationBenefits += m.CededAnnuitizationBenefits
	y.CededRiderClaims += m.CededRiderClaims
	y.Expenses += m.Expenses
	y.Commissions += m.Commissions
	y.IncreaseInReserves += m.IncreaseInReserves
	y.PreTaxIncome += m.PreTaxIncome
	y.RealizedGains += m.RealizedGains
	y.RiderClaims += m.RiderClaims
	y.CommissionChargebacks += m.CommissionChargebacks
	y.HedgePayoffs += m.HedgePayoffs
	y.HedgeCosts += m.HedgeCosts
	y.CededPremiums += m.CededPremiums
	y.YRTPremiums += m.YRTPremiums
	y.NetPremiums += m.NetPremiums
	y.CededDeathBenefits += m.CededDeathBenefits
	y.CededSurrenders += m.CededSurrenders
	y.CededAnnuityPayments += m.CededAnnuityPayments
	y.NetBenefits += m.NetBenefits
	y.Allowances += m.Allowances
	y.ModcoAdjustment += m.ModcoAdjustment
	y.RecapturePayments += m.RecapturePayments
	y.InitialPremiums += m.InitialPremiums
	y.CedingCommissions += m.CedingCommissions
	y.PolicyholderDividends += m.PolicyholderDividends
	y.TerminalDividends += m.TerminalDividends
	y.PolicyLoanInterest += m.PolicyLoanInterest
	y.PolicyLoansToPaidUp += m.PolicyLoansToPaidUp
	y.PolicyLoanCashFlows += m.PolicyLoanCashFlows
	y.LoanWriteOffs += m.LoanWriteOffs
	y.Assets, y.Reserves, y.Surplus = m.Assets, m.Reserves, m.Surplus
	y.GrossReserves, y.ReserveCredit = m.GrossReserves, m.ReserveCredit
	y.DividendAccumulations, y.Liabilities = m.DividendAccumulations, m.Liabilities
	y.PolicyLoans, y.LoanOffset = m.PolicyLoans, m.LoanOffset
	y.BondsBook, y.AccruedInterest, y.Cash, y.Borrowings, y.MarketValue = m.BondsBook, m.AccruedInterest, m.Cash, m.Borrowings, m.MarketValue
	y.TaxableIncome += m.TaxableIncome
	y.IncomeTax += m.IncomeTax
	y.NetIncome += m.NetIncome
	y.TaxReserves = m.TaxReserves
}

// Annual rolls the months up by calendar year.
func (s *Statement) Annual() []Year {
	var out []Year
	for t := 0; t < s.Len(); t++ {
		m := s.Month(t)
		if len(out) == 0 || out[len(out)-1].Year != m.Year {
			out = append(out, Year{Year: m.Year, OpeningSurplus: m.OpeningSurplus})
		}
		out[len(out)-1].add(m)
	}
	return out
}

// FileShape is a zero value of the struct a financials file decodes into,
// for the GUI's document schema (which reads its yaml tags).
func FileShape() any { return configFile{} }
