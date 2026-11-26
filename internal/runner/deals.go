package runner

import (
	"encoding/csv"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// dealTreaty is one treaty of a deal file, summed over the lines that name
// the file: each line's ALL total of the treaty, added in line order.
type dealTreaty struct {
	file, deal, reinsurer string
	lines                 []string
	total                 *projection.TreatyAggregate
}

// dealTotals sums each deal file's treaties over the lines naming it, from
// the company results' line totals (company.Groups[line]): deals in the
// order the lines first name them, each deal's treaties in file order.
// Treaties of a line's own (non-deal) files are left out. Nil when no line
// names a deal file.
func dealTotals(company projection.RunResult, lines []projection.Line, treaties map[string]*reinsurance.Treaties, months int) []*dealTreaty {
	var files []string
	byFile := map[string][]*dealTreaty{}
	for _, l := range lines {
		ts := treaties[l.Name]
		if ts == nil {
			continue
		}
		for _, t := range ts.Treaties {
			if t.Deal == "" {
				continue
			}
			if _, ok := byFile[t.File]; !ok {
				files = append(files, t.File)
			}
			i := slices.IndexFunc(byFile[t.File], func(d *dealTreaty) bool { return d.total.Name == t.Name })
			if i < 0 {
				byFile[t.File] = append(byFile[t.File], &dealTreaty{file: t.File, deal: t.Deal, reinsurer: t.Reinsurer,
					total: projection.NewTreatyAggregate(t.Name, t.Form, months)})
				i = len(byFile[t.File]) - 1
			}
			d := byFile[t.File][i]
			d.lines = append(d.lines, l.Name)
			if g := company.Groups[l.Name]; g != nil {
				if ta := treatyIn(g, t.Name); ta != nil {
					d.total.Add(ta)
				}
			}
		}
	}
	var out []*dealTreaty
	for _, f := range files {
		out = append(out, byFile[f]...)
	}
	return out
}

// writeDeals writes reinsurance_deals.csv when a line of the run names a
// deal file: one block per deal and treaty, by month, each value the sum of
// the lines' ALL rows of reinsurance_cashflows.csv for that treaty, with
// the optional ceded columns any of those lines has (0 where a line lacks
// one).
func writeDeals(dir string, company projection.RunResult, lines []projection.Line, treaties map[string]*reinsurance.Treaties, months int, s projection.Settings) error {
	deals := dealTotals(company, lines, treaties, months)
	if len(deals) == 0 {
		return nil
	}
	var totals []*projection.Aggregate
	for _, l := range lines {
		if g := company.Groups[l.Name]; g != nil && treaties[l.Name] != nil {
			totals = append(totals, g)
		}
	}
	cols := cededColumnsOf(totals)
	head := append([]string{"deal", "treaty", "reinsurer", "form", "lines", "month", "period_start"}, cols.head()...)
	return writeCSV(filepath.Join(dir, "reinsurance_deals.csv"), head, func(w *csv.Writer) error {
		for _, d := range deals {
			ta := d.total
			for m := 0; m < months; m++ {
				row := []string{d.deal, ta.Name, d.reinsurer, string(ta.Form), strings.Join(d.lines, ";"), strconv.Itoa(m + 1),
					projection.AddMonths(s.ValuationDate.AddDate(0, 0, 1), m).Format(yamlx.DateLayout)}
				w.Write(append(row, cols.values(ta, m)...))
			}
		}
		return nil
	})
}
