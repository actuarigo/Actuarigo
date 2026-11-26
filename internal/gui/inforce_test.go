package gui

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// csvTotals sums a standard model point CSV directly, without the reader:
// policies, face × count and modal premium × payments a year × count.
func csvTotals(t *testing.T, path string) map[string]float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	ppy := map[string]float64{"single": 1, "annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}
	out := map[string]float64{}
	for _, r := range rows[1:] {
		num := func(k string) float64 {
			x, err := strconv.ParseFloat(r[col[k]], 64)
			if err != nil {
				t.Fatalf("%s %q: %v", k, r[col[k]], err)
			}
			return x
		}
		n := num("policy_count")
		out["policies"] += n
		out["face"] += num("face") * n
		out["annual_premium"] += num("modal_premium") * ppy[r[col["premium_mode"]]] * n
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

// The summary's totals are the file's, as read: a layout with scale: 1000
// on face gives a face total 1000 times as large; a total whose field the
// layout does not map is left out.
func TestInforceSummaryTotals(t *testing.T) {
	td := copyTree(t)
	inforce := filepath.Join(td, "modelpoints_term.csv")
	layout := filepath.Join(td, "inforce", "actuarigo_standard.yaml")
	want := csvTotals(t, inforce)
	s := summarize((&Server{}).files(), inforce, layout, "")
	if s.Error != "" || s.Rejected != 0 {
		t.Fatalf("%+v", s)
	}
	for k, w := range want {
		if got, ok := s.Totals[k]; !ok || !near(got, w) {
			t.Errorf("%s: %v, want %v", k, got, w)
		}
	}
	if _, ok := s.Totals["account_value"]; ok {
		t.Errorf("account_value total for a layout that does not map it: %v", s.Totals)
	}
	if s.IssueAge == nil || s.IssueAge[0] > s.IssueAge[1] {
		t.Errorf("issue age range: %v", s.IssueAge)
	}

	raw, _ := os.ReadFile(layout)
	scaled := strings.Replace(string(raw), "face:          {column: face}", "face:          {column: face, scale: 1000}", 1)
	if scaled == string(raw) {
		t.Fatal("the standard layout's face line moved; update the test")
	}
	layout1000 := filepath.Join(td, "inforce", "scaled_face.yaml")
	os.WriteFile(layout1000, []byte(scaled), 0o644)
	s = summarize((&Server{}).files(), inforce, layout1000, "")
	if s.Error != "" {
		t.Fatal(s.Error)
	}
	if !near(s.Totals["face"], 1000*want["face"]) || !near(s.Totals["policies"], want["policies"]) {
		t.Errorf("scaled: face %v (want %v), policies %v", s.Totals["face"], 1000*want["face"], s.Totals["policies"])
	}
}

// A file with rejected rows says the first reason.
func TestInforceSummaryFirstReject(t *testing.T) {
	td := copyTree(t)
	s := summarize((&Server{}).files(), filepath.Join(td, "modelpoints_bad_rows.csv"), filepath.Join(td, "inforce", "actuarigo_standard.yaml"), "")
	if s.Rejected == 0 || !strings.HasPrefix(s.FirstReject, "line ") {
		t.Errorf("rejected %d, first %q", s.Rejected, s.FirstReject)
	}
}

// /api/layouts lists every layout in the inforce/ folder, each loaded by
// the engine's loader and described in plain words.
func TestDescribeLayouts(t *testing.T) {
	td := copyTree(t)
	lines := []lineForm{{Name: "term", InforceLayout: "inforce/actuarigo_standard.yaml"}, {Name: "spia", InforceLayout: "inforce/actuarigo_spia.yaml"}}
	got := describeLayouts(nil, td, lines)
	inFolder, _ := filepath.Glob(filepath.Join(td, "inforce", "*.yaml"))
	if len(got) != len(inFolder) {
		t.Errorf("%d layouts, want %d", len(got), len(inFolder))
	}
	by := map[string]layoutInfo{}
	for _, l := range got {
		if l.Error != "" {
			t.Errorf("%s: %s", filepath.Base(l.Path), l.Error)
		}
		by[filepath.Base(l.Path)] = l
	}
	field := func(l layoutInfo, name string) layoutField {
		for _, f := range l.Fields {
			if f.Field == name {
				return f
			}
		}
		t.Fatalf("%s: no %s", l.Name, name)
		return layoutField{}
	}
	std := by["actuarigo_standard.yaml"]
	if f := field(std, "face"); f.Source != `column "face"` || len(f.Extras) != 0 {
		t.Errorf("standard face: %+v", f)
	}
	if strings.Join(std.Lines, ",") != "term" || len(by["actuarigo_fda.yaml"].Lines) != 0 {
		t.Errorf("lines: standard %v, fda %v", std.Lines, by["actuarigo_fda.yaml"].Lines)
	}
	if std.FileType != "delimited" || std.Delimiter != "comma" || !std.Header {
		t.Errorf("standard file: %+v", std)
	}
	missing := map[string]string{}
	for _, m := range std.Missing {
		missing[m.Field] = m.Default
		if m.Field == "id" || m.Field == "face" {
			t.Errorf("a required field listed as missing: %s", m.Field)
		}
	}
	// rop is not mapped: preneed and whole life take their death benefit
	// limit from the inputs (SPEC_L2), so the standard layout leaves it to
	// its default.
	if missing["account_value"] != "0, or the sum of the strategy values" || missing["rop"] != "N" || missing["face_growth"] != "" {
		t.Errorf("missing defaults: account_value %q, rop %q, face_growth (mapped) %q", missing["account_value"], missing["rop"], missing["face_growth"])
	}
	fw := by["admin_fixed_width_example.yaml"]
	if fw.FileType != "fixed_width" {
		t.Errorf("fixed width: %+v", fw.FileType)
	}
	if f := field(fw, "sex"); f.Source != "characters 24–25" || strings.Join(f.Extras, ";") != "codes: 1 = male, 2 = female" {
		t.Errorf("fixed width sex: %+v", f)
	}
	if f := field(fw, "face"); strings.Join(f.Extras, ";") != "× 0.01" {
		t.Errorf("fixed width face: %+v", f)
	}

	// A line naming a layout outside the folder adds it; one that does not
	// load is listed with its error.
	bad := filepath.Join(td, "bad_layout.yaml")
	os.WriteFile(bad, []byte("name: broken\nfile: {type: delimited, header: true}\nfields: {id: {column: id}, colour: {column: c}}\n"), 0o644)
	got = describeLayouts(nil, td, append(lines, lineForm{Name: "x", InforceLayout: "bad_layout.yaml"}))
	last := got[len(got)-1]
	if last.Path != bad || last.Error == "" || strings.Join(last.Lines, ",") != "x" {
		t.Errorf("outside layout: %+v", last)
	}
}

// The summary reads the layout's declared attributes into Dims, lists them
// in AttrNames, and names the built-in conditions the layout does not map.
func TestInforceSummaryAttributes(t *testing.T) {
	s := summarize((&Server{}).files(), "../../testdata/inforce/sunset_preneed.txt", "../../testdata/inforce/sunset_preneed.yaml", "")
	if s.Error != "" {
		t.Fatal(s.Error)
	}
	if strings.Join(s.AttrNames, ",") != "assign,channel,graded_schedule,rop_flag,state" {
		t.Errorf("attr names %v", s.AttrNames)
	}
	if d := s.Dims["channel"]; d == nil || strings.Join(d.Values, ",") != "DIRECT,FH" || d.Count != 2 {
		t.Errorf("channel %+v", d)
	}
	if d := s.Dims["state"]; d == nil || d.Count < 2 || !slices.Contains(d.Values, "NM") || !slices.Contains(d.Values, "CA") {
		t.Errorf("state %+v", d)
	}
	for _, u := range []string{"uw_class", "smoker", "cohort"} {
		if !slices.Contains(s.Unmapped, u) {
			t.Errorf("unmapped %v lacks %s", s.Unmapped, u)
		}
	}
	if slices.Contains(s.Unmapped, "sex") || slices.Contains(s.Unmapped, "plan") {
		t.Errorf("unmapped %v", s.Unmapped)
	}
}

// An FDA layout that maps no count, mode or paying period: read for its
// product (the line's, or the first line using the layout) the summary
// rejects no row; read with no product, every row (no product defaults).
func TestSummaryProductDefaults(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	raw, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(l, "  policy_count:") && !strings.HasPrefix(l, "  premium_mode:") && !strings.HasPrefix(l, "  pay_years:") {
			keep = append(keep, l)
		}
	}
	layout := filepath.Join(t.TempDir(), "fda_extract.yaml")
	if err := os.WriteFile(layout, []byte(strings.Join(keep, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	inforce := filepath.Join(td, "modelpoints_fda.csv")
	if s := summarize((&Server{}).files(), inforce, layout, "fda"); s.Error != "" || s.Rejected != 0 || s.Records == 0 {
		t.Errorf("fda: %+v", s)
	}
	if s := summarize((&Server{}).files(), inforce, layout, ""); s.Rejected == 0 || s.Records != 0 {
		t.Errorf("no product: %d records, %d rejected", s.Records, s.Rejected)
	}
	proj := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nlines_of_business:\n  - name: a\n    product: fda\n    inforce: "+inforce+"\n    inforce_layout: "+layout+"\n    assumptions: x.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := layoutProduct(nil, proj, layout); p != "fda" {
		t.Errorf("layoutProduct %q", p)
	}
}
