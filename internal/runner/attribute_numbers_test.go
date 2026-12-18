package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// numberLayout writes the attributes fixture's layout without its id
// (each policy is then named R and its data row number) and with MortAdj
// declared as qnq, kind: number.
func numberLayout(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/inforce_attributes_layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(raw), "  id:            {column: id}\n", "", 1)
	s = strings.Replace(s, "  mort_adj:   {column: MortAdj}\n", "  qnq:        {column: MortAdj, kind: number}\n", 1)
	p := filepath.Join(t.TempDir(), "layout.yaml")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A rule varies by a number attribute on ranges, on a file whose policy
// number is not mapped: the policies are R1, R2, ..., the monthly detail
// is asked for by that name, and each record takes its range's value.
func TestRunNumberAttributeNoID(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	basis := attributeBasis(t, "liability_assumptions_attributes.yaml", "mortality:\n  scalar:\n"+
		"    - {qnq: {between: [0.95, 1.05]}, value: 0.5}\n    - {qnq: {at_least: 1.1}, value: 0.7}\n    - {qnq: {at_most: 0.9}, value: 0.3}\n    - {value: 1}\n")
	proj := filepath.Join(t.TempDir(), "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: attributes\n    product: term\n    inforce: " + filepath.Join(td, "inforce_attributes.csv") +
		"\n    inforce_layout: " + numberLayout(t) + "\n    assumptions: " + basis + "\n"
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := attributeOptions(t, proj, out)
	o.Detail = "R2"
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	ps := readCSV(t, filepath.Join(out, "attributes", "policy_summary.csv"))
	got := map[string]string{}
	for _, r := range ps[1:] {
		got[r[0]] = r[column(t, ps, "mortality_scalar")]
	}
	// The fixture's MortAdj: 0.9, 1.0, blank, 1.1 in its first four rows.
	for id, want := range map[string]string{"R1": "0.3", "R2": "0.5", "R3": "1", "R4": "0.7"} {
		if got[id] != want {
			t.Errorf("%s: mortality_scalar %q, want %q (all: %v)", id, got[id], want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "attributes", "R2_cashflows.csv")); err != nil {
		t.Errorf("detail for R2: %v", err)
	}
}

// A range on an attribute the layout does not declare kind: number is an
// error at the run's check.
func TestCheckRangeOnTextAttribute(t *testing.T) {
	basis := attributeBasis(t, "liability_assumptions_attributes.yaml", "expenses:\n  items:\n    - name: Maintenance per policy\n      rate:\n        - {channel: {at_least: 1}, value: 50}\n        - {value: 60}\n")
	o := attributeOptions(t, writeAttributeProjection(t, basis, ""), "")
	err := Check(o)
	if err == nil || !strings.Contains(err.Error(), "expenses.items[0].rate matches in-force attribute channel on a range (between, at_least, at_most), but layout") ||
		!strings.Contains(err.Error(), "does not declare it kind: number") {
		t.Errorf("error %v", err)
	}
}
