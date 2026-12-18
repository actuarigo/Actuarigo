package runner

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/projection"
)

// rolledLine is a line's in-force records, read seriatim, and its
// prepared engine, for the rolled snapshot's identity.
type rolledLine struct {
	pl  *preparedLine
	mps []projection.ModelPoint
}

// goldenLine reads line of the run on projection file proj (relative to
// the golden inputs, or absolute).
func goldenLine(t *testing.T, proj, line string) rolledLine {
	t.Helper()
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	if !filepath.IsAbs(proj) {
		proj = in(proj)
	}
	o := Options{Projection: withPVReserves(t, proj),
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: "none",
		Seriatim: true, Workers: 1, Batch: 100, Log: io.Discard}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		if l.Name != line {
			continue
		}
		pl, err := prepareLine(l, sh)
		if err != nil {
			t.Fatal(err)
		}
		src, f, err := pl.openInforce(sh)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		out := rolledLine{pl: pl}
		for {
			mp, err := src.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			out.mps = append(out.mps, mp)
		}
		return out
	}
	t.Fatalf("no line %s in %s", line, proj)
	return rolledLine{}
}

// project projects mps on e, with every record's detail when keep is set:
// the total and the results.
func project(t *testing.T, e *projection.Engine, mps []projection.ModelPoint, keep bool) (*projection.Aggregate, []projection.Result) {
	t.Helper()
	var results []projection.Result
	opt := projection.RunOptions{Workers: 1, BatchSize: 100}
	if keep {
		opt.Detail = func(projection.ModelPoint) bool { return true }
		opt.OnDetail = func(r projection.Result) error { results = append(results, r); return nil }
	}
	res, err := e.Run(context.Background(), projection.NewSliceSource(mps), opt)
	if err != nil {
		t.Fatal(err)
	}
	return res.Groups[projection.TotalGroup], results
}

// rollLine rolls every record of l to month m: the rolled records, the
// base records rolled (the refused left out) and the refusals by record.
func rollLine(t *testing.T, l rolledLine, m int) (rolled, kept []projection.ModelPoint, refused map[string]string) {
	t.Helper()
	roll, err := l.pl.engine.ForRoll(m)
	if err != nil {
		t.Fatal(err)
	}
	_, results := project(t, roll, l.mps, true)
	refused = map[string]string{}
	for i := range results {
		r := &results[i]
		recs, err := l.pl.engine.RollRecord(&r.ModelPoint, r, m)
		if err != nil {
			refused[r.ModelPointID] = err.Error()
			continue
		}
		rolled = append(rolled, recs...)
		kept = append(kept, l.mps[i])
	}
	return rolled, kept, refused
}

// monthlyDiff compares every monthly column of base (n months) from month m
// on with rolled's (n − m months), at a relative tol: the first few
// differences, "" when none.
func monthlyDiff(base, rolled any, n, m int, tol float64) string {
	var diffs []string
	var walk func(path string, b, r reflect.Value)
	walk = func(path string, b, r reflect.Value) {
		if len(diffs) >= 12 {
			return
		}
		switch b.Kind() {
		case reflect.Pointer:
			if b.IsNil() || r.IsNil() {
				// A feature aggregate on one side only: equal when its
				// months from m on are all 0 (a rider gone before t).
				if b.IsNil() != r.IsNil() {
					side, from, want := b, m, n
					if b.IsNil() {
						side, from, want = r, 0, n-m
					}
					if p := nonZeroFrom(side.Elem(), from, want); p != "" {
						diffs = append(diffs, path+p+": nil on the other side")
					}
				}
				return
			}
			walk(path, b.Elem(), r.Elem())
		case reflect.Struct:
			for i := 0; i < b.NumField(); i++ {
				if !b.Type().Field(i).IsExported() {
					continue
				}
				walk(path+"."+b.Type().Field(i).Name, b.Field(i), r.Field(i))
			}
		case reflect.Map:
			for _, k := range b.MapKeys() {
				rv := r.MapIndex(k)
				if !rv.IsValid() {
					continue
				}
				walk(fmt.Sprintf("%s[%v]", path, k), b.MapIndex(k), rv)
			}
		case reflect.Slice:
			if b.Type().Elem().Kind() == reflect.Float64 {
				if b.Len() != n {
					return
				}
				if r.Len() != n-m {
					diffs = append(diffs, fmt.Sprintf("%s: %d months rolled, want %d", path, r.Len(), n-m))
					return
				}
				// A value near 0 is compared at the column's scale, and at
				// least to 1e-8 absolute: an account value contract's kinks
				// (the minimum cash value against the account value, the
				// surrender charge's sign) leave a rounding difference of a
				// few 1e-12 where both sides are 0 to the precision of the
				// amounts they net (VB01_4d).
				floor := 1e-3
				for k := m; k < n; k++ {
					floor = math.Max(floor, 1e-3*math.Abs(b.Index(k).Float()))
				}
				floor = math.Max(floor, 1e-8/tol)
				for k := 0; k < n-m; k++ {
					x, y := b.Index(m+k).Float(), r.Index(k).Float()
					if math.Abs(x-y) > tol*math.Max(math.Max(math.Abs(x), math.Abs(y)), floor) {
						diffs = append(diffs, fmt.Sprintf("%s[%d]: base %.12g, rolled %.12g", path, m+k, x, y))
						return
					}
				}
				return
			}
			if b.Type().Elem().Kind() == reflect.Struct || b.Type().Elem().Kind() == reflect.Pointer {
				for i := 0; i < min(b.Len(), r.Len()); i++ {
					walk(fmt.Sprintf("%s[%d]", path, i), b.Index(i), r.Index(i))
				}
			}
		}
	}
	walk("", reflect.ValueOf(base), reflect.ValueOf(rolled))
	return strings.Join(diffs, "\n")
}

// nonZeroFrom is the path of the first monthly column (want months long) of
// v that is not 0 from month from on, "" when none.
func nonZeroFrom(v reflect.Value, from, want int) string {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return nonZeroFrom(v.Elem(), from, want)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				if p := nonZeroFrom(v.Field(i), from, want); p != "" {
					return "." + v.Type().Field(i).Name + p
				}
			}
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Float64 && v.Len() == want {
			for k := from; k < want; k++ {
				if v.Index(k).Float() != 0 {
					return fmt.Sprintf("[%d]", k)
				}
			}
			return ""
		}
		for i := 0; i < v.Len(); i++ {
			if p := nonZeroFrom(v.Index(i), from, want); p != "" {
				return fmt.Sprintf("[%d]%s", i, p)
			}
		}
	}
	return ""
}

// TestRolledIdentity: the rolled in-force projected from the valuation date
// + t gives the base projection's months t+1… to the horizon, to 1e-9
// relative, on every aggregate column, on every golden line of the
// supported products, single scenario, at t = 1, 12 and 37. The records
// refused (a feature whose state at t is not exported yet, VB01_4d) are
// listed with their refusal, every record by its id (refusedAt: at each t),
// and the identity holds on the others.
func TestRolledIdentity(t *testing.T) {
	ridersTerm := ridersTermProjection(t)
	// Two riders on a secondary life, both surviving apart: a 4-cohort split (VB01_13c).
	ridersTwo := ridersProjection(t, "riders_two_apart", "modelpoints_riders_two_apart.csv", "riders_term_two_apart.yaml")
	for _, c := range []struct {
		proj, line string
		refused    map[string]string         // record → its refusal text, at every t
		refusedAt  map[int]map[string]string // t → record → its refusal text, in place of refused
	}{
		{"projection.yaml", "preneed", nil, nil},
		{"projection.yaml", "term", nil, nil},
		{"projection.yaml", "endowment", nil, nil},
		{"projection.yaml", "spia", map[string]string{"SPJ50CR_M68_F65_M": "a refund on a joint annuity with a reduced survivor payment is not supported yet (VB01_4d)"}, nil},
		{"projection_par.yaml", "wl_par", nil, nil},
		{"projection_par.yaml", "wl_bonus", nil, nil},
		{"projection_plt.yaml", "term_plt", nil, nil},
		{"projection_plt.yaml", "term_plt_every_jump", nil, nil}, // a shock lapse at every ART anniversary
		{"projection_wl.yaml", "wl", nil, nil},                   // every record elects ETI: the ETI groups are their own records
		{"projection_rates.yaml", "term_rates", nil, nil},        // TDEC_M40_M: a rate_per_1000 premium on a face that changes (premium_face)
		{"projection_alm.yaml", "spia", map[string]string{"SPJ50CR_M68_F65_M": "a refund on a joint annuity with a reduced survivor payment is not supported yet (VB01_4d)"}, nil},
		{ridersTerm, "riders_term", nil, nil},
		{ridersTwo, "riders_two_apart", nil, nil},
		{"projection_alm.yaml", "fda", nil, nil},
		{"projection_av.yaml", "fda_flex", nil, nil},
		{"projection.yaml", "fia_flex", nil, nil},
		{"projection.yaml", "fda", nil, nil}, // GLWB cells gaining starters after t carry their withdrawing pool (VB01_13c)
		{"projection.yaml", "fia", nil, nil},
		{"projection_av.yaml", "ul", nil, nil},
		{"projection.yaml", "ulsg", nil, nil},
		{"projection.yaml", "iul", nil, nil},
		{"projection_av.yaml", "iul", nil, nil},
		{"projection_iul_loans.yaml", "iul_loans", nil, nil},
		{"projection.yaml", "iswl", nil, nil},
		{"projection_av.yaml", "iswl", nil, nil},
	} {
		t.Run(filepath.Base(c.proj)+"/"+c.line, func(t *testing.T) {
			l := goldenLine(t, c.proj, c.line)
			n := l.pl.engine.Months()
			for _, m := range []int{1, 12, 37} {
				rolled, kept, refused := rollLine(t, l, m)
				want := c.refused
				if c.refusedAt != nil {
					want = c.refusedAt[m]
				}
				for id, why := range refused {
					if w, ok := want[id]; !ok || !strings.Contains(why, w) {
						t.Errorf("t=%d: %s refused: %s", m, id, why)
					}
				}
				for id := range want {
					if _, ok := refused[id]; !ok {
						t.Errorf("t=%d: %s not refused", m, id)
					}
				}
				base, _ := project(t, l.pl.engine, kept, false)
				sub, err := l.pl.engine.Rolled(m)
				if err != nil {
					t.Fatal(err)
				}
				got, _ := project(t, sub, rolled, false)
				if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
					t.Errorf("t=%d:\n%s", m, d)
				}
			}
		})
	}
}

// ridersTermProjection writes a projection file for the term rider test
// line (testdata/modelpoints_riders_term.csv: a term rider on a secondary
// life, which survives apart from the base), as tools/run_outputs.sh runs it.
func ridersTermProjection(t *testing.T) string {
	t.Helper()
	return withFixtureScenarios(t, ridersProjection(t, "riders_term", "modelpoints_riders_term.csv", "riders_term.yaml"))
}

// ridersProjection is a projection file of one term line, name, on the
// testdata in-force file inforce and riders basis basis (VB01_13c: the
// two riders surviving apart's).
func ridersProjection(t *testing.T, name, inforce, basis string) string {
	t.Helper()
	td, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	y := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - name: %s\n    product: term\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
		name, filepath.Join(td, inforce), filepath.Join(td, "inforce", "actuarigo_riders.yaml"), filepath.Join(td, basis))
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// TestRollSnapshotFiles: the files RollSnapshot writes read back through
// their own layout, and projected from the valuation date + t, give the
// base's months t+1… (the identity through the files, not the records in
// memory); a line refused leaves no file.
func TestRollSnapshotFiles(t *testing.T) {
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	o := Options{Projection: in("projection.yaml"), Lines: "preneed,term,endowment",
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}
	const m = 12
	dir := t.TempDir()
	if err := RollSnapshot(o, m, dir); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"preneed", "term", "endowment"} {
		l := goldenLine(t, "projection.yaml", line)
		base, _ := project(t, l.pl.engine, l.mps, false)
		data, layName := rolledInforceFiles(m)
		lay, err := projection.LoadInforceLayout(filepath.Join(dir, "rolled", line, layName))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		f, err := os.Open(filepath.Join(dir, "rolled", line, data))
		if err != nil {
			t.Fatal(err)
		}
		mps, err := projection.ReadInforce(f, lay.ForBasis(l.pl.basis), l.pl.line.Product)
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		sub, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := project(t, sub, mps, false)
		if d := monthlyDiff(base, got, l.pl.engine.Months(), m, 1e-9); d != "" {
			t.Errorf("%s:\n%s", line, d)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "rolled", "scenarios", "interest_t12.yaml")); err != nil {
		t.Error(err)
	}

	// A refused line (SPIA's reduced joint refund record) refuses the
	// snapshot before anything is written.
	o.Lines = "term,spia"
	dir = t.TempDir()
	err := RollSnapshot(o, m, dir)
	if err == nil || !strings.Contains(err.Error(), "a refund on a joint annuity with a reduced survivor payment is not supported yet (VB01_4d)") {
		t.Fatalf("got %v", err)
	}
	if id := "SPJ50CR_M68_F65_M"; strings.Count(err.Error(), id) != 1 {
		t.Errorf("the refusal names the record %d times: %v", strings.Count(err.Error(), id), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rolled")); !os.IsNotExist(err) {
		t.Errorf("a refused snapshot wrote %s", filepath.Join(dir, "rolled"))
	}
}

// TestRollSnapshotFilesAccountValue: the account value lines' rolled files
// (VB01_4d: account values, the minimum cash value, the declared rate,
// the FIA strategies' values, current parameters, returns to date and
// allocation) read back through their written layout and give the base's
// months t… on Rolled(t).
func TestRollSnapshotFilesAccountValue(t *testing.T) {
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	// The golden fda and fia lines' GLWB cells gain starters after t: their
	// withdrawing pool is carried on the record (glwb_withdrawing_*, VB01_13c).
	for _, c := range []struct{ proj, line string }{{"projection.yaml", "fia_flex"}, {"projection_av.yaml", "fda_flex"}, {"projection_alm.yaml", "fda"}, {"projection.yaml", "fda"}, {"projection.yaml", "fia"}} {
		for _, m := range []int{1, 12, 37} {
			o := Options{Projection: in(c.proj), Lines: c.line,
				Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}
			dir := t.TempDir()
			if err := RollSnapshot(o, m, dir); err != nil {
				t.Fatalf("%s t=%d: %v", c.line, m, err)
			}
			l := goldenLine(t, c.proj, c.line)
			base, _ := project(t, l.pl.engine, l.mps, false)
			data, layName := rolledInforceFiles(m)
			lay, err := projection.LoadInforceLayout(filepath.Join(dir, "rolled", c.line, layName))
			if err != nil {
				t.Fatalf("%s: %v", c.line, err)
			}
			f, err := os.Open(filepath.Join(dir, "rolled", c.line, data))
			if err != nil {
				t.Fatal(err)
			}
			mps, err := projection.ReadInforce(f, lay.ForBasis(l.pl.basis), l.pl.line.Product)
			f.Close()
			if err != nil {
				t.Fatalf("%s t=%d: %v", c.line, m, err)
			}
			sub, err := l.pl.engine.Rolled(m)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := project(t, sub, mps, false)
			if d := monthlyDiff(base, got, l.pl.engine.Months(), m, 1e-9); d != "" {
				t.Errorf("%s t=%d:\n%s", c.line, m, d)
			}
		}
	}
}

// TestRolledJointSplit: a joint SPIA record splits into its states, ids
// <id>.b, <id>.p, <id>.s, each scaled by its expected count; their
// projection sums to the record's from month t (on every aggregate
// column).
func TestRolledJointSplit(t *testing.T) {
	l := goldenLine(t, "projection.yaml", "spia")
	const m = 37
	i := slices.IndexFunc(l.mps, func(mp projection.ModelPoint) bool { return mp.ID == "SPJ50_M70_F68_Q" })
	if i < 0 {
		t.Fatal("no joint record")
	}
	roll, err := l.pl.engine.ForRoll(m)
	if err != nil {
		t.Fatal(err)
	}
	_, results := project(t, roll, l.mps[i:i+1], true)
	r := &results[0]
	recs, err := l.pl.engine.RollRecord(&r.ModelPoint, r, m)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	sum := 0.0
	for _, x := range recs {
		ids = append(ids, x.ID)
		sum += x.PolicyCount
	}
	if !slices.Equal(ids, []string{"SPJ50_M70_F68_Q.b", "SPJ50_M70_F68_Q.p", "SPJ50_M70_F68_Q.s"}) {
		t.Fatalf("split into %v", ids)
	}
	a := r.Flows.Annuity
	if want := a.BothAlive[m] + a.PrimaryOnly[m] + a.SecondaryOnly[m]; math.Abs(sum-want) > 1e-12*want {
		t.Errorf("counts sum to %v, want %v", sum, want)
	}
	base, _ := project(t, l.pl.engine, l.mps[i:i+1], false)
	sub, _ := l.pl.engine.Rolled(m)
	got, _ := project(t, sub, recs, false)
	if d := monthlyDiff(base, got, l.pl.engine.Months(), m, 1e-9); d != "" {
		t.Error(d)
	}
}

// TestRolledIdentityLoans: a preneed record with a material loan balance
// (half its cash value at the valuation date) rolls to t = 1, 12 and 37 with
// the identity, and a loan balance 0.1% off at t breaks it: the identity
// sees the loan.
func TestRolledIdentityLoans(t *testing.T) {
	l := goldenLine(t, "projection.yaml", "preneed")
	_, results := project(t, l.pl.engine, l.mps, true)
	best, cv := -1, 0.0
	for i := range results {
		if v := results[i].Flows.CashValue[0]; v > cv && results[i].Flows.Loans != nil {
			best, cv = i, v
		}
	}
	if best < 0 {
		t.Fatal("no preneed record with a cash value and policy loans")
	}
	mp := l.mps[best]
	mp.Loans.Balance = cv / 2
	one := rolledLine{pl: l.pl, mps: []projection.ModelPoint{mp}}
	n := l.pl.engine.Months()
	for _, m := range []int{1, 12, 37} {
		rolled, kept, refused := rollLine(t, one, m)
		if len(refused) > 0 || len(rolled) == 0 {
			t.Fatalf("t=%d: refused %v, rolled %d records", m, refused, len(rolled))
		}
		base, _ := project(t, l.pl.engine, kept, false)
		sub, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := project(t, sub, rolled, false)
		if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
			t.Errorf("t=%d:\n%s", m, d)
		}
		off := slices.Clone(rolled)
		for i := range off {
			if off[i].Loans.Balance <= 0 {
				t.Fatalf("t=%d: %s rolled with no loan", m, off[i].ID)
			}
			off[i].Loans.Balance *= 1.001
		}
		got, _ = project(t, sub, off, false)
		if monthlyDiff(base, got, n, m, 1e-9) == "" {
			t.Errorf("t=%d: a loan balance 0.1%% off still gives the identity", m)
		}
	}
}

// TestRollSnapshotRefusesDuplicateIDs: an in-force file with a record id on
// two rows is refused, naming the rows, and nothing is written.
func TestRollSnapshotRefusesDuplicateIDs(t *testing.T) {
	td, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_riders_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	dup := filepath.Join(dir, "dup.csv")
	if err := os.WriteFile(dup, []byte(strings.Join(append(lines, lines[1]), "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	y := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - name: riders_term\n    product: term\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
		dup, filepath.Join(td, "inforce", "actuarigo_riders.yaml"), filepath.Join(td, "riders_term.yaml"))
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	err = RollSnapshot(Options{Projection: withPVReserves(t, p), Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"),
		Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}, 12, out)
	if err == nil || !strings.Contains(err.Error(), "is on data rows 1 and "+fmt.Sprint(len(lines))) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "rolled")); !os.IsNotExist(err) {
		t.Error("a refused snapshot wrote files")
	}
}

// TestRolledHeldLimit: the records and files a rolled snapshot holds
// before writing are counted against the in-flight limit, refused over it
// with the limit's error (RollSnapshot then writes nothing: every line rolls
// before any file is written).
func TestRolledHeldLimit(t *testing.T) {
	defer projection.SetInFlightLimitForTest(1000)()
	var h rolledHeld
	if err := h.add(rolledRowBytes([]string{"A", "12.5"}, map[string]string{"policy_count": "11.25"})); err != nil {
		t.Fatal(err)
	}
	err := h.add(900)
	if err == nil || !strings.Contains(err.Error(), "the rolled snapshot's records held before writing (bytes)") || !strings.Contains(err.Error(), "over the limit of 1000") {
		t.Fatalf("got %v", err)
	}
}

// TestRollSnapshotReadPath: end to end, RollSnapshot's written in-force file
// read back through its written layout on the runner's own read path (the
// line prepared from the files, prepareLine, and its reader, openInforce),
// projected on the base engine as seen from month t (Rolled), gives the
// base's months t… on every aggregate column by group (plan code), to 1e-9
// relative. The identity is on Rolled(t): a plain run of the rolled files at
// the valuation date + t restarts what the files do not hold (the expense
// inflation index), so it is not identical yet (the expected rung, VB01_8a,
// projects on Rolled(t)).
func TestRollSnapshotReadPath(t *testing.T) {
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	for _, c := range []struct{ proj, lines string }{
		{"projection.yaml", "preneed,term,endowment"},
		{"projection_wl.yaml", "wl"},
		{"projection_par.yaml", "wl_par,wl_bonus"},
		{"projection_plt.yaml", "term_plt,term_plt_every_jump"},
	} {
		o := Options{Projection: in(c.proj), Lines: c.lines,
			Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}
		sh, lines, err := load(o, newRunInputs())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []int{1, 12, 37} {
			dir := t.TempDir()
			if err := RollSnapshot(o, m, dir); err != nil {
				t.Fatalf("%s t=%d: %v", c.proj, m, err)
			}
			for _, l := range lines {
				pl, err := prepareLine(l, sh)
				if err != nil {
					t.Fatal(err)
				}
				byPlan := projection.RunOptions{Workers: 1, BatchSize: 100, GroupBy: func(mp projection.ModelPoint) string { return mp.PlanCode }}
				src, f, err := pl.openInforce(sh)
				if err != nil {
					t.Fatal(err)
				}
				base, err := pl.engine.Run(context.Background(), src, byPlan)
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
				// The rolled files as a line of their own, read as a run reads them.
				data, lay := rolledInforceFiles(m)
				rl := l
				rl.Inforce, rl.InforceLayout = filepath.Join(dir, "rolled", l.Name, data), filepath.Join(dir, "rolled", l.Name, lay)
				rpl, err := prepareLine(rl, sh)
				if err != nil {
					t.Fatalf("%s t=%d: %v", l.Name, m, err)
				}
				src, f, err = rpl.openInforce(sh)
				if err != nil {
					t.Fatal(err)
				}
				sub, err := pl.engine.Rolled(m)
				if err != nil {
					t.Fatal(err)
				}
				got, err := sub.Run(context.Background(), src, byPlan)
				f.Close()
				if err != nil {
					t.Fatalf("%s t=%d: %v", l.Name, m, err)
				}
				for k, g := range base.Groups {
					r, ok := got.Groups[k]
					if !ok {
						if d := nonZeroFrom(reflect.ValueOf(g), m, pl.engine.Months()); d != "" {
							t.Errorf("%s t=%d group %q: not in the rolled run, and %s is not 0", l.Name, m, k, d)
						}
						continue
					}
					if d := monthlyDiff(g, r, pl.engine.Months(), m, 1e-9); d != "" {
						t.Errorf("%s t=%d group %q:\n%s", l.Name, m, k, d)
					}
				}
			}
		}
	}
}

// TestRollSnapshotHoldings: with statements on an asset portfolio of bonds
// and cash, RollSnapshot writes the company's holdings at t
// (rolled/assets/holdings_t<t>.csv, its layout and cash_t<t>.csv); the
// company's assets projected from them at the valuation date + t (on the
// scenarios seen from t, the same liability cash flows from t) give the
// base's asset results from month t on. A floater is refused before any
// file is written.
func TestRollSnapshotHoldings(t *testing.T) {
	td, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	in := func(f string) string { return filepath.Join(td, "golden", "inputs", f) }
	raw, err := os.ReadFile(filepath.Join(td, "assets", "asset_inforce.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var fixed []string // the fixture's bonds without its floater
	for _, row := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if !strings.Contains(row, ",float,") {
			fixed = append(fixed, row)
		}
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// The company's pool: one portfolio of one class on the holdings
	// (Actuarigo's own columns), what they cost and how they default its
	// class's and the method its portfolio's, held to maturity; the
	// projection is the golden one extending to list it.
	modelOn := func(tag, inforce, method, cashflows string) string {
		port := write("portfolio_"+tag+".yaml", "format_version: 3\ndefaults: {method: "+method+"}\n")
		class := write("class_"+tag+".yaml", "format_version: 3\ninvestment_expense: 0.0010\ndefaults: {rate: 0.0020}\n")
		cf := ""
		if cashflows != "" {
			cf = ", cashflows: [{file: " + cashflows + ", layout: builtin:legacy_external_cashflows}]"
		}
		return write("projection_"+tag+".yaml", "extends: "+in("projection.yaml")+"\nvaluation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\ncash_flow_timing: 0.5\nasset_portfolios:\n  - name: company\n    assumptions: "+port+
			"\n    classes:\n      - {name: company, file: "+inforce+", layout: builtin:legacy_holdings, assumptions: "+class+cf+"}\n")
	}
	fin := write("financials.yaml", "format_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: liabilities_plus_surplus}\ninitial_surplus: 100000\n")
	o := Options{Lines: "term,endowment", Financials: fin,
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Workers: 1, Batch: 100, Log: io.Discard}

	bonds := write("bonds.csv", strings.Join(fixed, "\n")+"\n")
	// The fixed bonds, and with them the fixture's floater (VB01_4d: its
	// coupon for the period in progress at t), under par decrement and
	// under a haircut (VB01_4d: each row's survival since purchase).
	for _, m := range []string{"par_decrement", "haircut"} {
		for _, inforce := range []string{bonds, filepath.Join(td, "assets", "asset_inforce.csv")} {
			o.Projection = modelOn(m+"_"+filepath.Base(inforce), inforce, m, "")
			rollHoldingsIdentity(t, o, write, m)
		}
	}

	// External assets (VB01_13c): made-up vendor flows beside the fixed
	// bonds, one with apply_defaults (its survival to t carried as
	// default_survival), one with a default loss; their remaining flows
	// re-dated to t.
	var rows []string
	for i, row := range fixed {
		if i == 0 {
			rows = append(rows, "asset_id,source,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,accrued_interest,apply_defaults,cashflow_id,vendor_duration")
			continue
		}
		id, rest, _ := strings.Cut(row, ",")
		rows = append(rows, id+",bond,"+rest+",,,,,,")
	}
	// EXT1: 300,000 of principal over five years; EXT2 200,000 at four, less a default loss.
	rows = append(rows, "EXT1,external,,300000,295000,290000,,,,,,,,1000,true,,5.2", "EXT2,external,,200000,201000,199000,,,,,,,,,,,")
	var cfs strings.Builder
	cfs.WriteString("cashflow_id,month,principal,interest,default_loss\n")
	for u := 1; u <= 60; u++ {
		interest := 0.0
		if u%6 == 3 {
			interest = 6000 - 100*float64(u/6)
		}
		fmt.Fprintf(&cfs, "EXT1,%d,5000,%v,\n", u, interest)
	}
	for u := 1; u <= 48; u++ {
		principal, loss := 0.0, 0.0
		if u == 48 {
			principal = 199000
		}
		if u == 30 {
			loss = 1000
		}
		fmt.Fprintf(&cfs, "EXT2,%d,%v,800,%v\n", u, principal, loss)
	}
	withExt := write("bonds_external.csv", strings.Join(rows, "\n")+"\n")
	cfFile := write("external_cashflows.csv", cfs.String())
	for _, m := range []string{"par_decrement", "haircut"} {
		o.Projection = modelOn("ext_"+m, withExt, m, cfFile)
		rollHoldingsIdentity(t, o, write, m)
	}
}

// rollHoldingsIdentity: the company's holdings rolled to t, read back and
// projected from the valuation date + t, give the base asset projection's
// months t… (TestRollSnapshotHoldings).
func rollHoldingsIdentity(t *testing.T, o Options, write func(name, body string) string, method string) {
	t.Helper()
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	var pls []*preparedLine
	var totals []*projection.Aggregate
	for _, l := range lines {
		pl, err := prepareLine(l, sh)
		if err != nil {
			t.Fatal(err)
		}
		src, f, err := pl.openInforce(sh)
		if err != nil {
			t.Fatal(err)
		}
		res, err := pl.engine.Run(context.Background(), src, projection.RunOptions{Workers: 1, BatchSize: 100})
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		pls, totals = append(pls, pl), append(totals, res.Groups[projection.TotalGroup])
	}
	for _, m := range []int{1, 12, 37} {
		out := t.TempDir()
		if err := RollSnapshot(o, m, out); err != nil {
			t.Fatalf("t=%d: %v", m, err)
		}
		s, err := rolledCompanyStatement(sh, pls, totals, m)
		if err != nil {
			t.Fatal(err)
		}
		base := s.Portfolio
		n := len(base.NetInvestmentIncome)
		company := projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: projection.NewAggregate(totals[0].Len())}}
		for i, pl := range pls {
			addAggregate(company, pl.line.Name, totals[i])
		}
		liab := financials.LiabilityNetCashFlows(company.Groups[projection.TotalGroup])

		// The company's assets from the rolled files, at the valuation date + m.
		hf, lf, cf := assets.RolledHoldingsFiles(m)
		adir := filepath.Join(out, "rolled", "assets")
		cashText, err := os.ReadFile(filepath.Join(adir, cf))
		if err != nil {
			t.Fatal(err)
		}
		cash, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(string(cashText), "cash\n")), 64)
		if err != nil {
			t.Fatal(err)
		}
		vd := pls[0].engine.PeriodStarts()[m].AddDate(0, 0, -1)
		// The rolled files as a pool of their own: the bonds a class read
		// through the rolled layout, the external assets (VB01_13c) a class
		// with their rolled cash flows, each on the company's assumptions.
		port := write(fmt.Sprintf("portfolio_t%d.yaml", m), "format_version: 3\ndefaults: {method: "+method+"}\n")
		class := write(fmt.Sprintf("class_t%d.yaml", m), "format_version: 3\ninvestment_expense: 0.0010\ndefaults: {rate: 0.0020}\n")
		rolledPort := assets.PortfolioSpec{Name: "rolled", Assumptions: port,
			Classes: []assets.ClassSpec{{Name: "rolled", Holdings: assets.FileRef{File: filepath.Join(adir, hf), Layout: filepath.Join(adir, lf)}, Assumptions: class}}}
		ef, el, cff, cfl := assets.RolledExternalFiles(m)
		if hasExt := sh.finCfg.Assets.External != nil; hasExt != fileExists(filepath.Join(adir, ef)) {
			t.Fatalf("t=%d: the portfolio holds external assets %v, the rolled holdings %v", m, hasExt, !hasExt)
		}
		if fileExists(filepath.Join(adir, ef)) {
			rolledPort.Classes = append(rolledPort.Classes, assets.ClassSpec{Name: "rolled_external", Holdings: assets.FileRef{File: filepath.Join(adir, ef), Layout: filepath.Join(adir, el)},
				Assumptions: class, Cashflows: []assets.FileRef{{File: filepath.Join(adir, cff), Layout: filepath.Join(adir, cfl)}}})
		}
		cfg, err := assets.LoadPool(assets.PoolSpec{Source: o.Projection, ValuationDate: vd, Portfolios: []assets.PortfolioSpec{rolledPort}},
			assets.LoadOptions{InterestRates: sh.finCfg.Assets.InterestRates.Shift(m)})
		if err != nil {
			t.Fatalf("t=%d: %v", m, err)
		}
		got, err := assets.Project(cfg, assets.Options{ValuationDate: vd, Months: n - m, LiabilityCashFlow: liab[m:], OpeningCash: cash, MarketValues: true})
		if err != nil {
			t.Fatalf("t=%d: %v", m, err)
		}
		bv, gv := reflect.ValueOf(base).Elem(), reflect.ValueOf(got).Elem()
		checked := 0
		for i := 0; i < bv.NumField(); i++ {
			name := bv.Type().Field(i).Name
			b, g := bv.Field(i), gv.Field(i)
			if b.Kind() != reflect.Slice || b.Type().Elem().Kind() != reflect.Float64 || b.Len() == 0 {
				continue
			}
			off := b.Len() - g.Len()
			if off != m {
				t.Errorf("t=%d %s: %d months, rolled %d", m, name, b.Len(), g.Len())
				continue
			}
			checked++
			for k := 0; k < g.Len(); k++ {
				x, y := b.Index(off+k).Float(), g.Index(k).Float()
				if math.Abs(x-y) > 1e-9*math.Max(math.Max(math.Abs(x), math.Abs(y)), 1) {
					t.Errorf("t=%d %s[%d]: base %.12g, rolled %.12g", m, name, off+k, x, y)
					break
				}
			}
		}
		if checked == 0 {
			t.Fatal("no asset column compared")
		}
	}
}

// parNextAnniversaryProjection writes a projection file for the golden
// wl_par line with premium_credit_on_exit: next_anniversary (its basis
// extended), so the premium credit of policies gone is held to the next
// anniversary.
func parNextAnniversaryProjection(t *testing.T) string {
	t.Helper()
	in, err := filepath.Abs(filepath.Join("..", "..", "testdata", "golden", "inputs"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	basis := filepath.Join(dir, "wl_par_next_anniversary.yaml")
	b := fmt.Sprintf("format_version: 2\nextends: %s\ndividends:\n  premium_credit_on_exit: next_anniversary\n", filepath.Join(in, "liability_assumptions_wl_par.yaml"))
	if err := os.WriteFile(basis, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	y := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - name: wl_par\n    product: whole_life\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
		filepath.Join(in, "modelpoints_wl_par.csv"), filepath.Join(in, "inforce", "actuarigo_par.yaml"), basis)
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// TestRolledIdentityPremiumCreditHeld: on the par line with
// premium_credit_on_exit: next_anniversary, at t = 1, 12 and 37 (none on an
// anniversary of the record checked), the premium-reduction record's credit
// held for policies gone is above 0 at t and is exported
// (premium_credit_held, RollRecord), seeded again when the rolled record
// loads (newParPolicy), and the identity holds; the held credit 0.1% off
// breaks it. A held credit with no policy in force at t is refused.
func TestRolledIdentityPremiumCreditHeld(t *testing.T) {
	const id = "PAR_PREM_BIG_M60_M" // monthly premiums, a premium credit at the start
	l := goldenLine(t, parNextAnniversaryProjection(t), "wl_par")
	found := false
	for i := range l.mps {
		if l.mps[i].ID == id {
			// A monthly premium below the dividend, so each anniversary's
			// credit lasts the year and exits between anniversaries hold
			// some (with the fixture's 260 the credit is used up in the
			// month after the anniversary, and none is held at t = 12).
			l.mps[i].ModalPremium, found = 5, true
		}
	}
	if !found {
		t.Fatalf("no record %s", id)
	}
	n := l.pl.engine.Months()
	for _, m := range []int{1, 12, 37} {
		rolled, kept, refused := rollLine(t, l, m)
		if len(refused) > 0 {
			t.Fatalf("t=%d: refused %v", m, refused)
		}
		var held []int
		for i := range rolled {
			if strings.HasPrefix(rolled[i].ID, id) && rolled[i].Participating.PremiumCreditHeld > 0 {
				held = append(held, i)
			}
		}
		if len(held) == 0 {
			t.Fatalf("t=%d: %s rolled with no premium credit held", m, id)
		}
		base, _ := project(t, l.pl.engine, kept, false)
		sub, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := project(t, sub, rolled, false)
		if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
			t.Errorf("t=%d:\n%s", m, d)
		}
		off := slices.Clone(rolled)
		for _, i := range held {
			off[i].Participating.PremiumCreditHeld *= 1.001
		}
		got, _ = project(t, sub, off, false)
		if monthlyDiff(base, got, n, m, 1e-9) == "" {
			t.Errorf("t=%d: a held credit 0.1%% off still gives the identity", m)
		}
	}

	// No policy in force at t with a credit still held: the record's result
	// at t = 12 with its in-force at t set to 0 (the fixtures keep policies
	// in force to the horizon), its held credit above 0.
	const m = 12
	roll, err := l.pl.engine.ForRoll(m)
	if err != nil {
		t.Fatal(err)
	}
	_, results := project(t, roll, l.mps, true)
	for i := range results {
		r := results[i]
		if r.ModelPointID != id {
			continue
		}
		if r.Flows.Par == nil || !(r.Flows.Par.RolledCreditHeld > 0) {
			t.Fatalf("%s: no credit held at t=%d", id, m)
		}
		r.Flows.InForce = slices.Clone(r.Flows.InForce)
		r.Flows.InForce[m] = 0
		_, err := l.pl.engine.RollRecord(&r.ModelPoint, &r, m)
		if err == nil || !strings.Contains(err.Error(), id+": rolled snapshot: a premium credit held to the next anniversary with no policy in force is not supported yet (VB01_4d)") {
			t.Errorf("held credit with no policy in force: got %v", err)
		}
		return
	}
	t.Fatalf("no result for %s", id)
}

// TestRolledHeldCountsInputRows: the in-force file's rows a rolled snapshot
// holds (readRawRows) are counted against the in-flight limit as they are
// read, so a file over it is refused before the line is projected; under
// it, the rows read are as written and counted.
func TestRolledHeldCountsInputRows(t *testing.T) {
	p := filepath.Join(t.TempDir(), "inforce.csv")
	body := "skipped\nid,face\nA,1000\n\nB,2000\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	lay := &layout.Layout{Delimiter: ',', Header: true, SkipRows: 1}
	var h rolledHeld
	header, rows, err := readRawRows(p, lay, &h)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(header, []string{"id", "face"}) || len(rows) != 2 || rows[1][0] != "B" {
		t.Fatalf("read %v %v", header, rows)
	}
	want := rolledRowBytes(header, nil) + rolledRowBytes(rows[0], nil) + rolledRowBytes(rows[1], nil)
	if h.bytes != want {
		t.Errorf("counted %d bytes, want %d (the header and the data rows)", h.bytes, want)
	}
	defer projection.SetInFlightLimitForTest(want - 1)()
	_, _, err = readRawRows(p, lay, new(rolledHeld))
	if err == nil || !strings.Contains(err.Error(), "the rolled snapshot's records held before writing (bytes)") {
		t.Fatalf("over the limit: got %v", err)
	}
}

// The expected snapshot uses the actual held base-model solve, including
// its coupled FDA earned path and standalone segment cash.
func TestRollSnapshotCoupledSegmentHeld(t *testing.T) {
	wasVerifyInputs := verifyInputs
	verifyInputs = false // the existing runner test auditor does not record structure-file reads
	defer func() { verifyInputs = wasVerifyInputs }()
	dir, err := filepath.Abs("../../testdata/reporting/ebs")
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Nonforfeiture: "none", Workers: 1, Out: t.TempDir()}
	if _, err := RollSnapshotWith(o, 11, t.TempDir(), RollOptions{}); err == nil || !strings.Contains(err.Error(), "holdings of a run with asset segments") {
		t.Fatalf("ordinary CLI roll changed its segment capability: %v", err)
	}
	var held *assets.Result
	segmentStatements = func(_ int, ss []*financials.Statement) {
		if sr := segmentResult(ss, "fw_7"); sr != nil {
			held = sr.Result
		}
	}
	defer func() { segmentStatements = nil }()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if held == nil {
		t.Fatal("no actual base held result")
	}
	segmentStatements = nil // keep the independent ordinary run as the oracle
	want, err := assets.RolledHoldings(held, 11)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RollSnapshotWith(o, 11, t.TempDir(), RollOptions{HeldAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.HoldingsRefused != nil || len(got.Segments) != 1 || len(got.Segments[0].Portfolios) != 1 || !got.Segments[0].Standalone {
		t.Fatalf("roll metadata %+v", got)
	}
	if !reflect.DeepEqual(got.Segments[0].Portfolios[0].Files, want) {
		t.Fatal("rolled holdings differ from actual base model held state")
	}
	model, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	graphRoll, err := model.Roll(11, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(graphRoll.Segments, got.Segments) {
		t.Fatal("reporting source: rolled did not opt in to actual held segment snapshots")
	}
	for _, snap := range held.Snapshots {
		if snap.Month == 11 && got.Segments[0].Cash != snap.Cash {
			t.Fatal("standalone cash differs from actual held snapshot")
		}
	}
	if !strings.Contains(string(want[0].Body), "sba_category") || !strings.Contains(string(want[0].Body), "not_eligible") {
		t.Fatal("actual held snapshot dropped asset eligibility categories or excluded holdings")
	}
	mid, err := RollSnapshotWith(o, 7, t.TempDir(), RollOptions{HeldAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	if mid.Segments[0].Cash == got.Segments[0].Cash {
		t.Fatal("month-seven cash reused another snapshot")
	}
}

// Upstream renewalSnapshot exports the contractual parameter already committed
// by ordinary crediting. Reporting must keep that rate, the rolled identity and
// the actual held assets; it must not reprice the term during export.
func TestRollSnapshotPreservesCommittedRenewal(t *testing.T) {
	// Same independent benchmark as projection.TestRepair05CommittedCapture:
	// one-year cap, budget 3.5%, volatility 17%, risk-free 3.75%.
	fia := fileText(t, "fia.yaml",
		"cap_by_policy_year: [0.08]", "cap_by_policy_year: [0.08]\n      option_budget_pct_by_policy_year: [0.035]",
		"guaranteed: 0.01", "guaranteed: 0",
		"budget: {earned_rate: portfolio, target_spread: 0.0225}", "budget: specified",
		"pricing: {volatility: 0.17, risk_free: {tenor: 1y}}", "pricing: {volatility: 0.17, risk_free: {rate: 0.0375}}")
	dir := earnedModel(t, map[string]string{"fia.yaml": fia})
	p := structuredEarned(t, dir, "one", "",
		"format_version: 1\nblocks:\n  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [fia, iul]}\n",
		"format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n")
	o := earnedOptions(dir, t.TempDir())
	o.Projection = p
	const month = 11
	wasVerifyInputs, wasApplied, wasStatements := verifyInputs, earnedApplied, segmentStatements
	verifyInputs = false // the ordinary-run auditor does not track structure-file reads
	defer func() { verifyInputs, earnedApplied, segmentStatements = wasVerifyInputs, wasApplied, wasStatements }()
	paths := map[string][]float64{}
	earnedApplied = func(line, _ string, net []float64) { paths[line] = slices.Clone(net) }
	var actual *assets.Result
	segmentStatements = func(_ int, ss []*financials.Statement) {
		if sr := segmentResult(ss, "general"); sr != nil {
			actual = sr.Result
		}
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if actual == nil {
		t.Fatal("ordinary run has no actual held segment")
	}
	earnedApplied, segmentStatements = nil, nil
	wantHeld, err := assets.RolledHoldings(actual, month)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	got, err := RollSnapshotWith(o, month, out, RollOptions{HeldAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.HoldingsRefused != nil || len(got.Segments) != 1 || len(got.Segments[0].Portfolios) != 1 || !reflect.DeepEqual(got.Segments[0].Portfolios[0].Files, wantHeld) {
		t.Fatalf("reporting roll changed the actual held segment: %+v", got)
	}
	matchedCash := false
	for _, snapshot := range actual.Snapshots {
		if snapshot.Month == month {
			matchedCash = true
			if snapshot.Cash != got.Segments[0].Cash {
				t.Fatal("rolled cash differs from actual held cash")
			}
		}
	}
	if !matchedCash {
		t.Fatal("ordinary run did not retain the requested snapshot")
	}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	checkedBenchmark := false
	for _, line := range lines {
		pl, err := prepareLine(line, sh)
		if err != nil {
			t.Fatal(err)
		}
		if len(paths[line.Name]) == 0 {
			t.Fatalf("%s has no settled actual earned path", line.Name)
		}
		if err := pl.engine.SetEarnedPath(paths[line.Name], nil); err != nil {
			t.Fatal(err)
		}
		read := func(data, layoutFile string) []projection.ModelPoint {
			t.Helper()
			lay, err := projection.LoadInforceLayout(layoutFile)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(data)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			mps, err := projection.ReadInforce(f, lay.ForBasis(pl.basis), line.Product)
			if err != nil {
				t.Fatal(err)
			}
			return mps
		}
		baseRecords := read(line.Inforce, line.InforceLayout)
		// The upstream engine's ordinary ForRoll/RollRecord helper is the
		// independent reference for the runner's exported commitment fields.
		oracle, kept, refused := rollLine(t, rolledLine{pl: pl, mps: baseRecords}, month)
		if len(refused) != 0 {
			t.Fatalf("upstream representable commitments refused: %v", refused)
		}
		byID := map[string]projection.ModelPoint{}
		for _, mp := range oracle {
			byID[mp.ID] = mp
		}
		data, layoutFile := rolledInforceFiles(month)
		restarted := read(filepath.Join(out, "rolled", line.Name, data), filepath.Join(out, "rolled", line.Name, layoutFile))
		if len(restarted) != len(oracle) {
			t.Fatalf("%s lost rolled records", line.Name)
		}
		base, details := project(t, pl.engine, kept, true)
		for _, mp := range restarted {
			want, ok := byID[mp.ID]
			if !ok || !reflect.DeepEqual(mp.FIA.CurrentRates, want.FIA.CurrentRates) {
				t.Fatalf("%s changed the committed rates for %s", line.Name, mp.ID)
			}
			// The seasoned record renews inside the base projection before this
			// snapshot. The just-issued record can still be at its next term
			// boundary, where upstream intentionally exports no current override.
			if line.Name == "fia" && mp.ID == "INFORCE_M60" {
				k := slices.Index(mp.FIA.Strategies, "SP500_CAP")
				if k < 0 || k >= len(mp.FIA.CurrentRates) || mp.FIA.CurrentRates[k] == nil {
					t.Fatal("committed cap is missing")
				}
				cap := *mp.FIA.CurrentRates[k]
				committedAt := -1
				for _, detail := range details {
					if detail.ModelPointID != mp.ID {
						continue
					}
					for _, strategy := range detail.Flows.FIA.Strategies {
						if strategy.Name != "SP500_CAP" || strategy.Renewal == nil {
							continue
						}
						for at := 0; at < month; at++ {
							if strategy.Renewal.SolvedBase[at] > 0 {
								committedAt = at
							}
						}
						if committedAt >= 0 && cap != strategy.Renewal.SolvedRate[committedAt] {
							t.Fatal("exported cap differs from the observed committed term")
						}
					}
				}
				if committedAt < 0 {
					t.Fatal("benchmark record has no observed renewal before the snapshot")
				}
				t.Logf("%s committed cap at projection month index %d, snapshot %d", mp.ID, committedAt, month)
				if math.Abs(cap-0.07840268835425379) > 1e-12 {
					t.Fatalf("committed cap %.17g differs from upstream benchmark", cap)
				}
				priceCap := func(value float64) float64 {
					return (projection.IndexCreditOption{Years: 1, Spot: 1, RiskFree: 0.0375, Volatility: 0.17, Participation: 1, Multiplier: 1, Cap: &value}).Value()
				}
				price, oraclePrice := priceCap(cap), priceCap(0.07840268835425379)
				if math.Abs(price-oraclePrice) > 1e-12 {
					t.Fatalf("exported cap price %.17g differs from upstream benchmark %.17g", price, oraclePrice)
				}
				// renewal.go declares a 1e-10 option-budget bisection precision.
				// The upstream committed-rate benchmark is not an exact analytic root.
				if math.Abs(oraclePrice-0.035) > 1e-10 {
					t.Fatalf("upstream cap benchmark costs %.17g outside its budget precision", oraclePrice)
				}
				checkedBenchmark = true
			}
		}
		sub, err := pl.engine.Rolled(month)
		if err != nil {
			t.Fatal(err)
		}
		reloaded, _ := project(t, sub, restarted, false)
		if diff := monthlyDiff(base, reloaded, pl.engine.Months(), month, 1e-9); diff != "" {
			t.Errorf("%s committed-renewal identity:\n%s", line.Name, diff)
		}
	}
	if !checkedBenchmark {
		t.Fatal("the committed cap benchmark was not exercised")
	}
}

func TestRollSnapshotRefusesUnrepresentableCommittedRenewal(t *testing.T) {
	// Solving a cap is valid for this formula, but method participation's
	// current-rate field overrides participation, so it cannot encode that cap.
	fia := fileText(t, "fia.yaml", "name: SP500_CAP\n      method: cap", "name: SP500_CAP\n      method: participation")
	dir := earnedModel(t, map[string]string{"fia.yaml": fia})
	p := structuredEarned(t, dir, "one", "",
		"format_version: 1\nblocks:\n  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [fia, iul]}\n",
		"format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n")
	o := earnedOptions(dir, t.TempDir())
	o.Projection = p
	out := t.TempDir()
	_, err := RollSnapshotWith(o, 11, out, RollOptions{HeldAssets: true})
	if err == nil || !strings.Contains(err.Error(), "renewal.solve cap cannot be represented by strategy_current_rates for method participation") {
		t.Fatalf("unrepresentable commitment: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "rolled")); !os.IsNotExist(err) {
		t.Fatal("refusal wrote partial snapshot")
	}
}

// TestRolledIdentityPerScenario: on a stochastic line the identity holds
// per scenario, the rolled records projected on Rolled(t), whose scenarios
// are each base scenario as seen from month t (InterestRates.Shift,
// IndexLevels.Shift): each scenario's expected path, the base scenario's
// own months from t on, not a regenerated set (VB01_4d). The FDA line of
// the ALM run (interest scenarios), the golden FIA flexible premium line
// and the FIA fixture (index scenarios; TO_DATE_M63 a monthly average part-
// way through its term), each on its first two scenarios, which project
// differently from each t (checked, for every line). An FIA's records
// rolled differ by scenario (strategy_term_returns_to_date, the monthly
// average to date): the scenario's own index path to t.
func TestRolledIdentityPerScenario(t *testing.T) {
	fia := rolledFixtures[0]
	for _, c := range rolledFixtures {
		if c.name == "fia" {
			fia = c
		}
	}
	for _, c := range []struct {
		name, proj, line string
		index            bool // reads index scenarios: its rolled strategies move by scenario
	}{
		{"alm/fda", "projection_alm.yaml", "fda", false},
		{"fia_flex", "projection.yaml", "fia_flex", true},
		{"fixture/fia", fixtureProjection(t, fia.name, fia.product, fia.inforce, fia.layout, fia.assumptions), fia.name, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := goldenLine(t, c.proj, c.line)
			if k := l.pl.engine.Scenarios(); k < 2 {
				t.Fatalf("the line has %d scenarios, want at least 2", k)
			}
			n := l.pl.engine.Months()
			byScenario := map[int][][]projection.ModelPoint{}
			fromT := map[int][]*projection.Aggregate{} // per scenario, per t: the rolled records' projection, the base's months t…
			for _, sc := range []int{1, 2} {
				if err := l.pl.engine.SetScenario(sc); err != nil {
					t.Fatal(err)
				}
				for _, m := range []int{1, 12, 37} {
					rolled, kept, refused := rollLine(t, l, m)
					if len(refused) > 0 {
						t.Fatalf("scenario %d t=%d: refused %v", sc, m, refused)
					}
					byScenario[sc] = append(byScenario[sc], rolled)
					base, _ := project(t, l.pl.engine, kept, false)
					sub, err := l.pl.engine.Rolled(m)
					if err != nil {
						t.Fatal(err)
					}
					got, _ := project(t, sub, rolled, false)
					if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
						t.Errorf("scenario %d t=%d:\n%s", sc, m, d)
					}
					fromT[sc] = append(fromT[sc], got)
				}
			}
			// The two scenarios project differently from each t (every
			// line): otherwise the identity above would check one path twice.
			for k, m := range []int{1, 12, 37} {
				if monthlyDiff(fromT[1][k], fromT[2][k], n-m, 0, 1e-12) == "" {
					t.Errorf("t=%d: scenarios 1 and 2 project the same from month t: the run does not read its scenarios", m)
				}
			}
			if c.index {
				for k, m := range []int{1, 12, 37} {
					a, b := byScenario[1][k], byScenario[2][k]
					if len(a) != len(b) {
						t.Fatalf("t=%d: %d records in scenario 1, %d in scenario 2", m, len(a), len(b))
					}
					moved := false
					for i := range a {
						moved = moved || !reflect.DeepEqual(a[i].FIA.ReturnsToDate, b[i].FIA.ReturnsToDate) || !reflect.DeepEqual(a[i].FIA.AverageSum, b[i].FIA.AverageSum)
					}
					if !moved {
						t.Errorf("t=%d: the rolled strategies' returns to date are the same in scenarios 1 and 2: the index path to t is not the scenario's", m)
					}
				}
			}
		})
	}
}

// TestRolledIdentityGLWB: the golden FDA line's GLWB records (VB01_4d):
// one withdrawing since the valuation date, one exhausting (paid by the
// company from then on, at a zero account value), and partially utilized
// cells nobody in which has started by t, roll; the identity holds on the
// records rolled, through the files too. A partially utilized cell with
// contracts withdrawing by t is refused: its withdrawing pool takes the
// later starters, pooled, which a record of its own would not reproduce.
func TestRolledIdentityGLWB(t *testing.T) {
	l := goldenLine(t, "projection.yaml", "fda")
	n := l.pl.engine.Months()
	for _, m := range []int{1, 12, 37} {
		rolled, kept, refused := rollLine(t, l, m)
		for _, id := range []string{"STARTED_F70", "EXHAUST_M78"} {
			if why, ok := refused[id]; ok {
				t.Errorf("t=%d: %s refused: %s", m, id, why)
			}
		}
		for id, why := range refused {
			if !strings.Contains(why, "a GLWB cell part-way through its utilization, with contracts withdrawing by the month rolled to and more starting after is not supported yet (VB01_4d)") {
				t.Errorf("t=%d: %s refused: %s", m, id, why)
			}
		}
		base, _ := project(t, l.pl.engine, kept, false)
		sub, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := project(t, sub, rolled, false)
		if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
			t.Errorf("t=%d:\n%s", m, d)
		}
		paying := false
		for _, r := range rolled {
			paying = paying || r.AccountValue.GLWB.WithdrawalsStarted && r.AccountValue.Value == 0
		}
		if m == 37 && !paying {
			t.Errorf("t=%d: no rolled record pays from the start (EXHAUST_M78 exhausted)", m)
		}
	}
}

// glwbRolledProjection writes a projection file for the golden FDA GLWB
// line with only its records that roll at every t (withdrawing since the
// valuation date, and exhausting), as the golden run reads them.
func glwbRolledProjection(t *testing.T) string {
	t.Helper()
	in, err := filepath.Abs(filepath.Join("..", "..", "testdata", "golden", "inputs"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(in, "modelpoints_fda_glwb.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for i, row := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if i == 0 || strings.HasPrefix(row, "STARTED_F70,") || strings.HasPrefix(row, "EXHAUST_M78,") {
			keep = append(keep, row)
		}
	}
	dir := t.TempDir()
	mp := filepath.Join(dir, "modelpoints.csv")
	if err := os.WriteFile(mp, []byte(strings.Join(keep, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	y := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
		"scenarios:\n  interest: %s\n  index: %s\n  run: 1\nlines_of_business:\n"+
		"  - name: fda\n    product: fda\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n    reinsurance: %s\n",
		filepath.Join(in, "interest_scenarios_3.yaml"), filepath.Join(in, "index_scenarios.yaml"), mp,
		filepath.Join(in, "inforce", "actuarigo_fda_glwb.yaml"), filepath.Join(in, "fda_glwb.yaml"), filepath.Join(in, "reinsurance_fda_glwb.yaml"))
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// TestRollSnapshotFilesGLWB: the GLWB records' rolled files (benefit base,
// withdrawals started, start age, roll-up years counted from the valuation
// date, a zero account value paying from the start) read back through
// their written layout and give the base's months t… on Rolled(t).
func TestRollSnapshotFilesGLWB(t *testing.T) {
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	proj := glwbRolledProjection(t)
	for _, m := range []int{1, 12, 37} {
		o := Options{Projection: withPVReserves(t, proj), Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"),
			Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}
		dir := t.TempDir()
		if err := RollSnapshot(o, m, dir); err != nil {
			t.Fatalf("t=%d: %v", m, err)
		}
		l := goldenLine(t, proj, "fda")
		base, _ := project(t, l.pl.engine, l.mps, false)
		data, layName := rolledInforceFiles(m)
		lay, err := projection.LoadInforceLayout(filepath.Join(dir, "rolled", "fda", layName))
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(filepath.Join(dir, "rolled", "fda", data))
		if err != nil {
			t.Fatal(err)
		}
		mps, err := projection.ReadInforce(f, lay.ForBasis(l.pl.basis), l.pl.line.Product)
		f.Close()
		if err != nil {
			t.Fatalf("t=%d: %v", m, err)
		}
		sub, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := project(t, sub, mps, false)
		if d := monthlyDiff(base, got, l.pl.engine.Months(), m, 1e-9); d != "" {
			t.Errorf("t=%d:\n%s", m, d)
		}
	}
}

// fixtureProjection writes a projection file of one line on the frozen
// fixtures in testdata/ (not the golden inputs), as tools/run_outputs.sh
// runs it: the line, its product, in-force file, layout (in
// testdata/inforce) and assumptions.
func fixtureProjection(t *testing.T, name, product, inforce, layout, assumptions string) string {
	t.Helper()
	td, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	y := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
		name, product, filepath.Join(td, inforce), filepath.Join(td, "inforce", layout), filepath.Join(td, assumptions))
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// rolledFixtures are the account value fixture lines the rolled snapshot's
// identity is checked on (VB01_4d), beyond the golden lines.
var rolledFixtures = []struct {
	name, product, inforce, layout, assumptions string
	refused                                     map[string]string // record → refusal text ("*": any record)
}{
	{"ul_loans", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans.yaml", "ul_loans.yaml", nil},
	{"ul_loans_by_year", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans.yaml", "ul_loans_by_year.yaml", nil},
	{"ul_loans_part", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans.yaml", "ul_loans_participating.yaml", nil},
	{"ul_bonus", "ul", "modelpoints_ul.csv", "actuarigo_ul.yaml", "ul_bonus.yaml", nil},
	{"ul_grace", "ul", "modelpoints_ul.csv", "actuarigo_ul.yaml", "ul_grace.yaml", nil},
	{"ul_grace_ncv", "ul", "modelpoints_ul.csv", "actuarigo_ul.yaml", "rolled/ul_grace_ncv.yaml", nil},
	{"iul_fixed_first", "iul", "modelpoints_iul.csv", "actuarigo_iul.yaml", "iul_fixed_first.yaml", nil},
	{"iul_review", "iul", "modelpoints_iul.csv", "actuarigo_iul.yaml", "iul_review.yaml", nil},
	{"iul_guaranteed", "iul", "modelpoints_iul.csv", "actuarigo_iul.yaml", "iul_guaranteed.yaml", nil},
	{"iul_nosg", "iul", "rolled/modelpoints_iul_nosg.csv", "actuarigo_iul.yaml", "rolled/iul_nosg.yaml", nil},
	{"iul_nosg_loans", "iul", "rolled/modelpoints_iul_nosg_loans.csv", "../rolled/iul_loans_layout.yaml", "rolled/iul_nosg_loans.yaml", nil},
	{"iul_nosg_fixed_first", "iul", "rolled/modelpoints_iul_nosg_loans.csv", "../rolled/iul_loans_layout.yaml", "rolled/iul_nosg_fixed_first.yaml", nil},
	{"iswl", "iswl", "modelpoints_iswl.csv", "actuarigo_iswl.yaml", "liability_assumptions_iswl.yaml", nil},
	{"iswl_credited", "iswl", "modelpoints_iswl.csv", "actuarigo_iswl.yaml", "iswl_credited_to_fund.yaml", nil},
	{"iswl_per_1000", "iswl", "modelpoints_iswl.csv", "actuarigo_iswl.yaml", "iswl_per_1000.yaml", nil},
	{"iswl_mva", "iswl", "modelpoints_iswl_mva.csv", "actuarigo_iswl_mva.yaml", "iswl_mva.yaml", nil},
	{"riders_ul", "ul", "modelpoints_riders_ul.csv", "actuarigo_ul_riders.yaml", "riders_ul.yaml", nil},
	{"riders_pairs", "term", "rolled/modelpoints_riders_term_pairs.csv", "../rolled/riders_pairs_layout.yaml", "riders_term.yaml", nil}, // a rider split through rider_amounts
	{"ulsg", "ul", "modelpoints_ulsg.csv", "actuarigo_ulsg.yaml", "liability_assumptions_ulsg.yaml", nil},
	{"ulsg_annual", "ul", "modelpoints_ulsg.csv", "actuarigo_ulsg.yaml", "ulsg_annual.yaml", nil},
	{"ulsg_loans", "ul", "modelpoints_ulsg_loans.csv", "actuarigo_ulsg_ext.yaml", "liability_assumptions_ulsg_loans.yaml", nil},
	{"ulsg_deficit", "ul", "modelpoints_ulsg_deficit.csv", "actuarigo_ulsg_ext.yaml", "ulsg_deficit.yaml", nil},
	{"ulsg_deficit_all", "ul", "modelpoints_ulsg.csv", "actuarigo_ulsg.yaml", "ulsg_deficit.yaml", nil},
	{"ulsg_shadow", "ul", "modelpoints_ulsg_shadow.csv", "actuarigo_ulsg.yaml", "ulsg_shadow.yaml", nil},
	{"ul_sched", "ul", "modelpoints_ul_sched.csv", "actuarigo_ul_modprem.yaml", "liability_assumptions_ul.yaml", nil},
	{"ul_pw_face", "ul", "rolled/modelpoints_ul_pw.csv", "../rolled/ul_pw_layout.yaml", "ul_bases_after_premium.yaml", nil}, // the face falls with withdrawals inside the surrender charge period; per 1,000 on the initial face
	{"ul_loans_var", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans.yaml", "ul_loans_variable.yaml", nil},
	{"fia", "fia", "modelpoints_fia.csv", "actuarigo_fia.yaml", "liability_assumptions_fia.yaml", nil}, // TO_DATE_M63: a monthly average strategy part-way through its term
	{"fda_3", "fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", "fda_three_scenarios.yaml", nil},
}

// TestRolledIdentityFixtures: the identity at t = 1, 12, 37 on the account
// value fixture lines (rolledFixtures), the records refused listed.
func TestRolledIdentityFixtures(t *testing.T) {
	for _, c := range rolledFixtures {
		t.Run(c.name, func(t *testing.T) {
			if err := projection.RolledSupport(c.product); err != nil {
				t.Skip(err)
			}
			p := fixtureProjection(t, c.name, c.product, c.inforce, c.layout, c.assumptions)
			l := goldenLine(t, p, c.name)
			n := l.pl.engine.Months()
			for _, m := range []int{1, 12, 37} {
				rolled, kept, refused := rollLine(t, l, m)
				for id, why := range refused {
					want, ok := c.refused[id]
					if !ok {
						want, ok = c.refused["*"]
					}
					if !ok || !strings.Contains(why, want) {
						t.Errorf("t=%d: %s refused: %s", m, id, why)
					}
				}
				base, _ := project(t, l.pl.engine, kept, false)
				sub, err := l.pl.engine.Rolled(m)
				if err != nil {
					t.Fatal(err)
				}
				got, _ := project(t, sub, rolled, false)
				if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
					t.Errorf("t=%d:\n%s", m, d)
				}
			}
		})
	}
}

// TestRollSnapshotFilesFixtures: the rolled files of fixture lines (loans
// with their collateral, riders on UL) read back through their written
// layout and give the base's months t… on Rolled(t).
func TestRollSnapshotFilesFixtures(t *testing.T) {
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	for _, c := range rolledFixtures {
		if c.refused != nil || projection.RolledSupport(c.product) != nil {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			proj := fixtureProjection(t, c.name, c.product, c.inforce, c.layout, c.assumptions)
			for _, m := range []int{1, 12, 37} {
				o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, proj)), Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"),
					Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}
				dir := t.TempDir()
				if err := RollSnapshot(o, m, dir); err != nil {
					t.Fatalf("t=%d: %v", m, err)
				}
				l := goldenLine(t, proj, c.name)
				base, _ := project(t, l.pl.engine, l.mps, false)
				data, layName := rolledInforceFiles(m)
				lay, err := projection.LoadInforceLayout(filepath.Join(dir, "rolled", c.name, layName))
				if err != nil {
					t.Fatal(err)
				}
				f, err := os.Open(filepath.Join(dir, "rolled", c.name, data))
				if err != nil {
					t.Fatal(err)
				}
				mps, err := projection.ReadInforce(f, lay.ForBasis(l.pl.basis), l.pl.line.Product)
				f.Close()
				if err != nil {
					t.Fatalf("t=%d: %v", m, err)
				}
				sub, err := l.pl.engine.Rolled(m)
				if err != nil {
					t.Fatal(err)
				}
				got, _ := project(t, sub, mps, false)
				if d := monthlyDiff(base, got, l.pl.engine.Months(), m, 1e-9); d != "" {
					t.Errorf("t=%d:\n%s", m, d)
				}
			}
		})
	}
}

// TestRolledGLWBSplit: a partially utilized GLWB cell some of whose
// contracts withdraw by t, with no more starting after (the golden FDA
// line's utilization by policy year stops rising at year 10), splits into
// its not-withdrawing pool, <id>, holding the share started
// (glwb_utilization_reached), and each withdrawing pool, <id>.w1, … with
// its base and pooled guaranteed amount; the split records' projection
// gives the base's months t… (they sum to the base), at t = 100 and 130,
// on the golden FDA and FIA lines.
func TestRolledGLWBSplit(t *testing.T) {
	for _, line := range []string{"fda", "fia"} {
		t.Run(line, func(t *testing.T) { rolledGLWBSplit(t, line) })
	}
}

// rolledGLWBSplit is TestRolledGLWBSplit on one golden line.
func rolledGLWBSplit(t *testing.T, line string) {
	l := goldenLine(t, "projection.yaml", line)
	n := l.pl.engine.Months()
	for _, m := range []int{100, 130} {
		rolled, kept, refused := rollLine(t, l, m)
		for id, why := range refused {
			if !strings.Contains(why, "more starting after is not supported yet (VB01_4d)") {
				t.Errorf("t=%d: %s refused: %s", m, id, why)
			}
		}
		split := 0
		for _, r := range rolled {
			if strings.HasSuffix(r.ID, ".w1") {
				split++
				base := strings.TrimSuffix(r.ID, ".w1")
				i := slices.IndexFunc(rolled, func(x projection.ModelPoint) bool { return x.ID == base })
				if i < 0 || !r.AccountValue.GLWB.WithdrawalsStarted || rolled[i].AccountValue.GLWB.WithdrawalsStarted || !(rolled[i].AccountValue.GLWB.Utilized > 0) {
					t.Errorf("t=%d: %s: want a withdrawing record beside its not-withdrawing one holding the share started", m, r.ID)
				}
			}
		}
		if split == 0 {
			t.Errorf("t=%d: no record split by state", m)
		}
		base, _ := project(t, l.pl.engine, kept, false)
		sub, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := project(t, sub, rolled, false)
		if d := monthlyDiff(base, got, n, m, 1e-9); d != "" {
			t.Errorf("t=%d:\n%s", m, d)
		}
	}
}

// TestRollSnapshotFilesGLWBSplit: the golden FDA line rolled to month 130,
// its partially utilized cells split by state (<id>, <id>.w1), read back
// through the written layout, gives the base's months 130….
func TestRollSnapshotFilesGLWBSplit(t *testing.T) {
	in := func(f string) string { return filepath.Join("..", "..", "testdata/golden/inputs", f) }
	const m = 130
	o := Options{Projection: in("projection.yaml"), Lines: "fda", Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"),
		Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}
	dir := t.TempDir()
	if err := RollSnapshot(o, m, dir); err != nil {
		t.Fatal(err)
	}
	l := goldenLine(t, "projection.yaml", "fda")
	base, _ := project(t, l.pl.engine, l.mps, false)
	data, layName := rolledInforceFiles(m)
	lay, err := projection.LoadInforceLayout(filepath.Join(dir, "rolled", "fda", layName))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "rolled", "fda", data))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := projection.ReadInforce(f, lay.ForBasis(l.pl.basis), l.pl.line.Product)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(mps, func(mp projection.ModelPoint) bool { return strings.HasSuffix(mp.ID, ".w1") }) {
		t.Error("no record split by state in the file")
	}
	sub, err := l.pl.engine.Rolled(m)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := project(t, sub, mps, false)
	if d := monthlyDiff(base, got, l.pl.engine.Months(), m, 1e-9); d != "" {
		t.Errorf("t=%d:\n%s", m, d)
	}
}

// TestRolledRidersApartCohorts: a record with two riders surviving apart
// (two term riders on its secondary life) rolls as four cohorts, <id>.rr,
// .rn, .nr and .nn, each holding the riders its name says, their policies
// adding up to the record's survivors (VB01_13c); the identity is
// TestRolledIdentity's riders_two_apart.
func TestRolledRidersApartCohorts(t *testing.T) {
	l := goldenLine(t, ridersProjection(t, "riders_two_apart", "modelpoints_riders_two_apart.csv", "riders_term_two_apart.yaml"), "riders_two_apart")
	rolled, _, refused := rollLine(t, l, 12)
	if len(refused) != 0 {
		t.Fatalf("refused: %v", refused)
	}
	want := map[string][]string{"RA20_M45_M.rr": {"TERM_SPOUSE", "TERM_SPOUSE10", "ADB"}, "RA20_M45_M.rn": {"TERM_SPOUSE", "ADB"},
		"RA20_M45_M.nr": {"TERM_SPOUSE10", "ADB"}, "RA20_M45_M.nn": {"ADB"}}
	total := 0.0
	for _, r := range rolled {
		w, ok := want[r.ID]
		if !strings.HasPrefix(r.ID, "RA20_M45_M") {
			continue
		}
		if !ok {
			t.Errorf("record %s", r.ID)
			continue
		}
		var got []string
		for _, a := range r.Riders.Attached {
			got = append(got, a.Name)
		}
		if !slices.Equal(got, w) {
			t.Errorf("%s holds %v, want %v", r.ID, got, w)
		}
		if (r.ID == "RA20_M45_M.nn") != (r.Riders.Life == nil) {
			t.Errorf("%s: secondary life %v", r.ID, r.Riders.Life)
		}
		total += r.PolicyCount
		delete(want, r.ID)
	}
	if len(want) != 0 {
		t.Errorf("cohorts missing: %v", want)
	}
	_, results := project(t, l.pl.engine, l.mps[:1], true)
	if s := 120 * results[0].Flows.InForce[12] / results[0].Flows.InForce[0]; math.Abs(total-s) > 1e-9*s {
		t.Errorf("cohorts hold %v policies, the record's survivors %v", total, s)
	}
}
