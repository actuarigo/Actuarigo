package reserves

// Appendix A (the US statutory spec's appendix_a_worked_examples.md) L13–L17:
// the life SNFL completion (USL01_2b). Tolerance 1e-6 per 1,000 unless a
// test says otherwise.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

const snflTol = 1e-6

// curtateL is the shipped SNFL test basis with the curtate options
// (death_benefit_timing: end_of_policy_year, premium_annuity: annual) and
// any further edits.
func curtateL(t *testing.T, edits ...string) *USSNFL {
	t.Helper()
	e := append([]string{"cash_values_from_policy_month: 0", "cash_values_from_policy_month: 0\ndeath_benefit_timing: end_of_policy_year\npremium_annuity: annual"}, edits...)
	return nfWith(t, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv", e...)
}

// gradedPreneed is L16 / L17's record: male, issue age 65, face 1,000,
// graded 35% / 75%, 10 premiums in mode.
func gradedPreneed(mode projection.PremiumMode) projection.ModelPoint {
	return issued(projection.ModelPoint{IssueAge: 65, Face: 1000, PremiumMode: mode, PayYears: 10, ModalPremium: 100,
		Traditional: projection.TraditionalTerms{Graded: true, GradedPcts: []float64{0.35, 0.75}}})
}

func checkAt(t *testing.T, what string, got []float64, want map[int]float64, tol float64) {
	t.Helper()
	for k, w := range want {
		if !near(got[k], w, tol) {
			t.Errorf("%s: month %d = %.6f, want %.6f (diff %.2e)", what, k, got[k], w, got[k]-w)
		}
	}
}

// L17: the repo's SNFL basis on the graded preneed record, pinned. The
// curtate adjusted premium 83.485101 is reading (b) of L16 (the face before
// grading as the average amount); 82.735883 would mean reading (a).
func TestUSStatL17SNFLPinned(t *testing.T) {
	r := loadNF(t)
	s := nfSchedule(t, r, gradedPreneed(projection.Annual), 420)
	if !near(s.AdjustedPremium, 85.163762, snflTol) {
		t.Errorf("fixture, annual: adjusted premium %.6f, want 85.163762", s.AdjustedPremium)
	}
	checkAt(t, "fixture, annual", s.CashValue, map[int]float64{12: 17.229697, 24: 87.206026, 36: 152.473553, 60: 291.850379, 120: 719.799358, 240: 834.878432}, snflTol)

	s = nfSchedule(t, r, gradedPreneed(projection.Monthly), 420)
	if !near(s.AdjustedPremium, 88.453410, snflTol) {
		t.Errorf("fixture, monthly: adjusted premium %.6f, want 88.453410", s.AdjustedPremium)
	}
	checkAt(t, "fixture, monthly", s.CashValue, map[int]float64{12: 17.745715, 60: 293.663722, 120: 719.799358}, snflTol)

	s = nfSchedule(t, curtateL(t), gradedPreneed(projection.Annual), 420)
	if !near(s.AdjustedPremium, 83.485101, snflTol) {
		t.Errorf("curtate: adjusted premium %.6f, want 83.485101 (reading (b); 82.735883 is reading (a))", s.AdjustedPremium)
	}
	checkAt(t, "curtate", s.CashValue, map[int]float64{12: 15.641302, 60: 284.709636, 120: 704.074303, 240: 816.639308}, snflTol)
}

// formulaRate is the edit that sets the band's interest_rate to a formula.
func formulaRate(body string) []string {
	return []string{"interest_rate: 0.045   # PLACEHOLDER - replace with the SNFL nonforfeiture interest rate for each issue year", "interest_rate: " + body}
}

// R5 via the basis: {formula: life_nf_125, valuation_rate: 0.045} gives
// 0.0575 (125% × 4.5% = 5.625%, a tie, up), exactly.
func TestUSStatR5SNFLRateFormula(t *testing.T) {
	for _, c := range []struct {
		body string
		want float64
	}{
		{"{formula: life_nf_125, valuation_rate: 0.045, floor: none}", 0.0575},
		{"{formula: life_nf_125, valuation_rate: 0.045, tie: half_up, floor: none}", 0.0575},
		{"{formula: life_nf_125, valuation_rate: 0.045, tie: half_down, floor: none}", 0.055},
		{"{formula: life_nf_125, valuation_rate: 0.03, floor: none}", 0.0375},
		{"{formula: life_nf_125, valuation_rate: 0.03, floor: 0.04}", 0.04},
	} {
		r := nfWith(t, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv", formulaRate(c.body)...)
		s := nfSchedule(t, r, issued(projection.ModelPoint{IssueAge: 45, PremiumMode: projection.Annual, PayYears: 55, ModalPremium: 20}), 12)
		if s.Rate != c.want {
			t.Errorf("%s: rate %v, want %v", c.body, s.Rate, c.want)
		}
	}
}

// The formula's floor has no default, its keys are checked, and its rate
// table is read by issue year and guarantee duration band.
func TestSNFLRateFormulaKeys(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ body, want string }{
		{"{formula: life_nf_125, valuation_rate: 0.045}", "floor"},
		{"{formula: life_nf_125, floor: none}", "valuation_rate"},
		{"{formula: life_nf_100, valuation_rate: 0.045, floor: none}", "formula"},
		{"{formula: life_nf_125, valuation_rate: 0.045, floor: some}", "floor"},
		{"{formula: life_nf_125, valuation_rate: 0.04512, floor: none}", "4 decimal places"},
		{"{formula: life_nf_125, valuation_rate: 0.045, tie: up, floor: none}", "tie"},
		{"{formula: life_nf_125, valuation_rate: 0.045, floor: none, extra: 1}", "extra"},
	} {
		body, err := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
		if err != nil {
			t.Fatal(err)
		}
		e := formulaRate(c.body)
		abs, _ := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
		text := strings.Replace(strings.Replace(string(body), e[0], e[1], 1), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", abs, 1)
		p := filepath.Join(dir, "nf.yaml")
		os.WriteFile(p, []byte(text), 0o644)
		if _, err := LoadUSSNFL(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want one naming %q", c.body, err, c.want)
		}
	}
	table := filepath.Join(dir, "val.csv")
	os.WriteFile(table, []byte("issue_year,duration_band,rate\n2026,le10,0.045\n2026,10to20,0.04\n2026,gt20,0.035\n"), 0o644)
	r := nfWith(t, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv", formulaRate("{formula: life_nf_125, valuation_rate: {table: "+table+"}, floor: none}")...)
	for _, c := range []struct {
		cover int
		want  float64
	}{{10, 0.0575}, {20, 0.05}, {0, 0.045}} {
		mp := issued(projection.ModelPoint{IssueAge: 45, PremiumMode: projection.Annual, PayYears: 10, ModalPremium: 20, Traditional: projection.TraditionalTerms{CoverageYears: c.cover}})
		if s := nfSchedule(t, r, mp, 12); s.Rate != c.want {
			t.Errorf("cover %d years: rate %v, want %v", c.cover, s.Rate, c.want)
		}
	}
	if !slices.Contains(r.TableFiles(), table) {
		t.Errorf("TableFiles %v does not list the rate table", r.TableFiles())
	}
}

// l13Basis is L13's basis: the curtate options at the formula rate from a
// 4.5% valuation rate (5.75%).
func l13Basis(t *testing.T, edits ...string) *USSNFL {
	t.Helper()
	return curtateL(t, append(formulaRate("{formula: life_nf_125, valuation_rate: 0.045, tie: half_up, floor: none}"), edits...)...)
}

// l13Policy is L13's record: male, issue age 45, face 1,000, annual premiums.
func l13Policy(payYears int, terms projection.TraditionalTerms) projection.ModelPoint {
	return issued(projection.ModelPoint{IssueAge: 45, Face: 1000, PremiumMode: projection.Annual, PayYears: payYears, ModalPremium: 50, Traditional: terms})
}

// L13: adjusted premiums and minimum cash values of whole life and 20-pay
// life at 5.75%, 1980 CSO male, age 45.
func TestUSStatL13WholeLifeAndLimitedPay(t *testing.T) {
	r := l13Basis(t)
	for _, c := range []struct {
		name string
		pay  int
		ap   float64
		cv   map[int]float64
	}{
		{"WL", 55, 18.917388, map[int]float64{12: 0, 24: 0, 36: 10.702124, 48: 25.504898, 60: 40.780007, 120: 123.630131, 240: 316.185716}},
		{"20-pay", 20, 23.181690, map[int]float64{12: 0, 24: 0.864368, 36: 20.009357, 48: 39.942992, 60: 60.686385, 120: 177.101812, 240: 492.687552}},
	} {
		s := nfSchedule(t, r, l13Policy(c.pay, projection.TraditionalTerms{}), 300)
		if s.Rate != 0.0575 {
			t.Fatalf("%s: rate %v, want 0.0575", c.name, s.Rate)
		}
		if !near(s.AdjustedPremium, c.ap, snflTol) {
			t.Errorf("%s: adjusted premium %.6f, want %.6f", c.name, s.AdjustedPremium, c.ap)
		}
		checkAt(t, c.name, s.CashValue, c.cv, snflTol)
	}
}

// endowment is an n-year endowment record (maturity benefit the face).
func endowment(years, payYears int) projection.ModelPoint {
	return l13Policy(payYears, projection.TraditionalTerms{CoverageYears: years, Endowment: &assumptions.PolicyEndowment{MaturityPct: 1}})
}

// L13: 20- and 10-year endowments (the 4% cap binds on the 10E), with the
// face as the cash value at maturity.
func TestUSStatL13Endowments(t *testing.T) {
	r := l13Basis(t)
	for _, c := range []struct {
		name       string
		years, pay int
		ap         float64
		cv         map[int]float64
	}{
		{"20E", 20, 20, 35.577746, map[int]float64{12: 0, 24: 12.234527, 36: 45.281887, 48: 80.016761, 60: 116.534000, 120: 329.755173, 240: 1000}},
		{"10E", 10, 10, 83.420374, map[int]float64{12: 20.132271, 24: 104.924133, 36: 194.721123, 48: 289.895308, 60: 390.846200, 120: 1000}},
	} {
		s := nfSchedule(t, r, endowment(c.years, c.pay), 12*c.years)
		if !near(s.AdjustedPremium, c.ap, snflTol) {
			t.Errorf("%s: adjusted premium %.6f, want %.6f", c.name, s.AdjustedPremium, c.ap)
		}
		checkAt(t, c.name, s.CashValue, c.cv, snflTol)
	}
	// A 20-year endowment's stream is a whole life record with maturity age 65
	// and 20 pay years: the same values.
	wl := nfSchedule(t, r, l13Policy(20, projection.TraditionalTerms{MaturityAge: 65}), 240)
	en := nfSchedule(t, r, endowment(20, 20), 240)
	if !near(wl.AdjustedPremium, en.AdjustedPremium, 1e-12) || !near(wl.CashValue[120], en.CashValue[120], 1e-9) {
		t.Errorf("20E %v / %v, WL to 65 %v / %v", en.AdjustedPremium, en.CashValue[120], wl.AdjustedPremium, wl.CashValue[120])
	}
	// A 20-year endowment with uniform premiums over its term is not
	// exempt term insurance.
	if s := nfSchedule(t, loadNF(t), endowment(20, 20), 240); s.CashValue[120] == 0 {
		t.Error("a 20-year endowment was treated as term without cash values")
	}
}

// L6 case A: a 20-year endowment with gross premiums 120 then 45 has
// adjusted premiums a uniform percentage k_nf = 0.691770 of them
// (premium_pattern: uniform_percentage): 83.012447 then 31.129668.
func TestUSStatL6UniformPercentageAdjustedPremiums(t *testing.T) {
	mp := endowment(20, 20)
	mp.ModalPremium, mp.PremiumByPolicyYear = 120, []float64{120, 45}
	s := nfSchedule(t, l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\npremium_pattern: uniform_percentage"), mp, 240)
	if !near(s.AdjustedPremium, 83.012447, snflTol) {
		t.Errorf("first-year adjusted premium %.6f, want 83.012447", s.AdjustedPremium)
	}
	if k := s.AdjustedPremium / 120; !near(k, 0.691770, 5e-7) {
		t.Errorf("k_nf %.7f, want 0.691770", k)
	}
	if k := s.AdjustedPremium / 120; !near(45*k, 31.129668, snflTol) {
		t.Errorf("renewal adjusted premium %.6f, want 31.129668", 45*k)
	}
	checkAt(t, "L6 A", s.CashValue, map[int]float64{12: 31.174511, 24: 61.079395, 36: 92.492568}, snflTol)

	// Level premiums: the uniform percentage is the level adjusted premium.
	lv := l13Policy(55, projection.TraditionalTerms{})
	a := nfSchedule(t, l13Basis(t), lv, 300)
	b := nfSchedule(t, l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\npremium_pattern: uniform_percentage"), lv, 300)
	if !near(a.AdjustedPremium, b.AdjustedPremium, 1e-9) || !near(a.CashValue[120], b.CashValue[120], 1e-9) {
		t.Errorf("level: %v / %v, uniform percentage %v / %v", a.AdjustedPremium, a.CashValue[120], b.AdjustedPremium, b.CashValue[120])
	}
	lm := lv
	lm.PremiumMode, lm.ModalPremium = projection.Monthly, 5
	a, b = nfSchedule(t, loadNF(t), lm, 300), nfSchedule(t, nfWith(t, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv", "issue_age_adjustment: 0", "issue_age_adjustment: 0\npremium_pattern: uniform_percentage"), lm, 300)
	if !near(a.AdjustedPremium, b.AdjustedPremium, 1e-9) || !near(a.CashValue[125], b.CashValue[125], 1e-9) {
		t.Errorf("level monthly: %v / %v, uniform percentage %v / %v", a.AdjustedPremium, a.CashValue[125], b.AdjustedPremium, b.CashValue[125])
	}
	if loadNF(t).TakesModifiedPremiums() {
		t.Error("the fixture takes modified premiums: it sets no premium_pattern")
	}
}

// l15Policy is L15's record: whole life at 45, face 1,500 after a change
// from 1,000 at the start of policy year 6.
func l15Policy() projection.ModelPoint {
	mp := l13Policy(55, projection.TraditionalTerms{FaceChangeYear: 6, FaceBeforeChange: 1000})
	mp.Face = 1500
	return mp
}

// L15: the additional expense allowance on an increase from 1,000 to 1,500
// at duration 5 (benefit_change: allowance).
func TestUSStatL15ChangeInBenefitAllowance(t *testing.T) {
	r := l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\nbenefit_change: allowance")
	mp := l15Policy()
	b, err := findBand(r.bands, mp.IssueDate)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = policyBand(b, &mp)
	st, err := buildStream(&mp, b, r.issueAgeAdjust, r.includeFaceGrowth, r.deathTiming)
	if err != nil {
		t.Fatal(err)
	}
	f, err := r.newFaceChange(&mp, b, st, 55)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		got, want float64
	}{{"cash value before the change", f.cv0, 40.780007}, {"annuity-due at 50", f.ann, 13.087844}, {"NFNLP before", f.nlp0, 16.720534},
		{"new NFNLP", f.nlp1, 27.737163}, {"additional allowance", f.allowance, 18.770786}, {"new adjusted premium", f.ap1, 31.368232}} {
		if !near(c.got, c.want, snflTol) {
			t.Errorf("%s %.6f, want %.6f", c.name, c.got, c.want)
		}
	}
	s := nfSchedule(t, r, mp, 300)
	checkAt(t, "L15", s.CashValue, map[int]float64{36: 10.702124, 48: 25.504898, 60: 22.009221, 72: 46.270550, 120: 149.666819, 240: 446.361405}, snflTol)
	if !near(s.AdjustedPremium, 18.917388, snflTol) {
		t.Errorf("adjusted premium at issue %.6f, want the one before the change, 18.917388", s.AdjustedPremium)
	}
	mp.DurationMonths = 60 // valued after the change
	if s := nfSchedule(t, r, mp, 12); !near(s.AdjustedPremium, 31.368232, snflTol) || !near(s.CashValue[0], 22.009221, snflTol) || !near(s.CashValue[12], 46.270550, snflTol) {
		t.Errorf("valued at duration 5: adjusted premium %.6f, cash values %.6f, %.6f", s.AdjustedPremium, s.CashValue[0], s.CashValue[12])
	}

	// Comparison: 1,500 issued at 45.
	if s := nfSchedule(t, l13Basis(t), l13Policy(55, projection.TraditionalTerms{}), 0); !near(1.5*s.AdjustedPremium, 28.376082, snflTol) {
		t.Errorf("1,500 at issue: adjusted premium %.6f, want 28.376082", 1.5*s.AdjustedPremium)
	}
}

// The change fields: a record without them is valued as before; the face
// schedule as face_by_policy_year keeps the from-issue (contractual) value;
// the fields on a basis without benefit_change: allowance are valued from
// issue (OT1i).
func TestSNFLChangeFields(t *testing.T) {
	plain, allow := l13Basis(t), l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\nbenefit_change: allowance")
	wl := l13Policy(55, projection.TraditionalTerms{})
	a, b := nfSchedule(t, plain, wl, 300), nfSchedule(t, allow, wl, 300)
	if a.AdjustedPremium != b.AdjustedPremium || !slices.Equal(a.CashValue, b.CashValue) {
		t.Error("a record without the change fields moved under benefit_change: allowance")
	}
	sched := wl
	sched.Face = 1000
	sched.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: []float64{1, 1, 1, 1, 1, 1.5}}
	a, b = nfSchedule(t, plain, sched, 300), nfSchedule(t, allow, sched, 300)
	if a.AdjustedPremium != b.AdjustedPremium || !slices.Equal(a.CashValue, b.CashValue) {
		t.Error("a face schedule moved under benefit_change: allowance")
	}
	if near(b.CashValue[60], 22.009221, 1e-3) {
		t.Errorf("the face schedule took the change path: %v at month 60", b.CashValue[60])
	}
	// The fields on a basis without benefit_change: allowance: valued from
	// issue on the record's face, as the same record without the fields.
	with, without := l15Policy(), l15Policy()
	without.Traditional.FaceChangeYear, without.Traditional.FaceBeforeChange = 0, 0
	if plain.ValuesBenefitChange() || !allow.ValuesBenefitChange() {
		t.Error("ValuesBenefitChange does not follow benefit_change: allowance")
	}
	a, b = nfSchedule(t, plain, with, 300), nfSchedule(t, plain, without, 300)
	if a.AdjustedPremium != b.AdjustedPremium || !slices.Equal(a.CashValue, b.CashValue) {
		t.Error("the change fields moved a record on a basis without benefit_change: allowance")
	}
	// The other refusals stay.
	late := l13Policy(5, projection.TraditionalTerms{FaceChangeYear: 6, FaceBeforeChange: 1000})
	late.Face = 1500
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 13)}
	if err := allow.PolicyValues(&late, &s); err == nil || !strings.Contains(err.Error(), "after the premiums or the cover end") {
		t.Errorf("a change after the premiums: err %v", err)
	}
}

// A decrease from 1,500 to 1,000 at duration 5 (benefit_change: allowance;
// provisional, OT1i): no additional allowance, and the values recomputed
// from the cash value at the change. By hand, from L13's whole life figures
// per 1,000 (adjusted premium 18.917388; cash values 10.702124, 25.504898
// and 40.780007 at durations 3, 4 and 5) and a curtate annuity-due on the
// 1980 CSO male at 5.75% (13.087844 at age 50, L15's):
//
//	before the change the values are 1.5 × L13's;
//	CV(5) = 1.5 × 40.780007 = 61.170011, carried over the change;
//	A1(5) = 40.780007 + 18.917388 × ä(50), the 1,000's benefits at 50;
//	AP1 = (A1(5) − CV(5)) / ä(50) = 18.917388 − 0.5 × 40.780007 / ä(50);
//	CV(t) = the 1,000's from-issue cash value + (18.917388 − AP1) × ä(45 + t).
func TestSNFLFaceDecrease(t *testing.T) {
	plain, allow := l13Basis(t), l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\nbenefit_change: allowance")
	tbl, err := loadValuationTable("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	male := maleBlock(t, tbl)
	annuity := func(age int) float64 { // curtate annuity-due of 1 a year for life
		a := 0.0
		for x := 99; x >= age; x-- {
			a = 1 + (1-male.Qx(x, 1))/1.0575*a
		}
		return a
	}
	if !near(annuity(50), 13.087844, snflTol) {
		t.Fatalf("the hand annuity-due at 50 is %.6f, want L15's 13.087844", annuity(50))
	}
	const ap1000, cv5 = 18.917388, 40.780007
	ap1 := ap1000 - 0.5*cv5/annuity(50)

	mp := l13Policy(55, projection.TraditionalTerms{FaceChangeYear: 6, FaceBeforeChange: 1500})
	b, err := findBand(allow.bands, mp.IssueDate)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = policyBand(b, &mp)
	st, err := buildStream(&mp, b, allow.issueAgeAdjust, allow.includeFaceGrowth, allow.deathTiming)
	if err != nil {
		t.Fatal(err)
	}
	f, err := allow.newFaceChange(&mp, b, st, 55)
	if err != nil {
		t.Fatal(err)
	}
	if f.allowance != 0 {
		t.Errorf("additional allowance %v on a decrease, want none", f.allowance)
	}
	if !near(f.cv0, 1.5*cv5, snflTol) || !near(f.ap1, ap1, snflTol) {
		t.Errorf("cash value at the change %.6f, want %.6f; new adjusted premium %.6f, want %.6f", f.cv0, 1.5*cv5, f.ap1, ap1)
	}

	s := nfSchedule(t, allow, mp, 300)
	issue := nfSchedule(t, plain, l13Policy(55, projection.TraditionalTerms{}), 300) // 1,000 from issue
	want := map[int]float64{12: 0, 24: 0, 36: 1.5 * 10.702124, 48: 1.5 * 25.504898, 60: 1.5 * cv5}
	for _, y := range []int{6, 10, 20, 25} {
		want[12*y] = issue.CashValue[12*y] + (ap1000-ap1)*annuity(45+y)
	}
	checkAt(t, "decrease", s.CashValue, want, 2*snflTol)
	if !near(s.AdjustedPremium, 1.5*ap1000, snflTol) {
		t.Errorf("adjusted premium at issue %.6f, want the one before the change, %.6f", s.AdjustedPremium, 1.5*ap1000)
	}
	mp.DurationMonths = 60 // valued after the change
	if s := nfSchedule(t, allow, mp, 12); !near(s.AdjustedPremium, ap1, snflTol) || !near(s.CashValue[0], 1.5*cv5, snflTol) || !near(s.CashValue[12], want[72], 2*snflTol) {
		t.Errorf("valued at duration 5: adjusted premium %.6f, cash values %.6f, %.6f", s.AdjustedPremium, s.CashValue[0], s.CashValue[12])
	}
}

// L13's 30-year term at 20: its largest cash value at an anniversary is
// 10.035903 (1.0036% of the face, under 2.5%), but the paid-up term it buys
// is 355.597183 (35.56%), so exempt_below_pct_of_amount: 0.025 does not
// exempt it: both tests, not the cash value alone.
func TestUSStatL13TermExemption(t *testing.T) {
	term := issued(projection.ModelPoint{IssueAge: 20, Face: 1000, PremiumMode: projection.Annual, PayYears: 30, ModalPremium: 5,
		Traditional: projection.TraditionalTerms{CoverageYears: 30}})
	r := l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\nexempt_below_pct_of_amount: 0.025")
	s := nfSchedule(t, r, term, 360)
	if !near(s.AdjustedPremium, 3.092720, snflTol) {
		t.Errorf("adjusted premium %.6f, want 3.092720", s.AdjustedPremium)
	}
	if !near(s.CashValue[12*23], 10.035903, snflTol) {
		t.Errorf("cash value at t = 23 %.6f, want 10.035903 (not exempt)", s.CashValue[12*23])
	}
	b, _ := findBand(r.bands, term.IssueDate)
	st, err := buildStream(&term, b, r.issueAgeAdjust, r.includeFaceGrowth, r.deathTiming)
	if err != nil {
		t.Fatal(err)
	}
	cv, pu := r.exemptionMaxima(&term, st, 30, adjusted{ap: s.AdjustedPremium})
	if !near(1000*cv, 10.035903, snflTol) {
		t.Errorf("largest cash value %.6f per 1,000, want 10.035903", 1000*cv)
	}
	pvb23, _ := r.pvAt(&term, st, 30, 12*23) // the paid-up term at t = 23: the cash value ÷ the term's NSP there
	if rpu := 1000 * s.CashValue[12*23] / pvb23; !near(rpu, 355.597183, snflTol) || pu < rpu/1000 {
		t.Errorf("paid-up term at t = 23 %.6f, want 355.597183; largest paid-up share %v", rpu, pu)
	}
	// A share above both maxima exempts it; one between them does not.
	for _, c := range []struct {
		pct    string
		exempt bool
	}{{"0.02", false}, {fmt.Sprint(pu + 1e-9), true}, {fmt.Sprint((cv + pu) / 2), false}} {
		r := l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\nexempt_below_pct_of_amount: "+c.pct)
		got := nfSchedule(t, r, term, 360).CashValue[12*23] == 0
		if got != c.exempt {
			t.Errorf("exempt_below_pct_of_amount %s: exempt %v, want %v", c.pct, got, c.exempt)
		}
	}
}

// L14: reduced paid-up NSPs, the extended term NSPs and the endowment's pure
// endowment on L13's basis, and the pure endowment cap option.
func TestUSStatL14PaidUpExtendedTermAndPureEndowment(t *testing.T) {
	r := l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\ncap_pure_endowment_at_face: true")
	wl := l13Policy(55, projection.TraditionalTerms{})
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 301), WantETI: true}
	if err := r.PolicyValues(&wl, &s); err != nil {
		t.Fatal(err)
	}
	b, _ := findBand(r.bands, wl.IssueDate)
	st, err := buildStream(&wl, b, r.issueAgeAdjust, r.includeFaceGrowth, r.deathTiming)
	if err != nil {
		t.Fatal(err)
	}
	// Reduced paid-up whole life: the cash value ÷ the NSP of 1 there.
	for _, c := range []struct {
		t   int
		rpu float64
	}{{5, 141.416630}, {10, 353.397364}, {20, 641.757063}} {
		nsp, _ := r.pvAt(&wl, st, 55, 12*c.t)
		if got := s.CashValue[12*c.t] / (nsp / 1000); !near(got, c.rpu, snflTol) {
			t.Errorf("RPU WL t = %d: %.6f, want %.6f", c.t, got, c.rpu)
		}
	}
	eti := s.ETI
	if got := 1000 * eti.TermNSP(120, 120); !near(got, 111.877805, snflTol) {
		t.Errorf("TermNSP(120, 120) × 1,000 = %.6f, want 111.877805", got)
	}
	if got := 1000 * eti.TermNSP(120, 132); !near(got, 124.035512, snflTol) {
		t.Errorf("TermNSP(120, 132) × 1,000 = %.6f, want 124.035512", got)
	}
	// ETI WL t = 10: 10 years 353 days (±1 day) at the appendix's convention
	// (whole years, then the next year by linear interpolation × 365, up);
	// the engine buys whole months: 10 years and 11 months.
	if y, d, _ := etiPeriod(eti, 120, s.CashValue[120]/1000); y != 10 || d < 352 || d > 354 {
		t.Errorf("ETI WL t = 10: %d years %d days, want 10 years 353 days", y, d)
	}
	if c, ok := eti.(projection.PureEndowmentCap); !ok || !c.CapsPureEndowment() {
		t.Error("cap_pure_endowment_at_face: true: the ETI values do not say they cap the pure endowment")
	}

	// The 20-year endowment at t = 10: the cash value above the NSP of term
	// to 65 buys a pure endowment of 451.115918 at 65.
	en := endowment(20, 20)
	se := projection.NonforfeitureSchedule{CashValue: make([]float64, 241), WantETI: true}
	if err := r.PolicyValues(&en, &se); err != nil {
		t.Fatal(err)
	}
	term, pe := se.ETI.TermNSP(120, 120), se.ETI.EndowmentNSP(120)
	if !near(1000*term, 111.877805, snflTol) || !near(pe, 0.482974, 5e-7) {
		t.Errorf("20E t = 10: term NSP to 65 %.6f, pure endowment factor %.7f", 1000*term, pe)
	}
	if got := (se.CashValue[120] - 1000*term) / pe; !near(got, 451.115918, snflTol) {
		t.Errorf("20E t = 10 pure endowment %.6f, want 451.115918", got)
	}
	// The cap case: a contract cash value of 600 at t = 10.
	if got := (600 - 1000*term) / pe; !near(got, 1010.658857, snflTol) {
		t.Errorf("cap case uncapped %.6f, want 1,010.658857", got)
	}
	if unused := 600 - 1000*term - 1000*pe; !near(unused, 5.147953, snflTol) {
		t.Errorf("cap case unused %.6f, want 5.147953", unused)
	}
	// Absent, the pure endowment is uncapped (today's).
	if c, ok := nfScheduleETI(t, l13Basis(t), en).(projection.PureEndowmentCap); ok && c.CapsPureEndowment() {
		t.Error("without the key the pure endowment is capped")
	}
}

func nfScheduleETI(t *testing.T, r *USSNFL, mp projection.ModelPoint) projection.ETIValues {
	t.Helper()
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 13), WantETI: true}
	if err := r.PolicyValues(&mp, &s); err != nil {
		t.Fatal(err)
	}
	return s.ETI
}

// L16 (SNFL part): the graded preneed record (35% / 75%, 10 annual
// premiums, age 65) at 4.5% with the curtate options, under the three
// average_amount readings, and single pay.
func TestUSStatL16SNFLGradedReadings(t *testing.T) {
	for _, c := range []struct {
		reading string
		ap      float64
		cv      map[int]float64
	}{
		{"graded_amounts", 82.735883, map[int]float64{12: 20.634282, 24: 88.759899, 36: 152.263550, 60: 287.860561, 120: 704.074303, 240: 816.639308}},
		{"", 83.485101, map[int]float64{12: 15.641302, 24: 84.192106, 36: 148.142119, 60: 284.709636, 120: 704.074303, 240: 816.639308}},
		{"face_before_grading", 83.485101, map[int]float64{12: 15.641302, 60: 284.709636}},
		{"uniform_amount", 86.683035, map[int]float64{12: 1.298334, 60: 271.260336, 120: 704.074303}},
	} {
		var edits []string
		if c.reading != "" {
			edits = []string{"premium_annuity: annual", "premium_annuity: annual\naverage_amount: " + c.reading}
		}
		s := nfSchedule(t, curtateL(t, edits...), gradedPreneed(projection.Annual), 420)
		name := c.reading
		if name == "" {
			name = "default"
		}
		if !near(s.AdjustedPremium, c.ap, snflTol) {
			t.Errorf("%s: adjusted premium %.6f, want %.6f", name, s.AdjustedPremium, c.ap)
		}
		checkAt(t, name, s.CashValue, c.cv, snflTol)
	}
	// Reading (a) against (b) at t = 1: 4.992981.
	a := nfSchedule(t, curtateL(t, "premium_annuity: annual", "premium_annuity: annual\naverage_amount: graded_amounts"), gradedPreneed(projection.Annual), 12)
	b := nfSchedule(t, curtateL(t), gradedPreneed(projection.Annual), 12)
	if d := a.CashValue[12] - b.CashValue[12]; !near(d, 4.992981, snflTol) {
		t.Errorf("reading (a) − (b) at t = 1: %.6f, want 4.992981", d)
	}
	// Single pay: the cash value is the net single premium of the graded
	// benefits, whatever the reading.
	single := gradedPreneed(projection.Single)
	single.PayYears = 1
	for _, reading := range []string{"face_before_grading", "graded_amounts"} {
		s := nfSchedule(t, curtateL(t, "premium_annuity: annual", "premium_annuity: annual\naverage_amount: "+reading), single, 420)
		checkAt(t, "single pay, "+reading, s.CashValue, map[int]float64{0: 541.720410, 12: 572.007672, 60: 635.816293, 120: 704.074303}, snflTol)
	}
}

// The new keys' values are checked as the file loads.
func TestSNFLCompletionKeyValues(t *testing.T) {
	for _, c := range []struct{ edit, want string }{
		{"average_amount: graded", "average_amount"},
		{"premium_pattern: modified", "premium_pattern"},
		{"benefit_change: recompute", "benefit_change"},
		{"exempt_below_pct_of_amount: 2.5", "exempt_below_pct_of_amount"},
		{"cap_pure_endowment_at_face: yes please", "cap_pure_endowment_at_face"},
	} {
		body, err := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
		if err != nil {
			t.Fatal(err)
		}
		abs, _ := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
		text := strings.Replace(string(body), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", abs, 1) + c.edit + "\n"
		p := filepath.Join(t.TempDir(), "nf.yaml")
		os.WriteFile(p, []byte(text), 0o644)
		if _, err := LoadUSSNFL(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v", c.edit, err)
		}
	}
}
