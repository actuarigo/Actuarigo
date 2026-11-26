package assets

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TB1b: tables on asset class keys are read, a holding with no row runs at
// the key's blank, and a table may step along a holding index.

// tablesDir is the folder of TB1b's class files and tables.
const tablesDir = "../testdata/assets/tables"

// tablePool loads a one-class pool of the bond rows on the class file
// (under tablesDir; "" for none), class type typ ("" from the format).
func tablePool(t *testing.T, class, typ, record, head, rows string) (*Config, error) {
	t.Helper()
	d := newPoolDir(t)
	port := d.write("port.yaml", "format_version: 3\nratings: {scheme: letters}\ndefaults: {method: par_decrement}\n")
	assume := ""
	if class != "" {
		assume = filepath.Join(tablesDir, class)
	}
	p := PortfolioSpec{Name: "p", Assumptions: port, Classes: []ClassSpec{{Name: "k", Type: typ, Holdings: d.holdings("h", record, head+rows), Assumptions: assume}}}
	return LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
}

func mustPool(t *testing.T, class, typ, record, head, rows string) *Config {
	t.Helper()
	c, err := tablePool(t, class, typ, record, head, rows)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// projectPool projects the pool for months months.
func projectPool(t *testing.T, c *Config, months int) *Result {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: poolVal, Months: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const twoBonds = bondA + bondB // A1 rated A, B1 rated BBB

// The AC3a repro, both directions: investment_expense and defaults.rate
// from a table give the results of the same values as holding rules, and
// not the results of the key deleted.
func TestClassTableIsRead(t *testing.T) {
	for _, k := range []struct{ table, rules string }{{"expense_table.yaml", "expense_rules.yaml"}, {"default_table.yaml", "default_rules.yaml"}} {
		t.Run(k.table, func(t *testing.T) {
			table := projectPool(t, mustPool(t, k.table, "", RecordBondHoldings, bondHead, twoBonds), 60)
			rules := projectPool(t, mustPool(t, k.rules, "", RecordBondHoldings, bondHead, twoBonds), 60)
			none := projectPool(t, mustPool(t, "", "", RecordBondHoldings, bondHead, twoBonds), 60)
			if !reflect.DeepEqual(table.NetInvestmentIncome, rules.NetInvestmentIncome) || !reflect.DeepEqual(table.InvestmentExpenses, rules.InvestmentExpenses) || !reflect.DeepEqual(table.DefaultLosses, rules.DefaultLosses) {
				t.Fatal("the table's results differ from the same values as rules")
			}
			if reflect.DeepEqual(table.NetInvestmentIncome, none.NetInvestmentIncome) {
				t.Fatal("the table's results are the key deleted's: the table was not read")
			}
		})
	}
}

// A table file that does not exist stops the run with the standard
// message, said alone.
func TestClassTableMissingFile(t *testing.T) {
	_, err := tablePool(t, "missing_table.yaml", "", RecordBondHoldings, bondHead, bondA)
	if err == nil || !strings.Contains(err.Error(), "no_such_table.csv cannot be found") || strings.Contains(err.Error(), "investment_expense: the file") {
		t.Fatalf("got %v", err)
	}
}

// A holding with no row in the table runs at the key's blank (as with the
// key absent), and the load says so.
func TestClassTableNoRowRunsAtBlank(t *testing.T) {
	c := mustPool(t, "expense_a_only.yaml", "", RecordBondHoldings, bondHead, bondB)
	none := mustPool(t, "", "", RecordBondHoldings, bondHead, bondB)
	if r, n := projectPool(t, c, 120), projectPool(t, none, 120); !reflect.DeepEqual(r.NetInvestmentIncome, n.NetInvestmentIncome) || !reflect.DeepEqual(r.InvestmentExpenses, n.InvestmentExpenses) {
		t.Fatal("a holding with no row differs from the key absent")
	}
	want := "expense_a_only.csv: 1 holding has no row (rating BBB); it ran at the default."
	if !hasSuffix(c.Warnings, want) {
		t.Fatalf("warnings %q, want %q", c.Warnings, want)
	}
	m := c.Pool.Portfolios[0].Classes[0].TableMisses
	if len(m) != 1 || m[0].Missing != 1 || m[0].Combos[0].Combo != "rating BBB" || m[0].Combos[0].IDs[0] != "B1" {
		t.Fatalf("table misses %+v", m)
	}
}

func hasSuffix(xs []string, suffix string) bool {
	for _, x := range xs {
		if strings.HasSuffix(x, suffix) {
			return true
		}
	}
	return false
}

// bondByID is the pool's holding id.
func bondByID(t *testing.T, c *Config, id string) *Bond {
	t.Helper()
	for i := range c.Bonds {
		if c.Bonds[i].ID == id {
			return &c.Bonds[i]
		}
	}
	t.Fatalf("no holding %s", id)
	return nil
}

// checkMonths checks f in each month given.
func checkMonths(t *testing.T, what string, f func(int) float64, want map[int]float64) {
	t.Helper()
	for m, w := range want {
		if got := f(m); !near(got, w, 1e-12) {
			t.Errorf("%s month %d: %v, want %v", what, m, got, w)
		}
	}
}

// Years to maturity: A1 matures 2031-08-31, 66 months after month 1's end
// (5.5 years); a row applies from its value (5 at month 7, 60 months left)
// until the next (below 5 from month 8), the first row before it, the last
// past the end (C1, 2040), and interpolated linearly between rows.
func TestClassTableYearsToMaturity(t *testing.T) {
	rows := bondA + "C1,fixed,1000000,1000000,1000000,0.05,2,2040-01-31,A\nD1,fixed,1000000,1000000,1000000,0.05,2,2026-07-31,A\n"
	c := mustPool(t, "expense_ytm_step.yaml", "", RecordBondHoldings, bondHead, rows)
	a, cc, d := bondByID(t, c, "A1"), bondByID(t, c, "C1"), bondByID(t, c, "D1")
	checkMonths(t, "A1", func(m int) float64 { return c.expenseAt(a, m) }, map[int]float64{1: 0.002, 7: 0.002, 8: 0.001, 66: 0.001})
	checkMonths(t, "C1", func(m int) float64 { return c.expenseAt(cc, m) }, map[int]float64{1: 0.003})
	checkMonths(t, "D1", func(m int) float64 { return c.expenseAt(d, m) }, map[int]float64{1: 0.001}) // 5 months: before the first row
	ci := mustPool(t, "expense_ytm_interpolate.yaml", "", RecordBondHoldings, bondHead, rows)
	ai, di := bondByID(t, ci, "A1"), bondByID(t, ci, "D1")
	checkMonths(t, "A1 interpolated", func(m int) float64 { return ci.expenseAt(ai, m) }, map[int]float64{1: 0.002 + 0.001*0.5/5, 7: 0.002, 19: 0.001 + 0.001*(48.0/12-1)/4})
	checkMonths(t, "D1 interpolated", func(m int) float64 { return ci.expenseAt(di, m) }, map[int]float64{1: 0.001})
	// Each holding reads its own clock: A1 and C1 share the row, not the rate.
	if c.expenseAt(a, 1) == c.expenseAt(cc, 1) {
		t.Fatal("two holdings on one row with different clocks read one rate")
	}
	// The month's expense is the indexed rate on book value.
	r := projectPool(t, mustPool(t, "expense_ytm_step.yaml", "", RecordBondHoldings, bondHead, bondA), 8)
	flat := projectPool(t, mustPool(t, "", "", RecordBondHoldings, bondHead, bondA), 8)
	if !near(r.InvestmentExpenses[0], 0.002/12*980000, 1e-9) || r.InvestmentExpenses[0] == flat.InvestmentExpenses[0] {
		t.Fatalf("month 1 expense %v", r.InvestmentExpenses[0])
	}
}

// defaults.rate by years to maturity, by rating: the month's default rate
// steps with the holding's remaining term.
func TestClassTableDefaultsByYTM(t *testing.T) {
	c := mustPool(t, "default_ytm.yaml", "", RecordBondHoldings, bondHead, bondA)
	a := bondByID(t, c, "A1")
	checkMonths(t, "A1", func(m int) float64 { return c.annualDefaultAt(a, m) }, map[int]float64{1: 0.004, 7: 0.004, 8: 0.001})
	if !c.defaultsVary(a) {
		t.Fatal("an indexed default rate is not read month by month")
	}
	r := projectPool(t, c, 24)
	if x := r.DefaultLosses[0] / r.DefaultLosses[7]; x < 3.9 || x > 4.1 { // 0.004 in month 1, 0.001 in month 8, on nearly the same book
		t.Fatalf("default losses month 1 %v, month 8 %v", r.DefaultLosses[0], r.DefaultLosses[7])
	}
}

// Time held counts whole years from purchase_date (blank: the valuation
// date); projection and calendar years as their names say.
func TestClassTableTimeHeldAndYears(t *testing.T) {
	head := strings.TrimSuffix(bondHead, "\n") + ",purchase_date\n"
	rows := "A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,2024-03-15\nA2,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,\n"
	c := mustPool(t, "expense_time_held.yaml", "", RecordBondHoldings, head, rows)
	a1, a2 := bondByID(t, c, "A1"), bondByID(t, c, "A2")
	if got := a1.PurchaseDate(); !got.Equal(time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("purchase date %v", got)
	}
	checkMonths(t, "A1", func(m int) float64 { return c.expenseAt(a1, m) }, map[int]float64{1: 0.002, 2: 0.003, 100: 0.003})
	checkMonths(t, "A2", func(m int) float64 { return c.expenseAt(a2, m) }, map[int]float64{1: 0.001, 12: 0.001, 13: 0.002, 25: 0.003})
	py := mustPool(t, "expense_projection_year.yaml", "", RecordBondHoldings, bondHead, bondA)
	checkMonths(t, "projection year", func(m int) float64 { return py.expenseAt(bondByID(t, py, "A1"), m) }, map[int]float64{1: 0.001, 12: 0.001, 13: 0.002, 60: 0.002})
	cy := mustPool(t, "expense_calendar_year.yaml", "", RecordBondHoldings, bondHead, bondA)
	checkMonths(t, "calendar year", func(m int) float64 { return cy.expenseAt(bondByID(t, cy, "A1"), m) }, map[int]float64{1: 0.001, 11: 0.001, 12: 0.002, 40: 0.002})
	if _, err := tablePool(t, "expense_time_held.yaml", "", RecordBondHoldings, head, "A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,2026-02-15\n"); err == nil || !strings.Contains(err.Error(), "purchase_date 2026-02-15 is after the valuation date") {
		t.Fatalf("purchase after valuation: %v", err)
	}
}

// Loan age: prepayment.cpr by loan age reads, at each payment date, what
// the same values by loan year (loan age + 1) read; a bond class offers no
// loan age.
func TestClassTableLoanAge(t *testing.T) {
	row := "M1,fixed,1000000,990000,980000,0.055,12,2024-06-30,2034-06-30,360,0,cm2,office,0.6\n"
	byAge := mustPool(t, "cpr_loan_age.yaml", "", RecordMortgageHoldings, mortgageHead, row)
	byYear := mustPool(t, "cpr_by_loan_year.yaml", "", RecordMortgageHoldings, mortgageHead, row)
	ma, my := bondByID(t, byAge, "M1").Mortgage, bondByID(t, byYear, "M1").Mortgage
	for m := 1; m <= 120; m++ {
		d := addMonths(poolVal, m)
		if a, y := ma.cprIn(d), my.cprIn(d); a != y {
			t.Fatalf("month %d: by loan age %v, by loan year %v", m, a, y)
		}
	}
	none := mustPool(t, "", "", RecordMortgageHoldings, mortgageHead, row)
	if r, y, n := projectPool(t, byAge, 120), projectPool(t, byYear, 120), projectPool(t, none, 120); !reflect.DeepEqual(r.NetInvestmentIncome, y.NetInvestmentIncome) || !reflect.DeepEqual(r.Principal, y.Principal) || reflect.DeepEqual(r.Principal, n.Principal) {
		t.Fatal("prepayment by loan age differs from by loan year, or neither prepays")
	}
	if _, err := tablePool(t, "cpr_loan_age.yaml", ClassBonds, RecordBondHoldings, bondHead, bondA); err != nil {
		t.Fatalf("loan age on bonds without an origination date: %v", err)
	}
}

// Which keys and class types take which index.
func TestClassTableIndexChecks(t *testing.T) {
	if _, err := tablePool(t, "threshold_indexed.yaml", "", RecordBondHoldings, bondHead, bondA); err != nil {
		t.Fatalf("calls.threshold with an index: %v", err)
	}
	if got := ClassIndexes(ClassCLO); !reflect.DeepEqual(got, ClassIndexes(ClassBonds)) || len(got) != len(assumptions.HoldingIndexes) {
		t.Fatalf("a structured class offers %v", got)
	}
	if KeyIndexes("calls.threshold", ClassBonds) != nil || len(KeyIndexes("defaults.rate", ClassCML)) != len(assumptions.HoldingIndexes) {
		t.Fatal("key indexes")
	}
}

// The holding's indexes on its clock, against dates.
func TestHoldingClock(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	k := holdingClock{val: val, origin: time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC), maturity: time.Date(2031, 1, 31, 0, 0, 0, 0, time.UTC), bought: val}
	for _, c := range []struct {
		index string
		d     time.Time
		want  float64
	}{
		{assumptions.IndexLoanAge, time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC), 1}, // the second anniversary: still in loan year 2
		{assumptions.IndexLoanAge, time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC), 2},
		{assumptions.IndexYearsToMaturity, time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 5},
		{assumptions.IndexYearsToMaturity, time.Date(2031, 3, 31, 0, 0, 0, 0, time.UTC), 0},
		{assumptions.IndexTimeHeld, time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), 0},
		{assumptions.IndexTimeHeld, time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC), 1},
		{assumptions.IndexProjectionYear, time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), 1},
		{assumptions.IndexProjectionYear, time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC), 2},
		{assumptions.IndexCalendarYear, time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC), 2027},
	} {
		if got := k.at(c.index, c.d); got != c.want {
			t.Errorf("%s at %s: %v, want %v", c.index, c.d.Format("2006-01-02"), got, c.want)
		}
	}
	var b Bond
	for _, d := range []time.Time{time.Date(1969, 12, 31, 0, 0, 0, 0, time.UTC), time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), time.Date(1901, 3, 1, 0, 0, 0, 0, time.UTC)} {
		b.setPurchaseDate(d)
		if b.bought == 0 || !b.PurchaseDate().Equal(d) {
			t.Errorf("purchase date %v kept as %d, read %v", d, b.bought, b.PurchaseDate())
		}
	}
}

// A holdings table's errors: a policy field, a rating not in the scheme, a
// value its key's check refuses, interpolation off years to maturity, two
// indexes; and a holdings attribute column is matched as a rule's is.
func TestClassTableErrors(t *testing.T) {
	load := func(csv, key, attrRows string, attrs ...string) (*Config, error) {
		d := newPoolDir(t)
		d.write("t.csv", csv)
		port := d.write("port.yaml", "format_version: 3\nratings: {scheme: letters}\ndefaults: {method: par_decrement}\n")
		cls := d.write("cls.yaml", "format_version: 3\n"+key+"\n")
		head, rows := bondHead, bondA
		if attrRows != "" {
			head, rows = strings.TrimSuffix(bondHead, "\n")+",issuer_type\n", attrRows
		}
		p := PortfolioSpec{Name: "p", Assumptions: port, Classes: []ClassSpec{{Name: "k", Holdings: d.holdings("h", RecordBondHoldings, head+rows, attrs...), Assumptions: cls}}}
		return LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	}
	for name, c := range map[string]struct{ csv, key, want string }{
		"policy field":  {"sex,value\nM,0.001\n", "investment_expense: {from_table: t.csv}", "sex is a policy field; a holdings table's columns are kind, rating, sector"},
		"rating":        {"rating,value\nZZZ,0.001\n", "investment_expense: {from_table: t.csv}", `rating "ZZZ"`},
		"check":         {"rating,value\nA,0.9\n", "investment_expense: {from_table: t.csv}", "investment_expense = 0.9 looks wrong"},
		"check along":   {"years_to_maturity,value\n0,0.001\n3,0.9\n", "investment_expense: {from_table: t.csv}", "years_to_maturity 3: investment_expense = 0.9 looks wrong"},
		"interpolate":   {"projection_year,value\n1,0.001\n", "investment_expense: {from_table: t.csv, between: interpolate}", "interpolate reads between the rows of a years_to_maturity or tenor table"},
		"three indexes": {"projection_year,time_held,calendar_year,value\n1,0,2026,0.001\n", "investment_expense: {from_table: t.csv}", "a holdings table steps along one or two indexes"},
		"twice":         {"time_held,value\n1,0.001\n1,0.002\n", "investment_expense: {from_table: t.csv}", "time_held 1 is given twice"},
		"between":       {"rating,value\nA,0.001\n", "investment_expense: {from_table: t.csv, between: sideways}", "between is step"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(c.csv, c.key, ""); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
	// Rating codes in the scheme's form, as a rule's are; an attribute
	// column matched as text.
	c, err := load("rating,issuer_type,value\na,private,0.004\nA,public,0.001\n", "investment_expense: {from_table: t.csv}",
		"A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,private\nA2,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,public\n", "issuer_type")
	if err != nil {
		t.Fatal(err)
	}
	if a1, a2 := bondByID(t, c, "A1"), bondByID(t, c, "A2"); a1.assumed.expense != 0.004 || a2.assumed.expense != 0.001 {
		t.Fatalf("expenses %v, %v", a1.assumed.expense, a2.assumed.expense)
	}
	if _, err := load("rating,issuer_type,value\nA,private,0.004\n", "investment_expense: {from_table: t.csv}", ""); err == nil || !strings.Contains(err.Error(), "issuer_type") {
		t.Fatalf("an attribute the layout does not declare: %v", err)
	}
}
