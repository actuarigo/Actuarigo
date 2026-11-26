package projection

import (
	"math"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Tests of the term and rider fixes (SPEC_40e): a rider's own premium
// period, ages outside a table, the linear shock lapse under total_year,
// accelerated CI with no residual face, and the load report's first-year
// premium and post-level term outputs.

// tableOver is a select table (select period 2) with the same q
// everywhere, for issue ages from to to.
func tableOver(t *testing.T, name string, from, to int, q string) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := from; a <= to; a++ {
		addSelectTestRates(&sb, a, q, q, q)
	}
	tbl, err := assumptions.ReadSelectUltimateCSV(name, strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// limitedPayTerm is a 20-year term at 40 paying 5 annual premiums.
var limitedPayTerm = ModelPoint{ID: "lp", IssueAge: 40, Face: 100000, PolicyCount: 100, PremiumMode: Annual, PayYears: 5, ModalPremium: 500,
	Traditional: TraditionalTerms{CoverageYears: 20}}

// riderTermAndADB are a 10-year insured term rider (2 per 1,000) and a
// 10-year ADB (1 per 1,000), with the premium period given.
func riderTermAndADB(t *testing.T, premiumYears int) []*assumptions.Rider {
	return []*assumptions.Rider{
		{Name: "TERM", Kind: assumptions.RiderTerm, Life: assumptions.LifeInsured, Premium: assumptions.Flat(flatRate(t, "2", true)),
			TermYears: 10, PremiumYears: premiumYears},
		{Name: "ADB", Kind: assumptions.RiderAccidentalDeath, ClaimRate: assumptions.Flat(flatRate(t, "0.001", false)),
			Premium: assumptions.Flat(flatRate(t, "1", true)), TermYears: 10, PremiumYears: premiumYears},
	}
}

func projectRiders(t *testing.T, b *assumptions.Basis, product string, mp ModelPoint, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: product, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// 1. With premium_years 10 a 5-pay base's 10-year riders are paid for in
// years 6-10 on the base's mode (payers × rate × benefit / 1,000 / payments
// a year); without it, nothing after the base's premiums.
func TestRiderPremiumYears(t *testing.T) {
	b := basisWith(flatTable(t, 0.002))
	b.DiscountRate = 0.05
	mp := limitedPayTerm
	mp.Riders = RiderTerms{Attached: []RiderAttachment{{Name: "TERM", Amount: ptr(50000)}, {Name: "ADB", Amount: ptr(20000)}}}
	amounts, rates := []float64{50000, 20000}, []float64{2, 1}
	for _, years := range []int{0, 10} {
		b := basisWithRiders(b, riderTermAndADB(t, years)...)
		r := projectRiders(t, b, ProductTerm, mp, 240)
		c := r.Flows
		for i, col := range c.Riders.ByRider {
			for m := range c.InForce {
				want := 0.0
				if m%12 == 0 && m < 120 && (m < 60 || years == 10) {
					want = c.InForce[m] * rates[i] / 1000 * amounts[i] / 1
				}
				if !relNear(col.Premiums[m], want, 1e-12) {
					t.Fatalf("premium_years %d, %s month %d: premium %v, want %v", years, col.Name, m+1, col.Premiums[m], want)
				}
			}
		}
		if years == 10 && c.Riders.Premiums[72] == 0 {
			t.Fatal("no rider premium in year 7")
		}
	}
	// premium_years below the base's premium period stops them sooner.
	short := basisWithRiders(b, riderTermAndADB(t, 3)...)
	c := projectRiders(t, short, ProductTerm, mp, 240).Flows
	if c.Riders.Premiums[24] == 0 || c.Riders.Premiums[36] != 0 || c.Riders.Premiums[48] != 0 {
		t.Errorf("premium_years 3: premiums %v, %v, %v in years 3-5", c.Riders.Premiums[24], c.Riders.Premiums[36], c.Riders.Premiums[48])
	}
	// The rider's own mode after the base's premiums: monthly from year 6.
	monthly := riderTermAndADB(t, 10)
	monthly[0].PremiumMode, monthly[1].PremiumMode = "monthly", "monthly"
	c = projectRiders(t, basisWithRiders(b, monthly...), ProductTerm, mp, 240).Flows
	for m := 0; m < 120; m++ {
		want := 0.0
		switch {
		case m < 60 && m%12 == 0:
			want = c.InForce[m] * 2 / 1000 * 50000
		case m >= 60:
			want = c.InForce[m] * 2 / 1000 * 50000 / 12
		}
		if !relNear(c.Riders.ByRider[0].Premiums[m], want, 1e-12) {
			t.Fatalf("monthly after the base: month %d premium %v, want %v", m+1, c.Riders.ByRider[0].Premiums[m], want)
		}
	}
}

// 1. On a single premium base a rider's premium is paid annually, in
// advance at each anniversary, to the end of its cover: single premium
// whole life at 35 with an ADB of 100,000 to 70.
func TestRiderOnSinglePremiumBase(t *testing.T) {
	b := basisWith(flatTable(t, 0.002))
	b.DiscountRate = 0.05
	adb := &assumptions.Rider{Name: "ADB", Kind: assumptions.RiderAccidentalDeath, ClaimRate: assumptions.Flat(flatRate(t, "0.0005", false)),
		Premium: assumptions.Flat(flatRate(t, "1.2", true)), ToAge: 70}
	mp := ModelPoint{ID: "sp", IssueAge: 35, Face: 100000, PolicyCount: 10, PremiumMode: Single, PayYears: 1, ModalPremium: 30000}
	mp = attach(mp, "ADB", ptr(100000), nil)
	c := projectRiders(t, basisWithRiders(b, adb), ProductWholeLife, mp, 600).Flows
	paid := 0
	for m := range c.InForce {
		want := 0.0
		if m%12 == 0 && 35+m/12 < 70 {
			want = c.InForce[m] * 1.2 / 1000 * 100000
			paid++
		}
		if !relNear(c.Riders.Premiums[m], want, 1e-12) {
			t.Fatalf("month %d: rider premium %v, want %v", m+1, c.Riders.Premiums[m], want)
		}
	}
	if paid != 35 {
		t.Errorf("%d annual rider premiums, want 35 (ages 35 to 69)", paid)
	}
	// A premium_mode pays it by that mode instead; premium_years ends it.
	q := *adb
	q.PremiumMode, q.PremiumYears = "quarterly", 10
	c = projectRiders(t, basisWithRiders(b, &q), ProductWholeLife, mp, 600).Flows
	for m := range c.InForce {
		want := 0.0
		if m%3 == 0 && m < 120 {
			want = c.InForce[m] * 1.2 / 1000 * 100000 / 4
		}
		if !relNear(c.Riders.Premiums[m], want, 1e-12) {
			t.Fatalf("quarterly, 10 years: month %d premium %v, want %v", m+1, c.Riders.Premiums[m], want)
		}
	}
}

// rateCSV writes an ultimate rate table, the same rate at every age from 0
// to 120.
func rateCSV(t *testing.T, name, rate string) string {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("attained_age,rate\n")
	for a := 0; a <= 120; a++ {
		sb.WriteString(strconv.Itoa(a) + "," + rate + "\n")
	}
	return writeTemp(t, name, sb.String())
}

// termBasisWith is the term fixture's basis with body added (its keys
// replacing the fixture's), loaded.
func termBasisWith(t *testing.T, body string) (*assumptions.Basis, error) {
	t.Helper()
	abs, err := filepath.Abs("../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return assumptions.LoadBasis(writeTemp(t, "basis.yaml", "format_version: 2\nextends: "+abs+"\n"+body))
}

// 1. The new keys load and are checked.
func TestRiderPremiumYearsLoads(t *testing.T) {
	q, per1000 := rateCSV(t, "q.csv", "0.001"), rateCSV(t, "p.csv", "1")
	for _, c := range []struct{ rider, want string }{
		{"  - {name: ADB, kind: accidental_death, claim_rate: {table: Q}, premium_per_1000: {table: P}, premium_years: 10, premium_mode: monthly}\n", ""},
		{"  - {name: ADB, kind: accidental_death, claim_rate: {table: Q}, premium_per_1000: {table: P}, premium_years: 0}\n", "premium_years"},
		{"  - {name: ADB, kind: accidental_death, claim_rate: {table: Q}, premium_per_1000: {table: P}, premium_mode: single}\n", "premium_mode"},
		{"  - {name: WP, kind: claim_cost, claim_cost_per_1000: {table: P}, benefit_basis: face, premium_pct_of_base_premium: 0.05, premium_mode: annual}\n", "premium_mode goes with premium_per_1000"},
	} {
		b, err := termBasisWith(t, "riders:\n"+strings.NewReplacer("Q", q, "P", per1000).Replace(c.rider))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.rider, err)
		case c.want == "" && (b.Riders[0].PremiumYears != 10 || b.Riders[0].PremiumMode != "monthly"):
			t.Errorf("loaded %+v", b.Riders[0])
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: got %v, want %q", c.rider, err, c.want)
		}
	}
}

// 2. The age at the premium jump must be among the mortality table's issue
// ages when deterioration reads newly select rates; with no effectiveness
// it is not read, so not checked.
func TestJumpAgeOutsideTable(t *testing.T) {
	b := pltBasis(t, 1, 0.9)
	b.MortalityTable = assumptions.Flat(tableOver(t, "to45", 18, 45, "0.002")) // pltPolicy10 jumps at 50
	_, err := Project(pltPolicy10, b, Config{Product: ProductTerm, HorizonMonths: 300})
	if err == nil || !strings.Contains(err.Error(), "newly select at age 50") || !strings.Contains(err.Error(), "outside the table") {
		t.Errorf("jump age 50 on a table to 45: %v", err)
	}
	// When the record loads.
	if err := pltPolicy10.checkJumpAge(b); err == nil || !strings.Contains(err.Error(), "age at the premium jump, 50") {
		t.Errorf("reader check: %v", err)
	}
	off := pltBasis(t, 0, 0.9)
	off.MortalityTable = b.MortalityTable
	if _, err := Project(pltPolicy10, off, Config{Product: ProductTerm, HorizonMonths: 300}); err != nil {
		t.Errorf("no deterioration: %v", err)
	}
	if err := pltPolicy10.checkJumpAge(off); err != nil {
		t.Errorf("no deterioration, reader check: %v", err)
	}
	// The cohort method's later groups: a selective lapse at the end of the
	// first post-level year adds a group newly select at 51, off a table
	// that stops at 50.
	co := pltBasis(t, 1, 0.9)
	co.MortalityTable = assumptions.Flat(tableOver(t, "to50", 18, 50, "0.002"))
	co.PostLevelTerm.Method = assumptions.CohortDeterioration
	co.PostLevelTerm.ExcessLapseReference = assumptions.Flat([]float64{0.01})
	if err := pltPolicy10.checkJumpAge(co); err != nil {
		t.Errorf("cohort, jump at 50 on a table to 50: %v", err)
	}
	if _, err := Project(pltPolicy10, co, Config{Product: ProductTerm, HorizonMonths: 300}); err == nil || !strings.Contains(err.Error(), "newly select at age 51") {
		t.Errorf("cohort group at 51 on a table to 50: %v", err)
	}
}

// 2. Deterioration on a table with no select period is a load error.
func TestDeteriorationNeedsSelect(t *testing.T) {
	ult, err := assumptions.LoadSelectUltimateCSV(rateCSV(t, "ult.csv", "0.01"))
	if err != nil {
		t.Fatal(err)
	}
	b := pltBasis(t, 1, 0.9)
	b.MortalityTable = assumptions.Flat(ult)
	if _, err := Project(pltPolicy10, b, Config{Product: ProductTerm, HorizonMonths: 300}); err == nil || !strings.Contains(err.Error(), "deterioration needs select rates") {
		t.Errorf("projection: %v", err)
	}
	plt := "mortality: {table: " + rateCSV(t, "ult.csv", "0.01") + "}\npost_level_term:\n  art_premium_per_1000: {start_age: 40, rates: [5, 6]}\n" +
		"  shock_lapse_per_jump_ratio: 0.03\n  shock_lapse_max: 0.9\n  deterioration_effectiveness: "
	if _, err := termBasisWith(t, plt+"0.5\n"); err == nil || !strings.Contains(err.Error(), "deterioration needs select rates") {
		t.Errorf("load: %v", err)
	}
	for _, ok := range []string{"0\n", "0.5\n  deterioration_method: flat_multiple\n  flat_multiple: [1.2]\n"} {
		if _, err := termBasisWith(t, plt+ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

// 2. A secondary life's issue age must be among its table's issue ages:
// the rider's mortality, else the base's.
func TestSecondaryLifeOutsideTable(t *testing.T) {
	b := basisWith(tableOver(t, "to95", 0, 95, "0.002"))
	b.DiscountRate = 0.05
	own := &assumptions.Rider{Name: "S", Kind: assumptions.RiderTerm, Life: assumptions.LifeSecondary,
		Mortality: assumptions.Flat(&assumptions.RiderRate{Table: tableOver(t, "spouse_to95", 0, 95, "0.003"), Scalar: 1})}
	baseMort := &assumptions.Rider{Name: "S", Kind: assumptions.RiderTerm, Life: assumptions.LifeSecondary}
	mp := ModelPoint{ID: "sec", IssueAge: 40, Face: 100000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 300,
		Traditional: TraditionalTerms{CoverageYears: 20}}
	for _, r := range []*assumptions.Rider{own, baseMort} {
		rb := basisWithRiders(b, r)
		old := attach(mp, "S", ptr(50000), &SecondaryLife{Sex: assumptions.Female, IssueAge: 100})
		if err := old.checkSecondaryLife(rb); err == nil || !strings.Contains(err.Error(), "rider_life_issue_age") || !strings.Contains(err.Error(), "issue age 100 is outside the table (issue ages 0 to 95)") {
			t.Errorf("reader check, mortality %v: %v", r.Mortality.IsSet(), err)
		}
		if _, err := Project(old, rb, Config{Product: ProductTerm, HorizonMonths: 240}); err == nil || !strings.Contains(err.Error(), "rider_life_issue_age") {
			t.Errorf("projection, mortality %v: %v", r.Mortality.IsSet(), err)
		}
		ok := attach(mp, "S", ptr(50000), &SecondaryLife{Sex: assumptions.Female, IssueAge: 95})
		if _, err := Project(ok, rb, Config{Product: ProductTerm, HorizonMonths: 240}); err != nil {
			t.Errorf("issue age 95: %v", err)
		}
	}
}

// 2. When the record loads: the in-force reader rejects a jump age or a
// secondary life outside the table.
func TestReaderRejectsAgesOutsideTables(t *testing.T) {
	l := writeTemp(t, "layout.yaml", `
name: plt
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {value: M}
  issue_age: {value: 40}
  issue_date: {value: "2020-01-01"}
  face: {value: 100000}
  policy_count: {value: 1}
  premium_mode: {value: annual}
  pay_years: {value: 10}
  modal_premium: {value: 200}
  coverage_years: {value: 10}
  plt_to_age: {column: plt_to_age}
  riders: {column: riders}
  rider_life_sex: {column: rider_life_sex}
  rider_life_issue_age: {column: rider_life_issue_age}
`)
	b := pltBasis(t, 1, 0.9)
	b.MortalityTable = assumptions.Flat(tableOver(t, "to45", 18, 45, "0.002"))
	b = basisWithRiders(b, &assumptions.Rider{Name: "S", Kind: assumptions.RiderTerm, Life: assumptions.LifeSecondary})
	for _, c := range []struct{ row, want string }{
		{"X,60,,,", "age at the premium jump, 50"},
		{"X,,S=1000,F,46", "rider_life_issue_age: the secondary life's mortality, to45: issue age 46 is outside the table"},
		{"X,,S=1000,F,45", ""},
	} {
		layout, err := LoadInforceLayout(l)
		if err != nil {
			t.Fatal(err)
		}
		ir, err := NewInforceReader(strings.NewReader("id,plt_to_age,riders,rider_life_sex,rider_life_issue_age\n"+c.row+"\n"), layout)
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductTerm); err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(b)
		_, err = ir.Next()
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.row, err, c.want)
		}
	}
}

// 3. The linear shock lapse under total_year is a load error; the table
// form loads.
func TestTotalYearNeedsTable(t *testing.T) {
	file := "post_level_term:\n  art_premium_per_1000: {start_age: 40, rates: [5, 6]}\n  deterioration_effectiveness: 0.5\n  shock_lapse_basis: total_year\n"
	_, err := termBasisWith(t, file+"  shock_lapse_per_jump_ratio: 0.03\n  shock_lapse_max: 0.9\n")
	if err == nil || !strings.Contains(err.Error(), "total_year goes with shock_lapse_by_jump_ratio") {
		t.Errorf("linear under total_year: %v", err)
	}
	if _, err := termBasisWith(t, file+"  shock_lapse_by_jump_ratio: [[1.5, 0.2]]\n"); err != nil {
		t.Errorf("table under total_year: %v", err)
	}
}

// 4. Accelerated CI with a residual death benefit and the whole face
// accelerated leaves no residual group: the claimants leave at the claim,
// exactly as with no residual death benefit, so nothing is in force, or
// maintained, once the base is gone.
func TestAcceleratedCINoResidualFace(t *testing.T) {
	base := endowBasis(t, "liability_assumptions_wl.yaml")
	for _, mp := range riderCells(t, ProductWholeLife, "modelpoints_riders_wl.csv") {
		mp.Riders = RiderTerms{}
		res := projectOn(t, basisWithRiders(base, ciRider(t, "0.02", true, false)), ProductWholeLife, attach(mp, "CI", ptr(1), nil))
		none := projectOn(t, basisWithRiders(base, ciRider(t, "0.02", false, false)), ProductWholeLife, attach(mp, "CI", ptr(1), nil))
		if !reflect.DeepEqual(floatColumns(&res.Flows), floatColumns(&none.Flows)) || res.PV != none.PV || res.EndInForce != none.EndInForce {
			t.Errorf("%s: a residual death benefit on the whole face differs from none", mp.ID)
		}
		rf := res.Flows.Riders
		for m := range rf.ResidualInForce {
			if rf.ResidualInForce[m] != 0 || rf.ResidualDeathBenefits[m] != 0 {
				t.Fatalf("%s month %d: residual group %v", mp.ID, m+1, rf.ResidualInForce[m])
			}
		}
		if rf.CIIncidence[0] == 0 {
			t.Fatalf("%s: no claims", mp.ID)
		}
	}
}

// 5. The load report's annual premium is what the projection takes in its
// first year: on the basis' face pattern, from the record's true duration,
// and no ART premium after a post-level term policy's cover.
func TestFirstYearPremiumAsProjected(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	// A % of face premium on a decreasing face, a month-end valuation and a
	// mid-month one.
	b := basisWith(flatTable(t, 0))
	b.DiscountRate = 0.05
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
	b.Premium = &assumptions.Premium{Type: assumptions.FixedPct, PctOf: assumptions.PctOfFace, PctByPolicyYear: assumptions.Flat([]float64{0.005})}
	b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{FaceByPolicyYear: []float64{1, 0.9, 0.8, 0.7, 0.6, 0.5, 0.4, 0.3, 0.2, 0.1}})
	for _, c := range []struct {
		issue time.Time
		mode  PremiumMode
		val   time.Time
	}{
		{time.Date(2021, 2, 1, 0, 0, 0, 0, time.UTC), Annual, val},
		{time.Date(2021, 7, 1, 0, 0, 0, 0, time.UTC), Monthly, val},
		{time.Date(2021, 2, 1, 0, 0, 0, 0, time.UTC), Monthly, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)},
	} {
		mp := ModelPoint{ID: "dec", IssueAge: 40, IssueDate: c.issue, Face: 100000, PolicyCount: 1, PremiumMode: c.mode, PayYears: 10, ModalPremium: 1,
			Traditional: TraditionalTerms{CoverageYears: 10}}
		e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 120, ValuationDate: c.val})
		if err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		// The premiums projected in the 12 policy months from the first
		// unpaid one.
		dur, paid := ValuationDuration(c.issue, c.val), ValuationPaidMonths(c.issue, c.val)
		projected := 0.0
		for m := paid - dur; m < paid-dur+12; m++ {
			projected += r.Flows.Premiums[m]
		}
		got := FirstYearPremium(&mp, b, dur, paid)
		if !relNear(got, projected, 1e-12) || got == 0 {
			t.Errorf("%s %s: first-year premium %v, projected %v", c.issue.Format(yamlx.DateLayout), c.mode, got, projected)
		}
		if mp.Traditional.FacePattern != nil || mp.Premium != nil || mp.PaidMonths != 0 {
			t.Error("FirstYearPremium changed the record")
		}
	}
	// Post-level term: the ART premium in the first post-level year, and
	// none in the year after its cover ends.
	pb := pltBasis(t, 1, 0.9)
	if got, want := FirstYearPremium(&pltPolicy10, pb, 120, 120), artRate(50)*100; !relNear(got, want, 1e-12) {
		t.Errorf("first ART year: %v, want %v", got, want)
	}
	if got := FirstYearPremium(&pltPolicy10, pb, 235, 235); got != 0 {
		t.Errorf("after cover ends: %v, want 0", got)
	}
}

// 5. No premium falls due, and no ART rate shows, once a post-level term
// policy's cover ends.
func TestNoARTPremiumAfterCover(t *testing.T) {
	r := projectTerm(t, pltPolicy10, pltBasis(t, 1, 0.9), 300)
	c := r.Flows
	if !c.PremiumDue[228] || c.ARTRate[228] == 0 {
		t.Fatalf("month 229: due %v, ART rate %v", c.PremiumDue[228], c.ARTRate[228])
	}
	for m := 240; m < 300; m++ {
		if c.PremiumDue[m] || c.ARTRate[m] != 0 || c.Premiums[m] != 0 {
			t.Fatalf("month %d, after cover: due %v, ART rate %v, premiums %v", m+1, c.PremiumDue[m], c.ARTRate[m], c.Premiums[m])
		}
	}
	if math.IsNaN(r.PV.Premiums) {
		t.Fatal("NaN PV")
	}
}
