package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestUL585GMPFirstCrossingUnderCorridor: a binding corridor makes the
// terminal guaranteed fund rise through the face and fall back, so the
// widened bracket never straddles a root; the solve finds the lowest level
// premium that matures the policy (LIM-UL-004).
func TestUL585GMPFirstCrossingUnderCorridor(t *testing.T) {
	g := &ul585Guaranteed{f: 1000, q: []float64{.60, .70, .05}, fee: []float64{200, 300, 300}, corridor: []float64{4, 3.5, 4}}
	u := &ul585Issue{n: 3, f: 1000, roll: g.roll}
	// Hand-rolled: funds 0, 237.90…, 443.55…, 1000 at a premium of 27,750/31.
	const want = 27750.0 / 31
	got, err := u.solveGMP()
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "lowest maturity premium", got, want, 1e-10)
	// An ordinary root is unchanged by the fallback.
	plain := &ul585Guaranteed{f: 1000, q: []float64{.01, .01, .01}, i: .03}
	up := &ul585Issue{n: 3, f: 1000, roll: plain.roll}
	p, err := up.solveGMP()
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "ordinary terminal fund", up.project(0, 0, p)[3], 1000, 1e-9)
}

// TestUL585NegativeIncreasingFund: with the specified amount plus fund
// benefit, a negative year-end fund pays the face alone, so the insurance
// charge is on the face less that fund (LIM-UL-007).
func TestUL585NegativeIncreasingFund(t *testing.T) {
	g := &ul585Guaranteed{f: 100000, q: []float64{.1}, increasing: true}
	rel(t, "negative year-end fund", g.roll(0, 1000, 0), (1000-.1*100000)/(1-.1), 1e-12)
	// A nonnegative year-end fund keeps the canceled form: q × face.
	rel(t, "positive year-end fund", g.roll(0, 20000, 0), 20000-.1*100000, 1e-12)
}

// TestEndowmentTest1985AddsMaturityBenefitToCashValue: Model 820 §5B's
// ending date uses the sum of any endowment benefit and the cash surrender
// value then available (A-820 ¶12; reserve recalculation finding 7).
func TestEndowmentTest1985AddsMaturityBenefitToCashValue(t *testing.T) {
	table := filepath.Join(t.TempDir(), "mortality.csv")
	if err := os.WriteFile(table, []byte("attained_age,rate\n45,0\n46,0\n47,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mp := wl45(2, 47)
	mp.ModalPremium, mp.PremiumByPolicyYear = 1095, []float64{1095, 45}
	cvs := make([]float64, 25)
	cvs[12], cvs[24] = 20, 100
	a := valueAdjusted(t, projection.ProductWholeLife, table, "0", "crvm",
		"timing: terminal_interpolated, endowment_test_1985: {issued_from: 1985-01-01, cap_then_reduce: false}",
		mp, nil, cvs)
	// Only the maturity sum, 1,000 + 100, exceeds the 1,050 excess.
	const want = 1100.0 - 1600.0*45/1140
	if a.lv.ending != 2 || math.Abs(a.v[12]-want) > 1e-6 {
		t.Fatalf("ending year %d and first-anniversary reserve %.6f, want 2 and %.6f", a.lv.ending, a.v[12], want)
	}
}

// TestAG38MixedGuaranteesValueEachLegOnItsDesign: a policy carrying a
// shadow account and a premium test is valued under either filing, each
// leg on its own design, the greatest held; a filing that matches no leg is
// still refused (LIM-UL-006).
func TestAG38MixedGuaranteesValueEachLegOnItsDesign(t *testing.T) {
	shadow := readText(t, "../testdata/us_stat/ag38_shadow.yaml")
	shadow = shadow[strings.Index(shadow, "    - name: shadow"):]
	shadow = strings.Replace(shadow, "../ulsg_coi.csv", mustAbs(t, "../testdata/ulsg_coi.csv"), 1)
	premium := "    - {name: premium, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"
	run := func(legs, method string) (projection.Result, error) {
		path := filepath.Join(t.TempDir(), "mixed.yaml")
		raw := "format_version: 2\nextends: " + mustAbs(t, "../testdata/us_stat/fixture_ulsg.yaml") + "\nuniversal_life:\n  secondary_guarantees:\n" + legs
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		exp, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b.products[projection.ProductUL][0].life.ag38.method = method
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: 24, ValuationDate: date(t, "2026-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(&USStat{basis: b, product: projection.ProductUL})
		return e.Project(ulsgPoint(t))
	}
	a, err := run(shadow, "method_i_design_1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := run(premium, "method_i_design_2")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"method_i_design_1", "method_i_design_2"} {
		both, err := run(shadow+premium, method)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		rel(t, method+": greatest of the legs", both.Summary.OpeningReserve, math.Max(a.Summary.OpeningReserve, b.Summary.OpeningReserve), 1e-12)
	}
	if _, err := run(premium, "method_i_design_1"); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("a premium test alone under Design 1: err = %v, want the filing refusal", err)
	}
}
