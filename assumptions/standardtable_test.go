package assumptions

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// writeStd writes a table file in a test's folder.
func writeStd(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// byYearCSV is a table by issue age (40 and 45) and policy year (1 and 3):
// 100 × the issue age's place + the year.
const byYearCSV = "issue_age,policy_year,rate\n40,1,1\n40,3,3\n45,1,11\n45,3,13\n"

// Each standard table input reads its table at its edges by the rules its
// field declares (TB5): rows step (a gap reads the row before it), and
// outside the rows each index holds, stops the run or reads 0.
func TestStandardTableEdges(t *testing.T) {
	t.Run("premium rates", func(t *testing.T) { // issue age: stop; policy year: holds
		tbl, err := LoadPremiumRateCSV(writeStd(t, "p.csv", byYearCSV))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			age  int
			want []float64
		}{{40, []float64{1, 1, 3}}, {42, []float64{1, 1, 3}}, {45, []float64{11, 11, 13}}} {
			row, err := tbl.Rates("premium.rate_table", Policy{IssueAge: c.age})
			if err != nil || !floatsEqual(row, c.want) || row.At(9) != c.want[2] {
				t.Errorf("issue age %d: %v (%v), want %v, the last held", c.age, row, err, c.want)
			}
		}
		for _, age := range []int{39, 46} {
			if _, err := tbl.Rates("premium.rate_table", Policy{IssueAge: age}); err == nil || !strings.Contains(err.Error(), "its issue ages are 40 to 45") {
				t.Errorf("issue age %d: %v, want the run stopped", age, err)
			}
		}
	})
	t.Run("surrender charges", func(t *testing.T) { // issue age: stop; policy year: 0 outside
		tbl, err := LoadSurrenderChargeCSV(writeStd(t, "sc.csv", byYearCSV))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			age, year int
			want      float64
			ok        bool
		}{{40, 1, 1, true}, {40, 2, 1, true}, {44, 3, 3, true}, {45, 3, 13, true}, {45, 4, 0, true}, {40, 0, 0, true}, {39, 1, 0, false}, {46, 1, 0, false}} {
			if x, ok := tbl.Per1000(c.age, c.year); x != c.want || ok != c.ok {
				t.Errorf("(%d, %d): %v %v, want %v %v", c.age, c.year, x, ok, c.want, c.ok)
			}
		}
	})
	t.Run("minimum premiums", func(t *testing.T) { // issue age: stop; policy year: holds
		tbl, err := LoadMinimumPremiumCSV(writeStd(t, "m.csv", byYearCSV))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			age, year int
			want      float64
			ok        bool
		}{{40, 2, 1, true}, {43, 9, 3, true}, {45, 1, 11, true}, {39, 1, 0, false}, {46, 1, 0, false}} {
			if x, ok := tbl.Per1000(c.age, c.year); x != c.want || ok != c.ok {
				t.Errorf("(%d, %d): %v %v, want %v %v", c.age, c.year, x, ok, c.want, c.ok)
			}
		}
	})
	scaleEdges := func(t *testing.T, s *DividendScale) {
		t.Helper()
		for _, c := range []struct {
			age, year int
			want      float64
			err       string
		}{{40, 2, 1, ""}, {44, 3, 3, ""}, {45, 1, 11, ""}, {39, 1, 0, "has no issue age 39 (it has 40 to 45)"}, {46, 1, 0, "has no issue age 46"}, {40, 4, 0, "has no policy year 4 (it has 1 to 3)"}} {
			x, err := s.Per1000(c.age, c.year)
			if c.err == "" && (err != nil || x != c.want) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Errorf("(%d, %d): %v %v, want %v %q", c.age, c.year, x, err, c.want, c.err)
			}
		}
	}
	t.Run("dividend scale", func(t *testing.T) { // both: stop
		s, err := LoadDividendScaleCSV(writeStd(t, "d.csv", byYearCSV))
		if err != nil {
			t.Fatal(err)
		}
		scaleEdges(t, s)
	})
	t.Run("PUA scale and reserve table", func(t *testing.T) { // both: stop, as the scale
		for _, spec := range []*stdSpec{puaScaleSpec, reserveTableSpec} {
			s, err := readScaleTable(writeStd(t, "d.csv", byYearCSV), spec)
			if err != nil {
				t.Fatal(err)
			}
			scaleEdges(t, s)
		}
	})
	ageEdges := func(t *testing.T, r *AgeRates, kind string) {
		t.Helper()
		for _, c := range []struct {
			age  int
			want float64
			err  string
		}{{40, 0.1, ""}, {42, 0.1, ""}, {45, 0.2, ""}, {39, 0, "has no " + kind + " 39 (it has 40 to 45)"}, {46, 0, "has no " + kind + " 46"}} {
			x, err := r.Rate(c.age)
			if c.err == "" && (err != nil || x != c.want) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Errorf("%s %d: %v %v, want %v %q", kind, c.age, x, err, c.want, c.err)
			}
		}
	}
	t.Run("PUA rates and the PUA scale by attained age", func(t *testing.T) { // attained age: stop
		p := writeStd(t, "a.csv", "attained_age,rate\n40,0.1\n45,0.2\n")
		r, err := LoadAgeRatesCSV(p, "PUA purchase rate table", true, 1)
		if err != nil {
			t.Fatal(err)
		}
		ageEdges(t, r, "attained age")
		if r, err = loadAgeRates(p, puaScaleAgeSpec, nil); err != nil {
			t.Fatal(err)
		}
		ageEdges(t, r, "attained age")
	})
	t.Run("net premium table", func(t *testing.T) { // issue age: stop
		r, err := LoadNetPremiumCSV(writeStd(t, "np.csv", "issue_age,rate\n40,0.1\n45,0.2\n"))
		if err != nil {
			t.Fatal(err)
		}
		ageEdges(t, r, "issue age")
	})
	t.Run("corridor", func(t *testing.T) { // attained age: holds
		c, err := LoadCorridorCSV(writeStd(t, "c.csv", "attained_age,rate\n40,2.5\n45,2\n"))
		if err != nil {
			t.Fatal(err)
		}
		if c.StartAge != 40 || !floatsEqual(c.Factors, []float64{2.5, 2.5, 2.5, 2.5, 2.5, 2}) {
			t.Errorf("corridor %d %v, want ages 40 to 45 stepping", c.StartAge, c.Factors)
		}
		if FieldOutside(corridorSpec.field) != nil {
			t.Error("the corridor declares a rule past its rows; it holds (the engine reads the nearest age)")
		}
	})
	t.Run("bonus cash values", func(t *testing.T) { // the one index: holds
		c, err := LoadBonusCashValuesCSV(writeStd(t, "b.csv", "years_to_maturity,rate\n0,1\n5,0.8\n"))
		if err != nil {
			t.Fatal(err)
		}
		for k, want := range map[int]float64{-1: 1, 0: 1, 3: 1, 5: 0.8, 9: 0.8} {
			if x := c.Rate(k); x != want || c.By != IndexYearsToMaturity {
				t.Errorf("%d years to maturity: %v by %s, want %v", k, x, c.By, want)
			}
		}
		if _, err := LoadBonusCashValuesCSV(writeStd(t, "b2.csv", "years_to_maturity,attained_age,rate\n0,40,1\n")); err != nil {
			t.Errorf("two indexes: %v", err)
		}
	})
	t.Run("GLWB withdrawal table", func(t *testing.T) { // both: hold
		w, err := LoadGLWBWithdrawalTable(writeStd(t, "w.csv", "attained_age,years_waited,rate\n60,0,0.04\n60,5,0.05\n65,0,0.045\n65,5,0.055\n"))
		if err != nil {
			t.Fatal(err)
		}
		p := &PolicyGLWB{withdrawals: w.grid}
		for _, c := range []struct {
			age, waited int
			want        float64
		}{{60, 0, 0.04}, {62, 4, 0.04}, {64, 5, 0.05}, {65, 9, 0.055}, {50, 0, 0.04}, {80, 2, 0.045}} {
			if x := p.Withdrawal(c.age, c.waited); x != c.want {
				t.Errorf("(%d, %d): %v, want %v", c.age, c.waited, x, c.want)
			}
		}
	})
	t.Run("improvement scale", func(t *testing.T) { // both: hold
		s, err := ReadImprovementScaleCSV("s.csv", strings.NewReader("attained_age,calendar_year,rate\n60,2020,0.01\n60,2022,0.03\n65,2020,0.02\n65,2022,0.04\n"))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			age, year int
			want      float64
		}{{60, 2020, 0.01}, {60, 2021, 0.01}, {63, 2022, 0.03}, {65, 2030, 0.04}, {50, 2000, 0.01}, {90, 2021, 0.02}} {
			if x := s.Rate(c.age, c.year); x != c.want {
				t.Errorf("(%d, %d): %v, want %v", c.age, c.year, x, c.want)
			}
		}
	})
}

// floatsEqual reports whether two lists are the same.
func floatsEqual(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A file in an input's old layout is refused, naming the file and the
// columns it should have (TB5): no file is read in a layout of its own.
func TestStandardTableOldLayoutRefused(t *testing.T) {
	for _, c := range []struct {
		name, body, want string
		load             func(string) error
	}{
		{"premium rates", "issue_age,py1,py2\n40,1,2\n", "issue_age, policy_year and rate", func(p string) error { _, err := LoadPremiumRateCSV(p); return err }},
		{"surrender charges", "issue_age,1,2\n40,10,5\n", "issue_age, policy_year and rate", func(p string) error { _, err := LoadSurrenderChargeCSV(p); return err }},
		{"minimum premiums", "issue_age,1\n40,10\n", "issue_age, policy_year and rate", func(p string) error { _, err := LoadMinimumPremiumCSV(p); return err }},
		{"dividend scale", "sex,issue_age,1,2\nM,40,1,2\n", "issue_age, policy_year and rate", func(p string) error { _, err := LoadDividendScaleCSV(p); return err }},
		{"PUA scale", "issue_age,1,2\n40,1,2\n", "issue_age, policy_year and rate", func(p string) error { _, err := readScaleTable(p, puaScaleSpec); return err }},
		{"reserve table", "issue_age,1,2\n40,1,2\n", "issue_age, policy_year and rate", func(p string) error { _, err := readScaleTable(p, reserveTableSpec); return err }},
		{"net premium table", "age,np\n40,1\n", "issue_age and rate", func(p string) error { _, err := LoadNetPremiumCSV(p); return err }},
		{"PUA rates", "age,purchase\n40,0.5\n", "attained_age and rate", func(p string) error { _, err := LoadAgeRatesCSV(p, "PUA purchase rate table", true, 1); return err }},
		{"corridor", "age,factor\n40,2.5\n", "attained_age and rate", func(p string) error { _, err := LoadCorridorCSV(p); return err }},
		{"bonus cash values", "years_to_maturity,cv\n0,1\n", "years_to_maturity or attained_age, and rate", func(p string) error { _, err := LoadBonusCashValuesCSV(p); return err }},
		{"GLWB withdrawal table", "age,0,1\n65,0.05,0.06\n", "attained_age, years_waited and rate", func(p string) error { _, err := LoadGLWBWithdrawalTable(p); return err }},
		{"improvement scale", "age,male,female\n60,0.01,0.02\n", "attained_age, calendar_year and rate", func(p string) error { _, err := LoadImprovementScaleCSV(p); return err }},
	} {
		p := writeStd(t, "old.csv", c.body)
		err := c.load(p)
		if err == nil || !strings.Contains(err.Error(), p+" uses the old layout: give its rows as "+c.want+" columns") {
			t.Errorf("%s: %v, want the old layout refused, naming %s", c.name, err, c.want)
		}
	}
}

// A policy whose key columns find no row in a standard table runs at the
// input's blank meaning (TB D10) and is counted, one note per table: the
// table's key columns are any in-force field.
func TestStandardTableMissesCounted(t *testing.T) {
	sc, err := LoadSurrenderChargeCSV(writeStd(t, "sc.csv", "plan_code,issue_age,policy_year,rate\nUL1,40,1,10\n"))
	if err != nil {
		t.Fatal(err)
	}
	u := &UniversalLife{SurrenderCharge: Flat(sc).Named("universal_life.surrender_charge_per_1000.table")}
	attrs := AttributeUsesOf(u)
	m := attrs.TableMisses()
	hit, miss := Policy{PlanCode: "UL1", IssueAge: 40}, Policy{PlanCode: "UL2", IssueAge: 40}
	if m == nil || m.Add(hit, "A") || !m.Add(miss, "B") {
		t.Fatalf("misses: %v", m)
	}
	if n := m.Notes(); len(n) != 1 || !strings.Contains(n[0], "sc.csv: 1 record has no row (plan_code UL2); it ran at the default.") {
		t.Errorf("notes %q", n)
	}
	b, _ := sc.For(miss)
	if x, ok := b.Per1000(40, 1); x != 0 || !ok {
		t.Errorf("a policy with no row: %v %v, want no surrender charge", x, ok)
	}
}

// Every standard table spec is listed among the standard inputs (its
// field's declaration reaches the GUI through StandardInputOf): each
// stdSpecOf call in the package's sources is one listed spec.
func TestStandardInputsListed(t *testing.T) {
	n := 0
	for _, in := range standardInputs {
		n += len(in.specs)
		for _, s := range in.specs {
			if s == nil || len(s.indexes) == 0 {
				t.Errorf("%s: a spec with no indexes", in.id)
			}
		}
	}
	// The keys naming each (the GUI's), and the select-and-ultimate tables'
	// keys, which name none.
	for key, id := range map[string]string{
		"premium.rate_table": "premium_rates", "dividends.scale.table": "dividend_scale", "dividends.pua_scale.table": "pua_scale",
		"dividends.interest_adjustment.base.table": "reserve_table", "dividends.interest_adjustment.base.net_premium.table": "net_premium_table",
		"account_value.contract.glwb[0].withdrawal_pct_table": "glwb_withdrawal", "fixed_indexed_annuity.contract.glwb.withdrawal_pct_table": "glwb_withdrawal",
		"mortality.improvement.scale": "improvement_scale", "universal_life.surrender_charge_per_1000.table": "surrender_charges",
		"indexed_universal_life.surrender_charge_per_1000.table": "surrender_charges", "interest_sensitive_whole_life.surrender_charge_per_1000.table": "surrender_charges",
		"universal_life.corridor": "corridor", "universal_life.secondary_guarantees[1].minimum_premium_annual.table": "minimum_premiums",
		"dividends.bonus.cash_value_rate.table": "bonus_cash_values", "dividends.pua_purchase_rate.table": "pua_rates",
		"interest_sensitive_whole_life.pua_cash_value_rate.table": "pua_rates",
		"mortality.table": "", "universal_life.coi.table": "", "universal_life.coi.guaranteed_table": "", "treaty.rates": "",
	} {
		got, ok := StandardInputOf(key)
		if ok != (id != "") || got.ID != id {
			t.Errorf("%s: %q %v, want %q", key, got.ID, ok, id)
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	call := regexp.MustCompile(`= stdSpecOf\(`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		calls += len(call.FindAll(b, -1))
	}
	if calls != n {
		t.Errorf("%d standard table specs in the sources, %d listed in standardInputs", calls, n)
	}
}

// A moved key takes the rate table keys' mapping form, {file, between}
// (TB5): with between: interpolate a table reads linearly between its rows
// along its issue age (or attained age); a plain file name reads stepping,
// as always. Rule lists' values take it too, and a key naming one table
// (a corridor).
func TestStandardTableInterpolate(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("rates.csv", byYearCSV)
	write("c.csv", "attained_age,rate\n40,2.5\n50,1.5\n")
	load := func(body string) *Basis {
		t.Helper()
		p := writeBasis(t, validYAML+body)
		for _, name := range []string{"rates.csv", "c.csv"} {
			raw, _ := os.ReadFile(filepath.Join(dir, name))
			if err := os.WriteFile(filepath.Join(filepath.Dir(p), name), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		b, err := LoadBasis(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	rates := func(b *Basis, age int) []float64 {
		t.Helper()
		pb, err := b.For(Policy{IssueAge: age, PlanCode: "A"})
		if err != nil {
			t.Fatal(err)
		}
		return pb.Premium.RatePer1000
	}
	step := load("premium: {type: rate_per_1000, rate_table: rates.csv}\n")
	interp := load("premium: {type: rate_per_1000, rate_table: {file: rates.csv, between: interpolate}}\n")
	ruled := load("premium:\n  type: rate_per_1000\n  rate_table:\n    - {plan: A, value: {file: rates.csv, between: interpolate}}\n    - {value: rates.csv}\n")
	for _, c := range []struct {
		age        int
		step, line []float64
	}{{40, []float64{1, 1, 3}, []float64{1, 1, 3}}, {42, []float64{1, 1, 3}, []float64{5, 5, 7}}, {45, []float64{11, 11, 13}, []float64{11, 11, 13}}} {
		if got := rates(step, c.age); !floatsEqual(got, c.step) {
			t.Errorf("step, issue age %d: %v, want %v", c.age, got, c.step)
		}
		if got := rates(interp, c.age); !floatsEqual(got, c.line) {
			t.Errorf("interpolate, issue age %d: %v, want %v", c.age, got, c.line)
		}
		if got := rates(ruled, c.age); !floatsEqual(got, c.line) {
			t.Errorf("a rule's {file, between}, issue age %d: %v, want %v", c.age, got, c.line)
		}
	}
	if _, err := LoadPremiumRateCSV(encodeTableRef(filepath.Join(dir, "rates.csv"), "interpolate")); err != nil {
		t.Error(err)
	}
	c, err := LoadCorridorCSV(encodeTableRef(filepath.Join(dir, "c.csv"), "interpolate"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Factors[5] != 2 || c.Table != filepath.Join(dir, "c.csv") {
		t.Errorf("corridor interpolated: %v (%s), want 2 at 45", c.Factors, c.Table)
	}
	var r tableRef
	for _, bad := range []string{"{file: x.csv, between: spline}", "{file: x.csv, how: interpolate}", "{between: interpolate}"} {
		if err := yamlx.Decode([]byte(bad), &r); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
	if err := yamlx.Decode([]byte("{file: x.csv, between: interpolate}"), &r); err != nil || string(r) != "x.csv\x00interpolate" {
		t.Errorf("tableRef %q %v", r, err)
	}
	// Interpolate on a table with no age to read along is refused.
	write("y.csv", "policy_year,rate\n1,5\n2,4\n")
	if _, err := LoadSurrenderChargeCSV(encodeTableRef(filepath.Join(dir, "y.csv"), "interpolate")); err == nil || !strings.Contains(err.Error(), "between: interpolate reads between the rows' attained or issue ages") {
		t.Errorf("interpolate with no age: %v", err)
	}
}

// Only a key declared a table (its field's type, tableRef) takes {file,
// between}: any other text key refuses the mapping with the plain decode
// error it always gave, and no message shows the separator the mapping is
// carried in (TB5).
func TestTableRefOnlyOnTableKeys(t *testing.T) {
	for _, body := range []string{"premium: {mode: {file: monthly}}\n", "premium: {mode: {file: monthly, between: interpolate}}\n",
		"premium:\n  mode:\n    - {plan: A, value: {file: monthly}}\n    - {value: annual}\n"} {
		_, err := LoadBasis(writeBasis(t, validYAML+body))
		if err == nil || !strings.Contains(err.Error(), "premium.mode") || strings.Contains(err.Error(), "\x00") {
			t.Errorf("%q: %v, want the mapping refused on a key that is no table", body, err)
		}
	}
	// A table key's errors name its file alone.
	p := writeBasis(t, validYAML+"premium: {type: rate_per_1000, rate_table: {file: missing.csv, between: interpolate}}\n")
	if _, err := LoadBasis(p); err == nil || !strings.Contains(err.Error(), "missing.csv") || strings.Contains(err.Error(), "\x00") {
		t.Errorf("a missing table in the mapping form: %v", err)
	}
}

// A base whose table key gives {file, between} is extended from another
// folder: its file is rewritten as any path is (PathKeys' .file keys).
func TestTableRefExtends(t *testing.T) {
	base := writeBasis(t, validYAML+"premium: {type: rate_per_1000, rate_table: {file: rates.csv, between: interpolate}}\n")
	if err := os.WriteFile(filepath.Join(filepath.Dir(base), "rates.csv"), []byte(byYearCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(t.TempDir(), "sub", "child.yaml")
	os.MkdirAll(filepath.Dir(child), 0o755)
	rel, _ := filepath.Rel(filepath.Dir(child), base)
	if err := os.WriteFile(child, []byte("extends: "+filepath.ToSlash(rel)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{IssueAge: 42})
	if err != nil || !floatsEqual(pb.Premium.RatePer1000, []float64{5, 5, 7}) {
		t.Errorf("extended {file, between}: %v %v, want the interpolated row", pb.Premium.RatePer1000, err)
	}
}

// A rate inside an age table allocates nothing (Rate puts the index's name
// in words only for the error outside it): it runs per policy month, as
// the increased SA's cash value on an ISWL line.
func TestAgeRatesRateAllocatesNothing(t *testing.T) {
	r, err := LoadAgeRatesCSV(writeStd(t, "a.csv", "attained_age,rate\n40,0.1\n45,0.2\n"), "PUA purchase rate table", true, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(100, func() {
		if _, err := r.Rate(42); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatalf("Rate inside the table: %v allocations, want 0", n)
	}
}
