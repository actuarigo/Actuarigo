package compile

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestCostOfCapital(t *testing.T) {
	for _, driver := range [][]float64{{100, 50, 0}, {100, 90, 80, 70, 60, 50, 40, 30, 20, 10, 0}, {0, 0}} {
		got, path, notes, err := CostOfCapital(driver, 0.06, 1000, []float64{0.03})
		if err != nil {
			t.Fatal(err)
		}
		want := 0.0
		if driver[0] != 0 {
			for year, value := range driver {
				want += 0.06 * 1000 * (value / driver[0]) / math.Pow(1.03, float64(year+1))
			}
		}
		if math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
			t.Fatalf("%v: %g != hand sum %g", driver, got, want)
		}
		if len(path) != len(driver) || len(notes) < 5 {
			t.Fatalf("missing path or computation notes: %v %v", path, notes)
		}
		if driver[0] != 0 && path[0] != 1000 {
			t.Fatal("ModECR0 differs from supplied ECR")
		}
	}
}

type driverBalances struct {
	path []float64
}

func (d driverBalances) Read(read BalancesRead) (store.Hash, RunFunc, string) {
	return hashText("driver "+read.Member, fmtPath(d.path)), func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		level, owner := MemberOwner(read.Member)
		return &Result{Scalars: []runner.Scalar{{Name: "bel", Level: level, Owner: owner, Value: d.path[0]}}, Path: d.path}, nil
	}, ""
}
func (d driverBalances) Write(BalancesWrite) RunFunc {
	return func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return &Result{}, nil }
}
func fmtPath(path []float64) string {
	var s strings.Builder
	for _, v := range path {
		s.WriteString(strconv.FormatFloat(v, 'g', -1, 64) + ",")
	}
	return s.String()
}

const capitalPlan = `format_version: 1
regime: capital
steps:
  - {id: driver, kind: balances, per: entity, read: [bel]}
  - {id: capital, kind: derived, per: entity, fn: scale, args: {by: 1000}}
  - {id: rm, kind: derived, per: entity, fn: cost_of_capital, of: [driver], args: {rate: 0.06, capital: capital, curve: flat}}
`

func TestCostOfCapitalFromScalarAndCacheKey(t *testing.T) {
	m, reg := fixture(t), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", capitalPlan))
	run := func(curve float64) (store.Hash, *Result) {
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: driverBalances{path: []float64{100, 60, 20, 0}}, Curves: map[string][]float64{"flat": {curve}}})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := rep.Output("capital/rm/entity=re_bm")
		r, ok := out.(*Result)
		if !ok || r.NotComputed != "" {
			t.Fatalf("%+v", out)
		}
		n, _ := nodeByID(g, "capital/rm/entity=re_bm")
		return n.Key, r
	}
	key, r := run(0.03)
	want, _, _, _ := CostOfCapital([]float64{100, 60, 20, 0}, 0.06, 1000, []float64{0.03})
	if len(r.Scalars) != 1 || r.Scalars[0].Value != want || !Portable(r) || !r.NotesPortable {
		t.Fatalf("%+v", r)
	}
	other, _ := run(0.04)
	if key == "" || key == other {
		t.Fatal("risk curve change kept risk margin key")
	}
	p = load(t, reg, write(t, t.TempDir(), "plan.yaml", strings.Replace(capitalPlan, "by: 1000", "by: 2000", 1)))
	changedCapital, capitalResult := run(0.03)
	if changedCapital == key || capitalResult.Scalars[0].Value != 2*want {
		t.Fatal("capital scalar change did not invalidate/recompute RM")
	}
	text := strings.Replace(capitalPlan, "capital: capital", "capital: rm", 1)
	if _, err := plan.LoadWith(write(t, t.TempDir(), "plan.yaml", text), reg); err == nil {
		t.Fatal("capital scalar cycle accepted")
	}
}

func TestBELPath(t *testing.T) {
	cf := make([]float64, 36)
	for i := range cf {
		cf[i] = float64(i + 1)
	}
	spots := make([]float64, 37)
	for i := range spots {
		spots[i] = 0.02 + 0.0001*float64(i)
	}
	pv, err := PVAtCurve(cf, spots)
	if err != nil {
		t.Fatal(err)
	}
	path, err := pvBELPath(cf, spots, 0, pv)
	if err != nil {
		t.Fatal(err)
	}
	if math.Float64bits(path[0]) != math.Float64bits(pv) {
		t.Fatal("path at valuation changed scalar bits")
	}
	for year := 1; year < len(path); year++ {
		month := year * 12
		want := 0.0
		for i := month; i < len(cf); i++ {
			want += cf[i] * math.Pow(1+spots[month], float64(month)/12) / math.Pow(1+spots[i+1], float64(i+1)/12)
		}
		if math.Abs(path[year]-want) > 1e-10 {
			t.Fatalf("year %d %g != independent forward PV %g", year, path[year], want)
		}
	}
	if got := addPaths([]float64{1}, []float64{2, 3, 4}); len(got) != 3 || got[0] != 3 || got[2] != 4 {
		t.Fatal(got)
	}
}

func TestCompositeMissingPathIsNotZero(t *testing.T) {
	in := rungraph.Inputs{"a": &Result{Path: []float64{1, 2}}, "b": &Result{Scalars: []runner.Scalar{{Value: 5}}}}
	if path, why := completePath(in, []string{"a", "b"}); path != nil || !strings.Contains(why, "b") {
		t.Fatalf("partial path escaped: %v %s", path, why)
	}
	m, reg := fixture(t), registry(t)
	text := strings.Replace(capitalPlan, "  - {id: rm,", "  - {id: incomplete, kind: compose, per: entity, fn: sum, level: entity, of: [driver, capital]}\n  - {id: rm,", 1)
	text = strings.Replace(text, "of: [driver], args:", "of: [incomplete], args:", 1)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: driverBalances{path: []float64{100, 0}}, Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := rep.Output("capital/incomplete/entity=re_bm")
	composed := value.(*Result)
	if len(composed.Scalars) != 1 || composed.Scalars[0].Value != 1100 || composed.Path != nil {
		t.Fatalf("%+v", composed)
	}
	value, _ = rep.Output("capital/rm/entity=re_bm")
	rm := value.(*Result)
	if rm.NotComputed == "" || len(rm.Scalars) != 0 || rm.Path != nil {
		t.Fatalf("partial risk margin escaped: %+v", rm)
	}
}

func TestCostOfCapitalRejectsAmbiguousPVPath(t *testing.T) {
	m, reg := setsModel(t, "", 0), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: ambiguous
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run, scenarios: market.shocks}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: rm, kind: derived, fn: cost_of_capital, of: [pv], args: {rate: 0.06, capital: 1000, curve: flat}}
`))
	in := setsInputs(t)
	in.Curves = map[string][]float64{"flat": {0.03}}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := rep.Output("ambiguous/pv")
	pv := value.(*Result)
	if len(pv.Scalars) < 2 || pv.Path != nil {
		t.Fatalf("multiscenario PV chose a path: %+v", pv)
	}
	value, _ = rep.Output("ambiguous/rm")
	rm := value.(*Result)
	if rm.NotComputed == "" || !strings.Contains(rm.NotComputed, "ambiguous/pv") || len(rm.Scalars) > 0 || len(RunNotComputed(rep, req)) == 0 {
		t.Fatalf("ambiguous driver silently valued: %+v", rm)
	}
}

func TestCostOfCapitalEBSRunoffPolicy(t *testing.T) {
	floor := 0.0
	got, path, _, err := costOfCapital([]float64{100, 50, -30, 0}, 0.06, 1000, []float64{0.03}, &floor, true)
	want := 60/1.03 + 30/(1.03*1.03)
	if err != nil || math.Abs(got-want) > 1e-12 || len(path) != 4 || path[0] != 1000 || path[1] != 500 || path[2] != 0 || path[3] != 0 {
		t.Fatalf("floored capital runoff: %g %v %v; want %g", got, path, err, want)
	}
	value, future, _, fixedErr := costOfCapital([]float64{100, 50, -10, 0}, 0.06, 20, []float64{0.05}, &floor, true)
	if fixedErr != nil || math.Abs(value-1.6870748299319727891) > 1e-14 || future[2] != 0 {
		t.Fatalf("independent fixed oracle: %g %v %v", value, future, fixedErr)
	}
	for _, driver := range [][]float64{{0, 0}, {0, 10}, {-30, -10, 0}} {
		value, path, _, err := costOfCapital(driver, 0.06, 1000, []float64{0.03}, &floor, true)
		if err == nil || value != 0 || path != nil {
			t.Fatalf("nonpositive denominator computed: %v %g %v %v", driver, value, path, err)
		}
	}
}

func TestCostOfCapitalUnavailableBecomesRequirement(t *testing.T) {
	m, reg := fixture(t), registry(t)
	text := strings.Replace(capitalPlan, "curve: flat}", "curve: flat, floor: 0, positive_driver: true}", 1)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
	for _, driver := range [][]float64{{0, 0}, {-30, -10, 0}} {
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: driverBalances{path: driver}, Curves: map[string][]float64{"flat": {0.03}}})
		if err != nil || !req.Empty() {
			t.Fatalf("compile: %v %v", err, req.Sentences())
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := rep.Output("capital/rm/entity=re_bm")
		result := out.(*Result)
		if result.NotComputed == "" || len(result.Scalars) != 0 || result.Path != nil || len(RunNotComputed(rep, req)) == 0 {
			t.Fatalf("unavailable lost: %+v", result)
		}
	}
}

type signedDriverBalances struct{}

func (signedDriverBalances) Read(read BalancesRead) (store.Hash, RunFunc, string) {
	path := []float64{100, 40, 0}
	if read.Member == "block=wl" {
		path = []float64{-30, -50, 0}
	}
	return driverBalances{path: path}.Read(read)
}
func (signedDriverBalances) Write(read BalancesWrite) RunFunc { return driverBalances{}.Write(read) }

func TestSignedBELScalarAndPath(t *testing.T) {
	m, reg := fixture(t), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: signed
steps:
  - {id: bel, kind: balances, per: block, read: [bel]}
  - {id: bel_entity, kind: compose, per: entity, fn: sum, level: entity, of: [bel]}
  - {id: rm, kind: derived, per: entity, fn: cost_of_capital, of: [bel_entity], args: {rate: 0.06, capital: 1000, curve: flat, floor: 0, positive_driver: true}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: signedDriverBalances{}, Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := rep.Output("signed/bel_entity/entity=re_bm")
	bel := out.(*Result)
	if len(bel.Scalars) != 1 || bel.Scalars[0].Value != 70 || len(bel.Path) != 3 || bel.Path[0] != 70 || bel.Path[1] != -10 {
		t.Fatalf("100 + -30 must be signed70 scalar/path: %+v", bel)
	}
	out, _ = rep.Output("signed/rm/entity=re_bm")
	rm := out.(*Result)
	if len(rm.Scalars) != 1 || math.Abs(rm.Scalars[0].Value-60/1.03) > 1e-12 || rm.Path[1] != 0 {
		t.Fatalf("future negative BEL not floored: %+v", rm)
	}
}

type taggedCapitalBalances struct{ months []int }

func (d taggedCapitalBalances) Read(read BalancesRead) (store.Hash, RunFunc, string) {
	key, run, why := driverBalances{path: []float64{100, 50, 0}}.Read(read)
	return hashText(string(key), fmt.Sprint(d.months)), func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		out, err := run(ctx, in)
		if err != nil {
			return out, err
		}
		out.(*Result).PathMonths = d.months
		return out, nil
	}, why
}
func (d taggedCapitalBalances) Write(read BalancesWrite) RunFunc { return driverBalances{}.Write(read) }

func TestLegacyCapitalRejectsTaggedPartialYear(t *testing.T) {
	for _, tt := range []struct {
		name      string
		months    []int
		available bool
	}{{"untagged", nil, true}, {"tagged_annual", []int{0, 12, 24}, true}, {"tagged_partial", []int{0, 12, 18}, false}} {
		t.Run(tt.name, func(t *testing.T) {
			m, reg := fixture(t), registry(t)
			p := load(t, reg, write(t, t.TempDir(), "plan.yaml", capitalPlan))
			graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: taggedCapitalBalances{months: tt.months}, Curves: map[string][]float64{"flat": {.05}}})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			output, _ := rep.Output("capital/rm/entity=re_bm")
			got := output.(*Result)
			if !tt.available {
				if got.NotComputed == "" || len(got.Scalars) != 0 || len(got.Path) != 0 || !strings.Contains(got.NotComputed, "path_timing: actual") || len(RunNotComputed(rep, req)) == 0 {
					t.Fatalf("tagged partial silently annualized: %+v", got)
				}
				return
			}
			want := .06 * (1000.0/1.05 + 500.0/(1.05*1.05))
			if got.NotComputed != "" || len(got.Scalars) != 1 || math.Abs(got.Scalars[0].Value-want) > 1e-12 {
				t.Fatalf("legacy annual changed: %+v want%g", got, want)
			}
		})
	}
}
