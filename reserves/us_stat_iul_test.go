package reserves

// UC2b: indexed universal life on Model 585 with AG 36's CRVM with updated
// market values (us_stat_iul.go), through the engine on the fixture basis
// testdata/us_stat/fixture_iul_assumptions.yaml, with the floor reserve,
// the guaranteed roll and the option costs typed a second time.

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

const iulFixture = "../testdata/us_stat/fixture_iul_assumptions.yaml"

// iulStrategiesBlock is the fixture's strategies with the cap of CAP1Y,
// and every index strategy's participation, as given.
func iulStrategiesBlock(cap, par1, par2 string) string {
	return `  strategies:
    - {name: FIXED, method: fixed, declared_rate_by_policy_year: [0.035], floor: 0.02}
    - {name: CAP1Y, method: cap, term_months: 12, index: {fixed_growth: 0.06}, cap_by_policy_year: [` + cap + `]}
    - {name: PAR1Y, method: participation, term_months: 12, index: {fixed_growth: 0.06}, participation_by_policy_year: [` + par1 + `], cap_by_policy_year: [0.12]}
    - {name: PAR2Y, method: participation, term_months: 24, index: {fixed_growth: 0.06}, participation_by_policy_year: [` + par2 + `]}
`
}

// iulFiles writes an assumptions file over the fixture's with strategies,
// and a legacy basis (one iul band: the 2017 CSO, 4%, CRVM) with the option
// pricing pricing ("" for none), and gives their paths.
func iulFiles(t *testing.T, strategies, pricing string) (assumptionsPath, basisPath string) {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile(iulFixture)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	s = s[:strings.Index(s, "  strategies:\n")] + strategies + "  charge_source: pro_rata\n"
	fixtureDir := mustAbs(t, "../testdata/us_stat")
	s = strings.ReplaceAll(s, " ../", " "+fixtureDir+"/../")
	assumptionsPath = filepath.Join(dir, "a.yaml")
	if err := os.WriteFile(assumptionsPath, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	band := `label: {valuation_basis: t, regulatory_regime: t}
products:
  iul:
    bands:
      - {name: L, issued_from: 1990-01-01, issued_to: 2099-12-31, mortality: ` + mustAbs(t, cso17) + `,
         valuation_rate: {fixed: 0.04}, options: {method: crvm, table_age_basis: anb, policy_age_basis: anb}` + pricing + `}
`
	basisPath = filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(basisPath, []byte(band), 0o644); err != nil {
		t.Fatal(err)
	}
	return assumptionsPath, basisPath
}

// iulPricing is a band's option pricing at volatility vol.
func iulPricing(vol string) string {
	return ", ag35_pricing: {risk_free: 0.035, volatility: " + vol + ", dividend_yield: 0.01}"
}

// iulPoint is an IUL record holding strategies with values per policy.
func iulPoint(t *testing.T, issue string, strategies []string, values []float64) projection.ModelPoint {
	mp := projection.ModelPoint{ID: "iul", PlanCode: "IUL1", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 45, IssueDate: date(t, issue),
		Face: 250000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 50, ModalPremium: 3000,
		UniversalLife: projection.UniversalLifeTerms{DBOption: projection.DBLevel, TargetPremium: 3000}}
	mp.FIA.Strategies, mp.FIA.Values = strategies, values
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	mp.FIA.PremiumAllocation = make([]float64, len(values))
	for j, v := range values {
		mp.FIA.PremiumAllocation[j] = v / sum
	}
	mp.AccountValue.Value = sum
	zero := 0
	mp.FIA.TermMonthsElapsed = &zero
	return mp
}

// iulRun projects mp on the files and gives the result, its policy basis
// and the AG 36 set-up on the legacy basis.
func iulRun(t *testing.T, assumptionsPath, basisPath string, mp projection.ModelPoint) (projection.Result, *usStatPolicyBasis, *iulValuation) {
	t.Helper()
	r, pb := fundProductRun(t, projection.ProductIUL, assumptionsPath, basisPath, mp)
	v, err := newIULValuation(&r.Summary, pb, pb.valuationRate, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	return r, pb, v
}

func fundProductRun(t *testing.T, product, assumptionsPath, basisPath string, mp projection.ModelPoint) (projection.Result, *usStatPolicyBasis) {
	t.Helper()
	exp, err := assumptions.LoadBasis(assumptionsPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+basisPath+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(product, true); err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(exp, projection.Config{Product: product, HorizonMonths: 12 * 30, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(product))
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis(basisPath)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(product, &r.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	return r, pb
}

// handIULRoll is the guaranteed roll of the fixture's contract typed a
// second time: the premium less the 10% guaranteed load and the year's
// charges (12 a month and 0.08 per 1,000 a month), less 0.25% of the fund,
// the cost of insurance on max(face, corridor times the starting fund)
// discounted at the year's credit less the charged fund, credit at year end; credit(t) the credit of
// policy year t+1, q the guaranteed COI rates.
func handIULRoll(face float64, q []float64, credit func(t int) float64, corridor ...func(int) float64) ul585Roll {
	return func(av, prem float64, t int) float64 {
		a := av + prem*0.9 - 12*(12+0.08*face/1000)
		a -= 0.0025 * math.Max(a, 0)
		i := credit(t)
		db := face
		if len(corridor) > 0 && corridor[0](t) > 1 {
			db = math.Max(db, corridor[0](t)*av)
		}
		if q[t] >= 1 || a*(1+i) >= db {
			return a * (1 + i)
		}
		coi := q[t] * (db/(1+i) - a) / (1 - q[t])
		return (a - coi) * (1 + i)
	}
}

// iulTable is the band's table and q by policy year to maturity.
func iulTable(t *testing.T, r *projection.Result, pb *usStatPolicyBasis) ([]float64, *assumptions.SelectUltimateTable, []float64) {
	t.Helper()
	_, tbl, q, gb, err := ulContract(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	return q, tbl, gb.q
}

// §4.1: a participation rate of zero on every index strategy prices every
// option at 0, so the reserve is the floor reserve exactly: Model 585 on the
// guarantees with the fixed account at its 2% guaranteed rate and the index
// accounts at their 0% floor, typed a second time (hand585 on
// handIULRoll), at every anniversary and at the valuation date.
func TestIULZeroParticipationIsFloorReserve(t *testing.T) {
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0", "0"), iulPricing("0.2"))
	w := []float64{20000, 10000, 10000} // FIXED, PAR1Y, PAR2Y
	r, pb, v := iulRun(t, a, b, iulPoint(t, "2016-02-01", []string{"FIXED", "PAR1Y", "PAR2Y"}, w))
	q, tbl, gq := iulTable(t, &r, pb)
	face := 250000.0
	h := newHand585(face, q, 0.04, 1, handIULRoll(face, gq, func(int) float64 { return 0.5 * 0.02 }, handGPTCorridor(45)), tbl, 45, true, handGPTCorridor(45))
	if math.Abs(v.ag36.gmp-h.G) > 1e-6 || math.Abs(v.floor.gmp-h.G) > 1e-6 {
		t.Errorf("guaranteed maturity premiums %.9f (AG 36) and %.9f (floor), typed %.9f", v.ag36.gmp, v.floor.gmp, h.G)
	}
	shares := []float64{0.5, 0.25, 0.25}
	for tt := 0; tt < len(q); tt++ {
		for _, x := range []float64{0, 0.5, 1, 1.5} {
			pv := x * h.f[tt]
			if tt == 0 {
				pv = x * 1000
			}
			got, want := v.at(12*tt, pv, shares, nil), h.reserve(tt, pv)
			// To age 110: the funds are rolled forward from solved premiums,
			// which amplifies the solves' tolerance at the oldest ages (as
			// TestVM20AllOtherULClosedForm).
			if 45+tt <= 110 && math.Abs(got-want) > math.Max(1e-6*face/1000, 1e-9*math.Abs(want)) {
				t.Fatalf("anniversary %d on %.2f: reserve %.6f, the floor reserve typed %.6f", tt, pv, got, want)
			}
		}
	}
	k := r.ModelPoint.DurationMonths
	av := r.Flows.AccountValueBOM[0] / r.Flows.InForce[0]
	t0, s := k/12, float64(k%12)/12
	want := (1-s)*h.reserve(t0, av) + s*h.reserve(t0+1, av)
	if got := r.Summary.OpeningReserve / r.Flows.InForce[0]; math.Abs(got-want) > 1e-6*face/1000 {
		t.Errorf("opening reserve per policy %.6f, the floor reserve typed %.6f", got, want)
	}
}

// §4.2: the reserve does not fall as the volatility rises, nor as the cap
// rises; with a positive volatility it is above the floor reserve. The
// volatility is tested on the uncapped two-year participation strategy: a
// capped credit is a call spread, whose value falls at high volatility, so
// on a cap strategy the reserve can fall as the volatility rises (the open questions list
// UC2b, question 3).
func TestIULReserveMonotone(t *testing.T) {
	mp := iulPoint(t, "2016-02-01", []string{"CAP1Y", "FIXED"}, []float64{30000, 10000})
	par := iulPoint(t, "2016-02-01", []string{"PAR2Y", "FIXED"}, []float64{30000, 10000})
	opening := func(cap, vol string) float64 {
		a, b := iulFiles(t, iulStrategiesBlock(cap, "0.5", "0.5"), iulPricing(vol))
		r, _, _ := iulRun(t, a, b, mp)
		return r.Summary.OpeningReserve
	}
	parOpening := func(vol string) float64 {
		a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.5", "0.6"), iulPricing(vol))
		r, _, _ := iulRun(t, a, b, par)
		return r.Summary.OpeningReserve
	}
	floorOnly := func() float64 {
		a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.5", "0.5"), "")
		r, _, _ := iulRun(t, a, b, mp)
		return r.Summary.OpeningReserve
	}()
	prev := 0.0
	for _, vol := range []string{"0", "0.1", "0.2", "0.3", "0.5"} {
		got := parOpening(vol)
		if got < prev-1e-9 {
			t.Errorf("volatility %s: opening reserve %.6f below %.6f at the lower volatility", vol, got, prev)
		}
		prev = got
	}
	if lo, hi := parOpening("0"), parOpening("0.3"); !(hi > lo) {
		t.Errorf("participation strategy: opening reserve %.6f at volatility 0.3, not above %.6f at 0", hi, lo)
	}
	if got := opening("0.10", "0.2"); !(got > floorOnly) {
		t.Errorf("opening reserve %.6f not above the floor reserve %.6f", got, floorOnly)
	}
	prev = 0
	for _, cap := range []string{"0.02", "0.06", "0.10", "0.14", "0.30"} {
		got := opening(cap, "0.2")
		if got < prev-1e-9 {
			t.Errorf("cap %s: opening reserve %.6f below %.6f at the lower cap", cap, got, prev)
		}
		prev = got
	}
}

// §4.3: the guaranteed maturity premium solved on the option-augmented
// projection is below the one solved on the floor alone.
func TestIULGMPBelowFloorGMP(t *testing.T) {
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.5", "0.6"), iulPricing("0.18"))
	_, _, v := iulRun(t, a, b, iulPoint(t, "2016-02-01", []string{"CAP1Y", "PAR2Y", "FIXED"}, []float64{10000, 10000, 5000}))
	if !(v.ag36.gmp < v.floor.gmp) {
		t.Errorf("guaranteed maturity premium %.6f on the option-augmented projection, %.6f on the floor", v.ag36.gmp, v.floor.gmp)
	}
}

// bsCall is a European call on an index at 1 (Black-Scholes, typed a
// second time): strike k, years tt, the annual effective risk-free rate rf
// and dividend yield dy, volatility vol.
func bsCall(k, tt, rf, dy, vol float64) float64 {
	r, q := math.Log1p(rf), -math.Log1p(-dy)
	sd := vol * math.Sqrt(tt)
	d1 := (math.Log(1/k) + (r-q)*tt + sd*sd/2) / sd
	n := func(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }
	return math.Exp(-q*tt)*n(d1) - k*math.Exp(-r*tt)*n(d1-sd)
}

// §4.4 and §4.5: a policy with a fixed account, a one-year cap and a
// two-year participation strategy: the option cost of a policy year is the
// allocation-weighted sum of the strategies' (the cap's a call spread at
// the money and at 1 + cap over a year, the two-year participation's 60%
// of a two-year call at the money, each accumulated to its term's end at
// the valuation rate; the two-year strategy's only in the year its term
// ends), the fixed account contributing none; the two-year strategy is
// valued.
func TestIULOptionCostWeighted(t *testing.T) {
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.5", "0.6"), iulPricing("0.18"))
	names := []string{"CAP1Y", "PAR2Y", "FIXED"}
	r, _, v := iulRun(t, a, b, iulPoint(t, "2016-02-01", names, []float64{10000, 10000, 5000}))
	w := []float64{0.5, 0.3, 0.2}
	capCost := (bsCall(1, 1, 0.035, 0.01, 0.18) - bsCall(1.10, 1, 0.035, 0.01, 0.18)) * 1.04
	parCost := 0.6 * bsCall(1, 2, 0.035, 0.01, 0.18) * 1.04 * 1.04
	k := 12 * 20 // an anniversary: every later term as if it began then
	with, without := v.credits(k, w, nil, true), v.credits(k, w, nil, false)
	start := v.strats[1].terms.Start
	both, capOnly := 0, 0
	for tt := 20; tt < 40; tt++ {
		want := w[0] * capCost
		twoYear := (12*(tt+1)-start)%24 == 0
		if twoYear {
			want += w[1] * parCost
			both++
		} else {
			capOnly++
		}
		if got := with[tt] - without[tt]; math.Abs(got-want) > 1e-9 {
			t.Errorf("policy year %d (two-year term ends %v): option cost %.10f, typed %.10f", tt+1, twoYear, got, want)
		}
		if want := w[2] * 0.02; math.Abs(without[tt]-want) > 1e-12 {
			t.Errorf("policy year %d: floor credit %.10f, the fixed account's %.10f", tt+1, without[tt], want)
		}
	}
	if both == 0 || capOnly == 0 {
		t.Fatalf("years with both terms ending %d, with the cap's only %d", both, capOnly)
	}
	if got := r.Summary.OpeningReserve; !(got > 0) || math.IsNaN(got) {
		t.Errorf("the two-year strategy's policy: opening reserve %v", got)
	}
	for tt, x := range r.Flows.Reserves {
		if math.IsNaN(x) || x < 0 {
			t.Fatalf("month %d: reserve %v", tt+1, x)
		}
	}
}

// §3: what stays not valued, each a Refusal read from the record and its
// contract: a secondary guarantee, a death benefit option other than
// level, and a strategy the pricer does not price.
func TestIULRefusals(t *testing.T) {
	exp, err := assumptions.LoadBasis(iulFixture)
	if err != nil {
		t.Fatal(err)
	}
	mp := iulPoint(t, "2016-02-01", []string{"CAP1Y", "FIXED"}, []float64{30000, 10000})
	pb, err := exp.For(assumptions.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	iul := pb.IndexedUniversalLife
	if err := iulRefusal(&mp, iul); err != nil {
		t.Fatalf("the fixture's record refused: %v", err)
	}
	var ref *Refusal
	ul := *iul.PolicyUL
	ul.SecondaryGuarantees = []assumptions.PolicySecondaryGuarantee{{SecondaryGuarantee: &assumptions.SecondaryGuarantee{Name: "nlg"}}}
	if err := iulRefusal(&mp, &assumptions.PolicyIUL{PolicyUL: &ul, PolicyFIA: iul.PolicyFIA}); !errors.As(err, &ref) || ref.Feature != "an unsupported secondary guarantee design" {
		t.Errorf("a secondary guarantee: %v", err)
	}
	valid := assumptions.PolicySecondaryGuarantee{SecondaryGuarantee: &assumptions.SecondaryGuarantee{Name: "specified", Kind: assumptions.SGSpecifiedPremium}}
	ul.SecondaryGuarantees = append([]assumptions.PolicySecondaryGuarantee{valid}, ul.SecondaryGuarantees...)
	if err := iulRefusal(&mp, &assumptions.PolicyIUL{PolicyUL: &ul, PolicyFIA: iul.PolicyFIA}); !errors.As(err, &ref) || ref.Feature != "an unsupported secondary guarantee design" {
		t.Errorf("multiple guarantees: %v", err)
	}
	ul.SecondaryGuarantees = []assumptions.PolicySecondaryGuarantee{{SecondaryGuarantee: &assumptions.SecondaryGuarantee{
		Name: "shadow", Kind: assumptions.SGShadowAccount, HasNegativeBalanceRate: true,
	}}}
	if err := iulRefusal(&mp, &assumptions.PolicyIUL{PolicyUL: &ul, PolicyFIA: iul.PolicyFIA}); !errors.As(err, &ref) || ref.Feature != "a secondary guarantee with an unsupported shadow charge or credit design" {
		t.Errorf("unsupported shadow funding: %v", err)
	}
	b := mp
	b.UniversalLife.DBOption = projection.DBIncreasing
	if err := iulRefusal(&b, iul); err != nil {
		t.Errorf("option B: %v", err)
	}
	b.UniversalLife.DBOption = projection.DBReturnOfPremium
	if err := iulRefusal(&b, iul); !errors.As(err, &ref) || ref.Feature != "an unsupported death benefit option" {
		t.Errorf("option C: %v", err)
	}
	for _, s := range []assumptions.FIAStrategy{
		{Name: "SPEC", Method: assumptions.FIASpecified, TermMonths: 12},
		{Name: "AVG", Method: assumptions.FIACap, TermMonths: 12, IndexName: "SP500", IndexMeasure: assumptions.MeasureMonthlyAverage},
		{Name: "SUM", Method: assumptions.FIAMonthlySum, TermMonths: 12, IndexName: "SP500"},
		{Name: "RET", Method: assumptions.FIACap, TermMonths: 12},
	} {
		if err := iulPriced(&assumptions.PolicyFIAStrategy{FIAStrategy: &s}); !errors.As(err, &ref) || ref.Feature != "a strategy the option pricer does not price" {
			t.Errorf("strategy %s: %v", s.Name, err)
		}
	}
	for _, name := range []string{"CAP1Y", "PAR2Y", "FIXED"} {
		s, _ := iul.PolicyFIA.Strategy(name)
		if err := iulPriced(s); err != nil {
			t.Errorf("strategy %s refused: %v", name, err)
		}
	}
}

// Both legacy and VM-20 accept a supported specified premium guarantee.
func TestIULSpecifiedGuaranteeAcceptedBeforeProjecting(t *testing.T) {
	rb, err := Load("../testdata/us_stat/fixture_iul_reserves.yaml")
	if err != nil {
		t.Fatal(err)
	}
	iul := rb.ForProduct(projection.ProductIUL)
	fixture, err := assumptions.LoadBasis(iulFixture)
	if err != nil {
		t.Fatal(err)
	}
	sgPath := filepath.Join(t.TempDir(), "sg.yaml")
	if err := os.WriteFile(sgPath, []byte("format_version: 2\nextends: "+mustAbs(t, iulFixture)+"\nbasis_name: iul_sg\nindexed_universal_life:\n  secondary_guarantees:\n"+
		"    - {name: spec, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withSG, err := assumptions.LoadBasis(sgPath)
	if err != nil {
		t.Fatal(err)
	}
	policy := func(exp *assumptions.Basis, mp projection.ModelPoint) func() (*assumptions.PolicyBasis, bool) {
		return func() (*assumptions.PolicyBasis, bool) {
			pb, err := exp.For(mp.Policy())
			return &pb, err == nil
		}
	}
	for _, issue := range []string{"2016-02-01", "2021-02-01"} {
		mp := iulPoint(t, issue, []string{"CAP1Y", "FIXED"}, []float64{30000, 10000})
		if r := iul.RecordRefusal(&mp, policy(fixture, mp)); r != nil {
			t.Errorf("issued %s: the fixture's record refused: %v", issue, r)
		}
		r := iul.RecordRefusal(&mp, policy(withSG, mp))
		if r != nil {
			t.Errorf("issued %s: a record with a secondary guarantee: %+v", issue, r)
		}
	}
}

// The two-year constant-credit control independently expands both death
// payments. The start fund is 0 then 110; year-end funds are 110 and 231.
// A factor 2.5 gives death benefits 275 and 577.5, including first-year B.
func TestIULCorridorBenefitClosedForm(t *testing.T) {
	g := &ul585Guaranteed{q: []float64{0.2, 1}, i: 0.1, f: 100, corridor: []float64{2.5}}
	first := 0.0
	allow := func(pv, ann, db float64) (float64, float64) { first = db; return 0, pv / ann }
	u, err := newUL585IssueClaims(2, 100, g.roll, g.q, 0.1, 100, allow, 1, g)
	if err != nil {
		t.Fatal(err)
	}
	want := 0.2*275/1.1 + 0.8*577.5/(1.1*1.1)
	if math.Abs(u.pvfb0-want) > 1e-12 || math.Abs(first-275) > 1e-12 {
		t.Fatalf("PV %.12f want %.12f; first benefit %.12f want 275", u.pvfb0, want, first)
	}
	without, err := newUL585IssueClaims(2, 100, g.roll, g.q, 0.1, 100, allow, 1)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(without.pvfb0-want) < 1 {
		t.Fatal("missing callback unexpectedly satisfies corridor control")
	}
}

func TestIULIncreasingDeathBenefit(t *testing.T) {
	mp := iulPoint(t, "2016-02-01", []string{"CAP1Y", "FIXED"}, []float64{30000, 10000})
	mp.UniversalLife.DBOption = projection.DBIncreasing
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.5", "0.5"), iulPricing("0.2"))
	r, pb, legacy := iulRun(t, a, b, mp)
	if r.Summary.OpeningReserve <= 0 || legacy.ag36.deathBenefit(mp.AccountValue.Value, 0) != mp.Face+mp.AccountValue.Value {
		t.Fatalf("increasing IUL opening reserve %.9f, death benefit %.9f", r.Summary.OpeningReserve, legacy.ag36.deathBenefit(mp.AccountValue.Value, 0))
	}
	fund, err := (usStatIUL{}).vm20Fund(&r.Summary, pb, .035, .035/math.Log1p(.035))
	if err != nil {
		t.Fatal(err)
	}
	if fund.increasingBenefit == nil || fund.at(r.Summary.ModelPoint.DurationMonths, mp.AccountValue.Value, 0) <= 0 {
		t.Fatal("no All Other NPR for increasing IUL")
	}
}

// With zero index participation and both accounts guaranteed to credit 2%
// annually, the Model 585 fund is UL's on the same observed policy values.
func TestIULSecondaryGuaranteeZeroParticipationMatchesUL(t *testing.T) {
	const guarantees = "  secondary_guarantees:\n"
	designs := []struct {
		name, guarantee, classification string
	}{
		{"specified", "    - {name: spec, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n", "method_i_design_2"},
		{"cumulative", "    - {name: cumulative, kind: cumulative_premium, to_age: 90, minimum_premium_annual: 2400, accrual: monthly, interest_rate: 0.03, catch_up: allowed}\n", "method_i_design_2"},
		{"shadow", "    - {name: shadow, kind: shadow_account, to_age: 90, credited_rate_by_policy_year: [0.04], policy_fee_monthly: 7.50, catch_up: not_allowed}\n", "method_i_design_1"},
	}
	strategies := strings.Replace(iulStrategiesBlock("0.10", "0", "0"), "[0.035]", "[0.02]", 1)
	strategies = strings.Replace(strategies, "participation_by_policy_year: [0], cap_by_policy_year:", "participation_by_policy_year: [0], floor: 0.02, cap_by_policy_year:", 1)
	for _, vm20 := range []bool{false, true} {
		name, issue := "legacy", "2016-02-01"
		if vm20 {
			name, issue = "vm20", "2021-02-01"
		}
		for _, design := range designs {
			t.Run(name+"/"+design.name, func(t *testing.T) {
				sg := guarantees + design.guarantee
				a, b := iulFiles(t, strategies, iulPricing("0.2"))
				assumptionsBytes, err := os.ReadFile(a)
				if err != nil {
					t.Fatal(err)
				}
				assumptionsYAML := string(assumptionsBytes)
				write := func(path, content string) {
					t.Helper()
					if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				write(a, assumptionsYAML+sg)
				ulAssumptions := filepath.Join(filepath.Dir(a), "ul.yaml")
				base, _, _ := strings.Cut(assumptionsYAML, "  strategies:\n")
				base = strings.Replace(base, "indexed_universal_life:\n",
					"universal_life:\n  crediting: {issue: {rate: 0.02}, renewal: {rate: 0.02}, floor: 0.02}\n", 1)
				write(ulAssumptions, base+sg)
				basisBytes, err := os.ReadFile(b)
				if err != nil {
					t.Fatal(err)
				}
				basis := string(basisBytes)
				if vm20 {
					series := mustAbs(t, "../testdata/us_stat/moodys_june30.csv")
					basis = strings.Replace(basis, "products:\n", "rate_tables: {moodys: "+series+"}\nproducts:\n", 1)
					basis = strings.Replace(basis, "fixed: 0.04", "formula: life_svl, series: moodys, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}", 1)
					basis = strings.Replace(basis, "method: crvm", "method: vm20_npr", 1)
				} else {
					basis = strings.Replace(basis, "method: crvm", "method: crvm, ag38_method: "+design.classification, 1)
				}
				write(b, basis)
				ulBasis := filepath.Join(filepath.Dir(b), "ul_basis.yaml")
				write(ulBasis, strings.Replace(strings.Replace(basis, "  iul:", "  ul:", 1), iulPricing("0.2"), "", 1))
				mp := iulPoint(t, issue, []string{"FIXED", "PAR1Y"}, []float64{10000, 10000})
				iul, _ := fundProductRun(t, projection.ProductIUL, a, b, mp)
				if iul.Flows.FIA.Strategies[1].AV[0] <= 0 {
					t.Fatal("the zero-participation strategy did not hold any value")
				}
				mp.FIA = projection.FIATerms{}
				ul, pb := fundProductRun(t, projection.ProductUL, ulAssumptions, ulBasis, mp)
				// Actual account values differ when an indexed policy credits at term
				// end and a fixed policy credits monthly. Compare both reserves on
				// the same account values, cash values, counts and guarantee state.
				observed := iul.Flows
				observed.Reserves = make([]float64, len(iul.Flows.Reserves))
				observed.ULStat = nil
				ul.Summary.OpeningCashValue = iul.Summary.OpeningCashValue
				ul.Summary.SG = iul.Summary.SG
				var method usStatFiller = usStatUL{}
				if vm20 {
					method = usStatVM20ULSG{}
				}
				opening, err := method.fillReserves(&ul.Summary, pb, &observed)
				if err != nil {
					t.Fatal(err)
				}
				if got, want := iul.Summary.OpeningReserve, opening; math.Abs(got-want) > 1e-7 {
					t.Errorf("opening IUL reserve %.10f, UL %.10f", got, want)
				}
				for m, got := range iul.Flows.Reserves {
					if want := observed.Reserves[m]; math.Abs(got-want) > 1e-7 {
						t.Fatalf("month %d: IUL reserve %.10f, UL %.10f", m+1, got, want)
					}
				}
			})
		}
	}
}

// A term from month 96 to 120, valued at month 114, has six months
// left even at the earlier endpoint of the reserve interpolation.
func TestIULVM20OpeningTermTimeLeft(t *testing.T) {
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.6", "0.6"), iulPricing("0.18"))
	check := func(t *testing.T, name string, start, end, k int, baseline float64) {
		t.Helper()
		mp := iulPoint(t, "2016-08-01", []string{name}, []float64{500000})
		mp.IssueDate = date(t, "2026-02-01").AddDate(0, -k, 0)
		elapsed := k - start
		mp.FIA.TermMonthsElapsed = &elapsed
		progress := math.Pow(1.06, float64(elapsed)/12) - 1
		mp.FIA.ReturnsToDate = []*float64{&progress}
		r, pb, legacy := iulRun(t, a, b, mp)
		if got := r.Summary.ModelPoint.DurationMonths; got != k {
			t.Fatalf("duration %d, want %d", got, k)
		}
		av := mp.AccountValue.Value
		fund, err := (usStatIUL{}).vm20Fund(&r.Summary, pb, 0.04, 1)
		if err != nil {
			t.Fatal(err)
		}
		st := iulState{s: &r.Summary, cf: &r.Flows, v: legacy}
		state, err := st.terms(0)
		if err != nil {
			t.Fatal(err)
		}
		spot := 1 + progress
		if got := state(0).spot; got != spot {
			t.Fatalf("valuation spot %.12f, want %.12f", got, spot)
		}
		years := float64(end-k) / 12
		wantRate := indexedCreditOption(legacy.strats[0].s, start/12+1, years, spot, nil, *legacy.strats[0].market).CallValue(0) * math.Pow(1.04, years)
		closedValue := 0.6 * spot * bsCall(1/spot, years, 0.035, 0.01, 0.18)
		if name == "PAR1Y" {
			closedValue -= 0.6 * spot * bsCall((1+0.12/0.6)/spot, years, 0.035, 0.01, 0.18)
		}
		closed := closedValue * math.Pow(1.04, years)
		if math.Abs(wantRate-closed) > 1e-12 {
			t.Fatalf("pricer credit %.12f, closed-form credit %.12f", wantRate, closed)
		}
		w := []float64{1}
		credits := legacy.credits(k, w, state, true)
		if got := credits[end/12-1]; math.Abs(got-closed) > 1e-12 {
			t.Fatalf("legacy credit %.12f, closed-form credit %.12f", got, closed)
		}
		credits[end/12-1] = wantRate
		augmented, floor := *legacy.ag36, *legacy.floor
		augmented.roll = legacy.basisOn(credits).roll
		floor.roll = legacy.basisOn(legacy.credits(k, w, state, false)).roll
		f0 := func(y int, av float64) float64 {
			return math.Max(augmented.reserve(y, av).reserve, floor.reserve(y, av).reserve)
		}
		for y := k / 12; y <= (k+11)/12; y++ {
			if got, want := fund.reserve(y, av), f0(y, av); math.Abs(got-want) > 1e-8 {
				t.Errorf("policy anniversary %d VM-20 reserve %.8f, on the valuation date credit %.8f", y, got, want)
			}
		}
		want := interpolatedAnniversaries(k, av, f0)
		got := interpolatedAnniversaries(k, av, fund.reserve)
		t.Logf("spot %.12f, credit %.12f, reserve %.17g (valuation-date credit reference %.17g)", spot, closed, got, want)
		if baseline != 0 && got != baseline {
			t.Errorf("anniversary reserve %.17g, baseline %.17g", got, baseline)
		}
		if math.Abs(got-want) > 1e-8 {
			t.Errorf("month %d VM-20 reserve %.8f, on the valuation date credit %.8f", k, got, want)
		}
	}
	t.Run("24 month term", func(t *testing.T) { check(t, "PAR2Y", 96, 120, 114, 0) })
	t.Run("24 month term spans both anniversaries", func(t *testing.T) { check(t, "PAR2Y", 96, 120, 102, 0) })
	t.Run("12 month term", func(t *testing.T) { check(t, "PAR1Y", 108, 120, 114, 0) })
	t.Run("anniversary", func(t *testing.T) { check(t, "PAR2Y", 96, 120, 108, 463091.3723375547) })
}
