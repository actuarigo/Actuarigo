package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filesOutside lists the files under root that are not under keep, sorted
// by the walk: what an action wrote outside the folder it promised.
func filesOutside(t *testing.T, root string, before map[string]string, keep string) []string {
	t.Helper()
	var out []string
	for p := range snapshot(t, root) {
		if _, had := before[p]; !had && !inside(keep, p) {
			out = append(out, p)
		}
	}
	return out
}

// A saved sensitivity list can carry a product or portfolio name that is
// not a plain name. Duplicating that sensitivity must not derive a copy
// outside the list's sens/ folder from it (group 169, gui-jobs-04): it is
// refused, and nothing is written.
func TestDuplicateSensitivityConfinesModelNames(t *testing.T) {
	for _, c := range []struct{ what, list string }{
		{"product", "format_version: 2\nsensitivities:\n  - name: source\n    lines: {\"../../escaped\": a.yaml}\n"},
		{"portfolio", "format_version: 2\nsensitivities:\n  - name: source\n    portfolios: {\"../../escaped\": a.yaml}\n"},
	} {
		t.Run(c.what, func(t *testing.T) {
			s, dir := newModel(t)
			for name, text := range map[string]string{"a.yaml": "format_version: 2\n", "sensitivities.yaml": c.list} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			root := filepath.Dir(dir)
			before := snapshot(t, root)
			path := filepath.Join(dir, "sensitivities.yaml")
			out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: path, Name: "copy", From: "source"})
			if out["ok"] != false {
				t.Errorf("duplicate over a %s name that leaves sens/: %v, want a refusal", c.what, out)
			}
			if got := filesOutside(t, root, before, filepath.Join(dir, "sens")); len(got) > 0 {
				t.Errorf("written outside sens/: %v", got)
			}
			if got := read(t, path); got != c.list {
				t.Errorf("the list changed:\n%s", got)
			}
		})
	}
}

// Attaching an in-force file to a product whose saved name is not a plain
// name must not write its format outside the model's inforce/ folder
// (group 169): it is refused.
func TestAttachConfinesModelNames(t *testing.T) {
	s, dir := attachModel(t)
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: ../../escaped\n    product: fia\n    inforce: inforce/fia.csv\n    assumptions: x.yaml\n"
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(dir)
	before := snapshot(t, root)
	out, code, _ := postAttach(t, s, attachReq{Line: "../../escaped", Inforce: filepath.Join(dir, "inforce", "fia.csv"), Fields: fiaInputs, Strategies: []string{"FIXED", "SP500_CAP"}})
	if code == 200 {
		t.Errorf("attach for a product name that leaves inforce/ was accepted: its format at %s", out.Layout)
	}
	if got := filesOutside(t, root, before, filepath.Join(dir, "inforce")); len(got) > 0 {
		t.Errorf("written outside inforce/: %v", got)
	}
}

// Declaring an attribute with a private copy of the format (group 170,
// gui-layout-04): a product name that is not a plain name is refused before
// the copy is written, and so is a product the model does not have; the
// model and its folder are left as they were.
func TestDeclareAttributeCopyConfined(t *testing.T) {
	for _, c := range []struct{ what, line string }{
		{"a name leaving inforce/", "../../escaped"},
		{"a product the model does not have", "nobody"},
	} {
		t.Run(c.what, func(t *testing.T) {
			s, layout, _ := countsModel(t)
			dir := filepath.Dir(layout)
			proj := filepath.Join(dir, "projection.yaml")
			if c.line != "nobody" {
				raw := strings.Replace(read(t, proj), "{name: b,", "{name: "+c.line+",", 1)
				if err := os.WriteFile(proj, []byte(raw), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			root := filepath.Dir(dir)
			before := snapshot(t, root)
			body, _ := json.Marshal(declareAttrReq{Layout: layout, Column: "STATE", Name: "state", Line: c.line, Kind: "text", Copy: true})
			rec := httptest.NewRecorder()
			handle(s.declareAttribute)(rec, httptest.NewRequest("POST", "/api/layouts/attribute", bytes.NewReader(body)))
			if rec.Code == 200 {
				t.Errorf("private copy for %s was accepted", c.what)
			}
			after := snapshot(t, root)
			for p, text := range after {
				if was, ok := before[p]; !ok || was != text {
					t.Errorf("%s written or changed", p)
				}
			}
		})
	}
}
