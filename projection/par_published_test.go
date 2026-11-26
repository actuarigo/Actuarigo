package projection

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Published participating examples (SPEC 2c, item 6), and the reversionary bonus
// figures items 4 and 5 are tested on. τ = 0.5. Sources:
//
//   - a published participating whole life illustration (the review's ledger):
//     female 21, $100,000; dividends of 112 and 119 at the first two
//     anniversaries buy 629 and 650 of paid-up additions (purchase rates
//     112/629 and 119/650 per 1, then 127/677), so the PUA face is 629 and
//     1,279 and the PUA cash value 112.00 and 234.16.
//   - a published with-profits endowment's benefit illustration, age 30, 35-year term,
//     sum assured ₹2,00,000, a simple reversionary bonus per 1,000 of sum
//     assured: at 11.5 the maturity is 2,00,000 + 35 × 2,300 = 2,80,500; at 29
//     with a final additional bonus of 440 per 1,000, 2,00,000 + 35 × 5,800 +
//     88,000 = 4,91,000. A death in policy year 10 is paid the sum assured,
//     the 9 years' bonuses and (interim_bonus full) the year's.
//   - Hagstrom, The Mechanics of Dividends (SOA, 2022): the interest
//     adjustment on his reserves (item 2a), not yet transcribed (below).
//
// The review asks for each carrier figure to be checked against its PDF
// before it is frozen here: these are the review's figures, whose arithmetic
// the comments show.

// bonusEndowBasis is the published with-profits endowment: the endowment fixture
// with a simple bonus of rate per 1 of sum assured, the interim bonus and
// the terminal bonus block given (terminal: YAML lines under
// terminal_bonus).
func bonusEndowBasis(t *testing.T, rate float64, interim, terminal string) *assumptions.Basis {
	t.Helper()
	return writeBasis(t, "bonus_endowment_uk.yaml", `dividends:
  bonus:
    kind: simple
    rate_by_policy_year: [`+ftoa(rate)+`]
    interim_bonus: `+interim+`
  terminal_bonus:
`+terminal, nil)
}

// bonusEndowCell is the published policy, age 30, 35-year term, sum assured 2,00,000,
// issued 2017-02-01 (in policy year 10 at the valuation date, 2026-01-31)
// with 9 years' bonuses at rate attached.
func bonusEndowCell(t *testing.T, rate float64) ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	head, err := os.ReadFile("../testdata/modelpoints_bonus_endowment.csv")
	if err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(string(head), "\n")
	row := "PUB_M30,WP25,M,30,2017-02-01,200000,0.00,1,annual,35,8000.00,N,,,N,,35,,standard,nonsmoker,wp,," + ftoa(9*rate*200000) + ",,"
	p := filepath.Join(t.TempDir(), "published.csv")
	if err := os.WriteFile(p, []byte(header+"\n"+row+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, ProductEndowment)
	if err != nil {
		t.Fatal(err)
	}
	return mps[0]
}

// bonusEndowRun projects the published policy and returns the death payment per death
// in each month of policy year 10 (the first 12) and the maturity payment
// per maturing policy, with the attached bonus and terminal bonus in it.
func bonusEndowRun(t *testing.T, b *assumptions.Basis, rate float64) (perDeath []float64, maturity, attached, terminal float64) {
	t.Helper()
	r := project(t, engineFor(t, b, ProductEndowment), bonusEndowCell(t, rate))
	cf := r.Flows
	for m := 0; m < 12; m++ {
		if cf.PolicyYear[m] != 10 {
			t.Fatalf("month %d is in policy year %d, want 10", m+1, cf.PolicyYear[m])
		}
		perDeath = append(perDeath, cf.DeathBenefits[m]/cf.Deaths[m])
	}
	T := r.ModelPoint.CoverageMonths() - r.ModelPoint.DurationMonths - 1
	n := cf.Endowment.Matured[T]
	p := cf.Par
	maturity, attached = cf.Maturities[T]/n, (p.PUAFace[T]-p.PUADeathBenefits[T]+p.PUAPurchased[T])/n
	return perDeath, maturity, attached, maturity - 200000 - attached
}

const cent = 0.005

// Item 4: interim_bonus full pays the year's bonus in full on a death in
// any month of the policy year; pro_rata (today's) its share of the year.
func TestBonusInterimFull(t *testing.T) {
	none := "    pct_of_total_by_policy_year: [0]\n"
	for _, c := range []struct {
		per1000, death, maturity float64
	}{{11.5, 223000, 280500}, {29, 258000, 403000}} {
		rate := c.per1000 / 1000
		perDeath, maturity, _, _ := bonusEndowRun(t, bonusEndowBasis(t, rate, "full", none), rate)
		for m, x := range perDeath {
			if math.Abs(x-c.death) > cent {
				t.Errorf("%v per 1,000, full: month %d of policy year 10 pays %.2f per death, want %.2f", c.per1000, m+1, x, c.death)
			}
		}
		if math.Abs(maturity-c.maturity) > cent {
			t.Errorf("%v per 1,000: maturity %.2f, want %.2f", c.per1000, maturity, c.maturity)
		}
		// pro_rata: the sum assured, 9 years' bonuses and the year's × (month + τ) / 12.
		perDeath, _, _, _ = bonusEndowRun(t, bonusEndowBasis(t, rate, "pro_rata", none), rate)
		for m, x := range perDeath {
			bonus := rate * 200000
			if want := 200000 + 9*bonus + bonus*(float64(m)+0.5)/12; math.Abs(x-want) > cent {
				t.Errorf("%v per 1,000, pro_rata: month %d pays %.2f per death, want %.2f", c.per1000, m+1, x, want)
			}
		}
	}
}

// Item 5: the terminal bonus per 1,000 of sum assured (440 at policy year
// 35, a final additional bonus of 88,000) stays fixed when the bonus rate
// is cut; the share of SA + attached (21.84%, which gives about the same at
// 29 per 1,000) moves with it; base attached is a share of the attached
// bonuses only.
func TestBonusTerminalBases(t *testing.T) {
	per1000 := "    pct_of_total_by_policy_year: []\n    per_1000_of_sa_by_policy_year: [" + strings.Repeat("0, ", 34) + "440]\n"
	pct := "    pct_of_total_by_policy_year: [" + strings.Repeat("0, ", 34) + "0.2184]\n"
	for _, c := range []struct {
		name, terminal string
		per1000        float64
		fab            func(attached float64) float64
	}{
		{"per 1,000 at 29", per1000, 29, func(float64) float64 { return 88000 }},
		{"per 1,000 cut to 20", per1000, 20, func(float64) float64 { return 88000 }},
		{"share at 29", pct, 29, func(a float64) float64 { return 0.2184 * (200000 + a) }},
		{"share cut to 20", pct, 20, func(a float64) float64 { return 0.2184 * (200000 + a) }},
		{"attached at 10%", "    pct_of_total_by_policy_year: [0.10]\n    base: attached\n", 20, func(a float64) float64 { return 0.10 * a }},
		{"SA at 10%", "    pct_of_total_by_policy_year: [0.10]\n    base: sa\n", 20, func(float64) float64 { return 20000 }},
	} {
		rate := c.per1000 / 1000
		_, maturity, attached, terminal := bonusEndowRun(t, bonusEndowBasis(t, rate, "full", c.terminal), rate)
		if want := 35 * rate * 200000; math.Abs(attached-want) > cent {
			t.Fatalf("%s: attached %.2f at maturity, want %.2f", c.name, attached, want)
		}
		if want := c.fab(attached); math.Abs(terminal-want) > cent || math.Abs(maturity-(200000+attached+want)) > cent {
			t.Errorf("%s: terminal bonus %.2f and maturity %.2f, want %.2f and %.2f", c.name, terminal, maturity, want, 200000+attached+want)
		}
	}
}

// Item 6.
func TestParPublishedExamples(t *testing.T) {
	t.Run("participating whole life PUAs", func(t *testing.T) {
		// The scale gives 112 and 119 per $100,000 (no PUA dividend: 119 is
		// the whole second dividend).
		zero, age := flatTables(0, 0.2)
		scale := strings.Replace(zero, "\n21,1,0\n21,2,0\n", "\n21,1,1.12\n21,2,1.19\n", 1)
		for a, r := range map[string]string{"22": "0.178060413354531", "23": "0.183076923076923", "24": "0.187592319054653"} {
			age = strings.Replace(age, "\n"+a+",0.2\n", "\n"+a+","+r+"\n", 1)
		}
		b := writeBasis(t, "liability_assumptions_wl_par.yaml", `dividends:
  scale: {table: scale.csv}
  pua_scale: {table: zero.csv}
  dividend_scale_scalar: 1.0
  first_dividend_year: 1
  pua_purchase_rate: {table: age.csv}
  pua_cash_value_rate: {table: age.csv}
`, map[string]string{"scale.csv": scale, "zero.csv": zero, "age.csv": age})
		mp := withOption(cell(t, "PAR_PUA_M35_M"), DividendPUA)
		mp.Sex, mp.IssueAge, mp.Face = assumptions.Female, 21, 100000
		mp.IssueDate, mp.DurationMonths = time.Time{}, 0 // issued at the projection start
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 36, ValuationDate: endowValDate})
		if err != nil {
			t.Fatal(err)
		}
		r := project(t, e, mp)
		cf := r.Flows
		for i, want := range []struct{ face, cv float64 }{{629, 112.00}, {1279, 234.16}} {
			m := 12*(i+1) - 1 // the anniversary ending policy year i + 1
			face := cf.Par.PUAFace[m+1] / cf.InForce[m+1]
			if math.Abs(face-want.face) > 0.5 || math.Abs(cf.Par.PUACashValue[m]-want.cv) > cent {
				t.Errorf("anniversary %d: PUA face %.2f and cash value %.2f, want %v and %.2f", i+1, face, cf.Par.PUACashValue[m], want.face, want.cv)
			}
		}
	})
	t.Run("with-profits endowment", func(t *testing.T) {
		none := "    pct_of_total_by_policy_year: [0]\n"
		perDeath, maturity, _, _ := bonusEndowRun(t, bonusEndowBasis(t, 0.0115, "full", none), 0.0115)
		if math.Abs(maturity-280500) > cent || math.Abs(perDeath[0]-223000) > cent {
			t.Errorf("11.5 per 1,000: maturity %.2f, death in year 10 %.2f; want 280,500.00 and 223,000.00", maturity, perDeath[0])
		}
		fab := "    pct_of_total_by_policy_year: []\n    per_1000_of_sa_by_policy_year: [" + strings.Repeat("0, ", 34) + "440]\n"
		if _, maturity, _, _ := bonusEndowRun(t, bonusEndowBasis(t, 0.029, "full", fab), 0.029); math.Abs(maturity-491000) > cent {
			t.Errorf("29 per 1,000 with an 88,000 final additional bonus: maturity %.2f, want 491,000.00", maturity)
		}
	})
	t.Run("Hagstrom interest adjustment", func(t *testing.T) {
		t.Skip("needs Hagstrom's reserves and dividends (testdata/par/hagstrom_*.csv) transcribed from the paper: years 10, 20, 30, 40, 65 give 2.002, 3.353, 4.819, 5.625, 5.330 per 1,000 at 5.00% against 5.25%")
	})
}
