package gui

// UP2a: a legal entity's records counted by reserve method (vinComputed,
// Kind vkCounts), read only: for each block of the entity its in-force
// records valued under each of the basis's reserve methods the row names
// (Parts: a chapter of the basis's rule table by its key, and its
// column's heading) and those not valued, with the entity's totals. The
// counts are the current close's own, as its run wrote them (the close's
// requirements.yaml, records:, UC1a); the server reads and adds them up,
// the page draws them. Where the close has none (never run, a close made
// and not run yet) or its run is out of date, every count is a dash and
// one line says why. Beneath, the basis's line on the reserve method, the
// close's own sentences for the records not valued, each once, and that
// new sales are not valued where a block of the entity has a new-sales
// product. A place of valuationPlaces; any basis with a rule table could
// use it.

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The counts' words.
const (
	countsBlock       = "Block"
	countsNotValued   = "Not valued"
	countsNotRun      = "Counts appear after the valuation is run."
	countsOutOfDate   = "Run the valuation to bring the counts up to date."
	countsFoot        = "The reserve method follows each record's product and issue date, and the elections above."
	countsNotValuedAs = "Not valued:"
	countsNewSales    = "New sales are not valued."
	countsLink        = "Structure › Entities"
)

// recordsTable is a counts row's value: the table (the kit's amounts
// table: Columns, Lines, each block's then the entity's total), why its
// counts are dashes ("" when they are the close's), the link to where
// blocks are set, and the lines beneath.
type recordsTable struct {
	Numeric []bool        `json:"numeric"`
	Columns []string      `json:"columns"`
	Lines   []resultsLine `json:"lines"`
	Why     string        `json:"why,omitempty"`
	Link    string        `json:"link"`
	Href    string        `json:"href"`
	Foot    string        `json:"foot"`
	// NotValuedAs heads NotValued, the close's sentences for the
	// entity's records not valued, each once.
	NotValuedAs string   `json:"not_valued_as,omitempty"`
	NotValued   []string `json:"not_valued,omitempty"`
	NewSales    string   `json:"new_sales,omitempty"`
}

var countsPlace = valuationPlace{
	Row: func(p *plainReader, h valuationHome, member string, _ any, r *valuationRow) {
		r.Value = p.s.recordsTableOf(p.vc, h, member)
	},
}

// closeRecords are the current close's counts and its information lines,
// as its last run wrote them; with none, why in words (never run, made and
// not run, or run and out of date since).
func (s *Server) closeRecords(vc *valuationCtx) ([]compile.RecordCount, *period.CloseResults, []string, string) {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil || len(idx.Periods) == 0 {
		return nil, nil, nil, countsNotRun
	}
	cur := idx.Periods[len(idx.Periods)-1]
	if cur.Date != vc.date {
		return nil, nil, nil, countsNotRun
	}
	raw, err := s.files().Read(filepath.Join(cur.Dir, period.RequirementsFile))
	if err != nil {
		return nil, nil, nil, countsNotRun
	}
	st := homeValuation{State: valNotRun}
	s.valuationStatus(&st, vc, cur)
	// A failed close ran on its inputs: its counts stand (IV1a).
	// So does one that measured nothing, waiting for the earlier close.
	if st.State != valUpToDate && st.State != valFailed && !st.waits || s.runningValuation() == vc.name {
		return nil, nil, nil, countsOutOfDate
	}
	var file struct {
		Information []string              `yaml:"information"`
		Records     []compile.RecordCount `yaml:"records"`
	}
	if err := yamlx.Unmarshal(raw, &file); err != nil {
		return nil, nil, nil, countsOutOfDate
	}
	results, err := s.readCloseResults(cur.Dir)
	if err != nil {
		return nil, nil, nil, countsOutOfDate
	}
	return file.Records, results, file.Information, ""
}

// recordsTableOf is entity's table of records by reserve method.
func (s *Server) recordsTableOf(vc *valuationCtx, h valuationHome, entity string) recordsTable {
	out := recordsTable{Numeric: []bool{false}, Columns: []string{countsBlock}, Link: countsLink, Href: blockHref, Foot: countsFoot}
	for _, part := range h.Parts {
		out.Columns = append(out.Columns, part.Label)
		out.Numeric = append(out.Numeric, true)
	}
	out.Columns = append(out.Columns, countsNotValued)
	out.Numeric = append(out.Numeric, true)
	records, results, info, why := s.closeRecords(vc)
	out.Why = why
	label := func(ch string) string {
		if vc.plan != nil && vc.plan.Methods != nil {
			return vc.plan.Methods.Label(ch)
		}
		return ch
	}
	n := len(h.Parts) + 1
	cell := func(c int) resultsCell {
		if why != "" || c == 0 {
			return resultsCell{Text: resultsDash}
		}
		v := float64(c)
		return resultsCell{Value: &v, Text: thousands(int64(c))}
	}
	total := make([]int, n)
	var reasons []string
	st := vc.set.Structure
	newSales := false
	if st != nil {
		for _, b := range st.Blocks {
			if b.Entity != entity {
				continue
			}
			counts := make([]int, n)
			for _, rc := range records {
				if rc.Basis != vc.regime || rc.Entity != entity || rc.Block != b.Name {
					continue
				}
				if i := slices.IndexFunc(h.Parts, func(c choiceItem) bool { return label(c.Value) == rc.Method }); i >= 0 {
					counts[i] += rc.Valued
				}
				for _, nv := range rc.NotValued {
					counts[n-1] += nv.Count
					if results == nil && !slices.Contains(reasons, nv.Reason) {
						reasons = append(reasons, nv.Reason)
					}
				}
			}
			line := resultsLine{Kind: "block", Name: b.Name, Label: b.Name}
			for i, c := range counts {
				total[i] += c
				line.Cells = append(line.Cells, cell(c))
			}
			out.Lines = append(out.Lines, line)
			for _, l := range b.Lines {
				if i := slices.IndexFunc(vc.set.Lines, func(x projection.Line) bool { return x.Name == l }); i >= 0 && vc.set.Lines[i].NewSalesOf != "" {
					newSales = true
				}
			}
		}
		line := resultsLine{Kind: "total", Name: entity, Label: entity}
		if i := slices.IndexFunc(st.Entities, func(e projection.Entity) bool { return e.Name == entity }); i >= 0 && st.Entities[i].Label != "" {
			line.Label = st.Entities[i].Label
		}
		for _, c := range total {
			line.Cells = append(line.Cells, cell(c))
		}
		out.Lines = append(out.Lines, line)
	}
	// The close's own sentence for each reason, once; a reason the close
	// says in no sentence of its information, as a sentence of its own.
	if results != nil {
		for _, row := range results.EntityNotValued {
			if row.Basis == vc.regime && row.Entity == entity {
				out.NotValued = append(out.NotValued, row.Text)
			}
		}
	} else {
		for _, r := range reasons {
			said := sentenceStart(r) + "."
			if i := slices.IndexFunc(info, func(x string) bool { return strings.HasSuffix(x, ": "+r+".") }); i >= 0 {
				said = info[i]
			}
			if !slices.Contains(out.NotValued, said) {
				out.NotValued = append(out.NotValued, said)
			}
		}
	}
	if len(out.NotValued) > 0 {
		out.NotValuedAs = countsNotValuedAs
	}
	if newSales {
		out.NewSales = countsNewSales
	}
	return out
}
