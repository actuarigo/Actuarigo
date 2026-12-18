package assets

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// VF1b: VM-20 7.E.1.g's alternative investment strategy on a pool whose
// company strategy buys from a purchase universe, under VM-20 asset rules
// (default costs and spreads by PBR credit rating).

// Made-up VM-20 tables (never the published ones) with rows for PBR
// credit ratings 3 (AA), 6 (A) and 9 (BBB).
const (
	altTableA = "rating,wal_at_valuation,rate\nPBR3,2,0.0002\nPBR6,2,0.0005\nPBR9,2,0.0012\n"
	altTableF = "rating,wal_at_valuation,spread\nPBR3,2,0.0060\nPBR3,10,0.0075\nPBR6,2,0.0100\nPBR6,10,0.0120\nPBR9,2,0.0150\nPBR9,10,0.0180\n"
	altTableH = "rating,wal_at_valuation,spread\nPBR3,2,0.0065\nPBR6,2,0.0105\nPBR9,2,0.0160\n"
)

// altPool is a pool rated in scheme whose strategy buys a purchase
// universe's 5-year BBB (weight 0.25) and 10-year A (weight 0.75) rows (in
// the NAIC scheme designations 2 and 1), with the company's VM-20 asset
// rules and those rules with the shipped alternative.
func altPool(t *testing.T, scheme, strategy string) (c *Config, company, alt *Overlay) {
	t.Helper()
	held, bbb, a := "A", "BBB", "A"
	if scheme == RatingsNAIC {
		held, bbb, a = "1", "2", "1"
	}
	d := newPoolDir(t)
	assumptions := "ratings: {scheme: " + scheme + "}\ninvestment_expense: 0.001\ndefaults: {method: par_decrement, rate: 0.002}\n"
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", assumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings,
		bondHead+"A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,"+held+"\n")}}))
	d.write("u.csv", "name,term_years,frequency,rating,spread,weight\nt5,5,2,"+bbb+",0.015,0.25\nt10,10,2,"+a+",0.012,0.75\n")
	if strategy == "" {
		strategy = "kind: invest_new_money\nuniverse: {file: u.csv, layout: " + BuiltinPurchaseUniverse + "}\nshortfall: sell_pro_rata\n"
	}
	spec.Strategy = &StrategyRef{Name: "s", File: d.write("s.yaml", strategy+"cash: {rate: 0.02}\n")}
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"a.csv": altTableA, "f.csv": altTableF, "h.csv": altTableH} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	company, err = LoadOverlay(writeOverlay(t, dir, "replace:\n"+
		"  defaults: {method: vm20, baseline_table: a.csv, current_spread_table: f.csv, long_term_spread_table: h.csv}\n"+
		"  spreads: {method: vm20, table: f.csv, long_term_table: h.csv}\n"))
	if err != nil {
		t.Fatal(err)
	}
	mix, err := LoadOverlay("../regimes/us_stat/vm20/alternative.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if alt, err = company.WithReinvestmentOf(mix); err != nil {
		t.Fatal(err)
	}
	return c, company, alt
}

// altRun projects c for 10 years with 15,000 a month coming in.
func altRun(t *testing.T, c *Config) *Result {
	t.Helper()
	liab := make([]float64, 120)
	for k := range liab {
		liab[k] = 15000
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 100000, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The alternative's term is the weighted average life of the company
// strategy's reinvestment assets, in whole coupon periods of frequency a
// year: Σ wᵢ·Tᵢ / Σ wᵢ, rounded (typed here a second time).
func altWAL(weights, terms []float64, frequency int) float64 {
	var sum, wsum float64
	for i, w := range weights {
		sum, wsum = sum+w*terms[i], wsum+w
	}
	f := float64(frequency)
	return math.Max(math.Round(sum/wsum*f), 1) / f
}

// The reproduction (VF1b's test 1): the company strategy reads a purchase
// universe. The alternative's term is the universe's weighted term (0.25 ×
// 5 + 0.75 × 10 = 8.75 years, 9 in whole half years), it buys 50% PBR 6 and
// 50% PBR 3, and its projection is not the company strategy's.
func TestAlternativeStrategyUniverse(t *testing.T) {
	c, company, alt := altPool(t, RatingsLetters, "")
	want := altWAL([]float64{0.25, 0.75}, []float64{5, 10}, 2)
	if want != 9 {
		t.Fatalf("the closed form gives %v", want)
	}
	co, err := company.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := alt.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(cp.Notes(), "\n")
	if strings.Contains(notes, "reinvests nothing") || !strings.Contains(notes, "of "+strconv.FormatFloat(want, 'f', -1, 64)+" years") {
		t.Errorf("notes %q, want the alternative at %v years", notes, want)
	}
	if len(cp.Templates) != 2 {
		t.Fatalf("templates %+v, want the alternative's two", cp.Templates)
	}
	for i, pbr := range []uint8{6, 3} {
		if tp := cp.Templates[i]; tp.TermYears != want || tp.pbr != pbr {
			t.Errorf("template %d: %v years, PBR %d; want %v years, PBR %d", i, tp.TermYears, tp.pbr, want, pbr)
		}
	}
	if reflect.DeepEqual(altRun(t, co), altRun(t, cp)) {
		t.Error("the alternative's projection is the company strategy's")
	}
}

// VF1b's test 2: the same pool rated in NAIC designations. The overlay
// runs, and what the alternative buys carries PBR credit ratings 6 and 3.
func TestAlternativeStrategyNAIC(t *testing.T) {
	c, _, alt := altPool(t, RatingsNAIC, "")
	cp, err := alt.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.Templates) != 2 {
		t.Fatalf("templates %+v", cp.Templates)
	}
	cv := flatCurve{r: 0.04}
	for i, pbr := range []uint8{6, 3} {
		tp := cp.Templates[i]
		if b := tp.Bond(12, cv, cp.Spreads); b.pbr != pbr || tp.TermYears != 9 {
			t.Errorf("template %d bought rated PBR %d, %v years; want PBR %d, 9 years", i, b.pbr, tp.TermYears, pbr)
		}
	}
	// The spread each is bought at is its PBR rating's (Table F's).
	if s := cp.Templates[1].spread(cp.Spreads, 0); s != 0.0075 {
		t.Errorf("PBR 3 spread at 9 years %v, want Table F's nearest row, 0.0075", s)
	}
	altRun(t, cp)
}

// VF1b's test 3, closed form: two inline templates of 5 and 10 years at
// weights 0.25 and 0.75 give 8.75 years, 9 in whole half years; under
// weights_by_projection_year, the first projection year's weights.
func TestAlternativeStrategyWAL(t *testing.T) {
	templates := "templates:\n  - {name: t5, term_years: 5, frequency: 2, rating: BBB, spread: 0.015}\n  - {name: t10, term_years: 10, frequency: 2, rating: A, spread: 0.012}\n"
	for name, tc := range map[string]struct {
		strategy string
		want     float64
		first    bool
	}{
		"weights":    {"kind: invest_new_money\nweights: {t5: 0.25, t10: 0.75}\nshortfall: sell_pro_rata\n" + templates, altWAL([]float64{0.25, 0.75}, []float64{5, 10}, 2), false},
		"cash share": {"kind: invest_new_money\nweights: {t5: 0.2, t10: 0.6, cash: 0.2}\nshortfall: sell_pro_rata\n" + templates, altWAL([]float64{0.2, 0.6}, []float64{5, 10}, 2), false},
		"by year": {"kind: invest_new_money\nweights_by_projection_year:\n  - {from_year: 1, weights: {t5: 0.25, t10: 0.75}}\n  - {from_year: 3, weights: {t5: 1}}\nshortfall: sell_pro_rata\n" + templates,
			altWAL([]float64{0.25, 0.75}, []float64{5, 10}, 2), true},
	} {
		t.Run(name, func(t *testing.T) {
			c, _, alt := altPool(t, RatingsLetters, tc.strategy)
			cp, err := alt.Apply(c)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != 9 {
				t.Fatalf("closed form %v", tc.want)
			}
			for _, tp := range cp.Templates {
				if tp.TermYears != tc.want || tp.TermMonths != 108 {
					t.Errorf("template %s: %v years (%d months), want %v", tp.Name, tp.TermYears, tp.TermMonths, tc.want)
				}
			}
			if notes := strings.Join(cp.Notes(), "\n"); strings.Contains(notes, "first projection year") != tc.first {
				t.Errorf("notes %q: the first projection year's weights said %v, want %v", notes, !tc.first, tc.first)
			}
		})
	}
}

// VF1b's test 5: a segment that holds to maturity keeps today's note and
// its strategy; a strategy whose reinvestment assets have no weight (all
// cash) cannot give a weighted average life: the alternative is not run
// for it, the company strategy stands, and the note says why.
func TestAlternativeStrategyNothingToReinvest(t *testing.T) {
	c, _, alt := altPool(t, RatingsLetters, "kind: none\n")
	cp, err := alt.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if n := cp.Notes(); cp.Strategy.Kind != StrategyNone || n[len(n)-1] != "VM-20 7.E.1.g's alternative investment strategy: this segment reinvests nothing, so it is the company strategy" {
		t.Errorf("hold to maturity: %+v %q", cp.Strategy, n)
	}
	cash := "kind: invest_new_money\nweights: {cash: 1}\nshortfall: sell_pro_rata\ntemplates:\n  - {name: t5, term_years: 5, frequency: 2, rating: BBB, spread: 0.015}\n"
	c, company, alt := altPool(t, RatingsLetters, cash)
	co, err := company.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if cp, err = alt.Apply(c); err != nil {
		t.Fatal(err)
	}
	n := cp.Notes()
	if !reflect.DeepEqual(cp.Templates, co.Templates) || !reflect.DeepEqual(cp.Strategy, co.Strategy) ||
		strings.Contains(n[len(n)-1], "reinvests nothing") || !strings.Contains(n[len(n)-1], "is not run for this segment") {
		t.Errorf("no weighted average life: templates %+v strategy %+v notes %q", cp.Templates, cp.Strategy, n)
	}
}
