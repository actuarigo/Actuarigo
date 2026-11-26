package gui

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sn1bTwoClasses is sn1bStresses with a mortgage loan class beside the
// starter's bonds: a different investment expense, a prepayment rate and
// a balloon extension of its own.
func sn1bTwoClasses(t *testing.T) (*Server, string, map[string]string) {
	t.Helper()
	s, files := sn1bStresses(t)
	dir := filepath.Dir(filepath.Dir(files["all"]))
	proj := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	text := strings.Replace(string(raw), "        assumptions: assets/bonds_assumptions.yaml\n",
		"        assumptions: assets/bonds_assumptions.yaml\n      - {name: Loans, type: cml, file: assets/loans.csv, layout: formats/assets/loans.yaml, assumptions: assets/loans_assumptions.yaml}\n", 1)
	os.WriteFile(proj, []byte(text), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "loans.csv"), []byte("asset_id\n"), 0o644) // a complete portfolio: its files are there
	os.WriteFile(filepath.Join(dir, "assets", "loans_assumptions.yaml"), []byte("format_version: 3\ninvestment_expense: 0.002\ndefaults: {rate: 0.001}\nprepayment: {cpr: [0.01, 0.03]}\nextension: {trigger: 0.01, share: 0.5, months: 24}\n"), 0o644)
	return s, dir, files
}

// SN1b §3.1: a one-portfolio stress is told each class's value of its
// class keys: the classes that take a key, whether they agree, each one's
// value in words; a key's base_values the classes' one value when they
// agree, its source the class's file; an operator's result in words.
func TestStressBaseByClass(t *testing.T) {
	s, _, files := sn1bTwoClasses(t)
	path := files["portfolio"]
	os.WriteFile(path, []byte(strings.TrimRight(sn1bText(t, path), "\n")+"\ninvestment_expense: {times: 1.5}\nprepayment: {cpr: {times: 2}}\n"), 0o644)
	d := apiGetDoc(t, s, docPortfolioStress, path, "")
	ie := d.ByClass["investment_expense"]
	if ie.Same || len(ie.ByClass) != 2 || ie.ByClass[0].Class != "Bonds" || ie.ByClass[0].Type != "bonds" || ie.ByClass[0].Text != "0.1%" || ie.ByClass[1].Text != "0.2%" {
		t.Errorf("investment_expense by class: %+v", ie)
	}
	cpr := d.ByClass["prepayment.cpr"]
	if !cpr.Same || len(cpr.ByClass) != 1 || cpr.ByClass[0].Class != "Loans" || cpr.ByClass[0].Text != "1% in loan year 1, 3% from year 2" {
		t.Errorf("prepayment.cpr by class (the bonds do not take it): %+v", cpr)
	}
	if d.BaseValues["prepayment.cpr"] == nil || d.Sources["prepayment.cpr"] != "loans_assumptions.yaml" || d.BaseValues["investment_expense"] != nil {
		t.Errorf("base_values %v sources %v", d.BaseValues, d.Sources)
	}
	if d.Result["investment_expense"] != "each class's own × 1.5" || d.Result["prepayment.cpr"] != "each year × 2: 2%, 6%" {
		t.Errorf("result %v", d.Result)
	}
	if m := d.ByClass["extension.months"]; len(m.ByClass) != 1 || m.ByClass[0].Text != "24 months" {
		t.Errorf("extension.months by class, with its unit: %+v", m)
	}
	if rate := d.ByClass["defaults.rate"]; rate.Same || rate.ByClass[0].Text != "varies by rating · 6 rules" || rate.ByClass[1].Text != "0.1%" {
		t.Errorf("defaults.rate by class: %+v", rate)
	}
}

// SN1b §3.2: an every-portfolio file is told each class key's base across
// every class of the portfolios the projection selects (own), each class
// feature's (own_on), and its operators' results.
func TestAllPortfoliosOwn(t *testing.T) {
	s, _, files := sn1bTwoClasses(t)
	path := files["all"]
	os.WriteFile(path, []byte(sn1bText(t, path)+"defaults: {scalar_by_projection_year: {times: 1.1}}\n"), 0o644)
	d := allPortfoliosDoc(t, s, path)
	ie := d.Own["investment_expense"]
	if ie.Same || len(ie.ByPortfolio) != 2 || ie.ByPortfolio[0].Portfolio != "starter" || ie.ByPortfolio[1].Class != "Loans" {
		t.Errorf("own investment_expense: %+v", ie)
	}
	if sc := d.Own["defaults.scalar_by_projection_year"]; !sc.Same || sc.Value != nil || sc.ByPortfolio[0].Text != "none" {
		t.Errorf("own scalar: %+v", sc)
	}
	ext := d.OwnOn[featureExtension]
	if !ext.Same || !ext.On || len(ext.ByPortfolio) != 1 || ext.ByPortfolio[0].Text != "on" {
		t.Errorf("own_on extension: %+v", ext)
	}
	if d.Result["defaults.scalar_by_projection_year"] != "the default × 1.1" {
		t.Errorf("result %v", d.Result)
	}
}

// SN1b §3.3: the classes a stress reaches, with their type and page.
func TestAssetScope(t *testing.T) {
	s, dir, _ := sn1bTwoClasses(t)
	get := func(name string) assetScopeResp {
		rec := httptest.NewRecorder()
		q := url.Values{"path": {filepath.Join(dir, "sensitivities.yaml")}, "name": {name}}
		handle(s.assetScope)(rec, httptest.NewRequest("GET", "/api/sensitivities/asset-scope?"+q.Encode(), nil))
		var out assetScopeResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return out
	}
	for _, name := range []string{"every", "up"} {
		got := get(name)
		if len(got.Portfolios) != 1 || got.Portfolios[0].Name != "starter" || len(got.Portfolios[0].Classes) != 2 ||
			got.Portfolios[0].Classes[1] != (stressScopeClass{Name: "Loans", Type: "cml", Route: "#/asset/Loans"}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := get("variant"); len(got.Portfolios) != 0 {
		t.Errorf("a strategy variant reaches no class: %+v", got)
	}
}

// SN1b §3.5: a strategy variant and a financials override open in
// overrides mode with the base's value of every field their pages draw,
// and the file of the chain each inherited field comes from.
func TestVariantAndFinancialsBase(t *testing.T) {
	s, files := sn1bStresses(t)
	for kind, path := range map[docKind]string{docStrategy: files["strategy"], docFinancials: files["financials"]} {
		d := apiGetDoc(t, s, kind, path, "")
		sch, _ := schemaFor(kind)
		if d.ExtendsPath == "" || d.BaseValues == nil {
			t.Errorf("%s: not in overrides mode", kind)
			continue
		}
		for _, f := range sch.Fields {
			if _, ok := d.BaseValues[f.Key]; !ok {
				t.Errorf("%s: no base value for %s", kind, f.Key)
			}
		}
		set := 0
		for k, v := range d.BaseValues {
			if v != nil && d.Sources[k] == "" && !strings.Contains(k, ".") {
				t.Errorf("%s: %s has a base value and no source", kind, k)
			}
			if v != nil {
				set++
			}
		}
		if set == 0 {
			t.Errorf("%s: the base gives nothing", kind)
		}
	}
}

func sn1bText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// SN1b §2.4 on the page: an every-portfolio file's key no class of the
// selected portfolios takes is the run's error; on a portfolio with a
// class that takes it, none.
func TestAllPortfoliosKeyNoClassTakes(t *testing.T) {
	s, files := sn1bStresses(t)
	path := files["all"]
	os.WriteFile(path, []byte(sn1bText(t, path)+"prepayment: {cpr: 0.05}\n"), 0o644)
	d := allPortfoliosDoc(t, s, path)
	if !strings.Contains(strings.Join(d.Errors, "\n"), "no asset class of the selected portfolios takes prepayment (classes Bonds (bonds))") {
		t.Errorf("errors %v", d.Errors)
	}
	s, _, files = sn1bTwoClasses(t)
	path = files["all"]
	os.WriteFile(path, []byte(sn1bText(t, path)+"prepayment: {cpr: 0.05}\n"), 0o644)
	if d := allPortfoliosDoc(t, s, path); strings.Contains(strings.Join(d.Errors, "\n"), "no asset class") {
		t.Errorf("a loan class takes it: %v", d.Errors)
	}
}
