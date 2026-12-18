package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// keepProjection is an FDA line on the keep_records fixture with the rules
// given (YAML, indented as the line's keys).
func keepProjection(t *testing.T, rules string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: spda_a\n    product: fda\n" +
		"    inforce: " + filepath.Join(td, "inforce/keep_records.csv") + "\n" +
		"    inforce_layout: " + filepath.Join(td, "inforce/keep_records.yaml") + "\n" +
		"    assumptions: " + filepath.Join(td, "liability_assumptions_fda.yaml") + "\n" + rules
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// The load report's keep_records and file_totals sections and left_out
// rows, with read the sum of left out, accepted and rejected; the run
// log's rows used line.
func TestKeepRecordsLoadReport(t *testing.T) {
	var log bytes.Buffer
	rules := "    keep_records:\n      - {field: status, in: [ACT], left_out: [SUR, DTH, \"\"]}\n      - {field: account_value, above: 0}\n"
	o := Options{Projection: withFixtureScenarios(t, keepProjection(t, rules)), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Out: t.TempDir(), LoadReport: true, RejectRows: true, Workers: 1, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	got := reportValues(t, filepath.Join(o.Out, "spda_a", "load_report.csv"))
	for k, want := range map[string]string{
		"keep_records/rule_1":       "status in ACT",
		"keep_records/rule_2":       "account_value above 0",
		"records/read":              "7",
		"records/left_out_1":        "3", // K3 SUR, K5 blank, K7 DTH
		"records/left_out_2":        "1", // K2
		"records/accepted":          "2", // K1, K6
		"records/rejected":          "1", // K4 PND, undecided
		"file_totals/account_value": ff6(1100 + 0 + 520 + 210 + 310 + 2150),
		"file_totals/policy_count":  ff6(10),
		"totals/policies":           ff6(4),
		"totals/account_value":      ff6(1100 + 3*2150),
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	sum := 0
	for _, k := range []string{"records/left_out_1", "records/left_out_2", "records/accepted", "records/rejected"} {
		n, _ := strconv.Atoi(got[k])
		sum += n
	}
	if read, _ := strconv.Atoi(got["records/read"]); read != sum {
		t.Errorf("read %d, but left out, accepted and rejected sum to %d", read, sum)
	}
	for _, want := range []string{
		"rows used   3 of 7 (2 rules: status in ACT; account_value above 0)\n",
		"loaded      7 in-force rows: 4 left out by keep_records, 2 accepted, 1 rejected",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("run log has no %q:\n%s", want, log.String())
		}
	}
	rej := readCSV(t, filepath.Join(o.Out, "spda_a", "rejected_records.csv"))
	if len(rej) != 2 || !strings.Contains(rej[1][1], "status value PND is in neither in nor left_out; decide it") {
		t.Errorf("rejected_records.csv: %v", rej)
	}
}

// Without reject_rows, an undecided value stops the run; a rule on a field
// the layout lacks is a load error naming the layout.
func TestKeepRecordsErrors(t *testing.T) {
	run := func(rules string) error {
		o := Options{Projection: withFixtureScenarios(t, keepProjection(t, rules)), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
			Out: t.TempDir(), Workers: 1}
		if err := Check(o); err != nil {
			return err
		}
		return Run(context.Background(), o)
	}
	if err := run("    keep_records:\n      - {field: status, in: [ACT], left_out: [SUR, DTH, \"\"]}\n"); err == nil || !strings.Contains(err.Error(), "keep_records of line spda_a: status value PND is in neither in nor left_out; decide it") {
		t.Errorf("undecided: %v", err)
	}
	if err := run("    keep_records:\n      - {field: channel, in: [bank]}\n"); err == nil || !strings.Contains(err.Error(), "keep_records: field channel is not in layout keep_records fixture; declare it as an attribute") {
		t.Errorf("field not in layout: %v", err)
	}
}

// A line without rules: no rows used line, and no keep sections.
func TestKeepRecordsNone(t *testing.T) {
	var log bytes.Buffer
	o := Options{Projection: withFixtureScenarios(t, keepProjection(t, "")), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Out: t.TempDir(), LoadReport: true, RejectRows: true, Workers: 1, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "rows used") {
		t.Errorf("run log:\n%s", log.String())
	}
	for k := range reportValues(t, filepath.Join(o.Out, "spda_a", "load_report.csv")) {
		if strings.HasPrefix(k, "keep_records/") || strings.HasPrefix(k, "file_totals/") || strings.HasPrefix(k, "records/left_out") {
			t.Errorf("load report has %s", k)
		}
	}
}
