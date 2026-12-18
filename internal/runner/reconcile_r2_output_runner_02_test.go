//go:build audit

package runner

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// With reject_rows, a sensitivity whose basis refuses records the base
// accepts (here: a mortality scalar with a rule for males only, so every
// female record matches no rule) drops them from its results. The base
// rejected none, so sensitivity_summary.csv has no rejected_records column:
// the summary shows records and PVs falling with nothing saying rows were
// rejected.
func TestAuditSensitivityRejectedColumn(t *testing.T) {
	dir := t.TempDir()
	base, _ := filepath.Abs("../../testdata/liability_assumptions.yaml")
	over := filepath.Join(dir, "preneed_male_only.yaml")
	os.WriteFile(over, []byte("format_version: 2\nextends: "+base+"\nmortality:\n  scalar:\n    - {sex: male, value: 1.10}\n"), 0o644)
	sens := filepath.Join(dir, "sens.yaml")
	os.WriteFile(sens, []byte("format_version: 2\nsensitivities:\n  - name: male_only\n    lines:\n      preneed: preneed_male_only.yaml\n"), 0o644)
	out := filepath.Join(dir, "out")
	o := Options{Projection: "../../testdata/projection.yaml", Lines: "preneed", Nonforfeiture: "none", Financials: "none",
		Out: out, RejectRows: true, Sensitivities: sens, Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(out, "sensitivity_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	head := rows[0]
	rec := slices.Index(head, "records")
	for _, r := range rows[1:] {
		t.Logf("%s %s records=%s", r[0], r[2], r[rec])
	}
	rej, _ := os.ReadFile(filepath.Join(out, "sensitivities", "male_only", "preneed", "rejected_records.csv"))
	t.Logf("sensitivity's rejected_records.csv: %d bytes", len(rej))
	if !slices.Contains(head, "rejected_records") {
		t.Errorf("sensitivity_summary.csv has no rejected_records column, but the sensitivity rejected rows (its rejected_records.csv is %d bytes)", len(rej))
	}
}

// The same for chargebacks: a sensitivity whose override adds commission
// chargebacks to a base without them gets no pv_commission_chargebacks or
// pv_commissions_net column in sensitivity_summary.csv (the columns are
// chosen from the base run alone), though its own aggregate_summary.csv
// has them.
func TestAuditSensitivityChargebackColumns(t *testing.T) {
	dir := t.TempDir()
	cb, _ := filepath.Abs("../../testdata/chargebacks_term.yaml")
	sens := filepath.Join(dir, "sens.yaml")
	os.WriteFile(sens, []byte("format_version: 2\nsensitivities:\n  - name: add_chargebacks\n    lines:\n      term: "+cb+"\n"), 0o644)
	out := filepath.Join(dir, "out")
	o := Options{Projection: "../../testdata/projection.yaml", Lines: "term", Nonforfeiture: "none", Financials: "none",
		Out: out, Sensitivities: sens, Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	read := func(p string) [][]string {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	agg := read(filepath.Join(out, "sensitivities", "add_chargebacks", "term", "aggregate_summary.csv"))
	if i := slices.Index(agg[0], "pv_commission_chargebacks"); i >= 0 {
		t.Logf("sensitivity's term aggregate_summary.csv: pv_commission_chargebacks (ALL) = %s", agg[len(agg)-1][i])
	} else {
		t.Fatal("the sensitivity projected no chargebacks: the repro needs another override")
	}
	head := read(filepath.Join(out, "sensitivity_summary.csv"))[0]
	if !slices.Contains(head, "pv_commission_chargebacks") {
		t.Errorf("sensitivity_summary.csv has no pv_commission_chargebacks column, but sensitivity add_chargebacks has chargebacks")
	}
}
