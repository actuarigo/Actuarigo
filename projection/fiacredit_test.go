package projection

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// returns is an index return source giving each term the return for the
// projection month it ends in (the last repeats).
type returns []float64

func (r returns) TermReturn(_ CreditingContext, _, to, _ int) (float64, error) {
	return r[min(to-1, len(r)-1)], nil
}

func f64(x float64) *float64 { return &x }

// Each formula at its edges: the floor and cap binding, participation and
// spread, a trigger exactly at its level, a specified credit; credited only
// in the month a term ends.
func TestFIACreditFormulas(t *testing.T) {
	annual := IndexTerms{Months: 12}
	r := returns{-0.10, 0.05, 0.30}
	ctx := CreditingContext{Months: 36}
	at := func(c Crediting) []float64 {
		t.Helper()
		x, err := c.Rates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for m, v := range x {
			if (m+1)%12 != 0 && v != 0 {
				t.Fatalf("credited %v in month %d, not a term end", v, m)
			}
		}
		return []float64{x[11], x[23], x[35]}
	}
	idx := make(returns, 36)
	for m := range idx {
		idx[m] = r[m/12]
	}
	same := func(name string, got, want []float64) {
		t.Helper()
		for i := range want {
			if !near(got[i], want[i], 1e-15) {
				t.Errorf("%s: term %d credited %v, want %v", name, i+1, got[i], want[i])
			}
		}
	}
	f := IndexFormula{Terms: annual, Index: idx, Cap: []float64{0.08}}
	same("cap", at(CapCredit{IndexFormula: f}), []float64{0, 0.05, 0.08})
	f.Floor = -0.02
	same("cap with a negative floor", at(CapCredit{IndexFormula: f}), []float64{-0.02, 0.05, 0.08})
	f = IndexFormula{Terms: annual, Index: idx, Participation: []float64{0.5}, Spread: []float64{0.01}}
	same("participation and spread, no cap", at(ParticipationCredit{IndexFormula: f}), []float64{0, 0.015, 0.14})
	f.Participation = []float64{0.5, 0.4}
	same("participation by policy year", at(ParticipationCredit{IndexFormula: f}), []float64{0, 0.01, 0.11})
	f = IndexFormula{Terms: annual, Index: idx, Spread: []float64{0.02}, Cap: []float64{0.2}}
	same("spread with a cap", at(SpreadCredit{IndexFormula: f}), []float64{0, 0.03, 0.2})
	// A published contract's wording: a 10% index return, a 2% spread and
	// 50% participation credit (10% − 2%) × 50% = 4% with the spread
	// first, 50% × 10% − 2% = 3% after.
	ten := returns{0.10}
	f = IndexFormula{Terms: annual, Index: ten, Participation: []float64{0.5}, Spread: []float64{0.02}, SpreadFirst: true}
	same("spread before participation", at(SpreadCredit{IndexFormula: f}), []float64{0.04, 0.04, 0.04})
	f.SpreadFirst = false
	same("spread after participation", at(SpreadCredit{IndexFormula: f}), []float64{0.03, 0.03, 0.03})
	at05 := returns{0.05}
	same("trigger at its level pays", at(TriggerCredit{Terms: annual, Index: at05, Rate: []float64{0.06}, Level: 0.05}), []float64{0.06, 0.06, 0.06})
	same("trigger below its level pays the floor", at(TriggerCredit{Terms: annual, Index: idx, Rate: []float64{0.06}, Level: 0.0, Floor: 0.001}), []float64{0.001, 0.06, 0.06})
	same("specified, floored", at(SpecifiedCredit{Terms: annual, Credit: []float64{0.04, -0.01}}), []float64{0.04, 0, 0})
}

// A current rate overrides its method's parameter for the first term only;
// later terms renew on the basis by policy year.
func TestFIACurrentRateThenRenewal(t *testing.T) {
	annual := IndexTerms{Months: 12}
	idx := returns{0.30}
	ctx := CreditingContext{Months: 36, DurationMonths: 6} // terms end at projection months 5, 17, 29
	f := IndexFormula{Terms: annual, Index: idx, Cap: []float64{0.08, 0.07}, Participation: []float64{0.5}, Spread: []float64{0.01}}
	for _, c := range []struct {
		name string
		c    Crediting
		want [3]float64
	}{
		{"cap", CapCredit{IndexFormula: f, Current: f64(0.10)}, [3]float64{0.10, 0.07, 0.07}},
		{"participation", ParticipationCredit{IndexFormula: f, Current: f64(0.2)}, [3]float64{0.05, 0.07, 0.07}},
		{"spread", SpreadCredit{IndexFormula: f, Current: f64(0.12)}, [3]float64{0.03, 0.07, 0.07}},
		{"trigger", TriggerCredit{Terms: annual, Index: idx, Rate: []float64{0.05}, Current: f64(0.065)}, [3]float64{0.065, 0.05, 0.05}},
		{"specified", SpecifiedCredit{Terms: annual, Credit: []float64{0.04}, Current: f64(0.09)}, [3]float64{0.09, 0.04, 0.04}},
	} {
		x, err := c.c.Rates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// The first term started in policy year 1 (cap 0.08), the next ones
		// in years 2 and 3 (cap 0.07).
		got := [3]float64{x[5], x[17], x[29]}
		for i := range got {
			if !near(got[i], c.want[i], 1e-15) {
				t.Errorf("%s: term %d credited %v, want %v", c.name, i+1, got[i], c.want[i])
			}
		}
	}
	// Fixed: the current rate holds to the anniversary, then the rate for
	// each policy year, at least the floor.
	d := DeclaredCredit{ByPolicyYear: []float64{0.03, 0.02, 0.005}, Floor: 0.01, Current: f64(0.04)}
	x, err := d.Rates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for m, want := range map[int]float64{0: 0.04, 5: 0.04, 6: 0.02, 17: 0.02, 18: 0.01, 35: 0.01} {
		if x[m] != want {
			t.Errorf("declared rate in month %d = %v, want %v", m, x[m], want)
		}
	}
}

// writeIndex writes an index scenario file with one index, EQ, and the
// levels given for each scenario (month 0 first).
func writeIndex(t *testing.T, levels ...[]float64) *scenarios.IndexLevels {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("scenario,month,EQ\n")
	for sc, ls := range levels {
		for m, l := range ls {
			b.WriteString(strings.Join([]string{itoa(sc + 1), itoa(m), ftoa(l)}, ",") + "\n")
		}
	}
	os.WriteFile(filepath.Join(dir, "i.csv"), []byte(b.String()), 0o644)
	os.WriteFile(filepath.Join(dir, "i.yaml"), []byte("file: {path: i.csv}\nscenario: {column: scenario}\ntime: {column: month}\nindices:\n  - {index: EQ, column: EQ}\n"), 0o644)
	l, err := scenarios.LoadIndexLevels(filepath.Join(dir, "i.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return &l
}

// A two-year term in progress (18 months elapsed) first credits 6 months
// into the projection, on the index return from the projection start, then
// every 24 months on the return over the term.
func TestFIATermTiming(t *testing.T) {
	levels := make([]float64, 61)
	for m := range levels {
		levels[m] = 100 * math.Pow(1.01, float64(m))
	}
	l := writeIndex(t, levels)
	terms := fiaTerms(24, 30, 18)
	if terms.Start != 12 {
		t.Fatalf("start %d, want 12", terms.Start)
	}
	ctx := CreditingContext{DurationMonths: 30, Months: 60, Scenario: 1}
	r, err := TermReturns(ctx, terms, ScenarioIndexReturns{Levels: l})
	if err != nil {
		t.Fatal(err)
	}
	for m, x := range r {
		want := 0.0
		switch m {
		case 5:
			want = math.Pow(1.01, 6) - 1
		case 29, 53:
			want = math.Pow(1.01, 24) - 1
		}
		if !near(x, want, 1e-12) {
			t.Errorf("month %d: term return %v, want %v", m, x, want)
		}
	}
	// By default the term counts from issue: 30 months into a 24-month
	// term from issue, so 6 months in, and the first credit 18 months on.
	if def := fiaTerms(24, 30, 30); !def.endsAt(30+17) || def.endsAt(30+5) {
		t.Errorf("default terms %+v", def)
	}
}

func itoa(n int) string     { return strconv.Itoa(n) }
func ftoa(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// fiaPublished is one published example: a credit through the public Rates
// functions on an annual term ending in projection month 11 (or 23).
type fiaPublished struct {
	name   string
	c      Crediting
	month  int
	want   float64
	months int
}

// TestFIAPublishedExamples reproduces the credits of published crediting
// examples through the public Rates functions:
//   - a published sample FIA illustration: cap 10%, participation 50%
//     and trigger 8% on an index return of +12% credit 10%, 6% and 8%, and
//     on −10% credit 0, 0 and 0;
//   - American Academy of Actuaries, "Fixed Indexed Annuities — Product
//     Mechanics": 80% participation with a 6% cap on +10% credits 6%; a 2%
//     spread on +12% credits 10%; a 7% trigger on a 0% return credits 7%; a
//     7% cap on +25% credits 7%;
//   - a published crediting methods brochure: a two-year
//     point to point from 7,650 to 9,100 at 50% participation credits
//     9.477%; a 2% spread and 50% participation on +10% credit (10% − 2%) ×
//     50% = 4% under its contract wording (spread before participation)
//     and 50% × 10% − 2% = 3% the other way; a monthly average from 7,950
//     over twelve monthly values summing to 106,519 is +11.66%; a monthly
//     sum with a 3% monthly cap over the levels 850, 850, 860, 880, 920,
//     930, 940, 980, 1,000, 1,010, 950, 930, 920 is 5.584% (the brochure
//     shows 5.59%, adding the monthly changes rounded to 0.01%).
func TestFIAPublishedExamples(t *testing.T) {
	annual, two := IndexTerms{Months: 12}, IndexTerms{Months: 24}
	up12, down10 := returns{0.12}, returns{-0.10}
	formula := func(r returns, cp, par, spread []float64) IndexFormula {
		return IndexFormula{Terms: annual, Index: r, Cap: cp, Participation: par, Spread: spread}
	}
	one := func(x float64) []float64 { return []float64{x} }
	avgLevels := []float64{7950}
	for range 11 {
		avgLevels = append(avgLevels, 8876)
	}
	avgLevels = append(avgLevels, 106519-11*8876)
	sumLevels := []float64{850, 850, 860, 880, 920, 930, 940, 980, 1000, 1010, 950, 930, 920}
	twoYear := make([]float64, 25)
	for m := range twoYear {
		twoYear[m] = 7650
	}
	twoYear[24] = 9100
	ec := func(ls []float64) *scenarios.IndexLevels { return writeIndex(t, ls) }
	spreadFirst := formula(returns{0.10}, nil, one(0.5), one(0.02))
	spreadFirst.SpreadFirst = true
	for _, c := range []fiaPublished{
		{"sample illustration cap, +12%", CapCredit{IndexFormula: formula(up12, one(0.10), nil, nil)}, 11, 0.10, 12},
		{"sample illustration participation, +12%", ParticipationCredit{IndexFormula: formula(up12, nil, one(0.5), nil)}, 11, 0.06, 12},
		{"sample illustration trigger, +12%", TriggerCredit{Terms: annual, Index: up12, Rate: one(0.08)}, 11, 0.08, 12},
		{"sample illustration cap, −10%", CapCredit{IndexFormula: formula(down10, one(0.10), nil, nil)}, 11, 0, 12},
		{"sample illustration participation, −10%", ParticipationCredit{IndexFormula: formula(down10, nil, one(0.5), nil)}, 11, 0, 12},
		{"sample illustration trigger, −10%", TriggerCredit{Terms: annual, Index: down10, Rate: one(0.08)}, 11, 0, 12},
		{"AAA participation with a cap", ParticipationCredit{IndexFormula: formula(returns{0.10}, one(0.06), one(0.8), nil)}, 11, 0.06, 12},
		{"AAA spread", SpreadCredit{IndexFormula: formula(up12, nil, nil, one(0.02))}, 11, 0.10, 12},
		{"AAA trigger on 0%", TriggerCredit{Terms: annual, Index: returns{0}, Rate: one(0.07)}, 11, 0.07, 12},
		{"AAA cap on +25%", CapCredit{IndexFormula: formula(returns{0.25}, one(0.07), nil, nil)}, 11, 0.07, 12},
		{"crediting brochure two-year point to point", ParticipationCredit{IndexFormula: IndexFormula{Terms: two, Index: ScenarioIndexReturns{Levels: ec(twoYear)},
			Participation: one(0.5)}}, 23, (9100.0/7650 - 1) * 0.5, 24},
		{"crediting brochure spread before participation", SpreadCredit{IndexFormula: spreadFirst}, 11, 0.04, 12},
		{"crediting brochure spread after participation", SpreadCredit{IndexFormula: formula(returns{0.10}, nil, one(0.5), one(0.02))}, 11, 0.03, 12},
		{"crediting brochure monthly average", ParticipationCredit{IndexFormula: IndexFormula{Terms: annual, Index: ScenarioIndexReturns{Levels: ec(avgLevels),
			Method: MonthlyAverage}, Participation: one(1)}}, 11, 106519.0/12/7950 - 1, 12},
		{"crediting brochure monthly sum", MonthlySumCredit{Terms: annual, Index: MonthlySumReturns{Levels: ec(sumLevels), MonthlyCap: one(0.03)}}, 11, 0.055839676145532, 12},
	} {
		x, err := c.c.Rates(CreditingContext{Months: c.months, Scenario: 1})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !near(x[c.month], c.want, 1e-12) {
			t.Errorf("%s: credited %v, want %v", c.name, x[c.month], c.want)
		}
	}
	// The published rounded figures.
	if x, _ := (ParticipationCredit{IndexFormula: IndexFormula{Terms: two, Index: ScenarioIndexReturns{Levels: ec(twoYear)}, Participation: one(0.5)}}).Rates(CreditingContext{Months: 24, Scenario: 1}); math.Round(x[23]*1e5) != 9477 {
		t.Errorf("two-year credit %v does not round to 9.477%%", x[23])
	}
	if x, _ := (MonthlySumCredit{Terms: annual, Index: MonthlySumReturns{Levels: ec(avgLevels[:1]), MonthlyCap: one(0.03)}}).Rates(CreditingContext{Months: 12, Scenario: 1}); x[11] != 0 {
		t.Errorf("monthly sum on a flat index: %v", x[11])
	}
	r, _ := ScenarioIndexReturns{Levels: ec(avgLevels), Method: MonthlyAverage}.TermReturn(CreditingContext{Scenario: 1}, 0, 12, 1)
	if math.Round(r*1e4) != 1166 {
		t.Errorf("monthly average %v does not round to 11.66%%", r)
	}
}

// A dividend yield deflates a total-return index's levels by (1 − y)^(k/12)
// k months after the term's start, in each measure (closed forms).
func TestIndexDividendYield(t *testing.T) {
	const y = 0.02
	path := func(ls ...float64) *scenarios.IndexLevels {
		s := scenarios.IndexScenario{}
		for _, l := range ls {
			s.Levels = append(s.Levels, []float64{l})
		}
		return &scenarios.IndexLevels{Indices: []string{"TR"}, Scenarios: []scenarios.IndexScenario{s}, LayoutFile: "test"}
	}
	ctx := CreditingContext{Scenario: 1}
	year := make([]float64, 13)
	for i := range year {
		year[i] = 1000 + 100*float64(i)/12
	}
	got, err := ScenarioIndexReturns{Levels: path(year...), DividendYield: y}.TermReturn(ctx, 0, 12, 1)
	if want := 1.1*0.98 - 1; err != nil || !near(got, want, 1e-14) {
		t.Errorf("point to point: %v (%v), want %v", got, err, want)
	}
	got, err = ScenarioIndexReturns{Levels: path(year...), DividendYield: y, ToDate: 0.01}.TermReturn(ctx, 0, 12, 1)
	if want := 1.01*1.1*0.98 - 1; err != nil || !near(got, want, 1e-14) {
		t.Errorf("point to point with a return to date: %v (%v), want %v", got, err, want)
	}
	sum := 0.0
	for i := 1; i <= 12; i++ {
		sum += year[i] * math.Pow(0.98, float64(i)/12)
	}
	got, err = ScenarioIndexReturns{Levels: path(year...), Method: MonthlyAverage, DividendYield: y}.TermReturn(ctx, 0, 12, 1)
	if want := sum/12/1000 - 1; err != nil || !near(got, want, 1e-14) {
		t.Errorf("monthly average: %v (%v), want %v", got, err, want)
	}
	d := math.Pow(0.98, 1.0/12)
	got, err = MonthlySumReturns{Levels: path(1000, 1020, 1000), MonthlyCap: []float64{0.05}, DividendYield: y}.TermReturn(ctx, 0, 2, 1)
	if want := math.Min(0.05, 1.02*d-1) + (1000.0/1020*d - 1); err != nil || !near(got, want, 1e-15) {
		t.Errorf("monthly sum: %v (%v), want %v", got, err, want)
	}
	// No yield: the price index's returns, as before.
	got, _ = ScenarioIndexReturns{Levels: path(year...)}.TermReturn(ctx, 0, 12, 1)
	if !near(got, 0.1, 1e-14) {
		t.Errorf("no yield: %v, want 0.1", got)
	}
}
