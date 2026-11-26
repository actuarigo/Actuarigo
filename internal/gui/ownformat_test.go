package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// SPEC_E2a: a new product gets no file format of another product's; a
// duplicate reads a copy of its source's format; an attach on a product
// with a crediting block reads the guaranteed minimum from a column whose
// header names it; the summary of a line with no file says so.

// New product writes no inforce_layout, though another line of the same
// product has one.
func TestCreateWritesNoFormat(t *testing.T) {
	s, model := removeModel(t, nil)
	if r := changeProd(t, s, productsReq{Action: "create", Name: "c2", Product: "term", Start: "blank"}); r["ok"] != true {
		t.Fatalf("create: %v", r)
	}
	lines, err := projectionLines(filepath.Join(model, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == "c2" })
	if i < 0 {
		t.Fatal("no line c2")
	}
	if l := lines[i]; l.InforceLayout != "" || l.Inforce != "" {
		t.Errorf("the new line reads %q through %q", l.Inforce, l.InforceLayout)
	}
}

// Duplicate, for every how, points the copy at its own copy of the
// source's format under the attach naming rule (inforce/<name>_format.yaml,
// _2 when taken), named for the copy; the in-force file stays the
// source's; the source's format is unchanged.
func TestDuplicateCopiesFormat(t *testing.T) {
	s, model := removeModel(t, map[string]string{"inforce/d_extend_format.yaml": "name: taken\n"})
	proj := filepath.Join(model, "projection.yaml")
	used := filepath.Join(model, "inforce", "used.yaml")
	before := read(t, used)
	// extend over another line's file: a draft (c's own would have to load).
	for _, c := range []struct{ how, base, name, want string }{
		{"copy", "", "d_copy", "inforce/d_copy_format.yaml"},
		{"share", "", "d_share", "inforce/d_share_format.yaml"},
		{"extend", "a", "d_extend", "inforce/d_extend_format_2.yaml"},
	} {
		if r := changeProd(t, s, productsReq{Action: "duplicate", From: "c", Name: c.name, How: c.how, Base: c.base}); r["ok"] != true {
			t.Fatalf("%s: %v", c.how, r)
		}
		lines, err := projectionLines(proj)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == c.name })
		if i < 0 {
			t.Fatalf("%s: no line", c.how)
		}
		if l := lines[i]; l.InforceLayout != c.want || l.Inforce != "c.csv" {
			t.Errorf("%s: reads %q through %q, want c.csv through %q", c.how, l.Inforce, l.InforceLayout, c.want)
		}
		if got := read(t, filepath.Join(model, c.want)); !strings.Contains(got, "name: "+c.name+" in-force file") {
			t.Errorf("%s: the copy is %q", c.how, got)
		}
	}
	if read(t, used) != before {
		t.Error("the source's format changed")
	}
}

// floorModel is a model of one line of product with a small in-force
// file whose last columns are CUR_RATE and header.
func floorModel(t *testing.T, product, header string) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	csv := "id,sex,issue_age,issue_date,policy_count,account_value,CUR_RATE," + header + ",NOTES\n" +
		"P1,F,60,2020-01-15,1,10000,0.04,0.01,a\nP2,M,65,2019-06-30,1,20000,0.035,,b\n"
	if err := os.WriteFile(filepath.Join(dir, "inforce", "p.csv"), []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: p\n    product: " + product + "\n    inforce: inforce/p.csv\n    assumptions: x.yaml\n"
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, dir
}

var floorInputs = []string{"id", "sex", "issue_age", "issue_date", "policy_count", "account_value", "credited_rate"}

// On FDA, UL and ISWL, each guaranteed minimum header is declared as the
// number attribute guaranteed_min_rate, named in the response and no
// longer unused; the format loads. Other products leave it unused.
func TestAttachMatchesFloor(t *testing.T) {
	for _, product := range []string{projection.ProductFDA, projection.ProductUL, projection.ProductISWL} {
		for _, header := range []string{"GUAR_RATE", "GUARANTEED_RATE", "GUAR_MIN_RATE", "MIN_GUAR_RATE", "GMIR", "min_rate", "MINIMUM_RATE", "Guaranteed Minimum Rate"} {
			s, dir := floorModel(t, product, header)
			out, code, body := postAttach(t, s, attachReq{Line: "p", Inforce: filepath.Join(dir, "inforce", "p.csv"), Fields: floorInputs})
			if code != 200 {
				t.Fatalf("%s %s: %d %s", product, header, code, body)
			}
			if out.FloorAttribute != floorAttribute || out.FloorColumn != header || out.FloorKey == "" || out.FloorKey != creditingKey(product) {
				t.Errorf("%s %s: floor %q from %q at %q", product, header, out.FloorAttribute, out.FloorColumn, out.FloorKey)
			}
			if !slices.Equal(out.Unused, []string{"NOTES"}) {
				t.Errorf("%s %s: unused %v", product, header, out.Unused)
			}
			if got := out.Matched["credited_rate"]; !slices.Equal(got, []string{"CUR_RATE"}) {
				t.Errorf("%s %s: current rate from %v", product, header, got)
			}
			lay, err := projection.LoadInforceLayout(out.Layout)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(lay.NumberAttributes(), floorAttribute) {
				t.Errorf("%s %s: number attributes %v", product, header, lay.NumberAttributes())
			}
		}
	}
	for _, product := range []string{projection.ProductFIA, projection.ProductTerm} {
		s, dir := floorModel(t, product, "GUAR_RATE")
		out, code, body := postAttach(t, s, attachReq{Line: "p", Inforce: filepath.Join(dir, "inforce", "p.csv"), Fields: floorInputs[:5]})
		if code != 200 {
			t.Fatalf("%s: %d %s", product, code, body)
		}
		if out.FloorAttribute != "" || !slices.Contains(out.Unused, "GUAR_RATE") {
			t.Errorf("%s: floor %q, unused %v", product, out.FloorAttribute, out.Unused)
		}
	}
}

// The page's note names the column the attribute reads: its name is the
// server's.
func TestFloorAttributeInPage(t *testing.T) {
	raw, err := webFS.ReadFile("web/pages/policies.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `const FLOOR_ATTRIBUTE = "`+floorAttribute+`";`) {
		t.Errorf("policies.js's FLOOR_ATTRIBUTE is not %q", floorAttribute)
	}
}

// A line with no in-force file is summarised as such (no_file), a
// new-sales line is not: it never gets one.
func TestSummaryNoFile(t *testing.T) {
	dir := t.TempDir()
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: p\n    product: ul\n    assumptions: x.yaml\n" +
		"  - name: n\n    product: ul\n    new_business: plan.yaml\n    assumptions: x.yaml\n"
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	for line, want := range map[string]bool{"p": true, "n": false} {
		sum, err := s.summaryFor("", "", line)
		if err != nil {
			t.Fatal(err)
		}
		if sum.Error == "" || sum.NoFile != want {
			t.Errorf("%s: error %q, no_file %v", line, sum.Error, sum.NoFile)
		}
	}
}
