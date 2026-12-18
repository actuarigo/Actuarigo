package reporting

// The valuation file's ifrs17: key (IF1a §3, D9): a product's IFRS 17 facts
// by line, the cohorts' margin, how each block's cohorts are formed (IP1
// §4) and the opening at a first close. Every key
// is blank unless given, and a blank runs at its declared meaning; the
// compiler reads the blanks a line's product gives (the built-in's
// products.csv) and checks the line names against the model.

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// IFRS17Regime is the IFRS 17 basis's regime (regimes/ifrs17/plan.yaml).
const IFRS17Regime = "ifrs17"

// The choices of the ifrs17: key (IF1a §3).
var (
	IFRS17CoverageUnits        = []string{"death_benefit", "annuity_payment", "account_value", "policies", "premium"}
	IFRS17InvestmentComponents = []string{"cash_value", "account_value", "none"}
	IFRS17FinanceIncome        = []string{"profit_or_loss", "oci"}
	IFRS17Openings             = []string{"fresh_start", "given"}
	IFRS17CohortsBy            = []string{"product_type", "whole_block"}
)

// The blanks of the ifrs17: key that are a choice.
const (
	IFRS17FinanceIncomeBlank = "profit_or_loss"
	IFRS17OpeningBlank       = "fresh_start"
	IFRS17CohortsByBlank     = "product_type"
	// IFRS17WholeBlock is the choice whose cohorts are each the whole
	// block's issue year and profitability (IP1 §4, D5).
	IFRS17WholeBlock = "whole_block"
)

// IFRS17 is a valuation's ifrs17: key, loaded. A blank or absent key is
// every blank meaning.
type IFRS17 struct {
	// Lines are the lines the key gives, by line name; a line not given
	// has every blank.
	Lines map[string]IFRS17Line
	// NoSignificantRiskMargin is the margin, a share of the PV of
	// premiums: a profitable record whose result at initial recognition is
	// at or below minus the margin times its PV of premiums (profitable by
	// at least the margin) is put in the group with no significant
	// possibility of becoming onerous (P6); nil for blank: no contract is put
	// in that profitability.
	NoSignificantRiskMargin *float64
	// Opening is fresh_start or given (D12); blank fresh_start.
	Opening string
	// Treaties are the reinsurance treaties held the key gives, by treaty
	// name (IF6a); a treaty not given has every blank.
	Treaties map[string]IFRS17Treaty
	// Blocks are the blocks the key gives, by block name (IP1 §4, D5); a
	// block not given has every blank.
	Blocks map[string]IFRS17Block
}

// IFRS17Block is one block's IFRS 17 choices (IP1 §4, D5).
type IFRS17Block struct {
	// CohortsBy is product_type (a cohort is one product type's) or
	// whole_block (every product of the block shares its cohorts); blank
	// product_type.
	CohortsBy string
}

// CohortsBy is the block's choice of how its cohorts are formed (the
// blank, product_type, when the key gives none).
func (f IFRS17) CohortsBy(block string) string {
	if b, ok := f.Blocks[block]; ok && b.CohortsBy != "" {
		return b.CohortsBy
	}
	return IFRS17CohortsByBlank
}

// IFRS17Treaty is one reinsurance treaty's IFRS 17 facts as a contract
// held (IF6a).
type IFRS17Treaty struct {
	// NonPerformance is the share of the expected recoveries the
	// reinsurer is expected not to pay (paragraph 63); blank 0.
	NonPerformance float64
}

// Treaty is the facts given for the treaty (every blank when the key
// gives none).
func (f IFRS17) Treaty(name string) IFRS17Treaty { return f.Treaties[name] }

// IFRS17Line is one line's IFRS 17 facts (IF1a §3.1). A text left "" and a
// pointer left nil are blank: the compiler reads its meaning.
type IFRS17Line struct {
	// OutOfScope: in_scope: false (P3); blank in scope.
	OutOfScope bool
	// CoverageUnits and InvestmentComponent: blank, the product's row of
	// the built-in's products.csv (P13, D5, §3.4).
	CoverageUnits, InvestmentComponent string
	// IlliquidityPremium is added to every spot of the current curve (P8);
	// blank 0.
	IlliquidityPremium float64
	// FinanceIncome is profit_or_loss or oci (P16); blank profit_or_loss.
	FinanceIncome string
	// OnerousRALoad is the onerous test's risk adjustment load (D10); nil
	// for blank: the line's ratio of risk adjustment to the present value
	// of outflows at the prior close; at a first close, or with no ratio
	// there, no load, said once per line (IP1 §2, D2).
	OnerousRALoad *float64
}

// Line is the facts given for line (every blank when the key gives none).
func (f IFRS17) Line(name string) IFRS17Line {
	l, ok := f.Lines[name]
	if !ok {
		return IFRS17Line{FinanceIncome: IFRS17FinanceIncomeBlank}
	}
	return l
}

// OutOfScope are the lines the key marks out of scope, sorted.
func (f IFRS17) OutOfScope() []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(f.Lines)) {
		if f.Lines[name].OutOfScope {
			out = append(out, name)
		}
	}
	return out
}

// LinesOutOfScope are the lines the valuation's basis leaves out of its
// scope by the valuation file (IF1a §4.1): IFRS 17's lines marked out of
// scope, none for any other regime.
func (s Setup) LinesOutOfScope(regime string) []string {
	if regime != IFRS17Regime || regime != s.Regime {
		return nil
	}
	return s.IFRS17.OutOfScope()
}

type ifrs17File struct {
	Lines    map[string]*ifrs17LineFile   `yaml:"lines"`
	Groups   *ifrs17GroupsFile            `yaml:"groups"`
	Opening  *string                      `yaml:"opening" blank:"fresh_start" blankclass:"feature"`
	Treaties map[string]*ifrs17TreatyFile `yaml:"treaties"`
	Blocks   map[string]*ifrs17BlockFile  `yaml:"blocks"`
}

// ifrs17BlockFile is a block's entry under ifrs17: blocks (IP1 §4).
type ifrs17BlockFile struct {
	CohortsBy *string `yaml:"cohorts_by" blank:"product_type" blankclass:"feature"`
}

// IFRS17BlockShape is a block's entry under ifrs17: blocks as its yaml
// tags give it, for the schema's rows (internal/gui).
func IFRS17BlockShape() any { return ifrs17BlockFile{} }

// ifrs17TreatyFile is a treaty's entry under ifrs17: treaties.
type ifrs17TreatyFile struct {
	NonPerformance *float64 `yaml:"non_performance" blank:"0" blankclass:"additive"`
}

// IFRS17TreatyShape is a treaty's entry under ifrs17: treaties as its yaml
// tags give it, for the schema's rows (internal/gui).
func IFRS17TreatyShape() any { return ifrs17TreatyFile{} }

type ifrs17GroupsFile struct {
	NoSignificantRiskMargin *float64 `yaml:"no_significant_risk_margin" blank:"no contract is put in that profitability" blankclass:"feature"`
}

// ifrs17LineFile is a line's entry under ifrs17: lines.
type ifrs17LineFile struct {
	InScope             *bool    `yaml:"in_scope" blank:"in scope" blankclass:"feature"`
	CoverageUnits       *string  `yaml:"coverage_units" blank:"the product's default" blankclass:"feature"`
	InvestmentComponent *string  `yaml:"investment_component" blank:"the product's default" blankclass:"feature"`
	IlliquidityPremium  *float64 `yaml:"illiquidity_premium" blank:"0" blankclass:"additive"`
	FinanceIncome       *string  `yaml:"finance_income" blank:"profit_or_loss" blankclass:"feature"`
	OnerousRALoad       *float64 `yaml:"onerous_ra_load" blank:"the product's ratio of risk adjustment to the present value of outflows at the prior close; at a first close, or with no ratio there, no load" blankclass:"feature"`
}

// IFRS17LineShape is a line's entry under ifrs17: lines as its yaml tags
// give it, for the schema's rows (internal/gui).
func IFRS17LineShape() any { return ifrs17LineFile{} }

// loadIFRS17 checks and loads the ifrs17: key.
func loadIFRS17(f *ifrs17File) (IFRS17, error) {
	out := IFRS17{Opening: IFRS17OpeningBlank}
	if f == nil {
		return out, nil
	}
	var errs []error
	choice := func(key string, v *string, values []string) string {
		if v == nil || strings.TrimSpace(*v) == "" {
			return ""
		}
		s := strings.TrimSpace(*v)
		if !slices.Contains(values, s) {
			errs = append(errs, fmt.Errorf("ifrs17: %s: %q is not one of %s", key, s, strings.Join(values, ", ")))
		}
		return s
	}
	for _, name := range slices.Sorted(maps.Keys(f.Lines)) {
		lf := f.Lines[name]
		l := IFRS17Line{FinanceIncome: IFRS17FinanceIncomeBlank}
		if lf != nil {
			where := "lines: " + name + ": "
			l.OutOfScope = lf.InScope != nil && !*lf.InScope
			l.CoverageUnits = choice(where+"coverage_units", lf.CoverageUnits, IFRS17CoverageUnits)
			l.InvestmentComponent = choice(where+"investment_component", lf.InvestmentComponent, IFRS17InvestmentComponents)
			if fi := choice(where+"finance_income", lf.FinanceIncome, IFRS17FinanceIncome); fi != "" {
				l.FinanceIncome = fi
			}
			if lf.IlliquidityPremium != nil {
				l.IlliquidityPremium = *lf.IlliquidityPremium
			}
			l.OnerousRALoad = lf.OnerousRALoad
		}
		if out.Lines == nil {
			out.Lines = map[string]IFRS17Line{}
		}
		out.Lines[name] = l
	}
	if g := f.Groups; g != nil {
		out.NoSignificantRiskMargin = g.NoSignificantRiskMargin
	}
	if o := choice("opening", f.Opening, IFRS17Openings); o != "" {
		out.Opening = o
	}
	for _, name := range slices.Sorted(maps.Keys(f.Treaties)) {
		t := IFRS17Treaty{}
		if tf := f.Treaties[name]; tf != nil && tf.NonPerformance != nil {
			t.NonPerformance = *tf.NonPerformance
		}
		if out.Treaties == nil {
			out.Treaties = map[string]IFRS17Treaty{}
		}
		out.Treaties[name] = t
	}
	for _, name := range slices.Sorted(maps.Keys(f.Blocks)) {
		b := IFRS17Block{}
		if bf := f.Blocks[name]; bf != nil {
			b.CohortsBy = choice("blocks: "+name+": cohorts_by", bf.CohortsBy, IFRS17CohortsBy)
		}
		if out.Blocks == nil {
			out.Blocks = map[string]IFRS17Block{}
		}
		out.Blocks[name] = b
	}
	return out, errors.Join(errs...)
}
