package projection

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Tables read over time in the engine (TB1a §3, testdata/tableindex/):
// in every month of a policy's projection the engine reads the row at the
// policy's attained age that month (its AttainedAge column, the engine's
// own) and, for a 2-D table, its policy year; and the projection is bit
// for bit the projection of the same rates typed by policy year for the
// policy's issue age.

// tableRow is the rate a test table gives at attained age x and policy
// year y, read independently of the loader: rows by age (and policy
// year), each applying from its index to the next, held at both ends,
// interpolated on age when interp.
func tableRow(rows map[[2]int]float64, x, y int, interp bool) float64 {
	var ages, years []int
	for k := range rows {
		if !containsInt(ages, k[0]) {
			ages = append(ages, k[0])
		}
		if !containsInt(years, k[1]) {
			years = append(years, k[1])
		}
	}
	sort.Ints(ages)
	sort.Ints(years)
	step := func(vals []int, p int) int {
		j := 0
		for i, v := range vals {
			if v <= p {
				j = i
			}
		}
		return j
	}
	i, j := step(ages, x), step(years, y)
	v := rows[[2]int{ages[i], years[j]}]
	if interp && i+1 < len(ages) && x > ages[i] {
		next := rows[[2]int{ages[i+1], years[j]}]
		v += float64(x-ages[i]) / float64(ages[i+1]-ages[i]) * (next - v)
	}
	return v
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func TestTableIndexesInTheEngine(t *testing.T) {
	byAge := map[[2]int]float64{{35, 0}: 0.09, {40, 0}: 0.07, {48, 0}: 0.05, {55, 0}: 0.04, {62, 0}: 0.03}
	byAgeYear := map[[2]int]float64{{35, 1}: 0.12, {35, 5}: 0.08, {50, 1}: 0.10, {50, 5}: 0.06, {65, 1}: 0.07, {65, 5}: 0.04}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(path string) *Engine {
		t.Helper()
		b, err := assumptions.LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(&Line{Product: ProductTerm}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	base, err := filepath.Abs("../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductTerm, "../testdata/inforce/actuarigo_standard.yaml", "../testdata/modelpoints_term.csv")
	for _, c := range []struct {
		basis  string
		rows   map[[2]int]float64
		interp bool
	}{
		{"term_lapse_attained_age.yaml", byAge, false},
		{"term_lapse_interpolate.yaml", byAge, true},
		{"term_lapse_age_policy_year.yaml", byAgeYear, false},
	} {
		e := engine(filepath.Join("../testdata/tableindex", c.basis))
		boundaries, held := 0, 0
		for _, mp := range mps {
			r, err := e.Project(mp)
			if err != nil {
				t.Fatalf("%s %s: %v", c.basis, mp.ID, err)
			}
			pb, err := e.basis.For(mp.Policy())
			if err != nil {
				t.Fatal(err)
			}
			// The right row in the right month: the rate the engine reads
			// in month m (the list at m's policy year) is the table's at
			// m's attained age and policy year.
			cf := &r.Flows
			prev := math.NaN()
			for m := range cf.PolicyYear {
				py, age := cf.PolicyYear[m], cf.AttainedAge[m]
				want := tableRow(c.rows, age, py, c.interp)
				if got := pb.Lapse.ByPolicyYear.At(py); got != want {
					t.Fatalf("%s %s month %d (policy year %d, attained age %d): rate %v, want %v", c.basis, mp.ID, m, py, age, got, want)
				}
				if !math.IsNaN(prev) && want != prev {
					boundaries++
				}
				if age > 62 {
					held++
				}
				prev = want
			}
			// The same rates typed by policy year project bit for bit.
			years := make([]string, 0, 80)
			for y := 1; y <= 80; y++ {
				years = append(years, fmt.Sprint(tableRow(c.rows, mp.IssueAge+y-1, y, c.interp)))
			}
			typed := filepath.Join(t.TempDir(), "typed.yaml")
			body := fmt.Sprintf("extends: %s\nlapse:\n  rates_by_policy_year: [%s]\n", base, strings.Join(years, ", "))
			if err := os.WriteFile(typed, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			rt, err := engine(typed).Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			if d := bitDiff(reflect.ValueOf(r.Flows), reflect.ValueOf(rt.Flows), "CashFlows"); d != "" {
				t.Errorf("%s %s: the table projects differently from its rates typed by policy year: %s", c.basis, mp.ID, d)
			}
		}
		if boundaries == 0 {
			t.Errorf("%s: no policy crosses a row boundary in its projection", c.basis)
		}
		if c.rows[[2]int{62, 0}] != 0 && held == 0 {
			t.Errorf("%s: no policy reads past the table's last row", c.basis)
		}
	}
}

// Tables by calendar year and by projection year (testdata/tableindex/,
// the FDA's partial withdrawals): in every month the engine reads the row
// of that month's calendar year (as the engine dates its months) or
// projection year ((m − 1)/12 + 1); every month before the first boundary
// projects bit for bit as a flat 1% (the tables' first row), and the
// boundary month does not.
func TestTableCalendarAndProjectionYearInTheEngine(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(path string) *Engine {
		t.Helper()
		b, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(&Line{Product: ProductFDA}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	flat := engine("../testdata/tableindex/fda_pw_flat.yaml")
	mps := readFile(t, ProductFDA, "../testdata/inforce/actuarigo_fda.yaml", "../testdata/modelpoints_fda.csv")
	byCal := map[int]float64{2026: 0.01, 2027: 0.02, 2028: 0.02, 2029: 0.02}
	for _, c := range []struct {
		basis    string
		rate     func(e *Engine, t int) float64
		boundary func(e *Engine) int
	}{
		{"fda_pw_calendar_year.yaml",
			func(e *Engine, t int) float64 {
				if r, ok := byCal[e.calYear[t]]; ok {
					return r
				}
				return 0.04
			},
			func(e *Engine) int {
				for t := range e.calYear {
					if e.calYear[t] == 2027 {
						return t
					}
				}
				return -1
			}},
		{"fda_pw_projection_year.yaml",
			func(e *Engine, t int) float64 {
				if t/12+1 >= 3 {
					return 0.03
				}
				return 0.01
			},
			func(*Engine) int { return 24 }},
	} {
		e := engine(filepath.Join("../testdata/tableindex", c.basis))
		b := c.boundary(e)
		if b <= 0 {
			t.Fatalf("%s: no boundary", c.basis)
		}
		for _, mp := range mps {
			r, err := e.Project(mp)
			if err != nil {
				t.Fatalf("%s %s: %v", c.basis, mp.ID, err)
			}
			dur := r.Summary.ModelPoint.DurationMonths
			p := mp.Policy()
			p.Clock = assumptions.PolicyClock{Start: e.calStart.Year()*12 + int(e.calStart.Month()) - 1, Duration: dur}
			pb, err := e.basis.For(p)
			if err != nil {
				t.Fatal(err)
			}
			av := pb.AccountValue
			for m := range r.Flows.PolicyYear {
				if got, want := av.PartialWithdrawal.AtMonth(av.PartialWithdrawalIndex, dur+m), c.rate(e, m); got != want {
					t.Fatalf("%s %s month %d (calendar year %d): rate %v, want %v", c.basis, mp.ID, m, e.calYear[m], got, want)
				}
			}
			f, err := flat.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			for m := 0; m < b; m++ {
				if r.Flows.PartialWithdrawals[m] != f.Flows.PartialWithdrawals[m] || r.Flows.InForce[m] != f.Flows.InForce[m] {
					t.Fatalf("%s %s month %d, before the boundary: withdrawals %v, flat %v", c.basis, mp.ID, m, r.Flows.PartialWithdrawals[m], f.Flows.PartialWithdrawals[m])
				}
			}
			if r.Flows.InForce[b] > 0 && r.Flows.PartialWithdrawals[b] == f.Flows.PartialWithdrawals[b] {
				t.Errorf("%s %s: the boundary month %d reads the first row", c.basis, mp.ID, b)
			}
		}
	}
}

// A 2-D table, attained age × calendar year (testdata/tableindex/, the
// FDA's partial withdrawals): in every month the engine reads the cell of
// that month's attained age and calendar year; every month before the
// policy's first boundary (on either axis) projects bit for bit as a flat
// 1% (the grid's first cell), and the boundary month does not.
func TestTableAttainedAgeByCalendarYearInTheEngine(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(path string) *Engine {
		t.Helper()
		b, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(&Line{Product: ProductFDA}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e, flat := engine("../testdata/tableindex/fda_pw_age_calendar_year.yaml"), engine("../testdata/tableindex/fda_pw_flat.yaml")
	rows := map[[2]int]float64{{50, 2026}: 0.01, {50, 2028}: 0.02, {65, 2026}: 0.03, {65, 2028}: 0.04}
	want := func(age, year int) float64 { return tableRow(rows, max(age, 50), max(year, 2026), false) }
	ageSteps, yearSteps := 0, 0
	for _, mp := range readFile(t, ProductFDA, "../testdata/inforce/actuarigo_fda.yaml", "../testdata/modelpoints_fda.csv") {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatalf("%s: %v", mp.ID, err)
		}
		dur := r.Summary.ModelPoint.DurationMonths
		p := mp.Policy()
		p.Clock = assumptions.PolicyClock{Start: e.calStart.Year()*12 + int(e.calStart.Month()) - 1, Duration: dur}
		pb, err := e.basis.For(p)
		if err != nil {
			t.Fatal(err)
		}
		av := pb.AccountValue
		boundary := -1
		for m, py := range r.Flows.PolicyYear {
			age, year := mp.IssueAge+py-1, e.calYear[m]
			w := want(age, year)
			if got := av.PartialWithdrawal.AtMonth(av.PartialWithdrawalIndex, dur+m); got != w {
				t.Fatalf("%s month %d (attained age %d, calendar year %d): rate %v, want %v", mp.ID, m, age, year, got, w)
			}
			if m > 0 && w != want(mp.IssueAge+r.Flows.PolicyYear[m-1]-1, e.calYear[m-1]) {
				if age != mp.IssueAge+r.Flows.PolicyYear[m-1]-1 {
					ageSteps++
				} else {
					yearSteps++
				}
			}
			if boundary < 0 && w != 0.01 {
				boundary = m
			}
		}
		f, err := flat.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		for m := 0; m < boundary; m++ {
			if r.Flows.PartialWithdrawals[m] != f.Flows.PartialWithdrawals[m] {
				t.Fatalf("%s month %d, before the first boundary: withdrawals %v, flat %v", mp.ID, m, r.Flows.PartialWithdrawals[m], f.Flows.PartialWithdrawals[m])
			}
		}
		if boundary > 0 && r.Flows.InForce[boundary] > 0 && r.Flows.PartialWithdrawals[boundary] == f.Flows.PartialWithdrawals[boundary] {
			t.Errorf("%s: the boundary month %d reads the first cell", mp.ID, boundary)
		}
	}
	if ageSteps == 0 || yearSteps == 0 {
		t.Errorf("steps on the attained age axis %d, on the calendar year axis %d: want both", ageSteps, yearSteps)
	}
}

// A rule reading a table (TB2a, D13: a Varies by row on Table) projects bit
// for bit as the rules it stands for typed out; a record the rule matches
// and the table has no row for (a female T20) runs at the key's blank
// meaning (no lapses), as the key left out would.
func TestRuleTableInTheEngine(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(path string) *Engine {
		t.Helper()
		b, err := assumptions.LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(&Line{Product: ProductTerm}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	base, err := filepath.Abs("../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	typed := filepath.Join(t.TempDir(), "typed.yaml")
	body := "extends: " + base + "\nlapse:\n  rates_by_policy_year:\n" +
		"    - {plan: T10, sex: male, value: [0.10, 0.08, 0.06]}\n" +
		"    - {plan: T10, sex: female, value: [0.09, 0.07]}\n" +
		"    - {plan: T20, sex: male, value: [0.05, 0.04]}\n" +
		"    - {plan: T20, value: []}\n" +
		"    - {value: [0.08, 0.06, 0.05, 0.04, 0.035, 0.03]}\n"
	if err := os.WriteFile(typed, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	et, ev := engine("../testdata/tableindex/term_lapse_rule_table.yaml"), engine(typed)
	mps := readFile(t, ProductTerm, "../testdata/inforce/actuarigo_standard.yaml", "../testdata/modelpoints_term.csv")
	missed := 0
	for _, mp := range mps {
		r1, err := et.Project(mp)
		if err != nil {
			t.Fatalf("%s: %v", mp.ID, err)
		}
		r2, err := ev.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		if d := bitDiff(reflect.ValueOf(r1.Flows), reflect.ValueOf(r2.Flows), "CashFlows"); d != "" {
			t.Errorf("%s: the rule's table projects differently from its rates typed: %s", mp.ID, d)
		}
		if mp.PlanCode == "T20" && mp.Sex == assumptions.Female {
			missed++
			for _, x := range r1.Flows.Lapses {
				if x != 0 {
					t.Fatalf("%s: lapses with no row in the rule's table", mp.ID)
				}
			}
		}
	}
	if missed == 0 {
		t.Error("no record misses the rule's table")
	}
}

// annivRows is a TB1c test table, read independently of the loader: its
// rows by index value (one axis, or attained age × a year axis), each
// applying from its index value to the next, held at both ends.
type annivRows struct {
	at   [][2]int // index values, the second 0 on a 1-D table
	rate []float64
}

// row is the table at index values (x, y): on each axis the last row at
// or before the value, the first before the first row.
func (r annivRows) row(x, y int) float64 {
	rows := map[[2]int]float64{}
	for i, k := range r.at {
		rows[k] = r.rate[i]
	}
	return tableRow(rows, x, y, false)
}

// TestAnniversaryTablesInTheEngine: an input the engine reads once per
// policy year reads a table by calendar or projection year (TB1c,
// testdata/tableindex/) at the row in force at each policy year's
// anniversary: the calendar year of the anniversary, the projection year
// of its month (a policy year that began before the valuation date reads
// projection year 1's row). A row starting part-way through a policy year
// applies from the next anniversary; before the table the first row
// applies; past it the last holds. A 2-D table (attained age × calendar
// year) reads both axes at the anniversary. And the table projects bit
// for bit as its rows typed by policy year for the policy.
func TestAnniversaryTablesInTheEngine(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(product, path string) *Engine {
		t.Helper()
		b, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(&Line{Product: product}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	// The anniversary's index values for policy year y of mp, projected at
	// duration dur: its calendar year, projection year and attained age.
	calYear := func(mp ModelPoint, _, y int) int { return mp.IssueDate.Year() + y - 1 }
	projYear := func(_ ModelPoint, dur, y int) int {
		m := 12*(y-1) - dur // the anniversary's projection month, 0 the first
		if m < 0 {
			return 0 // before the valuation date
		}
		return m/12 + 1
	}
	age := func(mp ModelPoint, _, y int) int { return mp.IssueAge + y - 1 }
	for _, c := range []struct {
		basis, base, product, layout, mps string
		rows                              annivRows
		// axis is the index the table steps along (the second, for a 2-D
		// table, with attained age the first); its first and last rows.
		axis        func(mp ModelPoint, dur, y int) int
		first, last int
		twoD        bool
		read        func(pb *assumptions.PolicyBasis, y int) float64
		typed       func(list string) string
	}{
		{"term_lapse_calendar_year.yaml", "liability_assumptions_term.yaml", ProductTerm, "actuarigo_standard.yaml", "modelpoints_term.csv",
			annivRows{[][2]int{{2015, 0}, {2020, 0}, {2027, 0}, {2031, 0}}, []float64{0.09, 0.07, 0.05, 0.04}}, calYear, 2015, 2031, false,
			func(pb *assumptions.PolicyBasis, y int) float64 { return pb.Lapse.ByPolicyYear.At(y) },
			func(l string) string { return "lapse:\n  rates_by_policy_year: [" + l + "]\n" }},
		{"term_lapse_age_calendar_year.yaml", "liability_assumptions_term.yaml", ProductTerm, "actuarigo_standard.yaml", "modelpoints_term.csv",
			annivRows{[][2]int{{40, 2015}, {40, 2027}, {55, 2015}, {55, 2027}}, []float64{0.09, 0.07, 0.06, 0.05}}, calYear, 2015, 2027, true,
			func(pb *assumptions.PolicyBasis, y int) float64 { return pb.Lapse.ByPolicyYear.At(y) },
			func(l string) string { return "lapse:\n  rates_by_policy_year: [" + l + "]\n" }},
		{"fda_sc_projection_year.yaml", "liability_assumptions_fda.yaml", ProductFDA, "actuarigo_fda.yaml", "modelpoints_fda.csv",
			annivRows{[][2]int{{1, 0}, {2, 0}, {4, 0}, {6, 0}}, []float64{0.06, 0.05, 0.03, 0}}, projYear, 1, 6, false,
			func(pb *assumptions.PolicyBasis, y int) float64 { return pb.AccountValue.SurrenderCharge.At(y) },
			func(l string) string {
				return "account_value:\n  contract:\n    surrender_charge_by_policy_year: [" + l + "]\n"
			}},
		{"ul_per1000_calendar_year.yaml", "liability_assumptions_ul.yaml", ProductUL, "actuarigo_ul.yaml", "modelpoints_ul.csv",
			annivRows{[][2]int{{2000, 0}, {2010, 0}, {2027, 0}, {2035, 0}}, []float64{0.09, 0.08, 0.07, 0}}, calYear, 2000, 2035, false,
			func(pb *assumptions.PolicyBasis, y int) float64 { return pb.UniversalLife.Per1000FaceMonthly.At(y) },
			func(l string) string {
				return "universal_life:\n  charges:\n    per_1000_face_monthly_by_policy_year: [" + l + "]\n"
			}},
	} {
		e := engine(c.product, filepath.Join("../testdata/tableindex", c.basis))
		base, err := filepath.Abs(filepath.Join("../testdata", c.base))
		if err != nil {
			t.Fatal(err)
		}
		want := func(mp ModelPoint, dur, y int) float64 {
			if c.twoD {
				return c.rows.row(age(mp, dur, y), c.axis(mp, dur, y))
			}
			return c.rows.row(c.axis(mp, dur, y), 0)
		}
		midYear, before, held := 0, 0, 0
		for _, mp := range readFile(t, c.product, "../testdata/inforce/"+c.layout, "../testdata/"+c.mps) {
			r, err := e.Project(mp)
			if err != nil {
				t.Fatalf("%s %s: %v", c.basis, mp.ID, err)
			}
			dur := r.Summary.ModelPoint.DurationMonths
			p := mp.Policy()
			p.Clock = assumptions.PolicyClock{Start: e.calStart.Year()*12 + int(e.calStart.Month()) - 1, Duration: dur}
			pb, err := e.basis.For(p)
			if err != nil {
				t.Fatal(err)
			}
			// Every policy year reads the row in force at its anniversary.
			years := (dur+len(r.Flows.PolicyYear))/12 + 1
			list := make([]string, 0, 151)
			for y := 1; y <= 151; y++ {
				w := want(mp, dur, y)
				list = append(list, fmt.Sprint(w))
				if y > years {
					continue
				}
				if got := c.read(&pb, y); got != w {
					t.Fatalf("%s %s policy year %d (anniversary index %d): %v, want %v", c.basis, mp.ID, y, c.axis(mp, dur, y), got, w)
				}
				x := c.axis(mp, dur, y)
				switch {
				case x < c.first:
					before++
				case x > c.last:
					held++
				}
				// A row starting part-way through the policy year before:
				// a calendar year's first month not the anniversary's, a
				// projection year's first month not on an anniversary.
				if y > 1 && x != c.axis(mp, dur, y-1) && w != want(mp, dur, y-1) &&
					(c.axis(mp, dur, y) == projYear(mp, dur, y) && dur%12 != 0 || c.axis(mp, dur, y) == calYear(mp, dur, y) && mp.IssueDate.Month() != 1) {
					midYear++
				}
			}
			// The rows typed by policy year for the policy project bit for bit.
			typed := filepath.Join(t.TempDir(), "typed.yaml")
			if err := os.WriteFile(typed, []byte("extends: "+base+"\n"+c.typed(strings.Join(list, ", "))), 0o644); err != nil {
				t.Fatal(err)
			}
			rt, err := engine(c.product, typed).Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			if d := bitDiff(reflect.ValueOf(r.Flows), reflect.ValueOf(rt.Flows), "CashFlows"); d != "" {
				t.Errorf("%s %s: the table projects differently from its rows typed by policy year: %s", c.basis, mp.ID, d)
			}
			if d := bitDiff(reflect.ValueOf(r.PV), reflect.ValueOf(rt.PV), "PresentValues"); d != "" {
				t.Errorf("%s %s: present values differ from the rows typed by policy year: %s", c.basis, mp.ID, d)
			}
		}
		t.Logf("%s: steps part-way through a policy year %d, policy years before the table %d, past its last row %d", c.basis, midYear, before, held)
		if midYear == 0 || before == 0 || held == 0 {
			t.Errorf("%s: steps part-way through a policy year %d, policy years before the table %d, past its last row %d: want each", c.basis, midYear, before, held)
		}
	}
}

// TestOffsetListTablesInTheEngine: a list whose first value is not policy
// year 1's keeps its offset when read from a table (TB1c, ForFrom): a
// trail commission's list starts at policy year 2, so trail year i (its
// list's i-th value) reads the table at policy year i + 1's attained age
// or anniversary; a post-level-term list is by post-level year, so its
// year i reads at policy year L + i (L the level term in years). Checked
// against the table read independently, and bit for bit against the rows
// typed as the list for the policy.
func TestOffsetListTablesInTheEngine(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(product, path string) *Engine {
		t.Helper()
		b, err := assumptions.LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(&Line{Product: product}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	for _, c := range offsetCases {
		e := engine(c.product, filepath.Join("../testdata/tableindex", c.basis))
		base, err := filepath.Abs(filepath.Join("../testdata", c.base))
		if err != nil {
			t.Fatal(err)
		}
		steps := 0
		for _, mp := range readFile(t, c.product, "../testdata/inforce/"+c.layout, "../testdata/"+c.mps) {
			r, err := e.Project(mp)
			if err != nil {
				t.Fatalf("%s %s: %v", c.basis, mp.ID, err)
			}
			p := mp.Policy()
			p.Clock = assumptions.PolicyClock{Start: e.calStart.Year()*12 + int(e.calStart.Month()) - 1, Duration: r.Summary.ModelPoint.DurationMonths}
			pb, err := e.basis.For(p)
			if err != nil {
				t.Fatal(err)
			}
			first := c.firstYear(mp) // the policy year of the list's first value
			list := make([]string, 0, 151)
			for i := 1; i <= 120; i++ {
				py := first + i - 1
				w := c.rows.row(c.at(mp, py), 0)
				list = append(list, fmt.Sprint(w))
				if got := c.read(&pb, i); got != w {
					t.Fatalf("%s %s: value %d (policy year %d, index %d): %v, want %v", c.basis, mp.ID, i, py, c.at(mp, py), got, w)
				}
				if i > 1 && w != c.rows.row(c.at(mp, py-1), 0) {
					steps++
				}
			}
			typed := filepath.Join(t.TempDir(), "typed.yaml")
			if err := os.WriteFile(typed, []byte("extends: "+base+"\n"+c.typed(strings.Join(list, ", "))), 0o644); err != nil {
				t.Fatal(err)
			}
			rt, err := engine(c.product, typed).Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			if d := bitDiff(reflect.ValueOf(r.Flows), reflect.ValueOf(rt.Flows), "CashFlows"); d != "" {
				t.Errorf("%s %s: the table projects differently from its rows typed as the list: %s", c.basis, mp.ID, d)
			}
		}
		if steps == 0 {
			t.Errorf("%s: no row boundary crossed", c.basis)
		}
	}
}

// offsetCases are TestOffsetListTablesInTheEngine's tables: the list's
// first value's policy year, the index a policy year reads, and the rows.
var offsetCases = []struct {
	basis, base, product, layout, mps string
	rows                              annivRows
	firstYear                         func(mp ModelPoint) int
	at                                func(mp ModelPoint, policyYear int) int
	read                              func(pb *assumptions.PolicyBasis, i int) float64
	typed                             func(list string) string
}{
	{"term_trail_attained_age.yaml", "liability_assumptions_term.yaml", ProductTerm, "actuarigo_standard.yaml", "modelpoints_term.csv",
		annivRows{[][2]int{{30, 0}, {36, 0}, {46, 0}, {60, 0}}, []float64{0.05, 0.03, 0.02, 0}},
		func(ModelPoint) int { return 2 },
		func(mp ModelPoint, py int) int { return mp.IssueAge + py - 1 },
		func(pb *assumptions.PolicyBasis, i int) float64 { return pb.CommissionItems[1].ByYear.At(i) },
		func(l string) string {
			return "commissions:\n  items:\n    - {name: First-year commission, charged_on: premium, rate: 0.8, to_policy_year: 1}\n    - {name: Renewal commission, charged_on: premium, rate_by_policy_year: [" + l + "], from_policy_year: 2}\n"
		}},
	{"term_plt_excess_ref_calendar_year.yaml", "liability_assumptions_term_plt.yaml", ProductTerm, "actuarigo_term_plt.yaml", "modelpoints_term_plt.csv",
		annivRows{[][2]int{{2026, 0}, {2029, 0}, {2032, 0}}, []float64{0.02, 0.03, 0.05}},
		func(mp ModelPoint) int { return mp.CoverageMonths()/12 + 1 },
		func(mp ModelPoint, py int) int { return mp.IssueDate.Year() + py - 1 }, // the anniversary's calendar year
		func(pb *assumptions.PolicyBasis, i int) float64 { return pb.PLT.ExcessLapseReference.At(i) },
		func(l string) string { return "post_level_term:\n  excess_lapse_reference: [" + l + "]\n" }},
}
