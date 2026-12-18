package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeAttributeProjection writes a projection with one term line on the
// in-force attributes fixture, on basis (a file in testdata, or a path),
// with extra keys for the line.
func writeAttributeProjection(t *testing.T, basis, extra string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(basis) {
		basis = filepath.Join(td, basis)
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: attributes\n    product: term\n    inforce: " + filepath.Join(td, "inforce_attributes.csv") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce_attributes_layout.yaml") + "\n    assumptions: " + basis + "\n" + extra
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// attributeBasis writes a basis extending a testdata fixture.
func attributeBasis(t *testing.T, fixture, body string) string {
	t.Helper()
	base, err := filepath.Abs(filepath.Join("../../testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte("extends: "+base+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func attributeOptions(t testing.TB, projection, out string) Options {
	return Options{Projection: withPVReserves(t, projection), Nonforfeiture: "none", Financials: "none", Out: out,
		PolicySummary: true, LoadReport: true, Log: &bytes.Buffer{}}
}

// The run-start check: every attribute a line's basis or treaties use is
// one its layout declares.
func TestCheckAttributesDeclared(t *testing.T) {
	if err := Check(attributeOptions(t, writeAttributeProjection(t, "liability_assumptions_attributes_values.yaml", ""), "")); err != nil {
		t.Fatalf("declared attributes: %v", err)
	}
	for name, c := range map[string]struct {
		basis, extra string
		want         []string
	}{
		"rule": {attributeBasis(t, "liability_assumptions_attributes.yaml", "expenses:\n  items:\n    - name: Maintenance per policy\n      rate:\n        - {smokr: smoker, value: 50}\n        - {value: 60}\n"), "",
			[]string{"expenses.items[0].rate matches on in-force attribute smokr, which layout \"Actuarigo standard model point CSV with attributes\"",
				"does not declare (its attributes are channel, lapse_adj, mort_adj, mort_table; did you mean smoker?)"}},
		"from_inforce": {attributeBasis(t, "liability_assumptions_attributes.yaml", "mortality:\n  scalar: {from_inforce: mort_adjust}\n"), "",
			[]string{"mortality.scalar reads a value from in-force attribute mort_adjust", "did you mean mort_adj?"}},
		"block leaf": {attributeBasis(t, "liability_assumptions_attributes.yaml", "mortality:\n  improvement: {rate: {from_inforce: improvment, default: 0}, type: static}\n"), "",
			[]string{"mortality.improvement.rate reads a value from in-force attribute improvment, which layout", "does not declare"}},
		"treaty": {"liability_assumptions_attributes.yaml", "    reinsurance: " + treatyFile(t, "  - {name: q, form: coinsurance, quota_share: [{agent: X, value: 0.5}, {value: 0.2}], allowance_pct_of_premium_by_policy_year: []}\n"),
			[]string{"quota_share matches on in-force attribute agent", "does not declare"}},
	} {
		o := attributeOptions(t, writeAttributeProjection(t, c.basis, c.extra), "")
		for _, err := range []error{Check(o), Run(context.Background(), o)} {
			if err == nil {
				t.Errorf("%s: no error", name)
				continue
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%s: error %q, want mention of %q", name, err, w)
				}
			}
		}
	}
}

// treatyFile writes a treaties file with the given treaties.
func treatyFile(t *testing.T, treaties string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "treaties.yaml")
	if err := os.WriteFile(p, []byte("treaties:\n"+treaties), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The outputs: policy_summary's attr_<name> columns, the load report's
// records by attribute value, and the run log's values read from the
// in-force file and the grouping warning; a record error is a rejected row
// under reject_rows.
func TestRunAttributes(t *testing.T) {
	out := t.TempDir()
	o := attributeOptions(t, writeAttributeProjection(t, "liability_assumptions_attributes_values.yaml",
		"    reinsurance: "+treatyFile(t, "  - {name: q, form: coinsurance, quota_share: [{channel: bank, value: 0.5}, {value: 0.2}], allowance_pct_of_premium_by_policy_year: []}\n")), out)
	log := o.Log.(*bytes.Buffer)
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"from file   mortality.scalar reads in-force attribute mort_adj (column MortAdj)",
		"from file   lapse.scalar reads in-force attribute lapse_adj (column LapseAdj)",
		"warning     grouping is close to seriatim because mortality.scalar reads in-force attribute mort_adj",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("run log lacks %q:\n%s", want, log)
		}
	}
	ps := readCSV(t, filepath.Join(out, "attributes", "policy_summary.csv"))
	n := len(ps[0])
	if got := strings.Join(ps[0][n-4:], ","); got != "attr_channel,attr_lapse_adj,attr_mort_adj,attr_mort_table" {
		t.Errorf("policy_summary's last columns: %s", got)
	}
	byID := map[string][]string{}
	for _, r := range ps[1:] {
		byID[r[0]] = r
	}
	r := byID["T30_F30_M"]
	if r == nil || r[column(t, ps, "mortality_scalar")] != "1.1" || r[column(t, ps, "lapse_scalar")] != "1.2" ||
		r[column(t, ps, "attr_channel")] != "bank" || r[column(t, ps, "attr_lapse_adj")] != "" || r[column(t, ps, "ceded_share_coins")] != "0.500000" {
		t.Errorf("T30_F30_M: %v", r)
	}
	report, err := os.ReadFile(filepath.Join(out, "attributes", "load_report.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"attr_channel,bank,4", "attr_mort_table,FU,1", "attr_mort_adj,(blank),2"} {
		if !strings.Contains(string(report), want) {
			t.Errorf("load_report.csv lacks %q", want)
		}
	}

	// A code no rule takes: rejected with reject_rows, a stop without.
	o = attributeOptions(t, writeAttributeProjection(t, attributeBasis(t, "liability_assumptions_attributes.yaml",
		"lapse:\n  scalar: {from_inforce: mort_table, codes: {GI: 1.0, SI: 1.1}}\n"), ""), t.TempDir())
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), `mort_table = "FU" is not in codes`) {
		t.Errorf("without reject_rows: %v", err)
	}
	o.RejectRows = true
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rej, err := os.ReadFile(filepath.Join(o.Out, "attributes", "rejected_records.csv"))
	if err != nil || !strings.Contains(string(rej), `T2065_M55_A: lapse.scalar: in-force attribute mort_table = ""FU"" is not in codes`) {
		t.Errorf("rejected_records.csv: %v\n%s", err, rej)
	}
}

// A layout that declares no attributes, on a basis that uses none, writes
// no attr_ column.
func TestRunNoAttributes(t *testing.T) {
	out := t.TempDir()
	td, _ := filepath.Abs("../../testdata")
	p := filepath.Join(t.TempDir(), "projection.yaml")
	os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: term\n    product: term\n    inforce: "+
		filepath.Join(td, "modelpoints_term.csv")+"\n    inforce_layout: "+filepath.Join(td, "golden/inputs/inforce/actuarigo_standard.yaml")+"\n    assumptions: "+filepath.Join(td, "liability_assumptions_term.yaml")+"\n"), 0o644)
	if err := Run(context.Background(), attributeOptions(t, p, out)); err != nil {
		t.Fatal(err)
	}
	ps := readCSV(t, filepath.Join(out, "term", "policy_summary.csv"))
	if strings.Contains(strings.Join(ps[0], ","), "attr_") {
		t.Error("attr_ columns without attributes")
	}
}

// Rules on a built-in characteristic the layout does not map run, with one
// warning in the run log and in load_report.csv naming the keys: the
// Sunset extract has no underwriting class.
func TestRunUnmappedCharacteristic(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	basis := attributeBasis(t, "liability_assumptions.yaml", "mortality:\n  scalar:\n    - {uw_class: preferred, value: 0.9}\n    - {value: 1}\nlapse:\n  scalar:\n    - {uw_class: [preferred, standard], value: 1.1}\n    - {value: 1}\n")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: sunset\n    product: preneed\n    inforce: " + filepath.Join(td, "inforce", "sunset_preneed.txt") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce", "sunset_preneed.yaml") + "\n    assumptions: " + basis + "\n"
	proj := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := attributeOptions(t, proj, out)
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	const want = "line sunset: the assumptions vary by underwriting class (mortality.scalar, lapse.scalar), but layout sunset_preneed.yaml does not map uw_class: every record takes the rules that do not name it"
	log := o.Log.(*bytes.Buffer).String()
	if n := strings.Count(log, "warning     "+want+"\n"); n != 1 {
		t.Errorf("the warning is in the run log %d times:\n%s", n, log)
	}
	if strings.Count(log, "does not map") != 1 {
		t.Errorf("other unmapped warnings:\n%s", log)
	}
	report, err := os.ReadFile(filepath.Join(out, "sunset", "load_report.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(report), "warning,unmapped_field,\""+want+"\"") {
		t.Errorf("load_report.csv lacks the warning:\n%s", report)
	}
}
