package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Rate tables (SPEC_E1c) in a run: the records a table has no row for run
// at the key's blank meaning (TB D10), with one note per table in the run
// log, with or without reject_rows; a key column the layout does not
// declare is an error at the run's start.

// tableBasis writes a basis over the attributes fixture whose lapse rates
// come from the table csv (beside it), at rates_table (a file or mapping).
func tableBasis(t *testing.T, rates, csv string) string {
	t.Helper()
	p := attributeBasis(t, "liability_assumptions_attributes.yaml", "lapse:\n  rates_by_policy_year: ~\n  rates_table: "+rates+"\n")
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "lapse.csv"), []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunRateTable(t *testing.T) {
	full := "plan_code,Channel,policy_year,rate\nT20,bank,1,0.05\nT20,direct,1,0.04\nT30,bank,1,0.03\nT65,direct,1,0.02\nT2065,bank,1,0.02\n"
	o := attributeOptions(t, writeAttributeProjection(t, tableBasis(t, "{file: lapse.csv, columns: {Channel: channel}}", full), ""), t.TempDir())
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("every record has a row: %v", err)
	}

	short := "plan_code,Channel,policy_year,rate\nT20,bank,1,0.05\nT20,direct,1,0.04\nT30,bank,1,0.03\n"
	want := "note        attributes: lapse.csv: 3 records have no row (plan_code T65, channel direct: 2; plan_code T2065, channel bank: 1); they ran at the default."
	// The same records with the key left out: no lapses, the blank meaning.
	blankOut := t.TempDir()
	if err := Run(context.Background(), attributeOptions(t, writeAttributeProjection(t, attributeBasis(t, "liability_assumptions_attributes.yaml", "lapse:\n  rates_by_policy_year: ~\n"), ""), blankOut)); err != nil {
		t.Fatalf("lapse left out: %v", err)
	}
	blank := policyRows(t, filepath.Join(blankOut, "attributes", "policy_summary.csv"))
	for _, reject := range []bool{false, true} {
		out := t.TempDir()
		o := attributeOptions(t, writeAttributeProjection(t, tableBasis(t, "{file: lapse.csv, columns: {Channel: channel}}", short), ""), out)
		o.RejectRows = reject
		if err := Run(context.Background(), o); err != nil {
			t.Fatalf("reject_rows %v: a record with no row stopped the run: %v", reject, err)
		}
		log := o.Log.(*bytes.Buffer).String()
		if !strings.Contains(log, want) || strings.Count(log, "no row") != 1 {
			t.Errorf("reject_rows %v: log\n%s\nwant one note\n%s", reject, log, want)
		}
		// Metamorphic: a record with no row gives what it gives with the
		// key left out, byte for byte; a record with a row does not.
		got := policyRows(t, filepath.Join(out, "attributes", "policy_summary.csv"))
		for _, id := range []string{"T65_M40_A", "T65_F50_M", "T2065_M55_A"} {
			if got[id] == "" || got[id] != blank[id] {
				t.Errorf("reject_rows %v: %s with no row\n%s\nwith the key left out\n%s", reject, id, got[id], blank[id])
			}
		}
		if len(got) != len(blank) {
			t.Errorf("reject_rows %v: %d records projected, want %d", reject, len(got), len(blank))
		}
	}

	// A header the layout does not declare: at the run's start.
	o = attributeOptions(t, writeAttributeProjection(t, tableBasis(t, "lapse.csv", "plan_code,Region,policy_year,rate\nT20,east,1,0.05\n"), ""), "")
	for _, err := range []error{Check(o), Run(context.Background(), o)} {
		if err == nil || !strings.Contains(err.Error(), "lapse.rates_table lapse.csv: column Region is not a field of this product's in-force file. Map it under columns, or declare the column in the file format") {
			t.Errorf("unknown column: %v", err)
		}
	}
	// The header named as the attribute itself needs no mapping.
	o = attributeOptions(t, writeAttributeProjection(t, tableBasis(t, "lapse.csv", strings.Replace(full, "Channel", "channel", 1)), ""), t.TempDir())
	if err := Run(context.Background(), o); err != nil {
		t.Errorf("header as the attribute: %v", err)
	}
}

// policyRows are a policy summary's rows as text, by policy id (the first
// column).
func policyRows(t *testing.T, path string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i, r := range readCSV(t, path) {
		if i > 0 {
			out[r[0]] = strings.Join(r, ",")
		}
	}
	return out
}
