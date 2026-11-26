package projection

import (
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The in-force reader reads an IUL record: UL's fields, FIA's strategy
// fields and the premium allocation; a product that does not take the
// allocation rejects it.
func TestInforceReadsIULFields(t *testing.T) {
	l, err := LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+minimalFields+
		"  db_option: {position: 7}\n  strategies: {position: 8}\n  strategy_values: {position: 9}\n  strategy_premium_allocation: {position: 10}\n"))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("I1,1,45,20200315,100,1200,A,FIXED|CAP,1000|3000,0.25|0.75\nI2,2,45,20200315,100,1200,B,,,\n"), l, ProductIUL)
	if err != nil {
		t.Fatal(err)
	}
	if m := mps[0]; m.UniversalLife.DBOption != DBLevel || m.AccountValue.Value != 4000 || len(m.FIA.Strategies) != 2 ||
		len(m.FIA.PremiumAllocation) != 2 || m.FIA.PremiumAllocation[1] != 0.75 {
		t.Fatalf("record 1: %+v", m)
	}
	if m := mps[1]; m.UniversalLife.DBOption != DBIncreasing || len(m.FIA.Strategies) != 0 || m.FIA.PremiumAllocation != nil {
		t.Fatalf("record 2: %+v", m)
	}
	for data, want := range map[string]string{
		"I1,1,45,20200315,100,1200,C,FIXED,1000,1\n":                 "death benefit option C is not yet supported for product iul",
		"I1,1,45,20200315,100,1200,A,FIXED|CAP,1000|3000,1\n":        "1 strategy_premium_allocation shares for 2 strategies",
		"I1,1,45,20200315,100,1200,A,FIXED|CAP,1000|3000,0.5|0.6\n":  "strategy_premium_allocation sums to 1.1, not 1",
		"I1,1,45,20200315,100,1200,A,FIXED|CAP,1000|3000,-0.5|1.5\n": "strategy_premium_allocation for FIXED = -0.5 must not be negative",
		"I1,1,45,20200315,100,1200,A,,,1\n":                          "strategy_premium_allocation need strategies",
		"I1,1,45,20200315,100,1200,A,FIXED|CAP,1000,\n":              "1 strategy_values for 2 strategies",
		"I1,1,45,20200315,100,1200,A,FIXED|FIXED,1000|1,\n":          "strategy FIXED is listed twice",
		"I1,1,45,20200315,100,1200,A,FIXED,x,\n":                     "must be a list of numbers separated by |",
		"I1,1,45,20200315,100,1200,A,FIXED,1000,x\n":                 "must be a list of numbers separated by |",
	} {
		if _, err := ReadInforce(strings.NewReader(data), l, ProductIUL); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want mention of %q", data, err, want)
		}
	}
	// An FIA takes the allocation too (SPEC_8 A2), but not the face.
	if _, err := ReadInforce(strings.NewReader("F1,1,45,20200315,100,1200,,FIXED,1000,1\n"), withConstants(t, l, "account_value", ""), ProductFIA); err == nil ||
		!strings.Contains(err.Error(), "product fia does not take face") || strings.Contains(err.Error(), "strategy_premium_allocation") {
		t.Errorf("fia with an allocation: err %v", err)
	}
}

// iulFromUL turns a UL basis into an IUL basis with the same UL contract
// (but no crediting) over the given strategies.
func iulFromUL(b *assumptions.Basis, strategies ...assumptions.FIAStrategy) *assumptions.Basis {
	out := *b
	ul := *b.UniversalLife
	ul.Crediting = assumptions.Varying[assumptions.AVCrediting]{}
	out.UniversalLife = nil
	out.IndexedUniversalLife = &assumptions.IndexedUniversalLife{UL: &ul, ChargeSource: assumptions.ChargeProRata,
		Indexed: &assumptions.FixedIndexedAnnuity{ContractTerms: assumptions.ContractTerms{PremiumType: assumptions.FlexiblePremium, Scenario: ul.Scenario,
			InterestRates: ul.InterestRates, SurrenderCharge: assumptions.Flat([]float64{}), PartialWithdrawal: assumptions.Flat([]float64{})},
			Strategies: strategies}}
	return &out
}

func projectIUL(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductIUL, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// sameColumns checks every number column of two projections is the same,
// bit for bit.
func sameColumns(t *testing.T, a, b *CashFlows) {
	t.Helper()
	va, vb := reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem()
	n := 0
	for i := range va.NumField() {
		f := va.Type().Field(i)
		if !f.IsExported() || f.Type != reflect.TypeOf([]float64(nil)) {
			continue
		}
		x, y := va.Field(i).Interface().([]float64), vb.Field(i).Interface().([]float64)
		if !slices.Equal(x, y) {
			for m := range x {
				if x[m] != y[m] {
					t.Fatalf("%s month %d: %v vs %v", f.Name, m+1, x[m], y[m])
				}
			}
			t.Fatalf("%s: lengths %d and %d", f.Name, len(x), len(y))
		}
		n++
	}
	if n < 50 {
		t.Fatalf("only %d columns compared", n)
	}
}

// Identity 1: an IUL whose one strategy is fixed at the UL's crediting rate
// is that UL, cell by cell, with and without a secondary guarantee (which
// holds the policy at a zero account value).
func TestIULOneFixedStrategyIsUL(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 0.5 + float64(i)/200
	}
	for name, b := range map[string]*assumptions.Basis{
		"no guarantee": ulTestBasis(t, 0.002, 0.03),
		"guarantee":    sgBasis(t, 0.002, 0.03, sgShadow("sg", 0.03, 5, coi), sgCumulative("cum", 1000, 0.02)),
	} {
		t.Run(name, func(t *testing.T) {
			for _, mp := range []ModelPoint{ulPoint(30, 9000), sgPoint(36, 300)} {
				ul := projectUL(t, mp, b, 360)
				mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{mp.AccountValue.Value}}
				iul := projectIUL(t, mp, iulFromUL(b, fixedStrategy("FIX", 0.04)), 360)
				sameColumns(t, &ul.Flows, &iul.Flows)
				if (ul.Flows.SG == nil) != (iul.Flows.SG == nil) || !reflect.DeepEqual(ul.Summary.SG, iul.Summary.SG) {
					t.Fatalf("secondary guarantee summaries differ: %+v, %+v", ul.Summary.SG, iul.Summary.SG)
				}
				if ul.Flows.SG != nil && !slices.Equal(ul.Flows.SG.GuaranteeCost, iul.Flows.SG.GuaranteeCost) {
					t.Fatal("guarantee costs differ")
				}
			}
		})
	}
}

// Identity 2: an IUL with an FIA's strategies and no UL charges (no COI,
// fees or premium) has the FIA's account values, strategy by strategy. At
// cash_flow_timing 0: an IUL's contract steps are at the monthiversary and
// its exits at τ, while an FIA keeps every step at τ (USL02_1 Phase 2), so
// the two conventions coincide only at τ = 0.
func TestIULWithoutChargesIsFIA(t *testing.T) {
	fb, err := assumptions.LoadBasis("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fia := fb.FixedIndexedAnnuity
	fia.AnnuitizationRate, fia.PartialWithdrawal = assumptions.Flat(0.0), assumptions.Flat([]float64{}) // the FIA's own decrements
	ul := ulTestBasis(t, 0, 0).UniversalLife
	ul.COIScalar, ul.PremiumLoad, ul.PolicyFeeMonthly, ul.Per1000FaceMonthly = assumptions.Flat(0.0), assumptions.Flat([]float64{}), assumptions.Flat(0.0), assumptions.Flat([]float64{})
	ul.MaturityAge, ul.Crediting = assumptions.Flat(121.0), assumptions.Varying[assumptions.AVCrediting]{}
	ib := *fb
	ib.FixedIndexedAnnuity = nil
	ib.IndexedUniversalLife = &assumptions.IndexedUniversalLife{UL: ul, Indexed: fia, ChargeSource: assumptions.ChargeProRata}

	mps := readIn(t, "../testdata/modelpoints_fia.csv", "../testdata/inforce/actuarigo_fia.yaml", ProductFIA)
	compared := 0
	for _, mp := range mps {
		if mp.ID != "NINE_M65" && mp.ID != "TWO_YEAR_F62" && mp.ID != "THREE_F55" {
			continue
		}
		tau := 0.0
		cfg := Config{Product: ProductFIA, HorizonMonths: 480, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), CashFlowTiming: &tau}
		f, err := Project(mp, fb, cfg)
		if err != nil {
			t.Fatal(err)
		}
		mp.PremiumMode, mp.PayYears, mp.ModalPremium = Annual, 10, 0
		mp.UniversalLife.DBOption, mp.Face = DBLevel, 1 // a life product's face is above 0
		cfg.Product = ProductIUL
		i, err := Project(mp, &ib, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.Flows.AccountValue, i.Flows.AccountValue) || !slices.Equal(f.Flows.InForce, i.Flows.InForce) ||
			!slices.Equal(f.Flows.FIA.IndexCredits, i.Flows.FIA.IndexCredits) || f.Flows.FIA.PVOptionBudget != i.Flows.FIA.PVOptionBudget {
			t.Fatalf("%s: account values, in force, index credits or option budget differ", mp.ID)
		}
		for k, s := range f.Flows.FIA.Strategies {
			if !slices.Equal(s.AV, i.Flows.FIA.Strategies[k].AV) {
				t.Fatalf("%s: strategy %s's account value differs", mp.ID, s.Name)
			}
		}
		compared++
	}
	if compared != 3 {
		t.Fatalf("compared %d cells", compared)
	}
}

// readIn reads an in-force file for a product.
func readIn(t *testing.T, data, layout, product string) []ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(data)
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

// Identity 3: charge_source fixed_first is pro_rata when the fixed strategy
// is the only one.
func TestIULFixedFirstOneStrategy(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04))
	mp := ulPoint(30, 9000)
	mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{9000}}
	pro := projectIUL(t, mp, b, 360)
	b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
	first := projectIUL(t, mp, b, 360)
	sameColumns(t, &pro.Flows, &first.Flows)
}

// Under fixed_first the month's deductions come out of the fixed strategy
// while it covers them: the index strategy receives its share of premiums
// and the restored funds carry the fixed donor's growth. The total
// account value is unchanged, as is everything paid on it.
func TestIULFixedFirst(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	mp := ulPoint(30, 9000)
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{6000, 3000}}
	mp.FIA.PremiumAllocation = []float64{0.5, 0.5}
	pro := projectIUL(t, mp, b, 120)
	b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
	first := projectIUL(t, mp, b, 120)
	fix, idx := first.Flows.FIA.Strategies[0], first.Flows.FIA.Strategies[1]
	// Month 1 (policy month 30, no premium, no credit): the restored
	// indexed deduction carries the fixed donor's remaining-month growth.
	g := math.Pow(1.04, 1.0/12)
	want := repairFixedFirstIndexMonth(t, &first.Flows, 0, 6000, 3000, g, 1)
	if s := idx.AV[0] / first.Flows.InForce[1]; !near(s, want, 1e-9) {
		t.Fatalf("index strategy after month 1: %v per policy, want %v", s, want)
	}
	if fix.AV[0] >= pro.Flows.FIA.Strategies[0].AV[0] || idx.AV[0] <= pro.Flows.FIA.Strategies[1].AV[0] {
		t.Fatal("fixed_first should leave less in the fixed strategy and more in the index strategy than pro_rata")
	}
	// Month 7 (policy month 36, the anniversary: the premium): the index
	// strategy gets its half of the net premium and the donor's growth.
	before, after := idx.AV[5]/first.Flows.InForce[6], idx.AV[6]/first.Flows.InForce[7]
	netHalf := 1200 * 0.5 * (1 - 0.06)
	want = repairFixedFirstIndexMonth(t, &first.Flows, 6, fix.AV[5]/first.Flows.InForce[6]+netHalf, before+netHalf, g, 1)
	if !near(after, want, 1e-9) {
		t.Fatalf("index strategy in the premium month: %v to %v, want %v", before, after, want)
	}
	// The total is pro_rata's to rounding in month 1 (no interest differs
	// before τ), and every month the strategies sum to it.
	if !near(first.Flows.AccountValue[0], pro.Flows.AccountValue[0], 1e-9*pro.Flows.AccountValue[0]) {
		t.Fatalf("month 1 account value %v, pro rata %v", first.Flows.AccountValue[0], pro.Flows.AccountValue[0])
	}
	for m := range first.Flows.AccountValue {
		if !near(fix.AV[m]+idx.AV[m], first.Flows.AccountValue[m], 1e-9*math.Max(1, first.Flows.AccountValue[m])) || fix.AV[m] < 0 {
			t.Fatalf("month %d: strategies %v + %v, account value %v", m+1, fix.AV[m], idx.AV[m], first.Flows.AccountValue[m])
		}
	}
	// With no premium the fixed strategy runs out, and the deductions then
	// come from the index strategy.
	mp.ModalPremium = 0
	dry := projectIUL(t, mp, b, 240)
	fix, idx = dry.Flows.FIA.Strategies[0], dry.Flows.FIA.Strategies[1]
	out := slices.IndexFunc(fix.AV, func(x float64) bool { return x < 1e-6 })
	if out < 0 || out+13 >= len(idx.AV) || idx.AV[out+13] >= idx.AV[out+1] || idx.AV[out+1] <= 0 {
		t.Fatalf("the fixed strategy should run out (month %d) and the index strategy then pay the deductions", out+1)
	}
}

// Identity 4: the secondary guarantee identities hold on an IUL cell with
// index strategies: a shadow account with no charges credited as the
// strategies are is the account value; a cumulative premium test with no
// interest is the specified premium test, and its premiums paid a shadow
// account with no charges.
func TestIULSecondaryGuaranteeIdentities(t *testing.T) {
	noCOI := make([]float64, 121)
	b := sgBasis(t, 0.001, 0.02, sgShadow("sg", 0.04, 0, noCOI), sgCumulative("cum", 1500, 0), sgSpecified("spec", 1500), sgShadow("paid", 0, 0, noCOI))
	u := b.UniversalLife
	u.PremiumLoad, u.PolicyFeeMonthly, u.Per1000FaceMonthly, u.COIScalar = assumptions.Flat([]float64(nil)), assumptions.Flat(0.0), assumptions.Flat([]float64(nil)), assumptions.Flat(0.0)
	ib := iulFromUL(b, fixedStrategy("A", 0.04), fixedStrategy("B", 0.04))
	mp := ulPoint(0, 0)
	mp.PremiumMode, mp.ModalPremium = Monthly, 1200.0/12 // underpays, so the premium tests fail
	mp.FIA = FIATerms{Strategies: []string{"A", "B"}, Values: []float64{0, 0}}
	mp.FIA.PremiumAllocation = []float64{0.3, 0.7}
	r := projectIUL(t, mp, ib, 360)
	f := r.Flows.SG
	sg, cum, spec, paid := sgGuarantee(f, "sg"), sgGuarantee(f, "cum"), sgGuarantee(f, "spec"), sgGuarantee(f, "paid")
	failed := false
	for m := range r.Flows.AccountValue {
		if !near(sg.Shadow[m], r.Flows.AccountValue[m], 1e-9*math.Max(1, r.Flows.AccountValue[m])) {
			t.Fatalf("month %d: shadow %v, account value %v", m, sg.Shadow[m], r.Flows.AccountValue[m])
		}
		if cum.Pass[m] != spec.Pass[m] || cum.PremiumsPaid[m] != spec.PremiumsPaid[m] || cum.MinimumDue[m] != spec.MinimumDue[m] ||
			!near(cum.PremiumsPaid[m], paid.ShadowAtTiming[m], 1e-9*math.Max(1, cum.PremiumsPaid[m])) {
			t.Fatalf("month %d: cumulative %v %v, specified %v %v, paid shadow %v", m, cum.PremiumsPaid[m], cum.MinimumDue[m],
				spec.PremiumsPaid[m], spec.MinimumDue[m], paid.ShadowAtTiming[m])
		}
		failed = failed || cum.Pass[m] == 0
	}
	if !failed {
		t.Fatal("the premium tests never failed: the test proves little")
	}
}

// A record with no strategies yet takes the basis' default allocation,
// every strategy starting at 0; without a default it is an error, as is an
// account value with no strategies, an unknown strategy, and dynamic lapse
// without a fixed strategy.
func TestIULDefaultAllocationAndErrors(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	b.IndexedUniversalLife.DefaultPremiumAllocation = []assumptions.StrategyShare{{Name: "FIX", Share: 0.25}, {Name: "IDX", Share: 0.75}}
	mp := ulPoint(0, 0)
	r := projectIUL(t, mp, b, 24)
	if s := r.Flows.FIA.Strategies; len(s) != 2 || s[0].Name != "FIX" || !near(s[1].AV[0]/(s[0].AV[0]+s[1].AV[0]), 0.75, 0.01) {
		t.Fatalf("default allocation strategies %+v", s)
	}
	check := func(name string, mp ModelPoint, b *assumptions.Basis, want string) {
		t.Helper()
		if _, err := Project(mp, b, Config{Product: ProductIUL, HorizonMonths: 24}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want mention of %q", name, err, want)
		}
	}
	check("account value, no strategies", ulPoint(0, 500), b, "account_value 500 and no strategies")
	none := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04))
	check("no default", ulPoint(0, 0), none, "or indexed_universal_life.default_premium_allocation in the basis")
	unknown := ulPoint(0, 0)
	unknown.FIA = FIATerms{Strategies: []string{"GOLD"}, Values: []float64{0}}
	check("unknown", unknown, none, "strategy GOLD is not in the basis' indexed_universal_life.strategies (FIX)")
	idxOnly := ulPoint(0, 0)
	idxOnly.FIA = FIATerms{Strategies: []string{"IDX"}, Values: []float64{0}}
	dyn := *b
	dyn.DynamicLapse = assumptions.Flat(&assumptions.DynamicLapse{Market: scenarios.RateSource{Rate: 0.05}, Sensitivity: 1, Floor: 0.5, Cap: 2})
	check("dynamic lapse", idxOnly, &dyn, "holds no fixed strategy")
	single := ulPoint(0, 0)
	single.PremiumMode, single.PayYears = Single, 1
	check("single premium", single, b, "product iul takes a planned premium by a mode")
}

// A record listing its strategies, every value 0, and no allocation takes
// the basis' default allocation (25/75), as the same record listing no
// strategies does and as an FIA's does (fiaAllocation): the same columns,
// bit for bit; read, it is checked against the default (checkIULBasis).
func TestIULZeroValuesTakeTheDefault(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	b.IndexedUniversalLife.DefaultPremiumAllocation = []assumptions.StrategyShare{{Name: "FIX", Share: 0.25}, {Name: "IDX", Share: 0.75}}
	listed := ulPoint(0, 0)
	listed.ID = "NEW_ZERO_VALUES"
	listed.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{0, 0}}
	r := projectIUL(t, listed, b, 24)
	if s := r.Flows.FIA.Strategies; !near(s[1].AV[0]/(s[0].AV[0]+s[1].AV[0]), 0.75, 0.01) {
		t.Fatalf("zero values: index strategy share %v, want about 0.75", s[1].AV[0]/(s[0].AV[0]+s[1].AV[0]))
	}
	none := ulPoint(0, 0)
	none.ID = listed.ID
	nr := projectIUL(t, none, b, 24)
	sameColumns(t, &r.Flows, &nr.Flows)
	if err := listed.checkIULBasis(b); err != nil {
		t.Fatal(err)
	}
	other := listed
	other.FIA = FIATerms{Strategies: []string{"IDX", "IDX2"}, Values: []float64{0, 0}}
	b2 := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06), specifiedStrategy("IDX2", 12, 0.05))
	b2.IndexedUniversalLife.DefaultPremiumAllocation = b.IndexedUniversalLife.DefaultPremiumAllocation
	if err := other.checkIULBasis(b2); err == nil || !strings.Contains(err.Error(), "strategy IDX2 is not in indexed_universal_life.default_premium_allocation") {
		t.Errorf("a strategy the default does not name: err %v", err)
	}
}

// A record's current rate obeys the rule of the basis parameter it
// overrides: a participation rate of -0.5 (which would turn a -11.96%
// return into a +5.98% credit) is an error naming the record, the strategy
// and the parameter, as the line is read and as it is projected, on an FIA
// and an IUL; a cap below the floor and a monthly cap below 0 too.
func TestCurrentRatesObeyTheBasis(t *testing.T) {
	par := assumptions.FIAStrategy{Name: "PAR", Method: assumptions.FIAParticipation, TermMonths: 12,
		IndexReturns: assumptions.Flat([]float64{-0.1196}), Participation: assumptions.Flat([]float64{0.5}), Spread: assumptions.Flat([]float64{0})}
	fb := fiaTestBasis(t, 0, 0, par, fixedStrategy("FIX", 0.03))
	mp := fiaPoint("REC1", 6, []string{"PAR", "FIX"}, []float64{5000, 5000})
	mp.FIA.CurrentRates = []*float64{ptr(-0.5), nil}
	const want = "REC1: strategy_current_rates for PAR (its participation rate) = -0.5 must not be negative"
	if err := mp.checkBasis(ProductFIA, fb); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("FIA read: err %v, want mention of %q", err, want)
	}
	if _, err := Project(mp, fb, Config{Product: ProductFIA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("FIA projected: err %v, want mention of %q", err, want)
	}
	ib := iulFromUL(ulTestBasis(t, 0.002, 0.03), par, fixedStrategy("FIX", 0.04))
	ip := ulPoint(6, 10000)
	ip.ID = "REC1"
	ip.FIA = FIATerms{Strategies: []string{"PAR", "FIX"}, Values: []float64{5000, 5000}, CurrentRates: []*float64{ptr(-0.5), nil}}
	if err := ip.checkIULBasis(ib); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("IUL read: err %v, want mention of %q", err, want)
	}
	if _, err := Project(ip, ib, Config{Product: ProductIUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("IUL projected: err %v, want mention of %q", err, want)
	}
	for _, c := range []struct {
		s    assumptions.FIAStrategy
		r    float64
		want string
	}{
		{assumptions.FIAStrategy{Name: "CAP", Method: assumptions.FIACap, Floor: 0.01}, 0.005, "strategy_current_rates for CAP (its cap) = 0.005 is below the floor 0.01"},
		{assumptions.FIAStrategy{Name: "SUM", Method: assumptions.FIAMonthlySum}, -0.01, "strategy_current_rates for SUM (its monthly cap) = -0.01 must not be negative"},
		{assumptions.FIAStrategy{Name: "SPR", Method: assumptions.FIASpread}, -1, "strategy_current_rates for SPR (its spread) = -1"},
		{assumptions.FIAStrategy{Name: "SPR", Method: assumptions.FIASpread}, -0.5, ""},
		{assumptions.FIAStrategy{Name: "FIX", Method: assumptions.FIAFixed}, -0.01, ""},
	} {
		err := checkCurrentRate("R", &c.s, c.r)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s %v: err %v, want %q", c.s.Name, c.r, err, c.want)
		}
	}
}

// Under fixed_first the partial withdrawals come out of the fixed strategy
// first too: with no premium, in a month with no index credit, the index
// strategy keeps its value exactly while the fixed strategy pays the
// withdrawal and the charges, and the withdrawal paid is pro_rata's.
func TestIULFixedFirstWithdrawals(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	b.IndexedUniversalLife.UL.PartialWithdrawal = assumptions.Flat([]float64{0.06})
	mp := ulPoint(30, 9000)
	mp.ModalPremium = 0
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{6000, 3000}}
	pro := projectIUL(t, mp, b, 6)
	b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
	first := projectIUL(t, mp, b, 6)
	if w := first.Flows.PartialWithdrawals[0]; w <= 0 || w != pro.Flows.PartialWithdrawals[0] {
		t.Fatalf("withdrawals %v (fixed_first) and %v (pro_rata)", w, pro.Flows.PartialWithdrawals[0])
	}
	preF, preI := 6000.0, 3000.0
	for m := range 5 { // policy months 30 to 34: no credit, no premium
		idx, fix := first.Flows.FIA.Strategies[1], first.Flows.FIA.Strategies[0]
		want := repairFixedFirstIndexMonth(t, &first.Flows, m, preF, preI, math.Pow(1.04, 1.0/12), 1)
		if s := idx.AV[m] / first.Flows.InForce[m+1]; !near(s, want, 1e-9) {
			t.Fatalf("month %d: index strategy %v per policy, want %v including donor growth", m+1, s, want)
		}
		preF, preI = fix.AV[m]/first.Flows.InForce[m+1], idx.AV[m]/first.Flows.InForce[m+1]
		if pro.Flows.FIA.Strategies[1].AV[m] >= idx.AV[m] || fix.AV[m] >= pro.Flows.FIA.Strategies[0].AV[m] {
			t.Fatalf("month %d: pro_rata should take the withdrawal from the index strategy too", m+1)
		}
	}
}

// SPEC_30c Part 3: an index term ending as the contract matures pays the
// maturing policies its credit. One strategy with a 12-month term crediting
// 8%, no decrements, maturity at age 60 (the end of policy month 179, a
// term end): the maturity benefit is the policies maturing × AV(τ) × 1.08,
// and that month's interest is the credit, AV(τ) × 0.08 each.
func TestMaturityTermCredit(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0, 0), specifiedStrategy("IDX", 12, 0.08))
	b.IndexedUniversalLife.UL.MaturityAge = assumptions.Flat(60.0)
	mp := ulPoint(168, 20000)
	mp.FIA = FIATerms{Strategies: []string{"IDX"}, Values: []float64{20000}}
	f := projectIUL(t, mp, b, 12).Flows
	m := 11 // policy month 179
	n := f.MaturityCount[m]
	if n != 10 || f.InForce[m] != 10 {
		t.Fatalf("maturing %v of %v, want all 10", n, f.InForce[m])
	}
	// No premium that month and no growth to τ on an indexed account: the
	// account value at τ is the start's less the month's charges.
	avTau := (f.AccountValueBOM[m] - f.PolicyFees[m] - f.Per1000Charges[m] - f.COICharges[m] - f.MEFees[m] - f.RiderFees[m] - f.AssetFees[m]) / n
	if f.Premiums[m] != 0 || avTau <= 0 {
		t.Fatalf("test setup: premium %v, account value at τ %v", f.Premiums[m], avTau)
	}
	if want := n * avTau * 1.08; !near(f.Maturities[m], want, 1e-9*want) {
		t.Errorf("maturities %v, want %v", f.Maturities[m], want)
	}
	if want := n * avTau * 0.08; !near(f.InterestCredited[m], want, 1e-9*want) {
		t.Errorf("interest %v, want the credit %v", f.InterestCredited[m], want)
	}
	if f.AccountValue[m] != 0 {
		t.Errorf("account value left %v", f.AccountValue[m])
	}
}
