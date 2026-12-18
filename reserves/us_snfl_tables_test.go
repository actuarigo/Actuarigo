package reserves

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

// nfWith writes the shipped test nonforfeiture basis with its mortality
// table replaced by table (a path) and each pair of edits applied, and
// loads it.
func nfWith(t *testing.T, table string, edits ...string) *USSNFL {
	t.Helper()
	base, err := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(table)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(base), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", abs, 1)
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(body, edits[i]) {
			t.Fatalf("nfWith: %q not in the basis", edits[i])
		}
		body = strings.Replace(body, edits[i], edits[i+1], 1)
	}
	p := filepath.Join(t.TempDir(), "nf.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadUSSNFL(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The valuation table is read by the experience loader: an attained-age
// table (age,ultimate), as the 1958 and 1941 CSO tables are shipped, loads
// as it is.
func TestSNFLAttainedAgeTables(t *testing.T) {
	for _, table := range []string{"../testdata/tables/1958_cso_male_anb.csv", "../testdata/tables/1941_cso_davis_anb.csv"} {
		r := nfWith(t, table)
		mp := issued(projection.ModelPoint{PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 30, IssueAge: 35})
		s := nfSchedule(t, r, mp, 240)
		if s.CashValue[0] != 0 || !(s.CashValue[120] > 0 && s.CashValue[240] > s.CashValue[120]) {
			t.Fatalf("%s: cash values %v, %v, %v", table, s.CashValue[0], s.CashValue[120], s.CashValue[240])
		}
		if s.Table != filepath.Base(table) {
			t.Fatalf("%s: table %q", table, s.Table)
		}
	}
}

// A select table whose select rates equal its ultimate rates gives exactly
// the attained-age table's values.
func TestSNFLSelectTableEqualToUltimate(t *testing.T) {
	ult, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/1958_cso_male_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	const sp = 3
	var b strings.Builder
	b.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n")
	for x := 0; x+sp <= ult.LastAge(); x++ {
		for d := 0; d <= sp; d++ {
			fmt.Fprintf(&b, "%d,%d,%v\n", x, d+1, ult.Qx(x+d, 1))
		}
	}
	p := filepath.Join(t.TempDir(), "select.csv")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	ru, rs := nfWith(t, "../testdata/tables/1958_cso_male_anb.csv"), nfWith(t, p)
	for _, mp := range []projection.ModelPoint{
		{PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 30, IssueAge: 35},
		{PremiumMode: projection.Monthly, PayYears: 10, ModalPremium: 5, IssueAge: 70, FaceGrowth: 0.02},
		{PremiumMode: projection.Single, PayYears: 1, ModalPremium: 600, IssueAge: 90},
	} {
		mp = issued(mp)
		su, ss := nfSchedule(t, ru, mp, 300), nfSchedule(t, rs, mp, 300)
		if su.AdjustedPremium != ss.AdjustedPremium {
			t.Fatalf("age %d: adjusted premium %v vs %v", mp.IssueAge, su.AdjustedPremium, ss.AdjustedPremium)
		}
		for k := range su.CashValue {
			if su.CashValue[k] != ss.CashValue[k] {
				t.Fatalf("age %d month %d: %v vs %v", mp.IssueAge, k, su.CashValue[k], ss.CashValue[k])
			}
		}
	}
}

// A valuation table must end with q = 1, in whatever layout.
func TestSNFLTableMustEndAtOne(t *testing.T) {
	p := filepath.Join(t.TempDir(), "short.csv")
	os.WriteFile(p, []byte("attained_age,rate\n0,0.01\n1,0.5\n"), 0o644)
	if _, err := loadValuationTable(p); err == nil || !strings.Contains(err.Error(), "end with q = 1") {
		t.Fatalf("err %v", err)
	}
	os.WriteFile(p, []byte("sex,attained_age,rate\nM,0,0.01\nM,1,1\nF,0,0.01\nF,1,0.5\n"), 0o644)
	if _, err := loadValuationTable(p); err == nil || !strings.Contains(err.Error(), "end with q = 1") {
		t.Fatalf("female column: err %v", err)
	}
}

// curtate is the 1958 CSO male table's curtate whole life functions at
// 2½%: A[x] and ä[x] (annual, in advance), by direct sums.
func curtate(t *testing.T, x, payYears int) (A, a float64) {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/1958_cso_male_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	surv, v := 1.0, 1/1.025
	for y := 0; x+y <= tbl.LastAge(); y++ {
		q := tbl.Qx(x+y, 1)
		if y < payYears {
			a += surv * math.Pow(v, float64(y))
		}
		A += surv * q * math.Pow(v, float64(y+1))
		surv *= 1 - q
	}
	return A, a
}

// With death_benefit_timing: end_of_policy_year, premium_annuity: annual and
// no expense allowance, the adjusted premium is the curtate net level
// premium 1000 A ÷ ä, and the cash value on an anniversary the curtate net
// level reserve, whatever the premium mode.
func TestSNFLCurtateConventions(t *testing.T) {
	r := nfWith(t, "../testdata/tables/1958_cso_male_anb.csv",
		"interest_rate: 0.045", "interest_rate: 0.025",
		"pct_of_average_amount: 0.01", "pct_of_average_amount: 0",
		"pct_of_nonforfeiture_premium: 1.25", "pct_of_nonforfeiture_premium: 0",
		"cash_values_from_policy_month: 0", "cash_values_from_policy_month: 0\ndeath_benefit_timing: end_of_policy_year\npremium_annuity: annual")
	for _, c := range []struct {
		age, pay int
		mode     projection.PremiumMode
	}{{25, 75, projection.Annual}, {35, 20, projection.Annual}, {45, 55, projection.Monthly}, {60, 10, projection.Quarterly}} {
		mp := issued(projection.ModelPoint{PremiumMode: c.mode, PayYears: c.pay, ModalPremium: 10, IssueAge: c.age})
		months := (100 - c.age) * 12
		s := nfSchedule(t, r, mp, months)
		A, a := curtate(t, c.age, c.pay)
		P := 1000 * A / a
		if !near(s.AdjustedPremium, P, 1e-9) {
			t.Fatalf("age %d, %d-pay: adjusted premium %v, want 1000 A/ä = %v", c.age, c.pay, s.AdjustedPremium, P)
		}
		for _, k := range []int{1, 5, 10, 20, 30} {
			if c.age+k >= 100 {
				continue
			}
			Ak, ak := curtate(t, c.age+k, c.pay-k)
			if c.pay <= k {
				ak = 0
			}
			if want := 1000*Ak - P*ak; !near(s.CashValue[12*k], want, 1e-8) {
				t.Fatalf("age %d, %d-pay, year %d: cash value %v, want %v", c.age, c.pay, k, s.CashValue[12*k], want)
			}
		}
		// Inside a year: the year's deaths are paid at its end, and the
		// year's adjusted premium is owed in the installments still to be
		// paid this year (the modal fraction, WL E2): none for an annual
		// payer, whose values are the law's recursion.
		tbl, _ := assumptions.LoadSelectUltimateCSV("../testdata/tables/1958_cso_male_anb.csv")
		perYear := 12 / c.mode.MonthsBetweenPayments()
		for _, at := range []struct{ year, j int }{{6, 4}, {4, 1}} { // month 4 of policy year 6; month 1 of year 4 (policy month 37)
			q := tbl.Qx(c.age+at.year-1, 1)
			j, end := at.j, 12*at.year
			surv := (1 - q) / (1 - float64(j)*q/12) // UDD survival from month j to the year-end
			dies := (float64(12-j) * q / 12) / (1 - float64(j)*q/12)
			v := math.Pow(1.025, -float64(12-j)/12)
			unpaid := 0 // the installments due from month j to the year-end
			for m := j; m < 12; m++ {
				if m%(12/perYear) == 0 {
					unpaid++
				}
			}
			if at.year > c.pay {
				unpaid = 0
			}
			want := v*(dies*1000+surv*s.CashValue[end]) - s.AdjustedPremium*float64(unpaid)/float64(perYear) // CashValue[end] is before the premium due then
			if !near(s.CashValue[end-12+j], want, 1e-8) {
				t.Fatalf("age %d month %d: cash value %v, want %v", c.age, end-12+j, s.CashValue[end-12+j], want)
			}
		}
	}
}

// End of month pays each death a month after the start of its month:
// against mid-month, every death benefit is discounted a further half month.
func TestSNFLEndOfMonthDeaths(t *testing.T) {
	mid := nfWith(t, "../testdata/tables/1958_cso_male_anb.csv")
	eom := nfWith(t, "../testdata/tables/1958_cso_male_anb.csv", "cash_values_from_policy_month: 0", "cash_values_from_policy_month: 0\ndeath_benefit_timing: end_of_month")
	mp := issued(projection.ModelPoint{PremiumMode: projection.Single, PayYears: 1, ModalPremium: 500, IssueAge: 50})
	sm, se := nfSchedule(t, mid, mp, 12), nfSchedule(t, eom, mp, 12)
	if want := sm.CashValue[12] * math.Pow(1.045, -0.5/12); !near(se.CashValue[12], want, 1e-9) {
		t.Fatalf("end of month NSP %v, want %v", se.CashValue[12], want)
	}
}

func TestSNFLConventionKeys(t *testing.T) {
	for _, c := range []struct{ key, want string }{
		{"death_benefit_timing: end_of_day", "death_benefit_timing"},
		{"premium_annuity: semiannual", "premium_annuity"},
	} {
		base, _ := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
		abs, _ := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
		body := strings.Replace(string(base), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", abs, 1) + c.key + "\n"
		p := filepath.Join(t.TempDir(), "nf.yaml")
		os.WriteFile(p, []byte(body), 0o644)
		if _, err := LoadUSSNFL(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: err %v", c.key, err)
		}
	}
}

// A maturity age ends the stream at its anniversary with a pure endowment
// of the face: in A and the cash values.
func TestSNFLMaturityAge(t *testing.T) {
	r := loadNF(t)
	mp := issued(projection.ModelPoint{PremiumMode: projection.Single, PayYears: 1, ModalPremium: 700, IssueAge: 50})
	mp.Traditional.MaturityAge = 90
	K := 40 * 12
	s := nfSchedule(t, r, mp, K+12)
	tbl, _ := loadValuationTable("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	v := math.Pow(1.045, -1.0/12)
	nsp := func(k int) float64 { // term to 90 plus the pure endowment at 90, from policy month k
		pv, surv := 0.0, 1.0
		for m := k; m < K; m++ {
			qa := maleBlock(t, tbl).Qx(50+m/12, 1)
			qm := math.Min(1, (qa/12)/(1-float64(m%12)*qa/12))
			pv += surv * qm * 1000 * math.Pow(v, float64(m-k)+0.5)
			surv *= 1 - qm
		}
		return pv + surv*1000*math.Pow(v, float64(K-k))
	}
	for _, k := range []int{0, 1, 120, 300, K - 1} {
		if want := nsp(k); !near(s.CashValue[k], want, 1e-9) {
			t.Fatalf("month %d: cash value %v, want %v", k, s.CashValue[k], want)
		}
	}
	if s.CashValue[K] != 1000 || s.CashValue[K+1] != 0 {
		t.Fatalf("at maturity %v, after %v", s.CashValue[K], s.CashValue[K+1])
	}
	// With premiums the adjusted premium's A includes the pure endowment.
	mp = issued(projection.ModelPoint{PremiumMode: projection.Annual, PayYears: 10, ModalPremium: 50, IssueAge: 50})
	with, without := mp, mp
	with.Traditional.MaturityAge = 90
	sw, so := nfSchedule(t, r, with, 12), nfSchedule(t, r, without, 12)
	if !(sw.AdjustedPremium > so.AdjustedPremium) {
		t.Fatalf("adjusted premium with maturity %v, without %v", sw.AdjustedPremium, so.AdjustedPremium)
	}
}
