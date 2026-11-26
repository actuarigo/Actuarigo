package runner

// The opening reconciliation: a line's projected opening policies, face,
// reserve and cash value against its ledger, by group. Written for each
// line with a ledger (projection.yaml, ledger:) as
// <line>/opening_reconciliation.csv, one row per group and ALL; and for
// the company, by line, as opening_reconciliation.csv beside the company
// totals (the output folder, or each scenario_<n>/ and sensitivity
// folder).
//
// For each measure: <m>_projected and <m>_ledger, and when the ledger has
// the measure, <m>_diff (projected − ledger) and <m>_diff_pct (the diff
// over the ledger; blank when the ledger is 0). reserve_projected is the
// projection's own (unanchored) opening reserve; reserve_factor and
// reserve_anchored are the anchoring factor and the anchored opening
// reserve, on a line that anchors. A ledger group the projection lacks has
// blank projected columns and the note "group not in projection"; a
// projection group the ledger lacks has blank ledger columns. ALL is the
// sum of the rows: the projection's total, and the sum of the ledger's.

import (
	"encoding/csv"
	"path/filepath"
	"strconv"

	"github.com/actuarigo/actuarigo/projection"
)

// reconRow is one row of a reconciliation; nil values are blank.
type reconRow struct {
	key               string
	projected, ledger [nLedgerMeasures]*float64
	factor, anchored  *float64
	note              string
}

func ptr(x float64) *float64 { return &x }

// add sums a value into a running total (nil stays nil until a value).
func add(sum **float64, x *float64) {
	if x == nil {
		return
	}
	if *sum == nil {
		*sum = ptr(0)
	}
	**sum += *x
}

// lineReconciliation is a line's reconciliation rows: its groups, the
// ledger's groups the projection lacks, and ALL.
func lineReconciliation(res projection.RunResult, info *lineInfo) []reconRow {
	led := info.ledger
	var rows []reconRow
	for _, k := range res.GroupKeys() {
		if k == projection.TotalGroup {
			continue
		}
		r := info.projectedRow(k, k, res.Groups[k])
		if !led.HasGroup(k) {
			r.note = "group not in ledger"
			if info.anchored {
				r.note += "; reserve not anchored"
			}
		}
		for m := range r.ledger {
			if v, ok := led.Value(k, m); ok {
				r.ledger[m] = ptr(v)
			}
		}
		if info.anchored {
			if _, ok := led.Value(k, ledgerReserve); ok {
				r.factor = ptr(info.factors[k])
			}
		}
		rows = append(rows, r)
	}
	for _, k := range led.Groups {
		if _, ok := res.Groups[k]; ok {
			continue
		}
		r := reconRow{key: k, note: "group not in projection"}
		for m := range r.ledger {
			if v, ok := led.Value(k, m); ok {
				r.ledger[m] = ptr(v)
			}
		}
		rows = append(rows, r)
	}
	total := info.projectedRow(projection.TotalGroup, projection.TotalGroup, res.Groups[projection.TotalGroup])
	for _, r := range rows {
		for m := range r.ledger {
			add(&total.ledger[m], r.ledger[m])
		}
	}
	return append(rows, total)
}

// projectedRow is a row keyed key with the projected values of the line's
// group (ALL for the line's total), g being its aggregate.
func (li *lineInfo) projectedRow(key, group string, g *projection.Aggregate) reconRow {
	r := reconRow{key: key}
	r.projected[ledgerPolicies] = ptr(g.Policies)
	r.projected[ledgerFace] = ptr(li.face[group])
	r.projected[ledgerReserve] = ptr(li.unanchored[group])
	r.projected[ledgerCashValue] = ptr(g.OpeningCashValue)
	if li.anchored {
		r.anchored = ptr(g.OpeningReserve)
	}
	return r
}

// companyReconciliation is the company rows: each line with a ledger (its
// total) and ALL, their sum; nil when no line has a ledger.
func companyReconciliation(company projection.RunResult, lines []projection.Line, info map[string]*lineInfo) []reconRow {
	var rows []reconRow
	total := reconRow{key: projection.TotalGroup}
	for _, l := range lines {
		li := info[l.Name]
		if li == nil || li.ledger == nil {
			continue
		}
		r := li.projectedRow(l.Name, projection.TotalGroup, company.Groups[l.Name])
		for _, k := range li.ledger.Groups {
			for m := range r.ledger {
				if v, ok := li.ledger.Value(k, m); ok {
					add(&r.ledger[m], &v)
				}
			}
		}
		rows = append(rows, r)
		for m := range r.ledger {
			add(&total.projected[m], r.projected[m])
			add(&total.ledger[m], r.ledger[m])
		}
		add(&total.anchored, r.anchored)
	}
	if rows == nil {
		return nil
	}
	return append(rows, total)
}

// writeReconciliation writes the rows; keyCol names the first column
// (group, or line for the company), and has which ledger measures have
// diff columns.
func writeReconciliation(path, keyCol string, rows []reconRow, has [nLedgerMeasures]bool) error {
	head := []string{keyCol}
	for m, name := range ledgerColumns {
		head = append(head, name+"_projected", name+"_ledger")
		if has[m] {
			head = append(head, name+"_diff", name+"_diff_pct")
		}
		if m == ledgerReserve {
			head = append(head, "reserve_factor", "reserve_anchored")
		}
	}
	return writeCSV(path, append(head, "note"), func(w *csv.Writer) error {
		cell := func(x *float64) string {
			if x == nil {
				return ""
			}
			return ff6(*x)
		}
		for _, r := range rows {
			row := []string{projection.GroupLabel(r.key)}
			for m := range ledgerColumns {
				row = append(row, cell(r.projected[m]), cell(r.ledger[m]))
				if has[m] {
					d, p := "", ""
					if a, b := r.projected[m], r.ledger[m]; a != nil && b != nil {
						d = ff6(*a - *b)
						if *b != 0 {
							p = strconv.FormatFloat((*a-*b) / *b, 'f', 8, 64)
						}
					}
					row = append(row, d, p)
				}
				if m == ledgerReserve {
					factor := ""
					if r.factor != nil {
						factor = fmtFactor(*r.factor)
					}
					row = append(row, factor, cell(r.anchored))
				}
			}
			w.Write(append(row, r.note))
		}
		return nil
	})
}

// writeCompanyReconciliation writes the company's opening_reconciliation.csv
// into dir, when some line has a ledger.
func writeCompanyReconciliation(dir string, company projection.RunResult, lines []projection.Line, info map[string]*lineInfo) error {
	rows := companyReconciliation(company, lines, info)
	if rows == nil {
		return nil
	}
	var has [nLedgerMeasures]bool
	for _, li := range info {
		if li != nil && li.ledger != nil {
			for m := range has {
				has[m] = has[m] || li.ledger.Has[m]
			}
		}
	}
	return writeReconciliation(filepath.Join(dir, "opening_reconciliation.csv"), "line", rows, has)
}
