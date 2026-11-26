package runner

import (
	"context"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func unitRulesFile(t *testing.T, body string) *projection.UnitRules {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ldti.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := projection.LoadUnitRules(p)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func unitRun(t *testing.T, u *projection.UnitRules, reject bool) (Options, error) {
	t.Helper()
	o := Options{Projection: ledgerProjection(t, ""), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir(), RejectRows: reject, Workers: 1, unitRules: u}
	return o, Run(context.Background(), o)
}

const ldtiRules = `format_version: 1
units:
  name: ldti_cohort
  key:
    - {line: name}
    - {map: {field: plan_code, values: {A1: a, MP3: m, MP5: m, MP10: m, SP: s}}}
    - {issue_year: calendar}
`

// A line run with an LDTI-shaped rule set lists units for plan codes, the
// units sum to ALL, and compression never merged across a unit.
func TestUnitRulesGroupLine(t *testing.T) {
	u := unitRulesFile(t, ldtiRules)
	o, err := unitRun(t, u, false)
	if err != nil {
		t.Fatal(err)
	}
	rows := summaryRows(t, filepath.Join(o.Out, "preneed", "aggregate_summary.csv"))
	for _, k := range []string{"ALL", "preneed/a/2026", "preneed/m/2020", "preneed/m/2026", "preneed/s/2026"} {
		if rows[k] == nil {
			t.Errorf("no group %s in %v", k, slices.Sorted(maps.Keys(rows)))
		}
	}
	for k := range rows {
		if k != "ALL" && !strings.HasPrefix(k, "preneed/") {
			t.Errorf("group %q is not a unit", k)
		}
	}
	for _, col := range []string{"policies", "face"} {
		if _, ok := rows["ALL"][col]; !ok {
			continue
		}
		sum := 0.0
		for k, r := range rows {
			if k != "ALL" {
				sum += num(t, r[col])
			}
		}
		if all := num(t, rows["ALL"][col]); math.Abs(all-sum) > 1e-9*math.Max(1, math.Abs(all)) {
			t.Errorf("%s: units sum to %v, ALL is %v", col, sum, all)
		}
	}
	// The unit columns of model_point_groups.csv never mix two units: a model
	// point's records are all of one unit.
	if mg := filepath.Join(o.Out, "preneed", "model_point_groups.csv"); fileExists(mg) {
		for _, r := range readCSV(t, mg)[1:] {
			if strings.HasPrefix(r[1], "A1") && !strings.Contains(r[0], "A1") {
				t.Errorf("record %s in model point %s", r[0], r[1])
			}
		}
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// A plan code the map does not name rejects its records with the reason and
// counts them; without reject_rows the run stops with the reason.
func TestUnitRulesUnmappedRejects(t *testing.T) {
	u := unitRulesFile(t, strings.Replace(ldtiRules, "SP: s", "", 1))
	if _, err := unitRun(t, u, false); err == nil || !strings.Contains(err.Error(), `"SP" is not in the map`) {
		t.Fatalf("run without reject_rows: %v", err)
	}
	o, err := unitRun(t, u, true)
	if err != nil {
		t.Fatal(err)
	}
	rej := readCSV(t, filepath.Join(o.Out, "preneed", "rejected_records.csv"))
	if len(rej) != 3 { // header and the two SP records
		t.Fatalf("rejected rows: %v", rej)
	}
	for _, r := range rej[1:] {
		if !strings.Contains(r[1], `no unit: plan_code "SP" is not in the map`) {
			t.Errorf("reason %q", r[1])
		}
	}
	rows := summaryRows(t, filepath.Join(o.Out, "preneed", "aggregate_summary.csv"))
	if _, ok := rows["preneed/s/2026"]; ok || rows["ALL"]["rejected_records"] != "2" {
		t.Errorf("rows %v", rows["ALL"])
	}
}

// A rule set with a result part (VB01_12c) runs on the line path: each
// record's unit reads the results given; a record with none is rejected
// with the reason (without reject_rows the run stops with it).
func TestUnitRulesResultPart(t *testing.T) {
	u := unitRulesFile(t, `format_version: 1
units:
  name: profit
  key:
    - {line: name}
    - {result: pv, from: base, edges: [0], labels: [profitable, onerous]}
`)
	o, _ := unitRun(t, u, true)
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	if _, err := m.Records("preneed", func(mp *projection.ModelPoint) error { ids = append(ids, mp.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(ids) < 3 {
		t.Fatalf("%d records", len(ids))
	}
	vals := map[string]string{}
	for i, id := range ids[1:] { // ids[0] has no result
		vals[id] = []string{"-5", "0", "12.5"}[i%3]
	}
	o.unitResults = projection.UnitResults{{Name: "pv", From: "base"}: vals}
	o.Out = t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rej := readCSV(t, filepath.Join(o.Out, "preneed", "rejected_records.csv"))
	if len(rej) != 2 || !strings.Contains(rej[1][1], "no pv for record "+ids[0]+" from base") {
		t.Fatalf("rejected rows: %v", rej)
	}
	rows := summaryRows(t, filepath.Join(o.Out, "preneed", "aggregate_summary.csv"))
	for _, k := range []string{"preneed/profitable", "preneed/onerous"} {
		if rows[k] == nil {
			t.Errorf("no group %s in %v", k, slices.Sorted(maps.Keys(rows)))
		}
	}
	o.unitResults, o.RejectRows, o.Out = nil, false, t.TempDir()
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "no pv for record") {
		t.Fatalf("run without results: %v", err)
	}
}
