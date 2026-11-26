package generate

import (
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The GOES fixtures (testdata/generate/goes_*_20261130.csv) are made up
// with the published header (goes.go; OT1e): Scen, TIME, the Treasury Spot
// set (33 tenors, not read), the Coupon set (33 tenors) and 14 funds' Price
// and Income. Not the NAIC's scenarios. The sample is not in the
// repository: the header is built from the spec's description of it.
const (
	goesStoch = "goes_stochastic_20261130.csv"
	goesExcl  = "goes_exclusion_test_20261130.csv"
	goes12    = "goes_scenario_12_20261130.csv"
)

// goesTenors are the published file's 33 tenors, as the written files
// label them, and goesHeads their Coupon headings.
func goesTenors() (labels, heads []string) {
	for _, m := range []int{1, 3, 6} {
		labels, heads = append(labels, fmt.Sprintf("%dm", m)), append(heads, fmt.Sprintf("US Treasury %d Month Yield - Coupon", m))
	}
	for y := 1; y <= 30; y++ {
		labels, heads = append(labels, fmt.Sprintf("%dy", y)), append(heads, fmt.Sprintf("US Treasury %d Year Yield - Coupon", y))
	}
	return labels, heads
}

// goesAllFunds are the fixture's 14 funds under the index names a blank
// funds writes them as.
var goesAllFunds = map[string]string{
	"Int_Govt_Bonds": "Int Govt Bonds", "Long_Inv_Corp_Bonds": "Long Inv Corp Bonds", "Money_Market": "Money Market",
	"Short_Govt_Bonds": "Short Govt Bonds", "Long_Govt_Bonds": "Long Govt Bonds", "Short_Inv_Corp_Bonds": "Short Inv Corp Bonds",
	"High_Yield_Corp_Bonds": "High Yield Corp Bonds", "Int_Inv_Corp_Bonds": "Int Inv Corp Bonds", "Large_Cap": "Large Cap",
	"Small_Cap": "Small Cap", "Aggressive_US_Equity": "Aggressive US Equity", "Mid_Cap": "Mid Cap",
	"Aggressive_Foreign_Equity": "Aggressive Foreign Equity", "International_Diversified_Equity": "International Diversified Equity",
}

// goesCell is the fixture file's values by scenario, month and heading.
func goesCells(t *testing.T, name string) map[[2]int]map[string]string {
	t.Helper()
	f, err := os.Open(td + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	out := map[[2]int]map[string]string{}
	for _, r := range rows[1:] {
		s, _ := strconv.Atoi(r[0])
		m, _ := strconv.Atoi(r[1])
		cells := map[string]string{}
		for i, h := range rows[0] {
			cells[h] = r[i]
		}
		out[[2]int{s, m}] = cells
	}
	return out
}

// goesConfig loads a goes_import config on a fixture file, its outputs in
// a temp folder.
func goesConfig(t *testing.T, file, set, extra string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	abs, _ := filepath.Abs(td + file)
	text := fmt.Sprintf("generator: goes_import\nfile: %s\nset: %s\n%soutput: {interest: %s", abs, set, extra, filepath.Join(dir, "i.yaml"))
	if strings.Contains(extra, "funds") || strings.Contains(extra, "index") {
		text += ", index: " + filepath.Join(dir, "x.yaml")
	}
	text = strings.ReplaceAll(text, "index\n", "")
	return configText(t, text+"}\n")
}

func mustGOES(t *testing.T, file, set, extra string) Summary {
	t.Helper()
	c, err := goesConfig(t, file, set, extra)
	if err != nil {
		t.Fatal(err)
	}
	return run(t, c, Options{})
}

// checkReadBack: every rate the written interest file reads back is the
// file's Coupon value exactly (the par curve), scenario k of the written
// files being file scenario nums[k−1]; each index level is the fund's
// Price + Income compounded from 1.
func checkReadBack(t *testing.T, s Summary, file string, nums []int, funds map[string]string) {
	checkMonths(t, s, file, nums, funds, 3)
}

func checkMonths(t *testing.T, s Summary, file string, nums []int, funds map[string]string, months int) {
	t.Helper()
	cells := goesCells(t, file)
	r, err := scenarios.LoadInterestRates(s.Interest)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Scenarios) != len(nums) {
		t.Fatalf("%d scenarios written, want %d", len(r.Scenarios), len(nums))
	}
	if r.Rates.Type != scenarios.RatePar || r.Rates.Compounding != scenarios.CompoundSemiannual {
		t.Errorf("rates %+v", r.Rates)
	}
	labels, heads := goesTenors()
	if len(r.Tenors) != len(labels) {
		t.Fatalf("tenors %v", r.Tenors)
	}
	for k, tn := range r.Tenors {
		if tn.Label != labels[k] {
			t.Fatalf("tenors %v", r.Tenors)
		}
	}
	for i, n := range nums {
		if len(r.Scenarios[i].Rates) != months+1 {
			t.Fatalf("scenario %d: %d months", n, len(r.Scenarios[i].Rates))
		}
		for m := 0; m <= months; m++ {
			for k, l := range labels {
				want, _ := strconv.ParseFloat(cells[[2]int{n, m}][heads[k]], 64)
				if got := r.Scenarios[i].Rates[m][k]; got != want {
					t.Errorf("scenario %d month %d %s: %v, want the file's Coupon %v", n, m, l, got, want)
				}
				if spot, _ := strconv.ParseFloat(cells[[2]int{n, m}][strings.Replace(heads[k], "Coupon", "Spot", 1)], 64); spot == want {
					t.Fatalf("the fixture's Spot and Coupon sets are the same at %s: the test cannot tell them apart", l)
				}
			}
		}
	}
	if funds == nil {
		if s.Index != "" {
			t.Errorf("index written: %s", s.Index)
		}
		return
	}
	lv, err := scenarios.LoadIndexLevels(s.Index)
	if err != nil {
		t.Fatal(err)
	}
	if len(lv.Indices) != len(funds) {
		t.Fatalf("indices %v", lv.Indices)
	}
	for j, name := range lv.Indices {
		for i, n := range nums {
			level := 1.0
			for m := 0; m <= months; m++ {
				if m > 0 {
					price, _ := strconv.ParseFloat(cells[[2]int{n, m}][funds[name]+" Price"], 64)
					income, _ := strconv.ParseFloat(cells[[2]int{n, m}][funds[name]+" Income"], 64)
					level *= 1 + (price + income)
				}
				want, _ := strconv.ParseFloat(strconv.FormatFloat(level, 'f', decimals, 64), 64)
				got := lv.Scenarios[i].Levels[m][j]
				if got != want || math.Abs(got-level) > 5e-11 {
					t.Errorf("%s scenario %d month %d: level %v, want %v", name, n, m, got, level)
				}
			}
		}
	}
}

// §6.1: a made-up file of each kind imports; the written files read back
// to the file's values.
func TestGOESImportReadsBack(t *testing.T) {
	c := load(t, "goes.yaml")
	s := run(t, c, Options{})
	checkReadBack(t, s, goesStoch, []int{1, 2, 3}, map[string]string{"SP500": "Large Cap", "BONDS": "Long Inv Corp Bonds"})
	lv, _ := scenarios.LoadIndexLevels(s.Index)
	if strings.Join(lv.Indices, ",") != "BONDS,SP500" {
		t.Errorf("indices %v: want the file's column order", lv.Indices)
	}
	if got := s.Plan.StartDate.Format(yamlx.DateLayout); got != "2026-11-30" {
		t.Errorf("start %s", got)
	}
	// The start curve is the Coupon set's: 1m, 3m, 6m, 1y … (the fixture's
	// Spot set is 0.0005 and more above it).
	if len(s.Plan.StartRates) != 33 || s.Plan.StartRates[0] != 0.04 || s.Plan.StartRates[3] != 0.041 || s.Plan.StartRates[12] != 0.043 {
		t.Errorf("start curve %v", s.Plan.StartRates)
	}
	raw, _ := os.ReadFile(s.Interest)
	if !strings.Contains(string(raw), "valuation date: 2026-11-30") || !strings.Contains(string(raw), "the stochastic file is assumed to have the same columns") {
		t.Errorf("layout header:\n%s", raw)
	}

	// A blank funds writes every fund, under its published name with _ for
	// the spaces.
	ex := mustGOES(t, goesExcl, "exclusion_test", "index\n")
	checkReadBack(t, ex, goesExcl, seq(1, 16), goesAllFunds)
	if lv, _ := scenarios.LoadIndexLevels(ex.Index); len(lv.Indices) != 14 || lv.Indices[0] != "Int_Govt_Bonds" || lv.Indices[13] != "International_Diversified_Equity" {
		t.Errorf("indices %v: want the 14 funds in the file's order", lv.Indices)
	}
	// The exclusion-test layout is checked against a published sample: its
	// header carries no "assumed" line.
	if raw, _ := os.ReadFile(ex.Interest); strings.Contains(string(raw), "assumed") || ex.Plan.Assumed != "" {
		t.Errorf("the exclusion-test set says its layout is assumed:\n%s", raw)
	}
	checkReadBack(t, mustGOES(t, goes12, "scenario_12", ""), goes12, []int{12}, nil)
	checkReadBack(t, mustGOES(t, goesStoch, "stochastic", "scenarios: 3,1\n"), goesStoch, []int{1, 3}, nil)
	checkMonths(t, mustGOES(t, goesStoch, "stochastic", "months: 2\nindex\n"), goesStoch, []int{1, 2, 3}, goesAllFunds, 2)
}

// A fund's level compounds Price + Income (OT open question 2), not
// (1 + Price)(1 + Income) − 1: pinned on one cell of the fixture.
func TestGOESFundReturnIsPricePlusIncome(t *testing.T) {
	s := mustGOES(t, goesStoch, "stochastic", "funds: {LC: Large Cap}\n")
	cells := goesCells(t, goesStoch)[[2]int{1, 1}]
	price, _ := strconv.ParseFloat(cells["Large Cap Price"], 64)
	income, _ := strconv.ParseFloat(cells["Large Cap Income"], 64)
	if price == 0 || income == 0 {
		t.Fatalf("the fixture's Large Cap month 1 is Price %v, Income %v: the two readings would agree", price, income)
	}
	lv, err := scenarios.LoadIndexLevels(s.Index)
	if err != nil {
		t.Fatal(err)
	}
	got, sum, product := lv.Scenarios[0].Levels[1][0], 1+price+income, (1+price)*(1+income)
	if math.Abs(got-sum) > 1e-10 || math.Abs(got-product) < 1e-8 {
		t.Errorf("level after month 1: %v, want 1 + Price + Income = %v (not the compounded %v)", got, sum, product)
	}
}

// §1.4: the start date is the eight-digit date in the file's name; a typed
// date overrides it; with neither, one plain line and nothing written.
func TestGOESStartDate(t *testing.T) {
	good, _ := os.ReadFile(td + goes12)
	for _, c := range []struct{ name, file, typed, want, from string }{
		{"from the name", "SERT_Scenarios_Set_20261031.csv", "", "2026-10-31", "the date in the file's name"},
		{"typed over the name", "SERT_Scenarios_Set_20261031.csv", "2026-09-30", "2026-09-30", "the start date typed"},
		{"typed with none in the name", "sert.csv", "2026-09-30", "2026-09-30", "the start date typed"},
		{"neither", "sert.csv", "", "", ""},
		{"eight digits that are no date", "sert_20261341_v12345678.csv", "", "", ""},
		{"a longer run of digits", "sert_202610311.csv", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, c.file)
			os.WriteFile(p, good, 0o644)
			text := fmt.Sprintf("generator: goes_import\nfile: %s\nset: scenario_12\noutput: {interest: %s}\n", p, filepath.Join(dir, "i.yaml"))
			if c.typed != "" {
				text += "valuation_date: " + c.typed + "\n"
			}
			cfg, err := configText(t, text)
			if err != nil {
				t.Fatal(err)
			}
			s := run(t, cfg, Options{})
			if c.want == "" {
				want := "The GOES file " + c.file + " has no date in its name (such as 20261031) and no start date is typed, so nothing is imported or written."
				if s.Plan.Note != want || s.Plan.Scenarios != 0 || s.Interest != "" {
					t.Errorf("no date: %+v, want the note %q", s, want)
				}
				if _, err := os.Stat(filepath.Join(dir, "i.yaml")); err == nil {
					t.Error("a file with no start date wrote scenarios")
				}
				return
			}
			if got := s.Plan.StartDate.Format(yamlx.DateLayout); got != c.want {
				t.Errorf("start %s, want %s", got, c.want)
			}
			if !strings.Contains(s.Plan.StartNote, c.from) || !strings.Contains(s.Plan.Note, "starting "+c.want+" ("+c.from+")") {
				t.Errorf("start note %q, note %q", s.Plan.StartNote, s.Plan.Note)
			}
			if raw, _ := os.ReadFile(s.Interest); !strings.Contains(string(raw), "valuation date: "+c.want) {
				t.Errorf("layout header:\n%s", raw)
			}
		})
	}
}

func seq(a, b int) []int {
	var out []int
	for n := a; n <= b; n++ {
		out = append(out, n)
	}
	return out
}

// §6.2: the exclusion set keeps App1.F's numbering, and scenario 12 of it
// is the set scenario_12 reads (the file published alone gives the same).
func TestGOESExclusionNumbering(t *testing.T) {
	ex := mustGOES(t, goesExcl, "exclusion_test", "")
	if ex.Plan.ScenarioNames[11] != "GOES scenario 12 of the 16 exclusion-test scenarios" || ex.Plan.ScenarioNames[8] != "GOES scenario 9 of the 16 exclusion-test scenarios" {
		t.Errorf("names %v", ex.Plan.ScenarioNames)
	}
	from16 := mustGOES(t, goesExcl, "scenario_12", "")
	checkReadBack(t, from16, goesExcl, []int{12}, nil)
	alone := mustGOES(t, goes12, "scenario_12", "")
	a, _ := os.ReadFile(strings.TrimSuffix(from16.Interest, ".yaml") + ".csv")
	b, _ := os.ReadFile(strings.TrimSuffix(alone.Interest, ".yaml") + ".csv")
	if string(a) != string(b) {
		t.Error("scenario 12 of the exclusion set and the file of scenario 12 alone differ")
	}
	if _, err := goesConfig(t, goesStoch, "exclusion_test", ""); err != nil {
		t.Fatal(err)
	}
	c, _ := goesConfig(t, goesStoch, "exclusion_test", "")
	if _, _, err := Describe(c, Options{}); err == nil || !strings.Contains(err.Error(), "scenarios 1 to 16") {
		t.Errorf("a 3-scenario file as the exclusion set: %v", err)
	}
}

// A mistake in a file names the file, the row and the column: the old
// headers (US1a's layout), a Treasury heading misspelled (never read as a
// fund), a fund with one of its two columns, and a cell's mistakes.
func TestGOESFileMistakes(t *testing.T) {
	good, _ := os.ReadFile(td + goesStoch)
	lines := strings.Split(string(good), "\n")
	cut := func(line string, n int) string { // the line without its last n cells
		cells := strings.Split(line, ",")
		return strings.Join(cells[:len(cells)-n], ",")
	}
	big := func() string {
		var b strings.Builder
		b.WriteString("Scen,TIME,US Treasury 1 Year Yield - Coupon\n")
		for s := 1; s <= yamlx.MaxScenarios+1; s++ {
			fmt.Fprintf(&b, "%d,0,0.04\n%d,1,0.04\n", s, s)
		}
		return b.String()
	}
	for _, c := range []struct{ name, text, want string }{
		{"the old headers", "scenario,month,date,UST_3M,UST_10Y,us_large_cap\n1,0,2026-11-30,0.04,0.043,\n1,1,2026-12-31,0.04,0.043,0.01\n", "row 1, column scenario: not a column of a GOES file"},
		{"the old Treasury heading", "Scen,TIME,UST_3M\n1,0,0.04\n1,1,0.04\n", "row 1, column UST_3M: not a column of a GOES file"},
		{"missing column", strings.Replace(string(good), "Scen,TIME,", "Scen,", 1), "row 1, column TIME: the column is missing"},
		{"Treasury misspelled", strings.Replace(string(good), "US Treasury 10 Year Yield - Coupon", "US Treasury 10 Year Yeild - Coupon", 1), "row 1, column US Treasury 10 Year Yeild - Coupon: not a Treasury column"},
		{"Treasury tenor misspelled", strings.Replace(string(good), "US Treasury 3 Month Yield - Coupon", "US Treasury 3 Mth Yield - Coupon", 1), "row 1, column US Treasury 3 Mth Yield - Coupon: not a Treasury column"},
		{"a tenor twice", strings.Replace(string(good), "US Treasury 3 Year Yield - Coupon", "US Treasury 24 Month Yield - Coupon", 1), "row 1, column US Treasury 24 Month Yield - Coupon: the same tenor as column US Treasury 2 Year Yield - Coupon"},
		{"only Price", strings.Replace(string(good), ",Large Cap Income", ",Large Cap Yield", 1), "row 1, column Large Cap Yield: not a column of a GOES file"},
		{"Price without Income", strings.Join(append([]string{cut(lines[0], 1)}, func() []string {
			var out []string
			for _, l := range lines[1:] {
				if l != "" {
					out = append(out, cut(l, 1))
				}
			}
			return out
		}()...), "\n") + "\n", "row 1, column International Diversified Equity Income: the column is missing: fund \"International Diversified Equity\" has a Price column and no Income column"},
		{"no Coupon set", "Scen,TIME,US Treasury 1 Year Yield - Spot\n1,0,0.04\n", "row 1, column US Treasury <tenor> Yield - Coupon: no Treasury Coupon column"},
		{"non-finite", strings.Replace(string(good), lines[3], strings.Replace(lines[3], ",0.047000,", ",NaN,", 1), 1), "row 4, column US Treasury 30 Year Yield - Coupon: \"NaN\" is not a finite number"},
		{"not a number", strings.Replace(string(good), lines[2], cut(lines[2], 1)+",x", 1), "row 3, column International Diversified Equity Income: \"x\" is not a number"},
		{"a return of -100%", strings.Replace(string(good), lines[2], cut(lines[2], 2)+",-0.6,-0.4", 1), "row 3, column International Diversified Equity Price: the month's return, Price -0.6 plus Income -0.4, is -100% or below"},
		{"over the limit", big(), fmt.Sprintf("row %d, column Scen: scenarios = %d is over the limit of %d", 2*yamlx.MaxScenarios+2, yamlx.MaxScenarios+1, yamlx.MaxScenarios)},
		{"month skipped", strings.Replace(string(good), lines[3]+"\n", "", 1), "row 4, column TIME: month 3 follows month 1"},
		{"short scenario", strings.Replace(string(good), lines[4]+"\n", "", 1), "column TIME: scenario 2 runs past month 2"},
		{"short row", strings.Replace(string(good), lines[2], cut(lines[2], 1), 1), "row 3: 95 cells, but the header has 96 columns"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "bad_20261130.csv")
			os.WriteFile(p, []byte(c.text), 0o644)
			cfg, err := configText(t, fmt.Sprintf("generator: goes_import\nfile: %s\nset: stochastic\noutput: {interest: %s}\n", p, filepath.Join(dir, "i.yaml")))
			if err != nil {
				t.Fatal(err)
			}
			_, err = Run(context.Background(), cfg, Options{})
			if err == nil || !strings.Contains(err.Error(), p+": ") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want the file and %q", err, c.want)
			}
			if _, err := os.Stat(filepath.Join(dir, "i.csv")); err == nil {
				t.Error("a file was written")
			}
		})
	}
}

// The config's own mistakes.
func TestGOESConfig(t *testing.T) {
	for _, c := range []struct{ name, extra, set, want string }{
		{"unknown set", "", "random", "set"},
		{"a curve", "starting_curve: {values: {1y: 0.04}}\n", "stochastic", "starting_curve is not for generator goes_import"},
		{"a start date that is no date", "valuation_date: 31/10/2026\n", "stochastic", "valuation_date \"31/10/2026\" must be a date YYYY-MM-DD"},
		{"bad list", "scenarios: 3-1\n", "stochastic", "runs backwards"},
		{"list over the file", "scenarios: 1-4\n", "stochastic", "scenario 4 is not in goes_stochastic_20261130.csv"},
		{"unknown fund", "funds: {SP500: nope}\n", "stochastic", "has no such fund"},
		{"months over the file", "months: 9\n", "stochastic", "months 0 to 3"},
		{"a list for scenario 12", "scenarios: 11-12\n", "scenario_12", "set scenario_12 is scenario 12 alone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := goesConfig(t, goesStoch, c.set, c.extra)
			if err == nil {
				_, _, err = Describe(cfg, Options{})
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
	if _, err := configText(t, "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\n"+curveYAML+"file: a.csv\noutput: {interest: a.yaml}\n"); err == nil || !strings.Contains(err.Error(), "file is for generator goes_import, not forward") {
		t.Errorf("err = %v", err)
	}
	// The AIRG's count still reads as a whole number.
	if _, err := configText(t, "generator: airg\nseed: 1\nscenarios: 1-3\nmonths: 12\nvaluation_date: 2026-01-31\n"+curveYAML+"airg: {mean_reversion_point: {value: 0.04}}\noutput: {interest: a.yaml, index: b.yaml}\n"); err == nil || !strings.Contains(err.Error(), "must be a whole number for generator airg") {
		t.Errorf("err = %v", err)
	}
}

// §6.5: goes_import is a generator, no longer a hook, and says what it is.
func TestGOESNotAHook(t *testing.T) {
	if _, ok := hooks["goes_import"]; ok {
		t.Error("goes_import is still a hook")
	}
	if a := About("goes_import"); !strings.Contains(a, "GOES") || !strings.Contains(a, "the stochastic file is assumed to have the same columns") {
		t.Errorf("About: %q", a)
	}
}

// §1.7: the Treasury columns (each set's) are checked against the limit
// before the tenors grow, and the published file's 66 are inside it; §1.3: a file of one scenario is scenario 12, else the file, row and
// column are named.
func TestGOESTenorLimitAndLoneScenario(t *testing.T) {
	dir := t.TempDir()
	var head strings.Builder
	for _, set := range []string{"Spot", "Coupon"} {
		head.Reset()
		head.WriteString("Scen,TIME")
		for k := 1; k <= yamlx.MaxTenors+1; k++ {
			fmt.Fprintf(&head, ",US Treasury %d Month Yield - %s", k, set)
		}
		wide := filepath.Join(dir, "wide.csv")
		os.WriteFile(wide, []byte(head.String()+"\n"), 0o644)
		want := fmt.Sprintf("%s: row 1, column US Treasury %d Month Yield - %s: Treasury columns = %d is over the limit of %d", wide, yamlx.MaxTenors+1, set, yamlx.MaxTenors+1, yamlx.MaxTenors)
		if _, err := scanGOES(wide, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
	if s, err := scanGOES(td+goesStoch, false); err != nil || len(s.h.tenors) != 33 || len(s.h.funds) != 14 {
		t.Errorf("the published header: %v", err)
	}
	good, _ := os.ReadFile(td + goes12)
	lone := filepath.Join(dir, "lone_20261130.csv")
	os.WriteFile(lone, []byte(strings.ReplaceAll(string(good), "\n12,", "\n7,")), 0o644)
	c, err := configText(t, fmt.Sprintf("generator: goes_import\nfile: %s\nset: scenario_12\noutput: {interest: %s}\n", lone, filepath.Join(dir, "i.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Describe(c, Options{}); err == nil || !strings.Contains(err.Error(), lone+": row 2, column Scen: the file's one scenario is scenario 7") {
		t.Errorf("err = %v", err)
	}
}

// Blanks (nothing is required): a blank set is the stochastic set; a blank
// file loads and imports nothing, writing nothing, and says so.
func TestGOESBlanks(t *testing.T) {
	dir := t.TempDir()
	abs, _ := filepath.Abs(td + goesStoch)
	c, err := configText(t, fmt.Sprintf("generator: goes_import\nfile: %s\noutput: {interest: %s}\n", abs, filepath.Join(dir, "i.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	if c.GOES.Set != GOESStochastic {
		t.Errorf("blank set: %q", c.GOES.Set)
	}
	if s := run(t, c, Options{}); s.Plan.Scenarios != 3 {
		t.Errorf("blank set: %d scenarios", s.Plan.Scenarios)
	}
	c, err = configText(t, fmt.Sprintf("generator: goes_import\noutput: {interest: %s}\n", filepath.Join(dir, "none.yaml")))
	if err != nil {
		t.Fatalf("a blank file is refused: %v", err)
	}
	s := run(t, c, Options{})
	if s.Plan.Scenarios != 0 || s.Plan.Note != GOESNoFile || s.Interest != "" {
		t.Errorf("blank file: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "none.yaml")); err == nil {
		t.Error("a blank file wrote scenarios")
	}
}

// Blanks in funds and output.index never refuse: a blank mapping reads the
// published fund of the same name; a blank output.index writes no index
// file, whatever funds says, and the note says so.
func TestGOESFundBlanks(t *testing.T) {
	s := mustGOES(t, goesStoch, "stochastic", "funds: {Large_Cap: , BONDS: Long Inv Corp Bonds}\n")
	checkReadBack(t, s, goesStoch, []int{1, 2, 3}, map[string]string{"Large_Cap": "Large Cap", "BONDS": "Long Inv Corp Bonds"})
	// Defect 3: funds: {} (an empty mapping typed in the file) reads as
	// blank, every fund.
	s = mustGOES(t, goesStoch, "stochastic", "funds: {}\n")
	checkReadBack(t, s, goesStoch, []int{1, 2, 3}, goesAllFunds)
	dir := t.TempDir()
	abs, _ := filepath.Abs(td + goesStoch)
	c, err := configText(t, fmt.Sprintf("generator: goes_import\nfile: %s\nfunds: {SP500: Large Cap}\noutput: {interest: %s}\n", abs, filepath.Join(dir, "i.yaml")))
	if err != nil {
		t.Fatalf("funds with a blank output.index is refused: %v", err)
	}
	s = run(t, c, Options{})
	if s.Index != "" || !strings.Contains(s.Plan.Note, "No index file is named, so the file's funds (Int Govt Bonds, Long Inv Corp Bonds, Money Market, ") {
		t.Errorf("index %q, note %q", s.Index, s.Plan.Note)
	}
}

// The written files carry the published numbers: the layouts' header maps
// written scenario k to the published one (the engine's files number
// their scenarios 1 to N), and Describe's plan holds the mapping.
func TestGOESPublishedNumbers(t *testing.T) {
	for _, c := range []struct{ file, set, extra, want string }{
		{goesExcl, "exclusion_test", "scenarios: 12,9\n", "# written scenarios 1-2 are GOES exclusion_test scenarios 9, 12, in that order\n"},
		{goesExcl, "exclusion_test", "", "# written scenarios 1-16 are GOES exclusion_test scenarios 1-16, in that order\n"},
		{goesExcl, "scenario_12", "scenarios: 12\n", "# written scenarios 1-1 are GOES scenario_12 scenarios 12, in that order\n"},
		{goes12, "scenario_12", "", "# written scenarios 1-1 are GOES scenario_12 scenarios 12, in that order\n"},
	} {
		s := mustGOES(t, c.file, c.set, c.extra)
		raw, _ := os.ReadFile(s.Interest)
		if !strings.Contains(string(raw), c.want) {
			t.Errorf("%s %s %q: header\n%s", c.file, c.set, c.extra, raw)
		}
	}
	s := mustGOES(t, goesExcl, "exclusion_test", "scenarios: 9,12\n")
	if fmt.Sprint(s.Plan.Published) != "[9 12]" {
		t.Errorf("published %v", s.Plan.Published)
	}
}

// Defect 1: with the first N scenarios only (Options.Scenarios: actuarigo
// generate -scenarios N, the GUI's generate request), the written header's
// published numbering and the plan list the N written, not the selection.
func TestGOESFirstNPublished(t *testing.T) {
	c, err := goesConfig(t, goesExcl, "exclusion_test", "scenarios: 3,9,12\n")
	if err != nil {
		t.Fatal(err)
	}
	s := run(t, c, Options{Scenarios: 2})
	if fmt.Sprint(s.Plan.Published) != "[3 9]" || len(s.Plan.ScenarioNames) != 2 || s.Plan.Scenarios != 2 {
		t.Errorf("published %v, names %v", s.Plan.Published, s.Plan.ScenarioNames)
	}
	raw, _ := os.ReadFile(s.Interest)
	if want := "# written scenarios 1-2 are GOES exclusion_test scenarios 3, 9, in that order\n"; !strings.Contains(string(raw), want) {
		t.Errorf("header, want %q:\n%s", want, raw)
	}
	checkReadBack(t, s, goesExcl, []int{3, 9}, nil)
}

// Defect 4: the scenarios' names are the kinds' labels (the schema's), not
// the engine's values.
func TestGOESScenarioNames(t *testing.T) {
	for _, c := range []struct{ file, set, extra, want string }{
		{goesExcl, "exclusion_test", "scenarios: 9\n", "GOES scenario 9 of the 16 exclusion-test scenarios"},
		{goesExcl, "scenario_12", "", "GOES scenario 12 (deterministic reserve)"},
		{goesStoch, "stochastic", "scenarios: 2\n", "GOES scenario 2 of the stochastic set"},
	} {
		names := mustGOES(t, c.file, c.set, c.extra).Plan.ScenarioNames
		if len(names) != 1 || names[0] != c.want {
			t.Errorf("%s: names %q, want %q", c.set, names, c.want)
		}
		if strings.Contains(names[0], "_") {
			t.Errorf("%s: %q holds an engine value", c.set, names[0])
		}
	}
}

// VM-20 uses the price part of the fund return and keeps that path paired
// with the published rate path, including when scenario 12 is selected.
func TestGOESPriceOnlyPairsPublishedScenarios(t *testing.T) {
	for _, tc := range []struct {
		kind      string
		published []int
	}{
		{"exclusion_test", []int{2, 12}},
		{"scenario_12", []int{12}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			cfg, err := goesConfig(t, goesExcl, tc.kind, "funds: {SP500: Large Cap}\n")
			if err != nil {
				t.Fatal(err)
			}
			source, err := os.Open(cfg.GOES.File)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(source).ReadAll()
			source.Close()
			if err != nil {
				t.Fatal(err)
			}
			var priceOnly strings.Builder
			w := csv.NewWriter(&priceOnly)
			for _, row := range rows {
				var cells []string
				for col, heading := range rows[0] {
					if strings.HasSuffix(heading, " Income") {
						continue
					}
					cells = append(cells, row[col])
				}
				if err := w.Write(cells); err != nil {
					t.Fatal(err)
				}
			}
			w.Flush()
			if err := w.Error(); err != nil {
				t.Fatal(err)
			}
			cfg.GOES.File = filepath.Join(t.TempDir(), "price_only_20261130.csv")
			if err := os.WriteFile(cfg.GOES.File, []byte(priceOnly.String()), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := scanGOES(cfg.GOES.File, false); err == nil || !strings.Contains(err.Error(), "no Income column") {
				t.Fatalf("a total-return import should require income columns: %v", err)
			}
			cfg.GOES.PriceOnly = true
			out, err := Run(context.Background(), cfg, Options{Workers: 1})
			if err != nil {
				t.Fatal(err)
			}
			lev, err := scenarios.LoadIndexLevels(out.Index)
			if err != nil {
				t.Fatal(err)
			}
			rates, err := scenarios.LoadInterestRates(out.Interest)
			if err != nil {
				t.Fatal(err)
			}
			cells := goesCells(t, goesExcl)
			for _, n := range tc.published {
				k := n - 1
				if tc.kind == "scenario_12" {
					k = 0
				}
				row := cells[[2]int{n, 1}]
				price, _ := strconv.ParseFloat(row["Large Cap Price"], 64)
				rate, _ := strconv.ParseFloat(row["US Treasury 1 Month Yield - Coupon"], 64)
				if got := lev.Scenarios[k].Levels[1][0]; math.Abs(got-(1+price)) > 1e-10 {
					t.Errorf("published scenario %d has level %.10g, want %.10g", n, got, 1+price)
				}
				if got := rates.Scenarios[k].Rates[1][0]; math.Abs(got-rate) > 1e-10 {
					t.Errorf("published scenario %d has rate %.10g, want %.10g", n, got, rate)
				}
			}
		})
	}
}
