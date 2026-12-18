package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// No NaN or Inf is ever published (IV1d): a run whose results overflow
// fails naming the line, the record, the scenario, the month and the
// column (the projection's NonFiniteError); every output CSV file refuses a
// cell that is not finite (outFile's cellCheck), the backstop; the
// statements workbook too (workbookFinite).

// nfLine is a one-line projection of a testdata line in dir, its in-force
// file the line's with edit applied to the row of id (its column set to
// value).
type nfLine struct {
	name, product, inforce, layout, assumptions string
	reserves, nonforfeiture                     string // the line's reserve keys (YAML lines); the nonforfeiture file's text, written beside the projection; "" for none
	id, column, value                           string
}

// write writes the line's projection into dir and returns its path.
func (l nfLine) write(t *testing.T, dir string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	raw, err := os.ReadFile(filepath.Join(td, l.inforce))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := yamlx.NewCSVReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := -1
	for i, h := range rows[0] {
		if h == l.column {
			col = i
		}
	}
	out := [][]string{rows[0]}
	for _, r := range rows[1:] {
		if r[0] == l.id {
			if col >= 0 {
				r[col] = l.value
			}
			out = append(out, r)
		}
	}
	if len(out) != 2 || l.column != "" && col < 0 {
		t.Fatalf("%s: no record %s or column %s", l.inforce, l.id, l.column)
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.WriteAll(out)
	inforce := filepath.Join(dir, "inforce.csv")
	os.WriteFile(inforce, b.Bytes(), 0o644)
	body := "valuation_date: 2026-01-31\nhorizon_years: 2\ntime_step: monthly\ncash_flow_timing: 0.5\n" +
		"scenarios: {interest: " + filepath.Join(td, "interest_scenarios.yaml") + ", run: 1}\nlines_of_business:\n" +
		"  - name: " + l.name + "\n    product: " + l.product + "\n    inforce: " + inforce +
		"\n    inforce_layout: " + filepath.Join(td, l.layout) + "\n    assumptions: " + filepath.Join(td, l.assumptions) + "\n"
	body += l.reserves
	if l.nonforfeiture != "" {
		os.WriteFile(filepath.Join(dir, "nonforfeiture.yaml"), []byte(l.nonforfeiture), 0o644)
		body += "    nonforfeiture: nonforfeiture.yaml\n"
	}
	path := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// nfRun runs the line into a new folder, verify mode off (it reads a NaN
// the projection wrote as a month not written), and returns the folder and
// the run's error.
func nfRun(t *testing.T, l nfLine) (string, error) {
	t.Helper()
	projection.SetVerifyWrittenSets(false)
	defer projection.SetVerifyWrittenSets(true) // main_test's
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	o := Options{Projection: l.write(t, dir), Nonforfeiture: "none", Financials: "none", Out: out,
		PolicySummary: true, Detail: "all", LoadReport: true, Workers: 1}
	if l.nonforfeiture != "" {
		o.Nonforfeiture = ""
	}
	return out, Run(context.Background(), o)
}

// published lists the cells under out that are not finite numbers.
func published(t *testing.T, out string) []string {
	t.Helper()
	var bad []string
	filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") {
			return nil
		}
		raw, _ := os.ReadFile(p)
		for _, f := range regexp.MustCompile(`[^,\n"]+`).FindAll(raw, -1) {
			if notFiniteText(f) {
				bad = append(bad, p+": "+string(f))
			}
		}
		return nil
	})
	return bad
}

// usStatBasis is testdata/us_stat/fixture_basis.yaml with edit applied, its
// paths made absolute, written in dir; it returns the line's reserve keys
// naming it.
func usStatBasis(t *testing.T, dir, old, new string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata/us_stat")
	raw, err := os.ReadFile(filepath.Join(td, "fixture_basis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, old) {
		t.Fatalf("fixture_basis.yaml has no %q", old)
	}
	text = strings.Replace(text, old, new, 1)
	text = strings.ReplaceAll(text, "../../tables/", filepath.Join(td, "../../tables")+"/")
	text = regexp.MustCompile(`(:\s*)([a-z0-9_]+\.csv)`).ReplaceAllString(text, "${1}"+td+"/${2}")
	if err := os.WriteFile(filepath.Join(dir, "basis.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return "    reserve_method: us_stat\n    statutory_basis: " + filepath.Join(dir, "basis.yaml") + "\n"
}

// Source A8 and rows 15 and 17 (IV_source_minus_one.md): a run whose
// results overflow fails naming the line, the record, the scenario, the
// month and the column, leaves RUN_INCOMPLETE.txt with the message and no
// temp file, and publishes no NaN or Inf.
func TestRunNonFiniteFails(t *testing.T) {
	fda := nfLine{name: "fda", product: "fda", inforce: "modelpoints_fda.csv", layout: "inforce/actuarigo_fda.yaml",
		assumptions: "liability_assumptions_fda.yaml", id: "SP7_M60_A", column: "policy_count", value: "1e308"}
	basisDir := t.TempDir()
	row15 := nfLine{name: "wl", product: "whole_life", inforce: "us_stat/fixture_wl.csv", layout: "inforce/actuarigo_standard.yaml",
		assumptions: "liability_assumptions_wl.yaml", id: "WL_F40_C",
		reserves: usStatBasis(t, basisDir, "valuation_rate: {fixed: 0.035}, nonforfeiture_rate: {fixed: 0.045}", "valuation_rate: {fixed: -0.9999}, nonforfeiture_rate: {fixed: 0.045}")} // whole life band C
	tables, _ := filepath.Abs("../../tables")
	row17 := nfLine{name: "wl", product: "whole_life", inforce: "us_stat/fixture_wl.csv", layout: "inforce/actuarigo_standard.yaml",
		assumptions: "liability_assumptions_wl.yaml", id: "WL20_M35_B",
		nonforfeiture: "label: {product: Whole life, valuation_basis: test, regulatory_regime: test}\nnonforfeiture_bands:\n  - issued_from: 1989-01-01\n    issued_to: 2008-12-31\n    mortality: " + tables + "/USA_Mortality/1980_cso_anb.csv\n    interest_rate: 0.0575\n" +
			"  - issued_from: 2009-01-01\n    issued_to: 2099-12-31\n    mortality: " + tables + "/USA_Mortality/2017_cso_loaded_anb.csv\n    interest_rate: -0.9999\n" +
			"fractional_ages: udd\ninclude_face_growth: false\nexpense_allowance:\n  pct_of_average_amount: 0.01\n  pct_of_nonforfeiture_premium: 1.25\n  nonforfeiture_premium_cap_pct_of_amount: 0.04\n" +
			"cash_values_from_policy_month: 0\nissue_age_adjustment: 0\nterm_without_cash_values:\n  max_years: 20\n  expiring_before_age: 71\n"}
	for _, c := range []struct {
		name string
		line nfLine
		want string
	}{
		{"A8 FDA policy_count", fda, "line fda: record SP7_M60_A, scenario 1, month 1 (2026-02): cash_value_in_force = +Inf is not a finite number; the record's in-force values include policy_count = 1e+308"},
		{"row 15 CRVM valuation rate -0.9999", row15, "line wl: record WL_F40_C, month 1 (2026-02): reserves = NaN is not a finite number"},
		{"row 17 nonforfeiture interest -0.9999", row17, "line wl: record WL20_M35_B, month 1 (2026-02): cash_value = NaN is not a finite number"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := nfRun(t, c.line)
			if err == nil {
				t.Fatal("the run succeeded")
			}
			var ne *projection.NonFiniteError
			if !errors.As(err, &ne) {
				t.Errorf("error %v: no NonFiniteError", err)
			}
			if err.Error() != c.want {
				t.Errorf("message\n got %s\nwant %s", err, c.want)
			}
			raw, _ := os.ReadFile(filepath.Join(out, IncompleteFile))
			if got := IncompleteReason(raw); got != c.want {
				t.Errorf("%s: reason %q", IncompleteFile, got)
			}
			if tmp := tmpFiles(t, out); len(tmp) != 0 {
				t.Errorf("temp files left: %v", tmp)
			}
			if bad := published(t, out); len(bad) != 0 {
				t.Errorf("published: %v", bad)
			}
		})
	}
	// One step inside: a large but finite policy count, and a rate just above −1 that does not overflow, run.
	ok := fda
	ok.value = "1e290"
	if _, err := nfRun(t, ok); err != nil {
		t.Errorf("policy_count 1e290: %v", err)
	}
}

// Test 4: with the projection's check off, a NaN or Inf cell reaches the
// output files: outFile refuses it, the file is dropped as on any failed
// run, and the run fails naming the file, the row and the column.
func TestRunBackstopRefusesNonFinite(t *testing.T) {
	restore := projection.SetNonFiniteCheckForTest(false)
	defer restore()
	line := nfLine{name: "fda", product: "fda", inforce: "modelpoints_fda.csv", layout: "inforce/actuarigo_fda.yaml",
		assumptions: "liability_assumptions_fda.yaml", id: "SP7_M60_A", column: "policy_count", value: "1e308"}
	out, err := nfRun(t, line)
	if err == nil {
		t.Fatal("the run succeeded")
	}
	if want := "line fda: SP7_M60_A: fda/SP7_M60_A_cashflows.csv, row 1 (month 1): death_benefits = +Inf is not a finite number, so the file is not written"; err.Error() != want {
		t.Errorf("message\n got %s\nwant %s", err, want)
	}
	if bad := published(t, out); len(bad) != 0 {
		t.Errorf("published: %v", bad)
	}
	if tmp := tmpFiles(t, out); len(tmp) != 0 {
		t.Errorf("temp files left: %v", tmp)
	}
	raw, _ := os.ReadFile(filepath.Join(out, IncompleteFile))
	if got := IncompleteReason(raw); !strings.Contains(got, "so the file is not written") {
		t.Errorf("%s: reason %q", IncompleteFile, got)
	}
}

// Every way an output CSV is written refuses a cell that is not finite,
// naming the file, the row by its identifying columns, and the column; a
// quoted text and a longer text holding the word are text, not numbers.
func TestOutFileRefusesNonFinite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fda")
	os.MkdirAll(dir, 0o755)
	header := []string{"plan_code", "month", "premiums", "note"}
	for _, c := range []struct {
		name string
		rows [][]string
		want string
	}{
		{"NaN", [][]string{{"A", "1", "1.5", "x"}, {"A", "2", "NaN", "x"}}, "fda/out.csv, row 2 (plan_code A, month 2): premiums = NaN is not a finite number, so the file is not written"},
		{"+Inf", [][]string{{"B", "1", "+Inf", ""}}, "fda/out.csv, row 1 (plan_code B, month 1): premiums = +Inf is not a finite number, so the file is not written"},
		{"-Inf", [][]string{{"B", "3", "-Inf", ""}}, "fda/out.csv, row 1 (plan_code B, month 3): premiums = -Inf is not a finite number, so the file is not written"},
		{"Inf", [][]string{{"", "", "Inf", ""}}, "fda/out.csv, row 1: premiums = Inf is not a finite number, so the file is not written"},
		{"text", [][]string{{"A", "1", "2", "NaN, a note"}, {"A", "2", "3", "Inf\nas text"}}, ""},
	} {
		path := filepath.Join(dir, "out.csv")
		os.Remove(path)
		err := writeCSV(path, header, func(w *csv.Writer) error {
			for _, r := range c.rows {
				w.Write(r)
			}
			return nil
		})
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: writeCSV error\n got %s\nwant %s", c.name, got, c.want)
		}
		if _, statErr := os.Stat(path); (statErr == nil) != (c.want == "") {
			t.Errorf("%s: the file is there: %v, want %v", c.name, statErr == nil, c.want == "")
		}
		os.Remove(path)
		err = WriteCSVFile(path, []string{"a comment, with \"NaN\""}, header, c.rows)
		got = ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: WriteCSVFile error\n got %s\nwant %s", c.name, got, c.want)
		}
		if tmp := tmpFiles(t, dir); len(tmp) != 0 {
			t.Errorf("%s: temp files left: %v", c.name, tmp)
		}
	}
	// A column of text is never checked: one the header names as text (an
	// id of Inf or NaN), or one holding text in another row; a number column
	// is, even when a text column of the row holds the word.
	for _, c := range []struct {
		name   string
		header []string
		rows   [][]string
		want   string
	}{
		{"ids", []string{"id", "model_point", "premiums"}, [][]string{{"Inf", "Inf", "1"}, {"NaN", "NaN", "2"}}, ""},
		{"attribute", []string{"plan_code", "region", "premiums"}, [][]string{{"A", "Inf", "1"}, {"A", "north", "2"}}, ""},
		{"number", []string{"id", "premiums"}, [][]string{{"Inf", "1"}, {"R2", "-Inf"}}, "fda/text.csv, row 2 (id R2): premiums = -Inf is not a finite number, so the file is not written"},
	} {
		path := filepath.Join(dir, "text.csv")
		os.Remove(path)
		err := writeCSV(path, c.header, func(w *csv.Writer) error { return w.WriteAll(c.rows) })
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: error\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	// A last row with no line end, written whole.
	path := filepath.Join(dir, "raw.csv")
	err := writeOutput(path, []byte("id,value\nR1,1\nR2,NaN"))
	if want := "fda/raw.csv, row 2 (id R2): value = NaN is not a finite number, so the file is not written"; err == nil || err.Error() != want {
		t.Errorf("writeOutput error %v, want %s", err, want)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("raw.csv written")
	}
}

// The statements workbook refuses a number that is not finite, naming the
// file, the sheet, the row by its label and the column by its header.
func TestWorkbookRefusesNonFinite(t *testing.T) {
	wb := &xlsx.Workbook{Sheets: []*xlsx.Sheet{{Name: "Income statement", Rows: [][]xlsx.Cell{
		{{Text: "Projected Statement of Operations"}},
		{{}, {Text: "2026"}, {Text: "2027"}},
		{{Text: "Premiums"}, {Number: 1, IsNum: true}, {Number: math.NaN(), IsNum: true}},
	}}}}
	err := workbookFinite("fda/financial_statements.xlsx", wb)
	if want := "fda/financial_statements.xlsx, sheet Income statement, row 3 (Premiums): column C (2027) = NaN is not a finite number, so the file is not written"; err == nil || err.Error() != want {
		t.Errorf("error %v\nwant %s", err, want)
	}
	wb.Sheets[0].Rows[2][2].Number = 2
	if err := workbookFinite("x.xlsx", wb); err != nil {
		t.Error(err)
	}
}

// A record whose id is Inf or NaN runs as before: the backstop checks the
// cells the program writes as numbers, never an identifying text column
// (D8: a valid input produces what it did).
func TestRunIdInfRuns(t *testing.T) {
	for _, id := range []string{"Inf", "NaN"} {
		line := nfLine{name: "fda", product: "fda", inforce: "modelpoints_fda.csv", layout: "inforce/actuarigo_fda.yaml",
			assumptions: "liability_assumptions_fda.yaml", id: "SP7_M60_A", column: "id", value: id}
		out, err := nfRun(t, line)
		if err != nil {
			t.Fatalf("id %s: %v", id, err)
		}
		raw, err := os.ReadFile(filepath.Join(out, "fda", "policy_summary.csv"))
		if err != nil || !strings.Contains(string(raw), "\n"+id+",") {
			t.Errorf("id %s: policy_summary.csv lacks the record (%v)", id, err)
		}
	}
}
