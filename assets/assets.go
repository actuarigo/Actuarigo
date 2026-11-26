// =============================================================================
// ASSETS:             Corporate bonds, fixed and floating rate (floaters with
//
//	optional caps and floors) and zero coupons; sinking funds
//	and principal schedules (sinks.go); no calls, make-whole,
//	PIK or other options (calls: a Go hook only, CallRule,
//	hooks.go)
//
// VALUATION BASIS:    Book value by the effective interest (constant yield)
//
//	method for fixed bonds and straight-line amortisation
//	for floaters; market value by discounting remaining
//	cash flows at the scenario curve + a spread calibrated
//	to the input market value
//
// REGULATORY REGIME:  None (an asset cash flow model; the statements that
//
//	use it carry their own regime)
//
// CONFIG:             config/assets.yaml, in-force in a CSV it names
// STATUS:             First draft for review — see "Simplifications".
// =============================================================================
//
// Package assets projects an in-force asset portfolio month by month: par,
// book and market values, accrued interest, coupons, maturities, investment
// expenses and default losses. The financial statements use it in place of a
// fixed net investment earned rate (NIER) on reserves when financials.yaml
// says investment_income: asset_portfolio.
//
// Month t (1, 2, ...) runs from the day after the valuation date plus t-1
// months to the day before that date plus t months, as in the liability
// projection. For each holding, at the start of month t:
//
//	par decrement default:  loss = q × (book value + accrued interest);
//	                        par, book value and accrued interest × (1 − q)
//	investment expense    = investment_expense / 12 × book value
//
// then over the month:
//
//	accrual (interest)    = par × coupon rate / 12
//	amortisation          = fixed: book value × j − accrual, j the monthly
//	                        book yield; floater: (par − book value) / months
//	                        to maturity, including this one
//	coupon paid           = par × coupon rate / frequency, in the month that
//	                        holds a coupon date (reduces accrued interest)
//	principal paid        = par, in the month that holds the maturity date
//	haircut default:      cash received = (coupon + principal) × (1 − q)^(t − p),
//	                        p the purchase month (0 for a holding), loss = the rest
//
//	net investment income = accrual + amortisation − investment expense
//	                        − default loss + cash interest − borrowing cost
//	                        − transaction costs
//
// with q = 1 − (1 − default rate)^(1/12). Both default methods give the same
// expected cash: par decrement recognises the loss as the holding shrinks,
// haircut keeps the holding at its contractual par and book value and
// recognises the loss when each payment arrives short (so most of it at
// maturity).
//
// Cash is the opening cash plus asset and liability cash flows. It earns
// cash.rate on a positive balance and pays cash.borrowing_rate on a negative
// one (see cash.go); with no cash block it earns nothing. At the end of each
// month the strategy (strategy.go) trades: it sells to cover a shortfall,
// rebalances and invests cash in templates (templates.go), and the engine
// executes the trades (trade.go). Year-end snapshots carry the holdings and
// the ALM analytics (snapshot.go, analytics.go).
//
// Simplifications to review:
//   - Coupon rates are nominal annual rates paid frequency times a year and
//     accrued evenly by month; accrued interest at the valuation date is the
//     row's accrued_interest, else counts
//     whole months since the last coupon date.
//   - A floater resets at the start of each coupon period to the scenario rate
//     at its index tenor at that time + spread, within its floor and cap
//     when given (no reset lag, lookback or day count);
//     the current period pays the input coupon_rate.
//   - Default rates are net of recoveries, per asset (its default_rate, else
//     defaults.by_rating for its rating, else defaults.rate); there is no
//     rating migration.
//   - Market value (statements use book value; sales use market value)
//     discounts contractual cash flows, ignoring defaults; future floater
//     resets are valued at the curve's forward index rates (forward).
//   - Trades (trade.go) buy at par (a template's par-yield coupon on the
//     curve + its spread; repriced from the spread table at the remaining
//     term) and sell pro rata at market value;
//     realised gains are recognised at once (realised_gains: immediate; a
//     deferring treatment, RealisedGainsTreatment, is a Go hook only, and
//     realised_gains: hook is an error: no IMR built). No AVR, no taxes. One
//     strategy for the whole portfolio (no segmentation by line).
package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Default methods.
const (
	DefaultHaircut      = "haircut"       // cut each payment by the cumulative default probability
	DefaultParDecrement = "par_decrement" // write off a share of par each month
	// DefaultNominalByYear writes par off as par_decrement does, at a rate
	// by rating and projection year from default cost tables (EB1b,
	// defaultcosts.go): the BMA's method 1.B.
	DefaultNominalByYear = "nominal_by_year"
	// DefaultVM20 writes par off as par_decrement does, at VM-20's total
	// annual default cost factor (9.F.1, US2a, vm20costs.go): the baseline
	// from Table A, the spread related factor from Tables F/G and H/I, and
	// the maximum net spread adjustment, by PBR credit rating and WAL.
	DefaultVM20 = "vm20"
)

// costMethod reports a default method read from default cost tables
// (DefaultCosts): nominal_by_year or vm20.
func costMethod(m string) bool { return m == DefaultNominalByYear || m == DefaultVM20 }

// Opening asset scaling (opening_assets.scale_to).
const (
	ScaleNone                   = "none"                     // the holdings as given
	ScaleLiabilities            = "liabilities"              // to the opening liabilities
	ScaleLiabilitiesPlusSurplus = "liabilities_plus_surplus" // to the opening liabilities + initial_surplus
)

// ScaleTargets are the opening_assets.scale_to values.
var ScaleTargets = []string{ScaleNone, ScaleLiabilities, ScaleLiabilitiesPlusSurplus}

// Config holds the asset assumptions and the in-force portfolio.
type Config struct {
	ValuationDate     time.Time
	InvestmentExpense float64 // annual rate on book value
	DefaultRate       float64 // annual default rate, net of recoveries, for an asset with no rate of its own or by rating
	DefaultsByRating  map[string]float64
	// DefaultScalars is defaults.scalar_by_projection_year: the multiplier
	// of every annual default rate in projection year y at index y−1, the
	// last carried forward; nil when absent or every value is 1.
	DefaultScalars []float64
	RatingScheme   string       // RatingsLetters, RatingsNAIC, or "" for no ratings
	Spreads        *SpreadTable // new-money spreads by rating and years to maturity, or nil
	Templates      []Template   // bonds a strategy can buy
	DefaultMethod  string       // DefaultHaircut, DefaultParDecrement or DefaultNominalByYear
	// DefaultCosts are the default cost tables under DefaultNominalByYear
	// (defaultcosts.go); nil under the other methods.
	DefaultCosts        *DefaultCosts
	Strategy            StrategySpec // reinvestment, purchases and sales
	Cash                Cash         // interest on cash, borrowing cost, the balance kept
	TransactionCostsBps float64      // on par bought and sold, in basis points
	RealisedGains       string       // GainsImmediate from YAML; GainsHook only when set in Go
	// ScaleTo is opening_assets.scale_to: what the statements scale the
	// holdings to at the valuation date (Scale), or ScaleNone.
	ScaleTo string
	// OpeningScale is the factor Scale applied (0 for a config not scaled).
	OpeningScale float64

	// InterestRates is the scenario file floaters and market values read,
	// or nil (market values then discount at a level yield).
	InterestRates *scenarios.InterestRates
	Scenario      int // scenario number in InterestRates, from 1

	Bonds []Bond // in-force holdings, calibrated (see Bond); external assets among them (external.go)

	// External is external_cashflows: the cash flow file of the external
	// assets, or nil for none.
	External *externalFile

	// HasAssetClass reports whether some holding or template gives an
	// asset_class: the outputs then report by class.
	HasAssetClass bool
	// HasStatementSchedule reports whether some holding's row gives a
	// statement_schedule: asset_holdings_eoy.csv then reports it (a blank
	// everywhere writes the file without it).
	HasStatementSchedule bool

	// Portfolios are the names of the portfolios the holdings belong to,
	// in order: a pool's (pool.go), or the legacy file's one implicit
	// portfolio. With more than one, the outputs report by portfolio.
	Portfolios []string
	// Pool is what a pool was built from (LoadPool); nil for a legacy file.
	Pool *PoolInfo

	SourceFile, SourceSHA256   string
	InforceFile, InforceSHA256 string

	// alternativeNote is the alternative investment strategy's line (an
	// overlay's WithReinvestmentOf applied: another rules file's reinvest_as: mix, VM-20
	// 7.E.1.g's alternative), in Notes.
	alternativeNote string
	// Warnings are what the run should be told about the file, such as a
	// deprecated scenario key it still accepts.
	Warnings []string
	// source is what the strategy was built from, for an asset overlay
	// (overlay.go); nil for a pool with no strategy file.
	source *configSource
	// forbidExternalSales is an asset overlay's forbid: external_sales
	// (overlay.go): a sale of an external asset is refused by its name.
	forbidExternalSales bool
	// salePriority is set when the pool's portfolios give sale_priority
	// (every one does, or none: checkSaleCoverage); what the strategy buys
	// then needs bought_assets.sale_priority (applyBought).
	salePriority bool
}

// LoadOptions are what a run hands the asset loader beside the file: the
// projection's interest rate scenario file (projection.scenarios.interest),
// which the portfolio reads when ScenarioFromProjection is set, in place of
// its own deprecated interest_scenarios and scenario keys. InterestRates
// may be nil (the projection names no interest file).
type LoadOptions struct {
	InterestRates          *scenarios.InterestRates
	ScenarioFromProjection bool
	// Files, when set, reads the holdings and the external cash flows
	// through the layouts it names, in place of the file's inforce: and
	// external_cashflows.file, which the built-in layouts read (then
	// absent from the file). Set in Go; a model's portfolios name them
	// (LoadPool).
	Files *Files
	// Pool, when set, is the pool a projection selects (LoadPool): the
	// statements' assets when their file names no legacy asset file.
	Pool *PoolSpec
}

// Files are a portfolio's holdings and cash flow files, each read through
// its layout (LoadLayout): bonds, external assets, or both. With external
// assets, Cashflows is their cash flow file, keyed by their asset_id, and
// each one's par is its opening par, which its flows must add up to.
type Files struct {
	Bonds          string // the bond holdings file, or "" for none
	BondLayout     *layout.Layout
	External       string // the external holdings file, or "" for none
	ExternalLayout *layout.Layout
	Cashflows      string // the external assets' cash flow file
	CashflowLayout *layout.Layout
	// Reject, when set, receives each bad row of a file (its path, and the
	// row) and the load goes on without it, as reject_rows does for in-force
	// rows; nil fails the load on bad rows.
	Reject func(file string, r layout.Rejection)
}

// projectionInterestKey is the key the deprecated interest_scenarios moved
// to, in the projection file.
const projectionInterestKey = "projection.scenarios.interest"

// needScenarios is the end of an error saying something reads the interest
// rate scenarios and none are given.
const needScenarios = "so give " + projectionInterestKey + " (or the deprecated interest_scenarios)"

type configFile struct {
	Inforce           *string       `yaml:"inforce"`
	ValuationDate     *string       `yaml:"valuation_date"`
	InvestmentExpense *float64      `yaml:"investment_expense" blank:"0" blankclass:"additive"`
	Defaults          *defaultsFile `yaml:"defaults"`
	Ratings           *struct {
		Scheme *string `yaml:"scheme"`
	} `yaml:"ratings"` // optional
	Spreads           *spreadsFile   `yaml:"spreads"`                                 // optional
	Templates         []templateFile `yaml:"templates"`                               // optional
	InterestScenarios *string        `yaml:"interest_scenarios"`                      // optional
	Scenario          *int           `yaml:"scenario" blank:"1" blankclass:"feature"` // optional; default 1
	Strategy          *strategyFile  `yaml:"strategy"`
	Cash              *cashFile      `yaml:"cash"`                                                 // optional
	TransactionCosts  *float64       `yaml:"transaction_costs_bps" blank:"0" blankclass:"feature"` // optional; default 0
	RealisedGains     *string        `yaml:"realised_gains"`                                       // optional; default immediate
	External          *externalFile  `yaml:"external_cashflows"`                                   // optional; external.go
	OpeningAssets     *struct {
		ScaleTo *string `yaml:"scale_to"`
	} `yaml:"opening_assets"` // optional; default scale_to: none
}

// defaultsFile is defaults: the default rates and how they are taken.
type defaultsFile struct {
	Rate     *float64           `yaml:"rate" blank:"0" blankclass:"rate"`
	Method   *string            `yaml:"method"`
	ByRating map[string]float64 `yaml:"by_rating" blank:"0" blankclass:"feature"`                        // optional
	Scalars  []float64          `yaml:"scalar_by_projection_year" blank:"1" blankclass:"multiplicative"` // optional; default all 1
	// method nominal_by_year's keys (defaultcosts.go); not read under the
	// other methods, and rate, by_rating and scalar_by_projection_year not
	// read under it.
	ExpectedLossTable *string `yaml:"expected_loss_table"` // optional; blank: no expected loss
	DowngradeTable    *string `yaml:"downgrade_table"`     // optional; blank: no downgrade cost
	// ExpectedLossAnnualised and DowngradeAnnualised say whether each table
	// holds annualised rates (the BMA's) or plain annual rates.
	ExpectedLossAnnualised *bool    `yaml:"expected_loss_annualised"`                              // optional; blank: yes (a table by wal_at_valuation: no)
	DowngradeAnnualised    *bool    `yaml:"downgrade_annualised"`                                  // optional; blank: yes (a table by wal_at_valuation: no)
	DowngradeShare         *float64 `yaml:"downgrade_share" blank:"1" blankclass:"multiplicative"` // optional; default 1
	RatingColumns          *string  `yaml:"rating_columns"`                                        // optional; blank: each rating reads its own row
	ReplacesHoldingRates   *bool    `yaml:"replaces_holding_rates"`                                // optional; default no
	// method vm20's tables (vm20costs.go): Table K and the NAIC's
	// published Tables A, F/G and H/I, each a long-format CSV.
	PBRRatingTable      *string `yaml:"pbr_rating_table"`       // VM-20 Table K
	BaselineTable       *string `yaml:"baseline_table"`         // Table A: rating, wal_at_valuation, rate
	CurrentSpreadTable  *string `yaml:"current_spread_table"`   // Tables F and G: rating, wal_at_valuation, spread
	LongTermSpreadTable *string `yaml:"long_term_spread_table"` // Tables H and I: rating, wal_at_valuation, spread
}

// spreadsFile is spreads: the new-money spread tables by rating and years
// to maturity.
type spreadsFile struct {
	// Method is blank (the tables by rating and years to maturity, graded by
	// month) or vm20 (VM-20 9.F.8: Tables F/G and H/I by PBR credit rating
	// and WAL, graded in yearly steps to year four; vm20spreads.go).
	Method        *string `yaml:"method"`
	Table         *string `yaml:"table"`
	LongTermTable *string `yaml:"long_term_table"`                             // optional
	GradeMonths   *int    `yaml:"grade_months" blank:"0" blankclass:"feature"` // required with long_term_table
	// method vm20's: Table K and which row a PBR credit rating reads.
	PBRRatingTable *string `yaml:"pbr_rating_table"` // optional; blank: no rating reads the tables
	RatingColumns  *string `yaml:"rating_columns"`   // optional; blank: each PBR rating reads its own row
}

// strategyParts are what a strategy is made of, as a file gives them: the
// legacy asset file's keys, or a strategy file's (strategyfile.go).
type strategyParts struct {
	spreads          *spreadsFile
	templates        []templateFile
	strategy         *strategyFile
	cash             *cashFile
	transactionCosts *float64
	realisedGains    *string
	// universe are templates read from a purchase universe file (with
	// their weights and buckets), in place of templates; nil without one.
	universe *universe
}

// LoadConfig reads the asset assumptions and the in-force file they name,
// checks every holding and calibrates book yields and market value spreads.
// Unknown or missing keys are errors. The portfolio reads its own
// (deprecated) interest_scenarios: LoadConfigWith with no options.
func LoadConfig(path string) (*Config, error) {
	return LoadConfigWith(path, LoadOptions{})
}

// LoadConfigWith reads the asset assumptions as LoadConfig does, with the
// run's options: in projection mode the portfolio reads the projection's
// interest rate scenarios, on scenario 1 (ForScenario moves it).
func LoadConfigWith(path string, opts LoadOptions) (*Config, error) {
	var f configFile
	yf, err := yamlx.Load(path, &f)
	if err != nil {
		return nil, err
	}
	c := &Config{SourceFile: path, SourceSHA256: yf.SHA256, Scenario: 1}
	resolve := func(p string) string { return yamlx.Rel(path, p) }

	var errs errList
	if f.ValuationDate == nil {
		errs = append(errs, yamlx.Missing("valuation_date", "the as-of date of the in-force file, YYYY-MM-DD"))
	} else if c.ValuationDate, err = yamlx.ParseDate(*f.ValuationDate); err != nil {
		errs.addf("valuation_date %q must be YYYY-MM-DD", *f.ValuationDate)
	} else if err := yamlx.MonthEnd("valuation_date", c.ValuationDate); err != nil {
		errs = append(errs, err)
	}
	errs = append(errs, c.applyExpense(f.InvestmentExpense)...)
	if f.Ratings != nil {
		if f.Ratings.Scheme == nil {
			errs = append(errs, yamlx.Missing("ratings.scheme", RatingsLetters+" or "+RatingsNAIC))
		} else if s, err := yamlx.Choice("ratings.scheme", *f.Ratings.Scheme, RatingsLetters, RatingsNAIC); err != nil {
			errs = append(errs, err)
		} else {
			c.RatingScheme = s
		}
	}
	errs = append(errs, c.applyDefaults(f.Defaults, resolve)...)
	var own *scenarios.InterestRates
	if p := f.InterestScenarios; p != nil && strings.TrimSpace(*p) != "none" && strings.TrimSpace(*p) != "" {
		r, err := scenarios.LoadInterestRates(resolve(strings.TrimSpace(*p)))
		if err != nil {
			errs.addf("interest_scenarios: %w", err)
		} else {
			own = &r
		}
	}
	if !opts.ScenarioFromProjection {
		c.InterestRates = own
		if own != nil {
			c.Warnings = append(c.Warnings, "interest_scenarios is deprecated: name the interest rate scenario file once, as "+projectionInterestKey+", for every line and the asset portfolio")
		}
		if f.Scenario != nil {
			c.Scenario = *f.Scenario
			c.Warnings = append(c.Warnings, "scenario is deprecated: give the scenarios to run as projection.scenarios.run")
			if c.InterestRates == nil {
				errs.addf("scenario is set but interest_scenarios is not")
			}
		}
		if c.InterestRates != nil && (c.Scenario < 1 || c.Scenario > len(c.InterestRates.Scenarios)) {
			errs.addf("scenario %d is not in %s (it has %d)", c.Scenario, c.InterestRates.LayoutFile, len(c.InterestRates.Scenarios))
		}
	} else {
		// The projection's file, on scenario 1; the run moves it to each
		// scenario (ForScenario). A key naming another file never
		// silently changes the world.
		shared := opts.InterestRates
		switch {
		case own == nil:
		case shared == nil:
			errs.addf("interest_scenarios is %s but the projection names no interest rate scenario file (%s); remove the key, or name the file there", own.LayoutFile, projectionInterestKey)
		case own.LayoutSHA256 != shared.LayoutSHA256 || own.DataSHA256 != shared.DataSHA256:
			errs.addf("interest_scenarios is %s but the projection reads %s (%s); remove the key", own.LayoutFile, shared.LayoutFile, projectionInterestKey)
		default:
			c.Warnings = append(c.Warnings, "interest_scenarios is deprecated and ignored: the asset portfolio reads the projection's file ("+projectionInterestKey+"); remove the key")
		}
		if f.Scenario != nil {
			c.Warnings = append(c.Warnings, "scenario is deprecated and ignored: the projection's projection.scenarios.run picks the scenarios; remove the key")
		}
		c.InterestRates = shared
	}
	c.ScaleTo = ScaleNone
	if f.OpeningAssets != nil && f.OpeningAssets.ScaleTo != nil {
		s, err := yamlx.Choice("opening_assets.scale_to", *f.OpeningAssets.ScaleTo, ScaleTargets...)
		if err != nil {
			errs = append(errs, err)
		}
		c.ScaleTo = s
	}
	errs = append(errs, c.applyStrategy(&strategyParts{spreads: f.Spreads, templates: f.Templates, strategy: f.Strategy, cash: f.Cash,
		transactionCosts: f.TransactionCosts, realisedGains: f.RealisedGains}, resolve)...)
	c.source.path = path
	files := opts.Files
	switch {
	case files != nil && f.Inforce != nil:
		errs.addf("inforce is read through the run's holdings layouts here, so remove it")
	case files != nil && f.External != nil && f.External.File != nil:
		errs.addf("external_cashflows.file is read through the run's cash flow layout here, so remove it")
	case files == nil && (f.Inforce == nil || strings.TrimSpace(*f.Inforce) == ""):
		errs = append(errs, yamlx.Missing("inforce", "the holdings CSV, relative to this file"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	var ext *externalFile
	if files != nil {
		if ext, err = c.readFiles(files, f.External); err != nil {
			return nil, err
		}
	} else {
		c.InforceFile = resolve(strings.TrimSpace(*f.Inforce))
		body, err := yamlx.ReadFile(c.InforceFile)
		if err != nil {
			return nil, err
		}
		isum := sha256.Sum256(body)
		c.InforceSHA256 = hex.EncodeToString(isum[:])
		var warnings []string
		if c.Bonds, warnings, err = readLegacyHoldings(body); err != nil {
			return nil, fmt.Errorf("%s: %w", c.InforceFile, err)
		}
		c.Warnings = append(c.Warnings, warnings...)
		if ext, err = c.readLegacyExternal(f.External, resolve); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	var rerrs []error
	for i, b := range c.Bonds {
		if b.Rating == "" {
			continue
		}
		if c.RatingScheme == "" {
			rerrs = append(rerrs, fmt.Errorf("asset %s has a rating, so give ratings.scheme in %s", b.ID, path))
		} else if r, err := checkRating(c.RatingScheme, b.Rating); err != nil {
			rerrs = append(rerrs, fmt.Errorf("asset %s: %w", b.ID, err))
		} else {
			c.Bonds[i].Rating = r
		}
	}
	if err := errors.Join(rerrs...); err != nil {
		return nil, fmt.Errorf("%s: %w", c.InforceFile, err)
	}
	name := LegacyPortfolioName(c.InforceFile)
	c.Portfolios = []string{name}
	for i := range c.Bonds {
		c.Bonds[i].Portfolio = name
	}
	c.setLabels()
	var reject func(*Bond, string)
	rejected := map[string]bool{}
	if files != nil && files.Reject != nil {
		reject = func(b *Bond, why string) {
			rejected[b.ID] = true
			files.Reject(files.External, layout.Rejection{Line: b.line, Reason: fmt.Sprintf("asset %s: %s", b.ID, why), Fields: []string{"par"}})
		}
	}
	if err := c.loadExternal(ext, reject); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(rejected) > 0 {
		c.Bonds = slices.DeleteFunc(c.Bonds, func(b Bond) bool { return rejected[b.ID] })
		if len(c.Bonds) == 0 {
			return nil, fmt.Errorf("%s: every holding was rejected", path)
		}
	}
	if note := ratingConflictNote(c.Bonds, c.RatingScheme); note != "" {
		c.Warnings = append(c.Warnings, note)
	}
	if err := c.calibrate(); err != nil {
		return nil, fmt.Errorf("%s: %w", c.InforceFile, err)
	}
	if err := errors.Join(c.checkDefaultCosts()...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// applyExpense reads investment_expense onto c.
func (c *Config) applyExpense(x *float64) errList {
	var errs errList
	if x == nil {
		errs = append(errs, yamlx.Missing("investment_expense", "annual rate on book value, e.g. 0.0010 for 10 bps"))
	} else if c.InvestmentExpense = *x; c.InvestmentExpense < 0 || c.InvestmentExpense > 0.05 {
		errs.addf("investment_expense = %v looks wrong (use a decimal, e.g. 0.0010 for 10 bps)", c.InvestmentExpense)
	}
	return errs
}

// applyDefaults reads defaults onto c, whose rating scheme is set; resolve
// resolves a path in the file (the default cost tables').
func (c *Config) applyDefaults(d *defaultsFile, resolve func(string) string) errList {
	var errs errList
	if d != nil && d.Method != nil {
		if m, err := yamlx.Choice("defaults.method", *d.Method, DefaultNominalByYear, DefaultVM20); err == nil {
			c.DefaultMethod = m
			c.DefaultCosts, errs = loadDefaultCosts(d, m, resolve)
			return errs
		}
	}
	if d == nil || d.Rate == nil || d.Method == nil {
		errs = append(errs, yamlx.Missing("defaults", "rate, method"))
	} else {
		if c.DefaultRate = *d.Rate; c.DefaultRate < 0 || c.DefaultRate >= 0.5 {
			errs.addf("defaults.rate = %v looks wrong (use a decimal, e.g. 0.0020 for 20 bps)", c.DefaultRate)
		}
		m, err := yamlx.Choice("defaults.method", *d.Method, DefaultHaircut, DefaultParDecrement, DefaultNominalByYear, DefaultVM20)
		if err != nil {
			errs = append(errs, err)
		}
		c.DefaultMethod = m
		if sc := d.Scalars; sc != nil {
			if err := yamlx.Withins("defaults.scalar_by_projection_year", sc, 0, 100); err != nil {
				errs = append(errs, yamlx.Hint(err, "a multiplier of the default rates"))
			}
			ones := true
			for _, v := range sc {
				ones = ones && v == 1
			}
			if len(sc) == 0 {
				errs.addf("defaults.scalar_by_projection_year is empty: give a multiplier for year 1 (and later years), or remove it")
			}
			if !ones {
				c.DefaultScalars = sc
			}
		}
		if len(d.ByRating) > 0 {
			c.DefaultsByRating = map[string]float64{}
		}
		for given, q := range d.ByRating {
			rating, err := checkRatingKey(c.RatingScheme, given)
			if err != nil {
				errs.addf("defaults.by_rating: %w", err)
				rating = given
			} else if _, dup := c.DefaultsByRating[rating]; dup {
				errs.addf("defaults.by_rating.%s is given twice", rating)
			} else if q < 0 || q >= 0.5 {
				errs.addf("defaults.by_rating.%s = %v looks wrong (use a decimal, e.g. 0.0020 for 20 bps)", rating, q)
			}
			c.DefaultsByRating[rating] = q
		}
	}
	return errs
}

// applyStrategy builds what the pool does with cash from a file's parts
// (strategyParts) onto c, whose rating scheme, default method, interest
// rate scenarios and valuation date are set: the spread tables, cash,
// trading costs, realised gains, templates and the strategy, with the
// checks between them. resolve resolves a path in the file.
func (c *Config) applyStrategy(p *strategyParts, resolve func(string) string) []error {
	c.source = &configSource{parts: p.clone()}
	var errs errList
	var err error
	vmSpreads := false
	if p.spreads != nil && p.spreads.Method != nil {
		m, err := yamlx.Choice("spreads.method", *p.spreads.Method, SpreadsVM20)
		if err != nil {
			errs = append(errs, err)
		}
		vmSpreads = m == SpreadsVM20
	}
	if p.spreads != nil && vmSpreads {
		var verrs errList
		c.Spreads, verrs = loadVM20Spreads(p.spreads, c.RatingScheme, resolve)
		errs = append(errs, verrs...)
		if !slices.Contains(c.Warnings, VM20Unvetted) {
			c.Warnings = append(c.Warnings, VM20Unvetted)
		}
	} else if p.spreads != nil {
		if p.spreads.PBRRatingTable != nil || p.spreads.RatingColumns != nil {
			errs.addf("spreads.pbr_rating_table and spreads.rating_columns are read under spreads.method: %s: give the method, or remove them", SpreadsVM20)
		}
		if p.spreads.Table == nil || strings.TrimSpace(*p.spreads.Table) == "" {
			errs = append(errs, yamlx.Missing("spreads.table", "a CSV of spreads by rating and years to maturity"))
		} else if c.RatingScheme == "" {
			errs.addf("spreads.table is by rating, so give ratings.scheme")
		} else {
			read := func(key, file string) *SpreadTable {
				t, err := LoadSpreadTable(resolve(strings.TrimSpace(file)), key)
				if err != nil {
					errs = append(errs, err)
					return nil
				}
				return t
			}
			c.Spreads = read("table", *p.spreads.Table)
			sp := p.spreads
			switch {
			case sp.LongTermTable == nil && sp.GradeMonths != nil:
				errs.addf("spreads.grade_months is for spreads.long_term_table: give the long-term table, or remove grade_months")
			case sp.LongTermTable != nil && sp.GradeMonths == nil:
				errs = append(errs, yamlx.Missing("spreads.grade_months", "the projection months over which spreads.table grades to spreads.long_term_table, e.g. 36"))
			case sp.LongTermTable != nil:
				if err := yamlx.AtLeastInt("spreads.grade_months", *sp.GradeMonths, 1); err != nil {
					errs = append(errs, err)
				}
				if long := read("long_term_table", *sp.LongTermTable); long != nil && c.Spreads != nil {
					c.Spreads.Long, c.Spreads.GradeMonths = long, max(*sp.GradeMonths, 1)
				}
			}
		}
	}
	if c.Cash, err = p.cash.build(c.InterestRates); err != nil {
		errs = append(errs, err)
	}
	if p.transactionCosts != nil {
		if c.TransactionCostsBps = *p.transactionCosts; c.TransactionCostsBps < 0 || c.TransactionCostsBps > 500 {
			errs.addf("transaction_costs_bps = %v looks wrong (basis points on par traded, e.g. 10)", c.TransactionCostsBps)
		}
	}
	c.RealisedGains = GainsImmediate
	if p.realisedGains != nil {
		// hook is a Go hook only: named apart, never listed as a value.
		if strings.EqualFold(strings.TrimSpace(*p.realisedGains), GainsHook) {
			errs.addf("realised_gains: hook is not implemented; use immediate (or omit the key)")
		} else if _, err := yamlx.Choice("realised_gains", *p.realisedGains, GainsImmediate); err != nil {
			errs = append(errs, err)
		}
	}
	if p.universe != nil {
		errs = append(errs, p.mergeUniverse()...)
	}
	names := map[string]bool{}
	for i, tf := range p.templates {
		tp, err := tf.build(i, c.RatingScheme, c.Spreads, c.InterestRates != nil, c.ValuationDate)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if names[tp.Name] {
			errs.addf("template %s appears twice", tp.Name)
		}
		names[tp.Name] = true
		c.Templates = append(c.Templates, tp)
	}
	if p.strategy == nil {
		errs = append(errs, yamlx.Missing("strategy", "{kind: none} to hold every bond to maturity, or invest_new_money, target_mix"))
	} else if c.Strategy, err = p.strategy.build(c.Templates, c.RatingScheme); err != nil {
		errs = append(errs, err)
	} else if c.Strategy.Kind != StrategyNone {
		if c.DefaultMethod == DefaultHaircut && c.Strategy.sells() {
			errs.addf("defaults.method: haircut keeps every bond at its contractual par, so a sale at market value would recover the expected defaults on what is sold, and strategy %s sells bonds: use defaults.method: %s (or a strategy that never sells: kind none, or invest_new_money with shortfall: borrow and no borrowing limit)",
				c.Strategy.Kind, DefaultParDecrement)
		}
		// A trading strategy can leave cash negative (shortfall: borrow, or
		// a shortfall bigger than the holdings): that borrowing must cost.
		if c.Cash.BorrowingRate == nil {
			errs.addf("strategy %s can leave cash negative, so give cash.borrowing_rate, or cash.rate (borrowing then defaults to it + %v)", c.Strategy.Kind, defaultBorrowingSpread)
		}
		switch {
		case c.Cash.HasBorrowingLimit && c.Strategy.Shortfall != ShortfallBorrow:
			errs.addf("cash.borrowing_limit_pct limits borrowing under strategy.shortfall: borrow, and the shortfall rule is %s: remove borrowing_limit_pct, or use shortfall: borrow", c.Strategy.Shortfall)
		case c.Cash.HasBorrowingLimit && c.Strategy.BeyondLimit == "":
			errs = append(errs, yamlx.Missing("strategy.beyond_limit", "with cash.borrowing_limit_pct, the sale rule for borrowing beyond it: "+strings.Join(saleRules(), ", ")))
		case !c.Cash.HasBorrowingLimit && c.Strategy.BeyondLimit != "":
			errs.addf("strategy.beyond_limit is the sale rule beyond cash.borrowing_limit_pct, and cash gives none: give cash.borrowing_limit_pct, or remove beyond_limit")
		}
		if c.Cash.HasMaximum && !c.Strategy.investsInTemplates() {
			errs.addf("cash.maximum_pct invests the excess over it in the templates, so give some template a weight")
		} else if st := c.Strategy.cashOnlyStep(); c.Cash.HasMaximum && st != nil {
			errs.addf("cash.maximum_pct is set, but weights_by_projection_year from year %d puts all the weight in cash, so cash above the cap has nowhere to go. Give that year a weight on at least one template, or remove cash.maximum_pct", st.FromYear)
		}
	}
	return errs
}

// LegacyPortfolioName is the name of the one implicit portfolio a legacy
// asset file holds, from its holdings file (inforce:): the file's name
// without its extension, each character other than a letter, digit, _ or -
// replaced by _, so that two asset files on the same holdings (a
// sensitivity's) hold the same portfolio. actuarigo upgrade names the
// portfolio it writes the same, and the strategy after the asset file.
func LegacyPortfolioName(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, base)
}

// Scale returns a copy of c with every holding scaled by f: par, book
// value, market value and accrued interest, and an external asset's cash
// flows on every scenario path. Book yields and market spreads do not
// change (a holding's price is linear in its size). The statements use it
// for opening_assets.scale_to, so that the holdings at the valuation date
// are worth the liabilities (plus surplus) they back.
func (c *Config) Scale(f float64) *Config {
	cp := *c
	cp.OpeningScale = f
	cp.Bonds = append([]Bond(nil), c.Bonds...)
	for i := range cp.Bonds {
		b := &cp.Bonds[i]
		b.Par *= f
		b.BookValue *= f
		b.MarketValue *= f
		b.accrued *= f
		if b.ext != nil {
			b.ext = b.ext.scale(f)
		}
	}
	return &cp
}

// curve returns the yield curve of the configured scenario, or a zero curve
// when there are no interest rate scenarios.
func (c *Config) curve() (Curve, error) {
	if c.InterestRates == nil {
		return zeroCurve{}, nil
	}
	return newScenarioCurve(*c.InterestRates, c.Scenario)
}

// calibrate checks each holding against the valuation date and the curve,
// then solves its book yield and market value spread.
func (c *Config) calibrate() error {
	cv, err := c.curve()
	if err != nil {
		return fmt.Errorf("assets: %w", err)
	}
	var errs []error
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if b.ext != nil {
			if err := c.calibrateExternal(b); err != nil {
				errs = append(errs, fmt.Errorf("asset %s: %w", b.ID, err))
			}
			continue
		}
		if b.Floating && c.InterestRates == nil {
			errs = append(errs, fmt.Errorf("asset %s is a floater, %s", b.ID, needScenarios))
			continue
		}
		if !b.Maturity.After(c.ValuationDate) {
			if b.Structured != nil {
				errs = append(errs, fmt.Errorf("asset %s: window_end_date %s is on or before the valuation date (a structured holding's window must end after it)", b.ID, b.Maturity.Format(yamlx.DateLayout)))
			} else {
				errs = append(errs, fmt.Errorf("asset %s matures %s, on or before the valuation date", b.ID, b.Maturity.Format(yamlx.DateLayout)))
			}
			continue
		}
		if err := b.calibrate(c.ValuationDate, cv); err != nil {
			errs = append(errs, fmt.Errorf("asset %s: %w", b.ID, err))
		}
	}
	return errors.Join(errs...)
}

// holdingAssumptions are one holding's investment expense, default
// assumptions and sale tier, resolved at load from its portfolio's holding rules
// (Varying.ForHolding), or a template's from the strategy's bought_assets.
type holdingAssumptions struct {
	expense     float64   // annual rate on book value
	defaultRate float64   // annual, net of recoveries, when the holding gives no default_rate
	scalars     []float64 // defaults.scalar_by_projection_year; nil when absent or every value is 1
	// expenseAt and rateAt are the expense and default rate tables' rows
	// for the holding when the table steps along a holding index (TB1b,
	// holdingindex.go), read each month on the holding's clock (expenseAt,
	// annualDefaultAt); nil for one rate for the holding's life (expense,
	// defaultRate, which then hold the row's first value).
	expenseAt, rateAt *assumptions.IndexSchedule
	// costs are the default cost tables an overlay's defaults put on the
	// holding (nominal_by_year, overlayAssumed); nil for none.
	costs *DefaultCosts
	// tier is the holding's sale tier (sale_priority, salepriority.go):
	// 1 when no rule gives one; saleNever never sold.
	tier saleTier
}

// expenseRate is a bond's annual investment expense rate: its own (by
// holding rules) or the Config's. The expense is charged per holding on
// its book value either way (Project), so a flat rate is today's rate ×
// book value, holding by holding.
func (c *Config) expenseRate(b *Bond) float64 {
	if b.assumed != nil {
		return b.assumed.expense
	}
	return c.InvestmentExpense
}

// annualDefault is a bond's annual default rate: its own default_rate, else
// its portfolio's by holding rules, else defaults.by_rating for its rating,
// else defaults.rate.
func (c *Config) annualDefault(b *Bond) float64 {
	if b.HasDefault {
		return b.DefaultRate
	}
	if b.assumed != nil {
		return b.assumed.defaultRate
	}
	if q, ok := c.DefaultsByRating[b.Rating]; ok && b.Rating != "" {
		return q
	}
	return c.DefaultRate
}

// defaultScalars are the default rate multipliers by projection year for a
// bond: its portfolio's, or the Config's; nil for none.
func (c *Config) defaultScalars(b *Bond) []float64 {
	if b.assumed != nil {
		return b.assumed.scalars
	}
	return c.DefaultScalars
}

// scaledDefault is holding h's monthly default rate in projection month
// with defaults.scalar_by_projection_year: 1 − (1 − min(annual × scalar,
// 1))^(1/12), the scalar of the month's projection year; with default cost
// tables (costsOf), their rate for its rating in the year the holding reads
// them at (costMonth: the month's projection year, or the year since its
// purchase for one bought during the projection).
func (c *Config) scaledDefault(h *Holding, month int) float64 {
	if k := c.costsOf(h.Bond); k != nil {
		if h.costRates == nil {
			// The holding's first month: it reads its WAL at the valuation
			// date (month 0), or at its purchase (the month before its
			// first), frozen for the projection.
			w := 0.0
			if k.byWAL {
				w = h.walAt(month - 1)
			}
			h.costRates = k.holdingRates(h.Bond, w)
		}
		return rateIn(h.costRates, k.costMonth(h.Bond, month))
	}
	sc := c.defaultScalars(h.Bond)
	if sc == nil { // a default rate table with an index alone (defaultsVary)
		return 1 - math.Pow(1-min(c.annualDefaultAt(h.Bond, month), 1), 1.0/12)
	}
	y := min(max(month-1, 0)/12, len(sc)-1)
	return 1 - math.Pow(1-min(c.annualDefaultAt(h.Bond, month)*sc[y], 1), 1.0/12)
}

// monthlyDefault is q, a bond's monthly default rate.
func (c *Config) monthlyDefault(b *Bond) float64 { return 1 - math.Pow(1-c.annualDefault(b), 1.0/12) }

// FileShape is a zero value of the struct an asset portfolio file decodes
// into, for the GUI's document schema (which reads its yaml tags).
func FileShape() any { return configFile{} }

// TableFiles are the files the config read beside its own, its holdings
// and a pool's portfolio and strategy files: the spread tables, and a
// legacy file's external cash flows. A run records them
// (internal/runner run_inputs.csv).
func (c *Config) TableFiles() []string {
	var out []string
	if s := c.Spreads; s != nil {
		out = append(out, s.File)
		if s.Long != nil {
			out = append(out, s.Long.File)
		}
		out = append(out, s.Sources...)
	}
	if c.Pool == nil && c.External != nil {
		out = append(out, c.External.path)
	}
	if c.DefaultCosts != nil {
		out = append(out, c.DefaultCosts.Files()...)
	}
	return out
}
