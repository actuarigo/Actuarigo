package projection

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ratePremium is a rate_per_1000 premium block on a rate table (a CSV
// written to the test's directory), with a policy fee and modal factors.
func ratePremium(t *testing.T, csv string, fee float64, factors assumptions.ModalFactors) *assumptions.Premium {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rates.csv")
	if err := os.WriteFile(p, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	tab, err := assumptions.LoadPremiumRateCSV(p)
	if err != nil {
		t.Fatal(err)
	}
	return &assumptions.Premium{Type: assumptions.RatePer1000, PctByPolicyYear: assumptions.Flat([]float64{}),
		FrontEndLoad: assumptions.Flat([]float64{}), Bonus: assumptions.Flat([]float64{}), ScaleByPolicyYear: assumptions.Flat([]float64{}),
		RateTable: assumptions.Flat(tab), PolicyFee: assumptions.Flat(fee), ModalFactors: assumptions.Flat(factors)}
}

// levelRates is a rate table of rate at issue ages 30 to 50.
func levelRates(rate string) string {
	var b strings.Builder
	b.WriteString("issue_age,rate\n")
	for a := 30; a <= 50; a++ {
		b.WriteString(strings.Join([]string{strconv.Itoa(a), rate}, ",") + "\n")
	}
	return b.String()
}

// rateTerm is a one-policy 20-year term cell paying monthly, the closed
// form's: face 250,000 at issue age 40, a record premium the type ignores.
func rateTerm() ModelPoint {
	return ModelPoint{ID: "r", IssueAge: 40, Face: 250000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 20, ModalPremium: 999,
		Traditional: TraditionalTerms{CoverageYears: 20}}
}

// The closed form: (1.20 × 250,000 ÷ 1,000 + 60) × 0.0875 = 31.50, every
// month of the level term, whatever the record's modal_premium; the policy
// summary reports the premium used.
func TestRatePremiumClosedForm(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Monthly: 0.0875})
	r, err := Project(rateTerm(), b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 240; m++ {
		if !near(r.Flows.Premiums[m], 31.50, 1e-12) {
			t.Fatalf("month %d: premiums %v, want 31.50", m, r.Flows.Premiums[m])
		}
	}
	if !near(r.Summary.ModelPoint.ModalPremium, 31.50, 1e-12) {
		t.Errorf("summary modal_premium %v, want 31.50", r.Summary.ModelPoint.ModalPremium)
	}
	// No factor for the mode: the annual premium split evenly.
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Annual: 1})
	r, err = Project(rateTerm(), b, Config{Product: ProductTerm, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	if want := 360.0 / 12; r.Flows.Premiums[5] != want {
		t.Errorf("even split: premiums %v, want %v", r.Flows.Premiums[5], want)
	}
}

// A record's modal_premium is ignored: a record with one and a record
// without give the same projection.
func TestRatePremiumIgnoresRecordPremium(t *testing.T) {
	b := basisWith(flatTable(t, 0.002))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	b.CommissionUpfront = assumptions.Flat(0.8)
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Monthly: 0.0875})
	with, without := rateTerm(), rateTerm()
	without.ModalPremium = 0
	a, err := Project(with, b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Project(without, b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Flows, c.Flows) || a.Summary.PV != c.Summary.PV {
		t.Fatal("a record's modal_premium moved a rate_per_1000 projection")
	}
}

// Rates by policy year: 1.20 for ten years, then 2.40 from the 11th
// anniversary. The step is a modified premium: the policy's pattern is
// rates, and a line whose cash values are the nonforfeiture minimum is
// refused (CheckModifiedPremiums); a level row is not.
func TestRatePremiumPolicyYearColumns(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("issue_age,policy_year,rate\n")
	for a := 30; a <= 50; a++ {
		for y := 1; y <= 11; y++ {
			x := "1.20"
			if y == 11 {
				x = "2.40"
			}
			csv.WriteString(strconv.Itoa(a) + "," + strconv.Itoa(y) + "," + x + "\n")
		}
	}
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, csv.String(), 60, assumptions.ModalFactors{Monthly: 0.0875})
	r, err := Project(rateTerm(), b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 240; m++ {
		want := (1.20*250 + 60) * 0.0875
		if m >= 120 {
			want = (2.40*250 + 60) * 0.0875
		}
		if !near(r.Flows.Premiums[m], want, 1e-12) {
			t.Fatalf("month %d: premiums %v, want %v", m, r.Flows.Premiums[m], want)
		}
	}
	mp := rateTerm()
	mp.Premium = premiumPatternFromBasis(&assumptions.PolicyPremium{Type: assumptions.RatePer1000, RatePer1000: assumptions.RepeatingVector{1.2, 2.4}})
	if got := mp.PremiumPatternName(); got != PatternRates {
		t.Errorf("pattern %q, want %q", got, PatternRates)
	}
	if err := CheckModifiedPremiums(ProductTerm, b); err == nil || !strings.Contains(err.Error(), "premium.rate_table: the SNFL") {
		t.Errorf("stepped rates: err = %v, want the SNFL refusal", err)
	}
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{})
	if err := CheckModifiedPremiums(ProductTerm, b); err != nil {
		t.Errorf("level rates: %v", err)
	}
}

// A single premium is the policy year 1 rate × face ÷ 1,000 + fee, once,
// with no modal factor; a preneed face that grows leaves the premium on
// the face at issue.
func TestRatePremiumSingleAndFaceGrowth(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, levelRates("450"), 25, assumptions.ModalFactors{Annual: 0.9, Monthly: 0.09})
	single := ModelPoint{ID: "s", IssueAge: 45, Face: 8000, FaceGrowth: 0.03, PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: 1}
	r, err := Project(single, b, Config{Product: ProductPreneed, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	if want := 450*8.0 + 25; r.Flows.Premiums[0] != want || r.Flows.Premiums[12] != 0 {
		t.Errorf("single: premiums %v then %v, want %v then 0", r.Flows.Premiums[0], r.Flows.Premiums[12], want)
	}
	annual := single
	annual.PremiumMode, annual.PayYears = Annual, 5
	r, err = Project(annual, b, Config{Product: ProductPreneed, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	want := (450*8.0 + 25) * 0.9
	for _, m := range []int{0, 12, 24, 48} {
		if r.Flows.Premiums[m] != want {
			t.Errorf("month %d: premiums %v, want %v on the face at issue (face now %v)", m, r.Flows.Premiums[m], want, r.Flows.Face[m])
		}
	}
	if r.Flows.Face[48] <= single.Face {
		t.Fatalf("the face does not grow: %v", r.Flows.Face[48])
	}
}

// A rate_per_1000 premium equals the same premium typed in each record:
// the fixture's term block (its T20 plan stepping at policy year 11, typed
// as the record's schedule) projects to the same cash flows and present
// values on the rate table as on fixed_amount with modal_premium set to
// the table premium, (rate × face at issue ÷ 1,000 + fee) × the mode's
// factor.
func TestRatePremiumEqualsTypedPremium(t *testing.T) {
	rated, err := assumptions.LoadBasis("../testdata/liability_assumptions_term_rates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	typed, err := assumptions.LoadBasis("../testdata/liability_assumptions_term_rates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	typed.Premium = nil
	mps := readFixture(t, "../testdata/modelpoints_term_rates.csv", "../testdata/inforce/actuarigo_standard.yaml", ProductTerm, rated)
	cfg := Config{Product: ProductTerm, HorizonMonths: 600, ValuationDate: date(2026, 1, 31)}
	steps := 0
	for _, mp := range mps {
		pb, err := rated.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		p := pb.Premium
		f, _ := p.ModalFactors.Factor(mp.PremiumMode.PaymentsPerYear())
		a, err := Project(mp, rated, cfg)
		if err != nil {
			t.Fatal(err)
		}
		// The face at issue the premium is priced on (VB01_13c): the
		// record's face moved back along its face pattern.
		pm := a.Summary.ModelPoint
		face := pm.faceAtIssue(pm.Traditional.FacePattern)
		if mp.FaceGrowth != 0 && face == mp.Face {
			t.Fatalf("%s: a face that changes gives the valuation face %v at issue", mp.ID, face)
		}
		want := mp
		want.ModalPremium = (p.RatePer1000.At(1)*face/1000 + p.PolicyFee) * f
		if assumptions.Stepped(p.RatePer1000) {
			steps++
			for y := 1; y <= len(p.RatePer1000); y++ {
				want.PremiumByPolicyYear = append(want.PremiumByPolicyYear, (p.RatePer1000.At(y)*face/1000+p.PolicyFee)*f)
			}
		}
		c, err := Project(want, typed, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a.Flows, c.Flows) || a.Summary.PV != c.Summary.PV {
			t.Errorf("%s: the rate table's projection differs from the typed premium's", mp.ID)
		}
	}
	if steps == 0 || steps == len(mps) {
		t.Fatalf("%d of %d records step: the fixture should hold both", steps, len(mps))
	}
}

// Rates varying by sex through rules (one file per sex) equal one file
// keyed by a sex column.
func TestRatePremiumKeyedEqualsRules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("m.csv", "issue_age,rate\n39,1.50\n40,1.60\n41,1.70\n")
	write("f.csv", "issue_age,rate\n40,1.10\n41,1.20\n")
	write("keyed.csv", "sex,issue_age,rate\nM,39,1.50\nM,40,1.60\nM,41,1.70\nF,40,1.10\nF,41,1.20\n")
	base, err := filepath.Abs("../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(name, table string) *assumptions.Basis {
		write(name, "format_version: 2\nextends: "+base+"\npremium:\n  type: rate_per_1000\n  rate_table: "+table+"\n  policy_fee_annual: 50\n")
		b, err := assumptions.LoadBasis(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	rules := load("rules.yaml", "\n    - {sex: M, value: m.csv}\n    - {value: f.csv}")
	keyed := load("keyed.yaml", "keyed.csv")
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		mp := rateTerm()
		mp.Sex = sex
		a, err := Project(mp, rules, Config{Product: ProductTerm, HorizonMonths: 240, ValuationDate: date(2026, 1, 31)})
		if err != nil {
			t.Fatal(err)
		}
		c, err := Project(mp, keyed, Config{Product: ProductTerm, HorizonMonths: 240, ValuationDate: date(2026, 1, 31)})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a.Flows, c.Flows) {
			t.Errorf("%v: rules by sex and the keyed file differ", sex)
		}
		if want := map[assumptions.Sex]float64{assumptions.Male: (1.60*250 + 50) / 12, assumptions.Female: (1.10*250 + 50) / 12}[sex]; !near(a.Flows.Premiums[0], want, 1e-12) {
			t.Errorf("%v: premium %v, want %v", sex, a.Flows.Premiums[0], want)
		}
	}
}

// readFixture reads an in-force fixture's records for a product's line on
// basis b (a rate_per_1000 premium's records need no modal_premium).
func readFixture(t *testing.T, file, layout, product string, b *assumptions.Basis) []ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ir, err := NewInforceReader(f, l)
	if err != nil {
		t.Fatal(err)
	}
	ir.SetBasis(b)
	if err := ir.SetProduct(product); err != nil {
		t.Fatal(err)
	}
	var mps []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			return mps
		}
		if err != nil {
			t.Fatal(err)
		}
		mps = append(mps, mp)
	}
}

// rate_per_1000 is a traditional product's premium: on an FDA basis it is
// refused, naming the product.
func TestRatePremiumRefusedOnAccountValue(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_fda_flex.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.Premium = ratePremium(t, levelRates("1.20"), 0, assumptions.ModalFactors{})
	err = CheckBasis(ProductFDA, b)
	if err == nil || !strings.Contains(err.Error(), "premium.type rate_per_1000 sets a level premium from face; fda's premium is the record's") {
		t.Fatalf("err = %v, want the rate_per_1000 refusal", err)
	}
	if strings.Contains(err.Error(), "does not use the premium.") {
		t.Errorf("err = %v: the refusal is said once", err)
	}
	for _, p := range []string{ProductTerm, ProductWholeLife, ProductPreneed} {
		b, err := assumptions.LoadBasis("../testdata/liability_assumptions_term_rates.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b.PostLevelTerm = nil
		if err := CheckBasis(p, b); err != nil && strings.Contains(err.Error(), "rate_per_1000") {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// On a rate_per_1000 basis the records need no modal_premium: a layout
// that does not map it, and a record leaving it blank, are read (on any
// other basis both are refused); a record whose issue age the rate table
// has no row for is the record's error, as a mortality table's is.
func TestRatePremiumRecordsNeedNoPremium(t *testing.T) {
	rated, err := assumptions.LoadBasis("../testdata/liability_assumptions_term_rates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := assumptions.LoadBasis("../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const layout = `name: no premium
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date}
  face: {column: face}
  policy_count: {column: policy_count}
  premium_mode: {column: premium_mode}
  pay_years: {column: pay_years}
  coverage_years: {column: coverage_years}
  smoker: {column: smoker}
`
	p := filepath.Join(t.TempDir(), "layout.yaml")
	if err := os.WriteFile(p, []byte(layout), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout(p)
	if err != nil {
		t.Fatal(err)
	}
	const rows = "id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,coverage_years,smoker\n" +
		"A,M,40,2020-01-01,100000,1,annual,10,10,nonsmoker\nB,F,61,2020-01-01,100000,1,annual,10,10,nonsmoker\n"
	read := func(b *assumptions.Basis) (*InforceReader, error) {
		ir, err := NewInforceReader(strings.NewReader(rows), l)
		if err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(b)
		return ir, ir.SetProduct(ProductTerm)
	}
	// On a plain basis the premium is blank, 0 (UI02_2a).
	if ir, err := read(plain); err != nil {
		t.Fatalf("plain basis: err = %v", err)
	} else if mp, err := ir.Next(); err != nil || mp.ModalPremium != 0 {
		t.Fatalf("plain basis: %+v %v", mp, err)
	}
	ir, err := read(rated)
	if err != nil {
		t.Fatal(err)
	}
	if mp, err := ir.Next(); err != nil || mp.ID != "A" {
		t.Fatalf("A: %v", err)
	}
	if _, err := ir.Next(); err == nil || !strings.Contains(err.Error(), "B: premium.rate_table") || !strings.Contains(err.Error(), "no row for issue age 61") {
		t.Fatalf("B: err = %v, want no row for issue age 61", err)
	}
}

// A rate_per_1000 premium on a face that changes after issue is priced on
// the face at issue (VB01_13c, Q48): a face falling 5% a year, valued 61
// months after issue at 250,000, prices on 250,000 ÷ 0.95^5 at issue; a
// premium_face given prices on it instead.
func TestRatePremiumFaceAtIssue(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Monthly: 0.0875})
	mp := rateTerm()
	mp.FaceGrowth, mp.DurationMonths, mp.PaidMonths = -0.05, 61, 61
	r, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	issue := 250000 / math.Pow(0.95, 5)
	if want := (1.20*issue/1000 + 60) * 0.0875; !near(r.Summary.ModelPoint.ModalPremium, want, 1e-9) {
		t.Errorf("modal premium %v, want %v (the face at issue, %v)", r.Summary.ModelPoint.ModalPremium, want, issue)
	}
	face := 200000.0
	mp.PremiumFace = &face
	r, err = Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	if want := (1.20*200 + 60) * 0.0875; !near(r.Summary.ModelPoint.ModalPremium, want, 1e-12) {
		t.Errorf("premium_face: modal premium %v, want %v", r.Summary.ModelPoint.ModalPremium, want)
	}
}
