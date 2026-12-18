package projection

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

const auditTermDefaultsLayout = `name: term defaults
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date, date_format: YYYY-MM-DD}
  face: {column: face}
  premium_mode: {column: premium_mode}
  modal_premium: {column: modal_premium}
  coverage_years: {column: coverage_years}
`

func TestAuditTermBlankROPYearsDoNotBlock(t *testing.T) {
	for _, tc := range []struct {
		label, years, interest, paidOn string
		want                           float64
	}{
		{"explicit-years-control", "2", "0", "", 520},
		{"blank-years-with-explicit-interest", "", "0.05", "", 559.65},
		{"blank-years-and-interest", "", "", "", 520},
		{"explicit-expiry", "", "", "ExPiRy", 520},
		{"explicit-death", "", "", "death", 0},
	} {
		t.Run(tc.label, func(t *testing.T) {
			layout, err := ParseInforceLayout([]byte(auditTermDefaultsLayout+`  rop: {column: rop}
  rop_years: {column: rop_years}
  rop_interest: {column: rop_interest}
  rop_paid_on: {column: rop_paid_on}
`), "term defaults")
			if err != nil {
				t.Fatal(err)
			}
			rows := "id,sex,issue_age,issue_date,face,premium_mode,modal_premium,coverage_years,rop,rop_years,rop_interest,rop_paid_on\n" +
				"r,M,40,2025-02-01,100000,annual,260,2,Y," + tc.years + "," + tc.interest + "," + tc.paidOn + "\n"
			mps, err := ReadInforce(strings.NewReader(rows), layout, ProductTerm)
			if tc.paidOn == "death" {
				const want = `rop_years: "" is not a whole number; rop_interest: "" is not a number`
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("death refund: got %v, want %q", err, want)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s blocked an otherwise valid return-of-premium term record: %v", tc.label, err)
			}
			mps[0].IssueDate = time.Time{} // project from issue, including the first due premium
			r, err := Project(mps[0], blankTermBasis(t), Config{Product: ProductTerm, HorizonMonths: 24})
			if err != nil {
				t.Fatal(err)
			}
			// One survivor receives two premiums of 260. At 5%, the
			// first earns two years and the second earns one: 559.65.
			if got := r.Flows.Maturities[23]; !near(got, tc.want, 1e-9) {
				t.Fatalf("refund at expiry = %g, want %g", got, tc.want)
			}
		})
	}
}

func TestAuditTermBlankPayYearsWithScheduledPremiumMeansFullCover(t *testing.T) {
	layout, err := ParseInforceLayout([]byte(auditTermDefaultsLayout+`  pay_years: {column: pay_years}
  modal_premium_by_policy_year: {column: premium_schedule}
`), "term defaults")
	if err != nil {
		t.Fatal(err)
	}
	for _, years := range []string{"4", ""} {
		rows := "id,sex,issue_age,issue_date,face,premium_mode,modal_premium,coverage_years,pay_years,premium_schedule\n" +
			"r,M,40,2025-02-01,100000,annual,260,4," + years + ",260|200\n"
		mps, err := ReadInforce(strings.NewReader(rows), layout, ProductTerm)
		if err != nil {
			t.Fatalf("payment years %q: %v", years, err)
		}
		if len(mps) != 1 || mps[0].PayYears != 4 {
			t.Fatalf("payment years %q: expected one policy with 4 paying years, got %+v", years, mps)
		}
		mps[0].IssueDate = time.Time{} // project from issue, including the first due premium
		r, err := Project(mps[0], blankTermBasis(t), Config{Product: ProductTerm, HorizonMonths: 48})
		if err != nil {
			t.Fatal(err)
		}
		// Four anniversary premiums: 260 on issue, and 200 repeated three times.
		for month, got := range r.Flows.Premiums {
			want := 0.0
			if month == 0 {
				want = 260
			} else if month%12 == 0 {
				want = 200
			}
			if got != want {
				t.Errorf("payment years %q, month %d: premium %g, want %g", years, month+1, got, want)
			}
		}
	}
}

func blankTermBasis(t *testing.T) *assumptions.Basis {
	b := basisWith(flatTable(t, 0))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	return b
}
