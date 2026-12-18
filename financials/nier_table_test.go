package financials

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// PJ1c: the fixed earned rate (nier) from a table by projection year.

// writeFiles writes name → body under dir, making folders.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// loadFiles writes files under a new folder and loads the statements file
// main among them.
func loadFiles(t *testing.T, main string, files map[string]string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	return LoadConfig(filepath.Join(dir, main))
}

// fixedReserve is n months of a block that holds reserve r and pays and
// receives nothing: each month's income is r times the month's rate.
func fixedReserve(n int, r float64) (*projection.Aggregate, []time.Time) {
	a := projection.NewAggregate(n)
	a.OpeningReserve = r
	starts := make([]time.Time, n)
	for t := range n {
		starts[t] = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, t, 0)
		a.Reserves[t] = r
	}
	return a, starts
}

// A table with one row equal to the number runs exactly as the number,
// to the last bit, on the sample block (cash flows paid mid-month).
func TestNIERTableOneRowIsTheNumber(t *testing.T) {
	num, err := loadFiles(t, "fin.yaml", map[string]string{"fin.yaml": "nier: 0.05\ninitial_surplus: 300\n"})
	if err != nil {
		t.Fatal(err)
	}
	for _, csv := range []string{"projection_year,value\n1,0.05\n", "value\n0.05\n"} {
		tab, err := loadFiles(t, "model/fin.yaml", map[string]string{
			"model/fin.yaml":  "nier: {from_table: ../tables/nier.csv}\ninitial_surplus: 300\n",
			"tables/nier.csv": csv,
		})
		if err != nil {
			t.Fatal(err)
		}
		a, starts := sample()
		want := mustBuild(t, projection.TotalGroup, a, starts, num, 300)
		got := mustBuild(t, projection.TotalGroup, a, starts, tab, 300)
		for k := range want.Len() {
			if got.InvestmentIncome[k] != want.InvestmentIncome[k] || got.Surplus[k] != want.Surplus[k] || got.PreTaxIncome[k] != want.PreTaxIncome[k] {
				t.Fatalf("%q month %d: income %v surplus %v, the number's %v %v", csv, k+1, got.InvestmentIncome[k], got.Surplus[k], want.InvestmentIncome[k], want.Surplus[k])
			}
		}
		wr, _ := num.EarnedRates(30)
		gr, _ := tab.EarnedRates(30)
		for k := range wr {
			if wr[k] != gr[k] {
				t.Fatalf("%q earned rate month %d: %v, the number's %v", csv, k+1, gr[k], wr[k])
			}
		}
	}
}

// A table of two rates: the first 24 months' income on a fixed reserve of
// 1,000,000, by hand. Year 1 (months 1 to 12) earns 4% a year, compounded
// monthly: 1,000,000 × (1.04^(1/12) − 1) = 3,273.7398...; year 2 (months
// 13 to 24) 6%: 1,000,000 × (1.06^(1/12) − 1) = 4,867.5506... The table
// ends at year 2, so a 36-month horizon holds 6% in year 3.
func TestNIERTableTwoRates(t *testing.T) {
	c, err := loadFiles(t, "fin.yaml", map[string]string{
		"fin.yaml": "nier: {from_table: nier.csv}\ninitial_surplus: 0\n",
		"nier.csv": "projection_year,value\n1,0.04\n2,0.06\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	const year1, year2 = 3273.7397821989145, 4867.5505653430484
	if math.Abs(year1-1e6*(math.Pow(1.04, 1.0/12)-1)) > 1e-8 || math.Abs(year2-1e6*(math.Pow(1.06, 1.0/12)-1)) > 1e-8 {
		t.Fatalf("hand figures %v %v", 1e6*(math.Pow(1.04, 1.0/12)-1), 1e6*(math.Pow(1.06, 1.0/12)-1))
	}
	a, starts := fixedReserve(36, 1e6)
	s := mustBuild(t, projection.TotalGroup, a, starts, c, 0)
	for k := range 36 {
		want := year1
		if k >= 12 {
			want = year2 // year 2, and year 3 past the table's end
		}
		if !near(s.InvestmentIncome[k], want, 1e-8) {
			t.Fatalf("month %d: income %v, want %v", k+1, s.InvestmentIncome[k], want)
		}
	}
	if !near(s.Surplus[23], 12*year1+12*year2, 1e-6) {
		t.Errorf("surplus after 24 months %v, want %v", s.Surplus[23], 12*year1+12*year2)
	}
	rates, err := c.EarnedRates(36)
	if err != nil {
		t.Fatal(err)
	}
	for k, r := range rates {
		want := 0.04
		if k >= 12 {
			want = 0.06
		}
		if r != want {
			t.Fatalf("earned rate month %d: %v, want %v", k+1, r, want)
		}
	}
	if got := c.IncomeBasis(); got != "NIER by projection year (nier.csv)" {
		t.Errorf("basis %q", got)
	}
	// A line's own rate (nier_by_line) replaces the table for its line.
	c.NIERByLine = map[string]float64{"x": 0.03}
	if l := c.ForLine("x"); l.NIERSchedule != nil || l.NIER != 0.03 {
		t.Errorf("line's own rate: %+v", l)
	}
}

// A sensitivity's statements file over a base on a table: an operator
// applies to each of the table's rates; a number replaces the table; and
// the base's table is found beside the base, wherever the sensitivity is.
func TestNIERTableSensitivity(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"base/fin.yaml":     "nier: {from_table: ../tables/nier.csv}\ninitial_surplus: 0\n",
		"tables/nier.csv":   "projection_year,value\n1,0.04\n2,0.06\n",
		"sens/down.yaml":    "extends: ../base/fin.yaml\nnier: {plus: -0.01}\n",
		"sens/flat.yaml":    "extends: ../base/fin.yaml\nnier: 0.03\n",
		"sens/same.yaml":    "extends: ../base/fin.yaml\ninitial_surplus: 10\n",
		"sens/tabled.yaml":  "extends: ../base/fin.yaml\nnier: {from_table: own.csv}\n",
		"sens/own.csv":      "projection_year,value\n1,0.02\n",
		"base/number.yaml":  "nier: 0.05\ninitial_surplus: 0\n",
		"sens/number2.yaml": "extends: ../base/number.yaml\nnier: {from_table: own.csv}\n",
	})
	load := func(name string) *Config {
		c, err := LoadConfig(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	year := func(c *Config, y int) float64 { return c.nierOfYear(y) }
	if c := load("sens/down.yaml"); c.NIERSchedule == nil || !near(year(c, 1), 0.03, 1e-15) || !near(year(c, 2), 0.05, 1e-15) || !near(year(c, 9), 0.05, 1e-15) {
		t.Errorf("down: %+v", c.NIERSchedule)
	}
	if c := load("sens/flat.yaml"); c.NIERSchedule != nil || c.NIER != 0.03 {
		t.Errorf("flat: %v %+v", c.NIER, c.NIERSchedule)
	}
	if c := load("sens/same.yaml"); c.NIERSchedule == nil || year(c, 1) != 0.04 || year(c, 2) != 0.06 || c.InitialSurplus != 10 {
		t.Errorf("same: %+v", c)
	}
	for _, name := range []string{"sens/tabled.yaml", "sens/number2.yaml"} {
		if c := load(name); c.NIERSchedule == nil || year(c, 1) != 0.02 || year(c, 5) != 0.02 {
			t.Errorf("%s: %+v", name, c.NIERSchedule)
		}
	}
}

// What the rate's table refuses: a file that cannot be found, a column it
// does not vary by, a rate out of range, another index, and anything but
// a number or a table.
func TestNIERTableErrors(t *testing.T) {
	for _, tc := range []struct {
		name, nier, csv, want string
	}{
		{"missing", "{from_table: gone.csv}", "", "gone.csv"},
		{"key column", "{from_table: nier.csv}", "rating,projection_year,value\nA,1,0.04\nB,1,0.05\n", "varies by nothing else"},
		{"range", "{from_table: nier.csv}", "projection_year,value\n1,0.04\n2,0.9\n", "looks wrong"},
		{"policy year", "{from_table: nier.csv}", "policy_year,value\n1,0.04\n", "by projection year alone"},
		{"calendar year", "{from_table: nier.csv}", "calendar_year,value\n2026,0.04\n", "projection year"},
		{"list", "[0.04, 0.05]", "", "give a rate"},
		{"text", "high", "", "give a rate"},
	} {
		files := map[string]string{"fin.yaml": "nier: " + tc.nier + "\ninitial_surplus: 0\n"}
		if tc.csv != "" {
			files["nier.csv"] = tc.csv
		}
		_, err := loadFiles(t, "fin.yaml", files)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error naming %q", tc.name, err, tc.want)
		}
	}
	// The table is for a fixed rate: with an asset portfolio it is refused
	// as the number is.
	_, err := loadFiles(t, "fin.yaml", map[string]string{
		"fin.yaml": "investment_income: asset_portfolio\nnier: {from_table: nier.csv}\ninitial_surplus: 0\n",
		"nier.csv": "projection_year,value\n1,0.04\n",
	})
	if err == nil || !strings.Contains(err.Error(), `"nier" is for investment_income: nier`) {
		t.Errorf("asset portfolio: %v", err)
	}
}
