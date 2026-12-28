package runner

// New business: a sales plan (new_business: in projection.yaml) projected
// by a line with no in-force file (projection.Line.SalesOnly): a linked
// new-sales line (new_sales_of: its parent, an in-force line whose product,
// cells layout, bases and treaties it takes, and whose assumptions unless
// it names its own) or a new-sales-only line. new_business on an in-force
// line is the old form, run as the linked line <line>_nb on the line's
// assumptions (oldFormLines). The plan names cells (policies at issue, in
// the plan's cells_layout, else the line's in-force layout:
// projection.ReadCells) and how many to issue in each projection month:
//
//	cells: nb_cells_preneed.csv     # relative to this file; or mix: (planmix.go), at most one of them (neither: one cell, inherit.go)
//	cells_layout: builtin:standard  # optional: columns named as the in-force fields; default the line's layout
//	issues:                         # none: no sales
//	  - {from: 2026-02, to: 2026-12, policies_per_month: 150}
//	  - {from: 2027-01, to: 2030-12, policies_per_year: 2400, growth_per_year: 0.03}
//	seasonality: [0.08, 0.07, ...]  # optional, 12 shares (January first) summing to 1
//	issue_day: first                # optional; the only value
//	size: policies                  # optional: policies (default), annual_premium or face
//
// A plan month YYYY-MM is the projection month whose first day falls in it,
// and its issues are dated that day. Issues in a month are the period's
// policies_per_month, or its policies_per_year × the month's seasonality
// share (1/12 without one), × (1 + growth_per_year)^k in the k-th year
// from the period's from (k = 0 in its first 12 months), × each cell's
// weight over the weights' total. With size annual_premium or face the
// plan is in dollars: each cell's count is then divided by the cell's
// annual premium (modal premium × payments a year; a single premium as it
// is) or its face. On a basis whose premium block sets premiums, size
// annual_premium takes premium type rate_per_1000 only: a cell's annual
// premium is then the rate table's, the policy year 1 annual premium (with
// the fee, after the annual mode's factor) × the policy year 1 scale
// (projection.RateAnnualPremium). Counts are expected values, so fractional. One model
// point is issued per cell per month, id <cell row>_<YYYYMM>, its cohort
// the issue year unless the cell gives one. Months past the horizon, and
// months before the projection's first month (a plan is model-wide, each
// projection has its own valuation date), are dropped, with a warning in
// the run log.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	recordlayout "github.com/actuarigo/actuarigo/internal/layout" // layout is a parameter here
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// NewBusinessSuffix names a line's new business line: <line>_nb.
const NewBusinessSuffix = "_nb"

// planPathKeys are the plan keys whose values are files, for extends.
var planPathKeys = []string{"cells", "cells_layout:" + projection.BuiltinStandardLayout}

// errNoCellsLayout is LoadPlan's error when neither the plan
// (cells_layout) nor the line gives the layout its cells are in.
var errNoCellsLayout = errors.New("no layout for its cells")

// Plan sizes: what a plan's counts measure.
const (
	sizePolicies      = "policies"
	sizeAnnualPremium = "annual_premium"
	sizeFace          = "face"
)

// Plan is a sales plan, loaded.
type Plan struct {
	Path, SHA256 string
	Sources      []string // the files read, the plan first (extends)
	CellsFile    string   // "" for a mix
	// Line names the line the plan is loaded for, in its warnings ("" when
	// loaded alone).
	Line string
	// Mix is set when the cells are built from parts (mix:).
	Mix bool
	// Layout is the layout the cells were read in: the plan's cells_layout,
	// else the line's in-force layout.
	Layout      *projection.InforceLayout
	Periods     []PlanPeriod
	Seasonality []float64 // nil: even
	Size        string
	Cells       []projection.Cell
	// Inherited is the parent's in-force file the cells took what they do
	// not give from ("" for none: inherit.go); Notes say once what blank
	// cells did, for the run log.
	Inherited string
	// InheritedAbsent are the columns the parent's format names that its
	// in-force file lacks, as the cells' inherited values read them.
	InheritedAbsent []projection.AbsentColumn
	Notes           []string
	// premiums are the cells' annual premiums, in Cells order, on a basis
	// whose premium is a rate_per_1000 (projection.RateAnnualPremium);
	// nil otherwise, each cell's then being its modal premium's.
	premiums []float64
}

// PlanPeriod is one entry of issues: the months from From to To (the
// first of each calendar month), and how many a month or a year.
type PlanPeriod struct {
	From, To          time.Time
	PerMonth, PerYear float64 // one of them is set (PerMonth when monthly)
	Monthly           bool
	Growth            float64
}

type planFile struct {
	Cells       *string  `yaml:"cells"`
	Mix         *planMix `yaml:"mix"`          // in place of cells: the cells built from parts (planmix.go)
	CellsLayout *string  `yaml:"cells_layout"` // optional; a layout path or builtin:standard; default the line's in-force layout
	Issues      []struct {
		From             *string  `yaml:"from"`
		To               *string  `yaml:"to"`
		PoliciesPerMonth *float64 `yaml:"policies_per_month" blank:"0" blankclass:"feature"`
		PoliciesPerYear  *float64 `yaml:"policies_per_year" blank:"0" blankclass:"feature"`
		GrowthPerYear    *float64 `yaml:"growth_per_year" blank:"0" blankclass:"feature"`
	} `yaml:"issues"`
	Seasonality []*float64 `yaml:"seasonality" blank:"0" blankclass:"feature"`
	IssueDay    *string    `yaml:"issue_day"`
	Size        *string    `yaml:"size"`
}

// parsePlanMonth reads YYYY-MM as the first of that month.
func parsePlanMonth(s string) (time.Time, error) {
	t, err := time.Parse("2006-01", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("%q must be a month, YYYY-MM", s)
	}
	return t, nil
}

// LoadPlan reads a sales plan YAML (it may extend another) and its cells,
// in the plan's cells_layout, else in layout (the line's in-force layout;
// nil for none: errNoCellsLayout), checked against the line's product and
// basis.
// seasonalityTolerance is the rounding allowed on the 12 seasonality
// shares' sum of 1 (the GUI's TOLERANCE.seasonality mirrors it).
const seasonalityTolerance = 1e-9

func LoadPlan(path string, layout *projection.InforceLayout, product string, basis *assumptions.Basis) (*Plan, error) {
	return loadPlan(path, nil, layout, product, basis, nil)
}

// planText is a plan not on disk: its YAML (extending nothing) and its
// cells file's text.
type planText struct{ raw, cells []byte }

// CheckPlanText is LoadPlan on a plan not yet written: its YAML, which may
// not extend another, as if at path (relative paths, errors), and its
// cells file's text (when it names one); inh is the parent a linked line's
// cells inherit from (nil for none: inherit.go).
func CheckPlanText(path string, raw, cells []byte, layout *projection.InforceLayout, product string, basis *assumptions.Basis, inh *Inherit) (*Plan, error) {
	return loadPlan(path, &planText{raw, cells}, layout, product, basis, inh)
}

func loadPlan(path string, text *planText, layout *projection.InforceLayout, product string, basis *assumptions.Basis, inh *Inherit) (*Plan, error) {
	var f planFile
	var yf yamlx.File
	var sources []string
	var err error
	if text != nil {
		yf, err = yamlx.Parse(text.raw, path, &f)
		sources = []string{path}
	} else {
		yf, sources, err = yamlx.LoadExtends(path, planPathKeys, &f)
	}
	if err != nil {
		return nil, err
	}
	p := &Plan{Path: path, SHA256: yf.SHA256, Sources: sources, Size: sizePolicies}
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	switch {
	case f.Cells != nil && f.Mix != nil:
		fail("cells and mix: give one of them (the cells as a CSV, or built from parts)")
	case f.Mix != nil:
		p.Mix = true
		if f.CellsLayout != nil {
			fail("cells_layout is not used with mix: a mix's fields are the in-force fields, read as %s reads them", projection.BuiltinStandardLayout)
			f.CellsLayout = nil
		}
	case f.Cells == nil || strings.TrimSpace(*f.Cells) == "":
		// Neither: one kind of policy, every field inherited from the
		// parent (inherit.go), else at its blank meaning (UI02_2c).
		f.Mix, f.CellsLayout, p.Mix = &planMix{}, nil, true
	default:
		p.CellsFile = yamlx.Rel(path, strings.TrimSpace(*f.Cells))
	}
	// No issues: no sales (UI02_2c), the line issues nothing.
	for i, e := range f.Issues {
		key := fmt.Sprintf("issues[%d]", i)
		var pp PlanPeriod
		var ok1, ok2 bool
		switch {
		case e.From == nil:
			errs = append(errs, yamlx.Missing(key+".from", "YYYY-MM"))
		default:
			if pp.From, err = parsePlanMonth(*e.From); err != nil {
				fail("%s.from: %v", key, err)
			} else {
				ok1 = true
			}
		}
		switch {
		case e.To == nil:
			errs = append(errs, yamlx.Missing(key+".to", "YYYY-MM"))
		default:
			if pp.To, err = parsePlanMonth(*e.To); err != nil {
				fail("%s.to: %v", key, err)
			} else {
				ok2 = true
			}
		}
		if ok1 && ok2 && pp.To.Before(pp.From) {
			fail("%s: to %s is before from %s", key, pp.To.Format("2006-01"), pp.From.Format("2006-01"))
		}
		switch {
		case (e.PoliciesPerMonth == nil) == (e.PoliciesPerYear == nil):
			fail("%s: give one of policies_per_month and policies_per_year", key)
		case e.PoliciesPerMonth != nil:
			pp.PerMonth, pp.Monthly = *e.PoliciesPerMonth, true
		default:
			pp.PerYear = *e.PoliciesPerYear
		}
		countKey := key + ".policies_per_year"
		if pp.Monthly {
			countKey = key + ".policies_per_month"
		}
		if err := yamlx.NonNegative(countKey, pp.PerMonth+pp.PerYear); err != nil {
			errs = append(errs, err)
		}
		if e.GrowthPerYear != nil {
			pp.Growth = *e.GrowthPerYear
			if err := yamlx.AboveMinusOne(key+".growth_per_year", pp.Growth); err != nil {
				errs = append(errs, err)
			}
		}
		for j, q := range p.Periods {
			if ok1 && ok2 && !pp.From.After(q.To) && !q.From.After(pp.To) {
				fail("%s overlaps issues[%d]: each month is in one period", key, j)
			}
		}
		p.Periods = append(p.Periods, pp)
	}
	if f.Seasonality != nil {
		// (Pointers, so that the New sales page can show a blank month to
		// fill: here it is an error, as in any list of numbers.)
		shares, blank := make([]float64, len(f.Seasonality)), 0
		sum := 0.0
		for i, x := range f.Seasonality {
			if x == nil {
				if blank == 0 {
					blank = i + 1
				}
				continue
			}
			shares[i] = *x
			sum += *x
		}
		if err := yamlx.NonNegatives("seasonality", shares); err != nil {
			errs = append(errs, err)
		}
		switch {
		case blank > 0:
			errs = append(errs, yamlx.BlankItem("seasonality", blank))
		case len(f.Seasonality) != 12:
			fail("seasonality has %d shares: give 12, January first", len(f.Seasonality))
		case math.Abs(sum-1) > seasonalityTolerance:
			fail("seasonality shares sum to %v, not 1", sum)
		}
		p.Seasonality = shares
	}
	if f.IssueDay != nil {
		if _, err := yamlx.Choice("issue_day", *f.IssueDay, "first"); err != nil {
			errs = append(errs, yamlx.Hint(err, "the first day of the projection month; an issue part-way through the month is not yet supported"))
		}
	}
	if f.Size != nil {
		s, err := yamlx.Choice("size", *f.Size, sizePolicies, sizeAnnualPremium, sizeFace)
		if err != nil {
			errs = append(errs, err)
		}
		p.Size = s
	}
	if f.CellsLayout != nil {
		switch lp := strings.TrimSpace(*f.CellsLayout); {
		case lp == "":
			fail("cells_layout is blank (give a layout YAML or %s, or leave the key out to use the line's in-force layout)", projection.BuiltinStandardLayout)
		default:
			if !recordlayout.Builtin(lp) {
				lp = yamlx.Rel(path, lp)
			}
			if layout, err = projection.LoadInforceLayout(lp); err != nil {
				fail("cells_layout: %v", err)
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// The cells the GUI writes (a mix, or a table in the built-in standard
	// layout) are completed from the parent (inherit.go).
	fill := cellFill{premiums: premiumFromCells(basis)}
	if inh != nil && (p.Mix || layout != nil && layout.Standard()) {
		fill.fields, fill.parent = inheritFields(inh.Layout, basis), inh.Parent
		if fill.values, p.InheritedAbsent, err = inh.values(fill.fields); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		p.Inherited = inh.Inforce
	}
	if p.Mix {
		p.Layout = projection.StandardLayout()
		if p.Cells, p.Notes, err = readMix(f.Mix, product, basis, fill); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	} else {
		if layout == nil {
			return nil, errNoCellsLayout
		}
		p.Layout = layout
		var cf io.Reader
		if text != nil {
			cf = bytes.NewReader(text.cells)
		} else {
			f, err := yamlx.Open(p.CellsFile)
			if err != nil {
				return nil, fmt.Errorf("%s: cells: %w", path, err)
			}
			defer f.Close()
			cf = f
		}
		if layout.Standard() {
			data, err := io.ReadAll(cf)
			if err != nil {
				return nil, fmt.Errorf("%s: cells: %w", path, err)
			}
			if data, p.Notes, err = fill.fillCells(data); err != nil {
				return nil, fmt.Errorf("%s: %w", p.CellsFile, err)
			}
			cf = bytes.NewReader(data)
		}
		if p.Cells, err = projection.ReadCells(cf, layout, product, basis); err != nil {
			return nil, fmt.Errorf("%s: %w", p.CellsFile, err)
		}
	}
	total := 0.0
	for _, c := range p.Cells {
		total += c.Weight
	}
	if total <= 0 {
		return nil, fmt.Errorf("%s: the weights add up to 0", p.cellsSource())
	}
	if p.Size == sizeAnnualPremium && basis != nil && basis.Premium != nil {
		if basis.Premium.Type != assumptions.RatePer1000 {
			return nil, fmt.Errorf("%s: size annual_premium divides by each cell's premium, but %s sets premiums (its premium block, type %s), not the cells: use size policies or face, or premium type rate_per_1000, whose premiums the plan reads from the rate table", path, basis.SourceFile, basis.Premium.Type)
		}
		for _, c := range p.Cells {
			pb, err := basis.For(c.ModelPoint.Policy())
			if err != nil {
				return nil, fmt.Errorf("%s: %s: %w", p.cellsSource(), p.cellRef(c.Row), err)
			}
			p.premiums = append(p.premiums, projection.RateAnnualPremium(&c.ModelPoint, pb.Premium))
		}
	}
	for i, c := range p.Cells {
		if d := p.cellSize(i, &c.ModelPoint); d <= 0 && c.Weight > 0 {
			return nil, fmt.Errorf("%s: %s has %s %v: with size %s, each cell needs one above 0", p.cellsSource(), p.cellRef(c.Row), p.Size, d, p.Size)
		}
	}
	return p, nil
}

// cellsSource is the file the cells come from: the cells file, or the plan
// for a mix.
func (p *Plan) cellsSource() string {
	if p.Mix {
		return p.Path
	}
	return p.CellsFile
}

// cellRef names the cell of a row in errors: its cells file's line, or its
// position in a mix's crossing order.
func (p *Plan) cellRef(row int) string {
	if p.Mix {
		return fmt.Sprintf("mix cell %d", row)
	}
	return fmt.Sprintf("cells line %d", row+1)
}

// CellsText says where the cells come from, for the run log and the load
// report: the cells file, or the mix and its number of cells.
func (p *Plan) CellsText() string {
	if p.Mix {
		return fmt.Sprintf("mix of %d", len(p.Cells))
	}
	return p.CellsFile
}

// loadLinePlan loads a new-sales line's plan (its NewBusiness): its cells
// in the plan's cells_layout, else the line's in-force layout (a linked
// line's is its parent's).
func loadLinePlan(line projection.Line, basis *assumptions.Basis, inh *Inherit) (*Plan, error) {
	var layout *projection.InforceLayout
	if line.InforceLayout != "" {
		var err error
		if layout, err = projection.LoadInforceLayout(line.InforceLayout); err != nil {
			return nil, err
		}
	}
	if inh != nil && inh.Layout == nil {
		inh.Layout = layout // the parent's, which a linked line reads its cells in
	}
	if inh != nil && inh.Layout == nil {
		inh = nil // no layout to read the parent's records in
	}
	p, err := loadPlan(line.NewBusiness, nil, layout, line.Product, basis, inh)
	if errors.Is(err, errNoCellsLayout) {
		return nil, fmt.Errorf("%s's sales plan has no layout for its cells: give cells_layout in the plan (%s reads columns named as the in-force fields) or inforce_layout on the line", line.Name, projection.BuiltinStandardLayout)
	}
	if p != nil {
		p.Line = line.Name
	}
	return p, err
}

// cellSize is what one policy of the i-th cell, mp, counts for in the plan:
// 1, its annual premium or its face.
func (p *Plan) cellSize(i int, mp *projection.ModelPoint) float64 {
	switch p.Size {
	case sizeAnnualPremium:
		if p.premiums != nil {
			return p.premiums[i]
		}
		if mp.PremiumMode == projection.Single {
			return mp.ModalPremium
		}
		return mp.ModalPremium * float64(mp.PremiumMode.PaymentsPerYear())
	case sizeFace:
		return mp.Face
	}
	return 1
}

// planIssue is one month of a period: its projection month and its total
// (policies or dollars, before the cells' weights).
type planIssue struct {
	period, month int
	total         float64
}

// schedule lays the plan's periods on the projection's months: the month
// and total of each issue month within the horizon, and warnings for the
// months past it and the months before the projection's first month, which
// are left out (a plan is model-wide; each projection has its own
// valuation date). Growth still counts its years from each period's from.
// Past the horizon means after the calendar month of the last period start;
// a plan month inside the horizon with no projection month starting in it is
// an internal error, never a silent drop.
func (p *Plan) schedule(periodStarts []time.Time) ([]planIssue, []string, error) {
	if len(periodStarts) == 0 {
		return nil, nil, nil
	}
	monthOf := map[time.Time]int{} // first of the calendar month -> projection month
	for m, d := range periodStarts {
		k := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		if _, ok := monthOf[k]; !ok {
			monthOf[k] = m
		}
	}
	first := periodStarts[0]
	firstMonth := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := periodStarts[len(periodStarts)-1]
	lastMonth := time.Date(last.Year(), last.Month(), 1, 0, 0, 0, 0, time.UTC)
	var out []planIssue
	var warns []string
	var early []time.Time // the plan months before the first month
	for i, pp := range p.Periods {
		dropped := 0
		for c, k := pp.From, 0; !c.After(pp.To); c, k = c.AddDate(0, 1, 0), k+1 {
			if c.Before(firstMonth) {
				early = append(early, c)
				continue
			}
			if c.After(lastMonth) {
				dropped++
				continue
			}
			m, ok := monthOf[c]
			if !ok {
				return nil, nil, fmt.Errorf("%s: issues[%d]: no projection month starts in %s, inside the horizon (internal error: the projection calendar skips a month)", p.Path, i, c.Format("Jan 2006"))
			}
			base := pp.PerMonth
			if !pp.Monthly {
				share := 1.0 / 12
				if p.Seasonality != nil {
					share = p.Seasonality[c.Month()-1]
				}
				base = pp.PerYear * share
			}
			out = append(out, planIssue{period: i, month: m, total: base * math.Pow(1+pp.Growth, float64(k/12))})
		}
		if dropped > 0 {
			warns = append(warns, fmt.Sprintf("%s: issues[%d] runs %d months past the projection horizon; those months are left out", p.Path, i, dropped))
		}
	}
	if len(early) > 0 {
		warns = append(warns, earlyMonthsWarning(p.Line, early, firstMonth))
	}
	return out, warns, nil
}

// earlyMonthsWarning is the warning on a plan's months before the
// projection's first month:
//
//	fda_new_sales: the sales plan's months Nov 2026 – Dec 2026 are before the projection's first month, Jan 2027; they are left out
func earlyMonthsWarning(line string, early []time.Time, firstMonth time.Time) string {
	slices.SortFunc(early, func(a, b time.Time) int { return a.Compare(b) })
	who := "the sales plan's"
	if line != "" {
		who = line + ": the sales plan's"
	}
	const f = "Jan 2006"
	if len(early) == 1 {
		return fmt.Sprintf("%s month %s is before the projection's first month, %s; it is left out", who, early[0].Format(f), firstMonth.Format(f))
	}
	return fmt.Sprintf("%s months %s – %s are before the projection's first month, %s; they are left out", who, early[0].Format(f), early[len(early)-1].Format(f), firstMonth.Format(f))
}

// modelPoints are the plan's new issues on the projection's months, one per
// cell per issue month with a count above 0, in month then cell order.
func (p *Plan) modelPoints(issues []planIssue, periodStarts []time.Time) []projection.ModelPoint {
	weights := 0.0
	for _, c := range p.Cells {
		weights += c.Weight
	}
	var out []projection.ModelPoint
	for _, is := range issues {
		d := periodStarts[is.month]
		for i, c := range p.Cells {
			count := is.total * c.Weight / weights
			if count == 0 {
				continue
			}
			mp := c.ModelPoint
			mp.PolicyCount = count / p.cellSize(i, &mp)
			mp.ID = fmt.Sprintf("%d_%04d%02d", c.Row, d.Year(), int(d.Month()))
			mp.IssueDate = d
			if mp.Cohort == "" {
				mp.Cohort = strconv.Itoa(d.Year())
			}
			out = append(out, mp)
		}
	}
	return out
}

// NewBusinessSource serves a plan's new issues, in month then cell order.
type NewBusinessSource struct {
	mps []projection.ModelPoint
	i   int
}

// Next returns the next new issue, or io.EOF.
func (s *NewBusinessSource) Next() (projection.ModelPoint, error) {
	if s.i >= len(s.mps) {
		return projection.ModelPoint{}, io.EOF
	}
	s.i++
	return s.mps[s.i-1], nil
}

// oldFormLines reads the old form: an in-force line with new_business is
// the in-force line followed by its linked new-sales line, <name>_nb
// (new_sales_of: <name>, the same plan, the parent's assumptions and
// bases), as the runner made it before linked lines were written. The name
// must be free. notes are the run log's, one per such line.
func oldFormLines(lines []projection.Line) (out []projection.Line, notes []string, err error) {
	names := map[string]bool{}
	for _, l := range lines {
		names[l.Name] = true
	}
	var errs []error
	for _, l := range lines {
		if l.NewBusiness == "" || l.Inforce == "" {
			out = append(out, l)
			continue
		}
		nb := l
		nb.Name, nb.NewSalesOf, nb.Inforce, nb.Ledger = l.Name+NewBusinessSuffix, l.Name, "", ""
		nb.KeepRecords = nil // the rows the in-force line uses are not the plan's
		l.NewBusiness = ""
		out = append(out, l)
		if names[nb.Name] {
			errs = append(errs, fmt.Errorf("line %s has new_business, whose line would be %s, but a line of that name is already in the projection YAML: rename it", l.Name, nb.Name))
			continue
		}
		notes = append(notes, fmt.Sprintf("%s: new_business on an in-force line is the old form; it runs as the linked new-sales line %s. actuarigo upgrade does not yet rewrite it: give the plan a line of its own (new_sales_of: %s)", l.Name, nb.Name, l.Name))
		out = append(out, nb)
	}
	return out, notes, errors.Join(errs...)
}

// partialRunWarnings are the run log's warnings on a run that includes a
// linked new-sales line but not its parent, or a parent but not a linked
// line of it (all, the projection's lines; run, the lines selected), so a
// partial run is never silent.
func partialRunWarnings(all, run []projection.Line) []string {
	in := map[string]bool{}
	for _, l := range run {
		in[l.Name] = true
	}
	var out []string
	for _, l := range all {
		if l.NewSalesOf == "" {
			continue
		}
		switch {
		case in[l.Name] && !in[l.NewSalesOf]:
			out = append(out, fmt.Sprintf("%s runs without %s (its in-force)", l.Name, l.NewSalesOf))
		case !in[l.Name] && in[l.NewSalesOf]:
			out = append(out, fmt.Sprintf("%s runs without %s (its new sales)", l.NewSalesOf, l.Name))
		}
	}
	return out
}

// PlanFileShape is a zero value of the struct a sales plan decodes into,
// for the GUI's document schema (its yaml tags are the plan's keys).
func PlanFileShape() any { return planFile{} }

// PlanPathKeys are the plan keys whose values are files.
func PlanPathKeys() []string { return planPathKeys }

// CheckPlanFile reads a sales plan YAML (and its extends chain) strictly,
// without its cells: the GUI's check of a plan document on its own.
func CheckPlanFile(path string) error {
	var f planFile
	_, _, err := yamlx.LoadExtends(path, planPathKeys, &f)
	return err
}
