package gui

// IFRS 17's Actuals (IP2c §2): a close's actuals file, the file row's own
// check (what the program makes of the file, valuationFileChecks), in the
// page's words.

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

const (
	// actualsTemplateKey is "A blank file to fill in" (kind save_file).
	actualsTemplateKey = "actuals_template"
	// actualsGivenKey is "What the file gives" (kind amounts).
	actualsGivenKey = "actuals_given"
	// actualsNone is said in the table's place with no actuals file.
	actualsNone = "With no actuals file, every amount of the period is taken as expected."
)

// actualsColumns are "What the file gives"'s columns: the product, then
// compile.ActualsItems' in their order.
var actualsColumns = []string{"Product", "Premiums", "Claims", "Of which investment components", "Expenses", "Acquisition cash flows", "Outstanding claims"}

// actualsLineWords put the actuals reader's refusal of an unknown product
// in the page's words (the product named first).
var actualsLineWords = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`product (\S+) is not a product of the model`), "$1 is not a product of the model"},
}

// actualsRefusal is the actuals reader's refusal of a file in the page's
// words: the file by its name, a product never a "line".
func actualsRefusal(err error) string {
	return actualsWords(uiMessage(err).Text)
}

// actualsWords are the actuals reader's words in the page's: a product,
// never a "line".
func actualsWords(text string) string {
	for _, w := range actualsLineWords {
		text = w.re.ReplaceAllString(text, w.with)
	}
	return text
}

// actualsFileCheck is the actuals file row's check: the file read as the
// close reads it (compile.ReadActuals, against the model's products); ""
// when it takes it.
func actualsFileCheck(s *Server, vc *valuationCtx, path string) string {
	f, err := s.files().Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var lines []string
	for _, l := range vc.set.Lines {
		lines = append(lines, l.Name)
	}
	if _, _, err := compile.ReadActualsCohorts(f, filepath.Base(path), lines, compile.ActualsCohorts(vc.set.Structure)); err != nil {
		return strings.TrimSpace(actualsRefusal(err))
	}
	return ""
}

// actualsTemplate is "Save a template…"'s file: the template's comment
// lines and header, then a row for each product in scope and each item,
// amounts blank.
func actualsTemplate(s *Server, vc *valuationCtx) saveFile {
	var b bytes.Buffer
	b.Write(reporting.ActualsTemplate)
	for _, l := range s.actualsProducts(vc) {
		for _, item := range compile.ActualsItems {
			b.WriteString(l.Name + ",," + item + ",\n")
		}
	}
	return saveFile{Name: "actuals_" + vc.date + ".csv", Data: b.Bytes()}
}

// actualsProducts are the products in the valuation's scope, in the
// model's order: the products of the legal entities it covers (every
// product where the model declares no structure), not marked out of
// scope, not new sales.
func (s *Server) actualsProducts(vc *valuationCtx) []projection.Line {
	var names []string
	st := vc.set.Structure
	if st == nil {
		for _, l := range vc.set.Lines {
			names = append(names, l.Name)
		}
		return inScope(vc, names)
	}
	members, _ := s.valuationEntities(vc)
	for _, m := range members {
		if !m.Covered {
			continue
		}
		for _, b := range st.Blocks {
			if b.Entity == m.Name {
				names = append(names, b.Lines...)
			}
		}
	}
	return inScope(vc, names)
}

// actualsGiven is "What the file gives": the current close's actuals file
// read as the close reads it, a line per product in scope (and, where the
// file gives cohorts, per cohort as the file writes it, in a Cohort
// column), a cell the sum of the rows for the item or a dash. Lines are
// grouped by block under its heading where the block would hold more
// than one line; a block of one line has no heading, and such lines (with
// the products in no block) come first, so no line reads as another
// block's. Beneath, one quiet line: the rows the close leaves out counted
// as the close says it, the rows of products the valuation does not value
// (actualsNotValued), and, once the close has run, the cohorts that are
// not cohorts of this close (actualsUnknownCohorts). No file: actualsNone;
// a file that cannot be read or is refused: nothing (its row says why).
func actualsGiven(s *Server, vc *valuationCtx) amountsValue {
	out := amountsValue{Columns: actualsColumns, Numeric: []bool{false, true, true, true, true, true, true}}
	file, _ := vc.setup.AtClose[vc.date][reporting.ActualsKey].(string)
	if file == "" {
		out.Empty = actualsNone
		return out
	}
	f, err := s.files().Open(file)
	if err != nil {
		return out
	}
	defer f.Close()
	var names []string
	for _, l := range vc.set.Lines {
		names = append(names, l.Name)
	}
	rows, skipped, err := compile.ReadActualsCohorts(f, filepath.Base(file), names, compile.ActualsCohorts(vc.set.Structure))
	if err != nil {
		return out
	}
	products := s.actualsProducts(vc)
	cohorts := slices.ContainsFunc(rows, func(r compile.ActualsRow) bool { return r.Group != "" })
	if cohorts {
		out.Columns = slices.Insert(slices.Clone(actualsColumns), 1, actualsCohortColumn)
		out.Numeric = slices.Insert(slices.Clone(out.Numeric), 1, false)
	}
	// Each product's cohorts as the file writes them, the product as a
	// whole first, then in the file's order.
	type key struct{ line, cohort string }
	sums := map[key]map[string]float64{}
	of := map[string][]string{}
	for _, r := range rows {
		k := key{r.Line, r.Group}
		if sums[k] == nil {
			sums[k] = map[string]float64{}
			of[r.Line] = append(of[r.Line], r.Group)
		}
		sums[k][r.Item] += r.Amount
	}
	linesOf := func(l projection.Line) []resultsLine {
		groups := slices.Clone(of[l.Name])
		if len(groups) == 0 {
			groups = []string{""}
		}
		slices.SortStableFunc(groups, func(a, b string) int {
			switch {
			case a == "" && b != "":
				return -1
			case b == "" && a != "":
				return 1
			}
			return 0
		})
		var out []resultsLine
		for _, g := range groups {
			line := resultsLine{Kind: "block", Name: l.Name, Label: l.Name}
			if cohorts {
				line.Cells = append(line.Cells, resultsCell{Text: g})
			}
			for _, item := range compile.ActualsItems {
				if x, ok := sums[key{l.Name, g}][item]; ok {
					line.Cells = append(line.Cells, resultsAmount(&x))
				} else {
					line.Cells = append(line.Cells, resultsAmount(nil))
				}
			}
			out = append(out, line)
		}
		return out
	}
	placed := map[string]bool{}
	var loose, grouped []resultsLine
	group := func(heading string, members []string) {
		var lines []resultsLine
		for _, l := range products {
			if !placed[l.Name] && slices.Contains(members, l.Name) {
				placed[l.Name] = true
				lines = append(lines, linesOf(l)...)
			}
		}
		switch {
		case len(lines) == 1:
			loose = append(loose, lines...)
		case len(lines) > 1:
			grouped = append(grouped, resultsLine{Kind: "entity", Name: heading, Label: heading})
			grouped = append(grouped, lines...)
		}
	}
	if st := vc.set.Structure; st != nil {
		var noBlock []string
		for _, b := range st.Blocks {
			if builtBlock(b) {
				noBlock = append(noBlock, b.Lines...)
				continue
			}
			group(b.Name, b.Lines)
		}
		group(cohortsNoBlock, noBlock)
	}
	for _, l := range products {
		if !placed[l.Name] {
			loose = append(loose, linesOf(l)...)
		}
	}
	out.Lines = append(loose, grouped...)
	var foot []string
	if len(skipped) > 0 {
		foot = append(foot, actualsWords(compile.SkippedActualsText(skipped)))
	}
	foot = append(foot, actualsNotValued(vc, rows, products)...)
	foot = append(foot, s.actualsUnknownCohorts(vc, rows, products)...)
	out.Foot = strings.Join(foot, " ")
	return out
}

// The words of actuals rows the close does not use as the file gives them.
const (
	actualsCohortColumn = "Cohort"
	// textActualsNotUsed: the rows for products the valuation does not
	// value, and why: out of scope (textActualsOutOfScope), else new sales
	// or another legal entity's (textActualsElsewhere).
	textActualsNotUsedOne  = "The row for %s is not used: %s is %s."
	textActualsNotUsedMany = "The rows for %s are not used: %s is %s."
	textActualsNotUsedAll  = "The rows for %s are not used: these products are %s."
	textActualsOutOfScope  = "not valued under IFRS 17"
	textActualsElsewhere   = "not valued in this valuation"
	// textActualsUnknownCohort: a cohort the close did not measure; the
	// close keeps its amounts against the product as a whole.
	textActualsUnknownCohort = "Cohort %s of %s (line %d) is not a cohort of this close; its amounts are kept against %s as a whole."
)

// actualsNotValued are the sentences on the file's rows for products of
// the model the valuation does not value (not among products): one for
// those out of scope, one for the rest (new sales, another legal entity's),
// each product named once in the model's order.
func actualsNotValued(vc *valuationCtx, rows []compile.ActualsRow, products []projection.Line) []string {
	count := map[string]int{}
	for _, r := range rows {
		if !slices.ContainsFunc(products, func(l projection.Line) bool { return l.Name == r.Line }) {
			count[r.Line]++
		}
	}
	var out []string
	for _, why := range []string{textActualsOutOfScope, textActualsElsewhere} {
		var names []string
		n := 0
		for _, l := range vc.set.Lines {
			if count[l.Name] > 0 && (why == textActualsOutOfScope) == vc.setup.IFRS17.Line(l.Name).OutOfScope {
				names = append(names, l.Name)
				n += count[l.Name]
			}
		}
		switch {
		case len(names) == 0:
		case len(names) > 1:
			out = append(out, fmt.Sprintf(textActualsNotUsedAll, listWords(names), why))
		case n == 1:
			out = append(out, fmt.Sprintf(textActualsNotUsedOne, names[0], names[0], why))
		default:
			out = append(out, fmt.Sprintf(textActualsNotUsedMany, names[0], names[0], why))
		}
	}
	return out
}

// actualsUnknownCohorts are the sentences on the file's rows naming a
// cohort the current close did not measure (its ifrs17_cohorts.csv, read
// once the close has run; before, nothing: the run says it), one per
// product and cohort as the file writes it, by the first row's line. A
// cohort is the close's when it is in the row's product's block and
// legal entity and the file names it by its label in words or by the
// program's name for it (compile.ActualsCohorts, as the close reads it).
func (s *Server) actualsUnknownCohorts(vc *valuationCtx, rows []compile.ActualsRow, products []projection.Line) []string {
	measured, ok := s.closeCohorts(vc)
	if !ok {
		return nil
	}
	st := vc.set.Structure
	cohortOf := compile.ActualsCohorts(st)
	var out []string
	said := map[string]bool{}
	for _, r := range rows {
		if r.Group == "" || !slices.ContainsFunc(products, func(l projection.Line) bool { return l.Name == r.Line }) {
			continue
		}
		block, entity, _ := compile.IFRS17CohortPlace(st, r.Line)
		name := cohortOf(r.Line, r.Group)
		if slices.ContainsFunc(measured, func(c closeCohort) bool { return c.Block == block && c.Entity == entity && c.Name == name }) {
			continue
		}
		if k := r.Line + "\x00" + r.Group; !said[k] {
			said[k] = true
			out = append(out, fmt.Sprintf(textActualsUnknownCohort, r.Group, r.Line, r.Row, r.Line))
		}
	}
	return out
}
