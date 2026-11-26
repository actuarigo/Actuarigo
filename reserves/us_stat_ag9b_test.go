package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Appendix A's AG IX-B examples P14, P15, P16 (the US statutory spec's
// appendix_a_worked_examples.md; us_stat/oracles/appendix_a_payout.py
// prints the arithmetic), on the illustrative Plan Type A table of P15
// (testdata/us_stat/ag9b_plan_a.csv): 5.25% to 5 years, 5.00% to 10, 4.75%
// to 20, 4.25% over 20.

// ag9bBand is a spia band with valuation_rate 5.25% (the immediate rate),
// deferred_valuation_rate the Plan Type A table, and options.
func ag9bBand(t *testing.T, options string) *usStatBand {
	t.Helper()
	table := "rate_tables:\n  plan_a: " + mustAbs(t, "../testdata/us_stat/ag9b_plan_a.csv") + "\n"
	return loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.0525}, deferred_valuation_rate: {table: plan_a}", options, table))
}

// lumps parses lump_sums text.
func lumps(t *testing.T, s string) *projection.LumpSchedule {
	t.Helper()
	ls, err := projection.ParseLumpSums(s)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

// balloonText is 40,000 at the end of every fifth year to year n.
func balloonText(n int, life bool) string {
	var parts []string
	for k := 5; k <= n; k += 5 {
		e := fmt.Sprintf("%d:40000", 12*k)
		if life {
			e += ":life"
		}
		parts = append(parts, e)
	}
	return strings.Join(parts, ";")
}

// certainMP is n years certain of payment a year, annual immediate, issued
// on the date given, with lump sums (text, "" for none).
func certainMP(t *testing.T, id string, n int, payment float64, ls string, issue time.Time) projection.ModelPoint {
	mp := payoutMP(assumptions.Male, 45)
	mp.ID, mp.IssueDate = id, issue
	a := &mp.Annuity
	a.Form, a.CertainYears, a.Payment = projection.AnnuityCertain, n, payment
	if ls != "" {
		a.LumpSums = lumps(t, ls)
	}
	return mp
}

var jan2026 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func valueBlocks(t *testing.T, mp projection.ModelPoint, band *usStatBand, blocks *ag9bBlocks) *payoutValues {
	t.Helper()
	pv, err := valuePayoutBlocks(&mp, band, nil, blocks)
	if err != nil {
		t.Fatal(err)
	}
	return pv
}

// P15: the split method; durations are just after that year's payments.
func TestUSStatP15Split(t *testing.T) {
	band := ag9bBand(t, "{ag9b_method: split}")
	mp := certainMP(t, "P15", 20, 10000, balloonText(20, false), jan2026)
	pv := value(t, mp, band)
	if pv.ag9.immediate || pv.ag9b == nil || pv.ag9b.method != ag9bSplit {
		t.Fatalf("P15: %s; AG IX-B %+v", pv.ag9.describe(), pv.ag9b)
	}
	rel(t, "P15 reserve at issue", pv.at(stPrimary, 0), 213302.192694, 1e-9)
	rel(t, "P15 duration 5", pv.after(stPrimary, 60), 178495.719846, 1e-9)
	rel(t, "P15 duration 7", pv.after(stPrimary, 84), 176566.567272, 1e-9)
	rel(t, "P15 duration 10", pv.after(stPrimary, 120), 133154.178443, 1e-9)

	// Life-contingent: male 45, 2012 IAR from 2026, every payment contingent.
	lb := ag9bBand(t, "{ag9b_method: split, mortality_improvement: {scale: "+mustAbs(t, scaleG2)+", base_year: 2012}}")
	lc := payoutMP(assumptions.Male, 45)
	lc.Annuity.Form, lc.Annuity.TemporaryYears = projection.AnnuityTemporary, 20
	lc.Annuity.LumpSums = lumps(t, balloonText(20, true))
	rel(t, "P15 life-contingent at issue", value(t, lc, lb).at(stPrimary, 0), 209427.763950, 1e-8)
}

// P16: graded interest, level 5.25% (guarantee duration issue to the first
// payment), 4.25% after year 20, cap 6.0375%.
func TestUSStatP16Graded(t *testing.T) {
	band := ag9bBand(t, "{ag9b_method: graded}")
	// Case A: 10,000 a year for 30 years plus 40,000 every fifth year.
	a := value(t, certainMP(t, "A", 30, 10000, balloonText(30, false), jan2026), band)
	if a.ag9b == nil || a.ag9b.method != ag9bGraded || a.ag9b.capped {
		t.Fatalf("case A: %+v", a.ag9b)
	}
	absTol(t, "case A X", a.ag9b.x, 0.053470924895, 1e-10)
	rel(t, "case A PV at issue (PV(0))", a.at(stPrimary, 0), 257078.915104, 1e-9)
	rel(t, "case A reserve at 5", a.after(stPrimary, 60), 237923.309746, 1e-8)
	rel(t, "case A reserve at 10", a.after(stPrimary, 120), 213068.602593, 1e-8)
	rel(t, "case A reserve at 20", a.after(stPrimary, 240), 138975.122927, 1e-8)
	// Case B: 2,000 a year for 5 years plus 200,000 at year 45: the cap binds.
	bmp := certainMP(t, "B", 5, 2000, "540:200000", jan2026)
	b := value(t, bmp, band)
	if b.ag9b == nil || !b.ag9b.capped {
		t.Fatalf("case B: %+v", b.ag9b)
	}
	absTol(t, "case B uncapped X", b.ag9b.xSolved, 0.064408502882, 1e-10)
	absTol(t, "case B X used", b.ag9b.x, 0.060375, 1e-10)
	rel(t, "case B reserve at 0", b.at(stPrimary, 0), 30290.673727, 1e-8)
	rel(t, "case B reserve at 10", b.after(stPrimary, 120), 39312.766279, 1e-8)
	rel(t, "case B reserve at 40", b.after(stPrimary, 480), 162423.803960, 1e-8)

	// The graded reserve is at least the level at every duration after
	// issue (it is the greater, state by state).
	for name, pv := range map[string]*payoutValues{"A": a, "B": b} {
		mp := certainMP(t, name, 30, 10000, balloonText(30, false), jan2026)
		if name == "B" {
			mp = bmp
		}
		c, err := preparePayout(&mp, band)
		if err != nil {
			t.Fatal(err)
		}
		lv := c.values(c.q1, c.q2, 0.0525, nil)
		for m := 1; m < c.months; m++ {
			if pv.at(stPrimary, m) < lv.at(stPrimary, m)-1e-9 {
				t.Fatalf("case %s month %d: reserve %v below the level %v", name, m, pv.at(stPrimary, m), lv.at(stPrimary, m))
			}
		}
	}

	// Regression: the guarantee duration is issue to the first payment
	// (¶6(b)(i)), not issue to the last payment, which would make the level
	// rate 4.25%, X = 4.25% and the method idle.
	if math.Abs(a.ag9b.level-0.0525) > 1e-15 || math.Abs(a.ag9b.x-0.0425) < 1e-6 {
		t.Errorf("case A: level %v, X %v: the guarantee duration to the last payment is not the reading", a.ag9b.level, a.ag9b.x)
	}
}

// p14Book is P14's contracts: annual payments on the anniversaries of their
// issue date (issue years by contract name).
func p14Book(t *testing.T, issue map[string]int) []projection.ModelPoint {
	at := func(id string) time.Time {
		y := 2026
		if v, ok := issue[id]; ok {
			y = v
		}
		return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	// C: 2,000 in year 1 growing 20% a year to year 10, then level to year
	// 20: 2,000 a year with the growth as lump sums.
	var growth []string
	for k := 2; k <= 20; k++ {
		growth = append(growth, fmt.Sprintf("%d:%v", 12*k, 2000*math.Pow(1.2, float64(min(k-1, 9)))-2000))
	}
	cs := strings.Join(growth, ";")
	return []projection.ModelPoint{
		certainMP(t, "A", 20, 10000, "", at("A")),
		certainMP(t, "B", 20, 5000, "", at("B")),
		certainMP(t, "C", 20, 2000, cs, at("C")),
		certainMP(t, "C'", 20, 2000, cs, at("C'")),
		certainMP(t, "D", 20, 10000, balloonText(20, false), at("D")),
		certainMP(t, "E", 4, 3000, "", at("E")),
	}
}

// blocksOf runs the in-force pass over the contracts named.
func blocksOf(t *testing.T, band string, mps []projection.ModelPoint, names ...string) (*USStat, *ag9bBlocks) {
	t.Helper()
	b, err := loadUSStatBasis(payoutBasisFile(t, "{fixed: 0.0525}, deferred_valuation_rate: {table: plan_a}", band,
		"rate_tables:\n  plan_a: "+mustAbs(t, "../testdata/us_stat/ag9b_plan_a.csv")+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	u := &USStat{basis: b, product: projection.ProductSPIA, blocks: &ag9bBlocks{}}
	if !u.wantsBlocks() {
		t.Fatal("a band with ag9b_method wants blocks")
	}
	for _, mp := range mps {
		for _, n := range names {
			if mp.ID == n {
				u.observe(&mp)
			}
		}
	}
	u.blocks.finish()
	if u.wantsBlocks() {
		t.Fatal("blocks wanted after finish")
	}
	return u, u.blocks
}

func checkBlock(t *testing.T, blocks *ag9bBlocks, year int, worst float64, worstYear int, passes bool) {
	t.Helper()
	r := blocks.lookup(blockKey{band: "S", year: year})
	if r == nil {
		t.Fatalf("no block for issue year %d", year)
	}
	if math.Abs(r.worst-worst) > 1e-6 || r.worstYear != worstYear || r.passes != passes {
		t.Errorf("issue year %d: worst %.6f in %d, passes %v; want %.6f in %d, %v", year, r.worst, r.worstYear, r.passes, worst, worstYear, passes)
	} else {
		t.Logf("issue year %d: worst %.6f in calendar %d (want %.6f, |diff| %.1e ≤ 1e-6), passes %v", year, r.worst, r.worstYear, worst, math.Abs(r.worst-worst), r.passes)
	}
}

// P14: the block test, every contract issued 1 January (contract and
// calendar years coincide: payment k in calendar year issue year + k),
// before mortality.
func TestUSStatP14BlockTest(t *testing.T) {
	book := p14Book(t, nil)
	opts := "{ag9b_method: split}"
	_, b1 := blocksOf(t, opts, book, "A", "B", "C", "E")
	checkBlock(t, b1, 2026, 1.072879, 2036, true)
	if r := b1.lookup(blockKey{"S", 2026}); r.counted != 3 || r.left != 1 || r.allPass {
		t.Errorf("block 1: %d counted, %d left out (E, 4 years), every contract passes %v", r.counted, r.left, r.allPass)
	}
	_, b2 := blocksOf(t, opts, book, "A", "B", "C", "D", "E")
	checkBlock(t, b2, 2026, 2.429969, 2031, false)
	_, b3 := blocksOf(t, opts, book, "A", "C", "C'")
	checkBlock(t, b3, 2026, 1.126469, 2036, false)

	// C fails alone, and in block 1 (which passes) keeps the immediate rate.
	c := book[2]
	pv := valueBlocks(t, c, ag9bBand(t, opts), b1)
	if pv.ag9.immediate || pv.ag9b == nil || pv.ag9b.method != "" || pv.rate != 0.0525 {
		t.Errorf("C in a passing block: immediate %v, %+v, rate %v", pv.ag9.immediate, pv.ag9b, pv.rate)
	}
	// In block 3 (which fails) it takes the method; C's periodic payments
	// pass on their own, so the split.
	pv = valueBlocks(t, c, ag9bBand(t, opts), b3)
	if pv.ag9b == nil || pv.ag9b.method != ag9bSplit || pv.ag9b.block != "fails" {
		t.Errorf("C in a failing block: %+v", pv.ag9b)
	}

	// Two issue years: A, B, C in 2026, D in 2027; each its own block, on
	// calendar-year totals. Pooled (the wrong reading) would be 2.400801 in
	// 2032 for all.
	two := p14Book(t, map[string]int{"D": 2027})
	u, bt := blocksOf(t, opts, two, "A", "B", "C", "D")
	checkBlock(t, bt, 2026, 1.072879, 2036, true)
	checkBlock(t, bt, 2027, 5.000000, 2032, false)
	notes := strings.Join(u.blocks.notes(), "\n")
	for _, w := range []string{"AG IX-B block (band S, issued 2026): 3 model points", "worst ratio 1.072879 in calendar year 2036: passes",
		"AG IX-B block (band S, issued 2027): 1 model points", "worst ratio 5.000000 in calendar year 2032: fails"} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes %q lack %q", notes, w)
		}
	}
	if strings.Contains(notes, "2.400801") {
		t.Error("the issue years are pooled")
	}
}

// ag9b_block_mortality after weights each contract's payments by its
// survival: certain payments are as before; life-contingent ones fall.
func TestUSStatAG9BBlockMortality(t *testing.T) {
	gen := "mortality_improvement: {scale: " + mustAbs(t, scaleG2) + ", base_year: 2012}"
	life := payoutMP(assumptions.Male, 65)
	life.ID, life.Annuity.Form, life.Annuity.TemporaryYears = "L", projection.AnnuityTemporary, 20
	book := []projection.ModelPoint{certainMP(t, "A", 20, 10000, "", jan2026), life}
	_, before := blocksOf(t, "{ag9b_method: graded, "+gen+"}", book, "A", "L")
	_, after := blocksOf(t, "{ag9b_method: graded, ag9b_block_mortality: after, "+gen+"}", book, "A", "L")
	rb, ra := before.lookup(blockKey{"S", 2026}), after.lookup(blockKey{"S", 2026})
	// Before: 20,000 a year for 20 years: every ratio is 1.
	if math.Abs(rb.worst-1) > 1e-12 {
		t.Errorf("before: worst %v", rb.worst)
	}
	// After: the life contract's payments fall with survival, so every
	// ratio is below 1.
	if !(ra.worst < 1) || ra.worst < 0.99 {
		t.Errorf("after: worst %v in %d", ra.worst, ra.worstYear)
	}
}

// ag9b_graded_cohort issue_year: the block's issues as one contract issued
// 1 July. One contract issued 1 July is its own cohort: the same X.
func TestUSStatAG9BGradedCohort(t *testing.T) {
	jul := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	mp := certainMP(t, "A", 30, 10000, balloonText(30, false), jul)
	own := value(t, mp, ag9bBand(t, "{ag9b_method: graded}"))
	_, blocks := blocksOf(t, "{ag9b_method: graded, ag9b_graded_cohort: issue_year}", []projection.ModelPoint{mp}, "A")
	co := valueBlocks(t, mp, ag9bBand(t, "{ag9b_method: graded, ag9b_graded_cohort: issue_year}"), blocks)
	if !co.ag9b.cohort {
		t.Fatalf("not the cohort's X: %+v", co.ag9b)
	}
	absTol(t, "cohort X = the contract's", co.ag9b.x, own.ag9b.x, 1e-12)
	rel(t, "cohort reserve at 10", co.after(stPrimary, 120), own.after(stPrimary, 120), 1e-12)
	// Without the in-force pass the contract solves its own.
	if pv := value(t, mp, ag9bBand(t, "{ag9b_method: graded, ag9b_graded_cohort: issue_year}")); pv.ag9b.cohort {
		t.Error("cohort X without blocks")
	}
}

// A failing contract outside AG IX-B (a deferred first payment) takes
// deferred_valuation_rate; a band without ag9b_method is as before.
func TestUSStatAG9BNotApplied(t *testing.T) {
	band := ag9bBand(t, "{ag9b_method: split}")
	dia := certainMP(t, "DIA", 10, 10000, "", jan2026)
	dia.Annuity.FirstPaymentDate = time.Date(2036, 1, 1, 0, 0, 0, 0, time.UTC)
	pv := value(t, dia, band)
	if pv.ag9b == nil || pv.ag9b.eligible || pv.rate != 0.05 {
		t.Errorf("DIA: %+v, rate %v (want deferred_valuation_rate at 10 years, 5to10: 5.00%%)", pv.ag9b, pv.rate)
	}
	plain := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.0525}, deferred_valuation_rate: {fixed: 0.04}", ""))
	p := value(t, certainMP(t, "P15", 20, 10000, balloonText(20, false), jan2026), plain)
	if p.ag9b != nil || p.ag9.immediate || p.rate != 0.04 {
		t.Errorf("no ag9b_method: %+v, immediate %v, rate %v", p.ag9b, p.ag9.immediate, p.rate)
	}
}

func TestUSStatAG9BOptionErrors(t *testing.T) {
	for opts, want := range map[string]string{
		"{ag9b_method: both}":                                    "ag9b_method",
		"{ag9b_block_mortality: after}":                          "read only with options.ag9b_method",
		"{ag9b_method: split, ag9b_graded_cohort: issue_year}":   "read only with options.ag9b_method graded",
		"{ag9b_method: graded, ag9b_block_mortality: sometimes}": "ag9b_block_mortality",
	} {
		if _, err := loadUSStatBasis(payoutBasisFile(t, "{fixed: 0.0525}", opts)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", opts, err, want)
		}
	}
	// AG IX-B needs deferred_valuation_rate for its Plan Type A rates.
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.0525}", "{ag9b_method: graded}"))
	mp := certainMP(t, "A", 30, 10000, balloonText(30, false), jan2026)
	if _, err := valuePayout(&mp, band); err == nil || !strings.Contains(err.Error(), "deferred_valuation_rate") {
		t.Errorf("no deferred_valuation_rate: %v", err)
	}
	// A rate table year may not give le10 with the annuity bands.
	p := filepath.Join(t.TempDir(), "t.csv")
	if err := os.WriteFile(p, []byte("issue_year,duration_band,rate\n2026,le10,0.05\n2026,le5,0.0525\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRateTable("t", p); err == nil || !strings.Contains(err.Error(), "one or the other") {
		t.Errorf("le10 with le5: %v", err)
	}
}

// Through the Basis binders and the engine: the in-force pass, the block
// notes in RecordNotes (bounded), and the reserve of a record.
func TestUSStatAG9BThroughBasis(t *testing.T) {
	table := "rate_tables:\n  plan_a: " + mustAbs(t, "../testdata/us_stat/ag9b_plan_a.csv") + "\n"
	basis := payoutBasisFile(t, "{fixed: 0.0525}, deferred_valuation_rate: {table: plan_a}", "{ag9b_method: split}", table)
	cfg := filepath.Join(filepath.Dir(basis), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: basis.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rb = rb.ForProduct(projection.ProductSPIA).ForLineAssumptions(exp)
	if !rb.WantsBlocks() {
		t.Fatal("WantsBlocks")
	}
	mp := certainMP(t, "P15", 20, 10000, balloonText(20, false), jan2026)
	mp.PolicyCount = 10
	rb.ObserveBlock(&mp)
	rb.FinishBlocks()
	rb.ResetRecordNotes() // the block notes stay
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductSPIA, HorizonMonths: 300, ValuationDate: mp.IssueDate})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb)
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "opening reserve (P15 at issue)", r.Summary.OpeningReserve/10, 213302.192694, 1e-9)
	n := strings.Join(rb.RecordNotes(), "\n")
	for _, w := range []string{"AG IX-B block (band S, issued 2026): 1 model points (10.00 policies)", "fails", "AG IX-B split", "model point P15"} {
		if !strings.Contains(n, w) {
			t.Errorf("record notes %q lack %q", n, w)
		}
	}
	// Bounded: more blocks than yamlx.MaxRecordNotes list that many.
	blocks := &ag9bBlocks{acc: map[blockKey]*blockAcc{}}
	for y := range yamlx.MaxRecordNotes + 3 {
		blocks.acc[blockKey{"S", 1900 + y}] = &blockAcc{totals: map[int]float64{1901 + y: 1}, counted: 1, allPass: true, interval: 12}
	}
	blocks.finish()
	lines := blocks.notes()
	if len(lines) != yamlx.MaxRecordNotes+1 || !strings.Contains(lines[len(lines)-1], "3 more blocks not listed") {
		t.Errorf("%d block lines, last %q", len(lines), lines[len(lines)-1])
	}
}

// Split asked, the periodic payments failing on their own (Appendix A P13
// case f: 10,000 a year for 10 years certain, growing 20% a year): the
// passing part is 10,000 × 1.15^(k−1) at 5.25% (issue to the first
// payment), and each year's step-up above it, 10,000 × (1.2^(k−1) −
// 1.15^(k−1)), a deferred lump sum at the Plan Type A rate for its own
// guarantee duration (k years: 5.25% to 5, 5.00% to 10). The oracle does
// not cover this case; the values are summed here independently.
func TestUSStatAG9BSplitStepUps(t *testing.T) {
	band := ag9bBand(t, "{ag9b_method: split}")
	mp := certainMP(t, "F", 10, 10000, "", jan2026)
	mp.Annuity.COLARate = 0.20
	pv := value(t, mp, band)
	if pv.ag9.immediate || pv.ag9b == nil || pv.ag9b.method != ag9bSplit || pv.ag9b.toGraded || pv.ag9b.stepUps != 9 {
		t.Fatalf("case f: %s; AG IX-B %+v", pv.ag9.describe(), pv.ag9b)
	}
	planA := func(k int) float64 {
		if k <= 5 {
			return 0.0525
		}
		return 0.05
	}
	want := func(T int) float64 { // just after the payment of year T
		s := 0.0
		for k := T + 1; k <= 10; k++ {
			pass := 10000 * math.Pow(1.15, float64(k-1))
			step := 10000*math.Pow(1.2, float64(k-1)) - pass
			s += pass*math.Pow(1.0525, -float64(k-T)) + step*math.Pow(1+planA(k), -float64(k-T))
		}
		return s
	}
	rel(t, "case f split at issue", pv.at(stPrimary, 0), want(0), 1e-12)
	rel(t, "case f split at 5", pv.after(stPrimary, 60), want(5), 1e-12)
	// Not the graded reserve, nor the whole schedule at one rate.
	whole := 0.0
	for k := 1; k <= 10; k++ {
		whole += 10000 * math.Pow(1.2, float64(k-1)) * math.Pow(1.0525, -float64(k))
	}
	if math.Abs(pv.at(stPrimary, 0)-whole) < 1 {
		t.Error("case f valued at 5.25% throughout")
	}
	tally := &ag9Tally{}
	tally.add(&mp, band.name, pv)
	notes := strings.Join(tally.lines(), "\n")
	for _, w := range []string{"not an immediate annuity on AG IX-B split, standard life",
		"model point F: AG IX: not an immediate annuity: a year's payments 1.200000 times the year's before, over 115%",
		"AG IX-B: block unknown (not in the line's in-force pass); split: periodic payments to 115% of the year before at 5.2500%, the step-ups above it in 9 payments and the lump sums as deferred lump sums at their own guarantee durations"} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes %q lack %q", notes, w)
		}
	}
}
