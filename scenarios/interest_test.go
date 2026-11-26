package scenarios

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadInterestRatesTemplate(t *testing.T) {
	r, err := LoadInterestRates("../testdata/interest_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := []Tenor{{"3m", 3}, {"5y", 60}, {"10y", 120}}
	if len(r.Tenors) != len(want) {
		t.Fatalf("tenors = %v, want %v", r.Tenors, want)
	}
	for k := range want {
		if r.Tenors[k] != want[k] {
			t.Errorf("tenor %d = %v, want %v", k, r.Tenors[k], want[k])
		}
	}
	if len(r.Scenarios) != 1 {
		t.Fatalf("got %d scenarios, want 1", len(r.Scenarios))
	}
	for _, m := range []int{0, 1, 12, 600, 1200} {
		for k := range r.Tenors {
			if got := r.Rate(1, m, k); got != 0.05 {
				t.Errorf("rate(1, %d, %s) = %v, want 0.05", m, r.Tenors[k].Label, got)
			}
		}
	}
	if r.LayoutSHA256 == "" || r.DataSHA256 == "" {
		t.Error("missing source hashes")
	}
}

// Two scenarios of different lengths, with skipped months, a title row and
// rates in percent, read by position.
func TestLoadInterestRatesSparse(t *testing.T) {
	r := load(t, `
file: {path: rates.csv, header: false, skip_rows: 1, delimiter: ";"}
scenario: {position: 1}
time: {position: 2}
tenors:
  - {tenor: 1y, position: 4, scale: 0.01}
  - {tenor: 30y, position: 3, scale: 0.01}
`, "my rates\n1;0;3;1\n1;2;4;2\n2;0;6;5\n")
	if len(r.Scenarios) != 2 {
		t.Fatalf("got %d scenarios, want 2", len(r.Scenarios))
	}
	for _, c := range []struct {
		sc, month, tenor int
		want             float64
	}{
		{1, 0, 0, 0.01}, {1, 0, 1, 0.03},
		{1, 1, 0, 0.01}, // skipped month repeats month 0
		{1, 2, 0, 0.02}, {1, 2, 1, 0.04},
		{1, 600, 1, 0.04}, // past the end repeats the last row
		{2, 0, 0, 0.05}, {2, 5, 1, 0.06},
	} {
		if got := r.Rate(c.sc, c.month, c.tenor); got != c.want {
			t.Errorf("rate(%d, %d, %s) = %v, want %v", c.sc, c.month, r.Tenors[c.tenor].Label, got, c.want)
		}
	}
}

func TestLoadInterestRatesErrors(t *testing.T) {
	const cols = "scenario: {column: s}\ntime: {column: t}\n"
	const one = "tenors: [{tenor: 1y, column: r}]\n"
	const file = "file: {path: rates.csv}\n"
	for name, tc := range map[string]struct{ yaml, csv, want string }{
		"no file":         {cols + one, "", `"file.path"`},
		"no tenors":       {file + cols, "s,t\n1,0\n", `"tenors"`},
		"bad tenor":       {file + cols + "tenors: [{tenor: 6w, column: r}]", "", `tenor "6w"`},
		"tenor order":     {file + cols + "tenors: [{tenor: 5y, column: a}, {tenor: 12m, column: b}]", "", "tenor 12m must be longer than 5y"},
		"two sources":     {file + "scenario: {column: s, position: 1}\ntime: {column: t}\n" + one, "", "exactly one of column"},
		"column no head":  {"file: {path: rates.csv, header: false}\n" + cols + one, "", "column names need file.header"},
		"bad delimiter":   {"file: {path: rates.csv, delimiter: ab}\n" + cols + one, "", "single character"},
		"unknown key":     {file + cols + one + "rows: []\n", "", "rows"},
		"missing column":  {file + cols + one, "s,t,x\n1,0,0.05\n", `no column "r"`},
		"no rows":         {file + cols + one, "s,t,r\n", "no rates"},
		"short row":       {file + cols + one, "s,t,r\n1,0\n", "line 2: the row has 2 columns, expected column 3"},
		"fractional time": {file + cols + one, "s,t,r\n1,0.5,0.05\n", `time "0.5" must be a whole number`},
		"bad rate":        {file + cols + one, "s,t,r\n1,0,abc\n", `1y rate "abc" is not a number`},
		"rate too low":    {file + cols + one, "s,t,r\n1,0,-1\n", "greater than -1"},
		"start at 1":      {file + cols + one, "s,t,r\n1,1,0.05\n", "must start at time 0"},
		"time backwards":  {file + cols + one, "s,t,r\n1,0,0.05\n1,3,0.05\n1,2,0.05\n", "line 4: scenario 1 time 2 comes after time 3"},
		"first not 1":     {file + cols + one, "s,t,r\n2,0,0.05\n", "expected scenario 1 "},
		"skipped scen":    {file + cols + one, "s,t,r\n1,0,0.05\n3,0,0.05\n", "expected scenario 1 or 2"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "rates.yaml")
			write(t, path, tc.yaml)
			write(t, filepath.Join(dir, "rates.csv"), tc.csv)
			_, err := LoadInterestRates(path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func load(t *testing.T, layout, csv string) InterestRates {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "rates.yaml"), layout)
	write(t, filepath.Join(dir, "rates.csv"), csv)
	r, err := LoadInterestRates(filepath.Join(dir, "rates.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Scenario layouts follow the layout package's file rules (SPEC_D1b): a
// delimiter written as a word, header names matched without regard to case,
// skip_rows counting CSV records (a quoted title over two lines is one), and
// whitespace-only lines skipped. Line numbers in errors are the file's.
func TestLoadInterestRatesLayoutRules(t *testing.T) {
	r := load(t, `
file: {path: rates.csv, delimiter: tab, skip_rows: 1}
scenario: {column: Scenario}
time: {column: MONTH}
tenors:
  - {tenor: 10y, column: 10y}
`, "\"a title\nover two lines\"\nscenario\tmonth\t10Y\n1\t0\t0.04\n   \n1\t1\t0.05\n")
	if got := r.Rate(1, 1, 0); got != 0.05 {
		t.Errorf("rate(1, 1, 10y) = %v, want 0.05", got)
	}
	for name, tc := range map[string]struct{ yaml, csv, want string }{
		"bad delimiter": {"file: {path: rates.csv, delimiter: semicolons}\nscenario: {column: s}\ntime: {column: t}\ntenors: [{tenor: 1y, column: r}]\n", "",
			`file.delimiter "semicolons" must be a single character (or tab, comma, pipe)`},
		"line after quoted cell": {"file: {path: rates.csv}\nscenario: {column: s}\ntime: {column: t}\ntenors: [{tenor: 1y, column: r}]\n",
			"s,t,r,note\n1,0,0.05,\"two\nlines\"\n1,1,abc,x\n", `line 4: 1y rate "abc" is not a number`},
		"skip past end": {"file: {path: rates.csv, skip_rows: 3}\nscenario: {column: s}\ntime: {column: t}\ntenors: [{tenor: 1y, column: r}]\n",
			"title\n", "scenario file: skipping row 2: EOF"},
		"same term": {"file: {path: rates.csv}\nscenario: {column: s}\ntime: {column: t}\ntenors: [{tenor: 5y, column: a}, {tenor: 60m, column: b}]\n", "",
			"tenors[1]: tenors 5y and 60m are the same term"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "rates.yaml"), tc.yaml)
			write(t, filepath.Join(dir, "rates.csv"), tc.csv)
			_, err := LoadInterestRates(filepath.Join(dir, "rates.yaml"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}
