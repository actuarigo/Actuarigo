package compile

// IFRS 17 built in (IF1a): the basis's scope by line, the facts each line
// reads (the valuation file's ifrs17: key over the products table's
// blanks), and ifrs17_scope, which says once per line what the scope
// leaves out.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// IFRS17ProductsFile is the built-in's table of the program's blanks by
// product type, beside its plan.
const IFRS17ProductsFile = "products.csv"

// IFRS17ProductColumns are the products table's header.
var IFRS17ProductColumns = []string{"product", "coverage_units", "investment_component"}

// IFRS17Product is one product type's blanks (IF1a §1.4): its coverage
// units and its investment component.
type IFRS17Product struct {
	CoverageUnits, InvestmentComponent string
}

// LoadIFRS17Products reads the products table at path: one row for each
// product type of the engine, each value one of the ifrs17: key's choices.
func LoadIFRS17Products(path string) (map[string]IFRS17Product, error) {
	rows, err := readIFRS17ProductTable(path, IFRS17ProductColumns, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]IFRS17Product{}
	var errs []error
	for _, r := range rows {
		row := IFRS17Product{CoverageUnits: r.fields[1], InvestmentComponent: r.fields[2]}
		switch {
		case !slices.Contains(reporting.IFRS17CoverageUnits, row.CoverageUnits):
			errs = append(errs, fmt.Errorf("%s:%d: coverage_units %q is not one of %s", path, r.line, row.CoverageUnits, strings.Join(reporting.IFRS17CoverageUnits, ", ")))
		case !slices.Contains(reporting.IFRS17InvestmentComponents, row.InvestmentComponent):
			errs = append(errs, fmt.Errorf("%s:%d: investment_component %q is not one of %s", path, r.line, row.InvestmentComponent, strings.Join(reporting.IFRS17InvestmentComponents, ", ")))
		default:
			out[r.fields[0]] = row
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// productTableRow is one row of a built-in table keyed by product type:
// its fields (trimmed) and its line in the file.
type productTableRow struct {
	fields []string
	line   int
}

// readIFRS17ProductTable reads a built-in table keyed by product type at
// path (# comments; the header columns): one row for each product type of
// the engine and for each of also, none twice, none unknown.
func readIFRS17ProductTable(path string, columns, also []string) ([]productTableRow, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := yamlx.NewCSVReader(f)
	r.Comment = '#'
	r.FieldsPerRecord = len(columns)
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i, h := range head {
		if strings.TrimSpace(h) != columns[i] {
			return nil, fmt.Errorf("%s: the header is %s", path, strings.Join(columns, ","))
		}
	}
	keys := append(slices.Clone(projection.ProductTypes), also...)
	seen := map[string]bool{}
	var out []productTableRow
	var errs []error
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		line, _ := r.FieldPos(0)
		fields := make([]string, len(rec))
		for i, v := range rec {
			fields[i] = strings.TrimSpace(v)
		}
		switch product := fields[0]; {
		case !slices.Contains(keys, product):
			errs = append(errs, fmt.Errorf("%s:%d: product %q is not one of %s", path, line, product, strings.Join(keys, ", ")))
		case seen[product]:
			errs = append(errs, fmt.Errorf("%s:%d: product %s has a row already", path, line, product))
		default:
			seen[product] = true
			out = append(out, productTableRow{fields: fields, line: line})
		}
	}
	for _, p := range keys {
		if !seen[p] {
			errs = append(errs, fmt.Errorf("%s: product %s has no row", path, p))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// IFRS17MissingFile is the built-in's table of what IFRS 17 does not
// cover in this version, by product type, beside its products table (IF5
// §4, D1).
const IFRS17MissingFile = "missing.csv"

// IFRS17MissingColumns are the missing table's header.
var IFRS17MissingColumns = []string{"product", "label", "missing"}

// IFRS17MissingCommon is the missing table's row for every product.
const IFRS17MissingCommon = "common"

// IFRS17Missing is one row of the missing table: the product type in words
// and what is not covered for it.
type IFRS17Missing struct {
	Label, Missing string
}

// LoadIFRS17Missing reads the missing table at path: one row for each
// product type of the engine and the common row, each with a label and a
// text.
func LoadIFRS17Missing(path string) (map[string]IFRS17Missing, error) {
	rows, err := readIFRS17ProductTable(path, IFRS17MissingColumns, []string{IFRS17MissingCommon})
	if err != nil {
		return nil, err
	}
	out := map[string]IFRS17Missing{}
	var errs []error
	for _, r := range rows {
		if r.fields[1] == "" || r.fields[2] == "" {
			errs = append(errs, fmt.Errorf("%s:%d: product %s has no label or no text", path, r.line, r.fields[0]))
			continue
		}
		out[r.fields[0]] = IFRS17Missing{Label: r.fields[1], Missing: r.fields[2]}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// IFRS17MissingCommonText is the close's line, once, of what IFRS 17 does
// not cover in this version for every product.
func IFRS17MissingCommonText(m IFRS17Missing) string {
	return "Not covered by IFRS 17 in this version, for every product: " + m.Missing
}

// IFRS17MissingLineText is the close's line, once for each line valued, of
// what IFRS 17 does not cover for the line's product beyond the common
// list.
func IFRS17MissingLineText(line string, m IFRS17Missing) string {
	return fmt.Sprintf("%s (%s): not covered by IFRS 17 in this version beyond the list for every product: %s", line, m.Label, m.Missing)
}

// ifrs17MissingInformation are the close's lines of what IFRS 17 does not
// cover (IF5 §4): the common list once, then each in-scope line with an
// in-force file, its product's row. A plan folder with no missing table (a
// plan of one's own) says nothing.
func (c *compiler) ifrs17MissingInformation(dir string, inScope func(projection.Line) bool) ([]string, error) {
	path := filepath.Join(dir, IFRS17MissingFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	table, err := LoadIFRS17Missing(path)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, l := range c.model.Lines() {
		if l.Inforce == "" || !inScope(l) {
			continue
		}
		lines = append(lines, IFRS17MissingLineText(l.Name, table[string(l.Product)]))
	}
	if len(lines) == 0 {
		return nil, nil
	}
	return append([]string{IFRS17MissingCommonText(table[IFRS17MissingCommon])}, lines...), nil
}

// IFRS17LineFacts are a line's IFRS 17 facts with every blank read: the
// valuation file's ifrs17: key, the products table, and its cohorts'
// finance income choice (IF1a §3.5; IP1 §4.4).
type IFRS17LineFacts struct {
	Line, Product string
	// Block and CohortProduct are the first two parts of the line's
	// cohorts' labels (IP1 §4.1): its block (IFRS17NoBlock where it is in
	// no block, P2), then its product type, or IFRS17WholeBlock in a block
	// whose cohorts are by whole block.
	Block, CohortProduct               string
	CoverageUnits, InvestmentComponent string
	IlliquidityPremium                 float64
	FinanceIncome                      string
	OnerousRALoad                      *float64
	InScope                            bool
}

// ifrs17Facts are the facts of each line of lines (the model's order), and
// one information line for each line whose finance income choice its
// cohorts do not take (IP1 §4.4, P4: the first line of products sharing
// cohorts in the model's order keeps its choice). place gives a line's
// cohort block and entity (cohortPlace).
func ifrs17Facts(f reporting.IFRS17, products map[string]IFRS17Product, lines []projection.Line, place func(string) (block, entity string, declared bool)) ([]IFRS17LineFacts, []string) {
	var out []IFRS17LineFacts
	var info []string
	type key struct{ entity, block, product string }
	first := map[key]IFRS17LineFacts{}
	for _, l := range lines {
		given := f.Line(l.Name)
		product := string(l.Product)
		block, entity, declared := place(l.Name)
		facts := IFRS17LineFacts{Line: l.Name, Product: product, Block: block, CohortProduct: product, CoverageUnits: given.CoverageUnits, InvestmentComponent: given.InvestmentComponent,
			IlliquidityPremium: given.IlliquidityPremium, FinanceIncome: given.FinanceIncome, OnerousRALoad: given.OnerousRALoad, InScope: !given.OutOfScope}
		if declared && f.CohortsBy(block) == reporting.IFRS17WholeBlock {
			facts.CohortProduct = reporting.IFRS17WholeBlock
		}
		if facts.FinanceIncome == "" {
			facts.FinanceIncome = reporting.IFRS17FinanceIncomeBlank
		}
		if row, ok := products[product]; ok {
			if facts.CoverageUnits == "" {
				facts.CoverageUnits = row.CoverageUnits
			}
			if facts.InvestmentComponent == "" {
				facts.InvestmentComponent = row.InvestmentComponent
			}
		}
		if facts.InScope {
			k := key{entity, facts.Block, facts.CohortProduct}
			if lead, ok := first[k]; !ok {
				first[k] = facts
			} else if lead.FinanceIncome != facts.FinanceIncome {
				info = append(info, IFRS17FinanceIncomeSharedText(lead.Line, l.Name, lead.FinanceIncome, facts.FinanceIncome))
				facts.FinanceIncome = lead.FinanceIncome
			}
		}
		out = append(out, facts)
	}
	return out, info
}

// IFRS17FinanceIncomeSharedText is the close's line for a line whose
// cohorts are shared with an earlier line of another finance income
// choice (IP1 §4.4, P4): the earlier line's choice is the cohorts'.
func IFRS17FinanceIncomeSharedText(lead, line, leadChoice, choice string) string {
	return fmt.Sprintf("%s and %s share cohorts, which take %s for insurance finance income or expenses from %s: the choice of %s for %s is not used.",
		lead, line, financeIncomeWords(leadChoice), lead, financeIncomeWords(choice), line)
}

// financeIncomeWords is a finance income choice in words.
func financeIncomeWords(choice string) string {
	if choice == "oci" {
		return "profit or loss and other comprehensive income"
	}
	return "profit or loss"
}

// IFRS17OutOfScopeText is the close's line for a line marked out of scope.
func IFRS17OutOfScopeText(line string) string {
	return fmt.Sprintf("%s is not valued under IFRS 17 (marked out of scope).", line)
}

// IFRS17UnknownProductText, IFRS17UnknownTreatyText and
// IFRS17UnknownBlockText are the run's stop when the valuation file's
// IFRS 17 facts name a product, treaty or block the model does not have
// (a product removed after it was given facts on Liabilities, say), in
// the pages' words: no key path.
func IFRS17UnknownProductText(name string) string {
	return fmt.Sprintf("the IFRS 17 valuation names a product, %s, that the model does not have", name)
}

// IFRS17UnknownTreatyText: see IFRS17UnknownProductText.
func IFRS17UnknownTreatyText(name string) string {
	return fmt.Sprintf("the IFRS 17 valuation names a reinsurance treaty, %s, that none of the model's products has", name)
}

// IFRS17UnknownBlockText: see IFRS17UnknownProductText.
func IFRS17UnknownBlockText(name string) string {
	return fmt.Sprintf("the IFRS 17 valuation names a block, %s, that none of its legal entities holds", name)
}

// checkIFRS17 checks an IFRS 17 basis's inputs against the model: each line
// the ifrs17: key names is a line of the model's file, each treaty a
// treaty of one of its lines, and the built-in's
// products table reads (a plan using the built-in's scope).
func (c *compiler) checkIFRS17(b *basis) error {
	if b.plan.Regime != reporting.IFRS17Regime {
		return nil
	}
	lines := c.model.Settings().Lines
	for _, name := range slices.Sorted(maps.Keys(c.setup.IFRS17.Lines)) {
		if !slices.ContainsFunc(lines, func(l projection.Line) bool { return l.Name == name }) {
			return fmt.Errorf("%s: %s", c.setup.File, IFRS17UnknownProductText(name))
		}
	}
	// Each treaty the key names is a treaty of one of the model's lines.
	treaties := map[string]bool{}
	for _, l := range lines {
		if ts := c.model.Treaties(l.Name); ts != nil {
			for _, t := range ts.Treaties {
				treaties[t.Name] = true
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.setup.IFRS17.Treaties)) {
		if !treaties[name] {
			return fmt.Errorf("%s: %s", c.setup.File, IFRS17UnknownTreatyText(name))
		}
	}
	// Each block the key names is a block of the valuation's entities (a
	// block holding one of its lines, declared in the structure).
	blocks := map[string]bool{}
	for _, l := range c.model.Lines() {
		if b, _, declared := c.cohortPlace(l.Name); declared {
			blocks[b] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.setup.IFRS17.Blocks)) {
		if !blocks[name] {
			return fmt.Errorf("%s: %s", c.setup.File, IFRS17UnknownBlockText(name))
		}
	}
	// The products table is the built-in's: read where a step of the plan
	// is the built-in's scope (a plan of the same regime of one's own has
	// no table).
	if !slices.ContainsFunc(b.plan.Steps, func(s plan.Step) bool { return s.Derived != nil && s.Derived.Fn == "ifrs17_scope" }) {
		return nil
	}
	_, err := LoadIFRS17Products(filepath.Join(b.plan.Dir, IFRS17ProductsFile))
	return err
}

// ifrs17ScopeNode is ifrs17_scope's node: the close's information on the
// lines the valuation leaves out of IFRS 17 (one line each) and on finance
// income choices a portfolio does not take. The in-scope records are those
// of the basis's scope (the compiler's scope: a line marked out of scope is
// in no step's), so the node values nothing itself.
func (c *compiler) ifrs17ScopeNode(fs *fstep, id string, deps []string, emit emitter) (string, error) {
	var info []string
	products, err := LoadIFRS17Products(filepath.Join(fs.b.plan.Dir, IFRS17ProductsFile))
	if err != nil {
		return "", err
	}
	lines := c.model.Lines()
	for _, l := range lines {
		if c.setup.IFRS17.Line(l.Name).OutOfScope {
			info = append(info, IFRS17OutOfScopeText(l.Name))
		}
	}
	_, conflicts := ifrs17Facts(c.setup.IFRS17, products, lines, c.cohortPlace)
	info = append(info, conflicts...)
	missing, err := c.ifrs17MissingInformation(fs.b.plan.Dir, func(l projection.Line) bool {
		return !c.setup.IFRS17.Line(l.Name).OutOfScope && fs.scope.keepsLine(l)
	})
	if err != nil {
		return "", err
	}
	info = append(info, missing...)
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Information: slices.Clone(info)}, nil
	}})
}
