package projection

import (
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A settlement's streams share their policy ID but retain independent
// schedules and survival conditions. No contract aggregation is performed.
func TestSettlementStreams(t *testing.T) {
	data := "id,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,benefit_type,annuity_form,annuity_payment,annuity_frequency,certain_years,temporary_years,deferral_months,rated_years\n" +
		"SS1,M,65,2026-01-01,1,single,1,0,lump_sum,certain,50000,,,,24,5\n" +
		"SS1,M,65,2026-01-01,1,single,1,0,lump_sum,life,40000,,,,36,5\n" +
		"SS1,M,65,2026-01-01,1,single,1,0,annuity,certain,1000,monthly,2,,12,5\n" +
		"SS1,M,65,2026-01-01,1,single,1,0,annuity,temporary,2000,monthly,,3,36,5\n"
	ir, err := NewInforceReader(strings.NewReader(data), headerLayout(t, data))
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductSPIA); err != nil {
		t.Fatal(err)
	}
	if err := ir.SetAllowDuplicateIDs(true); err != nil {
		t.Fatal(err)
	}
	var mps []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		mps = append(mps, mp)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(mps) != 4 {
		t.Fatalf("got %d records", len(mps))
	}
	const q = 0.05
	b := annuityBasis(t, q)
	for i, mp := range mps {
		if mp.Annuity.RatedYears != 5 {
			t.Fatalf("stream %d: read rate-up %d, want 5 years", i, mp.Annuity.RatedYears)
		}
		mp.IssueDate = time.Time{} // project the schedule from policy month zero
		r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 100})
		if err != nil {
			t.Fatalf("stream %d: %v", i, err)
		}
		if r.ModelPointID != "SS1" {
			t.Fatalf("policy ID changed to %q", r.ModelPointID)
		}
		for pm, got := range r.Flows.AnnuityPayments {
			want := 0.0
			switch {
			case i == 0 && pm == 24:
				want = 50000
			case i == 1 && pm == 36:
				want = 40000 * math.Pow(1-q, 3)
			case i == 2 && pm >= 12 && pm < 36:
				want = 1000
			case i == 3 && pm >= 36 && pm < 72:
				want = 2000 * math.Pow(1-q, float64(pm)/12)
			}
			if !near(got, want, 1e-8) {
				t.Fatalf("stream %d month %d: paid %v want %v", i, pm, got, want)
			}
		}
	}
}

func TestSettlementRatingAndTrueAge(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&csv, "%d,%.6f\n", age, float64(age)/1000)
	}
	table, err := assumptions.ReadSelectUltimateCSV("age-specific", strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	b := basisWith(table)
	b.MortalityRatedAgeGradeOff = assumptions.FlatRatedAgeGradeOff(&assumptions.RatedAgeGradeOff{StartAge: 80, EndAge: 90})
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueAge, mp.Annuity.RatedYears = 65, 5
	mp.DurationMonths = 20 * 12 // true age 85, mortality age floor(87.5) = 87
	r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 121})
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.AttainedAge[0] != 85 || r.Flows.QxTable[0] != 0.087 || r.Flows.QxTable[60] != 0.09 {
		t.Fatalf("true age %d, q at 85 %v, q at 90 %v", r.Flows.AttainedAge[0], r.Flows.QxTable[0], r.Flows.QxTable[60])
	}
	b.MortalityRatedAgeGradeOff = nil
	r, err = Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 1})
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.QxTable[0] != 0.09 {
		t.Fatalf("ungraded q %v", r.Flows.QxTable[0])
	}
}

func TestSettlementGuaranteedLumpPastMortalityEnd(t *testing.T) {
	mp := spia(AnnuityCertain, 0, 0)
	mp.Annuity.BenefitType = BenefitLumpSum
	mp.Annuity.DeferralMonths, mp.Annuity.DeferralGiven = 1200, true
	mp.Annuity.RatedYears = 5
	mp.Annuity.Status = StatusDeceased
	r, err := Project(mp, annuityBasis(t, 1), Config{Product: ProductSPIA, HorizonMonths: 1202})
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.AnnuityPayments[1200] != 10000 || r.Flows.Expiries[1200] != 10 || r.Flows.AnnuityPayments[1201] != 0 {
		t.Fatalf("guaranteed lump lost or repeated: payment %v / %v, expiries %v", r.Flows.AnnuityPayments[1200], r.Flows.AnnuityPayments[1201], r.Flows.Expiries[1200])
	}
}

func TestSettlementBadTerms(t *testing.T) {
	for _, c := range []struct {
		set  func(*AnnuityTerms)
		want string
	}{
		{func(a *AnnuityTerms) { a.RatedYears = -1 }, "rated_years"},
		{func(a *AnnuityTerms) { a.RatedYears = 56 }, "rated_years"},
		{func(a *AnnuityTerms) { a.DeferralGiven = true; a.DeferralMonths = -1 }, "deferral_months"},
		{func(a *AnnuityTerms) { a.DeferralGiven = true; a.FirstPaymentDate = date(2030, 1, 1) }, "first_payment_date"},
		{func(a *AnnuityTerms) { a.BenefitType = "unknown" }, "benefit_type"},
		{func(a *AnnuityTerms) { a.BenefitType = BenefitLumpSum; a.CertainYears = 1 }, "certain_years"},
		{func(a *AnnuityTerms) { a.BenefitType = BenefitLumpSum; a.COLARate = 0.02 }, "COLA"},
	} {
		mp := spia(AnnuityLife, 0, 0)
		c.set(&mp.Annuity)
		if err := mp.validateAnnuity(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("error %v, want %s", err, c.want)
		}
	}
}

// UI02's shared blank frequency is annual. A lump's explicit deferral
// still determines its one payment, independently of the frequency.
func TestSettlementBlankFrequency(t *testing.T) {
	for _, c := range []struct {
		frequency, deferral string
		first               int
	}{
		{"", "", 12}, {"monthly", "", 1},
		{"", "24", 24}, {"monthly", "24", 24},
	} {
		data := "id,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,benefit_type,annuity_form,annuity_payment,annuity_frequency,deferral_months\n" +
			fmt.Sprintf("SS1,M,65,2026-01-01,1,single,1,0,lump_sum,certain,100,%s,%s\n", c.frequency, c.deferral)
		mps, err := ReadInforce(strings.NewReader(data), headerLayout(t, data), ProductSPIA)
		if err != nil {
			t.Fatal(err)
		}
		mp := mps[0]
		if c.frequency == "" && mp.Annuity.Frequency != Annual {
			t.Fatalf("blank frequency read as %v, want annual", mp.Annuity.Frequency)
		}
		mp.IssueDate = time.Time{}
		r, err := Project(mp, annuityBasis(t, 0), Config{Product: ProductSPIA, HorizonMonths: 36})
		if err != nil {
			t.Fatal(err)
		}
		for pm, paid := range r.Flows.AnnuityPayments {
			want := 0.0
			if pm == c.first {
				want = 100
			}
			if paid != want {
				t.Fatalf("frequency %q deferral %q month %d: paid %v, want %v", c.frequency, c.deferral, pm, paid, want)
			}
		}
	}
}

func TestSettlementRatedSelectCoverage(t *testing.T) {
	table, err := assumptions.ReadSelectUltimateCSV("select78-80", strings.NewReader("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n78,1,0.078\n78,2,0.079\n78,3,0.08\n79,1,0.079\n79,2,0.08\n79,3,0.081\n80,1,0.08\n80,2,0.081\n80,3,0.082\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, grade := range []*assumptions.RatedAgeGradeOff{nil, {StartAge: 80, EndAge: 90}} {
		b := basisWith(table)
		b.MortalityRatedAgeGradeOff = assumptions.FlatRatedAgeGradeOff(grade)
		mp := spia(AnnuityLife, 0, 0)
		mp.IssueAge, mp.Annuity.RatedYears = 79, 2
		_, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 180})
		if err == nil || !strings.Contains(err.Error(), "rated_years") {
			t.Fatalf("out-of-range rated issue age 81 accepted: %v", err)
		}
		data := "id,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,annuity_form,annuity_payment,annuity_frequency,rated_years\nSS1,M,79,2026-01-01,1,single,1,0,life,1000,monthly,2\n"
		ir, err := NewInforceReader(strings.NewReader(data), headerLayout(t, data))
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductSPIA); err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(b)
		if _, err := ir.Next(); err == nil || !strings.Contains(err.Error(), "rated_years") {
			t.Fatalf("in-force reader accepted rated issue age 81: %v", err)
		}
		mp.IssueAge = 78
		r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 1})
		if err != nil || r.Flows.QxTable[0] != 0.08 {
			t.Fatalf("valid upper boundary did not use age 80: %v, %v", r.Flows, err)
		}
	}
}

func TestSettlementDuplicateIDsOptIn(t *testing.T) {
	data := "id,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,annuity_form,annuity_payment,annuity_frequency\n" +
		"SS1,M,65,2026-01-01,1,single,1,0,life,1000,monthly\n" +
		"SS1,M,65,2026-01-01,1,single,1,0,life,2000,monthly\n"
	for _, optIn := range []bool{false, true} {
		ir, err := NewInforceReader(strings.NewReader(data), headerLayout(t, data))
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductSPIA); err != nil {
			t.Fatal(err)
		}
		if err := ir.SetAllowDuplicateIDs(optIn); err != nil {
			t.Fatal(err)
		}
		if _, err := ir.Next(); err != nil {
			t.Fatal(err)
		}
		_, err = ir.Next()
		if optIn && err != nil || !optIn && (err == nil || !strings.Contains(err.Error(), "duplicate")) {
			t.Fatalf("allow_duplicate_ids=%v: %v", optIn, err)
		}
	}
}
