package projection

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// poolsEngine is the FIA review's GLWB case (testdata/glwb_pools: the FIA
// worked example's GLWB variant, 45 years), its utilisation by policy
// year set to util, with cash value reserves, and its one record, of count
// policies.
func poolsEngine(t *testing.T, util []float64, count float64, edits ...func(*assumptions.Basis)) (*Engine, ModelPoint) {
	t.Helper()
	s, err := LoadSettings("../testdata/glwb_pools/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l := s.Lines[0]
	b, err := assumptions.LoadBasisWith(l.Assumptions, assumptions.LoadOptions{InterestRates: s.InterestRates, IndexLevels: s.IndexLevels, ScenarioFromProjection: s.HasScenarios()})
	if err != nil {
		t.Fatal(err)
	}
	g := *b.FixedIndexedAnnuity.GLWB
	g.ByPolicyYear, g.UtilisationByPolicyYear = true, assumptions.Flat(util)
	b.FixedIndexedAnnuity.GLWB = &g
	for _, edit := range edits {
		edit(b)
	}
	e, err := NewEngine(b, s.Config(l))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetScenario(1); err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(cashValueReserve{})
	layout, err := LoadInforceLayout(l.InforceLayout)
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(l.Inforce)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	mps, err := ReadInforce(in, layout, l.Product)
	if err != nil {
		t.Fatal(err)
	}
	mp := mps[0]
	mp.PolicyCount = count
	// The fixture's new sale (issued on the valuation date, no account
	// value): undated at duration 0, as a record issued on the valuation
	// date is in force with its premium paid.
	mp.IssueDate, mp.DurationMonths = time.Time{}, 0
	return e, mp
}

// total runs records on e and returns the total's aggregate.
func total(t *testing.T, e *Engine, mps ...ModelPoint) *Aggregate {
	t.Helper()
	r, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return r.Groups[TotalGroup]
}

// nearDiff describes the first difference between a and b beyond a relative
// tolerance (of the larger of 1 and |b|) in a float, or "" when there is
// none. skip names fields not compared.
func nearDiff(a, b reflect.Value, path string, tol float64, skip map[string]bool) string {
	switch a.Kind() {
	case reflect.Float64:
		if x, y := a.Float(), b.Float(); math.Abs(x-y) > tol*math.Max(1, math.Abs(y)) || math.IsNaN(x) != math.IsNaN(y) {
			return fmt.Sprintf("%s: %v, want %v", path, x, y)
		}
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: %d values, want %d", path, a.Len(), b.Len())
		}
		for i := range a.Len() {
			if d := nearDiff(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i), tol, skip); d != "" {
				return d
			}
		}
	case reflect.Pointer:
		if a.IsNil() != b.IsNil() {
			return fmt.Sprintf("%s: nil %v, want nil %v", path, a.IsNil(), b.IsNil())
		}
		if !a.IsNil() {
			return nearDiff(a.Elem(), b.Elem(), path, tol, skip)
		}
	case reflect.Map:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: %d keys, want %d", path, a.Len(), b.Len())
		}
		for _, k := range a.MapKeys() {
			if !b.MapIndex(k).IsValid() {
				return fmt.Sprintf("%s: key %v not wanted", path, k)
			}
			if d := nearDiff(a.MapIndex(k), b.MapIndex(k), fmt.Sprintf("%s[%v]", path, k), tol, skip); d != "" {
				return d
			}
		}
	case reflect.Struct:
		for i := range a.NumField() {
			name := a.Type().Field(i).Name
			if skip[name] || !a.Type().Field(i).IsExported() {
				continue
			}
			if d := nearDiff(a.Field(i), b.Field(i), path+"."+name, tol, skip); d != "" {
				return d
			}
		}
	case reflect.Bool, reflect.Int, reflect.String:
		if a.Interface() != b.Interface() {
			return fmt.Sprintf("%s: %v, want %v", path, a.Interface(), b.Interface())
		}
	}
	return ""
}

// The FIA review's case: one policy, half of it withdrawing from policy
// year 11, is the two cells it stands for, half a policy never withdrawing
// and half a policy withdrawing from year 11 (each projected as one pool,
// as before), every aggregate column within 1e-9, cash value reserves
// included; each pool's account value is its cell's. The never-withdrawing
// cell's surrenders are at its own moneyness (the lapse factor table), so
// the not-withdrawing pool's account value matching it means its surrender
// rate is that cell's.
func TestGLWBPoolsSplitCells(t *testing.T) {
	years := func(u float64) []float64 { return []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, u} }
	cell, mp := poolsEngine(t, years(0.5), 1)
	never, mpN := poolsEngine(t, years(0), 0.5)
	always, mpW := poolsEngine(t, years(1), 0.5)

	got := total(t, cell, mp)
	want := total(t, never, mpN)
	want.Merge(total(t, always, mpW))
	if d := nearDiff(reflect.ValueOf(got).Elem(), reflect.ValueOf(want).Elem(), "Aggregate", 1e-9, map[string]bool{"Records": true}); d != "" {
		t.Fatal(d)
	}
	g := got.GLWB
	first := -1
	for m, p := range g.Payments {
		if p > 0 {
			first = m + 1
			break
		}
	}
	if g.PVPayments <= 0 || first < 0 {
		t.Fatalf("PV of GLWB payments %v, first paid in month %d: the withdrawing pool should run out", g.PVPayments, first)
	}
	t.Logf("PV of GLWB payments %.0f; the rider starts paying in month %d", g.PVPayments, first)

	// Each pool's account value at the month-end is its cells': not
	// withdrawing, the never-withdrawing cell's and the other's before year
	// 11; withdrawing, the other's from then.
	c, err := cell.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	n, err := never.Project(mpN)
	if err != nil {
		t.Fatal(err)
	}
	w, err := always.Project(mpW)
	if err != nil {
		t.Fatal(err)
	}
	for m := range c.Flows.InForce {
		for _, x := range []struct {
			what      string
			got, want float64
		}{
			{"not withdrawing", c.Flows.GLWB.AVNotWithdrawing[m], n.Flows.AccountValue[m] + w.Flows.GLWB.AVNotWithdrawing[m]},
			{"withdrawing", c.Flows.GLWB.AVWithdrawing[m], w.Flows.GLWB.AVWithdrawing[m]},
			{"cash value in force", c.Flows.CashValueInForce[m], n.Flows.CashValueInForce[m] + w.Flows.CashValueInForce[m]},
		} {
			if math.Abs(x.got-x.want) > 1e-9*math.Max(1, x.want) {
				t.Fatalf("month %d: %s %v, its cell's %v", m+1, x.what, x.got, x.want)
			}
		}
	}
	if s := c.Summary; math.Abs(s.EndInForce-(n.Summary.EndInForce+w.Summary.EndInForce)) > 1e-12 {
		t.Fatalf("end in force %v, the cells' %v", s.EndInForce, n.Summary.EndInForce+w.Summary.EndInForce)
	}
}

// fdaPoolCell is the FDA review's case on the FDA GLWB test line: age 80,
// an account value of 30,000 against a benefit base of 100,000, 6%
// withdrawals, utilisation util from the valuation date, count policies.
func fdaPoolCell(t *testing.T, util, count float64) (*Engine, ModelPoint) {
	t.Helper()
	e, mps := glwbLine(t, ProductFDA, 600, func(g *assumptions.GLWB) {
		g.ByPolicyYear, g.UtilisationByPolicyYear = true, assumptions.Flat([]float64{util})
		g.WithdrawalPct = assumptions.Flat([]assumptions.Step{{At: 0, Value: 0.06}})
	})
	var mp ModelPoint
	for _, x := range mps {
		if x.ID == "EXHAUST_M78" {
			mp = x
		}
	}
	base := 100000.0
	mp = notStarted(mp)
	mp.IssueAge, mp.PolicyCount, mp.AccountValue.Value, mp.AccountValue.GLWB.BenefitBase = 73, count, 30000, &base
	return e, mp
}

// The FDA review's case: half the contracts withdrawing from the
// valuation date is the two cells it stands for, and when the withdrawing
// pool runs out no contract not withdrawing lapses with nothing.
func TestGLWBPoolsFDA(t *testing.T) {
	cell, mp := fdaPoolCell(t, 0.5, 10)
	never, mpN := fdaPoolCell(t, 0, 5)
	always, mpW := fdaPoolCell(t, 1, 5)
	got := total(t, cell, mp)
	want := total(t, never, mpN)
	want.Merge(total(t, always, mpW))
	if d := nearDiff(reflect.ValueOf(got).Elem(), reflect.ValueOf(want).Elem(), "Aggregate", 1e-9, map[string]bool{"Records": true}); d != "" {
		t.Fatal(d)
	}
	r, err := cell.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	g, f := r.Flows.GLWB, &r.Flows
	m := g.ExhaustedMonth - 1
	if m < 0 {
		t.Fatal("the withdrawing pool never runs out")
	}
	if lapsed := f.Lapses[m] - (f.InForce[m]-f.Deaths[m])*f.WxMonthly[m]; math.Abs(lapsed) > 1e-9*f.InForce[m] {
		t.Fatalf("month %d, the withdrawing pool's exhaustion: %v lapse beyond the surrenders", m+1, lapsed)
	}
	if n, _ := never.Project(mpN); n.Flows.GLWB.ExhaustedMonth != 0 && n.Flows.GLWB.ExhaustedMonth <= m+1 {
		t.Fatalf("the never-withdrawing cell runs out in month %d, by the withdrawing pool's %d: the case does not test the pools", n.Flows.GLWB.ExhaustedMonth, m+1)
	}
}

// The FIA review's grouping case: four flexible premium records with a
// GLWB, their premiums in different ratios to their account values, are
// never averaged: grouped, they are four model points and the totals are
// the seriatim run's bit for bit. As single premium records they still
// merge into one.
func TestGroupFlexibleGLWB(t *testing.T) {
	noFloor := func(b *assumptions.Basis) { // no minimum cash value or policy fee, which alone keep records apart
		f := *b.FixedIndexedAnnuity
		f.MinimumCashValue, f.PolicyFee = assumptions.MinimumCashValueTerms{}, assumptions.Flat(0.0)
		b.FixedIndexedAnnuity = &f
	}
	flexible := func(b *assumptions.Basis) {
		noFloor(b)
		b.FixedIndexedAnnuity.PremiumType = assumptions.FlexiblePremium
	}
	records := func(mp ModelPoint, mode PremiumMode, payYears int) []ModelPoint {
		var out []ModelPoint
		for i, k := range []float64{1, 0.5, 2, 3} {
			r := mp
			r.ID, r.PolicyCount = fmt.Sprintf("R%d", i), float64(i+1)
			r.IssueDate = r.IssueDate.AddDate(-3, 0, 0)
			r.PremiumMode, r.PayYears, r.ModalPremium = mode, payYears, 10000*float64(i+1)
			r.FIA.Values = []float64{10000 * k, 40000 * k, 50000 * k}
			r.AccountValue.Value = 100000 * k
			out = append(out, r)
		}
		return out
	}
	years := []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.5}
	e, mp := poolsEngine(t, years, 1, flexible)
	mps := records(mp, Annual, 10)
	src, err := e.Group(NewSliceSource(mps), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := total(t, e, drain(t, src)...)
	if n := src.Stats().ModelPoints; n != 4 {
		t.Fatalf("flexible: %d model points, want 4", n)
	}
	w := total(t, e, mps...)
	if d := bitDiff(reflect.ValueOf(*g), reflect.ValueOf(*w), "Aggregate"); d != "" {
		t.Fatalf("grouped against seriatim: %s", d)
	}
	e, mp = poolsEngine(t, years, 1, noFloor)
	if n := grouped(t, e, records(mp, Single, 1)); n != 1 {
		t.Fatalf("single premium: %d model points, want 1", n)
	}
}

// drain reads every model point of a grouped source.
func drain(t *testing.T, src *GroupedSource) []ModelPoint {
	t.Helper()
	var out []ModelPoint
	for {
		mp, err := src.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, mp)
	}
}

// poolMerges is complete and consistent with the aggregates: every float
// column of CashFlows (ExpenseFlows' included) and GLWBFlows that a group
// aggregate adds up is added when pools merge; every other column has its
// merge declared; and every declared name is such a column.
func TestPoolMerges(t *testing.T) {
	cf, gf := newCashFlows(1), newGLWBFlows(1)
	aggregated := map[*[]float64]bool{}
	for _, p := range policyPairs {
		aggregated[p.src(&cf)] = true
	}
	for _, p := range avPairs {
		aggregated[p.src(&cf)] = true
	}
	for _, p := range glwbPairs {
		aggregated[p.src(gf)] = true
	}
	seen := map[string]bool{}
	check := func(name string, col *[]float64) {
		seen[name] = true
		m, declared := poolMerges[name]
		switch {
		case aggregated[col] && m != poolAdd:
			t.Errorf("%s is aggregated, so pools add it; poolMerges says %d", name, m)
		case !aggregated[col] && !declared:
			t.Errorf("%s is not aggregated: declare how pools merge it in poolMerges", name)
		}
	}
	for _, c := range cashFlowCols {
		switch {
		case c.ops == nil:
			check(c.name, c.get(&cf))
		case c.name == "ExpenseFlows":
			for _, ec := range expenseCols {
				check(ec.name, ec.get(&cf.ExpenseFlows))
			}
		}
	}
	for _, c := range glwbFlowCols {
		check(c.name, c.get(gf))
	}
	for name := range poolMerges {
		if !seen[name] {
			t.Errorf("poolMerges names %s, which is not a column", name)
		}
	}
}

// A cell whose utilisation is only ever 0 or 1 is one pool at a time, and
// a record whose withdrawals had started all withdrawing: both are
// projected as one, so their results are those of the rider before the
// pools, bit for bit (the golden GLWB lines' started records and the
// published example's cell are such cells).
func TestGLWBPoolsOnlyWhenPartial(t *testing.T) {
	for _, c := range []struct {
		util    []float64
		started bool
		partial bool
	}{{[]float64{0}, false, false}, {[]float64{0, 0, 1}, false, false}, {[]float64{0.5}, true, false}, {[]float64{0, 0.3}, false, true}} {
		mp := ModelPoint{ID: "X", IssueAge: 60, DurationMonths: 11, AccountValue: AccountValueTerms{Value: 1000, GLWB: GLWBTerms{WithdrawalsStarted: c.started}}}
		g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{Efficiency: 1, ByPolicyYear: true}, UtilisationByPolicyYear: c.util}
		lb, err := newGLWB(&mp, g, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 60)
		if err != nil {
			t.Fatal(err)
		}
		if got := lb.(*GLWB).partial(); got != c.partial {
			t.Errorf("utilisation %v, started %v: two pools %v, want %v", c.util, c.started, got, c.partial)
		}
	}
}
