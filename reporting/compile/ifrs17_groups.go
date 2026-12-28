package compile

// IFRS 17's groups (IF2a): the profitability of each contract at initial
// recognition, read by the basis's unit rules as a per-record value of a
// run (IFRS 17 14–24, 47, P6, P20, D10), and the edges of its bands from
// the valuation's margin. The value is the record's own cash flows from
// the run's projection, discounted after it (IF2b's IFRS17FCF at
// TimedCurveDiscount): nothing is projected for another discount, and the
// run's key holds none.

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// IFRS17Recognition is the record measure a unit rule's result part reads
// from a run step with discount: (IF2a §1.2): the record's ratio at initial
// recognition, (PV of outflows − PV of inflows + RA load × PV of outflows)
// ÷ PV of premiums, the premiums it paid before the close counted in
// inflows and premiums.
const IFRS17Recognition = "recognition"

// IFRS17NoSignificantRiskEdge is the setting a result part's edge may name
// that the compiler derives (IF2a §1.4): minus the valuation's
// no-significant-possibility margin, blank when the margin is blank.
const IFRS17NoSignificantRiskEdge = "no_significant_risk_edge"

// recordMeasures are the per-record values computed after a run's
// projection, by name: what a result part names in place of a
// policy_summary column, on a run step that declares discount:.
var recordMeasures = map[string]bool{IFRS17Recognition: true}

// recordMeasure is a result source's measure: each line's function (an
// aggregate of one record and its model point → the record's components,
// nil for no value), the line's finish (the components → the measure's
// values) and what the values read beyond the run, for the grouping
// node's key.
type recordMeasure struct {
	key    string
	lines  map[string]func(*projection.Aggregate, *projection.ModelPoint) ([]float64, error)
	finish map[string]func([]float64) []float64
	// fresh are, by line, the records a fresh start leaves out of the
	// measure (freshRecords): each takes IFRS17FreshProfitability.
	fresh map[string]map[string]bool
}

// unitEdgeSetting resolves the settings a grouping step's rule set names
// in its edges: the derived no_significant_risk_edge of an IFRS 17 basis,
// else a number setting of the step.
func (c *compiler) unitEdgeSetting(fs *fstep) projection.UnitEdgeSetting {
	return func(name string) (float64, bool, error) {
		if name == IFRS17NoSignificantRiskEdge && fs.b.plan.Regime == reporting.IFRS17Regime {
			m := c.setup.IFRS17.NoSignificantRiskMargin
			switch {
			case m == nil:
				return 0, true, nil
			case *m <= 0:
				return 0, false, nil // 0, or a negative margin read as 0 (IFRS17NegativeMarginText)
			}
			return -*m, false, nil
		}
		v, ok := fs.settings[name]
		if !ok || v == nil {
			return 0, true, nil
		}
		x, ok := c.number(fs, "setting."+name)
		if !ok {
			return 0, false, fmt.Errorf("setting %s is not a number", name)
		}
		return x, false, nil
	}
}

// loadUnitRules is a grouping step's rule set, the settings its edges name
// read (projection.LoadUnitRulesWith).
func (c *compiler) loadUnitRules(fs *fstep) (*projection.UnitRules, error) {
	_, path := rulesFile(fs)
	return projection.LoadUnitRulesWith(path, c.unitEdgeSetting(fs))
}

// ifrs17LineFacts are the IFRS 17 facts of every line of the model, by
// line, read from the built-in's products table beside plan dir.
func (c *compiler) ifrs17LineFacts(dir string) (map[string]IFRS17LineFacts, error) {
	products, err := LoadIFRS17Products(filepath.Join(dir, IFRS17ProductsFile))
	if err != nil {
		return nil, err
	}
	facts, _ := ifrs17Facts(c.setup.IFRS17, products, c.model.Lines(), c.cohortPlace)
	out := map[string]IFRS17LineFacts{}
	for _, f := range facts {
		out[f.Line] = f
	}
	return out, nil
}

// cohortPlace is a line's cohorts' block part and entity (IP1 §4.1, P2):
// the block the structure declares it in, else (a line in an entity's
// default block, or a model with no structure) IFRS17NoBlock, which no
// declared block's name can be; declared says the block is one the
// structure declares, the only kind whose cohorts may be by whole block.
func (c *compiler) cohortPlace(line string) (block, entity string, declared bool) {
	return IFRS17CohortPlace(c.model.Structure(), line)
}

// IFRS17CohortPlace is cohortPlace on a model's structure (nil: none).
func IFRS17CohortPlace(st *projection.Structure, line string) (block, entity string, declared bool) {
	if st != nil {
		if b := st.BlockOf(line); b != nil {
			entity = b.Entity
		}
	}
	if entity == "" {
		entity = projection.DefaultEntity
	}
	if st != nil {
		if b := st.BlockOf(line); b != nil && b.LinesFrom != projection.LinesDefault && b.LinesFrom != projection.LinesNotCeded && b.LinesFrom != projection.LinesUnassigned {
			return b.Name, entity, true
		}
	}
	return IFRS17NoBlock, entity, false
}

// lineEntity is a line's entity ("" without structure).
func (c *compiler) lineEntity(line string) string {
	if st := c.model.Structure(); st != nil {
		if b := st.BlockOf(line); b != nil {
			return b.Entity
		}
	}
	return ""
}

// firstClose reports whether the close has no prior close (Inputs.Prior).
func (c *compiler) firstClose() bool {
	return c.in.Prior == "" || c.in.Prior == "none"
}

// freshStart reports whether the close is a first close that starts fresh
// (the valuation's opening left at fresh_start, D12).
func (c *compiler) freshStart() bool {
	return c.firstClose() && c.setup.IFRS17.Opening != "given"
}

// IFRS17FreshProfitability is the profitability of a contract issued
// before the period at a fresh start (IP1 §1.1, D1): Other, a label of
// the groups' rule set (groups.yaml), never tested for a loss.
const IFRS17FreshProfitability = "other"

// freshRecords are the records of line issued before its period
// (periodStart) that start fresh at a first close, by ID: every one when
// the close starts fresh; with imported balances, those whose cohort the
// opening balances file leaves out (openingGives: basis is the basis's
// name, dir its plan's folder). None at any other close, or when the
// in-force can't be read (the grouping says why).
func (c *compiler) freshRecords(basis, dir string, l projection.Line) map[string]bool {
	if !c.firstClose() || l.Inforce == "" {
		return nil
	}
	gives := c.openingGives(basis, dir, l)
	start := c.periodStart(l.Name)
	ids := map[string]bool{}
	if _, err := c.model.Records(l.Name, func(mp *projection.ModelPoint) error {
		if mp.IssueDate.Before(start) && (gives == nil || !gives(mp)) {
			ids[mp.ID] = true
		}
		return nil
	}); err != nil {
		return nil
	}
	return ids
}

// fiscalYearStart is the first day of the fiscal year holding d on a
// calendar ending on ye (the zero value 12-31).
func fiscalYearStart(d time.Time, ye projection.MonthDay) time.Time {
	if ye.Month == 0 {
		ye = projection.MonthDay{Month: 12, Day: 31}
	}
	fy := projection.FiscalYear(d, ye)
	return time.Date(fy-1, ye.Month, ye.Day, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
}

// periodStart is the first issue date of a line's contracts issued in the
// period (P20, P22): the day after the prior close, or at a first close the
// first day of the line's entity's fiscal year to date (the calendar year
// without a year end, P5).
func (c *compiler) periodStart(line string) time.Time {
	if !c.firstClose() {
		if d, err := time.Parse(yamlx.DateLayout, c.in.Prior); err == nil {
			return d.AddDate(0, 0, 1)
		}
	}
	ye, _ := c.yearEnd(line)
	return fiscalYearStart(c.model.Settings().ValuationDate, ye)
}

// recognitionMeasure is IFRS17Recognition on run step t (its discount:):
// for each of its lines in IFRS 17's scope, the record's ratio at initial
// recognition from its own cash flows (IFRS17FCF) at the discount's curve
// plus its spread; why is the requirement when it cannot be read.
func (c *compiler) recognitionMeasure(t *fstep) (*recordMeasure, string) {
	d := t.s.Run.Discount
	if d == nil {
		return nil, "reads " + IFRS17Recognition + " from step " + t.id + ", which declares no discount: (the curve its records are discounted at)"
	}
	spots, why := c.curve(t, d.Curve)
	if why != "" {
		return nil, why
	}
	facts, err := c.ifrs17LineFacts(t.b.plan.Dir)
	if err != nil {
		return nil, err.Error()
	}
	perLine, spread := false, 0.0
	if d.Spread != nil {
		if d.Spread == IFRS17LinePremium {
			perLine = true
		} else {
			var ok bool
			if spread, ok = c.number(t, d.Spread); !ok {
				return nil, fmt.Sprintf("discount: spread %v is not a number (a setting that is not set?)", d.Spread)
			}
		}
	}
	m := &recordMeasure{lines: map[string]func(*projection.Aggregate, *projection.ModelPoint) ([]float64, error){}, finish: map[string]func([]float64) []float64{}, fresh: map[string]map[string]bool{}}
	key := []string{"measure " + IFRS17Recognition, "spots " + floatsText(spots), "prior " + c.in.Prior, "valuation " + c.period()}
	n := c.model.Settings().HorizonYears * 12
	for _, l := range c.model.Lines() {
		f, ok := facts[l.Name]
		if !ok || !f.InScope || !t.scope.keepsLine(l) {
			continue
		}
		basis, why := c.ifrs17LineBasis(t, f)
		if why != "" {
			return nil, why
		}
		s := spread
		if perLine {
			s = f.IlliquidityPremium
		}
		load, _ := c.onerousLoad(t, f)
		start, valuation := c.periodStart(l.Name), c.model.Settings().ValuationDate
		fresh := c.freshRecords(t.b.name, t.b.plan.Dir, l)
		if len(fresh) > 0 {
			m.fresh[l.Name] = fresh
		}
		key = append(key, fmt.Sprintf("line %s spread %v basis %+v load %v from %s fresh %d", l.Name, s, basis, load, start.Format(yamlx.DateLayout), len(fresh)))
		if c.givenOpening() {
			// Which records start fresh follows the opening balances file.
			key = append(key, "fresh "+strings.Join(slices.Sorted(maps.Keys(fresh)), ","))
		}
		dsc, err := TimedCurveDiscount(spots, s, n)
		if err != nil {
			return nil, fmt.Sprintf("%s: %v", l.Name, err)
		}
		m.lines[l.Name] = func(a *projection.Aggregate, mp *projection.ModelPoint) ([]float64, error) {
			d := dsc
			if a.Len() != n {
				if d, err = TimedCurveDiscount(spots, s, a.Len()); err != nil {
					return nil, err
				}
			}
			paid := paidBeforeClose(mp, start, valuation) // P20: paid before the close, undiscounted
			v, err := IFRS17FCF(a, d, basis)
			if err != nil {
				return nil, nil // no value: the record has no unit
			}
			return recognitionComponents(v, paid), nil
		}
		m.finish[l.Name] = func(x []float64) []float64 {
			v, paid := recognitionValues(x)
			return []float64{RecognitionRatio(v, paid, load)}
		}
	}
	m.key = string(hashText(key...))
	return m, ""
}

// recognitionComponents are what a record's recognition ratio reads (its
// premiums, claims, investment component, expenses, acquisition and loans
// at the discount, then its premiums paid before the close), in that
// order: recognitionValues reads them back.
func recognitionComponents(v IFRS17Values, paid float64) []float64 {
	return []float64{v.Premiums, v.Claims, v.InvestmentComponent, v.Expenses, v.Acquisition, v.Loans, paid}
}

// recognitionValues are recognitionComponents' values and premiums paid.
func recognitionValues(x []float64) (IFRS17Values, float64) {
	return IFRS17Values{Premiums: x[0], Claims: x[1], InvestmentComponent: x[2], Expenses: x[3], Acquisition: x[4], Loans: x[5]}, x[6]
}

// RecognitionRatio is a record's ratio at initial recognition (IF2a §1.2):
// (PV of outflows − PV of inflows + load × PV of outflows) ÷ PV of
// premiums, with paid (the premiums it paid before the close) in the
// inflows and the premiums; a record with no premiums at all is measured
// against its PV of outflows, and one with neither is 0 (not onerous).
// The net policy loan cash paid out is an outflow (IFRS17Values.FCF).
func RecognitionRatio(v IFRS17Values, paid, load float64) float64 {
	out := v.Outflows()
	num := v.FCF() - paid + load*out
	den := v.Premiums + paid
	if den == 0 {
		den = out
	}
	if den == 0 {
		return 0
	}
	r := num / den
	if math.IsNaN(r) || math.IsInf(r, 0) {
		return 0
	}
	return r
}

// floatsText is a list of numbers as exact text, for a key.
func floatsText(xs []float64) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = strconv.FormatFloat(x, 'g', -1, 64)
	}
	return strings.Join(parts, ",")
}

// IFRS17NoRALoadText is the close's line for a line whose onerous test at
// initial recognition has no risk adjustment load (IF2a §1.3; IP1 §2.2):
// it gives no load, and no prior close gave it a ratio: first, a first
// close (there is no prior close); else the product had no contracts or
// no risk adjustment calculated at the prior close.
func IFRS17NoRALoadText(line string, first bool) string {
	if first {
		return fmt.Sprintf("%s: contracts initially recognized at this close are tested for a loss without a risk adjustment: the product gives no onerous test load, and at a first close there is no prior close to give it a ratio of risk adjustment to the present value of outflows.", line)
	}
	return fmt.Sprintf("%s: contracts initially recognized at this close are tested for a loss without a risk adjustment: the product gives no onerous test load, and the prior close gives it no ratio of risk adjustment to the present value of outflows.", line)
}

// IFRS17PriorRALoadText is the close's line for a line whose onerous test
// takes its ratio at the prior close as its load (IP1 §2.1, D2).
func IFRS17PriorRALoadText(line string, ratio float64) string {
	return fmt.Sprintf("%s: contracts initially recognized at this close are tested for a loss with a risk adjustment load of %s, the product's ratio of risk adjustment to the present value of outflows at the prior close (the product gives no onerous test load).",
		line, strconv.FormatFloat(ratio, 'g', 6, 64))
}

// The sources of a line's onerous test load (onerousLoad).
const (
	loadTyped = iota // the valuation file's onerous_ra_load
	loadPrior        // the line's ratio at the prior close
	loadNone         // none: no load
)

// onerousLoad is a line's onerous test load and where it comes from (IP1
// §2, D2): its typed load; else its ratio of risk adjustment to the
// present value of outflows at the prior close (the plan's
// ifrs17_ra_ratio step's value, read from the prior close's results
// before this close starts: Inputs.PriorResults); else none (a first
// close, or no ratio for the line there: none, or 0, its risk adjustment
// not calculated).
func (c *compiler) onerousLoad(fs *fstep, f IFRS17LineFacts) (float64, int) {
	if f.OnerousRALoad != nil {
		return *f.OnerousRALoad, loadTyped
	}
	if c.firstClose() || c.in.PriorResults == "" {
		return 0, loadNone
	}
	for _, s := range fs.b.plan.Steps {
		if s.Derived == nil || s.Derived.Fn != "ifrs17_ra_ratio" {
			continue
		}
		o, err := rungraph.ReadScalars(c.in.PriorResults, fs.b.name+"/"+s.ID)
		if err != nil || o.NotComputed != "" {
			return 0, loadNone
		}
		for _, sc := range o.Scalars {
			// A ratio of 0 is no risk adjustment calculated: no ratio.
			if sc.Owner == f.Line && sc.Value != 0 && !math.IsNaN(sc.Value) && !math.IsInf(sc.Value, 0) {
				return sc.Value, loadPrior
			}
		}
	}
	return 0, loadNone
}

// IFRS17FreshStartText is the close's line for an in-force block at a first
// close (IF2a §3.1, D12, P22; IP1 §1.5, D1).
func IFRS17FreshStartText(start time.Time) string {
	return fmt.Sprintf("IFRS 17 cohorts of contracts issued before %s start at this close with no history (a fresh start: no transition approach is calculated): they are not tested for a loss, and open with no loss component and, where they are a liability, no contractual service margin.", start.Format(yamlx.DateLayout))
}

// IFRS17NoYearEndText is the close's line for a line whose entity states no
// fiscal year end: its annual cohorts are calendar years (P5).
func IFRS17NoYearEndText(lines []string) string {
	return fmt.Sprintf("%s: the entity states no fiscal year end, so annual cohorts are calendar years.", strings.Join(lines, ", "))
}

// IFRS17CohortPremiumText is the close's line for lines sharing cohorts whose
// lines have different illiquidity premiums (IF2a §4.2): its groups'
// locked-in curves take the first line's.
func IFRS17CohortPremiumText(first string, others []string) string {
	return fmt.Sprintf("%s and %s share cohorts but have different illiquidity premiums: the cohorts' locked-in curves take %s's.", first, strings.Join(others, ", "), first)
}

// ifrs17GroupInformation is the IFRS 17 grouping's lines in the close,
// said once (IF2a §1.3, §3.1, §4.2): the lines whose onerous test has no
// risk adjustment load, a fresh start at a first close with contracts
// issued before the fiscal year, lines sharing cohorts whose illiquidity
// premiums differ, and blocks whose cohorts_by changed after a close. Only
// for a plan with a run step reading the recognition
// measure (discount:).
func (c *compiler) ifrs17GroupInformation(fs *fstep) ([]string, error) {
	if !slices.ContainsFunc(fs.b.plan.Steps, func(s plan.Step) bool { return s.Run != nil && s.Run.Discount != nil }) {
		return nil, nil
	}
	facts, err := c.ifrs17LineFacts(fs.b.plan.Dir)
	if err != nil {
		return nil, err
	}
	var info []string
	type pkey struct{ entity, block, product string }
	first := map[pkey]IFRS17LineFacts{}
	differ := map[pkey][]string{}
	var order []pkey
	starts := map[string]bool{}
	var fresh []time.Time
	for _, l := range c.model.Lines() {
		f, ok := facts[l.Name]
		if !ok || !f.InScope || !fs.scope.keepsLine(l) || l.Inforce == "" {
			continue
		}
		switch load, from := c.onerousLoad(fs, f); from {
		case loadPrior:
			info = append(info, IFRS17PriorRALoadText(l.Name, load))
		case loadNone:
			info = append(info, IFRS17NoRALoadText(l.Name, c.firstClose()))
		}
		_, entity, _ := c.cohortPlace(l.Name)
		k := pkey{entity, f.Block, f.CohortProduct}
		if lead, ok := first[k]; !ok {
			first[k] = f
			order = append(order, k)
		} else if lead.IlliquidityPremium != f.IlliquidityPremium {
			differ[k] = append(differ[k], l.Name)
		}
		if c.freshStart() {
			start := c.periodStart(l.Name)
			if starts[start.Format(yamlx.DateLayout)] {
				continue
			}
			line := l
			older := false
			if _, err := c.model.Records(l.Name, func(mp *projection.ModelPoint) error {
				if !older && fs.scope.keeps(&line, mp) && mp.IssueDate.Before(start) {
					older = true
				}
				return nil
			}); err != nil {
				continue // the grouping says why
			}
			if older {
				starts[start.Format(yamlx.DateLayout)] = true
				fresh = append(fresh, start)
			}
		}
	}
	for _, k := range order {
		if others := differ[k]; len(others) > 0 {
			info = append(info, IFRS17CohortPremiumText(first[k].Line, others))
		}
	}
	for _, s := range fresh {
		info = append(info, IFRS17FreshStartText(s))
	}
	info = append(info, c.cohortsByChanged()...)
	if m := c.setup.IFRS17.NoSignificantRiskMargin; m != nil && *m < 0 {
		info = append(info, IFRS17NegativeMarginText(*m))
	}
	return info, nil
}

// cohortsByChanged are the close's lines for the blocks whose cohorts_by
// is not the one their carried cohorts were formed by (IP1 §4.5), once
// per block in name order: the carried contracts keep their cohorts, and
// the choice applies to the contracts recognized from this close. A
// block's choice cleared (its blank, by product type) after cohorts were
// formed by whole block is a change like any other.
func (c *compiler) cohortsByChanged() []string {
	if c.carried == nil {
		return nil
	}
	changed := map[string]bool{}
	known := c.ifrs17Known()
	for _, r := range c.carried.Rows() {
		k, ok := known.Parse(r.Unit)
		_, declared := c.setup.IFRS17.Blocks[k.Block]
		if !ok || k.Held || k.NoBlock() && !declared || changed[k.Block] {
			continue
		}
		if (k.Product == "") != (c.setup.IFRS17.CohortsBy(k.Block) == reporting.IFRS17WholeBlock) {
			changed[k.Block] = true
		}
	}
	var out []string
	for _, b := range slices.Sorted(maps.Keys(changed)) {
		out = append(out, IFRS17CohortsByChangedText(b, c.setup.IFRS17.CohortsBy(b)))
	}
	return out
}

// IFRS17CohortsByChangedText is the close's line for a block whose
// "Cohorts by" changed after a close (IP1 §4.5).
func IFRS17CohortsByChangedText(block, by string) string {
	words := "product type"
	if by == reporting.IFRS17WholeBlock {
		words = "whole block"
	}
	return fmt.Sprintf("The block %s's cohorts are now by %s: contracts already in a cohort keep it, and the change applies to contracts recognized from this close.", block, words)
}

// IFRS17NegativeMarginText is the close's line for a negative
// no-significant-risk margin: it is read as 0, so only contracts whose
// result at initial recognition is profitable or nil are in that group.
func IFRS17NegativeMarginText(m float64) string {
	return fmt.Sprintf("The no-significant-risk margin is negative (%s): it is read as 0.", strconv.FormatFloat(m, 'g', -1, 64))
}

// measureResults are a measure source's values for the records of a
// line's runs rs (runner.Model.RecordMeasures: each record projected
// seriatim, its cash flows measured after the projection; the record is
// projected again in its group), by column, as text: a record the measure
// gives no value has none (no unit). On several runs (each scenario of a
// stochastic close) a record's components are the mean over them
// (pathMean: N identical paths give the one path's), and the measure is
// taken once on the means; a record with no value on any run has none.
func measureResults(ctx context.Context, model *runner.Model, rs []runner.LineRun, src resultSource) (map[string]map[string]string, error) {
	r := rs[0]
	fn := src.measure.lines[r.Line]
	out := map[string]map[string]string{}
	for _, col := range src.cols {
		out[col] = map[string]string{}
	}
	if fn == nil {
		return out, nil // a line out of the measure's scope: no value
	}
	// A fresh start's records issued before the period: Other, never
	// projected for the test (IP1 §1.1).
	for id := range src.measure.fresh[r.Line] {
		for _, col := range src.cols {
			out[col][id] = IFRS17FreshProfitability
		}
	}
	if len(src.measure.fresh[r.Line]) > 0 && r.Filter != nil {
		kept := false
		if _, err := model.Records(r.Line, func(mp *projection.ModelPoint) error {
			kept = kept || r.Filter(mp)
			return nil
		}); err != nil {
			return nil, err
		}
		if !kept {
			return out, nil // every record of the line starts fresh: nothing to project
		}
	}
	finish := src.measure.finish[r.Line]
	put := func(id string, x []float64) {
		vals := finish(x)
		for i, col := range src.cols {
			if i < len(vals) {
				out[col][id] = strconv.FormatFloat(vals[i], 'g', -1, 64)
			}
		}
	}
	if len(rs) == 1 {
		err := model.RecordMeasures(ctx, r, fn, func(v projection.RecordValues) error {
			if len(v.Measures) == 0 {
				return nil // no value: no unit
			}
			put(v.ModelPointID, v.Measures)
			return nil
		})
		return out, err
	}
	// Each record's components on each run, in the runs' order.
	byRecord := map[string][][]float64{}
	var order []string
	for k, run := range rs {
		if err := model.RecordMeasures(ctx, run, fn, func(v projection.RecordValues) error {
			if len(v.Measures) == 0 {
				return nil
			}
			paths, seen := byRecord[v.ModelPointID]
			if !seen {
				if k > 0 {
					return nil // no value on an earlier run: none
				}
				paths = make([][]float64, len(rs))
				order = append(order, v.ModelPointID)
			}
			paths[k] = v.Measures
			byRecord[v.ModelPointID] = paths
			return nil
		}); err != nil {
			return out, err
		}
	}
	for _, id := range order {
		if mean, ok := componentsMean(byRecord[id]); ok {
			put(id, mean)
		}
	}
	return out, nil
}

// componentsMean are a record's measured components (recognitionComponents)
// on each path, the mean over the paths, component by component
// (pathMean); ok is false when a path gave no value (none: no unit).
func componentsMean(paths [][]float64) ([]float64, bool) {
	if len(paths) == 0 || slices.ContainsFunc(paths, func(x []float64) bool { return len(x) == 0 || len(x) != len(paths[0]) }) {
		return nil, false
	}
	mean := make([]float64, len(paths[0]))
	for i := range mean {
		mean[i] = pathMean(len(paths), func(k int) float64 { return paths[k][i] })
	}
	return mean, true
}

// RecognitionCostText is the close's line when a grouping rule reads a
// record measure (IF2a §6.7): each record recognized in the period is
// projected once by the measure and once more in its group, so it says how
// many (at a later close only the records new at it; a carried record is
// projected once, in its group).
func RecognitionCostText(n int) string {
	if n == 1 {
		return "IFRS 17: 1 contract recognized at this close was projected once more to test whether it is onerous."
	}
	return fmt.Sprintf("IFRS 17: %d contracts recognized at this close were projected once more to test whether they are onerous.", n)
}

// RecognitionCostScenariosText is RecognitionCostText for a close on
// paths scenarios: of the n contracts recognized, onPaths were projected
// on each of the scenarios (their line reads scenarios) and the rest once
// (their line reads none: its one projection stands for every path).
// RecognitionCostText when none was projected on the scenarios or the
// close has one.
func RecognitionCostScenariosText(n, onPaths, paths int) string {
	onPaths = min(max(onPaths, 0), n)
	switch {
	case paths <= 1 || onPaths == 0:
		return RecognitionCostText(n)
	case onPaths == n && n == 1:
		return fmt.Sprintf("IFRS 17: 1 contract recognized at this close was projected once more on each of the close's %d scenarios to test whether it is onerous.", paths)
	case onPaths == n:
		return fmt.Sprintf("IFRS 17: %d contracts recognized at this close were projected once more on each of the close's %d scenarios to test whether they are onerous.", n, paths)
	}
	once := n - onPaths
	why := "as their lines read no scenarios"
	if once == 1 {
		why = "as its line reads no scenarios"
	}
	return fmt.Sprintf("IFRS 17: %d contracts recognized at this close were projected once more to test whether they are onerous: %d on each of the close's %d scenarios, and %d once, %s.", n, onPaths, paths, once, why)
}

// measurePaths is the most runs a line's measure sources read (each
// scenario of a mean), 1 for none.
func measurePaths(srcs []resultSource) int {
	paths := 1
	for _, src := range srcs {
		if src.measure == nil {
			continue
		}
		for _, rs := range src.runs {
			paths = max(paths, len(rs))
		}
	}
	return paths
}

// measuredRecords are the records of line that its measure sources gave a
// value (n) and, of them, those a source measured on more than one run
// (onPaths): the runs measureResults projects, one per scenario of a mean
// for a line reading scenarios, one for a line reading none.
func measuredRecords(srcs []resultSource, line string, results projection.UnitResults) (n, onPaths int) {
	ids := map[string]bool{} // record: projected on several runs
	for _, src := range srcs {
		if src.measure == nil {
			continue
		}
		several := len(src.runs[line]) > 1
		for _, col := range src.cols {
			for id, v := range results[projection.ResultRef{Name: col, From: src.step.id, Scenario: src.scenario}] {
				if v != IFRS17FreshProfitability { // a fresh start's record: not projected
					ids[id] = ids[id] || several
				}
			}
		}
	}
	for _, several := range ids {
		if several {
			onPaths++
		}
	}
	return len(ids), onPaths
}

// absentIsNew are a balances read's names whose opening is absent_is_new
// and which the plan p writes as a curve (kind curve): a unit with none
// takes this close's curve (lockedCurveNode). Any other absent_is_new name
// a unit has no row of is left out of the read: absent, the unit new.
func absentIsNew(p *plan.Plan, ba *plan.BalancesStep) []string {
	var out []string
	for _, n := range ba.Read {
		if ba.Opening[n] == plan.OpeningAbsentIsNew && slices.Contains(p.CurveBalances, n) {
			out = append(out, n)
		}
	}
	return out
}

// currentCurve is the plan's current curve: the first curve its market
// snapshot step names, as <step>.<curve> (c.curve reads it).
func (c *compiler) currentCurve(fs *fstep) string {
	for _, s := range fs.b.plan.Steps {
		if s.Snapshot != nil && s.Snapshot.Source == "market" && len(s.Snapshot.Curves) > 0 {
			return s.ID + "." + s.Snapshot.Curves[0]
		}
	}
	return ""
}

// IFRS17ImportedGroupNoCurveText is the close's line for a group in the
// opening balances with no locked-in curve (IF2a §3.2).
func IFRS17ImportedGroupNoCurveText(unit string) string {
	return fmt.Sprintf("The %s has no locked-in curve in the opening balances: it takes this close's curve.", GroupLabelWords(unit))
}

// lockedCurveNode is a balances read's node for names whose opening is
// absent_is_new (IF2a §4.1): a unit the opening read (read) gives a curve
// keeps it, rolled forward on its own forwards from the curve file's date
// to the model's valuation date (scenarios.RolledSnapshot: frozen, no rate
// from a later market, IF3a §2); the curve as read stays under
// <name>@opening for the accretion over the period. A unit it gives none
// is initially recognized at this close and takes the close's current
// curve with its first line's illiquidity premium (model order) added to
// every spot, written as a one-curve file into the blob store. The node's
// Refs hold each curve's file hash; the plan's balances write keeps it
// (kind curve) so the next close reads it.
func (c *compiler) lockedCurveNode(fs *fstep, m string, u *unitCtx, id, read string, names []string, emit emitter) (string, error) {
	if u == nil || c.in.Blobs == nil {
		c.requireInput(fs, "opening: "+plan.OpeningAbsentIsNew+" is read per unit (per: \"unit:<step>\"), in a period")
		return emit(missingNode(id, fs.missing))
	}
	curve := c.currentCurve(fs)
	spots, why := c.curve(fs, curve)
	if why != "" {
		c.requireCurveInput(fs, curve, why)
		return emit(missingNode(id, fs.missing))
	}
	premium := 0.0
	if facts, err := c.ifrs17LineFacts(fs.b.plan.Dir); err == nil {
		for _, l := range c.model.Lines() {
			if f, ok := facts[l.Name]; ok && len(u.set[l.Name]) > 0 {
				premium = f.IlliquidityPremium
				break
			}
		}
	}
	unit := u.name
	date := c.model.Settings().ValuationDate
	_, cname, _ := strings.Cut(curve, ".")
	if resolved, missing := resolveCurveSetting(cname, fs.settings); missing == "" {
		cname = resolved
	}
	given := c.setup.IFRS17.Opening == "given"
	blobs := c.in.Blobs
	level, owner := MemberOwner(m)
	return emit(rungraph.Node{ID: id, Deps: []string{read}, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r, why := result(in[read])
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		out := &Result{Refs: map[string]string{}}
		if r != nil {
			out.Scalars = slices.Clone(r.Scalars)
			out.Notes = slices.Clone(r.Notes)
			for n, ref := range r.Refs {
				out.Refs[n] = ref
			}
		}
		for _, n := range names {
			if ref := out.Refs[n]; ref != "" {
				rolled, err := rollLocked(blobs, ref, date)
				if err != nil {
					return nil, fmt.Errorf("the locked-in curve of %s: %w", unit, err)
				}
				out.Refs[n+"@"+plan.RungOpening], out.Refs[n] = ref, rolled
				continue
			}
			{
				shifted := make([]float64, len(spots))
				for i, s := range spots {
					shifted[i] = s + premium
				}
				text, err := scenarios.SpotCurveFile(cname, "IFRS 17 locked-in curve of "+unit, date, shifted)
				if err != nil {
					return nil, err
				}
				h, _, err := blobs.Put(bytes.NewReader(text))
				if err != nil {
					return nil, err
				}
				out.Refs[n] = string(h)
				out.Scalars = append(out.Scalars, runner.Scalar{Name: n, Level: level, Owner: owner})
				if given {
					out.Information = append(out.Information, IFRS17ImportedGroupNoCurveText(unit))
				}
			}
		}
		return out, nil
	}})
}

// rollLocked is a locked-in curve's file (ref, its hash in blobs) rolled
// forward on its own forwards from the file's date to date
// (scenarios.RolledSnapshot), stored, and its hash; the file itself when
// its date is date (or later).
func rollLocked(blobs *store.Store, ref string, date time.Time) (string, error) {
	snap, err := scenarios.LoadSnapshotAsRun(blobs.Path(store.Hash(ref)))
	if err != nil {
		return "", err
	}
	from := snap.ValuationDate
	months := (date.Year()-from.Year())*12 + int(date.Month()) - int(from.Month())
	if months <= 0 {
		return ref, nil
	}
	text, err := scenarios.RolledSnapshot(snap, months, date)
	if err != nil {
		return "", err
	}
	h, _, err := blobs.Put(bytes.NewReader(text))
	return string(h), err
}

// paidBeforeClose is P20's cash before the close of a record: the premiums
// its policies paid before the close (valuation) when it was issued in the
// period (on or after start), else 0 (projection.PremiumsPaidAt: the
// premiums paid field, else rebuilt from the months paid).
func paidBeforeClose(mp *projection.ModelPoint, start, valuation time.Time) float64 {
	if mp.IssueDate.Before(start) {
		return 0
	}
	return projection.PremiumsPaidAt(mp, valuation)
}

// lockedSpots reads a curve balance's spots back from its file in the blob
// store (ref, the file's hash), to months terms.
func lockedSpots(blobs *store.Store, ref string, months int) ([]float64, error) {
	snap, err := scenarios.LoadSnapshotAsRun(blobs.Path(store.Hash(ref)))
	if err != nil {
		return nil, err
	}
	if len(snap.Curves) != 1 {
		return nil, fmt.Errorf("the curve file %s holds %d curves, not one", ref, len(snap.Curves))
	}
	return snap.Curves[0].SpotsTo(months)
}

// MeasuredRunNote is the note of a run step with discount: (IF2a): its
// records are projected by the cohorts' recognition measure, not by a run
// of its own.
const MeasuredRunNote = "projected by the measure that sorts contracts into cohorts when first recognized, not by a run of its own"
