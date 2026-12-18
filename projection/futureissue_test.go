package projection

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// nbLines are the shipped test lines, one per product type and variant:
// product, liability assumptions, in-force layout and model points.
var nbLines = []struct{ name, product, basis, layout, data string }{
	{"preneed", ProductPreneed, "liability_assumptions.yaml", "actuarigo_standard.yaml", "modelpoints.csv"},
	{"whole_life", ProductWholeLife, "liability_assumptions_wl.yaml", "actuarigo_standard.yaml", "modelpoints_wl.csv"},
	{"term", ProductTerm, "liability_assumptions_term.yaml", "actuarigo_standard.yaml", "modelpoints_term.csv"},
	{"spia", ProductSPIA, "liability_assumptions_spia.yaml", "actuarigo_spia.yaml", "modelpoints_spia.csv"},
	{"fda", ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv"},
	{"fda_scenarios", ProductFDA, "fda_three_scenarios.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv"},
	{"fda_flex", ProductFDA, "liability_assumptions_fda_flex.yaml", "actuarigo_fda.yaml", "modelpoints_fda_flex.csv"},
	{"fda_glwb", ProductFDA, "fda_glwb.yaml", "actuarigo_fda_glwb.yaml", "modelpoints_fda_glwb.csv"},
	{"ul", ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv"},
	{"ulsg", ProductUL, "liability_assumptions_ulsg.yaml", "actuarigo_ulsg.yaml", "modelpoints_ulsg.csv"},
	{"fia", ProductFIA, "liability_assumptions_fia.yaml", "actuarigo_fia.yaml", "modelpoints_fia.csv"},
	{"fia_glwb", ProductFIA, "fia_glwb.yaml", "actuarigo_fia_glwb.yaml", "modelpoints_fia_glwb.csv"},
	{"iul", ProductIUL, "liability_assumptions_iul.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv"},
	{"iswl", ProductISWL, "liability_assumptions_iswl.yaml", "actuarigo_iswl.yaml", "modelpoints_iswl.csv"},
	{"wl_par", ProductWholeLife, "liability_assumptions_wl_par.yaml", "actuarigo_par.yaml", "modelpoints_wl_par.csv"},
	{"endowment", ProductEndowment, "liability_assumptions_endowment.yaml", "actuarigo_standard.yaml", "modelpoints_endowment.csv"},
	{"endowment_par", ProductEndowment, "endowment_par.yaml", "actuarigo_par.yaml", "modelpoints_endowment_par.csv"},
}

var nbValuation = time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)

func nbLoad(t *testing.T, basis, layout, data, product string) (*assumptions.Basis, []ModelPoint) {
	t.Helper()
	b, err := loadFixture(t, "../testdata/"+basis)
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout("../testdata/inforce/" + layout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../testdata/" + data)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, product)
	if err != nil {
		t.Fatal(err)
	}
	return b, mps
}

func nbEngine(t *testing.T, b *assumptions.Basis, product string, valuation time.Time, months int) *Engine {
	t.Helper()
	e, err := NewEngine(b, Config{Product: product, HorizonMonths: months, ValuationDate: valuation})
	if err != nil {
		t.Fatal(err)
	}
	e.SetAllowFutureIssue(true)
	return e
}

// monthlyColumns walks two cash flows of the same shape and calls f with
// the path and both values of every monthly column (slices of float64,
// int or bool whose length is the month count), at any depth.
func monthlyColumns(a, b reflect.Value, path string, months int, f func(path string, a, b reflect.Value)) {
	switch a.Kind() {
	case reflect.Struct:
		if a.Type() == timeType {
			return
		}
		for i := 0; i < a.NumField(); i++ {
			name := a.Type().Field(i).Name
			if workingSpace[name] {
				continue
			}
			monthlyColumns(a.Field(i), b.Field(i), path+"."+name, months, f)
		}
	case reflect.Pointer:
		if a.IsNil() != b.IsNil() {
			f(path+" (nil)", a, b)
			return
		}
		if !a.IsNil() {
			monthlyColumns(a.Elem(), b.Elem(), path, months, f)
		}
	case reflect.Slice:
		if a.Type().Elem() == timeType {
			return // period starts: checked on their own
		}
		if a.IsNil() && b.IsNil() {
			return // made only when asked (deathCash), as a nil sub-struct
		}
		if a.Type().Elem().Kind() == reflect.Struct {
			if a.Len() != b.Len() {
				f(path+" (length)", a, b)
				return
			}
			for i := 0; i < a.Len(); i++ {
				monthlyColumns(a.Index(i), b.Index(i), path, months, f)
			}
			return
		}
		f(path, a, b)
	}
}

// sameShifted checks that every monthly column of a (H months, a new issue
// in month m) is 0 before m and from m equals b's (H−m months, the same
// policy at duration 0 on an engine starting at month m), the discount
// factors scaled by discount from the valuation date to month m.
func sameShifted(t *testing.T, id string, a, b *CashFlows, m int, discount float64) {
	t.Helper()
	for _, d := range shiftedDiffs(id, a, b, m, discount) {
		t.Error(d)
	}
}

// shiftedDiffs is sameShifted's comparison: the differences it finds, at
// most a few, as messages.
func shiftedDiffs(id string, a, b *CashFlows, m int, discount float64) []string {
	var diffs []string
	errorf := func(format string, args ...any) { diffs = append(diffs, fmt.Sprintf(format, args...)) }
	bad := 0
	monthlyColumns(reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem(), "", b.Len(), func(path string, x, y reflect.Value) {
		if bad > 5 {
			return
		}
		if strings.HasSuffix(path, ")") {
			errorf("%s: %s differs", id, path)
			bad++
			return
		}
		if x.Len() != y.Len()+m {
			if x.Len() != y.Len() || x.Len() == 0 { // not monthly: copied as they are
				errorf("%s: %s has %d months, want %d", id, path, x.Len(), y.Len()+m)
				bad++
			}
			return
		}
		scale := 1.0
		if strings.HasPrefix(path, ".Discount") {
			scale = discount
		}
		for s := 0; s < x.Len(); s++ {
			var got, want float64
			got = asFloat(x.Index(s))
			if s >= m {
				want = asFloat(y.Index(s-m)) * scale
			} else if strings.HasPrefix(path, ".Discount") {
				continue // the engine's discount before issue
			}
			if !(got == want || math.Abs(got-want) <= 1e-12*math.Max(1, math.Abs(want))) {
				errorf("%s: %s[%d] = %v, want %v", id, path, s, got, want)
				bad++
				return
			}
		}
	})
	return diffs
}

func asFloat(v reflect.Value) float64 {
	switch v.Kind() {
	case reflect.Float64:
		return v.Float()
	case reflect.Int:
		return float64(v.Int())
	case reflect.Bool:
		if v.Bool() {
			return 1
		}
		return 0
	case reflect.String:
		if v.String() == "" {
			return 0
		}
		return float64(len(v.String()))
	}
	return math.NaN()
}

// skipInForceState reports whether a record could not be projected at
// duration 0 on either path: a record holding state only a policy already
// in force can have (a GLWB started before issue, a crediting term part
// run). Both paths must refuse it alike.
func skipInForceState(t *testing.T, id string, a, b error) bool {
	t.Helper()
	switch {
	case a == nil && b == nil:
		return false
	case a == nil || b == nil || a.Error() != b.Error():
		t.Fatalf("%s: errors %v / %v", id, a, b)
	}
	return true
}

// A policy issued on the first day of the first projection month (m = 0)
// is the duration-0 undated policy, cell by cell, for every product type:
// every product's new issue path is its duration-0 path. Only the opening
// reserve and cash value differ: nothing is in force at the valuation date.
func TestNewIssueMonthZeroIsDurationZero(t *testing.T) {
	const months = 240
	for _, ln := range nbLines {
		t.Run(ln.name, func(t *testing.T) {
			b, mps := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
			e := nbEngine(t, b, ln.product, nbValuation, months)
			for _, mp := range mps {
				if !mp.Annuity.FirstPaymentDate.IsZero() {
					continue // a date, not a deferral: the two issue dates below differ by a day
				}
				// A new sale opens with no account value: its premium is
				// credited in month 1 (checkNewSaleAV refuses both paths
				// otherwise).
				mp.AccountValue.Value = 0
				for i := range mp.FIA.Values {
					mp.FIA.Values[i] = 0
				}
				inforce, nb := mp, mp
				// An undated record at duration 0: a dated record issued on
				// the valuation date is in force, snapped to the 1st, and
				// has paid its first month.
				inforce.IssueDate, inforce.DurationMonths = time.Time{}, 0
				nb.IssueDate = nbValuation.AddDate(0, 0, 1)
				ri, err := e.Project(inforce)
				rn, errNB := e.Project(nb)
				if skipInForceState(t, mp.ID, err, errNB) {
					continue
				}
				if ri.ModelPoint.DurationMonths != 0 || rn.ModelPoint.DurationMonths != 0 || !rn.ModelPoint.NewIssue || ri.ModelPoint.NewIssue {
					t.Fatalf("%s: durations %d / %d, new issue %v / %v", mp.ID, ri.ModelPoint.DurationMonths, rn.ModelPoint.DurationMonths,
						ri.ModelPoint.NewIssue, rn.ModelPoint.NewIssue)
				}
				sameShifted(t, mp.ID, &rn.Flows, &ri.Flows, 0, 1)
				if rn.PV != ri.PV {
					t.Errorf("%s: PVs %+v, want %+v", mp.ID, rn.PV, ri.PV)
				}
				if rn.Summary.OpeningReserve != 0 || rn.Summary.OpeningCashValue != 0 {
					t.Errorf("%s: opening reserve %v, cash value %v, want 0", mp.ID, rn.Summary.OpeningReserve, rn.Summary.OpeningCashValue)
				}
			}
		})
	}
}

// A policy issued in projection month m is the same policy at duration 0
// on an engine whose valuation date is m months later and whose scenario
// files start at month m, placed at months m.. with every column 0 before:
// calendar years (mortality improvement), period starts and scenario rates
// are the true month's. Expense inflation is 0 here, so the expense index
// is 1 on both (see TestNewIssueExpenseInflation); PVs discount to the
// true valuation date.
func TestNewIssueIsShiftedProjection(t *testing.T) {
	const months, m = 240, 24
	for _, ln := range nbLines {
		t.Run(ln.name, func(t *testing.T) {
			b, mps := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
			setInflation(b, assumptions.Flat(0.0))
			e := nbEngine(t, b, ln.product, nbValuation, months)
			issue := e.PeriodStarts()[m]
			// The reference reads every scenario file from month m on through
			// files the test builds itself (offsetScenarios), not through
			// ShiftScenarios: a block ShiftScenarios forgets reads month t of
			// its file on the new issue's path and month m+t here.
			later := nbEngine(t, offsetScenarios(b, m), ln.product, issue.AddDate(0, 0, -1), months-m)
			later.SetScenario(e.Scenario())
			for _, mp := range mps {
				mp.IssueDate = issue
				ra, err := e.Project(mp)
				rb, errB := later.Project(mp)
				if skipInForceState(t, mp.ID, err, errB) {
					continue
				}
				if ra.ModelPoint.DurationMonths != -m || !ra.ModelPoint.NewIssue {
					t.Fatalf("%s: duration %d, new issue %v", mp.ID, ra.ModelPoint.DurationMonths, ra.ModelPoint.NewIssue)
				}
				sameShifted(t, mp.ID, &ra.Flows, &rb.Flows, m, e.discBOM[m])
				for s := 0; s < months; s++ {
					if !ra.Flows.PeriodStart[s].Equal(e.PeriodStarts()[s]) {
						t.Fatalf("%s: period start %d = %v", mp.ID, s, ra.Flows.PeriodStart[s])
					}
				}
				if got, want := ra.PV.Net().Total(), rb.PV.Net().Total()*e.discBOM[m]; math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
					t.Errorf("%s: PV of outgo %v, want %v (to the valuation date)", mp.ID, got, want)
				}
			}
		})
	}
}

// Expenses inflate from the valuation date, not from issue: a policy issued
// in month m pays (1+i)^(m/12) times the expenses of the same policy issued
// at the projection start, month for month from issue.
func TestNewIssueExpenseInflation(t *testing.T) {
	const months, m = 120, 30
	b, mps := nbLoad(t, "liability_assumptions.yaml", "actuarigo_standard.yaml", "modelpoints.csv", ProductPreneed)
	setInflation(b, assumptions.Flat(0.03))
	e := nbEngine(t, b, ProductPreneed, nbValuation, months)
	mp := mps[0]
	mp.IssueDate = e.PeriodStarts()[0]
	r0, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	mp.IssueDate = e.PeriodStarts()[m]
	rm, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	factor := math.Pow(1.03, float64(m)/12)
	for s := 0; s+m < months; s++ {
		got, want := rm.Flows.MaintenanceExpenses[s+m], r0.Flows.MaintenanceExpenses[s]*factor
		if math.Abs(got-want) > 1e-12*math.Max(1, want) || r0.Flows.MaintenanceExpenses[s] == 0 && s < 12 {
			t.Fatalf("month %d after issue: %v, want %v", s, got, want)
		}
	}
}

// Mortality improvement reads the true calendar year: a policy issued in
// month m has the improvement factor of the calendar years it lives
// through, not those of a policy issued at the projection start.
func TestNewIssueMortalityImprovementCalendar(t *testing.T) {
	const months, m = 120, 36
	b, mps := nbLoad(t, "liability_assumptions.yaml", "actuarigo_standard.yaml", "modelpoints.csv", ProductPreneed)
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{Rate: 0.01, Type: assumptions.Generational, BaseYear: 2000})
	e := nbEngine(t, b, ProductPreneed, nbValuation, months)
	mp := mps[0]
	mp.IssueDate = e.PeriodStarts()[m]
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	for s := m; s < months; s++ {
		cal := e.PeriodStarts()[s].Year()
		want := pb.Mortality.Qx(mp.IssueAge, (s-m)/12+1, cal, nbValuation.Year())
		if r.Flows.ImproveFactor[s] != want.Improvement || r.Flows.QxAnnual[s] != want.Q {
			t.Fatalf("month %d (%d): improvement %v, q %v, want %+v", s, cal, r.Flows.ImproveFactor[s], r.Flows.QxAnnual[s], want)
		}
	}
	if r.Flows.ImproveFactor[m] == r.Flows.ImproveFactor[m+12] {
		t.Fatal("the improvement factor does not move with the calendar year")
	}
}

// A policy issued in month 24 under a scenario-dependent product reads
// scenario month 24's rates in its first month: on a step scenario (2%
// before month 24, 8% from it) it credits what a policy issued at the
// projection start on a flat 8% scenario credits, month for month.
func TestNewIssueReadsScenarioMonth(t *testing.T) {
	const months, m = 120, 24
	step, mps := nbLoad(t, "fda_three_scenarios.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ProductFDA)
	flat, _ := nbLoad(t, "fda_three_scenarios.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ProductFDA)
	for _, sc := range []struct {
		b      *assumptions.Basis
		before float64
	}{{step, 0.02}, {flat, 0.08}} {
		r := *sc.b.AccountValue.InterestRates
		r.Scenarios = append(r.Scenarios[:0:0], r.Scenarios...)
		for i := range r.Scenarios {
			rows := make([][]float64, months)
			for s := range rows {
				rate := 0.08
				if s < m {
					rate = sc.before
				}
				rows[s] = make([]float64, len(r.Tenors))
				for k := range rows[s] {
					rows[s][k] = rate
				}
			}
			r.Scenarios[i].Rates = rows
		}
		av := *sc.b.AccountValue
		av.InterestRates = &r
		sc.b.AccountValue = &av
	}
	es, ef := nbEngine(t, step, ProductFDA, nbValuation, months), nbEngine(t, flat, ProductFDA, nbValuation, months)
	for _, mp := range mps {
		mp.AccountValue.Value = 0 // a new sale (checkNewSaleAV)
		mp.IssueDate = es.PeriodStarts()[m]
		rs, err := es.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		mp.IssueDate = ef.PeriodStarts()[0]
		rf, err := ef.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		moved := false
		for s := 0; s+m < months; s++ {
			if rs.Flows.CreditedRate[s+m] != rf.Flows.CreditedRate[s] {
				t.Fatalf("%s: credited rate %d months after issue %v, want %v", mp.ID, s, rs.Flows.CreditedRate[s+m], rf.Flows.CreditedRate[s])
			}
			moved = moved || rf.Flows.CreditedRate[s] != 0
		}
		for s := 0; s < m; s++ {
			if rs.Flows.CreditedRate[s] != 0 || rs.Flows.InForce[s] != 0 || rs.Flows.Premiums[s] != 0 {
				t.Fatalf("%s: month %d before issue has flows", mp.ID, s)
			}
		}
		if !moved {
			t.Fatalf("%s: credits nothing", mp.ID)
		}
	}
}

// An issue date after the valuation date is an error unless the engine
// allows new issues, and then it must be the first day of a projection
// month within the horizon.
func TestFutureIssueDates(t *testing.T) {
	b, mps := nbLoad(t, "liability_assumptions.yaml", "actuarigo_standard.yaml", "modelpoints.csv", ProductPreneed)
	e, err := NewEngine(b, Config{Product: ProductPreneed, HorizonMonths: 24, ValuationDate: nbValuation})
	if err != nil {
		t.Fatal(err)
	}
	mp := mps[0]
	mp.IssueDate = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "after the valuation date") {
		t.Errorf("in force: err = %v", err)
	}
	e.SetAllowFutureIssue(true)
	if r, err := e.Project(mp); err != nil || r.ModelPoint.DurationMonths != -1 {
		t.Errorf("new issue: duration %d, err = %v", r.ModelPoint.DurationMonths, err)
	}
	for date, want := range map[string]string{"2026-03-02": "first day of a projection month", "2028-02-01": "past the projection horizon"} {
		mp.IssueDate, _ = time.Parse(yamlx.DateLayout, date)
		if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", date, err, want)
		}
	}
}

// A line's treaties cede its new issues as they cede the in-force, from
// the issue month, unless applies_to scopes them to one or the other.
func TestNewIssueTreaties(t *testing.T) {
	b := wlBasis(t)
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 120, ValuationDate: nbValuation})
	if err != nil {
		t.Fatal(err)
	}
	e.SetAllowFutureIssue(true)
	e.SetReserveBasis(testReserves{})
	all, inforce, nb := coinsurance("all", 0.5, 0.1), coinsurance("inforce", 0.3, 0.1), coinsurance("nb", 0.2, 0.1)
	inforce.AppliesTo, nb.AppliesTo = reinsurance.ScopeInforceOnly, reinsurance.ScopeNewBusinessOnly
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{all, inforce, nb}, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	const m = 12
	mp := wlPoint()
	mp.DurationMonths = 0
	mp.IssueDate = e.PeriodStarts()[m]
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Treaties != "all;nb" || r.Summary.CededShareCoins != 0.7 {
		t.Errorf("new issue: treaties %q, share %v", r.Summary.Treaties, r.Summary.CededShareCoins)
	}
	for s := 0; s < 120; s++ {
		f := r.Flows
		if f.Ceded[0].Premiums[s] != 0.5*f.Premiums[s] || f.Ceded[1].Premiums[s] != 0 || f.Ceded[2].Premiums[s] != 0.2*f.Premiums[s] ||
			s < m && (f.Premiums[s] != 0 || f.Ceded[0].ReserveEOM[s] != 0) || s == m && f.Premiums[s] == 0 {
			t.Fatalf("month %d: premiums %v, ceded %v %v %v", s, f.Premiums[s], f.Ceded[0].Premiums[s], f.Ceded[1].Premiums[s], f.Ceded[2].Premiums[s])
		}
	}
	mp.IssueDate = nbValuation.AddDate(-1, 0, 0)
	r, err = e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Treaties != "all;inforce" || r.Summary.CededShareCoins != 0.8 {
		t.Errorf("in force: treaties %q, share %v", r.Summary.Treaties, r.Summary.CededShareCoins)
	}
}
