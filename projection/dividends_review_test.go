package projection

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The participating review fixes (SPEC 2c): each new key at its default is
// today's projection bit for bit, and at other values does what it says.

// parOnScenario returns the par fixture basis with the accumulation rate on
// interest_scenarios_3's 5y tenor (1 level 5%, 2 rising to 7%, 3 falling to
// 3%, both from month 12), floored at floor (nil: none).
func parOnScenario(t *testing.T, floor *float64) *assumptions.Basis {
	t.Helper()
	b := parBasis(t)
	rates, err := scenarios.LoadInterestRates("../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.Dividends.InterestRates = &rates
	b.Dividends.AccumulationRate = assumptions.Flat(assumptions.FlooredRate{Source: scenarios.RateSource{Tenor: "5y", Scalar: 1}, Floor: floor})
	return b
}

// sameParFlows checks two projections of a cell agree bit for bit on the main
// and the dividend columns.
func sameParFlows(t *testing.T, what string, got, want Result) {
	t.Helper()
	g, w := mainColumns(&got.Flows), mainColumns(&want.Flows)
	for k, col := range w {
		for m := range col {
			if g[k][m] != col[m] {
				t.Fatalf("%s: %s month %d: %v, want %v", what, k, m+1, g[k][m], col[m])
			}
		}
	}
	gp, wp := columnsOf(parFlowCols, got.Flows.Par), columnsOf(parFlowCols, want.Flows.Par)
	for i := range wp {
		for m := range wp[i] {
			if gp[i][m] != wp[i][m] {
				t.Fatalf("%s: dividend column %d month %d: %v, want %v", what, i, m+1, gp[i][m], wp[i][m])
			}
		}
	}
}

// Item 1: on interest_scenarios_3 scenario 3 the accumulations earn
// max(floor, the 5y rate) every month; a floor below every rate, and none,
// are the unfloored projection, and a floor above every rate is a
// specified rate at the floor.
func TestParAccumulationFloor(t *testing.T) {
	const floor = 0.04
	e := parEngine(t, parOnScenario(t, ptr(floor)))
	if err := e.SetScenario(3); err != nil {
		t.Fatal(err)
	}
	acc := e.basis.Dividends.AccumulationRate.Values()[0]
	path, err := e.dividendRatePath(acc.Source, acc.Floor)
	if err != nil {
		t.Fatal(err)
	}
	for m, r := range path {
		tenor := 0.05
		if m >= 12 {
			tenor = 0.03
		}
		if want := max(floor, tenor); r != want {
			t.Fatalf("month %d: credited %v, want max(%v, %v)", m+1, r, floor, tenor)
		}
	}

	mp := withOption(cell(t, "PAR_PREM_BIG_M60_M"), DividendAccumulate)
	mp.Participating.DividendAccumulations = 2000
	run := func(b *assumptions.Basis) Result {
		e := parEngine(t, b)
		if err := e.SetScenario(3); err != nil {
			t.Fatal(err)
		}
		return project(t, e, mp)
	}
	none := run(parOnScenario(t, nil))
	sameParFlows(t, "floor below every rate", run(parOnScenario(t, ptr(0.01))), none)
	floored := run(parOnScenario(t, ptr(floor)))
	last := len(path) - 1
	for last > 0 && none.Flows.InForce[last] <= none.Flows.Deaths[last] { // the end of the mortality table: no survivors
		last--
	}
	if floored.Flows.Par.Accumulations[last] <= none.Flows.Par.Accumulations[last] {
		t.Error("the floor did not raise the accumulations")
	}
	specified := parBasis(t)
	specified.Dividends.AccumulationRate = assumptions.Flat(assumptions.FlooredRate{Source: scenarios.RateSource{Rate: 0.06, Scalar: 1}})
	sameParFlows(t, "floor above every rate", run(parOnScenario(t, ptr(0.06))), project(t, parEngine(t, specified), mp))
}

// reserveTables writes an illustrative reserve table (min(1,000, 12y) per
// 1,000 at the end of policy year y) and net premium table (per 1,000) for
// the par fixture's issue ages, and loads them.
func reserveTables(t *testing.T) (*assumptions.DividendScale, *assumptions.AgeRates) {
	t.Helper()
	var v, np strings.Builder
	v.WriteString("issue_age,policy_year,rate")
	np.WriteString("issue_age,rate\n")
	for x := 18; x <= 80; x++ {
		for y := 1; y <= 105; y++ {
			fmt.Fprintf(&v, "\n%d,%d,%g", x, y, math.Min(1000, 12*float64(y)))
		}
		fmt.Fprintf(&np, "%d,%g\n", x, 10+0.3*float64(x-18))
	}
	dir := t.TempDir()
	vp, npp := filepath.Join(dir, "reserve.csv"), filepath.Join(dir, "np.csv")
	if err := os.WriteFile(vp, []byte(v.String()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(npp, []byte(np.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := assumptions.LoadDividendScaleCSV(vp)
	if err != nil {
		t.Fatal(err)
	}
	n, err := assumptions.LoadNetPremiumCSV(npp)
	if err != nil {
		t.Fatal(err)
	}
	return r, n
}

// withAdjustment returns the basis with an interest adjustment of the kind
// (cash_value or reserve_table), the dividend rate src against scaleRate,
// adjusting PUA dividends too.
func withAdjustment(t *testing.T, b *assumptions.Basis, kind string, src scenarios.RateSource, scaleRate float64) *assumptions.Basis {
	t.Helper()
	a := &assumptions.InterestAdjustment{DividendRate: assumptions.Flat(assumptions.FlooredRate{Source: src}), ScaleRate: assumptions.Flat(scaleRate), BaseKind: kind, PUABase: "pua_cash_value"}
	if kind == "reserve_table" {
		a.Reserve, a.NetPremium = reserveTables(t)
	}
	b.Dividends.InterestAdjustment = a
	return b
}

// parAdjustedCells are the fixture's cells under every option.
func parAdjustedCells(t *testing.T) []ModelPoint {
	var out []ModelPoint
	for _, mp := range parCells(t) {
		out = append(out, mp)
		for _, o := range []DividendOption{DividendCash, DividendAccumulate, DividendPremiumReduction} {
			out = append(out, withOption(mp, o))
		}
	}
	return out
}

// Item 2a, identity: a dividend rate equal to the scale rate is today's
// projection bit for bit, on either base, and its adjustment column is 0.
func TestParInterestAdjustmentAtTheScaleRate(t *testing.T) {
	for _, kind := range assumptions.InterestBaseKinds {
		base := parBasis(t)
		adj := withAdjustment(t, parBasis(t), kind, scenarios.RateSource{Rate: 0.0525, Scalar: 1}, 0.0525)
		eb, ea := parEngine(t, base), parEngine(t, adj)
		for _, mp := range parAdjustedCells(t) {
			want, got := project(t, eb, mp), project(t, ea, mp)
			sameParFlows(t, kind+" "+mp.ID, got, want)
			if !got.Flows.Par.InterestAdjusted || want.Flows.Par.InterestAdjusted {
				t.Fatalf("%s: InterestAdjusted %v and %v", mp.ID, got.Flows.Par.InterestAdjusted, want.Flows.Par.InterestAdjusted)
			}
			for m, x := range got.Flows.Par.InterestAdjustment {
				if x != 0 {
					t.Fatalf("%s %s month %d: adjustment %v, want 0", kind, mp.ID, m+1, x)
				}
			}
		}
	}
}

// Item 2a on interest_scenarios_3 (the 10y tenor: 1 level 5%, 2 rising to
// 7% and 3 falling to 3% from month 12) against a scale rate of 5%: at every
// anniversary the rising scenario's dividends are at least the level's,
// which are at least the falling's; no dividend is negative; the adjustment
// column is the dividends less the level scenario's (the scale's), and
// in a policy year starting after rates moved it has the scenario's sign. A scale rate far above
// every rate floors every original policy's dividend at 0 on the reserve
// base (the tests' nonforfeiture basis has token cash values, too small a
// base to floor a dividend once premiums stop).
func TestParInterestAdjustmentFollowsRates(t *testing.T) {
	for _, kind := range assumptions.InterestBaseKinds {
		run := func(scenario int, scaleRate float64, mp ModelPoint) Result {
			b := withAdjustment(t, parOnScenario(t, nil), kind, scenarios.RateSource{Tenor: "10y", Scalar: 1}, scaleRate)
			b.Dividends.AccumulationRate = assumptions.Flat(assumptions.FlooredRate{Source: scenarios.RateSource{Rate: 0.035, Scalar: 1}})
			e := parEngine(t, b)
			if err := e.SetScenario(scenario); err != nil {
				t.Fatal(err)
			}
			return project(t, e, mp)
		}
		for _, mp := range parAdjustedCells(t) {
			level, up, down := run(1, 0.05, mp), run(2, 0.05, mp), run(3, 0.05, mp)
			moved := false
			for _, m := range anniversaries(level) {
				l, u, d := level.Flows.Par.Dividends[m], up.Flows.Par.Dividends[m], down.Flows.Par.Dividends[m]
				if u < l || l < d || d < 0 {
					t.Fatalf("%s %s month %d: dividends up %v, level %v, down %v", kind, mp.ID, m+1, u, l, d)
				}
				if level.Flows.Par.InterestAdjustment[m] != 0 {
					t.Fatalf("%s %s month %d: the level scenario's adjustment is %v", kind, mp.ID, m+1, level.Flows.Par.InterestAdjustment[m])
				}
				if a := down.Flows.Par.InterestAdjustment[m]; a > 0 || m >= 23 && l > 0 && a == 0 && kind == "reserve_table" {
					t.Fatalf("%s %s month %d: the falling scenario's adjustment is %v", kind, mp.ID, m+1, a)
				}
				moved = moved || u > l
			}
			if !moved && level.Flows.InForce[len(level.Flows.InForce)-1] > 0 && len(anniversaries(level)) > 2 {
				t.Errorf("%s %s: rising rates never raised a dividend", kind, mp.ID)
			}
			if kind != "reserve_table" {
				continue
			}
			floored := run(1, 0.5, mp)
			for m, x := range floored.Flows.Par.Dividends {
				if x != 0 || floored.Flows.Par.InterestAdjustment[m] > 0 {
					t.Fatalf("%s %s month %d: dividend %v (adjustment %v) at a 50%% scale rate, want 0", kind, mp.ID, m+1, x, floored.Flows.Par.InterestAdjustment[m])
				}
			}
		}
	}
}

// Item 3: a 10% cut from 2027 (scale_scalar_by_calendar_year {2027: 0.9})
// is, month by month, the scale run with a scalar of 1 at the anniversaries
// before 2027 and the run with a scalar of 0.9 from 2027: the dividends
// declared and paid in cash, and the terminal dividends (no
// terminal_dividend_scalar given). Cash option, so a dividend does not
// change later ones.
func TestParScaleByCalendarYear(t *testing.T) {
	cut := parBasis(t)
	cut.Dividends.ScaleByCalendarYear = []assumptions.ScaleChange{{Year: 2027, Scalar: 0.9}}
	low := parBasis(t)
	low.Dividends.ScaleScalar = assumptions.Flat(0.9)
	ec, el, eb := parEngine(t, cut), parEngine(t, low), parEngine(t, parBasis(t))
	tested := 0
	for _, mp := range parCells(t) {
		if mp.PlanCode == "PAR0" {
			continue // scalar 0 by plan
		}
		mp = withOption(mp, DividendCash)
		got, lowR, base := project(t, ec, mp), project(t, el, mp), project(t, eb, mp)
		for m := range got.Flows.InForce {
			want := base
			if ec.periodStart[m].AddDate(0, 1, 0).Year() >= 2027 { // the month's end: its anniversary, or its exits' date
				want = lowR
			}
			for name, cols := range map[string][2][]float64{
				"dividends":          {got.Flows.Par.Dividends, want.Flows.Par.Dividends},
				"dividends_cash":     {got.Flows.Par.DividendsCash, want.Flows.Par.DividendsCash},
				"terminal_dividends": {got.Flows.Par.TerminalDividends, want.Flows.Par.TerminalDividends},
				"death_benefits":     {got.Flows.DeathBenefits, want.Flows.DeathBenefits},
				"surrenders":         {got.Flows.Surrenders, want.Flows.Surrenders},
			} {
				if !relNear(cols[0][m], cols[1][m], 1e-12) {
					t.Fatalf("%s month %d: %s %v, want %v", mp.ID, m+1, name, cols[0][m], cols[1][m])
				}
			}
			if got.Flows.Par.Dividends[m] > 0 {
				tested++
			}
		}
	}
	if tested == 0 {
		t.Fatal("no dividend tested")
	}
	// With terminal_dividend_scalar given, terminal dividends keep it.
	cut.Dividends.TerminalScalar = assumptions.Flat(1.0)
	mp := withOption(cell(t, "PAR_TD_M42_A"), DividendCash)
	got, base := project(t, parEngine(t, cut), mp), project(t, eb, mp)
	for m, x := range base.Flows.Par.TerminalDividends {
		if got.Flows.Par.TerminalDividends[m] != x {
			t.Fatalf("month %d: terminal dividend %v with its own scalar, want %v", m+1, got.Flows.Par.TerminalDividends[m], x)
		}
	}
}

// bonusWL is the super-compound whole life bonus fixture with its bonus and
// terminal rates flat (rate, on bonuses, terminal).
func bonusWL(t *testing.T, rate, onBonuses, terminal float64) *assumptions.Basis {
	t.Helper()
	b, err := loadFixture(t, "../testdata/bonus_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.Dividends.Bonus.Rate = assumptions.Flat([]float64{rate})
	b.Dividends.Bonus.RateOnBonuses = assumptions.Flat([]float64{onBonuses})
	b.Dividends.Bonus.TerminalPct = assumptions.Flat([]float64{terminal})
	return b
}

// Item 3: a declaration list with one entry dated before the projection is
// rate_by_policy_year at that rate, bit for bit (the bonus, the rate on
// bonuses, and the terminal bonus by declaration).
func TestBonusDeclarationBeforeTheProjection(t *testing.T) {
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	flat := bonusWL(t, 0.02, 0.035, 0.07)
	declared := bonusWL(t, 0.015, 0.04, 0.03)
	declared.Dividends.Bonus.RateByDeclaration = assumptions.Flat([]assumptions.BonusDeclaration{{From: from, Rate: 0.02, RateOnBonuses: 0.035}})
	declared.Dividends.Bonus.TerminalByDeclaration = assumptions.Flat([]assumptions.TerminalDeclaration{{From: from, Value: 0.07}})
	ef, ed := parEngine(t, flat), parEngine(t, declared)
	for _, mp := range bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife) {
		sameParFlows(t, mp.ID, project(t, ed, mp), project(t, ef, mp))
	}
}

// Item 3: policies at durations 3, 10 and 20 all move to the declared rate
// at their first anniversary on or after its date (a simple bonus, so the
// bonus is the rate × the sum assured), interim bonuses on deaths in the
// year ending then included.
func TestBonusDeclarationByDate(t *testing.T) {
	from := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	old := bonusWL(t, 0.02, 0, 0)
	old.Dividends.Bonus.Kind, old.Dividends.Bonus.RateOnBonuses = "simple", assumptions.Varying[[]float64]{}
	moved := bonusWL(t, 0.02, 0, 0)
	moved.Dividends.Bonus.Kind, moved.Dividends.Bonus.RateOnBonuses = "simple", assumptions.Varying[[]float64]{}
	moved.Dividends.Bonus.RateByDeclaration = assumptions.Flat([]assumptions.BonusDeclaration{{From: from, Rate: 0.03}})
	eo, em := parEngine(t, old), parEngine(t, moved)
	base := bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife)[0]
	base.Participating = ParTerms{}
	for _, years := range []int{3, 10, 20} {
		mp := base
		mp.IssueDate = time.Date(2026-years, 6, 1, 0, 0, 0, 0, time.UTC) // in policy year `years` at the valuation date
		o, n := project(t, eo, mp), project(t, em, mp)
		first := -1
		for _, m := range anniversaries(o) {
			ann := eo.periodStart[m].AddDate(0, 1, 0)
			ratio := n.Flows.Par.Dividends[m] / o.Flows.Par.Dividends[m]
			want := 1.0
			if !ann.Before(from) {
				want = 1.5
				if first < 0 {
					first = m
				}
			}
			if o.Flows.Par.Dividends[m] > 0 && !relNear(ratio, want, 1e-12) {
				t.Fatalf("duration %d: anniversary %s: bonus × %v, want × %v", years, ann.Format(time.DateOnly), ratio, want)
			}
			// The interim bonus in the year ending at the anniversary is at its rate.
			for k := m - 11; k <= m; k++ {
				if k >= 0 && o.Flows.Par.InterimBonuses[k] > 0 && !relNear(n.Flows.Par.InterimBonuses[k]/o.Flows.Par.InterimBonuses[k], want, 1e-12) {
					t.Fatalf("duration %d month %d: interim bonus × %v, want × %v", years, k+1, n.Flows.Par.InterimBonuses[k]/o.Flows.Par.InterimBonuses[k], want)
				}
			}
		}
		if first < 0 || eo.periodStart[first].AddDate(0, 1, 0) != time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC) {
			t.Fatalf("duration %d: first anniversary at the new rate is month %d, want the one on 2027-06-01", years, first+1)
		}
	}
}

// A policy that terminal_dividend_scalar gives no value, by a rule with none
// (Default on a page, ACT-351) or a table with no row for it, the key's or a
// rule's own (ACT-359), is paid the terminal dividends of the key left out:
// at the dividend scale scalar, a scale cut by calendar year on them too. It
// ran at 0, no terminal dividends. An in-force cell left blank with no
// default stops the policy.
func TestParTerminalScalarBlankRule(t *testing.T) {
	const file = "../testdata/liability_assumptions_wl_par.yaml"
	abs, err := filepath.Abs(file)
	if err != nil {
		t.Fatal(err)
	}
	basis := func(scalar string) *assumptions.Basis {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "adj.csv"), []byte("sex,value\nF,0.5\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "x.yaml")
		text := "format_version: 2\nextends: " + abs + "\ndividends:\n  dividend_scale_scalar: 0.8\n  scale_scalar_by_calendar_year: {2030: 0.9}\n"
		if scalar != "" {
			text += "  terminal_dividend_scalar: " + scalar + "\n"
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadFixture(t, p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	mp := withOption(cell(t, "PAR_TD_M42_A"), DividendCash) // male
	terminal := func(scalar string) []float64 {
		return project(t, parEngine(t, basis(scalar)), mp).Flows.Par.TerminalDividends
	}
	sum := func(xs []float64) (s float64) {
		for _, x := range xs {
			s += x
		}
		return s
	}
	left := terminal("")
	if sum(left) == 0 {
		t.Fatal("the cell pays no terminal dividend")
	}
	for _, rules := range []string{"[{sex: female, value: 0.5}, {value: ~}]", "[{sex: male, value: ~}, {value: 0.5}]", "[{sex: male}, {value: 0.5}]",
		"{from_table: adj.csv}", "[{from_table: adj.csv}]", "[{sex: male, from_table: adj.csv}, {value: 0.5}]"} {
		if got := terminal(rules); !slices.Equal(got, left) {
			t.Errorf("%s pays %v of terminal dividends, the key left out %v", rules, sum(got), sum(left))
		}
	}
	// A policy the table covers reads its row: 0.5 of the scale, not the
	// scale scalar's 0.8, and no cut by calendar year.
	mp.Sex = assumptions.Female
	if row, typed := terminal("{from_table: adj.csv}"), terminal("0.5"); !slices.Equal(row, typed) || slices.Equal(row, terminal("")) {
		t.Errorf("a policy with a row pays %v, 0.5 typed %v, the key left out %v", sum(row), sum(typed), sum(terminal("")))
	}
	mp.Sex = assumptions.Male
	blank := mp
	blank.Attrs = map[string]string{"td": ""}
	if _, err := parEngine(t, basis("{from_inforce: td}")).Project(blank); err == nil || !strings.Contains(err.Error(), "in-force attribute td is blank, and from_inforce has no default") {
		t.Errorf("a blank cell: %v", err)
	}
}
