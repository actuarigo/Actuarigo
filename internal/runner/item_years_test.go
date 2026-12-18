package runner

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The model of the item-year tests: two term policies, a man and a woman
// aged 40, issued on the valuation date (2026-01-31), each one policy with
// an annual premium of 1,000 for 20 years, with no deaths (mortality scalar
// 0) and no lapses, so each stays in force, one policy, for the whole
// ten-year projection. The year-1 premium is paid at issue, before the
// projection; policy year y (y ≥ 2) runs from projection month 12(y−1) to
// month 12y−1 (year 1: months 1 to 11), its premium paid in its first
// month. The basis is the term fixture's with its lapse, mortality scalar,
// expense items and commission items replaced (items, below).
func itemYearsRun(t *testing.T, items string) map[string][]map[string]string {
	t.Helper()
	root := copyTree(t)
	td := filepath.Join(root, "testdata")
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions_term.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	cut := func(from, to, with string) {
		i, j := strings.Index(s, from), strings.Index(s, to)
		if i < 0 || j < i {
			t.Fatalf("the term fixture has no %q before %q", from, to)
		}
		s = s[:i] + with + s[j:]
	}
	cut("lapse:\n", "paid_up_lapse:\n", "lapse:\n  rates_by_policy_year: [0]\n")
	cut("expenses:\n", "mortality:\n", items+"\n")
	cut("  scalar:", "  improvement:", "  scalar: 0\n")
	writeYears(t, filepath.Join(td, "years.yaml"), s)
	writeYears(t, filepath.Join(td, "years.csv"), "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"+
		"M,T20,M,40,2026-01-31,100000,0.00,1,annual,20,1000.00,N,,,N,,20,,standard,nonsmoker,test\n"+
		"F,T20,F,40,2026-01-31,100000,0.00,1,annual,20,1000.00,N,,,N,,20,,standard,nonsmoker,test\n")
	proj := filepath.Join(td, "years_projection.yaml")
	writeYears(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: t, product: term, inforce: years.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: years.yaml, reserve_method: pv_cash_flows}\n")
	out := filepath.Join(root, "out")
	if err := Run(context.Background(), Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", Workers: 1, Batch: 10}); err != nil {
		t.Fatal(err)
	}
	got := map[string][]map[string]string{}
	for _, id := range []string{"M", "F"} {
		f, err := os.Open(filepath.Join(out, "t", id+"_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		recs, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs[1:] {
			m := map[string]string{}
			for j, h := range recs[0] {
				m[h] = r[j]
			}
			got[id] = append(got[id], m)
		}
	}
	return got
}

func writeYears(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// amounts are a policy's column by projection month (1-based).
func amounts(t *testing.T, rows []map[string]string, col string) map[int]float64 {
	t.Helper()
	out := map[int]float64{}
	for _, r := range rows {
		m, _ := strconv.Atoi(r["month"])
		x, err := strconv.ParseFloat(r[col], 64)
		if err != nil {
			t.Fatalf("month %d %s %q: %v", m, col, r[col], err)
		}
		out[m] = x
	}
	return out
}

// checkMonths compares a policy's column month by month with want (every
// month not in want is 0) and its total with total.
func checkMonths(t *testing.T, who, col string, got map[int]float64, want map[int]float64, total float64) {
	t.Helper()
	sum := 0.0
	for m := 1; m <= len(got); m++ {
		sum += got[m]
		if d := got[m] - want[m]; d > 1e-9 || d < -1e-9 {
			t.Errorf("%s %s month %d: %v, want %v", who, col, m, got[m], want[m])
		}
	}
	if d := sum - total; d > 1e-9 || d < -1e-9 {
		t.Errorf("%s %s total %v, want %v", who, col, sum, total)
	}
}

// premiumMonths are the months whose premiums fall in policy years from
// to to (to 0: every year): month 12(y−1) of each year y ≥ 2.
func premiumMonths(from, to int, amount float64) map[int]float64 {
	out := map[int]float64{}
	for y := max(from, 2); y <= 11 && (to == 0 || y <= to); y++ {
		out[12*(y-1)] = amount
	}
	return out
}

// policyYearMonths are the months of policy years from to to (to 0: to
// the end of the projection, month 120), each amount.
func policyYearMonths(from, to int, amount float64) map[int]float64 {
	out := map[int]float64{}
	for m := 1; m <= 120; m++ {
		y := m/12 + 1
		if y >= from && (to == 0 || y <= to) {
			out[m] = amount
		}
	}
	return out
}

// A commission item and an expense item whose start year is given by
// rules on sex (5 for women, 5 for men) pay from policy year 5 and
// nothing in years 1 to 4, for both sexes; the commission item's start
// year by policy crashed the loader (it was set in the item's inflation).
//
// Commission "Start 5", 10% of premium from year 5: the premiums of years
// 5 to 11 (months 48, 60, …, 120), 1,000 each, pay 100 each: 7 × 100 =
// 700; years 2 to 4 (months 12, 24, 36) pay nothing.
// Expense "Start 5", 120 a year per policy from year 5: 120 / 12 = 10 a
// month in months 48 to 120: 73 × 10 = 730; months 1 to 47 nothing.
func TestItemStartYearBySex(t *testing.T) {
	got := itemYearsRun(t, `expenses:
  items:
    - name: Start 5
      charged_on: per_policy
      rate: 120
      from_policy_year: [{sex: female, value: 5}, {value: 5}]
commissions:
  items:
    - name: Start 5
      charged_on: premium
      rate: 0.10
      from_policy_year: [{sex: female, value: 5}, {value: 5}]
`)
	for _, id := range []string{"M", "F"} {
		checkMonths(t, id, "commission_start_5", amounts(t, got[id], "commission_start_5"), premiumMonths(5, 0, 100), 700)
		checkMonths(t, id, "expense_start_5", amounts(t, got[id], "expense_start_5"), policyYearMonths(5, 0, 10), 730)
	}
}

// A commission item and an expense item whose end year is given by rules
// on sex (5 for women, 5 for men) pay in policy years 1 to 5 and nothing
// after, for both sexes; the commission item's end year by policy was set
// as its start year (paying from year 5 on instead).
//
// Commission "End 5", 2% of premium to year 5: the premiums of years 2 to
// 5 in the projection (months 12, 24, 36, 48), 1,000 each, pay 20 each: 4
// × 20 = 80; years 6 to 11 nothing.
// Expense "End 5", 60 a year per policy to year 5: 60 / 12 = 5 a month in
// months 1 to 59: 59 × 5 = 295; months 60 to 120 nothing.
func TestItemEndYearBySex(t *testing.T) {
	got := itemYearsRun(t, `expenses:
  items:
    - name: End 5
      charged_on: per_policy
      rate: 60
      to_policy_year: [{sex: female, value: 5}, {value: 5}]
commissions:
  items:
    - name: End 5
      charged_on: premium
      rate: 0.02
      to_policy_year: [{sex: female, value: 5}, {value: 5}]
`)
	for _, id := range []string{"M", "F"} {
		checkMonths(t, id, "commission_end_5", amounts(t, got[id], "commission_end_5"), premiumMonths(1, 5, 20), 80)
		checkMonths(t, id, "expense_end_5", amounts(t, got[id], "expense_end_5"), policyYearMonths(1, 5, 5), 295)
	}
}

// A closed form worked by hand: both years varying by sex, the man's and
// the woman's items paying in different years.
//
// Commission "By sex", 5% of each premium, from year 3 (women) or 4 (men)
// to year 6 (women) or 8 (men). Each premium is 1,000, so each one in the
// item's years pays 0.05 × 1,000 = 50.
//
//	woman: years 3, 4, 5, 6: months 24, 36, 48, 60: 4 × 50 = 200
//	man:   years 4 to 8: months 36, 48, 60, 72, 84: 5 × 50 = 250
//
// Expense "By sex", 240 a year per policy, 240 / 12 = 20 a month, from
// year 2 (women) or 3 (men) to year 3 (women) or 5 (men).
//
//	woman: years 2 and 3: months 12 to 35, 24 months: 24 × 20 = 480
//	man:   years 3 to 5: months 24 to 59, 36 months: 36 × 20 = 720
//
// The item's total columns (commissions, maintenance expenses) are these
// alone: the basis has no other item.
func TestItemYearsBySexClosedForm(t *testing.T) {
	got := itemYearsRun(t, `expenses:
  items:
    - name: By sex
      charged_on: per_policy
      rate: 240
      from_policy_year: [{sex: female, value: 2}, {value: 3}]
      to_policy_year: [{sex: female, value: 3}, {value: 5}]
commissions:
  items:
    - name: By sex
      charged_on: premium
      rate: 0.05
      from_policy_year: [{sex: female, value: 3}, {value: 4}]
      to_policy_year: [{sex: female, value: 6}, {value: 8}]
`)
	want := map[string]struct {
		comm, exp           map[int]float64
		commTotal, expTotal float64
	}{
		"F": {map[int]float64{24: 50, 36: 50, 48: 50, 60: 50}, policyYearMonths(2, 3, 20), 200, 480},
		"M": {map[int]float64{36: 50, 48: 50, 60: 50, 72: 50, 84: 50}, policyYearMonths(3, 5, 20), 250, 720},
	}
	for id, w := range want {
		if n := len(w.exp); n != int(w.expTotal/20) {
			t.Fatalf("%s: the hand count of expense months %d", id, n)
		}
		for _, col := range []string{"commission_by_sex", "commissions"} {
			checkMonths(t, id, col, amounts(t, got[id], col), w.comm, w.commTotal)
		}
		for _, col := range []string{"expense_by_sex", "maintenance_expenses"} {
			checkMonths(t, id, col, amounts(t, got[id], col), w.exp, w.expTotal)
		}
	}
}
