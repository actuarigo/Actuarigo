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

// overridesReq is the save the page makes of a document it opened in
// overrides mode (doc.js), with no edit.
func overridesReq(d docResp) docReq {
	return docReq{Kind: d.Kind, Path: d.Path, Values: d.Values, Extends: d.ExtendsPath, Overrides: d.Overrides, Operators: d.Operators}
}

// sn1bStresses is almModel with one of each asset stress and a financials
// override: their files by kind.
func sn1bStresses(t *testing.T) (*Server, map[string]string) {
	t.Helper()
	s, dir := almModel(t)
	for _, req := range []createSensReq{{Name: "every", AllPortfolios: true}, {Name: "up", Portfolios: []string{"starter"}}, {Name: "variant", StrategyVariant: true}, {Name: "fin", Financials: true}} {
		if out := call(t, s, "POST", "/api/sensitivities/create", req); out["ok"] != true {
			t.Fatalf("%s: %v", req.Name, out)
		}
	}
	sens := filepath.Join(dir, "sens")
	return s, map[string]string{"all": filepath.Join(sens, "all_portfolios_every.yaml"), "portfolio": filepath.Join(sens, "starter_up.yaml"),
		"strategy": filepath.Join(sens, "strategy_variant.yaml"), "financials": filepath.Join(sens, "financials_fin.yaml")}
}

// saveText saves req and returns the file's text and the save's answer.
func saveText(t *testing.T, s *Server, req docReq) (string, map[string]any) {
	t.Helper()
	out := apiSaveDoc(t, s, req)
	if out["saved"] != true {
		t.Fatalf("save of %s: %v", filepath.Base(req.Path), out)
	}
	text, _ := os.ReadFile(req.Path)
	return string(text), out
}

// SN1b §1: on a portfolio's stress, a strategy variant and a financials
// override, a value picked and left as the base's is not written (the
// answer names it), an identity operator is not written, Default writes
// the none-value, a typed value is written, and an untouched save is
// byte-identical, a key the file already holds equal to the base's
// included.
func TestAssetStressWritesOnlyWhatIsTyped(t *testing.T) {
	s, files := sn1bStresses(t)
	for _, c := range []struct{ name, kind, key, blank string }{
		{"portfolio", "portfolio_stress", "investment_expense", "investment_expense"},
		{"strategy", "strategy", "min_trade", "min_trade"},
		{"financials", "financials", "initial_surplus", "nier"}, // a blank initial surplus does not load
	} {
		t.Run(c.name, func(t *testing.T) {
			path := files[c.name]
			before, _ := os.ReadFile(path)
			d := apiGetDoc(t, s, docKind(c.kind), path, "")
			if d.ExtendsPath == "" || d.BaseValues == nil || d.BaseValues[c.key] == nil {
				t.Fatalf("not in overrides mode, or no base value for %s: extends %q base %v", c.key, d.ExtendsPath, d.BaseValues[c.key])
			}
			// Value picked, nothing typed: the base's value, not written.
			req := overridesReq(d)
			req.Overrides = append(req.Overrides, c.key)
			req.Values[c.key] = d.BaseValues[c.key]
			text, out := saveText(t, s, req)
			if text != string(before) {
				t.Errorf("the base's value was written:\n%s", text)
			}
			if dr, _ := out["dropped"].([]any); len(dr) != 1 || dr[0].(map[string]any)["key"] != c.key || dr[0].(map[string]any)["label"] == "" {
				t.Errorf("dropped %v", out["dropped"])
			}
			// An identity operator: not written (where the key takes one).
			if f := kindField(t, docKind(c.kind), c.key); f.Operator {
				req = overridesReq(d)
				req.Overrides = append(req.Overrides, c.key)
				req.Operators = map[string]fieldOp{c.key: {Op: "times", Operand: 1}}
				if text, _ := saveText(t, s, req); text != string(before) {
					t.Errorf("{times: 1} was written:\n%s", text)
				}
			}
			// Default: the none-value, written.
			req = overridesReq(d)
			req.Overrides, req.Blanked = append(req.Overrides, c.blank), []string{c.blank}
			if text, _ := saveText(t, s, req); !strings.Contains(text, "\n"+c.blank+": ~\n") {
				t.Errorf("Default did not write the none-value:\n%s", text)
			}
			os.WriteFile(path, before, 0o644)
			// A typed value: written.
			req = overridesReq(d)
			req.Overrides = append(req.Overrides, c.key)
			req.Values[c.key] = typedValue(d.BaseValues[c.key])
			text, _ = saveText(t, s, req)
			if !strings.Contains(text, "\n"+c.key+":") {
				t.Errorf("a typed value was not written:\n%s", text)
			}
			// An untouched save is byte-identical, a key the file holds
			// equal to the base's kept.
			os.WriteFile(path, before, 0o644)
			same := strings.TrimRight(string(before), "\n") + "\n" + c.key + ": " + baseText(d.BaseValues[c.key]) + "\n"
			os.WriteFile(path, []byte(same), 0o644)
			d2 := apiGetDoc(t, s, docKind(c.kind), path, "")
			if text, out := saveText(t, s, overridesReq(d2)); text != same || out["dropped"] != nil {
				t.Errorf("an untouched save of a file holding the base's value:\n%s\n%v", text, out["dropped"])
			}
			os.WriteFile(path, before, 0o644)
		})
	}
}

// SN1b §1 on an every-portfolio file: an identity operator is not
// written, a typed operator is, Default writes the none-value, and an
// untouched save is byte-identical.
func TestAllPortfoliosWritesOnlyWhatIsTyped(t *testing.T) {
	s, files := sn1bStresses(t)
	path := files["all"]
	before, _ := os.ReadFile(path)
	open := func() docReq {
		d := allPortfoliosDoc(t, s, path)
		return docReq{Kind: docPortfolioStress, Path: path, Values: d.Values, AllLines: true, Overrides: d.Overrides, Operators: d.Operators}
	}
	req := open()
	req.Overrides, req.Operators = append(req.Overrides, "defaults.rate"), map[string]fieldOp{"defaults.rate": {Op: "times", Operand: 1}}
	if text, out := saveText(t, s, req); text != string(before) || out["dropped"] == nil {
		t.Errorf("{times: 1} was written:\n%s\n%v", text, out)
	}
	req = open()
	req.Overrides, req.Operators = append(req.Overrides, "defaults.rate"), map[string]fieldOp{"defaults.rate": {Op: "times", Operand: 1.5}}
	text, _ := saveText(t, s, req)
	if !strings.Contains(text, "rate: {times: 1.5}") {
		t.Errorf("{times: 1.5} was not written:\n%s", text)
	}
	after := text
	if text, _ := saveText(t, s, open()); text != after {
		t.Errorf("an untouched save:\n%s\nwas\n%s", text, after)
	}
	req = open()
	req.Overrides, req.Blanked = append(req.Overrides, "investment_expense"), []string{"investment_expense"}
	if text, _ := saveText(t, s, req); !strings.Contains(text, "\ninvestment_expense: ~\n") {
		t.Errorf("Default did not write the none-value:\n%s", text)
	}
}

// kindField is a kind's field by key.
func kindField(t *testing.T, kind docKind, key string) assumptionField {
	t.Helper()
	sch, err := schemaFor(kind)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range sch.Fields {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("%s has no field %s", kind, key)
	return assumptionField{}
}

// typedValue is a value other than v (a number, or a varying number's one
// rule): twice it.
func typedValue(v any) any {
	switch x := v.(type) {
	case float64:
		return 2*x + 1
	case []any:
		out := make([]any, len(x))
		for i, r := range x {
			m := map[string]any{}
			for k, y := range r.(map[string]any) {
				m[k] = y
			}
			if n, ok := m["value"].(float64); ok {
				m["value"] = 2*n + 0.0001
			}
			out[i] = m
		}
		return out
	}
	return v
}

// baseText is a page value as the file writes it: a number, or a rule
// list inline.
func baseText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// allPortfoliosDoc opens an every-portfolio file as the page does.
func allPortfoliosDoc(t *testing.T, s *Server, path string) docResp {
	t.Helper()
	rec := httptest.NewRecorder()
	q := url.Values{"kind": {string(docPortfolioStress)}, "path": {path}, "all_lines": {"1"}}
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+q.Encode(), nil))
	var out docResp
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

// As on the liability side (SN1a §1.3): a stress holding a key equal to
// the base's keeps it while saved untouched, and a save that changes
// something else leaves it out and says so.
func TestAssetStressDropsOnChange(t *testing.T) {
	s, files := sn1bStresses(t)
	path := files["strategy"]
	os.WriteFile(path, []byte(strings.TrimRight(sn1bText(t, path), "\n")+"\nmin_trade: 1000\n"), 0o644)
	d := apiGetDoc(t, s, docStrategy, path, "")
	req := overridesReq(d)
	req.Overrides = append(req.Overrides, "transaction_costs_bps")
	req.Values["transaction_costs_bps"] = 7.0
	text, out := saveText(t, s, req)
	if strings.Contains(text, "min_trade") || !strings.Contains(text, "transaction_costs_bps: 7") {
		t.Errorf("the base's value kept, or the change not written:\n%s", text)
	}
	if dr, _ := out["dropped"].([]any); len(dr) != 1 || dr[0].(map[string]any)["key"] != "min_trade" {
		t.Errorf("dropped %v", out["dropped"])
	}
}

// The run's own financials file extending another is not a sensitivity's
// override: it opens with its own values, and the projection page's and
// the loans widget's save (values only, projection.js saveStatements,
// loans.js) writes only what changed, never the base's keys.
func TestRunFinancialsExtendingSavesOnlyTheChange(t *testing.T) {
	s, dir := almModel(t)
	os.WriteFile(filepath.Join(dir, "fin_base.yaml"), []byte("format_version: 2\n\nnier: 0.04\ninitial_surplus: 500000\ncompany_name: Base Co\n"), 0o644)
	path := filepath.Join(dir, "fin.yaml")
	os.WriteFile(path, []byte("format_version: 2\nextends: fin_base.yaml\n\nnier: 0.05\n"), 0o644)
	d := apiGetDoc(t, s, docFinancials, path, "")
	if d.BaseValues != nil {
		t.Errorf("the run's financials opened in overrides mode")
	}
	vals := map[string]any{}
	for k, v := range d.Values {
		vals[k] = v
	}
	vals["policy_loans"] = "asset"
	text, _ := saveText(t, s, docReq{Kind: docFinancials, Path: path, Values: vals})
	if want := "format_version: 2\nextends: fin_base.yaml\n\nnier: 0.05\npolicy_loans: asset\n"; text != want {
		t.Errorf("saved:\n%s\nwant\n%s", text, want)
	}
}

// The same file saved as the document page saves it (doc.js own(): its
// extends_path and the form's overrides, none on a file not opened in
// overrides mode): untouched, the same bytes; with a change, the change
// beside the file's own keys.
func TestRunFinancialsExtendingDocPageSave(t *testing.T) {
	s, dir := almModel(t)
	os.WriteFile(filepath.Join(dir, "fin_base.yaml"), []byte("format_version: 2\n\nnier: 0.04\ninitial_surplus: 500000\ncompany_name: Base Co\n"), 0o644)
	path := filepath.Join(dir, "fin.yaml")
	before := "format_version: 2\nextends: fin_base.yaml\n\nnier: 0.05\n"
	os.WriteFile(path, []byte(before), 0o644)
	d := apiGetDoc(t, s, docFinancials, path, "")
	page := func(overrides ...string) docReq {
		vals := map[string]any{}
		for k, v := range d.Values {
			vals[k] = v
		}
		return docReq{Kind: docFinancials, Path: path, Values: vals, Extends: d.ExtendsPath, Overrides: append([]string{}, overrides...), Operators: map[string]fieldOp{}}
	}
	if text, _ := saveText(t, s, page()); text != before {
		t.Errorf("an untouched save:\n%s\nwant\n%s", text, before)
	}
	req := page("policy_loans")
	req.Values["policy_loans"] = "asset"
	if text, _ := saveText(t, s, req); text != before+"policy_loans: asset\n" {
		t.Errorf("a change:\n%s", text)
	}
}
