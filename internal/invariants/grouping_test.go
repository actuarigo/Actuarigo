package invariants

import (
	"path/filepath"
	"testing"
	"time"
)

// groupedIgnore are the columns that count records or model points, not
// policies: grouped and seriatim runs differ there by construction.
func groupedIgnore(f, column string) bool {
	return column == "records" || column == "grouped_records" || column == "model_points" || provenance(f, column)
}

// 4. Grouped against seriatim. Every generated line run grouped and
// seriatim gives the same totals: records that group are projected once
// for all of them, so the totals agree to the relative tolerance (exactly,
// where the grouping only adds identical records' counts). Extends
// internal/drift's TestSplitPolicy to records that differ.
func TestGroupedEqualsSeriatim(t *testing.T) {
	t.Parallel()
	for _, tp := range templates(t) {
		t.Run(tp.name, func(t *testing.T) {
			t.Parallel()
			g := generate(t, tp)
			g.log(t)
			m := newModel(t)
			for _, v := range valuations {
				if len(g.byVal[v]) == 0 {
					continue
				}
				t.Run(v.Format(time.DateOnly), func(t *testing.T) {
					g.dumpOnFailure(t, v)
					records := withTwins(tp, g.byVal[v], v)
					d, grouped := groupedDiff(t, m, tp, records, v, "grouping_"+v.Format("20060102"), nil)
					check(t, "grouped == seriatim/"+tp.name+"/"+v.Format(time.DateOnly), d)
					logRejected(t, grouped, len(records))
					merged := mergedRecords(t, filepath.Join(grouped, tp.name))
					t.Logf("%d records, %d merged into another's model point", len(records), merged)
					if merged == 0 {
						t.Errorf("no record was grouped with another: the relation tests nothing")
					}
				})
			}
		})
	}
}

// groupedDiff runs records grouped and seriatim and compares the totals;
// plant, when set, changes the seriatim run's records (the suite's own
// test). It returns the difference and the grouped run's output.
func groupedDiff(t *testing.T, m *model, tp *template, records []record, v time.Time, stem string, plant func([]record) []record) (string, string) {
	t.Helper()
	m.writeProjection(t, projectionSpec{file: stem + ".yaml", valuation: v, lines: []genLine{{tp: tp, records: records}}})
	seriatimFile := stem + ".yaml"
	if plant != nil {
		seriatimFile = stem + "_planted.yaml"
		m.writeProjection(t, projectionSpec{file: seriatimFile, valuation: v, lines: []genLine{{tp: tp, records: plant(cloneRecords(records))}}})
	}
	grouped := m.run(t, stem+".yaml", runOpts{})
	seriatim := m.run(t, seriatimFile, runOpts{seriatim: true})
	d, err := treeDiff(grouped, seriatim, comparison{tol: relTol, skip: policyFiles, ignore: groupedIgnore})
	if err != nil {
		t.Fatal(err)
	}
	return d, grouped
}

func cloneRecords(records []record) []record {
	out := make([]record, len(records))
	for i, r := range records {
		out[i] = r.clone()
	}
	return out
}

// logRejected logs a run's rejected records (the generator's cases a
// record cannot take, rejected_records.csv) and fails when more than half
// of a line's records are: the relation would then test little.
func logRejected(t *testing.T, out string, records int) {
	t.Helper()
	for line, n := range rejected(t, out) {
		if n == 0 {
			continue
		}
		t.Logf("%s: %d of %d generated records rejected: %s", line, n, records, rejectReasons(t, filepath.Join(out, line, "rejected_records.csv")))
		if 2*n > records {
			t.Errorf("%s: %d of %d generated records rejected: fix the generator", line, n, records)
		}
	}
}

// byDuration are the products whose records group by duration, not issue
// date (projection.productGroupsByDuration): a twin issued on another day
// of the same month projects alike after the issue-date snap.
var byDuration = map[string]bool{"fda": true, "fia": true, "ul": true, "iul": true}

// withTwins adds to each record (but a new sale) a twin for 0.37 of its
// policies that the grouped run merges with it: on a product grouped by
// duration, issued on another day of the same month; on FDA and FIA also
// with 1.7 times the account value (records whose projection is
// proportional to it are averaged, where the basis allows it: every other
// record, the others keeping theirs); elsewhere on the same day.
func withTwins(tp *template, records []record, valuation time.Time) []record {
	out := append([]record(nil), records...)
	for i, r := range records {
		issue := mustDate(r["issue_date"])
		if issue.Equal(valuation) {
			continue
		}
		twin := r.clone()
		twin["id"] = r["id"] + "_T"
		if byDuration[tp.product] {
			day := 1
			if issue.Day() == 1 {
				day = 15
			}
			twinIssue := clampDay(issue.Year(), issue.Month(), day)
			if !twinIssue.Before(valuation) {
				continue
			}
			twin["issue_date"] = twinIssue.Format(time.DateOnly)
		}
		if (tp.product == "fda" || tp.product == "fia") && i%2 == 0 {
			if av := accountValue(r); av > 0 {
				setAccountValue(twin, 1.7*av)
			}
		}
		count := 1.0
		if c := r["policy_count"]; c != "" {
			count = num(c)
		}
		twin["policy_count"] = fmtNum(count * 0.37)
		out = append(out, twin)
	}
	return out
}

// mergedRecords counts the records of a line's grouped run that went into
// another record's model point (model_point_groups.csv; none written when
// no record was merged).
func mergedRecords(t *testing.T, dir string) int {
	t.Helper()
	rows, err := readCSVFile(filepath.Join(dir, "model_point_groups.csv"))
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rows[1:] {
		if len(r) > 1 && r[0] != r[1] {
			n++
		}
	}
	return n
}
