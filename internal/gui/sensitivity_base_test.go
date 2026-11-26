package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SN1a §3: what a sensitivity's page is told about the base.

// twoLineModel is newModel with two preneed lines: the testdata
// assumptions, and a copy whose discount rate is 4%.
func twoLineModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	raw = bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), raw, 0o644)
	os.WriteFile(filepath.Join(dir, "low.yaml"), bytes.Replace(raw, []byte("discount_rate: 0.05"), []byte("discount_rate: 0.04"), 1), 0o644)
	proj := `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: liability_assumptions.yaml}
  - {name: low, product: preneed, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: low.yaml}
`
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	return s, dir
}

func TestSensitivityBaseOneProduct(t *testing.T) {
	s, dir := twoLineModel(t)
	p := filepath.Join(dir, "sens", "preneed_x.yaml")
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: preneed x\nmortality:\n  scalar: {times: 1.1}\ndiscount_rate: 0.06\n"), 0o644)
	d := apiGetDoc(t, s, docLiability, p, "preneed")
	if got := d.Result["mortality.scalar"]; !strings.Contains(got, "× 1.1 = ") {
		t.Errorf("result %q", got)
	}
	if d.BaseOn == nil {
		t.Errorf("no base_on")
	}
	if len(d.Switched) != 0 {
		t.Errorf("switched %v: the file sets no feature's key", d.Switched)
	}
	t.Logf("base_on %v result %v", d.BaseOn, d.Result)

	// A file that turns a feature the base has on off says so.
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: preneed x\nmortality:\n  improvement: ~\n"), 0o644)
	d = apiGetDoc(t, s, docLiability, p, "preneed")
	if d.Switched["improvement"] != "off" || len(d.Switched) != 1 {
		t.Errorf("switched %v, want improvement off", d.Switched)
	}
	// A value changed inside a feature the base has on switches nothing.
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: preneed x\nmortality:\n  improvement:\n    rate: 0.01\n"), 0o644)
	d = apiGetDoc(t, s, docLiability, p, "preneed")
	if len(d.Switched) != 0 || !strings.Contains(strings.Join(d.BaseOn, " "), "improvement") {
		t.Errorf("switched %v (base on %v), want none", d.Switched, d.BaseOn)
	}
}

func TestSensitivityBaseEveryProduct(t *testing.T) {
	s, dir := twoLineModel(t)
	p := filepath.Join(dir, "sens", "all_x.yaml")
	os.WriteFile(p, []byte("format_version: 2\n\nlapse:\n  scalar: {times: 1.1}\n"), 0o644)
	d := apiGetAllLines(t, s, p)
	dr, ok := d.Own["discount_rate"]
	if !ok || dr.Same || len(dr.ByProduct) != 2 || dr.ByProduct[0].Text != "5%" || dr.ByProduct[1].Text != "4%" {
		t.Errorf("discount_rate %+v", dr)
	}
	if m := d.Own["mortality.scalar"]; !m.Same || m.Text == "" {
		t.Errorf("mortality.scalar %+v", m)
	}
	if got := d.Result["lapse.scalar"]; got != "each product's own × 1.1" {
		t.Errorf("result %q", got)
	}
	if len(d.OwnOn) == 0 {
		t.Errorf("no own_on")
	}
	for k, o := range d.Own {
		for _, b := range o.ByProduct {
			if strings.ContainsAny(b.Text, "{[") || strings.Contains(b.Text, "map[") {
				t.Errorf("%s: raw words %q", k, b.Text)
			}
		}
	}
	t.Logf("lapse rates %+v; own_on %v", d.Own["lapse.rates_by_policy_year"], d.OwnOn)
}
