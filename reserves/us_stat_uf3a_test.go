package reserves

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func uf3aContract(t *testing.T, designs ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "guarantees.yaml")
	body := "format_version: 2\nextends: " + mustAbs(t, "../testdata/us_stat/fixture_ulsg.yaml") +
		"\nuniversal_life:\n  secondary_guarantees:\n    - " + strings.Join(designs, "\n    - ") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestULSecondaryGuaranteesHoldGreatest(t *testing.T) {
	const long = "{name: long, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}"
	const short = "{name: short, kind: specified_premium, to_age: 70, specified_premium_annual: 2400, catch_up: not_allowed}"
	const inexpensive = "{name: short, kind: specified_premium, to_age: 70, specified_premium_annual: 300, catch_up: not_allowed}"
	legacyBasis := "../testdata/us_stat/fixture_basis.yaml"
	for _, basis := range []string{legacyBasis, vm20OtherBasis} {
		t.Run(filepath.Base(basis), func(t *testing.T) {
			mp := vm20ULPoint(t, "multiple", assumptions.Male, 45, "2021-02-01", 250000, 5, 55, 3000, 0)
			openingPaid, openingDue, openingShortDue := 12000.0, 6000.0, 1500.0
			mp.UniversalLife.SGPremiumsPaid = []*float64{&openingPaid}
			mp.UniversalLife.SGMinimumDue = []*float64{&openingDue}
			run := func(path string, paid, due []*float64) projection.Result {
				t.Helper()
				mp.UniversalLife.SGPremiumsPaid, mp.UniversalLife.SGMinimumDue = paid, due
				r, err := vm20ULRun(t, path, basis, mp)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			paid, due := mp.UniversalLife.SGPremiumsPaid, mp.UniversalLife.SGMinimumDue
			alone := run(uf3aContract(t, long), paid, due)
			nested := run(uf3aContract(t, long, short), slices.Repeat(paid, 2), slices.Repeat(due, 2))
			if nested.Summary.OpeningReserve != alone.Summary.OpeningReserve || !slices.Equal(nested.Flows.Reserves, alone.Flows.Reserves) {
				t.Fatal("the shorter guarantee with the same funding and premium must leave the longer guarantee's reserve unchanged")
			}
			if !strings.Contains(nested.Summary.ReserveMethod, greatestULGuaranteeNote) {
				t.Errorf("policy reserve method %q", nested.Summary.ReserveMethod)
			}

			// The short guarantee is fully funded at issue of the projection,
			// while the long guarantee's premium balance starts much lower.
			shortPaid := []*float64{&openingPaid}
			shortDue := []*float64{&openingShortDue}
			shortOnly := run(uf3aContract(t, inexpensive), shortPaid, shortDue)
			multiple := run(uf3aContract(t, inexpensive, long), append(slices.Clone(shortPaid), paid...), append(slices.Clone(shortDue), due...))
			shortWins, longWins := 0, 0
			for i, got := range multiple.Flows.Reserves {
				a, b := shortOnly.Flows.Reserves[i], alone.Flows.Reserves[i]
				want := math.Max(a, b)
				ag38Equal(t, "greatest held", got, want, 1e-12)
				if a > b+0.01 {
					shortWins++
				}
				if b > a+0.01 {
					longWins++
				}
			}
			ag38Equal(t, "opening greatest held", multiple.Summary.OpeningReserve, math.Max(shortOnly.Summary.OpeningReserve, alone.Summary.OpeningReserve), 1e-12)
			t.Logf("opening reserve %0.8f, short wins %d months, long wins %d months", multiple.Summary.OpeningReserve, shortWins, longWins)
			if basis == vm20OtherBasis && (shortWins == 0 || longWins == 0) {
				t.Fatal("expected the short and long guarantees to bind at different durations")
			}
			if basis == vm20OtherBasis {
				checkUF3aGuaranteeAnniversaries(t, &multiple)
			}
		})
	}
}

// checkUF3aGuaranteeAnniversaries computes both guarantee legs and the
// shared base separately using the independently typed annual formulas.
func checkUF3aGuaranteeAnniversaries(t *testing.T, result *projection.Result) {
	t.Helper()
	basis, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	mp := &result.ModelPoint
	pb, err := basis.resolve(projection.ProductUL, mp)
	if err != nil {
		t.Fatal(err)
	}
	_, _, q, roll, err := ulContract(&result.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		t.Fatal(err)
	}
	short := newHandULSG(mp.Face, 300, 25, q, ia, ib, roll.roll, handGPTCorridor(45))
	long := newHandULSG(mp.Face, 2400, 45, q, ia, ib, roll.roll, handGPTCorridor(45))
	f := &result.Flows
	shortWins, longWins := 0, 0
	for m, actual := range f.Reserves {
		k := mp.DurationMonths + m + 1
		count := inForceAtEnd(f, m)
		if k%12 != 0 || count <= 0 {
			continue
		}
		year := k / 12
		av := f.AccountValue[m] / count
		fund, ratio := long.d(year, av)
		want := math.Max(fund, f.CashValueEOM[m])
		want = math.Max(want, q[year]/12*math.Max(mp.Face-av, 0))
		parts := [2]float64{}
		for i, term := range []*handULSG{short, long} {
			if year >= term.n {
				continue
			}
			observed := &f.SG.Guarantees[i]
			paid := term.spec*float64(year) + observed.PremiumsPaid[m] - observed.MinimumDue[m]
			parts[i] = term.c(year, paid, ratio)
		}
		if parts[0] > math.Max(parts[1], want) {
			shortWins++
		}
		if parts[1] > math.Max(parts[0], want) {
			longWins++
		}
		want = math.Max(want, math.Max(parts[0], parts[1]))
		ag38Equal(t, "independent anniversary reserve", actual/count, want, 1e-9)
	}
	if shortWins == 0 || longWins == 0 {
		t.Fatalf("independent anniversary winners: short %d, long %d", shortWins, longWins)
	}
	t.Logf("independent anniversary winners: short %d, long %d", shortWins, longWins)
}

// The indexed fund route uses the same guarantee comparison on both
// statutory bases. Set a nonzero option cost to exercise that route.
func TestIULSecondaryGuaranteesHoldGreatest(t *testing.T) {
	const long = "    - {name: long, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"
	const short = "    - {name: short, kind: specified_premium, to_age: 75, specified_premium_annual: 2400, catch_up: not_allowed}\n"
	for _, tc := range []struct{ name, issue string }{{"legacy", "2016-02-01"}, {"vm20", "2021-02-01"}} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.5", "0.5"), iulPricing("0.2"))
			raw, err := os.ReadFile(a)
			if err != nil {
				t.Fatal(err)
			}
			basis, err := os.ReadFile(b)
			if err != nil {
				t.Fatal(err)
			}
			cfg := string(basis)
			switch tc.name {
			case "legacy":
				cfg = strings.Replace(cfg, "method: crvm", "method: crvm, ag38_method: method_i_design_2", 1)
			case "vm20":
				series := mustAbs(t, "../testdata/us_stat/moodys_june30.csv")
				cfg = strings.Replace(cfg, "products:\n", "rate_tables: {moodys: "+series+"}\nproducts:\n", 1)
				cfg = strings.Replace(cfg, "fixed: 0.04", "formula: life_svl, series: moodys, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}", 1)
				cfg = strings.Replace(cfg, "method: crvm", "method: vm20_npr", 1)
			}
			if err := os.WriteFile(b, []byte(cfg), 0o644); err != nil {
				t.Fatal(err)
			}
			mp := iulPoint(t, tc.issue, []string{"FIXED", "PAR1Y"}, []float64{1000, 1000})
			mp.ModalPremium = 9000
			run := func(designs string) projection.Result {
				t.Helper()
				content := string(raw) + "  secondary_guarantees:\n" + designs
				if err := os.WriteFile(a, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
				r, _ := fundProductRun(t, projection.ProductIUL, a, b, mp)
				return r
			}
			shortOnly, longOnly, both := run(short), run(long), run(short+long)
			if both.Flows.FIA.Strategies[1].AV[0] <= 0 || !strings.Contains(both.Summary.ReserveMethod, greatestULGuaranteeNote) {
				t.Fatalf("indexed multiple-guarantee control did not take the intended route: %q", both.Summary.ReserveMethod)
			}
			ag38Equal(t, "indexed opening greatest", both.Summary.OpeningReserve,
				math.Max(shortOnly.Summary.OpeningReserve, longOnly.Summary.OpeningReserve), 1e-12)
			checked := 0
			for i, got := range both.Flows.Reserves {
				a, b := shortOnly.Flows.Reserves[i], longOnly.Flows.Reserves[i]
				if math.Abs(a-b) > 0.01 {
					checked++
				}
				ag38Equal(t, "indexed greatest held", got, math.Max(a, b), 1e-12)
			}
			if checked == 0 {
				t.Fatal("the single-guarantee controls never differed")
			}
			t.Logf("opening largest %.8f, solo results differ at %d months", both.Summary.OpeningReserve, checked)
		})
	}
}

// The credit on an anniversary is the year's death probability on the
// ceded NAR discounted at the guarantee leg's rate under 3.C.2.b, paid
// immediately (× i/δ, 3.C.4).
func TestVM20ULSGYRTUsesGuaranteeBasis(t *testing.T) {
	const terms = "../testdata/us_stat/fixture_ulsg.yaml"
	const treaty = "../testdata/us_stat/fixture_vm20_reinsurance.yaml"
	basis, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label         string
		av, premium   float64
		payYears      int
		wantGuarantee bool
	}{{"guarantee binds", 2000, 9000, 55, true}, {"fund binds", 118000, 60000, 2, false}} {
		t.Run(tc.label, func(t *testing.T) {
			mp := vm20ULPoint(t, "credit", assumptions.Male, 45, "2021-02-01", 250000, 5, tc.payYears, tc.premium, tc.av)
			ceded, err := vm20ULRun(t, terms, vm20OtherBasis, mp, treaty)
			if err != nil {
				t.Fatal(err)
			}
			control, err := vm20ULRun(t, terms, vm20OtherBasis, mp)
			if err != nil {
				t.Fatal(err)
			}
			if ceded.Summary.OpeningReserve != control.Summary.OpeningReserve || !slices.Equal(ceded.Flows.Reserves, control.Flows.Reserves) {
				t.Fatal("ceding YRT changed gross reserve")
			}
			if control.Flows.NPR.OpeningCredit != 0 || !slices.Equal(control.Flows.NPR.MinimumNPR, control.Flows.Reserves) {
				t.Fatal("no-treaty control has a reserve credit")
			}
			mp = ceded.ModelPoint
			if mp.DurationMonths != 60 {
				t.Fatalf("opening duration %v is not the fifth anniversary", mp.DurationMonths)
			}
			pb, err := basis.resolve(projection.ProductUL, &mp)
			if err != nil {
				t.Fatal(err)
			}
			_, _, q, roll, err := ulContract(&ceded.Summary, pb)
			if err != nil {
				t.Fatal(err)
			}
			ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
			if err != nil {
				t.Fatal(err)
			}
			hand := newHandULSG(mp.Face, 2400, 45, q, ia, ib, roll.roll, handGPTCorridor(45))
			d, ratio := hand.d(5, tc.av)
			c := hand.c(5, float64(min(5, tc.payYears))*tc.premium, ratio)
			if (c > d) != tc.wantGuarantee || ia == ib {
				t.Fatalf("test requires distinct rates and the expected leg, got c=%v d=%v ia=%v ib=%v", c, d, ia, ib)
			}
			wantNAR := (mp.Face - 200000) * mp.PolicyCount
			ag38Equal(t, "ceded NAR", ceded.Flows.Ceded[0].NAR[0], wantNAR, 1e-12)
			want := wantNAR * q[5] / (1 + ib) * ib / math.Log(1+ib)
			ag38Equal(t, "opening YRT credit", ceded.Flows.NPR.OpeningCredit, want, 1e-12)
			if !strings.Contains(ceded.Summary.ReserveMethod, ulsgYRTCreditNote) {
				t.Errorf("policy reserve method %q", ceded.Summary.ReserveMethod)
			}
			t.Logf("opening gross %.8f, credit %.8f, minimum %.8f (q=%.8f i=%.5f)", ceded.Summary.OpeningReserve, want, ceded.Summary.OpeningReserve-want, q[5], ib)
			if !tc.wantGuarantee {
				alternate := wantNAR * q[5] / (1 + ia) * ia / math.Log(1+ia)
				t.Logf("credit on the fund rate would be %.8f (%+.8f)", alternate, alternate-want)
			}
		})
	}
}
