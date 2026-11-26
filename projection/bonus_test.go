package projection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The reversionary bonus identities (SPEC_par_bonuses_and_statements, Part
// B step 5), on the with-profits fixtures (testdata/bonus_*.yaml).

// bonusCells are a fixture's in-force records.
func bonusCells(t *testing.T, csv, product string) []ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../testdata/" + csv)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, product)
	if err != nil {
		t.Fatal(err)
	}
	return mps
}

// writeBasis writes a liability assumptions file that extends a fixture
// with body, and tables beside it, and loads it.
func writeBasis(t *testing.T, fixture, body string, tables map[string]string) *assumptions.Basis {
	t.Helper()
	dir := t.TempDir()
	for name, text := range tables {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base, err := filepath.Abs("../testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte("extends: "+base+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// flatTables are CSV tables with one value: a dividend scale per 1,000 by
// issue age 18 to 80 and policy year 1 to 100 (scale), and a rate by
// attained age 0 to 130 (age).
func flatTables(scale, age float64) (string, string) {
	var s, a strings.Builder
	s.WriteString("issue_age,policy_year,rate\n")
	for x := 18; x <= 80; x++ {
		for y := 1; y <= 100; y++ {
			s.WriteString(itoa(x) + "," + itoa(y) + "," + ftoa(scale) + "\n")
		}
	}
	a.WriteString("attained_age,rate\n")
	for x := 0; x <= 130; x++ {
		a.WriteString(itoa(x) + "," + ftoa(age) + "\n")
	}
	return s.String(), a.String()
}

// withoutPUAs returns the cells with no opening attached bonus or option.
func withoutPUAs(mps []ModelPoint) []ModelPoint {
	out := append([]ModelPoint(nil), mps...)
	for i := range out {
		out[i].Participating = ParTerms{}
	}
	return out
}

// mainColumns are the cash flow columns a dividend method can change.
func mainColumns(c *CashFlows) map[string][]float64 {
	return map[string][]float64{"InForce": c.InForce, "Deaths": c.Deaths, "Lapses": c.Lapses, "Premiums": c.Premiums,
		"DeathBenefits": c.DeathBenefits, "Surrenders": c.Surrenders, "Maturities": c.Maturities, "CashValue": c.CashValue,
		"CashValueInForce": c.CashValueInForce,
		"Expenses":         c.Expenses, "Commissions": c.Commissions}
}

// Identity 1: bonus rates of 0 (and no terminal bonus) give the non-par
// line, cell for cell, for the endowments and the whole life.
func TestBonusZeroRatesAreNonPar(t *testing.T) {
	for _, c := range []struct{ par, nonpar, csv, product string }{
		{"bonus_endowment_uk.yaml", "liability_assumptions_endowment.yaml", "modelpoints_bonus_endowment.csv", ProductEndowment},
		{"bonus_money_back.yaml", "liability_assumptions_endowment.yaml", "modelpoints_bonus_money_back.csv", ProductEndowment},
		{"bonus_wl.yaml", "liability_assumptions_wl.yaml", "modelpoints_bonus_wl.csv", ProductWholeLife},
	} {
		par := endowBasis(t, c.par)
		par.Dividends.Bonus.Rate = assumptions.Flat([]float64{0})
		par.Dividends.Bonus.RateOnBonuses = assumptions.Flat([]float64{0})
		par.Dividends.Bonus.TerminalPct = assumptions.Flat([]float64{})
		ep, en := engineFor(t, par, c.product), engineFor(t, endowBasis(t, c.nonpar), c.product)
		if c.product == ProductWholeLife {
			ep.SetNonforfeitureBasis(risingNF{})
			en.SetNonforfeitureBasis(risingNF{})
		}
		for _, mp := range withoutPUAs(bonusCells(t, c.csv, c.product)) {
			p, n := project(t, ep, mp), project(t, en, mp)
			if p.Flows.Par == nil || !p.Flows.Par.Bonus || n.Flows.Par != nil {
				t.Fatal("Par columns: want them on the bonus line only")
			}
			pc, nc := mainColumns(&p.Flows), mainColumns(&n.Flows)
			for name, col := range pc {
				for m := range col {
					if col[m] != nc[name][m] {
						t.Fatalf("%s %s: %s month %d: bonus %v, non-par %v", c.par, mp.ID, name, m+1, col[m], nc[name][m])
					}
				}
			}
			if p.PV != n.PV || p.Summary.OpeningReserve != n.Summary.OpeningReserve {
				t.Errorf("%s %s: PVs %+v, want %+v", c.par, mp.ID, p.PV, n.PV)
			}
		}
	}
}

// scaleAndBonus are a scale basis paying r × 1,000 per 1,000 of face, buying
// additions at a purchase rate of 1 with a cash value of 1 and no PUA
// dividend, and a simple bonus basis at rate r with a bonus cash value of 1,
// both on the par whole life basis and from policy year 1.
func scaleAndBonus(t *testing.T, r float64, cash bool) (scale, bonus *assumptions.Basis) {
	t.Helper()
	sc, one := flatTables(r*1000, 1)
	zero, _ := flatTables(0, 1)
	tables := map[string]string{"scale.csv": sc, "zero.csv": zero, "one.csv": one}
	scale = writeBasis(t, "liability_assumptions_wl.yaml", `dividends:
  scale: {table: scale.csv}
  pua_scale: {table: zero.csv}
  first_dividend_year: 1
  pua_purchase_rate: {table: one.csv}
  pua_cash_value_rate: {table: one.csv}
  accumulation_rate: 0.03
`, tables)
	cashBonus := "false"
	if cash {
		cashBonus = "true"
	}
	bonus = writeBasis(t, "liability_assumptions_wl.yaml", `dividends:
  method: reversionary_bonus
  bonus:
    kind: simple
    rate_by_policy_year: [`+ftoa(r)+`]
    interim_bonus: none
    cash_value_rate: {table: one.csv}
  cash_bonus: `+cashBonus+`
`, tables)
	return scale, bonus
}

// nearColumns compares two columns to a relative tolerance (the scale works per
// 1,000, the bonus as a rate, so they differ in the last bits).
func nearColumns(t *testing.T, what string, got, want []float64) {
	t.Helper()
	for m := range want {
		if !relNear(got[m], want[m], 1e-11) {
			t.Fatalf("%s month %d: %v, want %v", what, m+1, got[m], want[m])
		}
	}
}

// Identity 2: a simple bonus at rate r is a scale dividend of r × 1,000 per
// 1,000 under the pua option with a purchase rate of 1 and a PUA cash value
// of 1 (and no PUA dividend): the two methods coincide there.
func TestBonusSimpleIsScaleAtPurchaseRateOne(t *testing.T) {
	scale, bonus := scaleAndBonus(t, 0.02, false)
	es, eb := engineFor(t, scale, ProductWholeLife), engineFor(t, bonus, ProductWholeLife)
	es.SetNonforfeitureBasis(risingNF{})
	eb.SetNonforfeitureBasis(risingNF{})
	for _, mp := range bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife) {
		s, b := project(t, es, withOpening(mp, mp.Participating.PUAFace)), project(t, eb, mp)
		sc, bc := mainColumns(&s.Flows), mainColumns(&b.Flows)
		for name := range sc {
			nearColumns(t, mp.ID+" "+name, bc[name], sc[name])
		}
		nearColumns(t, mp.ID+" PUA face", b.Flows.Par.PUAFace, s.Flows.Par.PUAFace)
		nearColumns(t, mp.ID+" declared", b.Flows.Par.Dividends, s.Flows.Par.Dividends)
		if !relNear(b.PV.Total(), s.PV.Total(), 1e-11) {
			t.Errorf("%s: PV outgo %v, scale %v", mp.ID, b.PV.Total(), s.PV.Total())
		}
	}
}

// withOpening returns mp with an opening attached bonus.
func withOpening(mp ModelPoint, pua float64) ModelPoint {
	mp.Participating = ParTerms{PUAFace: pua}
	return mp
}

// Identity 2 holds with no reduced paid-up too (no nonforfeiture basis).
func TestBonusSimpleIsScaleWithOpeningAdditions(t *testing.T) {
	scale, bonus := scaleAndBonus(t, 0.03, false)
	es, eb := engineFor(t, scale, ProductWholeLife), engineFor(t, bonus, ProductWholeLife)
	for _, mp := range bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife) {
		s := project(t, es, withOpening(mp, mp.Participating.PUAFace))
		b := project(t, eb, mp)
		nearColumns(t, mp.ID+" death benefits", b.Flows.DeathBenefits, s.Flows.DeathBenefits)
		nearColumns(t, mp.ID+" surrenders", b.Flows.Surrenders, s.Flows.Surrenders)
	}
}

// Identity 3: a compound bonus with nothing attached is the simple bonus in
// policy year 1: the same flows to the first anniversary and the same bonus
// declared there.
func TestBonusCompoundIsSimpleInYearOne(t *testing.T) {
	compound := endowBasis(t, "bonus_endowment_uk.yaml")
	simple := endowBasis(t, "bonus_endowment_uk.yaml")
	b := *simple.Dividends.Bonus
	b.Kind = "simple"
	d := *simple.Dividends
	d.Bonus = &b
	simple.Dividends = &d
	ec, es := engineFor(t, compound, ProductEndowment), engineFor(t, simple, ProductEndowment)
	mp := newborn("N", 25, Annual, 25, 1800)
	c, s := project(t, ec, mp), project(t, es, mp)
	if c.Flows.Par.Dividends[11] == 0 || c.Flows.Par.Dividends[11] != s.Flows.Par.Dividends[11] {
		t.Fatalf("year 1 bonus: compound %v, simple %v", c.Flows.Par.Dividends[11], s.Flows.Par.Dividends[11])
	}
	cc, sc := mainColumns(&c.Flows), mainColumns(&s.Flows)
	for name := range cc {
		for m := 0; m < 12; m++ {
			if cc[name][m] != sc[name][m] {
				t.Fatalf("%s month %d: compound %v, simple %v", name, m+1, cc[name][m], sc[name][m])
			}
		}
	}
	// In year 2 the compound bonus is on the bonus attached too.
	if c.Flows.Par.Dividends[23] <= s.Flows.Par.Dividends[23]*c.Flows.InForce[23]/s.Flows.InForce[23] {
		t.Errorf("year 2 bonus: compound %v, simple %v", c.Flows.Par.Dividends[23], s.Flows.Par.Dividends[23])
	}
}

// Identity 4: a bonus paid in cash (cash_bonus) is a cash-option scale
// dividend of the same amount.
func TestBonusInCashIsCashDividend(t *testing.T) {
	scale, bonus := scaleAndBonus(t, 0.025, true)
	es, eb := engineFor(t, scale, ProductWholeLife), engineFor(t, bonus, ProductWholeLife)
	es.SetNonforfeitureBasis(risingNF{})
	eb.SetNonforfeitureBasis(risingNF{})
	for _, mp := range withoutPUAs(bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife)) {
		s, b := project(t, es, withOption(mp, DividendCash)), project(t, eb, mp)
		nearColumns(t, mp.ID+" cash", b.Flows.Par.DividendsCash, s.Flows.Par.DividendsCash)
		sc, bc := mainColumns(&s.Flows), mainColumns(&b.Flows)
		for name := range sc {
			nearColumns(t, mp.ID+" "+name, bc[name], sc[name])
		}
		if b.Flows.Par.PUAPurchased[11] != 0 || !relNear(b.PV.CashDividends, s.PV.CashDividends, 1e-11) ||
			!relNear(b.Summary.PVDividendsPaid, s.Summary.PVDividendsPaid, 1e-11) || b.PV.CashDividends <= 0 {
			t.Errorf("%s: PV cash %v (scale %v), paid %v (scale %v)", mp.ID, b.PV.CashDividends, s.PV.CashDividends,
				b.Summary.PVDividendsPaid, s.Summary.PVDividendsPaid)
		}
	}
}

// Identity 5: the death benefit every month is the sum assured + the bonus
// attached, + the interim bonus (pro rata for the year since the last
// declaration) and the terminal bonus (a share of SA + attached), each
// worked out here from the bases.
func TestBonusDeathBenefit(t *testing.T) {
	b := endowBasis(t, "bonus_endowment_uk.yaml")
	e := engineFor(t, b, ProductEndowment)
	tau := 0.5
	checked := 0
	for _, mp := range bonusCells(t, "modelpoints_bonus_endowment.csv", ProductEndowment) {
		r := project(t, e, mp)
		cf, p := r.Flows, r.Flows.Par
		pb, _ := b.For(r.ModelPoint.Policy())
		pd := pb.Dividends
		for m := range cf.InForce {
			if cf.InForce[m] == 0 {
				break
			}
			y, face, deaths := cf.PolicyYear[m], cf.Face[m], cf.Deaths[m]
			attached := p.PUAFace[m] / cf.InForce[m] // per policy
			rate := pd.BonusRate.At(y)
			interim := 0.0
			if y >= pd.FirstDividendYear {
				interim = deaths * rate * (face + attached) * (float64((r.ModelPoint.DurationMonths+m)%12) + tau) / 12
			}
			terminal := 0.0
			if y >= pd.TerminalBonusFromYear {
				terminal = deaths * pd.TerminalBonusPct.At(y) * (face + attached)
			}
			want := deaths*face + deaths*attached + interim + terminal
			if !relNear(cf.DeathBenefits[m], want, 1e-12) || !relNear(p.PostMortemDividends[m], interim, 1e-12) {
				t.Fatalf("%s month %d: death benefits %v, want %v (interim %v, want %v)", mp.ID, m+1, cf.DeathBenefits[m], want,
					p.PostMortemDividends[m], interim)
			}
			checked++
		}
	}
	if checked < 100 {
		t.Fatalf("only %d months checked", checked)
	}
}

// Identity 6: at maturity the policies maturing are paid the sum assured,
// every bonus attached (the one declared at maturity included) and the
// terminal bonus on them, and no interim bonus.
func TestBonusMaturity(t *testing.T) {
	b := endowBasis(t, "bonus_endowment_uk.yaml")
	e := engineFor(t, b, ProductEndowment)
	matured := 0
	for _, mp := range bonusCells(t, "modelpoints_bonus_endowment.csv", ProductEndowment) {
		r := project(t, e, mp)
		cf, p, mp := r.Flows, r.Flows.Par, r.ModelPoint
		T := mp.CoverageMonths() - mp.DurationMonths - 1
		if T >= len(cf.InForce) {
			continue
		}
		pb, _ := b.For(mp.Policy())
		n := cf.Endowment.Matured[T]
		attached := p.PUAFace[T] - p.PUADeathBenefits[T] + p.PUAPurchased[T] // the survivors', with the bonus declared at maturity
		y := cf.PolicyYear[T]
		terminal := pb.Dividends.TerminalBonusPct.At(y) * (n*cf.Face[T] + attached)
		want := n*pb.Endowment.MaturityPct*cf.Face[T] + attached + terminal
		declares := mp.PlanCode != "WP25Z" // WP25Z declares no bonus
		if n == 0 || declares && p.PUAPurchased[T] == 0 || !relNear(cf.Maturities[T], want, 1e-12) || p.DividendsCash[T] != 0 {
			t.Fatalf("%s: maturities %v, want %v (matured %v, bonus declared %v, cash %v)", mp.ID, cf.Maturities[T], want, n, p.PUAPurchased[T], p.DividendsCash[T])
		}
		if p.TerminalDividends[T] < terminal*(1-1e-12) {
			t.Fatalf("%s: terminal bonuses %v, want at least the maturity's %v", mp.ID, p.TerminalDividends[T], terminal)
		}
		if cf.InForce[T+1] != 0 || p.PUACashValue[T] != 0 {
			t.Fatalf("%s: left after maturity", mp.ID)
		}
		matured++
	}
	if matured == 0 {
		t.Fatal("no fixture cell matures in the projection")
	}
}

// The bonus cash value: attached bonus × the table's rate, by years to
// maturity (endowment fixture) or attained age (whole life), interpolated
// within the policy year between the rates at its start and end, and only the
// terminal bonus on the exits named: surrender for the whole life, not for
// the endowment.
func TestBonusCashValues(t *testing.T) {
	for _, c := range []struct {
		basis, csv, product string
		surrenderTerminal   bool
	}{
		{"bonus_endowment_uk.yaml", "modelpoints_bonus_endowment.csv", ProductEndowment, false},
		{"bonus_wl.yaml", "modelpoints_bonus_wl.csv", ProductWholeLife, true},
	} {
		b := endowBasis(t, c.basis)
		e := engineFor(t, b, c.product)
		surrenderTerminal := false
		for _, mp := range bonusCells(t, c.csv, c.product) {
			r := project(t, e, mp)
			cf, p, mp := r.Flows, r.Flows.Par, r.ModelPoint
			pb, _ := b.For(mp.Policy())
			cv := pb.Dividends.BonusCashValues
			last := len(cf.InForce)
			if end := mp.CoverageMonths(); end >= 0 {
				last = min(last, end-mp.DurationMonths-1) // the maturity month pays its own terminal bonus
			}
			for m := 0; m < min(240, last) && cf.InForce[m] > 0; m++ {
				s := mp.DurationMonths + m + 1 // months from issue at the month-end
				rate := func(age int) float64 {
					if cv.By == "years_to_maturity" {
						return cv.Rate(mp.IssueAge + mp.CoverageMonths()/12 - age)
					}
					return cv.Rate(age)
				}
				x, f := mp.IssueAge+s/12, float64(s%12)/12
				want := rate(x)
				if f > 0 {
					want = (1-f)*rate(x) + f*rate(x+1)
				}
				attached := (p.PUAFace[m]-p.PUADeathBenefits[m])/(cf.InForce[m]-cf.Deaths[m]) + p.PUAPurchased[m]/(cf.InForce[m]-cf.Deaths[m]-cf.Lapses[m])
				if cf.Lapses[m] > 0 && cf.InForce[m]-cf.Deaths[m]-cf.Lapses[m] > 0 && !relNear(p.PUACashValue[m], attached*want, 1e-9) {
					t.Fatalf("%s month %d: bonus cash value %v, want %v × %v", mp.ID, m+1, p.PUACashValue[m], attached, want)
				}
				deathTerminal := 0.0
				if y := cf.PolicyYear[m]; y >= pb.Dividends.TerminalBonusFromYear {
					deathTerminal = cf.Deaths[m] * pb.Dividends.TerminalBonusPct.At(y) * (cf.Face[m] + p.PUAFace[m]/cf.InForce[m])
				}
				switch {
				case !c.surrenderTerminal && !relNear(p.TerminalDividends[m], deathTerminal, 1e-12):
					t.Fatalf("%s month %d: terminal bonuses %v, want the deaths' %v", mp.ID, m+1, p.TerminalDividends[m], deathTerminal)
				case c.surrenderTerminal && cf.Lapses[m] > 0 && deathTerminal > 0 && p.TerminalDividends[m] > deathTerminal*1.01:
					surrenderTerminal = true
				}
			}
		}
		if c.surrenderTerminal && !surrenderTerminal {
			t.Errorf("%s: no terminal bonus on surrender", c.basis)
		}
	}
}

// A bonus line's records take no scale option, and a cash value table by
// years to maturity needs a term.
func TestBonusRecordChecks(t *testing.T) {
	e := engineFor(t, endowBasis(t, "bonus_endowment_uk.yaml"), ProductEndowment)
	mp := newborn("N", 25, Annual, 25, 1800)
	mp.Participating.DividendOption = DividendAccumulate
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "dividend_option") {
		t.Errorf("dividend option on a bonus line: %v", err)
	}
	years := writeBasis(t, "bonus_wl.yaml", "dividends:\n  bonus:\n    cash_value_rate: {table: "+mustAbs(t, "../testdata/par/bonus_cv_years.csv")+"}\n", nil)
	ew := engineFor(t, years, ProductWholeLife)
	wl := bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife)[0]
	if _, err := ew.Project(wl); err == nil || !strings.Contains(err.Error(), "years to maturity") {
		t.Errorf("years-to-maturity table on whole life: %v", err)
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// A graded whole life bonus policy pays graded (face + attached bonus) on
// death in the grading period: the attached bonus is graded as the face is,
// and the bonus declared, on the ungraded face, is unchanged.
func TestBonusGradedDeathBenefit(t *testing.T) {
	b := endowBasis(t, "bonus_wl.yaml")
	e := engineFor(t, b, ProductWholeLife)
	checked := 0
	for _, mp := range bonusCells(t, "modelpoints_bonus_wl.csv", ProductWholeLife) {
		plain := project(t, e, mp).Flows
		mp.Traditional.Graded, mp.Traditional.GradedPcts = true, []float64{0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 0.9, 0.9, 0.9}
		graded := project(t, e, mp).Flows
		for m := range plain.InForce {
			g := mp.GradeFactor(plain.PolicyYear[m])
			if graded.Deaths[m] != plain.Deaths[m] || graded.Par.Dividends[m] != plain.Par.Dividends[m] || graded.Par.PUAFace[m] != plain.Par.PUAFace[m] {
				t.Fatalf("%s month %d: the decrements or the bonus moved", mp.ID, m+1)
			}
			deaths, attached := plain.Deaths[m], plain.Par.PUADeathBenefits[m]
			if !relNear(graded.Par.PUADeathBenefits[m], g*attached, 1e-12) {
				t.Fatalf("%s month %d: attached bonus on death %v, want %v × %v", mp.ID, m+1, graded.Par.PUADeathBenefits[m], g, attached)
			}
			cut := (1 - g) * (deaths*plain.Face[m] + attached)
			if !relNear(plain.DeathBenefits[m]-graded.DeathBenefits[m], cut, 1e-9) {
				t.Fatalf("%s month %d: death benefits %v, want %v less %v", mp.ID, m+1, graded.DeathBenefits[m], plain.DeathBenefits[m], cut)
			}
			if g < 1 && attached > 0 {
				checked++
			}
		}
	}
	if checked == 0 {
		t.Fatal("no death in the grading period with a bonus attached")
	}
}
