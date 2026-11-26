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
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// A new issue reads every scenario file of its basis from its issue month
// on: on the engine at the valuation date, through ShiftScenarios; on a
// reference engine whose valuation date is the issue month, through files
// the test builds itself, already starting at that month. The two reach
// the same month by different arithmetic, so a block ShiftScenarios
// forgets reads the wrong months on one path only.

var (
	ratesType  = reflect.TypeOf((*scenarios.InterestRates)(nil))
	levelsType = reflect.TypeOf((*scenarios.IndexLevels)(nil))
)

// mapScenarios returns a copy of b with every scenario file it holds (each
// *scenarios.InterestRates and *scenarios.IndexLevels field, at any depth
// of its blocks) replaced by f(path, file), path being the field's, such as
// "PolicyLoans.InterestRates". The blocks on the way to a field are copied;
// b is unchanged.
func mapScenarios(b *assumptions.Basis, f func(path string, file any) any) *assumptions.Basis {
	out := *b
	mapStruct(reflect.ValueOf(&out).Elem(), "", f)
	return &out
}

func mapStruct(v reflect.Value, path string, f func(string, any) any) {
	for i := 0; i < v.NumField(); i++ {
		ft, fv := v.Type().Field(i), v.Field(i)
		if !ft.IsExported() {
			continue
		}
		p := strings.TrimPrefix(path+"."+ft.Name, ".")
		switch {
		case fv.Type() == ratesType || fv.Type() == levelsType:
			if !fv.IsNil() {
				fv.Set(reflect.ValueOf(f(p, fv.Interface())))
			}
		case fv.Kind() == reflect.Pointer && fv.Type().Elem().Kind() == reflect.Struct && !fv.IsNil() && strings.Count(p, ".") < 3:
			c := reflect.New(fv.Type().Elem())
			c.Elem().Set(fv.Elem())
			mapStruct(c.Elem(), p, f)
			fv.Set(c)
		case fv.Kind() == reflect.Struct && strings.Count(p, ".") < 3:
			mapStruct(fv, p, f)
		}
	}
}

// scenarioFields lists the paths of the scenario files b holds.
func scenarioFields(b *assumptions.Basis) []string {
	var paths []string
	mapScenarios(b, func(p string, file any) any { paths = append(paths, p); return file })
	sort.Strings(paths)
	return paths
}

// offsetScenarios is b with every scenario file seen from projection month
// m: month t of each reads month m+t of the original, rebuilt row by row
// here (months past the file's end repeat its last, as the file reads).
func offsetScenarios(b *assumptions.Basis, m int) *assumptions.Basis {
	return mapScenarios(b, func(_ string, file any) any {
		switch f := file.(type) {
		case *scenarios.InterestRates:
			out := *f
			out.Scenarios = nil
			for _, s := range f.Scenarios {
				var rows [][]float64
				for t := m; t < len(s.Rates) || t == m; t++ {
					rows = append(rows, append([]float64(nil), s.Rates[min(t, len(s.Rates)-1)]...))
				}
				out.Scenarios = append(out.Scenarios, scenarios.Scenario{Number: s.Number, Rates: rows})
			}
			return &out
		case *scenarios.IndexLevels:
			out := *f
			out.Scenarios = nil
			for _, s := range f.Scenarios {
				var rows [][]float64
				for t := m; t < len(s.Levels) || t == m; t++ {
					rows = append(rows, append([]float64(nil), s.Levels[min(t, len(s.Levels)-1)]...))
				}
				out.Scenarios = append(out.Scenarios, scenarios.IndexScenario{Number: s.Number, Levels: rows})
			}
			return &out
		}
		panic("not a scenario file")
	})
}

// syntheticScenarios is b with every scenario file replaced by one of the
// same shape (tenors, indices, scenario count) over months from..from+n:
// the file at path varies month to month (interest rates by tenor and
// scenario around 4%, index levels on a wave), every other is flat. Two
// calls with the same path and from+t agree at month t.
func syntheticScenarios(b *assumptions.Basis, path string, from, n int) *assumptions.Basis {
	return mapScenarios(b, func(p string, file any) any {
		vary := p == path
		switch f := file.(type) {
		case *scenarios.InterestRates:
			out := *f
			out.Scenarios = make([]scenarios.Scenario, len(f.Scenarios))
			for i, s := range f.Scenarios {
				rows := make([][]float64, n+1)
				for t := range rows {
					rows[t] = make([]float64, len(f.Tenors))
					for k := range rows[t] {
						rows[t][k] = 0.04 + 0.002*float64(k)
						if vary {
							rows[t][k] += 0.015*math.Sin(0.29*float64(from+t)+float64(k)+0.7*float64(i)) + 0.0001*float64((from+t)%13)
						}
					}
				}
				out.Scenarios[i] = scenarios.Scenario{Number: s.Number, Rates: rows}
			}
			return &out
		case *scenarios.IndexLevels:
			out := *f
			out.Scenarios = make([]scenarios.IndexScenario, len(f.Scenarios))
			for i, s := range f.Scenarios {
				rows := make([][]float64, n+1)
				for t := range rows {
					rows[t] = make([]float64, len(f.Indices))
					for k := range rows[t] {
						rows[t][k] = 1000
						if vary {
							x := float64(from + t)
							rows[t][k] = 1000 * math.Exp(0.004*x+0.06*math.Sin(0.41*x+float64(k)+0.3*float64(i)))
						}
					}
				}
				out.Scenarios[i] = scenarios.IndexScenario{Number: s.Number, Levels: rows}
			}
			return &out
		}
		panic("not a scenario file")
	})
}

// shiftRows are the scenario files a basis can hold, one row each, on a
// fixture line whose projection reads it. TestShiftRowsCoverBasis keeps the
// list complete.
var shiftRows = []struct {
	field                        string // the field's path in assumptions.Basis
	product, basis, layout, data string
	extra                        string // YAML over the basis (a file extending it), or ""
	treaties                     string // a treaty file for the line, or ""
	reserves                     ReserveBasis
	nonforfeiture                NonforfeitureBasis
	set                          func(t *testing.T, b *assumptions.Basis)
	unread                       string // why no new issue reads the file today: the row checks ShiftScenarios alone
	engineOnly                   string // why ShiftScenarios leaves the file as it is: the row checks the projection alone
}{
	{field: "AccountValue.ContractTerms.InterestRates", product: ProductFDA, basis: "fda_three_scenarios.yaml", layout: "actuarigo_fda.yaml", data: "modelpoints_fda.csv"},
	{field: "UniversalLife.InterestRates", product: ProductUL, basis: "liability_assumptions_ul.yaml", layout: "actuarigo_ul.yaml", data: "modelpoints_ul.csv"},
	{field: "FixedIndexedAnnuity.ContractTerms.InterestRates", product: ProductFIA, basis: "liability_assumptions_fia.yaml", layout: "actuarigo_fia.yaml", data: "modelpoints_fia.csv"},
	{field: "FixedIndexedAnnuity.IndexLevels", product: ProductFIA, basis: "liability_assumptions_fia.yaml", layout: "actuarigo_fia.yaml", data: "modelpoints_fia.csv"},
	{field: "ISWL.InterestRates", product: ProductISWL, basis: "liability_assumptions_iswl.yaml", layout: "actuarigo_iswl.yaml", data: "modelpoints_iswl.csv"},
	// The IUL's strategies read the UL half's file (the basis' interest
	// scenarios); the indexed half holds one too, which nothing reads.
	{field: "IndexedUniversalLife.UL.InterestRates", product: ProductIUL, basis: "liability_assumptions_iul.yaml", layout: "actuarigo_iul.yaml", data: "modelpoints_iul.csv"},
	{field: "IndexedUniversalLife.Indexed.ContractTerms.InterestRates", product: ProductIUL, basis: "liability_assumptions_iul.yaml", layout: "actuarigo_iul.yaml", data: "modelpoints_iul.csv",
		unread: "an IUL reads the UL half's interest scenarios"},
	{field: "IndexedUniversalLife.Indexed.IndexLevels", product: ProductIUL, basis: "liability_assumptions_iul.yaml", layout: "actuarigo_iul.yaml", data: "modelpoints_iul.csv"},
	// The accumulations on the 5y rate (the fixture's is a specified rate).
	{field: "Dividends.InterestRates", product: ProductWholeLife, basis: "liability_assumptions_wl_par.yaml", layout: "actuarigo_par.yaml", data: "modelpoints_wl_par.csv",
		set: func(t *testing.T, b *assumptions.Basis) {
			d := *b.Dividends
			d.InterestRates, d.Scenario = shiftTemplate(t), 1
			d.AccumulationRate = assumptions.Flat(assumptions.FlooredRate{Source: scenarios.RateSource{Tenor: "5y", Scalar: 1}})
			b.Dividends = &d
		}},
	// The loan rate on the 5y rate plus 2%.
	{field: "PolicyLoans.InterestRates", product: ProductWholeLife, basis: "wl_loans_variable.yaml", layout: "actuarigo_loans.yaml", data: "modelpoints_wl_loans.csv",
		nonforfeiture: risingNF{}, unread: "a loan rate is read on a loan balance, and a new issue has none (new loans are not modeled)"},
	// A modco rate on the 10y rate, on a line whose blocks read no scenario
	// file: the projection's.
	{field: "ProjectionInterestRates", product: ProductPreneed, basis: "liability_assumptions.yaml", layout: "actuarigo_standard.yaml", data: "modelpoints.csv",
		treaties: "reinsurance_fda.yaml", reserves: testReserves{},
		engineOnly: "the modco rates are read once per engine, and from(m) starts their paths at month m",
		set:        func(t *testing.T, b *assumptions.Basis) { b.ProjectionInterestRates = shiftTemplate(t) }},
}

// shiftKnownGaps are the rows ShiftScenarios is known to get wrong, by
// audit finding: each must still fail (the test says when it no longer
// does, so the entry goes with the fix).
var shiftKnownGaps = map[string]string{}

func shiftTemplate(t *testing.T) *scenarios.InterestRates {
	t.Helper()
	r, err := scenarios.LoadInterestRates("../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

// extendBasis loads a testdata basis with YAML over it, through a file
// extending it.
func extendBasis(t *testing.T, basis, yaml string) *assumptions.Basis {
	t.Helper()
	path, err := filepath.Abs("../testdata/" + basis)
	if err != nil {
		t.Fatal(err)
	}
	over := filepath.Join(t.TempDir(), "over.yaml")
	if err := os.WriteFile(over, []byte("format_version: 2\nextends: "+path+"\n"+yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(over)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every scenario file a shipped basis (and a row's set-up) holds has its
// row: a new block reading a scenario file needs one.
func TestShiftRowsCoverBasis(t *testing.T) {
	rows := map[string]bool{}
	for _, r := range shiftRows {
		rows[r.field] = true
	}
	for _, ln := range nbLines {
		b, _ := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
		for _, f := range scenarioFields(b) {
			if !rows[f] {
				t.Errorf("%s holds %s, which has no row in shiftRows", ln.basis, f)
			}
		}
	}
}

// Each row, two ways, on a basis whose one scenario file varies month to
// month (the others flat):
//   - ShiftScenarios(m) of it holds, at the row's field, month m+t of the
//     file at month t, against the file built from month m here;
//   - the line's policies issued in month m, against the same policies at
//     duration 0 on a reference engine from month m whose varying file
//     starts at month m (a row whose file no new issue reads says why, and
//     checks the first way alone; one ShiftScenarios leaves as it is, the
//     second alone).
//
// Only the row's own file can make it fail.
func TestNewIssueShiftsEveryScenarioFile(t *testing.T) {
	const months, m = 240, 24
	for _, row := range shiftRows {
		t.Run(row.field, func(t *testing.T) {
			b, mps := nbLoad(t, row.basis, row.layout, row.data, row.product)
			if row.extra != "" {
				b = extendBasis(t, row.basis, row.extra)
			}
			b.ExpenseInflation = assumptions.Flat(0.0)
			if row.set != nil {
				row.set(t, b)
			}
			fields := scenarioFields(b)
			if i := sort.SearchStrings(fields, row.field); i == len(fields) || fields[i] != row.field {
				t.Fatalf("%s holds no %s (it holds %v)", row.basis, row.field, fields)
			}
			varying, from := syntheticScenarios(b, row.field, 0, months), syntheticScenarios(b, row.field, m, months-m)
			var diffs []string
			if row.engineOnly == "" {
				diffs = sameFile(row.field, scenarioFile(varying.ShiftScenarios(m), row.field), scenarioFile(from, row.field), months-m)
			}
			if row.unread == "" {
				diffs = append(diffs, newIssueDiffs(t, row.product, row.treaties, row.reserves, row.nonforfeiture, b, mps, row.field, months, m)...)
			} else if newIssueReads(t, row.product, row.treaties, row.reserves, row.nonforfeiture, b, mps, row.field, months, m) {
				t.Errorf("a new issue reads %s now (row unread: %s): drop unread so the row checks the projection too", row.field, row.unread)
			}
			if finding, known := shiftKnownGaps[row.field]; known {
				if len(diffs) == 0 {
					t.Errorf("%s is shifted now: remove it from shiftKnownGaps (known: %s)", row.field, finding)
				} else {
					t.Logf("FAIL (known: %s): %s is not shifted; first difference: %s", finding, row.field, diffs[0])
				}
				return
			}
			for i, d := range diffs {
				if i == 6 {
					break
				}
				t.Error(d)
			}
		})
	}
}

// scenarioFile is the scenario file at path in b.
func scenarioFile(b *assumptions.Basis, path string) any {
	var file any
	mapScenarios(b, func(p string, f any) any {
		if p == path {
			file = f
		}
		return f
	})
	return file
}

// sameFile compares two scenario files' values over months 0..n.
func sameFile(path string, got, want any, n int) []string {
	var diffs []string
	value := func(f any, s, t, k int) float64 {
		switch f := f.(type) {
		case *scenarios.InterestRates:
			return f.Scenarios[s].Rate(t, k)
		case *scenarios.IndexLevels:
			return f.Scenarios[s].Level(t, k)
		}
		panic("not a scenario file")
	}
	shape := func(f any) (int, int) {
		switch f := f.(type) {
		case *scenarios.InterestRates:
			return len(f.Scenarios), len(f.Tenors)
		case *scenarios.IndexLevels:
			return len(f.Scenarios), len(f.Indices)
		}
		panic("not a scenario file")
	}
	ns, nk := shape(want)
	for s := 0; s < ns; s++ {
		for t := 0; t <= n; t++ {
			for k := 0; k < nk; k++ {
				if g, w := value(got, s, t, k), value(want, s, t, k); g != w {
					return append(diffs, fmt.Sprintf("ShiftScenarios: %s scenario %d month %d column %d = %v, want %v (month %d of the file)", path, s+1, t, k, g, w, t+24))
				}
			}
		}
	}
	return diffs
}

// shiftEngines are a row's three engines: at the valuation date with the
// row's file varying (e) and with every file flat (flat), and at month m
// with the varying file from month m (later).
func shiftEngines(t *testing.T, product, treaties string, reserves ReserveBasis, nf NonforfeitureBasis, b *assumptions.Basis, field string, months, m int) (e, flat, later *Engine) {
	t.Helper()
	var ts *reinsurance.Treaties
	if treaties != "" {
		var err error
		if ts, err = reinsurance.Load("../testdata/" + treaties); err != nil {
			t.Fatal(err)
		}
	}
	engine := func(b *assumptions.Basis, valuation int) *Engine {
		day := nbValuation
		if valuation > 0 {
			day = nbEngine(t, b, product, nbValuation, months).PeriodStarts()[valuation].AddDate(0, 0, -1)
		}
		e := nbEngine(t, b, product, day, months-valuation)
		if reserves != nil {
			e.SetReserveBasis(reserves)
		}
		if nf != nil {
			e.SetNonforfeitureBasis(nf)
		}
		if ts != nil {
			if err := e.SetTreaties(ts); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	e = engine(syntheticScenarios(b, field, 0, months), 0)
	flat = engine(syntheticScenarios(b, "", 0, months), 0)
	later = engine(syntheticScenarios(b, field, m, months-m), m)
	if err := later.SetScenario(e.Scenario()); err != nil {
		t.Fatal(err)
	}
	return e, flat, later
}

// newSale is mp issued on date: a new sale opens with no account value
// (its premium is credited in its first month).
func newSale(mp ModelPoint, issue time.Time) ModelPoint {
	mp.IssueDate = issue
	mp.AccountValue.Value = 0
	mp.FIA.Values = append([]float64(nil), mp.FIA.Values...)
	for i := range mp.FIA.Values {
		mp.FIA.Values[i] = 0
	}
	return mp
}

// newIssueDiffs projects the policies issued in month m on both paths and
// returns how they differ; it fails the test when no policy's projection
// reads the row's file (on flat files it is the same), as the row would
// then test nothing.
func newIssueDiffs(t *testing.T, product, treaties string, reserves ReserveBasis, nf NonforfeitureBasis, b *assumptions.Basis, mps []ModelPoint, field string, months, m int) []string {
	t.Helper()
	e, flat, later := shiftEngines(t, product, treaties, reserves, nf, b, field, months, m)
	var diffs []string
	read := false
	for _, mp := range mps {
		mp = newSale(mp, e.PeriodStarts()[m])
		ra, err := e.Project(mp)
		rb, errB := later.Project(mp)
		if skipInForceState(t, mp.ID, err, errB) {
			continue
		}
		diffs = append(diffs, shiftedDiffs(mp.ID, &ra.Flows, &rb.Flows, m, e.discBOM[m])...)
		if rf, err := flat.Project(mp); err == nil && len(shiftedDiffs(mp.ID, &ra.Flows, &rf.Flows, 0, 1)) > 0 {
			read = true
		}
	}
	if !read {
		t.Fatalf("no new issue reads %s month by month, so the row tests nothing", field)
	}
	return diffs
}

// newIssueReads reports whether any policy issued in month m reads the
// row's file (its projection differs on flat files).
func newIssueReads(t *testing.T, product, treaties string, reserves ReserveBasis, nf NonforfeitureBasis, b *assumptions.Basis, mps []ModelPoint, field string, months, m int) bool {
	t.Helper()
	e, flat, _ := shiftEngines(t, product, treaties, reserves, nf, b, field, months, m)
	for _, mp := range mps {
		mp = newSale(mp, e.PeriodStarts()[m])
		ra, err := e.Project(mp)
		rf, errF := flat.Project(mp)
		if err == nil && errF == nil && len(shiftedDiffs(mp.ID, &ra.Flows, &rf.Flows, 0, 1)) > 0 {
			return true
		}
	}
	return false
}
