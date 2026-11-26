package reserves

// USL01_3b: the reserve timing conventions, the deferred premium asset and
// immediate claims (us_stat_timing.go) against Appendix A's L8, L9, L10 and
// T3 (the US statutory spec's appendix_a_worked_examples.md, "### L8 ",
// "### L9 ", "### L10 ", "### T3 "; the oracles are
// the US statutory spec's oracle appendix_a_trad_life.py, ex_L8 to
// ex_L10, and appendix_a_term.py, T3). Per 1,000 of face, tolerance 1e-6.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// valueTimed values mp on a one-band basis with the band options opts and
// returns its month-end values (reserve and deferred premium asset) at
// policy months 0..12n+12, with the annual values.
func valueTimed(t *testing.T, product, table, rate, method, opts string, mp projection.ModelPoint) (lifeMonthEnd, *lifeValues) {
	t.Helper()
	b, err := loadUSStatBasis(lifeBasisFile(t, product, table, rate, method, opts))
	if err != nil {
		t.Fatal(err)
	}
	if mp.IssueDate.IsZero() {
		mp.IssueDate = date(t, l1Issue)
	}
	mp.ID, mp.PolicyCount = "t", 1
	if mp.Face == 0 {
		mp.Face = 1000
	}
	if mp.PremiumMode == "" {
		mp.PremiumMode = projection.Annual
	}
	pb, err := b.resolve(product, &mp)
	if err != nil {
		t.Fatal(err)
	}
	lv, _, err := lifeValuation(&mp, pb, nil)
	if err != nil {
		t.Fatal(err)
	}
	me, err := usStatLife{}.monthEndValues(&mp, pb, 12*lv.n+12, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return me, lv
}

// Appendix A L8: mean, mid-terminal and interpolated reserves on L2's CRVM
// whole life (V5 66.664980, V6 84.342827, β 20.179448), annual premiums.
func TestUSStatL8TimingConventions(t *testing.T) {
	wl := wl45(55, 0)
	mean, lv := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: mean", wl)
	check(t, "V5", lv.V[5], 66.664980, tol6)
	check(t, "V6", lv.V[6], 84.342827, tol6)
	check(t, "beta", lv.net(6), 20.179448, tol6)
	for m := 61; m <= 72; m++ {
		check(t, fmt.Sprintf("mean reserve, month %d", m), mean.reserve[m], 85.593628, tol6)
	}
	for m := 0; m <= 12; m++ {
		check(t, fmt.Sprintf("first-year mean (FPT), month %d", m), mean.reserve[m], 2.263158, tol6)
	}
	mid := usStatTiming{convention: timingMidTerminal}
	for m := 61; m <= 72; m++ {
		check(t, fmt.Sprintf("mid-terminal, month %d", m), mid.at(&wl, lv, lv.V, func(int) float64 { return 1 }, m, lv.n*12), 75.503904, tol6)
	}
	interp, _ := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated", wl)
	check(t, "interpolated, month 64", interp.reserve[64], 72.557596, tol6)
	unearned, _ := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated_plus_unearned", wl)
	check(t, "interpolated + unearned, month 64", unearned.reserve[64], 86.010561, tol6)
	check(t, "unearned net premium, month 64", unearned.reserve[64]-interp.reserve[64], 13.452966, tol6)
	// At the anniversaries every convention but mean and mid-terminal is the
	// terminal reserve, exactly; the default is plus unearned (USL02_1 1d).
	def, _ := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl)
	for yr := 1; yr <= 30; yr++ {
		if unearned.reserve[12*yr] != lv.V[yr] || interp.reserve[12*yr] != lv.V[yr] {
			t.Errorf("month %d: interpolated %v, plus unearned %v, want V%d %v exactly", 12*yr, interp.reserve[12*yr], unearned.reserve[12*yr], yr, lv.V[yr])
		}
	}
	for m := range def.reserve {
		if def.reserve[m] != unearned.reserve[m] {
			t.Fatalf("month %d: default %v, terminal_interpolated_plus_unearned %v", m, def.reserve[m], unearned.reserve[m])
		}
	}
	if def.asset != nil || mean.asset != nil {
		t.Error("a deferred premium asset without deferred_premium_asset: true")
	}
}

// Appendix A L9: monthly premiums, the mean reserve and the deferred premium
// asset at month 64 (4 of 12 instalments of year 6 paid).
func TestUSStatL9DeferredPremiumAsset(t *testing.T) {
	wl := wl45(55, 0)
	wl.PremiumMode = projection.Monthly
	me, lv := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: mean, deferred_premium_asset: true", wl)
	if !lv.level {
		t.Fatal("monthly level premiums valued as non-level")
	}
	check(t, "mean reserve, month 64", me.reserve[64], 85.593628, tol6)
	check(t, "deferred premium asset, month 64", me.asset[64], 13.452966, tol6)
	check(t, "mean less the asset, month 64", me.reserve[64]-me.asset[64], 72.140662, tol6)
	for m := 61; m <= 72; m++ {
		check(t, fmt.Sprintf("asset, month %d", m), me.asset[m], float64(72-m)/12*lv.net(6), 1e-12)
	}
	// Annual premiums: nothing is deferred after the anniversary.
	ann, _ := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: mean, deferred_premium_asset: true", wl45(55, 0))
	for m := 1; m <= 120; m++ {
		if ann.asset[m] != 0 {
			t.Fatalf("annual mode: asset %v at month %d", ann.asset[m], m)
		}
	}
}

// Appendix A L10: immediate payment of claims on L2's CRVM whole life.
// Whole-basis scaling (half_year, i_over_delta: AG XVIII) scales (A), (B),
// the cap and every reserve; AG XXXII Text II (ag32_third, ag32_half) the
// death portion of the curtate reserve only, all of it for whole life.
func TestUSStatL10ImmediateClaims(t *testing.T) {
	wl := wl45(55, 0)
	curtate := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated", wl)
	cases := []struct {
		claims string
		factor float64
		want   map[int]float64 // by policy month
	}{
		{"half_year", math.Sqrt(1.045), map[int]float64{60: 68.148437, 120: 161.870888, 240: 368.844566}},
		{"i_over_delta", 0.045 / math.Log(1.045), map[int]float64{60: 68.153938, 120: 161.883956, 240: 368.874343}},
		{"ag32_third", 1.015, map[int]float64{60: 67.664955, 66: 76.636462, 72: 85.607970, 120: 160.722488, 240: 366.227782}},
		{"ag32_half", 1.0225, map[int]float64{60: 68.164942, 66: 77.202741, 72: 86.240541, 120: 161.910093, 240: 368.933898}},
	}
	for _, c := range cases {
		got := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated, immediate_claims: "+c.claims, wl)
		for m, w := range c.want {
			check(t, fmt.Sprintf("%s month %d", c.claims, m), got.v[m], w, tol6)
		}
		for yr := 2; yr < got.lv.n; yr++ {
			if r := got.v[12*yr] / curtate.v[12*yr]; math.Abs(r-c.factor) > 1e-12 {
				t.Errorf("%s: ratio to curtate at %d = %.15f, want the factor %.15f", c.claims, yr, r, c.factor)
			}
		}
		check(t, c.claims+" V1", got.v[12], 0, 1e-9)
		if strings.HasPrefix(c.claims, "ag32") {
			for _, q := range []struct {
				name      string
				got, want float64
			}{{"(A)", got.lv.A, 20.179448}, {"(B)", got.lv.B, 4.526316}, {"cap", got.lv.cap, 25.842720}, {"beta", got.lv.net(2), 20.179448}} {
				check(t, c.claims+" "+q.name, q.got, q.want, tol6)
			}
		}
	}
	half := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated, immediate_claims: half_year", wl)
	check(t, "half_year P", half.lv.P, 19.632128, tol6)
	check(t, "half_year (B)", half.lv.B, 4.627037, tol6)
	check(t, "half_year (A)", half.lv.A, 20.628490, tol6)
	check(t, "half_year cap", half.lv.cap, 26.417783, tol6)
	check(t, "half_year beta", half.lv.net(2), 20.628490, tol6)
	iod := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated, immediate_claims: i_over_delta", wl)
	check(t, "i_over_delta P", iod.lv.P, 19.633713, tol6)
	check(t, "i_over_delta (B)", iod.lv.B, 4.627411, tol6)
	check(t, "i_over_delta (A)", iod.lv.A, 20.630155, tol6)
	check(t, "i_over_delta cap", iod.lv.cap, 26.419916, tol6)
}

// Appendix A L10, the 20-year endowment (CRVM, L3): the death portion of the
// curtate reserve, split in proportion to the PVs of the benefits, and the
// AG XXXII Text II adjustment of it alone.
func TestUSStatL10DeathPortionEndowment(t *testing.T) {
	e20 := wl45(20, 65)
	curtate := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", e20)
	death, _ := deathPortions(curtate.lv)
	want := map[int][3]float64{ // death portion, ag32_third, ag32_half
		1:  {3.132873, 11.741589, 11.765085},
		5:  {36.862834, 157.766501, 158.042973},
		10: {67.599322, 375.819551, 376.326545},
		19: {22.327357, 920.291922, 920.459377},
	}
	third := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "immediate_claims: ag32_third", e20)
	half := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "immediate_claims: ag32_half", e20)
	for yr, w := range want {
		check(t, fmt.Sprintf("death portion V%d", yr), death[yr], w[0], tol6)
		check(t, fmt.Sprintf("endowment portion V%d", yr), curtate.v[12*yr]-death[yr], curtate.lv.V[yr]-w[0], tol6)
		check(t, fmt.Sprintf("ag32_third V%d", yr), third.v[12*yr], w[1], tol6)
		check(t, fmt.Sprintf("ag32_half V%d", yr), half.v[12*yr], w[2], tol6)
	}
	check(t, "maturity (no death portion)", third.v[240], 1000, 1e-9)
}

// Appendix A T3: a yearly renewable term valued with the tabular cost as the
// net premium (terminal reserves 0): the mean reserve is half the year's
// cost, and the unearned net premium 3 months into year 1 is 9/12 of it.
// The YRT is a 5-year term whose gross premiums are the tabular costs
// 1,000 q / 1.0425 (2017 CSO M NS composite, 40, 4.25%) on net_level, so
// its net premiums are the costs.
func TestUSStatT3MeanAndUnearned(t *testing.T) {
	q := []float64{0.00020, 0.00036, 0.00051, 0.00060, 0.00070}
	mp := term40(5)
	mp.PremiumByPolicyYear = make([]float64, len(q))
	for y, x := range q {
		mp.PremiumByPolicyYear[y] = 1000 * x / 1.0425
	}
	mean, lv := valueTimed(t, projection.ProductTerm, cso17, "0.0425", "net_level", "model_830: false, timing: mean", mp)
	cost := []float64{0.191847, 0.345324, 0.489209, 0.575540, 0.671463}
	wantMean := []float64{0.095923, 0.172662, 0.244604, 0.287770, 0.335731}
	for y := 1; y <= 5; y++ {
		check(t, fmt.Sprintf("net premium year %d (tabular cost)", y), lv.net(y), cost[y-1], tol6)
		check(t, fmt.Sprintf("terminal V%d", y), lv.V[y], 0, 1e-12)
		for m := 12*(y-1) + 1; m <= 12*y; m++ {
			check(t, fmt.Sprintf("mean reserve year %d, month %d", y, m), mean.reserve[m], wantMean[y-1], tol6)
		}
	}
	unearned, _ := valueTimed(t, projection.ProductTerm, cso17, "0.0425", "net_level", "model_830: false, timing: terminal_interpolated_plus_unearned", mp)
	check(t, "unearned net premium, month 3", unearned.reserve[3], 0.143885, tol6)
	for y := 1; y <= 5; y++ {
		check(t, fmt.Sprintf("terminal at month %d", 12*y), unearned.reserve[12*y], 0, 1e-12)
	}
}

// The option refusals: immediate_claims other than none with a death
// benefit timing other than end_of_policy_year, deferred_premium_asset
// without timing: mean, and unknown values.
func TestUSStatTimingRefusals(t *testing.T) {
	for _, c := range []struct{ opts, want string }{
		{"death_benefit_timing: mid_month, immediate_claims: ag32_third", "needs death_benefit_timing: end_of_policy_year"},
		{"death_benefit_timing: end_of_month, immediate_claims: half_year", "needs death_benefit_timing: end_of_policy_year"},
		{"deferred_premium_asset: true", "timing: mean only"},
		{"timing: mid_terminal, deferred_premium_asset: true", "timing: mean only"},
		{"timing: annual", "timing"},
		{"immediate_claims: continuous", "immediate_claims"},
		{"deferred_premium_asset: yes", "deferred_premium_asset"},
	} {
		_, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", c.opts))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one containing %q", c.opts, err, c.want)
		}
	}
	for _, ok := range []string{"death_benefit_timing: mid_month, immediate_claims: none", "timing: mean, deferred_premium_asset: false", "timing: mean, deferred_premium_asset: true, immediate_claims: ag32_half"} {
		if _, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

// The mean reserve and the deferred premium asset in a projection: a record
// of 10 monthly-premium policies issued 3 years and 4 months before the
// valuation date, with deaths and lapses: reserve_eom is the mean reserve ×
// the policies in force at the month-end (USL02_1 1b, the review's M‑1),
// and the deferred premium asset column the asset × the same count; a line
// without the option has no column.
func TestUSStatMeanInForceCount(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{
		MortalityTable:    assumptions.Flat(tbl),
		MortalityScalar:   assumptions.Flat(1.0),
		LapseByPolicyYear: assumptions.Flat([]float64{0.05}),
		DiscountRate:      0.05,
	}
	val := date(t, "2026-01-31")
	project := func(opts string) (projection.Result, lifeMonthEnd) {
		e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 120, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(t.TempDir(), "reserves.yaml")
		os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", opts)+"\n"), 0o644)
		rb, err := Load(cfg)
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductWholeLife).ReserveBasis)
		mp := projection.ModelPoint{ID: "wl45", IssueAge: 45, IssueDate: date(t, "2022-10-01"), Face: 1000, PolicyCount: 10,
			PremiumMode: projection.Monthly, PayYears: 55, ModalPremium: 2}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		ref, _ := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", opts, projection.ModelPoint{IssueAge: 45, IssueDate: date(t, "2022-10-01"),
			PayYears: 55, ModalPremium: 2, PremiumMode: projection.Monthly})
		return r, ref
	}
	r, ref := project("timing: mean, deferred_premium_asset: true")
	cf := r.Flows
	start := r.Summary.ModelPoint.DurationMonths
	if start%12 == 0 || cf.Deaths[0] <= 0 {
		t.Fatalf("set-up: duration %d, deaths %v", start, cf.Deaths[0])
	}
	if cf.DeferredPremium == nil {
		t.Fatal("no deferred premium asset column")
	}
	check(t, "opening reserve", r.Summary.OpeningReserve, cf.InForce[0]*ref.reserve[start], 1e-9)
	for m := range 119 {
		k := start + m + 1 // policy month at the end of projection month m
		want := inForceAtEnd(&cf, m)
		if m > 0 && !(want < cf.InForce[0]) {
			t.Fatalf("set-up: no exits by month %d", m)
		}
		check(t, fmt.Sprintf("reserve_eom month %d", m), cf.Reserves[m], want*ref.reserve[k], 1e-12)
		check(t, fmt.Sprintf("deferred_premium_asset_eom month %d", m), cf.DeferredPremium.Asset[m], want*ref.asset[k], 1e-12)
	}
	plain, _ := project("")
	if plain.Flows.DeferredPremium != nil {
		t.Error("a deferred premium asset column without the option")
	}
}

// The unearned premium of terminal_interpolated_plus_unearned is the
// unearned part of the instalment paid (USL02_1 1c, the review's M‑2): an
// annual payer's (1 − s) P_y as before, a quarterly payer's 2/12, 1/12, 0
// of P_y through each quarter, a monthly payer's 0; at the issue date the
// first instalment's share.
func TestUSStatModalUnearnedPremium(t *testing.T) {
	wl := wl45(55, 0)
	interp, lv := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated", wl)
	for _, c := range []struct {
		mode projection.PremiumMode
		want map[int]float64 // the unearned share of P_y by policy month
	}{
		{projection.Annual, map[int]float64{0: 1, 1: 11.0 / 12, 2: 10.0 / 12, 3: 9.0 / 12, 12: 0, 64: 8.0 / 12}},
		{projection.Quarterly, map[int]float64{0: 3.0 / 12, 1: 2.0 / 12, 2: 1.0 / 12, 3: 0, 4: 2.0 / 12, 11: 1.0 / 12, 12: 0, 64: 2.0 / 12}},
		{projection.Monthly, map[int]float64{0: 1.0 / 12, 1: 0, 2: 0, 3: 0, 12: 0, 64: 0}},
	} {
		mp := wl45(55, 0)
		mp.PremiumMode = c.mode
		got, _ := valueTimed(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated_plus_unearned", mp)
		for m, share := range c.want {
			y := max(1, (m+11)/12)
			check(t, fmt.Sprintf("%s month %d", c.mode, m), got.reserve[m]-interp.reserve[m], share*lv.net(y), 1e-12)
		}
	}
}

// A policy whose net premium reserve comes out negative is held at 0 and
// counted once for the line's run log (USL02_1 1g, the review's N‑2): a
// net level term whose premiums rise steeply has negative reserves in its
// early years; a level premium term has none.
func TestUSStatZeroFloorNote(t *testing.T) {
	steep := term40(5)
	steep.PremiumByPolicyYear = []float64{0.1, 0.1, 0.1, 5, 5}
	for _, c := range []struct {
		name string
		mp   projection.ModelPoint
		want bool
	}{{"steep", steep, true}, {"level", term40(5), false}} {
		b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, "0.0425", "net_level", "model_830: false"))
		if err != nil {
			t.Fatal(err)
		}
		mp := c.mp
		mp.IssueDate, mp.ID, mp.PolicyCount, mp.Face, mp.PremiumMode = date(t, l1Issue), "z", 3, 1000, projection.Annual
		pb, err := b.resolve(projection.ProductTerm, &mp)
		if err != nil {
			t.Fatal(err)
		}
		pb.zeros = &zeroFloorTally{}
		me, err := usStatLife{}.monthEndValues(&mp, pb, 72, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		lines := pb.zeros.lines()
		if got := len(lines) == 1 && strings.Contains(lines[0], "1 model points (3.00 policies)"); got != c.want {
			t.Errorf("%s: run-log lines %q", c.name, lines)
		}
		for m, v := range me.reserve {
			if v < 0 {
				t.Errorf("%s month %d: reserve %v below 0", c.name, m, v)
			}
		}
	}
}
