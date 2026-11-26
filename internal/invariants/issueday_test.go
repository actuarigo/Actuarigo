package invariants

import (
	"path/filepath"
	"testing"
	"time"
)

// issueDayIgnore are the columns that echo the issue date as given: the
// two runs' records differ there by construction. A rejected record is
// compared by its line and its reason (which names its ID), not by the
// input row it echoes.
func issueDayIgnore(f, column string) bool {
	return column == "issue_date" || column == "first_payment_date" && filepath.Base(f) == "policy_summary.csv" ||
		column == "row" && filepath.Base(f) == "rejected_records.csv" || provenance(f, column)
}

// 2. Issue day. After the SPEC_39 snap a record is effective on the 1st of
// its issue month, so the generated records give identical results (exact,
// every file but the load report: aggregates, detail, policy summary)
// issued on their own days and on the 1st of the same months, a record
// issued on the valuation date included (in force, snapped like any other
// since SPEC_42). A payout annuity's first payment date is snapped too: it
// moves to the 1st with the issue date.
func TestIssueDay(t *testing.T) {
	t.Parallel()
	for _, tp := range templates(t) {
		t.Run(tp.name, func(t *testing.T) {
			t.Parallel()
			g := generate(t, tp)
			m := newModel(t)
			for _, v := range valuations {
				if len(g.byVal[v]) == 0 {
					continue
				}
				t.Run(v.Format(time.DateOnly), func(t *testing.T) {
					g.dumpOnFailure(t, v)
					d := issueDayDiff(t, m, tp, g.byVal[v], v, "issueday_"+v.Format("20060102"), nil)
					check(t, "issue day/"+tp.name+"/"+v.Format(time.DateOnly), d)
				})
			}
		})
	}
}

// issueDayPair is the records as generated and the same records issued on
// the 1st of their issue months (and first payments on the 1st of theirs).
// Every generated issue day appears, so the pair covers days 1, 15, 28,
// 29, 30 and 31 (a month's last day where it is shorter) and the
// valuation date.
func issueDayPair(records []record) (own, first []record) {
	for _, r := range records {
		f := r.clone()
		issue := mustDate(r["issue_date"])
		f["issue_date"] = clampDay(issue.Year(), issue.Month(), 1).Format(time.DateOnly)
		if fp := r["first_payment_date"]; fp != "" {
			d := mustDate(fp)
			f["first_payment_date"] = clampDay(d.Year(), d.Month(), 1).Format(time.DateOnly)
		}
		own, first = append(own, r), append(first, f)
	}
	return own, first
}

// issueDayDiff runs records on their own issue days and on the 1st of
// their months and compares every file but the load report (exact); plant,
// when set, changes the second run's records.
func issueDayDiff(t *testing.T, m *model, tp *template, records []record, v time.Time, stem string, plant func([]record) []record) string {
	t.Helper()
	own, first := issueDayPair(records)
	if plant != nil {
		first = plant(first)
	}
	m.writeProjection(t, projectionSpec{file: stem + "_own.yaml", valuation: v, lines: []genLine{{tp: tp, records: own}}})
	m.writeProjection(t, projectionSpec{file: stem + "_first.yaml", valuation: v, lines: []genLine{{tp: tp, records: first}}})
	a := m.run(t, stem+"_own.yaml", runOpts{detail: true})
	b := m.run(t, stem+"_first.yaml", runOpts{detail: true})
	d, err := treeDiff(a, b, comparison{skip: func(f string) bool { return filepath.Base(f) == "load_report.csv" }, ignore: issueDayIgnore})
	if err != nil {
		t.Fatal(err)
	}
	return d
}
