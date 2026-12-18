package assumptions

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Tables read over time (TB1a §3): index columns by header, step and hold,
// interpolate on attained age, 2-D, and the per-input declaration.

// listAt is the policy's list by policy year at year y, as the engine reads
// a repeating list (RepeatingVector.At).
func listAt(t *testing.T, v Varying[[]float64], p Policy, y int) float64 {
	t.Helper()
	xs, err := v.For(p)
	if err != nil {
		t.Fatal(err)
	}
	return RepeatingVector(xs).At(y)
}

func TestTableByAttainedAge(t *testing.T) {
	v, base := pendingOf[[]float64](t, "sex,attained_age,rate\nmale,35,0.09\nmale,40,0.07\nmale,48,0.05\nfemale,30,0.2\n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	male := func(age int) Policy { return Policy{Sex: Male, IssueAge: age} }
	for _, c := range []struct {
		issue, year int
		want        float64
	}{
		{20, 1, 0.09},  // before the first row: the first
		{35, 1, 0.09},  // on a row
		{39, 1, 0.09},  // the step: still the row before
		{39, 2, 0.07},  // attained age 40 in policy year 2: the next row, at the boundary
		{38, 3, 0.07},  // 38 + 3 - 1 = 40
		{47, 1, 0.07},  // 47: still 40's
		{47, 2, 0.05},  // 48
		{48, 30, 0.05}, // past the last row: the last holds
		{70, 1, 0.05},
		{160, 1, 0.05}, // an issue age past the table's last age
	} {
		if got := listAt(t, *v, male(c.issue), c.year); got != c.want {
			t.Errorf("issue age %d, policy year %d: %v, want %v", c.issue, c.year, got, c.want)
		}
	}
	if got := listAt(t, *v, Policy{Sex: Female, IssueAge: 60}, 5); got != 0.2 {
		t.Errorf("female: %v", got)
	}
	// Ending lists end only past the table's last age, and a policy's
	// list is its issue age's view of one shared list (no copy per policy).
	a, _ := v.For(male(40))
	b, _ := v.For(male(40))
	if len(a) != maxTableAge-40+1 || &a[0] != &b[0] || EndingVector(a).At(maxTableAge-40+1) != 0.05 {
		t.Errorf("view: len %d", len(a))
	}
	if v.IsFlat() {
		t.Error("a table by attained age is not one value for every policy")
	}
}

func TestTableInterpolatesAttainedAge(t *testing.T) {
	v, base := pendingOf[[]float64](t, "attained_age,rate\n40,0.07\n48,0.05\n")
	v.fromTable.file.Between = betweenInterpolate
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		age  int
		want float64
	}{{30, 0.07}, {40, 0.07}, {44, 0.07 + 0.5*(0.05-0.07)}, {46, 0.07 + 0.75*(0.05-0.07)}, {48, 0.05}, {90, 0.05}} {
		if got := listAt(t, *v, Policy{IssueAge: c.age}, 1); math.Abs(got-c.want) > 1e-15 {
			t.Errorf("age %d: %v, want %v", c.age, got, c.want)
		}
	}
}

func TestTableTwoIndexes(t *testing.T) {
	csv := "attained_age,policy_year,rate\n35,1,0.12\n35,5,0.08\n50,1,0.10\n50,5,0.06\n"
	v, base := pendingOf[[]float64](t, csv)
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		issue, year int
		want        float64
	}{
		{30, 1, 0.12}, // age 30, year 1: before both first rows
		{35, 4, 0.12}, // age 38, year 4: 35's row, year 1's column
		{35, 5, 0.08}, // age 39, year 5: the policy year steps
		{47, 4, 0.10}, // age 50, year 4: the attained age steps
		{50, 9, 0.06}, // past both: held
	} {
		if got := listAt(t, *v, Policy{IssueAge: c.issue}, c.year); got != c.want {
			t.Errorf("issue age %d, year %d: %v, want %v", c.issue, c.year, got, c.want)
		}
	}
	// Interpolated on the attained age, stepped on the policy year.
	w, base := pendingOf[[]float64](t, csv)
	w.fromTable.file.Between = betweenInterpolate
	if err := w.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if got, want := listAt(t, *w, Policy{IssueAge: 41}, 3), 0.12+(43.0-35)/15*(0.10-0.12); math.Abs(got-want) > 1e-15 {
		t.Errorf("interpolated: %v, want %v", got, want)
	}
}

func TestTableIndexErrors(t *testing.T) {
	for name, c := range map[string]struct {
		csv, between, want string
		scalar             bool
		indexes            []string
	}{
		"not a full grid":      {csv: "attained_age,policy_year,rate\n35,1,0.1\n35,2,0.1\n50,1,0.1\n", want: "no row for attained_age 50, policy_year 2: the index columns must form a full grid"},
		"twice":                {csv: "attained_age,rate\n35,0.1\n35,0.2\n", want: "attained_age 35 is given twice (lines 2 and 3)"},
		"not an age":           {csv: "attained_age,rate\n-1,0.1\n", want: "attained_age -1 is not an attained age from 0 to 150"},
		"not whole":            {csv: "attained_age,rate\n40.5,0.1\n", want: `attained_age "40.5" is not a whole number`},
		"calendar year":        {csv: "calendar_year,rate\n2026,0.05\n", want: "column calendar_year: this input does not read a table by calendar year; it reads policy year or attained age"},
		"projection year":      {csv: "projection_year,rate\n1,0.05\n", want: "column projection_year: this input does not read a table by projection year"},
		"three indexes":        {csv: "policy_year,attained_age,projection_year,rate\n1,40,1,0.05\n", want: "3 index columns; a table steps along one or two"},
		"grid not full":        {csv: "attained_age,calendar_year,rate\n40,2026,0.05\n50,2027,0.05\n", indexes: tableIndexes, want: "no row for attained_age 40, calendar_year 2027: the index columns must form a full grid"},
		"pair not declared":    {csv: "attained_age,calendar_year,rate\n40,2026,0.05\n", want: "column calendar_year: this input does not read a table by calendar year"},
		"interpolate by year":  {csv: "policy_year,rate\n1,0.05\n", between: betweenInterpolate, want: "between: interpolate reads between the rows' attained ages, and the table has no attained_age column"},
		"policy year gaps":     {csv: "policy_year,rate\n1,0.05\n3,0.04\n", want: "policy_year 2 is missing"}, // as always (D6)
		"duplicate flat block": {csv: "plan_code,rate\nA,0.05\nA,0.06\n", want: "given twice"},
		"between on a number":  {csv: "plan_code,value\nA,0.05\n", between: betweenInterpolate, scalar: true, want: "between applies to a table read over time"},
	} {
		var err error
		if c.scalar {
			v, base := pendingOf[float64](t, c.csv)
			v.fromTable.file.Between = c.between
			err = v.loadTable(base)
		} else {
			v, base := pendingOf[[]float64](t, c.csv)
			v.fromTable.file.Between = c.between
			v.fromTable.indexes = c.indexes
			err = v.loadTable(base)
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	v, base := pendingOf[float64](t, "attained_age,value\n40,0.05\n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if uses := v.attributeUses(); len(uses) != 0 {
		t.Errorf("scalar: uses %+v, want attained age treated as an index", uses)
	}
}

// A policy_year table reads exactly as it always has: the same rules and
// values, no views by age (D6).
func TestTablePolicyYearUnchanged(t *testing.T) {
	v, base := pendingOf[[]float64](t, "plan_code,policy_year,rate\nA1,2,1.25\nA1,1,1.5\n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if len(v.rules) != 1 || v.rules[0].ages != nil || !slices.Equal(v.rules[0].value, []float64{1.5, 1.25}) {
		t.Errorf("rules %+v", v.rules)
	}
}

// From a basis file: a rate table key with between, a from_table on a list
// key, and a from_table read into a value type built from a list
// (declared_rate_by_policy_year's FromList).
func TestTableIndexesInBasis(t *testing.T) {
	files := map[string]string{"lapse.csv": "attained_age,rate\n40,0.07\n48,0.05\n"}
	b, err := LoadBasis(writeTableBasis(t, "  rates_table: {file: lapse.csv, between: interpolate}\n", files, ""))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 42})
	if err != nil {
		t.Fatal(err)
	}
	if got := pb.Lapse.ByPolicyYear.At(3); math.Abs(got-(0.07+0.5*(0.05-0.07))) > 1e-15 {
		t.Errorf("lapse at attained age 44: %v", got)
	}
	_, err = LoadBasis(writeTableBasis(t, "  rates_table: {file: lapse.csv, between: sideways}\n", files, ""))
	if err == nil || !strings.Contains(err.Error(), `between is step or interpolate, not "sideways"`) {
		t.Errorf("bad between: %v", err)
	}
}

// Every over-time input declares the indexes it reads (FieldIndexes): a
// key named as read over time (by policy year, age, projection year or
// calendar year) whose reader is not the generic table reader carries an
// indexes tag saying what its own reader steps along.
func TestOverTimeKeysDeclared(t *testing.T) {
	suffixes := []string{"_by_policy_year", "_by_projection_year", "_by_age", "_by_attained_age", "_by_calendar_year"}
	keys := OverTimeKeys()
	policyIndexes := PolicyTableIndexes()
	var monthly []string // the fields tagged read:"monthly"
	var walk func(rt reflect.Type, prefix string)
	walk = func(rt reflect.Type, prefix string) {
		for i := range rt.NumField() {
			sf := rt.Field(i)
			name, opts, _ := strings.Cut(sf.Tag.Get("yaml"), ",")
			if !sf.IsExported() || name == "-" {
				continue
			}
			if opts == "inline" {
				walk(sf.Type, prefix)
				continue
			}
			if name == "" {
				continue
			}
			if slices.ContainsFunc(suffixes, func(s string) bool { return strings.HasSuffix(name, s) }) && FieldIndexes(sf) == nil {
				t.Errorf("%s%s is read over time but declares no indexes: give its field an indexes tag (the indexes its reader steps along)", prefix, name)
			}
			if readsMonthly(sf) {
				monthly = append(monthly, prefix+name)
			}
			if ix := FieldIndexes(sf); ix != nil {
				if !slices.Equal(keys[prefix+name], ix) {
					t.Errorf("%s%s: OverTimeKeys %v, the field declares %v", prefix, name, keys[prefix+name], ix)
				}
				for _, k := range ix {
					if !slices.Contains(policyIndexes, k) && !slices.Contains(standardIndexes, k) {
						t.Errorf("%s%s declares %q, not an index (%v)", prefix, name, k, policyIndexes)
					}
				}
				continue
			}
			ft := sf.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && !strings.HasPrefix(ft.Name(), "Varying[") {
				walk(ft, prefix+name+".")
			}
		}
	}
	walk(reflect.TypeFor[liabilityFile](), "")
	for k, shape := range FileShapes() {
		walk(reflect.TypeOf(shape), k+".")
	}
	// Every input the generic reader builds over time takes all four
	// indexes (TB1c), those offset from policy year 1 included (ForFrom).
	for _, k := range []string{"lapse.rates_by_policy_year", "lapse.rates_table", "strategies.cap_by_policy_year", "account_value.contract.surrender_charge_by_policy_year",
		"universal_life.charges.per_1000_face_monthly_by_policy_year", "dividends.bonus.rate_by_policy_year", "policy_loans.utilization_by_policy_year"} {
		if !slices.Equal(keys[k], policyIndexes) {
			t.Errorf("%s declares %v, want %v", k, keys[k], policyIndexes)
		}
	}
	// An expense or commission item's rate by policy year, read from its
	// from_policy_year (ForFrom).
	for _, k := range []string{"expenses.items.rate_by_policy_year", "commissions.items.rate_by_policy_year"} {
		if !slices.Equal(keys[k], policyIndexes) {
			t.Errorf("%s declares %v, want %v (read with its offset, ForFrom)", k, keys[k], policyIndexes)
		}
	}
	// The dedicated readers declare their own.
	dedicated := map[string][]string{

		"policy_loans.charged_rate_by_policy_year": {IndexPolicyYear}, "policy_loans.credited_rate_on_collateral_by_policy_year": {IndexPolicyYear},
	}
	for k, ix := range keys {
		if in, ok := StandardInputOf(k); ok { // a standard table (TB5): its field's own indexes
			if !slices.Equal(ix, in.Indexes) {
				t.Errorf("%s declares %v, its standard table %v", k, ix, in.Indexes)
			}
			continue
		}
		switch want, ok := dedicated[k]; {
		case ok:
			if !slices.Equal(ix, want) {
				t.Errorf("%s declares %v, want %v", k, ix, want)
			}
		case slices.ContainsFunc(policyIndexes, func(axis string) bool { return !slices.Contains(ix, axis) }):
			t.Errorf("%s declares %v: an input read over time takes every index (%v)", k, ix, policyIndexes)
		}
	}
	// The inputs read month by month (read:"monthly") are the ones routed
	// through the accessor at their read site (ListIndexFor, then AtMonth);
	// every other input taking calendar and projection year reads such a
	// table at each anniversary, as a list by policy year (anniversaryViews,
	// anniversaryList), wherever the engine reads it.
	monthRead := []string{
		"account_value.contract.partial_withdrawal_by_policy_year", "account_value.contract.partial_withdrawal_table",
		"fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "fixed_indexed_annuity.contract.partial_withdrawal_table",
		"universal_life.partial_withdrawal_by_policy_year", "universal_life.partial_withdrawal_table",
		"indexed_universal_life.partial_withdrawal_by_policy_year", "indexed_universal_life.partial_withdrawal_table",
		"universal_life.account_value_bonus_pct_by_policy_year", "indexed_universal_life.account_value_bonus_pct_by_policy_year",
		"universal_life.premium_persistency_by_policy_year", "indexed_universal_life.premium_persistency_by_policy_year",
		"premium.pct_by_policy_year", "premium.front_end_load_by_policy_year", "premium.bonus_by_policy_year",
		"glwb.utilization_by_policy_year", "glwb.utilization_by_age",
	}
	slices.Sort(monthly)
	monthly = slices.Compact(monthly)
	slices.Sort(monthRead)
	if !slices.Equal(monthly, monthRead) {
		t.Errorf("inputs read month by month (read:\"monthly\"):\n%v\nthe ones routed through the accessor at their read site:\n%v", monthly, monthRead)
	}
	n := 0
	for k, ix := range keys {
		if slices.Contains(ix, IndexCalendarYear) && slices.Contains(ix, IndexProjectionYear) && !slices.Contains(monthRead, k) {
			n++
		}
	}
	if n < 50 {
		t.Errorf("only %d inputs read a table by calendar or projection year at the anniversary", n)
	}
}

// A generic list's own indexes extend the common policy indexes.
func TestDeclaredIndexesReachTheTable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "t.csv"), []byte("attained_age,rate\n40,0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &struct {
		Own *Varying[[]float64] `indexes:"policy_year"`
		Any *Varying[[]float64]
	}{
		Own: &Varying[[]float64]{path: "own", fromTable: &pendingTable{key: "own", file: rateTableFile{File: "t.csv"}}},
		Any: &Varying[[]float64]{path: "any", fromTable: &pendingTable{key: "any", file: rateTableFile{File: "t.csv"}}},
	}
	errs := resolveTables(f, filepath.Join(dir, "b.yaml"))
	if len(errs) != 0 {
		t.Errorf("errors %v", errs)
	}
	if got := listAt(t, *f.Own, Policy{IssueAge: 50}, 1); got != 0.1 {
		t.Errorf("own: %v", got)
	}
	if got := listAt(t, *f.Any, Policy{IssueAge: 50}, 1); got != 0.1 {
		t.Errorf("any: %v", got)
	}
}

// A table by calendar or projection year: dense rows by year, placed for
// each policy by its clock (ListIndexFor), read month by month (AtMonth):
// the step at the boundary, the first row before the table, the last held
// past it.
func TestTableByCalendarAndProjectionYear(t *testing.T) {
	cal, base := pendingOf[[]float64](t, "plan_code,calendar_year,rate\nA,2026,0.01\nA,2027,0.02\nA,2030,0.04\n")
	cal.fromTable.indexes = tableIndexes
	cal.fromTable.monthly = true // read month by month (TB1a); TB1c reads at the anniversary
	if err := cal.loadTable(base); err != nil {
		t.Fatal(err)
	}
	// Projection starts 2026-02 (month 2026*12+1); the policy is 30 months
	// in, so policy month 30 is February 2026.
	p := Policy{PlanCode: "A", Clock: PolicyClock{Start: 2026*12 + 1, Duration: 30}}
	rows, _ := cal.For(p)
	ix := ListIndexFor(*cal, p)
	for _, c := range []struct {
		month int // projection month, 0 the first
		want  float64
	}{
		{0, 0.01}, {10, 0.01}, // February to December 2026
		{11, 0.02},             // January 2027: the boundary
		{22, 0.02}, {23, 0.02}, // 2028: still 2027's row (the step)
		{47, 0.04}, {600, 0.04}, // 2030 on: held past the last
		{-40, 0.01}, // before 2026: the first row
	} {
		k := 30 + c.month
		if k < 0 {
			k = 0
		}
		if got := RepeatingVector(rows).AtMonth(ix, k); got != c.want {
			t.Errorf("calendar: projection month %d: %v, want %v", c.month, got, c.want)
		}
	}
	proj, base := pendingOf[[]float64](t, "projection_year,rate\n1,0.01\n3,0.03\n")
	proj.fromTable.indexes = tableIndexes
	proj.fromTable.monthly = true // read month by month (TB1a); TB1c reads at the anniversary
	if err := proj.loadTable(base); err != nil {
		t.Fatal(err)
	}
	for _, dur := range []int{0, 7, 30} {
		p := Policy{Clock: PolicyClock{Start: 2026*12 + 1, Duration: dur}}
		rows, _ := proj.For(p)
		ix := ListIndexFor(*proj, p)
		for m, want := range map[int]float64{0: 0.01, 11: 0.01, 12: 0.01, 23: 0.01, 24: 0.03, 35: 0.03, 400: 0.03} {
			if got := RepeatingVector(rows).AtMonth(ix, dur+m); got != want {
				t.Errorf("projection year: duration %d, projection month %d: %v, want %v", dur, m, got, want)
			}
		}
		if dur > 0 {
			if got := RepeatingVector(rows).AtMonth(ix, 0); got != 0.01 { // before the projection: the first row
				t.Errorf("projection year: issue month: %v", got)
			}
		}
	}
	// A policy-year list keeps the zero index: AtMonth is At.
	py, base := pendingOf[[]float64](t, "policy_year,rate\n1,0.1\n2,0.2\n")
	if err := py.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if ix := ListIndexFor(*py, p); ix != (ListIndex{}) {
		t.Errorf("policy year index %+v", ix)
	}
}

// Any pair of indexes forms a grid (D7): attained age × calendar year,
// each axis stepping (attained age interpolating with between), the
// policy's cell placed once by ListIndexFor and read month by month.
func TestTableAttainedAgeByCalendarYear(t *testing.T) {
	csv := "attained_age,calendar_year,rate\n50,2026,0.01\n50,2028,0.02\n65,2026,0.03\n65,2028,0.04\n"
	v, base := pendingOf[[]float64](t, csv)
	v.fromTable.indexes = tableIndexes
	v.fromTable.monthly = true // read month by month (TB1a); TB1c reads at the anniversary
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	// Issue age 60, 30 months in at a projection starting 2026-02: policy
	// month 30 is February 2026, attained age 62.
	p := Policy{IssueAge: 60, Clock: PolicyClock{Start: 2026*12 + 1, Duration: 30}}
	rows, _ := v.For(p)
	ix := ListIndexFor(*v, p)
	for _, c := range []struct {
		k    int // policy month
		want float64
	}{
		{30, 0.01},       // age 62, 2026
		{30 + 22, 0.01},  // age 64, December 2027
		{30 + 23, 0.02},  // age 64, January 2028: the calendar year steps
		{59, 0.02},       // age 64, end of policy year 5
		{60, 0.04},       // age 65 in 2028: the age steps
		{0, 0.01},        // age 60 in 2023: before both first rows
		{30 + 600, 0.04}, // past both: held
	} {
		if got := RepeatingVector(rows).AtMonth(ix, c.k); got != c.want {
			t.Errorf("policy month %d: %v, want %v", c.k, got, c.want)
		}
	}
	// Interpolated along attained age only: age 64 is 14/15 of the way.
	w, base := pendingOf[[]float64](t, csv)
	w.fromTable.indexes, w.fromTable.file.Between, w.fromTable.monthly = tableIndexes, betweenInterpolate, true
	if err := w.loadTable(base); err != nil {
		t.Fatal(err)
	}
	rows, _ = w.For(p)
	if got, want := RepeatingVector(rows).AtMonth(ListIndexFor(*w, p), 30+23), 0.02+14.0/15*(0.04-0.02); math.Abs(got-want) > 1e-15 {
		t.Errorf("interpolated: %v, want %v", got, want)
	}
	if v.IsFlat() {
		t.Error("a grid is not one value for every policy")
	}
	// Calendar year × projection year: two month axes.
	cp, base := pendingOf[[]float64](t, "calendar_year,projection_year,rate\n2026,1,0.1\n2026,2,0.2\n2027,1,0.3\n2027,2,0.4\n")
	cp.fromTable.indexes = tableIndexes
	cp.fromTable.monthly = true // read month by month (TB1a); TB1c reads at the anniversary
	if err := cp.loadTable(base); err != nil {
		t.Fatal(err)
	}
	rows, _ = cp.For(p)
	ix = ListIndexFor(*cp, p)
	for m, want := range map[int]float64{0: 0.1, 10: 0.1, 11: 0.3, 12: 0.4, 100: 0.4} {
		if got := RepeatingVector(rows).AtMonth(ix, 30+m); got != want {
			t.Errorf("calendar × projection, projection month %d: %v, want %v", m, got, want)
		}
	}
}

// loadIndexed loads csv as a list read along every index, at the
// anniversary or (monthly) month by month.
func loadIndexed(t *testing.T, csv string, monthly bool) *Varying[[]float64] {
	t.Helper()
	v, base := pendingOf[[]float64](t, csv)
	v.fromTable.indexes, v.fromTable.monthly = tableIndexes, monthly
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	return v
}

// An input read once per policy year (TB1c) reads a table by calendar or
// projection year, or by two indexes with one of them, at each
// anniversary: policy year y's value is the row the accessor gives its
// anniversary month (AtMonth at policy month 12(y − 1), as a month-by-month
// input reads it then), for every policy year, issued before, at or after
// the projection start, on or off a calendar or projection year boundary.
func TestTableReadAtTheAnniversary(t *testing.T) {
	start := 2026*12 + 1 // February 2026
	for _, csv := range []string{
		"plan_code,calendar_year,rate\nA,2026,0.01\nA,2027,0.02\nA,2030,0.04\n",
		"projection_year,rate\n1,0.01\n3,0.03\n4,0.035\n",
		"attained_age,calendar_year,rate\n50,2026,0.01\n50,2028,0.02\n65,2026,0.03\n65,2028,0.04\n",
		"policy_year,projection_year,rate\n1,1,0.1\n1,2,0.2\n3,1,0.3\n3,2,0.4\n",
		"calendar_year,projection_year,rate\n2026,1,0.1\n2026,2,0.2\n2027,1,0.3\n2027,2,0.4\n",
	} {
		ann, mon := loadIndexed(t, csv, false), loadIndexed(t, csv, true)
		for _, dur := range []int{-14, -1, 0, 1, 11, 12, 30, 47, 400, 2000} {
			for _, issueAge := range []int{0, 45, 60, 149} {
				p := Policy{PlanCode: "A", IssueAge: issueAge, Clock: PolicyClock{Start: start, Duration: dur}}
				list, err := ann.For(p)
				if err != nil {
					t.Fatal(err)
				}
				rows, _ := mon.For(p)
				ix := ListIndexFor(*mon, p)
				if len(list) != maxPolicyYears {
					t.Fatalf("%q: a list of %d policy years", csv, len(list))
				}
				if got := ListIndexFor(*ann, p); got != (ListIndex{}) {
					t.Errorf("%q: read at the anniversary, the list is by policy year: index %+v", csv, got)
				}
				for y := 1; y <= maxPolicyYears; y++ {
					if got, want := RepeatingVector(list).At(y), RepeatingVector(rows).AtMonth(ix, 12*(y-1)); got != want {
						t.Fatalf("%q: duration %d, issue age %d, policy year %d: %v, want the anniversary month's %v", csv, dur, issueAge, y, got, want)
					}
				}
			}
		}
		if ann.IsFlat() {
			t.Errorf("%q: a table by year is not one value for every policy", csv)
		}
	}
	// A step part-way through a policy year applies from the next
	// anniversary: issued June 2025 (8 months in), policy year 2 runs June
	// 2026 to May 2027 and reads 2026's row throughout; policy year 3 reads
	// 2027's; before the table the first row; past it the last.
	cal := loadIndexed(t, "calendar_year,rate\n2026,0.01\n2027,0.02\n2030,0.04\n", false)
	list, _ := cal.For(Policy{Clock: PolicyClock{Start: start, Duration: 8}})
	if want := []float64{0.01, 0.01, 0.02, 0.02, 0.02, 0.04, 0.04}; !slices.Equal(list[:7], want) || list[maxPolicyYears-1] != 0.04 {
		t.Errorf("issued June 2025: %v, want %v then 0.04 held", list[:7], want)
	}
	// Projection year: 30 months in, policy years 1 to 3 began before the
	// valuation date (projection year 1's row); policy year 4 begins in
	// projection month 7 (projection year 1), policy year 5 in projection
	// year 2, policy year 6 in projection year 3.
	proj := loadIndexed(t, "projection_year,rate\n1,0.01\n3,0.03\n", false)
	list, _ = proj.For(Policy{Clock: PolicyClock{Start: start, Duration: 30}})
	if want := []float64{0.01, 0.01, 0.01, 0.01, 0.01, 0.03, 0.03}; !slices.Equal(list[:7], want) {
		t.Errorf("projection year, 30 months in: %v, want %v", list[:7], want)
	}
	// A 1-D table's lists are views of one shared array: policies whose
	// first anniversary falls on the same row share theirs, and reading
	// a policy's list allocates nothing.
	a, _ := cal.For(Policy{IssueAge: 40, Clock: PolicyClock{Start: start, Duration: 8}})
	b, _ := cal.For(Policy{IssueAge: 70, Clock: PolicyClock{Start: start + 3, Duration: 11}})
	if &a[0] != &b[0] {
		t.Error("two policies issued in 2025 do not share their view")
	}
	p := Policy{Clock: PolicyClock{Start: start, Duration: 30}}
	if n := testing.AllocsPerRun(100, func() { _, _ = cal.For(p) }); n != 0 {
		t.Errorf("a 1-D table read at the anniversary allocates %v per policy", n)
	}
	// A list read at the anniversary is a list by policy year to the
	// value types built from one (declared_rate_by_policy_year's FromList),
	// along one index or two.
	for _, c := range []struct {
		csv  string
		want []float64
	}{
		{"calendar_year,rate\n2026,0.01\n2027,0.02\n", []float64{0.01, 0.01, 0.02}},
		{"attained_age,calendar_year,rate\n50,2026,0.01\n50,2027,0.02\n51,2026,0.03\n51,2027,0.04\n", []float64{0.01, 0.03, 0.04}},
	} {
		yr, base := pendingOf[yearRatesFile](t, c.csv)
		yr.fromTable.indexes = tableIndexes
		if err := yr.loadTable(base); err != nil {
			t.Fatal(err)
		}
		f, err := yr.For(Policy{IssueAge: 50, Clock: PolicyClock{Start: start, Duration: 8}})
		if err != nil || !slices.Equal(f.byYear[:3], c.want) {
			t.Errorf("declared rates %q: %v %v, want %v", c.csv, f.byYear[:3], err, c.want)
		}
		rates, err := buildYearRates(*yr, "declared_rate_by_policy_year", false)
		if err != nil {
			t.Fatal(err)
		}
		r, err := rates.For(Policy{IssueAge: 50, Clock: PolicyClock{Start: start, Duration: 8}})
		if err != nil || !slices.Equal(r.ByPolicyYear[:3], c.want) {
			t.Errorf("YearRates %q: %v %v, want %v", c.csv, r.ByPolicyYear[:3], err, c.want)
		}
	}
}

// A list whose first value applies from policy month from (ForFrom: a
// trail from policy year 2, a list by post-level year) reads attained age,
// calendar year and projection year at its own values' policy years, and
// a policy_year axis at the list's own position, as a table by policy
// year alone does; a list typed in the YAML is unchanged.
func TestTableForFrom(t *testing.T) {
	start := 2026*12 + 1
	age := loadIndexed(t, "attained_age,rate\n40,0.1\n41,0.2\n45,0.3\n", false)
	p := Policy{IssueAge: 39, Clock: PolicyClock{Start: start, Duration: 8}}
	for _, from := range []int{0, 12, 120, 125} {
		xs, err := age.ForFrom(p, from)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 10 {
			x := p.IssueAge + (from+12*i)/12 // the attained age at the value's policy month
			want := map[bool]float64{true: 0.1}[x <= 40]
			switch {
			case x >= 45:
				want = 0.3
			case x >= 41:
				want = 0.2
			}
			if xs[i] != want {
				t.Errorf("attained age, from %d: value %d (age %d) %v, want %v", from, i, x, xs[i], want)
			}
		}
	}
	for _, csv := range []string{
		"calendar_year,rate\n2020,0.01\n2027,0.02\n2030,0.04\n",
		"projection_year,rate\n1,0.01\n3,0.03\n",
		"attained_age,calendar_year,rate\n40,2026,0.01\n40,2028,0.02\n50,2026,0.03\n50,2028,0.04\n",
	} {
		ann, mon := loadIndexed(t, csv, false), loadIndexed(t, csv, true)
		for _, dur := range []int{0, 8, 30, 130} {
			p := Policy{IssueAge: 39, Clock: PolicyClock{Start: start, Duration: dur}}
			rows, _ := mon.For(p)
			ix := ListIndexFor(*mon, p)
			for _, from := range []int{12, 120, 125} {
				xs, _ := ann.ForFrom(p, from)
				for i := range 40 {
					if want := RepeatingVector(rows).AtMonth(ix, from+12*i); xs[i] != want {
						t.Fatalf("%q duration %d from %d: value %d %v, want %v", csv, dur, from, i, xs[i], want)
					}
				}
			}
		}
	}
	// A policy_year axis keeps the list's own position: value i reads
	// policy_year i + 1, the calendar year at policy month from + 12i.
	g := loadIndexed(t, "policy_year,calendar_year,rate\n1,2026,0.1\n1,2027,0.2\n2,2026,0.3\n2,2027,0.4\n", false)
	xs, _ := g.ForFrom(Policy{Clock: PolicyClock{Start: start, Duration: 0}}, 12)
	if !slices.Equal(xs[:3], []float64{0.2, 0.4, 0.4}) {
		t.Errorf("policy year × calendar year from policy year 2: %v", xs[:3])
	}
	typed := Flat([]float64{0.1, 0.2})
	if xs, _ := typed.ForFrom(Policy{IssueAge: 50}, 12); !slices.Equal(xs, []float64{0.1, 0.2}) {
		t.Errorf("a typed list: %v", xs)
	}
}

// GLWB utilization is cumulative over a policy's life: a table by two
// indexes is checked along each of its axes, every one advancing with the
// policy's time, not across its cells in file order (which refused a valid
// grid: 0.1, 0.3 at age 50 then 0.2 at age 65). A grid falling along an
// axis is still refused.
func TestGLWBUtilizationGridCumulative(t *testing.T) {
	base, err := filepath.Abs("../testdata/fda_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(csv string) error {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "u.csv"), []byte(csv), 0o644); err != nil {
			t.Fatal(err)
		}
		body := "extends: " + base + "\naccount_value:\n  contract:\n    glwb:\n      utilization_by_policy_year: {from_table: u.csv}\n"
		p := filepath.Join(dir, "b.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := loadFixture(t, p)
		return err
	}
	if err := load("attained_age,calendar_year,rate\n50,2026,0.1\n50,2028,0.3\n65,2026,0.2\n65,2028,0.4\n"); err != nil {
		t.Errorf("a grid rising along both axes: %v", err)
	}
	if err := load("attained_age,calendar_year,rate\n50,2026,0.1\n50,2028,0.3\n65,2026,0.2\n65,2028,0.25\n"); err == nil ||
		!strings.Contains(err.Error(), "utilization_by_policy_year: the table's 0.25 is below the 0.3 before it along attained age: utilization is cumulative") {
		t.Errorf("a grid falling along attained age: %v", err)
	}
	if err := load("attained_age,calendar_year,rate\n50,2026,0.3\n50,2028,0.1\n65,2026,0.4\n65,2028,0.5\n"); err == nil ||
		!strings.Contains(err.Error(), "the table's 0.1 is below the 0.3 before it along calendar year") {
		t.Errorf("a grid falling along calendar year: %v", err)
	}
	if err := load("calendar_year,rate\n2026,0.2\n2027,0.1\n"); err == nil || !strings.Contains(err.Error(), "utilization_by_policy_year[1] = 0.1 is below the year before (0.2)") {
		t.Errorf("a list falling: %v", err)
	}
}
