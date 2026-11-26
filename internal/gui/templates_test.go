package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A template in shared/ saves only what it sets, refuses a key some
// product does not take (naming the products that take it), is listed with
// the lines that extend it and opens as a template.
func TestSharedTemplates(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	tables := filepath.Join(td, "../tables")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"),
		append([]byte("extends: shared/std.yaml\n"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(tables+"/"))...), 0o644)

	// No folder: no templates.
	rec := httptest.NewRecorder()
	handle(s.getTemplates)(rec, httptest.NewRequest("GET", "/api/templates", nil))
	if !strings.Contains(rec.Body.String(), `"templates":[]`) {
		t.Fatalf("before any template: %s", rec.Body.String())
	}

	path := filepath.Join(dir, "shared", "std.yaml")
	table := filepath.Join(tables, "USA_Mortality", "2015_preneed_basic_alb.csv")
	values := map[string]any{"basis_name": "std", "mortality.table": []any{map[string]any{"when": map[string]any{}, "value": table}}}
	if out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Values: values, Overrides: []string{"basis_name", "mortality.table"}, Template: true}); out["saved"] != true || out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	text, _ := os.ReadFile(path)
	if strings.Contains(string(text), "extends") || !strings.Contains(string(text), "basis_name: std") || !strings.Contains(string(text), "2015_preneed_basic_alb.csv") || strings.Contains(string(text), "lapse") {
		t.Fatalf("saved:\n%s", text)
	}

	// A key only some products take is refused, and the file is unchanged.
	values["account_value.premium_type"] = "single"
	out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Values: values, Overrides: []string{"basis_name", "mortality.table", "account_value.premium_type"}, Template: true})
	if out["saved"] != false || !strings.Contains(strings.Join(errorsOf(out), "\n"), "Premium type is FDA's; set it in the product, not the template") || !messageNames(out, "account_value.premium_type") {
		t.Fatalf("not refused: %v", out)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, text) {
		t.Errorf("the refused save changed the file:\n%s", after)
	}

	rec = httptest.NewRecorder()
	handle(s.getTemplates)(rec, httptest.NewRequest("GET", "/api/templates", nil))
	var list struct{ Templates []templateInfo }
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Templates) != 1 {
		t.Fatalf("templates: %s", rec.Body.String())
	}
	if tp := list.Templates[0]; tp.Name != "std" || tp.BasisName != "std" || !slices.Equal(tp.Keys, []string{"mortality.table"}) || !slices.Equal(tp.UsedBy, []string{"preneed"}) || tp.Error != "" {
		t.Errorf("template: %+v", tp)
	}

	rec = httptest.NewRecorder()
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?template=1&path="+path, nil))
	var d docResp
	json.Unmarshal(rec.Body.Bytes(), &d)
	if !d.Template || !slices.Contains(d.Overrides, "mortality.table") || !slices.Equal(d.ExtendedBy, []string{"preneed"}) || len(d.Errors) != 0 ||
		d.Values["lapse.scalar"] != nil || !slices.Contains(d.TemplateKeys, "mortality.table") || slices.Contains(d.TemplateKeys, "account_value.premium_type") {
		t.Fatalf("opened: %+v", d)
	}

	// The line's file, based on the template, says so.
	rec = httptest.NewRecorder()
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?kind=liability&product=preneed&path="+filepath.Join(dir, "liability_assumptions.yaml"), nil))
	d = docResp{}
	json.Unmarshal(rec.Body.Bytes(), &d)
	if !d.BaseTemplate {
		t.Errorf("the line's file: base %q, base_template false", d.ExtendsPath)
	}
}

// errorsOf are a save's errors.
func errorsOf(out map[string]any) []string {
	var errs []string
	l, _ := out["errors"].([]any)
	for _, e := range l {
		errs = append(errs, e.(string))
	}
	return errs
}
