package gui

import (
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// mortalityFiles writes a select table by sex, an ultimate table and a
// scale in a folder.
func mortalityFiles(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var sel strings.Builder
	sel.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nsex,issue_age,policy_year,rate\n")
	for _, s := range []string{"M", "F"} {
		for a := 30; a <= 32; a++ {
			key := s + "," + strconv.Itoa(a)
			sel.WriteString(key + ",1,0.001\n" + key + ",2,0.002\n" + key + ",3,0.003\n")
		}
	}
	files := map[string]string{
		"sel.csv":     sel.String(),
		"ult.csv":     "attained_age,rate\n0,0.01\n1,0.02\n2,1\n",
		"scale.csv":   "attained_age,calendar_year,rate\n60,2020,0.01\n60,2021,0.01\n61,2020,0.01\n61,2021,0.01\n",
		"invalid.csv": "attained_age,calendar_year,rate\n60,2020,1.01\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// GET /api/table/describe reads a table through the engine's reader.
func TestTableDescribe(t *testing.T) {
	dir := mortalityFiles(t)
	s := &Server{}
	for name, want := range map[string]string{
		"sel.csv": "Select and ultimate, 2-year select period, by sex. Issue ages 30 to 32, rates to age 34. Each policy reads its own sex.",
		"ult.csv": "Ultimate only. Ages 0 to 2. One set of rates for every policy.",
	} {
		r := httptest.NewRequest("GET", "/api/table/describe?path="+filepath.Join(dir, name), nil)
		got, err := s.tableDescribe(r)
		if err != nil || got.(tableDescribed).Text != want {
			t.Errorf("%s: %+v %v, want %q", name, got, err, want)
		}
	}
	r := httptest.NewRequest("GET", "/api/table/describe?path="+filepath.Join(dir, "invalid.csv"), nil)
	if got, _ := s.tableDescribe(r); got.(tableDescribed).Error == "" {
		t.Errorf("table with an invalid rate: %+v", got)
	}
}

// The Mortality block's read-back, built through the loader.
func TestDescribeMortality(t *testing.T) {
	dir := mortalityFiles(t)
	imp := func(m map[string]any) []any { return rules(m) }
	value := func(table string, scalar, additive any, improvement any) map[string]any {
		return map[string]any{"mortality.table": rules(table), "mortality.scalar": rules(scalar), "mortality.additive": rules(additive),
			"mortality.improvement": improvement, "valuation_year": 2026.0}
	}
	off := imp(map[string]any{"rate": 0.0, "type": "generational", "base_year": 2015.0})
	flat := imp(map[string]any{"rate": 0.01, "type": "generational", "base_year": 2017.0, "years": 20.0})
	for _, c := range []struct {
		name  string
		value map[string]any
		want  string
	}{
		{"spec's example", value("sel.csv", 1.0, 0.0, flat),
			"Deaths follow sel.csv, each policy by its own sex, improving 1% per year from 2017 for 20 years from the valuation date, with no scale or addition."},
		{"off", value("ult.csv", 1.0, nil, off), "Deaths follow ult.csv, with no improvement, scale or addition."},
		{"absent", value("ult.csv", 1.1, 0.0005, nil), "Deaths follow ult.csv, with no improvement, scaled × 1.1, plus 0.5 per 1,000 per year."},
		{"scale, frozen", value("ult.csv", 1.0, 0.0005, imp(map[string]any{"scale": "scale.csv", "type": "static", "base_year": 2020.0, "last_year": 2030.0})),
			"Deaths follow ult.csv, improving by scale.csv's rates by attained age from 2020 to 2030, frozen at the valuation year, plus 0.5 per 1,000 per year."},
		// No table, or the no-mortality table: no deaths (SPEC_E1b).
		{"blank", map[string]any{"mortality.table": nil, "mortality.scalar": rules(1.0)}, "No deaths are projected."},
		{"blank rule", value("", 1.0, 0.0, off), "No deaths are projected."},
		{"no_mortality.csv", value("../tables/no_mortality.csv", 1.0, 0.0, off), "No deaths are projected."},
	} {
		d, err := describeValue(describeRequest{Product: "term", Key: "mortality", Value: c.value, Path: filepath.Join(dir, "basis.yaml")})
		if err != nil || len(d.Errors) > 0 || d.Text != c.want {
			t.Errorf("%s: %q %+v %v\nwant %q", c.name, d.Text, d.Errors, err, c.want)
		}
	}
	// The worked example's factor, through the loader: 2030 is 13 years
	// after 2017, inside the 20 years from 2026.
	d, _ := describeValue(describeRequest{Product: "term", Key: "mortality", Value: value("sel.csv", 1.0, 0.0, flat), Path: filepath.Join(dir, "basis.yaml")})
	if f, err := strconv.ParseFloat(d.Parts[partFactor], 64); err != nil || math.Abs(f-math.Pow(0.99, 13)) > 1e-9 {
		t.Errorf("improvement factor %q, want 0.99^13", d.Parts[partFactor])
	}
	// Loader errors on the field they are about.
	both := imp(map[string]any{"rate": 0.01, "type": "generational", "base_year": 2017.0, "years": 20.0, "last_year": 2040.0})
	d, _ = describeValue(describeRequest{Product: "term", Key: "mortality", Value: value("missing.csv", 1.0, 0.0, both), Path: filepath.Join(dir, "basis.yaml")})
	keys := map[string]string{}
	for _, e := range d.Errors {
		keys[e.Key] += e.Message
	}
	if d.Text != "" || !strings.Contains(keys["mortality.improvement"], "give years or last_year, not both") || keys["mortality.table"] == "" {
		t.Errorf("errors: %+v", d)
	}
}

// The improvement's years is written after the other keys, and read back.
func TestEmitImprovementYears(t *testing.T) {
	text, err := emitValue(kindVImprove, map[string]any{"rate": 0.01, "type": "static", "base_year": 2017.0, "years": 10.0}, "")
	if err != nil || text != "{rate: 0.01, type: static, base_year: 2017, years: 10}" {
		t.Fatalf("%q %v", text, err)
	}
	mi, _, err := assumptions.ReadImprovement([]byte(text), "x.yaml")
	if err != nil || mi.Years != 10 {
		t.Errorf("%+v %v", mi, err)
	}
}
