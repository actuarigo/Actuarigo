package reserves

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The prescribed rate calculators (us_stat_rates.go) against Appendix A's
// examples R2–R7, P11 and P12 (the US statutory spec's
// appendix_a_worked_examples.md; reference arithmetic in
// oracles/appendix_a_rates.py and appendix_a_payout.py). The published
// series are fixtures under testdata/us_stat/, never engine defaults.

const usStatRatesDir = "../testdata/us_stat"

// pctBP is a percent text ("4.25") as whole basis points.
func pctBP(t *testing.T, s string) BP {
	t.Helper()
	x, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("bad percent %q", s)
	}
	x.Mul(x, big.NewRat(100, 1))
	if !x.IsInt() {
		t.Fatalf("%q%% is not whole basis points", s)
	}
	return BP(x.Num().Int64())
}

// pctRaw is a percent text ("4.22", "2.62017") as an exact Raw.
func pctRaw(t *testing.T, s string) Raw {
	t.Helper()
	x, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("bad percent %q", s)
	}
	x.Mul(x, big.NewRat(100*rawPerBP, 1))
	if !x.IsInt() {
		t.Fatalf("%q%% is finer than Raw", s)
	}
	return Raw(x.Num().Int64())
}

func bpPtr(b BP) *BP { return &b }

func loadSeries(t *testing.T, name string) *RateSeries {
	t.Helper()
	s, err := LoadRateSeries(filepath.Join(usStatRatesDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func moodysAverages(t *testing.T) map[int]RateAverages {
	t.Helper()
	a, err := loadSeries(t, "moodys_june30.csv").Averages("moodys_12m", "moodys_36m")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func mustYear(t *testing.T, s *RateSeries, y int, col string) BP {
	t.Helper()
	v, err := s.Year(y, col)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

var lifeCols = [3]string{"le10", "10to20", "gt20"}

func TestUSStatRatesRound(t *testing.T) {
	cases := []struct {
		raw  string
		step BP
		tie  TieRule
		want string
	}{
		{"3.875", 25, TieHalfUp, "4.00"},
		{"3.875", 25, TieHalfDown, "3.75"},
		{"3.875", 25, TieHalfEven, "4.00"},
		{"4.375", 25, TieHalfEven, "4.50"},
		{"4.125", 25, TieHalfEven, "4.00"},
		{"3.87499", 25, TieHalfUp, "3.75"},
		{"3.87501", 25, TieHalfDown, "4.00"},
		{"-0.125", 25, TieHalfUp, "0.00"},
		{"-0.125", 25, TieHalfDown, "-0.25"},
		{"-0.10", 25, TieHalfDown, "0.00"},
		{"4.62", 5, TieHalfUp, "4.60"},
		{"3.769", 1, TieHalfUp, "3.77"},
	}
	for _, c := range cases {
		if got := Round(pctRaw(t, c.raw), c.step, c.tie); got != pctBP(t, c.want) {
			t.Errorf("Round(%s%%, %d bp, %s) = %v, want %s%%", c.raw, c.step, c.tie, got, c.want)
		}
	}
	if _, err := ParseTieRule("nearest"); err == nil {
		t.Error("ParseTieRule accepted an unknown rule")
	}
}

// R2: 2026 issues; the ≤10 band moves on a difference of exactly 0.50%.
func TestUSStatR2LifeValuationRate2026(t *testing.T) {
	a12, a36 := pctBP(t, "5.59"), pctBP(t, "5.44")
	prior := [3]string{"3.75", "3.75", "3.50"}
	raw := [3]string{"4.22000", "4.09800", "3.85400"}
	rounded := [3]string{"4.25", "4.00", "3.75"}
	final := [3]string{"4.25", "3.75", "3.50"}
	sticks := [3]bool{false, true, true}
	for b := LifeBand10OrLess; b <= LifeBandOver20; b++ {
		if got := LifeValuationRaw(a12, a36, b); got != pctRaw(t, raw[b]) {
			t.Errorf("band %d raw %v, want %s%%", b, got, raw[b])
		}
		if got := Round(LifeValuationRaw(a12, a36, b), 25, TieHalfDown); got != pctBP(t, rounded[b]) {
			t.Errorf("band %d rounded %v, want %s%%", b, got, rounded[b])
		}
		r, s := LifeValuationRate(a12, a36, b, pctBP(t, prior[b]), TieHalfDown)
		if r != pctBP(t, final[b]) || s != sticks[b] {
			t.Errorf("band %d: %v sticks %v, want %s%% sticks %v", b, r, s, final[b], sticks[b])
		}
	}
}

// R3: 2013 (all bands move; 10–20 is a second exact-0.50 boundary) and 1982
// (reference rate above 9%, the half-weight term).
func TestUSStatR3LifeValuationRatePriorYears(t *testing.T) {
	cases := []struct {
		a12, a36   string
		prior, raw [3]string
		final      [3]string
	}{
		{"4.55", "5.22", [3]string{"4.50", "4.25", "4.00"}, [3]string{"3.77500", "3.69750", "3.54250"}, [3]string{"3.75", "3.75", "3.50"}},
		{"13.71", "11.57", [3]string{"4.50", "4.50", "4.50"}, [3]string{"6.64250", "6.27825", "5.54975"}, [3]string{"6.75", "6.25", "5.50"}},
	}
	for _, c := range cases {
		a12, a36 := pctBP(t, c.a12), pctBP(t, c.a36)
		for b := LifeBand10OrLess; b <= LifeBandOver20; b++ {
			if got := LifeValuationRaw(a12, a36, b); got != pctRaw(t, c.raw[b]) {
				t.Errorf("%s/%s band %d raw %v, want %s%%", c.a12, c.a36, b, got, c.raw[b])
			}
			r, s := LifeValuationRate(a12, a36, b, pctBP(t, c.prior[b]), TieHalfDown)
			if r != pctBP(t, c.final[b]) || s {
				t.Errorf("%s/%s band %d: %v sticks %v, want %s%% moving", c.a12, c.a36, b, r, s, c.final[b])
			}
		}
	}
}

// R4: the series 1982–2026 from the 1981 seed against NY Table A.
func TestUSStatR4LifeValuationSeries(t *testing.T) {
	avg := moodysAverages(t)
	ny := loadSeries(t, "ny_table_a_series.csv")
	seed := LifeSeed{Year: 1981, Rates: LifeRates{450, 450, 450}}
	type cell struct {
		year int
		band DurationBand
		got  BP
	}
	run := func(tie TieRule) (diff []cell, ties []cell) {
		years, err := LifeValuationSeries(seed, avg, tie)
		if err != nil {
			t.Fatal(err)
		}
		if len(years) != 45 || years[0].Year != 1982 || years[44].Year != 2026 {
			t.Fatalf("series runs %d years from %d", len(years), years[0].Year)
		}
		for _, y := range years {
			for b := LifeBand10OrLess; b <= LifeBandOver20; b++ {
				if isTie(y.Raw[b], 25) {
					ties = append(ties, cell{y.Year, b, BP(y.Raw[b] / 100)}) // Raw/100: hundredths of a bp
				}
				if want := mustYear(t, ny, y.Year, "val_"+lifeCols[b]); y.Rates[b] != want {
					diff = append(diff, cell{y.Year, b, y.Rates[b]})
				}
			}
		}
		return diff, ties
	}
	diff, ties := run(TieHalfDown)
	if len(diff) != 0 {
		t.Errorf("half down: %d of 135 cells differ from NY Table A: %v", len(diff), diff)
	}
	wantTies := []cell{{2011, LifeBand10OrLess, 43750}, {2025, LifeBand10OrLess, 38750}}
	if fmt.Sprint(ties) != fmt.Sprint(wantTies) {
		t.Errorf("ties met %v, want %v", ties, wantTies)
	}
	for _, tie := range []TieRule{TieHalfUp, TieHalfEven} {
		diff, _ = run(tie)
		want := []cell{{2025, LifeBand10OrLess, 400}, {2026, LifeBand10OrLess, 400}}
		if fmt.Sprint(diff) != fmt.Sprint(want) {
			t.Errorf("%s: cells differing from NY %v, want %v (NY 3.75 and 4.25)", tie, diff, want)
		}
	}
}

// R5: life nonforfeiture rate, 125% of the valuation rate.
func TestUSStatR5LifeNonforfeitureRate(t *testing.T) {
	for i, c := range []struct{ val, want string }{{"4.25", "5.25"}, {"3.75", "4.75"}, {"3.50", "4.50"}} {
		if got := LifeNonforfeitureRate(pctBP(t, c.val), TieHalfUp, nil); got != pctBP(t, c.want) {
			t.Errorf("2026 band %d: %v, want %s%%", i, got, c.want)
		}
	}
	if got := LifeNonforfeitureRate(300, TieHalfUp, nil); got != 375 {
		t.Errorf("2021 >20 no floor: %v, want 3.75%%", got)
	}
	if got := LifeNonforfeitureRate(300, TieHalfUp, bpPtr(400)); got != 400 {
		t.Errorf("2021 >20 4%% floor: %v, want 4.00%%", got)
	}
	if got := LifeNonforfeitureRate(350, TieHalfDown, nil); got != 425 {
		t.Errorf("2026 >20 ties down: %v, want 4.25%%", got)
	}
	ny := loadSeries(t, "ny_table_a_series.csv")
	ys, err := ny.Years()
	if err != nil {
		t.Fatal(err)
	}
	n, ties := 0, 0
	for _, y := range ys {
		for _, c := range lifeCols {
			val := mustYear(t, ny, y, "val_"+c)
			if isTie(RawBP(val)*5/4, 25) {
				ties++
			}
			n++
			if got, want := LifeNonforfeitureRate(val, TieHalfUp, nil), mustYear(t, ny, y, "nf_"+c); got != want {
				t.Errorf("%d %s: %v, NY %v", y, c, got, want)
			}
		}
	}
	if n != 138 || ties != 41 {
		t.Errorf("checked %d cells with %d ties, want 138 and 41", n, ties)
	}
}

var annuityCols = [4]string{"le5", "5to10", "10to20", "gt20"}

// nyAnnuityInput is the input for one cell of NY Tables D–H.
func nyAnnuityInput(table string, plan AnnuityPlan, band AnnuityDurationBand, a RateAverages, tie TieRule) AnnuityRateInput {
	in := AnnuityRateInput{Plan: plan, Band: band, Basis: IssueYearBasis, CashSettlement: true,
		FuturePremiumGuarantee: true, Ref12: a.M12, Ref36: a.M36, Tie: tie}
	switch table {
	case "E":
		in.FuturePremiumGuarantee = false
	case "F":
		in.Plan, in.CashSettlement = PlanA, false
	case "G":
		in.Basis = ChangeInFundBasis
	case "H":
		in.Basis, in.FuturePremiumGuarantee = ChangeInFundBasis, false
	}
	return in
}

// R6: annuity and GIC valuation rates, and SPIA.
func TestUSStatR6AnnuityValuationRate(t *testing.T) {
	avg := moodysAverages(t)
	a25 := avg[2025]
	cells := []struct {
		table string
		plan  AnnuityPlan
		band  AnnuityDurationBand
		raw   string
		want  string
	}{
		{"D", PlanA, AnnuityBand5OrLess, "5.0720", "5.00"},
		{"D", PlanA, AnnuityBand10To20, "4.5860", "4.50"},
		{"D", PlanC, AnnuityBandOver20, "3.8540", "3.75"},
		{"E", PlanA, AnnuityBand5OrLess, "5.2015", "5.25"},
		{"F", PlanA, AnnuityBandOver20, "4.1655", "4.25"},
		{"G", PlanB, AnnuityBand10To20, "4.9425", "5.00"},
		{"H", PlanC, AnnuityBandOver20, "4.1655", "4.25"},
	}
	for _, c := range cells {
		in := nyAnnuityInput(c.table, c.plan, c.band, a25, TieHalfDown)
		if got := AnnuityValuationRaw(&in); got != pctRaw(t, c.raw) {
			t.Errorf("2025 %s %c band %d raw %v, want %s%%", c.table, c.plan, c.band, got, c.raw)
		}
		if got := AnnuityValuationRate(in); got != pctBP(t, c.want) {
			t.Errorf("2025 %s %c band %d: %v, want %s%%", c.table, c.plan, c.band, got, c.want)
		}
	}

	spia := loadSeries(t, "ny_table_c.csv")
	wantSPIA := []string{"4.25", "4.00", "4.50", "4.00", "4.00", "3.75", "3.75", "4.00"}
	for i, y := 0, 2012; y <= 2019; i, y = i+1, y+1 {
		got := SPIARate(avg[y].M12, TieHalfUp)
		if got != pctBP(t, wantSPIA[i]) || got != mustYear(t, spia, y, "spia") {
			t.Errorf("SPIA %d: %v, want %s%%", y, got, wantSPIA[i])
		}
	}

	// The grid: 27 plan rows, 108 cells.
	type gridFile struct {
		name   string
		tables []string
		years  []int
	}
	files := []gridFile{
		{"ny_tables_d_e_f.csv", []string{"D", "E", "F"}, []int{2023, 2024, 2025}},
		{"ny_tables_g_h.csv", []string{"G", "H"}, []int{2025}},
	}
	grid := func(tie TieRule) (n int, diff []string) {
		for _, f := range files {
			s := loadSeries(t, f.name)
			for _, y := range f.years {
				for _, table := range f.tables {
					plans := []AnnuityPlan{PlanA, PlanB, PlanC}
					if table == "F" {
						plans = []AnnuityPlan{PlanA}
					}
					for _, p := range plans {
						for b := AnnuityBand5OrLess; b <= AnnuityBandOver20; b++ {
							col := fmt.Sprintf("%s_%c_%s", table, p, annuityCols[b])
							if table == "F" {
								col = "F_" + annuityCols[b]
							}
							n++
							got := AnnuityValuationRate(nyAnnuityInput(table, p, b, avg[y], tie))
							if want := mustYear(t, s, y, col); got != want {
								diff = append(diff, fmt.Sprintf("%d %s %v (NY %v)", y, col, got, want))
							}
						}
					}
				}
			}
		}
		return n, diff
	}
	if n, diff := grid(TieHalfDown); n != 108 || len(diff) != 0 {
		t.Errorf("half down: %d cells, differing %v; want 108 and none", n, diff)
	}
	want := []string{"2024 D_B_10to20 4.00% (NY 3.75%)", "2024 E_A_gt20 4.00% (NY 3.75%)", "2024 E_C_10to20 4.00% (NY 3.75%)"}
	if _, diff := grid(TieHalfUp); fmt.Sprint(diff) != fmt.Sprint(want) {
		t.Errorf("half up: differing %v, want %v", diff, want)
	}
	// Table D 2024 Plan B 10–20: 3.875% exactly, 4.00 half up (documents the tie).
	in := nyAnnuityInput("D", PlanB, AnnuityBand10To20, avg[2024], TieHalfUp)
	if raw := AnnuityValuationRaw(&in); raw != pctRaw(t, "3.875") {
		t.Errorf("D 2024 B 10-20 raw %v, want 3.875%%", raw)
	}
	if got := AnnuityValuationRate(in); got != 400 {
		t.Errorf("D 2024 B 10-20 half up: %v, want 4.00%%", got)
	}
	bad := AnnuityRateInput{Plan: 'D', Band: 7, Basis: "yearly", Tie: "nearest"}
	if err := bad.Check(); err == nil || strings.Count(err.Error(), "\n") != 3 {
		t.Errorf("Check: %v, want four errors", err)
	}
}

// R7: Model 805 nonforfeiture rate. The floor is a required argument, so a
// call with no floor does not compile.
func TestUSStatR7Model805Rate(t *testing.T) {
	cmts := []string{"4.62", "4.27", "4.22", "4.00", "2.33", "2.10", "1.38", "1.20", "0.50", "4.00", "2.33"}
	extra := []string{"0", "0", "0", "0", "0", "0", "0", "0", "0", "1.00", "1.00"}
	low := []string{"3.00", "3.00", "2.95", "2.75", "1.10", "0.85", "0.15", "0.15", "0.15", "1.75", "0.15"}
	one := []string{"3.00", "3.00", "2.95", "2.75", "1.10", "1.00", "1.00", "1.00", "1.00"}
	for i, c := range cmts {
		if got := Model805Rate(pctBP(t, c), 15, pctBP(t, extra[i])); got != pctBP(t, low[i]) {
			t.Errorf("row %d CMT %s%% 0.15%% floor: %v, want %s%%", i+1, c, got, low[i])
		}
		if i < len(one) {
			if got := Model805Rate(pctBP(t, c), 100, 0); got != pctBP(t, one[i]) {
				t.Errorf("row %d CMT %s%% 1%% floor: %v, want %s%%", i+1, c, got, one[i])
			}
		}
	}
}

// P11: the published 2 March 2018 VM-V SPIA example.
func TestUSStatP11VMVRate(t *testing.T) {
	r, s, d, e := pctRaw(t, "2.62017"), pctRaw(t, "1.29698"), pctRaw(t, "0.29670"), pctRaw(t, "0.25")
	if got := VMVRaw(r, s, d, e); got != pctRaw(t, "3.37045") {
		t.Errorf("non-jumbo raw %v, want 3.37045%%", got)
	}
	if got := VMVRate(r, s, d, e); got != 325 {
		t.Errorf("non-jumbo %v, want 3.25%%", got)
	}
	if got := VMVJumboRate(pctRaw(t, "3.481"), pctRaw(t, "4.256"), pctRaw(t, "3.968")); got != 377 {
		t.Errorf("jumbo %v, want 3.77%%", got)
	}
	for _, c := range []struct{ x, want string }{{"3.375", "3.50"}, {"3.12499", "3.00"}, {"3.625", "3.75"}} {
		if got := VMVRate(pctRaw(t, c.x), 0, 0, 0); got != pctBP(t, c.want) {
			t.Errorf("%s%% -> %v, want %s%%", c.x, got, c.want)
		}
	}
}

// P12: VM-V buckets a–n on the default readings.
func TestUSStatP12VMVBucket(t *testing.T) {
	cases := []struct {
		id     string
		lc     bool
		age    int
		months int
		rp     int
		bucket byte
	}{
		{"a", true, 68, 1, 0, 'D'},
		{"b", true, 75, 12, 1, 'C'},
		{"c", true, 92, 1, 0, 'A'},
		{"d", true, 85, 120, 10, 'B'},
		{"e", true, 92, 84, 7, 'B'},
		{"f", true, 72, 240, 20, 'D'},
		{"g", true, 85, 156, 13, 'C'},
		{"h", true, 78, 12, 1, 'C'},
		{"i", false, 0, 144, 12, 'C'},
		{"j", false, 0, 65, 5, 'A'},
		{"k", false, 0, 66, 6, 'B'},
		{"l", true, 55, 120, 10, 'D'},
		{"m", true, 72, 96, 8, 'C'},
		{"n", true, 82, 36, 3, 'B'},
	}
	var got strings.Builder
	for _, c := range cases {
		rp, b := VMVBucket(c.lc, VMVBucketAge([]int{c.age}, c.months/12, VMVAgeReading{}), c.months, TieHalfUp)
		if rp != c.rp || b != c.bucket {
			t.Errorf("%s: RP %d bucket %c, want %d %c", c.id, rp, b, c.rp, c.bucket)
		}
		got.WriteByte(b)
	}
	if got.String() != "DCABBDCCCABDCB" {
		t.Errorf("buckets %s", got.String())
	}

	t.Run("readings", func(t *testing.T) {
		if rp, b := VMVBucket(false, 0, 66, TieHalfDown); rp != 5 || b != 'A' {
			t.Errorf("k half down: RP %d bucket %c, want 5 A", rp, b)
		}
		at := VMVAgeReading{AtFirstPayment: true}
		for _, c := range []struct {
			issue, defer_ int
			want          byte
		}{{55, 10, 'D'}, {72, 8, 'B'}, {82, 3, 'B'}} {
			age := VMVBucketAge([]int{c.issue}, c.defer_, at)
			if _, b := VMVBucket(true, age, c.defer_*12, TieHalfUp); b != c.want {
				t.Errorf("DIA issue %d, age at first payment %d: bucket %c, want %c", c.issue, age, b, c.want)
			}
		}
		lives := []int{81, 77}
		if _, b := VMVBucket(true, VMVBucketAge(lives, 0, VMVAgeReading{}), 12, TieHalfUp); b != 'C' {
			t.Errorf("joint, younger age: bucket %c, want C", b)
		}
		if _, b := VMVBucket(true, VMVBucketAge(lives, 0, VMVAgeReading{JointOlder: true}), 12, TieHalfUp); b != 'B' {
			t.Errorf("joint, older age: bucket %c, want B", b)
		}
	})
}

func TestUSStatRatesLoadRateSeries(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	s, err := LoadRateSeries(write("q.csv", "\xef\xbb\xbf# comment\nquarter,bucket_a,bucket_b\n2018Q1, 0.0375,0.04\n2018Q2,-0.0001,1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.Value("2018Q1", "bucket_a"); err != nil || v != 375 {
		t.Errorf("2018Q1 bucket_a = %v, %v", v, err)
	}
	if v, _ := s.Value("2018Q2", "bucket_b"); v != 10000 {
		t.Errorf("2018Q2 bucket_b = %v", v)
	}
	if _, err := s.Years(); err == nil {
		t.Error("Years on a quarter series")
	}
	if _, err := s.Value("2018Q3", "bucket_a"); err == nil {
		t.Error("missing quarter")
	}
	for name, text := range map[string]string{
		"decimals":  "year,r\n2020,0.03755\n",
		"nan":       "year,r\n2020,NaN\n",
		"inf":       "year,r\n2020,+Inf\n",
		"percent":   "year,r\n2020,5.59\n",
		"word":      "year,r\n2020,abc\n",
		"empty":     "year,r\n2020,\n",
		"dup year":  "year,r\n2020,0.01\n2020,0.02\n",
		"bad year":  "year,r\n20x0,0.01\n",
		"bad key":   "date,r\n2020,0.01\n",
		"dup col":   "year,r,r\n2020,0.01,0.02\n",
		"no rows":   "year,r\n",
		"no column": "year\n2020\n",
		"short row": "year,r,s\n2020,0.01\n",
		"nothing":   "# only a comment\n",
	} {
		if _, err := LoadRateSeries(write(strings.ReplaceAll(name, " ", "_")+".csv", text)); err == nil {
			t.Errorf("%s: loaded", name)
		} else if name == "decimals" && !strings.Contains(err.Error(), "more than 4 decimal places") {
			t.Errorf("decimals: %v", err)
		} else if name == "nan" && !strings.Contains(err.Error(), "finite number") {
			t.Errorf("nan: %v", err)
		}
	}
}

// No function in us_stat_rates.go rounds through float64 (USL01 rule 6):
// the file names neither float type nor the math package.
func TestUSStatRatesNoFloatRounding(t *testing.T) {
	src, err := os.ReadFile("us_stat_rates.go")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`(?m)//.*$`).ReplaceAllString(string(src), "")
	for _, banned := range []string{"float64", "float32", `"math"`, "math.", "strconv.ParseFloat"} {
		if strings.Contains(code, banned) {
			t.Errorf("us_stat_rates.go uses %s", banned)
		}
	}
}
