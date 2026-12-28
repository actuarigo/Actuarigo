package runner

import (
	"fmt"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// checkMappedBands completes the validation deferred by scopeStructure.
// This is the run's own view, never the reusable Home scope model.
func (v *scopeView) checkMappedBands(set *projection.Settings, lines []projection.Line) {
	for _, l := range lines {
		ts := v.treaties[l.Name]
		if ts == nil || !ts.NeedsRecords() {
			continue
		}
		ts = bandTreaties(set, l, ts, nil)
		if err := ts.CheckBands(l.Name); err != nil {
			v.failed[l.Name] = err
			delete(v.treaties, l.Name)
			continue
		}
		v.treaties[l.Name] = ts
	}
}

// bandTreaties checks this line's bands on its own policies: its in-force
// records, and its sales plan's cells. The editor sees an old-form line
// before oldFormLines splits it, with both. A file that does not load gives
// no records: the line's own load reports it. set gives the projection's
// months: the policies' issue dates.
func bandTreaties(set *projection.Settings, line projection.Line, ts *reinsurance.Treaties, bounds *reinsurance.ShareBounds) *reinsurance.Treaties {
	var inforce, cells reinsurance.Records
	if line.Inforce != "" && ts.ReadsRecordsOf(false) {
		if layout, err := projection.LoadInforceLayout(line.InforceLayout); err == nil && readsShares(ts, layout) {
			inforce = inforceShares(line, layout, set.ValuationDate)
			// Derived fields can depend on tables outside the editor's two file stamps.
			if len(layout.Derived()) > 0 {
				bounds = nil
			}
		} else {
			bounds = nil
		}
	}
	if line.NewBusiness != "" && ts.ReadsRecordsOf(true) {
		cells = cellShares(set, line, ts)
	}
	return ts.WithRecords(inforce, cells, bounds)
}

// readsShares reports whether the layout has every field the treaties read.
func readsShares(ts *reinsurance.Treaties, layout *projection.InforceLayout) bool {
	return checkTreatyFields(ts, layout) == nil && checkAttributes(&assumptions.Basis{}, ts, layout) == nil
}

// inforceShares are the line's in-force records. A row the reader refuses
// is passed over: the run stops on it, or leaves it out (reject_rows).
func inforceShares(line projection.Line, layout *projection.InforceLayout, valuation time.Time) reinsurance.Records {
	issued := projection.InforceIssued(valuation)
	return func(yield func(reinsurance.Record) bool) {
		f, err := yamlx.Open(line.Inforce)
		if err != nil {
			return
		}
		defer f.Close()
		src, err := projection.NewInforceReader(f, layout)
		if err != nil || src.SetProduct(line.Product) != nil || src.SetAllowDuplicateIDs(line.AllowDuplicateIDs) != nil || src.SetKeep(line.Name, line.KeepRecords) != nil {
			return
		}
		src.Reject = func(projection.Rejection) {}
		for {
			mp, err := src.Next()
			if err != nil || !yield(reinsurance.Record{Policy: mp.Policy(), Treaty: mp.Treaty, Issued: issued(mp.IssueDate, mp.DurationMonths), ID: mp.ID}) { // io.EOF, or a file that cannot be read on
				return
			}
		}
	}
}

// cellShares are the cells of the line's sales plan that sell; where a
// treaty reads the policies' dates, one for each month they are sold in that
// changes which treaties take them (salesOf). The basis is
// loaded only for a plan that needs it to be read (a premium per 1,000).
// Cells inherit no attribute from a parent, so none is read here.
func cellShares(set *projection.Settings, line projection.Line, ts *reinsurance.Treaties) reinsurance.Records {
	plan, err := loadLinePlan(line, nil, nil)
	if err != nil {
		basis, berr := assumptions.LoadBasis(line.Assumptions)
		if berr != nil {
			return nil
		}
		if plan, err = loadLinePlan(line, basis, nil); err != nil {
			return nil
		}
	}
	if !readsShares(ts, plan.Layout) {
		return nil
	}
	sales := []sale{{}}
	if ts.ReadsPolicyDates() {
		sales = salesOf(calendarOf(set), plan, ts)
	}
	return func(yield func(reinsurance.Record) bool) {
		for _, c := range plan.Cells {
			if c.Weight == 0 {
				continue
			}
			for _, s := range sales {
				if !yield(reinsurance.Record{Policy: c.ModelPoint.Policy(), Treaty: c.ModelPoint.Treaty, Issued: s.issued, First: s.month, Cell: c.Row}) {
					return
				}
			}
		}
	}
}

// calendarOf is the projection's months, as its engines have them; with no
// horizon, the longest one (nothing is projected). nil with no valuation date.
func calendarOf(set *projection.Settings) *reinsurance.Calendar {
	cfg := set.RunConfig()
	if cfg.ValuationDate.IsZero() {
		return nil
	}
	if cfg.HorizonMonths == 0 {
		cfg.HorizonMonths = yamlx.MaxMonths
	}
	return cfg.Calendar()
}

// sale is a month a plan sells in: its projection month and issue date.
type sale struct {
	month  int
	issued time.Time
}

// salesOf are the plan's sales on the projection's months, as the run issues
// them (Plan.schedule, modelPoints): the first for each different set of
// treaties taking it.
func salesOf(c *reinsurance.Calendar, plan *Plan, ts *reinsurance.Treaties) []sale {
	if c == nil {
		return nil // a dated treaty needs a valuation date: the run says so
	}
	issues, _, err := plan.schedule(c.Starts)
	if err != nil {
		return nil // the run reports it
	}
	var out []sale
	seen := map[string]bool{}
	for _, is := range issues {
		if is.total == 0 {
			continue
		}
		s := sale{is.month, c.Starts[is.month]}
		var takes strings.Builder
		for _, t := range ts.Treaties {
			fmt.Fprint(&takes, ts.Takes(t, s.issued, s.month, true), " ")
		}
		if !seen[takes.String()] {
			seen[takes.String()] = true
			out = append(out, s)
		}
	}
	return out
}
