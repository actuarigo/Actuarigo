package assets

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A portfolio assumptions file holds what is portfolio-wide: the rating
// scheme, the default method (one across a projection's portfolios,
// pool.go) and sale priority. It may extend another (yamlx extends):
//
//	format_version: 3
//	ratings: {scheme: letters}
//	defaults:
//	  method: par_decrement
//	sale_priority:                             # optional; varies by holding
//	  - {kind: external, value: never}
//	  - {value: 1}
//
// Everything that applies per holding is in each asset class's own
// assumptions file (AC1; the model's asset_portfolios[].classes[].
// assumptions), read for that class's holdings only. A class file may
// extend another (a shared base or another class's) and hold only its
// differences, and a file merged over a base may scale or add to its
// numbers ({times: x}, {plus: x}); two classes may name one file:
//
//	format_version: 3
//	investment_expense: 0.0010                 # varies by holding
//	defaults:
//	  rate:                                    # varies by holding
//	    - {rating: [AAA, AA], value: 0.0002}
//	    - {value: 0.0020}
//	  scalar_by_projection_year: [1.0, 1.2, 1.1]
//	require_scenario_cashflows: false          # optional; external assets
//	calls:                                     # optional; callable bonds
//	  threshold: 0.01                          # varies by holding; default 0.01
//	extension:                                 # optional; mortgage balloons
//	  trigger: 0.01                            # varies by holding
//	  share: 0.5
//	  months: 24
//	  refinance_term_years: 10                 # optional; default the loan's original term
//	prepayment:                                # optional; mortgage loans
//	  cpr: [0, 0.02, 0.05]                     # varies by holding; by loan year, the last carrying forward
//
// Every key of a class file is optional: blank, investment expense and the
// default rate are 0, the scalars 1, the call threshold 0.01, extension
// off and prepayment 0. investment_expense and defaults.rate are holding
// rules (assumptions.HoldingRules): one value, or rules on rating, sector,
// statement schedule and the holdings layouts' attributes (kind and
// portfolio are legal but constant within a class), resolved for each
// holding when the pool loads (pool.go); a rule on rating reads the
// portfolio's ratings.scheme. sale_priority is holding rules too, a sale
// tier for each holding (salepriority.go). calls.threshold is read for the
// callable bonds only (calls.go): how much more than the call price a bond
// must be worth for the issuer to call it, 0.01 when not given (the user's
// assumption: issuance costs and a refinancing hurdle). extension's keys
// are for mortgage and CMBS holdings only: a balloon extension is on for a
// holding when trigger, share and months all resolve for it
// (extension.go). prepayment.cpr is an annual CPR or a list by loan year
// (assumptions.YearList), read for mortgage loans (prepayment.go): 0, held
// to maturity, for a loan no rule names; a rule that gives a bond,
// structured or external holding a CPR above 0 is an error. The holdings
// are as at the projection's valuation date; the strategy, cash, trading
// and new-money spreads are the strategy file's (strategyfile.go), and
// opening_assets the financials'.

// PortfolioReinvestment is the portfolio a bought bond belongs to, as the
// outputs and holding rules (portfolio: reinvestment) name it.
const PortfolioReinvestment = "reinvestment"

// portfolioKeys are a portfolio assumptions file's keys.
type portfolioKeys struct {
	Ratings *struct {
		Scheme *string `yaml:"scheme"`
	} `yaml:"ratings"` // optional
	Defaults *struct {
		Method *string `yaml:"method"`
	} `yaml:"defaults"`
	SalePriority assumptions.HoldingRules[saleTier] `yaml:"sale_priority" blank:"1" blankclass:"feature"` // optional; absent: every holding in tier 1
}

// portfolioFile is what a portfolio assumptions file decodes into: its
// keys, and the per-holding keys a class file takes, each read only to say
// where it moved.
type portfolioFile struct {
	Ratings *struct {
		Scheme *string `yaml:"scheme"`
	} `yaml:"ratings"`
	Defaults *struct {
		Method   *string `yaml:"method"`
		Rate     any     `yaml:"rate"`
		ByRating any     `yaml:"by_rating"`
		Scalars  any     `yaml:"scalar_by_projection_year"`
	} `yaml:"defaults"`
	SalePriority             assumptions.HoldingRules[saleTier] `yaml:"sale_priority" blank:"1" blankclass:"feature"`
	InvestmentExpense        any                                `yaml:"investment_expense"`
	RequireScenarioCashflows any                                `yaml:"require_scenario_cashflows"`
	Calls                    any                                `yaml:"calls"`
	Extension                any                                `yaml:"extension"`
	Prepayment               any                                `yaml:"prepayment"`
}

// PortfolioFileShape is a zero value of the struct a portfolio assumptions
// file's keys decode into, for the GUI's document schema.
func PortfolioFileShape() any { return portfolioKeys{} }

// classFile is what an asset class assumptions file decodes into: its keys
// (classKeys), defaults.by_rating read only to say it is not read.
type classFile = classKeys

// classShape is an asset class assumptions file's keys, for the GUI's
// document schema: classKeys less the old defaults.by_rating.
type classShape struct {
	InvestmentExpense assumptions.HoldingRules[float64] `yaml:"investment_expense" index_scope:"holdings" blank:"0" blankclass:"additive"`
	Defaults          *struct {
		Rate    assumptions.HoldingRules[float64] `yaml:"rate" index_scope:"holdings" blank:"0" blankclass:"rate"`
		Scalars []float64                         `yaml:"scalar_by_projection_year" blank:"1" blankclass:"multiplicative"`
	} `yaml:"defaults"`
	RequireScenarioCashflows *bool `yaml:"require_scenario_cashflows"`
	Calls                    *struct {
		Threshold assumptions.HoldingRules[float64] `yaml:"threshold" blank:"0.01" blankclass:"feature"`
	} `yaml:"calls"`
	Extension  *extensionKeys `yaml:"extension"`
	Prepayment *struct {
		CPR assumptions.HoldingRules[assumptions.YearList] `yaml:"cpr" index_scope:"holdings" blank:"0" blankclass:"feature"`
	} `yaml:"prepayment"`
}

// ClassFileShape is a zero value of the struct an asset class assumptions
// file's keys decode into, for the GUI's document schema.
func ClassFileShape() any { return classShape{} }

// layerShape is a sensitivity's portfolio file's keys (a portfolio's
// override, an all-portfolios file): the portfolio's and its classes'.
type layerShape struct {
	Ratings *struct {
		Scheme *string `yaml:"scheme"`
	} `yaml:"ratings"`
	InvestmentExpense assumptions.HoldingRules[float64] `yaml:"investment_expense" index_scope:"holdings" blank:"0" blankclass:"additive"`
	Defaults          *struct {
		Method  *string                           `yaml:"method"`
		Rate    assumptions.HoldingRules[float64] `yaml:"rate" index_scope:"holdings" blank:"0" blankclass:"rate"`
		Scalars []float64                         `yaml:"scalar_by_projection_year" blank:"1" blankclass:"multiplicative"`
	} `yaml:"defaults"`
	RequireScenarioCashflows *bool                              `yaml:"require_scenario_cashflows"`
	SalePriority             assumptions.HoldingRules[saleTier] `yaml:"sale_priority" blank:"1" blankclass:"feature"`
	Calls                    *struct {
		Threshold assumptions.HoldingRules[float64] `yaml:"threshold" blank:"0.01" blankclass:"feature"`
	} `yaml:"calls"`
	Extension  *extensionKeys `yaml:"extension"`
	Prepayment *struct {
		CPR assumptions.HoldingRules[assumptions.YearList] `yaml:"cpr" index_scope:"holdings" blank:"0" blankclass:"feature"`
	} `yaml:"prepayment"`
}

// PortfolioLayerShape is a zero value of the struct a sensitivity's
// portfolio file's keys decode into (the portfolio's and its classes'),
// for the GUI's document schema.
func PortfolioLayerShape() any { return layerShape{} }

// CheckLayers loads portfolio p's assumptions and each of its classes'
// with layers (a sensitivity's files) merged over them, as a run does:
// the error a run would give, nil when every file loads.
func CheckLayers(p PortfolioSpec, layers []yamlx.Layer) error {
	a, err := LoadPortfolioAssumptions(p.Assumptions, layers)
	if err != nil {
		return err
	}
	var errs []error
	for _, k := range p.Classes {
		c, err := LoadClassAssumptions(k.Assumptions, k.layers(layers))
		if err == nil {
			err = c.checkRules(a.RatingScheme)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("asset class %s: %w", k.name(), err))
		}
	}
	return errors.Join(errs...)
}

// PortfolioAssumptions are a portfolio assumptions file as loaded: the
// portfolio-wide keys (ratings.scheme, defaults.method, sale_priority).
type PortfolioAssumptions struct {
	RatingScheme  string // RatingsLetters, RatingsNAIC, or "" for no ratings
	DefaultMethod string // DefaultHaircut or DefaultParDecrement
	// sale is sale_priority; not set when the file does not give it.
	sale assumptions.HoldingRules[saleTier]

	SourceFile   string
	SourceFiles  []string // the file, then the bases it extends (layers first)
	SourceSHA256 string
	TableFiles   []string // the tables its values are read from ({from_table: file}), each once, sorted
	// Operators are what each {times: x} or {plus: x} resolved to.
	Operators []string
	Warnings  []string
}

// ClassAssumptions are an asset class's assumptions file as loaded: the
// holding rules each of its holdings resolves its investment expense,
// default rate, default scalars, call threshold, balloon extension and
// prepayment from (forHolding, callThresholdFor, extensionFor, cprFor).
// A class without a file has every key blank.
type ClassAssumptions struct {
	// RequireScenarioCashflows is require_scenario_cashflows: a run of
	// several scenarios needs a path per scenario of each external asset.
	RequireScenarioCashflows bool

	expense  assumptions.HoldingRules[float64]
	rate     assumptions.HoldingRules[float64]
	byRating map[string]float64 // the strategy's bought assets only (never set from a class file)
	scalars  []float64          // nil when absent or every value is 1
	// callThreshold is calls.threshold; not set when the file does not
	// give it (DefaultCallThreshold).
	callThreshold assumptions.HoldingRules[float64]
	// extension is the extension keys, each not set when the file does
	// not give it (extension.go).
	extension extensionKeys
	// cpr is prepayment.cpr; not set when the file does not give it (0).
	cpr assumptions.HoldingRules[assumptions.YearList]

	SourceFile   string   // "" for none
	SourceFiles  []string // the file, then the bases it extends (layers first)
	SourceSHA256 string
	TableFiles   []string // the tables its values are read from ({from_table: file}), each once, sorted
	// Operators are what each {times: x} or {plus: x} resolved to.
	Operators []string
	Warnings  []string
}

// FirstValueOnly reports the extent of a constant assumption's table.
func (a *ClassAssumptions) FirstValueOnly(key, file string) []assumptions.TableFirstIndex {
	if a == nil {
		return nil
	}
	var r assumptions.HoldingRules[float64]
	switch key {
	case "calls.threshold":
		r = a.callThreshold
	case "extension.trigger":
		r = a.extension.Trigger
	case "extension.share":
		r = a.extension.Share
	case "extension.months":
		r = a.extension.Months
	case "extension.refinance_term_years":
		r = a.extension.RefinanceTermYears
	}
	if file == "" || r.Table() == file {
		return r.FirstValueOnly()
	}
	return nil
}

// PortfolioPathKeys are the keys of a portfolio assumptions file whose
// values are files: the tables its values are read from.
var PortfolioPathKeys = []string{yamlx.FromTableAnywhere}

// ClassPathKeys are the keys of an asset class assumptions file whose
// values are files: the tables its values are read from.
var ClassPathKeys = []string{yamlx.FromTableAnywhere}

// FileOptions are the yamlx options an asset assumptions or strategy file is
// read with (its chain, and layers merged over it), pathKeys its keys whose
// values are files: operators, and rule lists that leave holdings to the
// base's rules (from_base).
func FileOptions(pathKeys []string, layers []yamlx.Layer) yamlx.Options {
	return yamlx.Options{PathKeys: pathKeys, Layers: layers, Operators: true, RuleWord: assumptions.HoldingRuleWord}
}

// LoadPortfolioAssumptions reads a portfolio assumptions file and the chain
// it extends, with layers (a sensitivity's files) merged over it. Only a
// layer's portfolio-wide keys merge over it (PortfolioLayers): its
// per-holding keys are each class's (ClassLayers).
func LoadPortfolioAssumptions(path string, layers []yamlx.Layer) (*PortfolioAssumptions, error) {
	var f portfolioFile
	ld, err := yamlx.LoadWith(path, FileOptions(PortfolioPathKeys, PortfolioLayers(layers)), &f)
	if err != nil {
		return nil, err
	}
	a := &PortfolioAssumptions{SourceFile: path, SourceFiles: ld.Sources, SourceSHA256: ld.SHA256, Operators: ld.Operators, TableFiles: yamlx.Files(ld.Paths)}
	if err := resolveTables(&f, path); err != nil {
		if fe := (*yamlx.FileError)(nil); errors.As(err, &fe) {
			return nil, fe
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var errs errList
	errs = append(errs, assumptions.UnusedOperators(&f)...)
	moved := func(key string, v any) {
		if v != nil {
			errs = append(errs, fmt.Errorf("%s is set per asset class now: move it to each class's assumptions file", key))
		}
	}
	moved("investment_expense", f.InvestmentExpense)
	if d := f.Defaults; d != nil {
		moved("defaults.rate", d.Rate)
		moved("defaults.scalar_by_projection_year", d.Scalars)
		if d.ByRating != nil {
			errs = append(errs, errors.New("defaults.by_rating is set per asset class now, as defaults.rate rules by rating ({rating: A, value: 0.001}): move it to each class's assumptions file"))
		}
	}
	moved("require_scenario_cashflows", f.RequireScenarioCashflows)
	moved("calls", f.Calls)
	moved("extension", f.Extension)
	moved("prepayment", f.Prepayment)
	if f.Ratings != nil {
		if f.Ratings.Scheme == nil {
			errs = append(errs, yamlx.Missing("ratings.scheme", RatingsLetters+" or "+RatingsNAIC))
		} else if s, err := yamlx.Choice("ratings.scheme", *f.Ratings.Scheme, RatingsLetters, RatingsNAIC); err != nil {
			errs = append(errs, err)
		} else {
			a.RatingScheme = s
		}
	}
	if f.Defaults == nil || f.Defaults.Method == nil {
		errs = append(errs, yamlx.Missing("defaults.method", DefaultHaircut+" or "+DefaultParDecrement))
	} else {
		m, err := yamlx.Choice("defaults.method", *f.Defaults.Method, DefaultHaircut, DefaultParDecrement)
		if err != nil {
			errs = append(errs, err)
		}
		a.DefaultMethod = m
	}
	if f.SalePriority.IsSet() {
		a.sale = f.SalePriority.Named("sale_priority")
		errs = append(errs, checkHoldingRules(&a.sale, a.RatingScheme)...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return a, nil
}

// LoadClassAssumptions reads an asset class's assumptions file and the
// chain it extends, with layers (a sensitivity's files) merged over it:
// only a layer's per-holding keys (ClassLayers). path "" is a class
// without a file: every key blank, or the layers' keys alone. The rules'
// rating names are checked against the portfolio's scheme by checkRules,
// when the pool loads.
func LoadClassAssumptions(path string, layers []yamlx.Layer) (*ClassAssumptions, error) {
	var f classFile
	var ld yamlx.Loaded
	var layered *yamlx.Node // the layers' keys, with no file under them
	layers = ClassLayers(layers)
	where := path
	switch {
	case path != "":
		var err error
		if ld, err = yamlx.LoadWith(path, FileOptions(ClassPathKeys, layers), &f); err != nil {
			return nil, err
		}
	case len(layers) > 0:
		// No file: the layers' keys merged over nothing.
		doc := &yamlx.Node{Kind: yamlx.MapNode}
		last := filepath.Dir(layers[len(layers)-1].Path) // what the merged paths are relative to
		for _, ly := range layers {
			top, _, err := yamlx.ReadLayer(ly.Path, FileOptions(nil, nil))
			if err != nil {
				return nil, err
			}
			if err := ly.Edit(top); err != nil {
				return nil, err
			}
			if n, key := yamlx.FindOperator(top); n != nil {
				return nil, fmt.Errorf("%s:%d: %s scales or adds to a value, and the asset class has no assumptions file to give one: give the class an assumptions file, or a value here", ly.Path, n.Line, key)
			}
			yamlx.RewritePaths(top, ClassPathKeys, filepath.Dir(ly.Path), last)
			if err := yamlx.ResolveRuleLinks(doc, top, assumptions.HoldingRuleWord); err != nil {
				return nil, err
			}
			doc = yamlx.Merge(doc, top)
			ld.Sources = append([]string{ly.Path}, ld.Sources...)
		}
		doc.Delete(yamlx.FormatVersionKey)
		if err := doc.Decode(&f); err != nil {
			return nil, err
		}
		layered, where = doc, strings.Join(ld.Sources, ", ")
	}
	base := path
	if base == "" && len(ld.Sources) > 0 {
		base = ld.Sources[0] // the layers alone: the last one's folder
		ld.Paths = yamlx.PathsAt(layered, ClassPathKeys, base)
	}
	if err := resolveTables(&f, base); err != nil {
		if fe := (*yamlx.FileError)(nil); errors.As(err, &fe) {
			return nil, fe
		}
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	a, errs := loadClassKeys(&f)
	errs = append(errs, assumptions.UnusedOperators(&f)...)
	a.SourceFile, a.SourceFiles, a.SourceSHA256, a.Operators = path, ld.Sources, ld.SHA256, ld.Operators
	a.TableFiles = yamlx.Files(ld.Paths)
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	return a, nil
}

// classKeys are the per-holding keys of an assumptions file: what each
// holding's investment expense, default rate, call threshold, extension
// and prepayment resolve from.
type classKeys struct {
	InvestmentExpense        assumptions.HoldingRules[float64] `yaml:"investment_expense" index_scope:"holdings" blank:"0" blankclass:"additive"` // optional; default 0
	Defaults                 *classDefaults                    `yaml:"defaults"`
	RequireScenarioCashflows *bool                             `yaml:"require_scenario_cashflows"` // optional; default false
	Calls                    *struct {
		Threshold assumptions.HoldingRules[float64] `yaml:"threshold" blank:"0.01" blankclass:"feature"` // optional; default DefaultCallThreshold
	} `yaml:"calls"` // optional; callable bonds (calls.go)
	Extension  *extensionKeys `yaml:"extension"` // optional; mortgage balloon extension (extension.go)
	Prepayment *struct {
		CPR assumptions.HoldingRules[assumptions.YearList] `yaml:"cpr" index_scope:"holdings" blank:"0" blankclass:"feature"` // optional; default 0 (held to maturity)
	} `yaml:"prepayment"` // optional; mortgage loans (prepayment.go)
}

// classDefaults are the per-holding keys of an assumptions file's defaults.
type classDefaults struct {
	Rate     assumptions.HoldingRules[float64] `yaml:"rate" index_scope:"holdings" blank:"0" blankclass:"rate"`         // optional; default 0
	ByRating any                               `yaml:"by_rating"`                                                       // the old key: an error
	Scalars  []float64                         `yaml:"scalar_by_projection_year" blank:"1" blankclass:"multiplicative"` // optional; default all 1
}

// The per-holding keys of an assumptions file, as a layer splits them
// (ClassLayers, PortfolioLayers): top-level keys, and the keys under
// defaults.
var (
	classTopKeys      = []string{"investment_expense", "require_scenario_cashflows", "calls", "extension", "prepayment"}
	classDefaultsKeys = []string{"rate", "scalar_by_projection_year", "by_rating"}
)

// ClassLayers are layers (a sensitivity's files) as an asset class's
// assumptions file takes them: each with only its per-holding keys.
func ClassLayers(layers []yamlx.Layer) []yamlx.Layer {
	return splitLayers(layers, true)
}

// PortfolioLayers are layers as a portfolio assumptions file takes them:
// each without its per-holding keys (a key neither file takes stays, and
// is the portfolio file's error).
func PortfolioLayers(layers []yamlx.Layer) []yamlx.Layer {
	return splitLayers(layers, false)
}

// splitLayers keeps each layer's per-holding keys (class) or the rest.
func splitLayers(layers []yamlx.Layer, class bool) []yamlx.Layer {
	if len(layers) == 0 {
		return nil
	}
	out := make([]yamlx.Layer, len(layers))
	for i, ly := range layers {
		edit := ly.Edit
		out[i] = yamlx.Layer{Path: ly.Path, Edit: func(doc *yamlx.Node) error {
			if edit != nil {
				if err := edit(doc); err != nil {
					return err
				}
			}
			splitKeys(doc, class)
			return nil
		}}
	}
	return out
}

// splitKeys removes from doc the keys of the other file: in a class's
// layer every key but the per-holding ones, in a portfolio's those.
func splitKeys(doc *yamlx.Node, class bool) {
	if doc == nil || doc.Kind != yamlx.MapNode {
		return
	}
	for _, k := range slices.Clone(doc.Keys) {
		switch {
		case k == "defaults":
			d := doc.Get(k)
			if d.Kind != yamlx.MapNode {
				continue // a null removes defaults from both
			}
			for _, dk := range slices.Clone(d.Keys) {
				if slices.Contains(classDefaultsKeys, dk) != class {
					d.Delete(dk)
				}
			}
			if len(d.Keys) == 0 {
				doc.Delete(k)
			}
		case k == yamlx.ExtendsKey || k == yamlx.FormatVersionKey:
		case slices.Contains(classTopKeys, k) != class:
			doc.Delete(k)
		}
	}
}

// loadClassKeys names and checks the per-holding keys k. Their rules'
// conditions are checked against the portfolio's rating scheme later
// (checkRules).
func loadClassKeys(k *classKeys) (*ClassAssumptions, []error) {
	a := &ClassAssumptions{}
	var errs errList
	if k.InvestmentExpense.IsSet() {
		a.expense = k.InvestmentExpense.Named("investment_expense")
		errs = append(errs, a.expense.Validate(func(x float64) error {
			if x < 0 || x > 0.05 {
				return fmt.Errorf("investment_expense = %v looks wrong (use a decimal, e.g. 0.0010 for 10 bps)", x)
			}
			return nil
		})...)
	}
	if d := k.Defaults; d != nil {
		if d.ByRating != nil {
			errs = append(errs, errors.New("defaults.by_rating is not read: give defaults.rate a rule by rating ({rating: A, value: 0.001})"))
		}
		if d.Rate.IsSet() {
			a.rate = d.Rate.Named("defaults.rate")
			errs = append(errs, a.rate.Validate(checkDefaultRate("defaults.rate"))...)
		}
		var err error
		if a.scalars, err = checkScalars(d.Scalars); err != nil {
			errs = append(errs, err)
		}
	}
	if k.RequireScenarioCashflows != nil {
		a.RequireScenarioCashflows = *k.RequireScenarioCashflows
	}
	if k.Calls != nil && k.Calls.Threshold.IsSet() {
		a.callThreshold = k.Calls.Threshold.Named("calls.threshold")
		errs = append(errs, a.callThreshold.Validate(func(x float64) error {
			if !(x >= 0 && x < 1) {
				return fmt.Errorf("calls.threshold = %v looks wrong: use a decimal (0.01 for 1%%), at least 0 and below 1", x)
			}
			return nil
		})...)
	} // blank: DefaultCallThreshold, as with no calls block
	if k.Extension != nil {
		errs = append(errs, a.loadExtension(k.Extension)...)
	}
	if k.Prepayment != nil && k.Prepayment.CPR.IsSet() {
		a.cpr = k.Prepayment.CPR.Named("prepayment.cpr")
		errs = append(errs, a.cpr.Validate(func(x assumptions.YearList) error {
			for y, v := range x {
				if !(v >= 0 && v < 1) {
					at := ""
					if len(x) > 1 {
						at = fmt.Sprintf(" in loan year %d", y+1)
					}
					return fmt.Errorf("prepayment.cpr = %v%s looks wrong: an annual rate, a decimal (0.05 for 5%%), at least 0 and below 1", v, at)
				}
			}
			return nil
		})...)
	} // blank: 0, held to maturity, as with no prepayment block
	return a, errs
}

// checkRules checks the conditions of the class's rules (checkHoldingRules)
// in scheme, the portfolio's ratings.scheme, putting each rating in its
// scheme's form. An error names the class's file.
func (a *ClassAssumptions) checkRules(scheme string) error {
	var errs []error
	for _, r := range []*assumptions.HoldingRules[float64]{&a.expense, &a.rate, &a.callThreshold, &a.extension.Trigger, &a.extension.Share, &a.extension.Months, &a.extension.RefinanceTermYears} {
		if r.IsSet() {
			errs = append(errs, checkHoldingRules(r, scheme)...)
		}
	}
	if a.cpr.IsSet() {
		errs = append(errs, checkHoldingRules(&a.cpr, scheme)...)
	}
	if err := errors.Join(errs...); err != nil {
		if a.SourceFile != "" {
			return fmt.Errorf("%s: %w", a.SourceFile, err)
		}
		return err
	}
	return nil
}

// cprFor is prepayment.cpr for a holding: its rule's value, nil (held to
// maturity) when the file does not give it, no rule names the holding, or
// every value is 0. A CPR above 0 for any holding but a mortgage loan is an
// error.
func (a *ClassAssumptions) cprFor(h assumptions.Holding, misses *assumptions.HoldingMisses) (assumptions.YearList, *assumptions.IndexSchedule, error) {
	if !a.cpr.IsSet() || a.cpr.NoRow(h, misses) || !a.cpr.Matches(h) {
		return nil, nil, nil
	}
	if s := a.cpr.Schedule(h); s != nil { // a table along a holding index (TB1b)
		if !anyAbove0(s) {
			return nil, nil, nil
		}
		if h.Kind != KindMortgages {
			return nil, nil, fmt.Errorf("prepayment.cpr applies to mortgage holdings: %s gives %s (kind %s) a CPR of %v; add a kind column with mortgages to the table", a.cpr.Table(), h.ID, h.Kind, s.Values)
		}
		return scheduleList(s), s, nil
	}
	x, err := a.cpr.ForHolding(h)
	if err != nil || !slices.ContainsFunc(x, func(v float64) bool { return v > 0 }) {
		return nil, nil, err
	}
	if h.Kind != KindMortgages {
		return nil, nil, fmt.Errorf("prepayment.cpr applies to mortgage holdings: a rule gives %s (kind %s) a CPR of %v; add kind: mortgages to the rule", h.ID, h.Kind, []float64(x))
	}
	return x, nil, nil
}

// callThresholdFor is calls.threshold for a callable holding: its rule's
// value, DefaultCallThreshold when the file does not give it.
func (a *ClassAssumptions) callThresholdFor(h assumptions.Holding, misses *assumptions.HoldingMisses) (float64, error) {
	if !a.callThreshold.IsSet() || a.callThreshold.NoRow(h, misses) || a.callThreshold.LeftOut(h) {
		return DefaultCallThreshold, nil
	}
	return a.callThreshold.ForHolding(h)
}

// checkDefaultRate is the check of an annual default rate at key.
func checkDefaultRate(key string) func(float64) error {
	return func(q float64) error {
		if q < 0 || q >= 0.5 {
			return fmt.Errorf("%s = %v looks wrong (use a decimal, e.g. 0.0020 for 20 bps)", key, q)
		}
		return nil
	}
}

// checkScalars checks defaults.scalar_by_projection_year and returns it,
// nil when absent or every value is 1.
func checkScalars(sc []float64) ([]float64, error) {
	if sc == nil {
		return nil, nil
	}
	var errs []error
	if err := yamlx.Withins("defaults.scalar_by_projection_year", sc, 0, 100); err != nil {
		errs = append(errs, yamlx.Hint(err, "a multiplier of the default rates"))
	}
	if len(sc) == 0 {
		errs = append(errs, errors.New("defaults.scalar_by_projection_year is empty: give a multiplier for year 1 (and later years), or remove it"))
	}
	ones := true
	for _, v := range sc {
		ones = ones && v == 1
	}
	if ones {
		return nil, errors.Join(errs...)
	}
	return sc, errors.Join(errs...)
}

// checkHoldingRules checks the values a rule list matches the holding keys
// on: a rating in the scheme or the cm scale (kept in its scale's form), a
// sector in the asset classes, a kind in assumptions.HoldingKinds, a
// statement_schedule D, B or BA.
func checkHoldingRules[T any](h *assumptions.HoldingRules[T], scheme string) []error {
	errs := h.MapCondition("rating", func(r string) (string, error) {
		if scheme == "" {
			if c, err := yamlx.ChoiceUpper("rating", r, ratingScales[RatingsCM]...); err == nil {
				return c, nil
			}
			return r, errors.New("a rating rule needs ratings.scheme (a CM1 … CM5 commercial mortgage rating needs none)")
		}
		return checkRatingKey(scheme, r)
	})
	errs = append(errs, h.MapCondition("statement_schedule", func(s string) (string, error) {
		c, err := checkStatementSchedule(s)
		if err == nil && c == "" {
			return s, errors.New("give a statement schedule (" + strings.Join(StatementSchedules, ", ") + ")")
		}
		return c, err
	})...)
	errs = append(errs, h.MapCondition("sector", func(s string) (string, error) {
		c, err := checkClass(s)
		if err == nil && c == "" {
			return s, errors.New("give an asset class")
		}
		return c, err
	})...)
	return append(errs, h.MapCondition("kind", func(k string) (string, error) {
		return yamlx.Choice("kind", k, assumptions.HoldingKinds...)
	})...)
}

// holdingName names a holding for messages: its ID and file.
func holdingName(h assumptions.Holding) string {
	if h.File == "" {
		return "asset " + h.ID
	}
	return fmt.Sprintf("asset %s (%s)", h.ID, h.File)
}

// hasKey reports whether m has key k.
func hasKey[V any](m map[string]V, k string) bool {
	_, ok := m[k]
	return ok
}

// HasSalePriority reports whether the file gives sale_priority.
func (a *PortfolioAssumptions) HasSalePriority() bool { return a.sale.IsSet() }

// forHolding resolves the assumptions of one holding: its sale tier from
// the portfolio's sale_priority, the rest from cls, its holdings'
// per-holding assumptions.
func (a *PortfolioAssumptions) forHolding(h assumptions.Holding, cls *ClassAssumptions, misses *assumptions.HoldingMisses) (holdingAssumptions, error) {
	x := holdingAssumptions{scalars: cls.scalars, tier: 1}
	var errs []error
	var err error
	if a.sale.IsSet() && !a.sale.LeftOut(h) {
		if x.tier, err = a.sale.ForHolding(h); err != nil {
			errs = append(errs, err)
		} else if h.Kind == "external" && x.tier != saleNever {
			errs = append(errs, fmt.Errorf("sale_priority: %s is an external asset, and its tier is %s: external assets are hold-only, so give them never ({kind: external, value: never})", holdingName(h), x.tier))
		}
	}
	if x.expense, x.expenseAt, err = resolveRate(&cls.expense, h, misses); err != nil {
		errs = append(errs, err)
	}
	if q, ok := cls.byRating[h.Rating]; ok && h.Rating != "" {
		x.defaultRate = q
	} else if x.defaultRate, x.rateAt, err = resolveRate(&cls.rate, h, misses); err != nil {
		errs = append(errs, err)
	}
	return x, errors.Join(errs...)
}

// resolveRate is a per-holding rate for a holding: its rule's value, and
// its table row's schedule when the table steps along a holding index
// (TB1b); 0 (the key's blank) for a key not given, or a table with no row
// for the holding (counted in misses).
func resolveRate(r *assumptions.HoldingRules[float64], h assumptions.Holding, misses *assumptions.HoldingMisses) (float64, *assumptions.IndexSchedule, error) {
	if !r.IsSet() || r.NoRow(h, misses) {
		return 0, nil, nil
	}
	if s := r.Schedule(h); s != nil {
		return s.Values[0], s, nil
	}
	x, err := r.ForHolding(h)
	return x, nil, err
}

// resolveTables reads the tables a decoded asset file's holding rules name
// (from_table), relative to the file at base, then checks none is left
// unread (assumptions.PendingTables): a table file that cannot be found is
// returned alone, as any missing file is.
func resolveTables(f any, base string) error {
	errs := assumptions.ResolveTables(f, base)
	for _, err := range errs {
		var fe *yamlx.FileError
		if errors.As(err, &fe) {
			return fe
		}
	}
	return errors.Join(append(errs, assumptions.PendingTables(f)...)...)
}

// attributes are the holdings attributes the portfolio's own rules
// (sale_priority) match on or read.
func (a *PortfolioAssumptions) attributes() []string {
	return ruleAttributes(a.sale)
}

// attributes are the holdings attributes the rules match on or read.
func (a *ClassAssumptions) attributes() []string {
	x := &a.extension
	return ruleAttributes(a.expense, a.rate, a.callThreshold, x.Trigger, x.Share, x.Months, x.RefinanceTermYears, a.cpr)
}

// ruleAttributes are the holdings attributes (not the holding keys) some
// rule set matches on or reads, sorted, each once.
func ruleAttributes(rules ...interface{ Attributes() []string }) []string {
	var out []string
	for _, r := range rules {
		for _, k := range r.Attributes() {
			if !slices.Contains(assumptions.HoldingRuleKeys(), k) && !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	slices.Sort(out)
	return out
}

// NumericKeys are the number keys of an asset file of shape (a portfolio's,
// a class's, a stress's or a strategy's: PortfolioFileShape,
// ClassFileShape, PortfolioLayerShape, StrategyFileShape), what an operator
// ({times: x}, {plus: x}) applies to: numbers and holding rules of them,
// lists of numbers (a value by year) and holding rules of them, in the
// file's field order. A key inside a list of blocks (a strategy's
// templates) is left out: a list replaces its base's whole, so an operator
// in one has no base. The GUI's schema reads it (Operator).
func NumericKeys(shape any) []assumptions.NumericKey {
	var out []assumptions.NumericKey
	for _, k := range assumptions.NumericKeysOf(reflect.TypeOf(shape),
		[]reflect.Type{reflect.TypeFor[float64](), reflect.TypeFor[assumptions.HoldingRules[float64]]()},
		[]reflect.Type{reflect.TypeFor[[]float64](), reflect.TypeFor[assumptions.YearList](), reflect.TypeFor[assumptions.HoldingRules[assumptions.YearList]]()}) {
		if !strings.Contains(k.Key, "[]") {
			out = append(out, k)
		}
	}
	return out
}
