package assets

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A strategy file: what the pool does with cash. The strategy's keys sit at
// its top level, beside the purchase universe
// (or inline templates), the new-money spreads, cash, trading costs and
// realized gains, which keep their meaning and checks (strategy.go,
// strategy_fixed.go, strategy_mix.go, cash.go, trade.go), and bought_assets,
// what a bond bought is charged and defaults at. It may extend another, and
// a file merged over a base may scale or add to its numbers: strategies are
// saved as assumption sets are, several files listed in the model, each a
// full strategy or a variant of another.
//
//	format_version: 3
//	kind: invest_new_money          # none | invest_new_money | target_mix
//	universe:
//	  file: strategies/universe_core.csv
//	  layout: formats/assets/universe.yaml   # record: purchase_universe
//	weights: {ust_5y: 0.3, corp_a_10y: 0.7}  # optional; else the universe's weight column
//	shortfall: sell_pro_rata
//	spreads: {table: strategies/new_money_spreads.csv}
//	cash: {rate: {tenor: 3m, spread: 0}, borrowing_rate: {tenor: 3m, spread: 0.01}}
//	transaction_costs_bps: 5
//	realized_gains: immediate
//	bought_assets:
//	  investment_expense: 0.0010     # holding rules: kind bonds, portfolio reinvestment
//	  defaults:
//	    rate: [{rating: [AAA, AA], value: 0.0002}, {value: 0.0020}]
//	    scalar_by_projection_year: [1.0, 1.2]   # optional
//
// bought_assets' rules match the universe row's rating, asset_class (as
// sector) and attributes, with kind bonds and portfolio reinvestment.
// Each key is optional: investment_expense, when absent, is the pool's
// portfolio's (its first, in model order) for each bought bond, as if the
// bond were a holding of it in portfolio reinvestment; defaults.rate the
// same, and with it the portfolio's scalar_by_projection_year unless the
// strategy gives its own. defaults.method and ratings.scheme are the pool's
// (pool.go).

// StrategyPathKeys are the keys of a strategy file whose values are files,
// relative to the file (yamlx extends rewrites them in a base).
var StrategyPathKeys = []string{
	"universe.file",
	"universe.layout:" + BuiltinPurchaseUniverse,
	"spreads.table",
	"spreads.long_term_table",
	"spreads.pbr_rating_table",
	"spreads.rating_columns",
	yamlx.FromTableAnywhere,
}

// strategyDoc is a strategy file's keys: the old strategy: block's at the
// top level, and the strategy's other parts.
type strategyDoc struct {
	Kind            *string            `yaml:"kind"`
	Universe        *universeRef       `yaml:"universe"`
	Templates       []templateFile     `yaml:"templates"`
	Weights         map[string]float64 `yaml:"weights" blank:"no weights declared; existing loader rejects an active strategy without weights" blankclass:"split"`
	WeightsByYear   []stepFile         `yaml:"weights_by_projection_year"`
	Shortfall       *string            `yaml:"shortfall"`
	BeyondLimit     *string            `yaml:"beyond_limit"`
	MinTrade        *float64           `yaml:"min_trade" blank:"0" blankclass:"feature"`
	FirstTrade      *string            `yaml:"first_trade"`
	Targets         map[string]float64 `yaml:"targets" blank:"no targets declared; existing loader rejects active target strategies without targets" blankclass:"split"`
	TargetsByYear   []stepFile         `yaml:"targets_by_projection_year"`
	Buckets         []bucketFile       `yaml:"buckets"`
	Tolerance       *float64           `yaml:"tolerance" blank:"no tolerance declared; existing loader rejects an active target strategy without tolerance" blankclass:"feature"`
	RebalanceMonths *int               `yaml:"rebalance_months" blank:"12" blankclass:"feature"`
	Measure         *string            `yaml:"measure"`
	Target          *string            `yaml:"target"`
	ToleranceYears  *float64           `yaml:"tolerance_years" blank:"0" blankclass:"feature"`
	Tenors          []string           `yaml:"tenors"`
	Spreads         *spreadsFile       `yaml:"spreads"`
	Cash            *cashFile          `yaml:"cash"`
	TransactionCost *float64           `yaml:"transaction_costs_bps" blank:"0" blankclass:"feature"`
	RealizedGains   *string            `yaml:"realized_gains"`
	BoughtAssets    *boughtFile        `yaml:"bought_assets"`
}

// universeRef is universe: the purchase universe file and its layout.
type universeRef struct {
	File   *string `yaml:"file"`
	Layout *string `yaml:"layout"`
}

// boughtFile is bought_assets: the portfolio assumption keys that apply to
// what the strategy buys.
type boughtFile struct {
	InvestmentExpense assumptions.HoldingRules[float64] `yaml:"investment_expense" index_scope:"holdings" blank:"0" blankclass:"additive"`
	Defaults          *struct {
		Rate    assumptions.HoldingRules[float64] `yaml:"rate" index_scope:"holdings" blank:"0" blankclass:"rate"`
		Scalars []float64                         `yaml:"scalar_by_projection_year" blank:"1" blankclass:"multiplicative"` // optional
	} `yaml:"defaults"`
	// SalePriority is the sale tier of what the strategy buys (salepriority.go):
	// required when the pool's portfolios give sale_priority, absent otherwise.
	SalePriority assumptions.HoldingRules[saleTier] `yaml:"sale_priority" blank:"1" blankclass:"feature"`
}

// StrategyFileShape is a zero value of the struct a strategy file decodes
// into, for the GUI's document schema.
func StrategyFileShape() any { return strategyDoc{} }

// mapping is the file's strategy keys as the old strategy: block's.
func (d *strategyDoc) mapping() strategyMapping {
	return strategyMapping{Kind: d.Kind, Weights: d.Weights, Shortfall: d.Shortfall, MinTrade: d.MinTrade, Targets: d.Targets, Buckets: d.Buckets,
		Tolerance: d.Tolerance, RebalanceMonths: d.RebalanceMonths, Measure: d.Measure, Target: d.Target, ToleranceYears: d.ToleranceYears,
		Tenors: d.Tenors, FirstTrade: d.FirstTrade, WeightsByYear: d.WeightsByYear, TargetsByYear: d.TargetsByYear, BeyondLimit: d.BeyondLimit}
}

// StrategyInfo is the strategy a pool runs, for the run log and the load
// report.
type StrategyInfo struct {
	Name         string
	SourceFiles  []string // the file, then the bases it extends; nil for none
	SourceSHA256 string
	TableFiles   []string  // the tables bought_assets' values are read from ({from_table: file})
	Universe     *FileInfo // the purchase universe, or nil
	Operators    []string
}

// loadStrategy reads the strategy file at path onto c, whose rating
// scheme, default method, interest rate scenarios and valuation date are
// the pool's; port is the portfolio whose costs what the strategy buys
// takes where bought_assets does not give them is cls (nil: none, a
// strategy checked on its own).
func (c *Config) loadStrategy(name, path string, port *PortfolioAssumptions, cls *ClassAssumptions, reject func(file string, r layout.Rejection)) (*StrategyInfo, error) {
	var d strategyDoc
	ld, err := yamlx.LoadWith(path, FileOptions(StrategyPathKeys, nil), &d)
	if err != nil {
		return nil, err
	}
	info := &StrategyInfo{Name: name, SourceFiles: ld.Sources, SourceSHA256: ld.SHA256, TableFiles: yamlx.Files(ld.Paths, yamlx.FromTableAnywhere), Operators: ld.Operators}
	if err := resolveTables(&d, path); err != nil {
		if fe := (*yamlx.FileError)(nil); errors.As(err, &fe) {
			return nil, fe
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	errs := assumptions.UnusedOperators(&d)
	resolve := func(p string) string { return yamlx.Rel(path, p) }
	parts := &strategyParts{spreads: d.Spreads, templates: d.Templates, strategy: &strategyFile{strategyMapping: d.mapping()}, cash: d.Cash,
		transactionCosts: d.TransactionCost, realizedGains: d.RealizedGains}
	none := d.Kind != nil && strings.EqualFold(strings.TrimSpace(*d.Kind), StrategyNone)
	if u := d.Universe; u != nil {
		switch {
		case none:
			errs = append(errs, errors.New("universe is not used by kind none (it buys nothing): remove it"))
		case u.File == nil || strings.TrimSpace(*u.File) == "":
			errs = append(errs, yamlx.Missing("universe.file", "the purchase universe CSV, relative to this file"))
		case u.Layout == nil || strings.TrimSpace(*u.Layout) == "":
			errs = append(errs, yamlx.Missing("universe.layout", "its layout (record: purchase_universe), or "+BuiltinPurchaseUniverse))
		default:
			file, lay := resolve(strings.TrimSpace(*u.File)), strings.TrimSpace(*u.Layout)
			if lay != BuiltinPurchaseUniverse {
				lay = resolve(lay)
			}
			var rej func(layout.Rejection)
			if reject != nil {
				rej = func(r layout.Rejection) { reject(file, r) }
			}
			uv, err := readUniverse(file, lay, rej, func(w string) { c.Warnings = append(c.Warnings, w) })
			if err != nil {
				errs = append(errs, err)
			} else {
				parts.universe = uv
				info.Universe = &FileInfo{Role: "universe", File: file, Layout: lay, Tables: uv.tables, Record: RecordPurchaseUniverse, SHA256: uv.sha256, Stats: uv.stats, Unread: uv.unread, Absent: uv.absent}
			}
		}
	}
	errs = append(errs, c.applyStrategy(parts, resolve)...)
	b := d.BoughtAssets
	c.source.path, c.source.bought, c.source.port, c.source.cls = path, b, port, cls
	switch {
	case none && b != nil:
		errs = append(errs, errors.New("bought_assets is not used by kind none (it buys nothing): remove it"))
	case !none && d.Kind != nil:
		errs = append(errs, c.applyBought(b, parts.universe, port, cls)...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return info, nil
}

// applyBought resolves bought_assets for each template of c: rules on the
// row's rating, asset class (sector) and attributes, kind bonds and
// portfolio reinvestment. A key bought_assets does not give (b nil: none)
// is cls's (the per-holding assumptions of port's holdings), resolved for
// the template as for a holding of port; with no port (a strategy checked
// on its own) it is left at zero. sale_priority
// is never port's: bought_assets gives it exactly when the pool's
// portfolios do (a strategy checked on its own may give it or not), and a
// template without it is in tier 1.
func (c *Config) applyBought(b *boughtFile, u *universe, port *PortfolioAssumptions, cls *ClassAssumptions) []error {
	if b == nil {
		b = &boughtFile{}
	}
	var errs []error
	ownRate := b.Defaults != nil && b.Defaults.Rate.IsSet()
	var expense, rate assumptions.HoldingRules[float64]
	var byRating map[string]float64
	var scalars []float64
	if b.InvestmentExpense.IsSet() {
		expense = b.InvestmentExpense.Named("bought_assets.investment_expense")
		errs = append(errs, expense.Validate(func(x float64) error {
			if x < 0 || x > 0.05 {
				return fmt.Errorf("bought_assets.investment_expense = %v looks wrong (use a decimal, e.g. 0.0010 for 10 bps)", x)
			}
			return nil
		})...)
	} else if cls != nil {
		expense = cls.expense
	}
	if ownRate {
		rate = b.Defaults.Rate.Named("bought_assets.defaults.rate")
		errs = append(errs, rate.Validate(checkDefaultRate("bought_assets.defaults.rate"))...)
	} else if cls != nil {
		rate, byRating = cls.rate, cls.byRating
	}
	if b.InvestmentExpense.IsSet() {
		errs = append(errs, checkHoldingRules(&expense, c.RatingScheme)...)
	}
	if ownRate {
		errs = append(errs, checkHoldingRules(&rate, c.RatingScheme)...)
	}
	sale := b.SalePriority
	switch {
	case sale.IsSet() && port != nil && !c.salePriority:
		errs = append(errs, errors.New("bought_assets.sale_priority is given, but the pool's portfolios give no sale_priority: give it in their assumptions too, or remove it"))
	case sale.IsSet():
		sale = sale.Named("bought_assets.sale_priority")
		errs = append(errs, checkHoldingRules(&sale, c.RatingScheme)...)
	case c.salePriority:
		errs = append(errs, yamlx.Missing("bought_assets.sale_priority", "the pool's portfolios give sale_priority, so give the tier of what the strategy buys too: an integer from 1 (sold first), or never; one value or rules by holding"))
	}
	switch {
	case ownRate || b.Defaults != nil && b.Defaults.Scalars != nil:
		var err error
		if b.Defaults != nil {
			scalars, err = checkScalars(b.Defaults.Scalars)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("bought_assets.%w", err))
		}
	case cls != nil:
		scalars = cls.scalars
	}
	// What the strategy buys is bonds: a table along a holding index takes
	// the indexes a bond class offers (TB1b).
	bought := "what the strategy buys (bonds)"
	for _, err := range []error{checkIndex(&expense, "investment_expense", ClassBonds, bought), checkIndex(&rate, "defaults.rate", ClassBonds, bought)} {
		if err != nil {
			errs = append(errs, err)
		}
	}
	// A holding a rule of bought_assets gives no value is as with the key
	// left out: cls's.
	clsExpense := cls != nil && (!b.InvestmentExpense.IsSet() || expense.SomeLeftOut())
	clsRate := cls != nil && (!ownRate || rate.SomeLeftOut())
	named := []interface{ Attributes() []string }{expense, rate, sale}
	if clsExpense {
		named = append(named, cls.expense)
	}
	if clsRate {
		named = append(named, cls.rate)
	}
	var declared []string
	file := "the strategy's templates"
	if u != nil {
		declared, file = u.attrs, u.file
	}
	for _, a := range ruleAttributes(named...) {
		if !contains(declared, a) {
			from := "bought_assets rules name"
			if clsExpense && slices.Contains(cls.expense.Attributes(), a) || clsRate && slices.Contains(cls.rate.Attributes(), a) {
				from = fmt.Sprintf("%s's rules (what the strategy buys takes them, as bought_assets does not give them) name", cls.SourceFile)
			}
			errs = append(errs, fmt.Errorf("%s the attribute %s, which %s does not declare", from, a, file))
		}
	}
	if len(errs) > 0 {
		return errs
	}
	misses := &assumptions.HoldingMisses{} // the templates a table has no row for: at the key's blank (TB1b)
	for i := range c.Templates {
		t := &c.Templates[i]
		h := assumptions.Holding{ID: t.Name, File: file, Kind: "bonds", Rating: t.Rating, Sector: classOrOther(t.AssetClass), Portfolio: PortfolioReinvestment,
			StatementSchedule: ScheduleBonds, Attrs: t.Attrs}
		x := &holdingAssumptions{scalars: scalars, tier: 1}
		var err error
		if sale.IsSet() && !sale.LeftOut(h) {
			if x.tier, err = sale.ForHolding(h); err != nil {
				errs = append(errs, err)
			}
		}
		expense, rate, byRating := &expense, &rate, byRating
		if clsExpense && expense.LeftOut(h) && !expense.NoRow(h, nil) {
			expense = &cls.expense
		}
		if ownRate && clsRate && rate.LeftOut(h) && !rate.NoRow(h, nil) {
			rate, byRating = &cls.rate, cls.byRating
			if b.Defaults.Scalars == nil {
				x.scalars = cls.scalars
			}
		}
		if x.expense, x.expenseAt, err = resolveRate(expense, h, misses); err != nil {
			errs = append(errs, err)
		}
		if q, ok := byRating[h.Rating]; ok && h.Rating != "" {
			x.defaultRate = q
		} else if x.defaultRate, x.rateAt, err = resolveRate(rate, h, misses); err != nil {
			errs = append(errs, err)
		}
		t.assumed = x
	}
	for _, n := range misses.Notes() {
		c.Warnings = append(c.Warnings, "bought_assets: "+n)
	}
	return errs
}

// classOrOther is an asset class label, other when blank (Bond.Class).
func classOrOther(class string) string {
	if class == "" {
		return "other"
	}
	return class
}

// CheckStrategy reads the strategy file at path as a pool on the rating
// scheme (the pool's; "" for none) would, with no holdings: its checks and
// its purchase universe, for a strategy saved on its own (the GUI). The
// valuation date and the interest rate scenarios are the projection's.
func CheckStrategy(path, scheme string, valuation time.Time, opts LoadOptions) (*StrategyInfo, error) {
	c := &Config{ValuationDate: valuation, Scenario: 1, SourceFile: path, InterestRates: opts.InterestRates, RatingScheme: scheme, ScaleTo: ScaleNone,
		RealizedGains: GainsImmediate, Pool: &PoolInfo{}}
	return c.loadStrategy(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), path, nil, nil, nil)
}
